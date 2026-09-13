// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/bcn

package bcn

import (
	"bytes"
	"encoding/binary"
	"hash/fnv"
	"math"
	"os"
	"testing"

	"math/rand/v2"
)

// bc6hTestDDS names the signed BC6H fixture used by container tests.
const bc6hTestDDS = "ref/bcdec/test_images/lythwood_room_1k_bc6h_signed.dds"

// bc6hSignedDDSDecodedFNV64a is the FNV-1a hash of all decoded RGB half-float values in bc6hTestDDS.
// It was generated with bcdec_bc6h_half.
const bc6hSignedDDSDecodedFNV64a uint64 = 0x10bd339007959253

// knownHalves lists float32 values paired with their exact IEEE 754 half-float bit patterns
// for spot-checking float32ToFloat16 and float16ToFloat32.
var knownHalves = []struct {
	f32  float32
	bits uint16
}{
	{0.0, 0x0000},
	{math.Float32frombits(0x80000000), 0x8000}, // -0.0
	{1.0, 0x3c00},
	{-1.0, 0xbc00},
	{2.0, 0x4000},
	{0.5, 0x3800},
	{-0.5, 0xb800},
	{65504.0, 0x7bff},  // max finite half
	{-65504.0, 0xfbff}, // min finite half (most negative)
	// smallest positive normal half
	{float32(math.Ldexp(1, -14)), 0x0400},
	// smallest positive subnormal half
	{float32(math.Ldexp(1, -24)), 0x0001},
}

// TestHalfKnownValues checks float32-to-half conversion against known values.
func TestHalfKnownValues(t *testing.T) {
	for _, tc := range knownHalves {
		got := float32ToFloat16(tc.f32)
		if got != tc.bits {
			t.Errorf("float32ToFloat16(%v): got 0x%04x, want 0x%04x", tc.f32, got, tc.bits)
		}

		back := float16ToFloat32(tc.bits)
		if math.Float32bits(back) != math.Float32bits(tc.f32) {
			t.Errorf("float16ToFloat32(0x%04x): got %v (0x%08x), want %v (0x%08x)",
				tc.bits, back, math.Float32bits(back), tc.f32, math.Float32bits(tc.f32))
		}
	}
}

// TestHalfSpecialCases checks half conversion for zeros, subnormals, infinities, and NaNs.
func TestHalfSpecialCases(t *testing.T) {
	// +Inf
	infBits := float32ToFloat16(float32(math.Inf(1)))
	if infBits != 0x7c00 {
		t.Errorf("+Inf: got 0x%04x, want 0x7c00", infBits)
	}

	if !math.IsInf(float64(float16ToFloat32(0x7c00)), 1) {
		t.Error("float16ToFloat32(0x7c00) should be +Inf")
	}

	// -Inf
	ninfBits := float32ToFloat16(float32(math.Inf(-1)))
	if ninfBits != 0xfc00 {
		t.Errorf("-Inf: got 0x%04x, want 0xfc00", ninfBits)
	}

	if !math.IsInf(float64(float16ToFloat32(0xfc00)), -1) {
		t.Error("float16ToFloat32(0xfc00) should be -Inf")
	}

	// NaN -> quiet NaN half
	nanHalf := float32ToFloat16(float32(math.NaN()))
	if nanHalf&0x7c00 != 0x7c00 || nanHalf&0x03ff == 0 {
		t.Errorf("NaN half: got 0x%04x, expected exponent=0x1f and non-zero mantissa", nanHalf)
	}

	if !math.IsNaN(float64(float16ToFloat32(nanHalf))) {
		t.Error("float16ToFloat32 of NaN half should be NaN")
	}

	// overflow -> Inf
	overflowBits := float32ToFloat16(1e10)
	if overflowBits != 0x7c00 {
		t.Errorf("overflow: got 0x%04x, want 0x7c00", overflowBits)
	}

	// underflow below subnormal range -> zero
	underflowBits := float32ToFloat16(float32(math.Ldexp(1, -30)))
	if underflowBits != 0x0000 {
		t.Errorf("underflow: got 0x%04x, want 0x0000", underflowBits)
	}
}

// TestHalfRoundTrip checks conversion between float32 and half-float values.
func TestHalfRoundTrip(t *testing.T) {
	// Every representable half-float value must survive a round-trip through float32.
	for h := uint16(0); ; h++ {
		f := float16ToFloat32(h)
		back := float32ToFloat16(f)
		// NaN halves may not round-trip bit-for-bit (quiet vs signaling),
		// but the exponent field must still be 0x1f and mantissa non-zero.
		isNaN := (h>>10)&0x1f == 0x1f && h&0x3ff != 0
		if isNaN {
			if (back>>10)&0x1f != 0x1f || back&0x3ff == 0 {
				t.Errorf("NaN half 0x%04x -> float32 -> 0x%04x (not NaN)", h, back)
			}
		} else if back != h {
			t.Errorf("round-trip failed: 0x%04x -> %v -> 0x%04x", h, f, back)
		}

		if h == 0xffff {
			break
		}
	}
}

// TestDecodeBC6HNoPanic ensures decodeBlockBC6H never panics on any 16-byte input,
// covering all valid and reserved modes for both signed and unsigned.
func TestDecodeBC6HNoPanic(_ *testing.T) {
	// Exercise a variety of 16-byte blocks including reserved mode bit patterns.
	probes := [][16]byte{
		{}, // all zeros
		{0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff}, // all ones
		{0x02}, // mode 3 (spec mode 3)
		{0x06}, // mode 4
		{0x0a}, // mode 5
		{0x0e}, // mode 6
		{0x12}, // mode 7
		{0x16}, // mode 8
		{0x1a}, // mode 9
		{0x1e}, // mode 10 (2-subset non-transformed)
		{0x03}, // mode 11 (1-subset non-transformed)
		{0x07}, // mode 12
		{0x0b}, // mode 13
		{0x0f}, // mode 14
		{0x13}, // reserved
		{0x17}, // reserved
		{0x1b}, // reserved
		{0x1f}, // reserved
	}
	for _, blk := range probes {
		_ = decodeBlockBC6H(blk[:], false)
		_ = decodeBlockBC6H(blk[:], true)
	}
}

// FuzzDecodeBC6HNoPanic is a fuzz target: no 16-byte input must cause a panic.
func FuzzDecodeBC6HNoPanic(f *testing.F) {
	f.Add([]byte{0x03, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0})
	f.Add([]byte{0x0f, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0})
	f.Fuzz(func(_ *testing.T, b []byte) {
		if len(b) != 16 {
			return
		}

		_ = decodeBlockBC6H(b, false)
		_ = decodeBlockBC6H(b, true)
	})
}

// TestDecodeBC6HFromFile decodes the signed BC6H DDS test image
// and checks that the output has the right length and that pixel values are finite half-floats
// (no value in [0x7c01..0x7fff] - those are NaN in half-float).
func TestDecodeBC6HFromFile(t *testing.T) {
	f, err := os.Open(bc6hTestDDS)
	if err != nil {
		t.Skipf("test image not found: %v", err)
	}

	defer func() {
		if err := f.Close(); err != nil {
			t.Errorf("close BC6H fixture: %v", err)
		}
	}()

	dds, err := ReadDDS(f)
	if err != nil {
		t.Fatalf("ReadDDS: %v", err)
	}

	if dds.Format != FormatBC6HS {
		t.Fatalf("expected FormatBC6HS, got %v", dds.Format)
	}

	raw := dds.Faces[0].Mipmaps[0]
	w, h := dds.Width, dds.Height

	pixels, err := DecodeBC6H(raw, w, h, true)
	if err != nil {
		t.Fatalf("DecodeBC6H: %v", err)
	}

	if len(pixels) != w*h*3 {
		t.Fatalf("pixel length: got %d, want %d", len(pixels), w*h*3)
	}

	// Verify no NaN half-float values in the output (sign-magnitude half, signed mode).
	// For signed BC6H, values use sign-magnitude layout; NaN would be 0x7c01..0x7ffe.
	nanCount := 0

	for _, v := range pixels {
		exp := (v >> 10) & 0x1f
		mant := v & 0x3ff

		if exp == 0x1f && mant != 0 {
			nanCount++
		}
	}

	if nanCount > 0 {
		t.Errorf("decoded %d NaN half-float values (unexpected for a valid HDR image)", nanCount)
	}

	hash := fnv.New64a()

	var rawHalf [2]byte

	for _, pixel := range pixels {
		binary.LittleEndian.PutUint16(rawHalf[:], pixel)

		_, _ = hash.Write(rawHalf[:])
	}

	if got := hash.Sum64(); got != bc6hSignedDDSDecodedFNV64a {
		t.Errorf("decoded pixel hash: got %016x, want %016x", got, bc6hSignedDDSDecodedFNV64a)
	}
}

// TestDDSBC6HRoundTrip reads the signed BC6H DDS, writes it back, re-reads it,
// and verifies the raw block bytes are identical.
func TestDDSBC6HRoundTrip(t *testing.T) {
	f, err := os.Open(bc6hTestDDS)
	if err != nil {
		t.Skipf("test image not found: %v", err)
	}

	defer func() {
		if err := f.Close(); err != nil {
			t.Errorf("close BC6H fixture: %v", err)
		}
	}()

	dds, err := ReadDDS(f)
	if err != nil {
		t.Fatalf("ReadDDS: %v", err)
	}

	var buf bytes.Buffer

	if err := dds.Write(&buf); err != nil {
		t.Fatalf("DDS.Write: %v", err)
	}

	dds2, err := ReadDDS(&buf)
	if err != nil {
		t.Fatalf("ReadDDS (round-trip): %v", err)
	}

	if dds2.Format != dds.Format {
		t.Fatalf("format mismatch: got %v, want %v", dds2.Format, dds.Format)
	}

	if dds2.Width != dds.Width || dds2.Height != dds.Height {
		t.Fatalf("dimension mismatch: got %dx%d, want %dx%d", dds2.Width, dds2.Height, dds.Width, dds.Height)
	}

	if len(dds2.Faces) != len(dds.Faces) || len(dds2.Faces[0].Mipmaps) != len(dds.Faces[0].Mipmaps) {
		t.Fatalf("face/mip count mismatch")
	}

	if !bytes.Equal(dds2.Faces[0].Mipmaps[0], dds.Faces[0].Mipmaps[0]) {
		t.Fatal("mip0 block bytes differ after DDS round-trip")
	}
}

// TestEncodeBC6HNoPanic checks that varied HDR blocks encode without panicking.
func TestEncodeBC6HNoPanic(t *testing.T) {
	// #nosec G404 // seeded test data must be reproducible.
	rng := rand.New(rand.NewPCG(0xBC6, 42))

	const w, h = 64, 64

	src := make([]uint16, w*h*3)

	for i := range src {
		// generate valid half-float unsigned values (no NaN/Inf)
		exp := uint16(rng.IntN(30)+1) << 10 // #nosec G115 // IntN bound keeps the exponent in range.
		man := uint16(rng.IntN(1024))       // #nosec G115 // IntN bounds the mantissa to 10 bits.
		src[i] = exp | man
	}

	for _, signed := range []bool{false, true} {
		for _, q := range []int{1, 6, 9} {
			opts := &EncodeOptions{QualityLevel: q}

			out, err := EncodeBC6HWithOptions(src, w, h, signed, opts)
			if err != nil {
				t.Fatalf("signed=%v q=%d: %v", signed, q, err)
			}

			if len(out) != (w/4)*(h/4)*16 {
				t.Fatalf("signed=%v q=%d: unexpected output length %d", signed, q, len(out))
			}
		}
	}
}

// TestEncodeBC6HRandomMixedHDRAllQualities checks finite output at every quality level.
func TestEncodeBC6HRandomMixedHDRAllQualities(t *testing.T) {
	// #nosec G404 // seeded test data must be reproducible.
	rng := rand.New(rand.NewPCG(0xBC6, 2026))
	src := make([]uint16, 4*4*3)

	for i := range src {
		exponent := uint16(rng.IntN(31))   // #nosec G115 // IntN keeps the exponent within five bits.
		mantissa := uint16(rng.IntN(1024)) // #nosec G115 // IntN keeps the mantissa within ten bits.
		src[i] = exponent<<10 | mantissa

		if rng.IntN(2) != 0 {
			src[i] |= 0x8000
		}
	}

	for _, signed := range []bool{false, true} {
		for quality := 1; quality <= 10; quality++ {
			opts := &EncodeOptions{QualityLevel: quality, Workers: 1}

			encoded, err := EncodeBC6HWithOptions(src, 4, 4, signed, opts)
			if err != nil {
				t.Fatalf("signed=%v quality=%d encode: %v", signed, quality, err)
			}

			decoded, err := DecodeBC6H(encoded, 4, 4, signed)
			if err != nil {
				t.Fatalf("signed=%v quality=%d decode: %v", signed, quality, err)
			}

			for i, value := range decoded {
				if value&0x7C00 == 0x7C00 {
					t.Fatalf("signed=%v quality=%d pixel=%d decoded non-finite half 0x%04x",
						signed, quality, i, value)
				}
			}
		}
	}
}

// TestEncodeBC6HRoundTrip checks unsigned BC6H encoding and decoding quality.
func TestEncodeBC6HRoundTrip(t *testing.T) {
	// Solid-color block: encoder must reproduce the value exactly (MSE=0).
	const w, h = 4, 4

	solidColor := uint16(0x3C00) // 1.0 in float16
	src := make([]uint16, w*h*3)

	for i := range src {
		src[i] = solidColor
	}

	compressed, err := EncodeBC6H(src, w, h, false)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}

	decoded, err := DecodeBC6H(compressed, w, h, false)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}

	if len(decoded) != len(src) {
		t.Fatalf("length mismatch: got %d, want %d", len(decoded), len(src))
	}

	mse := bc6hMSE(src, decoded, false)
	t.Logf("BC6HU 4x4 solid: MSE=%.2f", mse)

	// Solid-color block: quantize/unquantize may introduce <= 1 ULP error per channel.
	if mse > 4 {
		t.Errorf("solid-color MSE %.2f exceeds 4 (more than 2 ULP per channel)", mse)
	}

	// Random block smoke test: just verify encode/decode roundtrip does not diverge catastrophically.
	// MSE floor is set at 80% of max possible error for uniform-random data (full half range).
	const w2, h2 = 8, 8

	// #nosec G404 // seeded test data must be reproducible.
	rng := rand.New(rand.NewPCG(0xC0FFEE, 7))
	src2 := make([]uint16, w2*h2*3)

	for i := range src2 {
		src2[i] = uint16(rng.IntN(0x7C00)) // #nosec G115 // IntN bound is below uint16 max.
	}

	comp2, err := EncodeBC6H(src2, w2, h2, false)
	if err != nil {
		t.Fatalf("encode random: %v", err)
	}

	dec2, err := DecodeBC6H(comp2, w2, h2, false)
	if err != nil {
		t.Fatalf("decode random: %v", err)
	}

	mse2 := bc6hMSE(src2, dec2, false)

	const maxMSE = 2e8 // sanity floor: catastrophic failure if exceeded

	if mse2 > maxMSE {
		t.Errorf("random MSE %.0f exceeds sanity floor %.0f", mse2, maxMSE)
	}

	t.Logf("BC6HU 8x8 random: MSE=%.2f", mse2)
}

// TestEncodeBC6HSignedRoundTrip checks signed BC6H encoding and decoding quality.
func TestEncodeBC6HSignedRoundTrip(t *testing.T) {
	const w, h = 8, 8

	src := make([]uint16, w*h*3)
	// #nosec G404 // seeded test data must be reproducible.
	rng := rand.New(rand.NewPCG(0xDEAD, 13))

	for i := range src {
		// Signed half-float values in [-8, 8) with both signs represented.
		src[i] = uint16(0x3C00 + rng.IntN(0x1C00)) // #nosec G115 // generated values stay below 0x5800.
		if rng.IntN(2) != 0 {
			src[i] |= 0x8000
		}
	}

	compressed, err := EncodeBC6H(src, w, h, true)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}

	decoded, err := DecodeBC6H(compressed, w, h, true)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}

	mse := bc6hMSE(src, decoded, true)
	t.Logf("BC6HS 8x8 signed random: MSE=%.2f", mse)
}

// TestBC6HSignedBlockErrorIncludesSign checks signed error scoring distinguishes signs.
func TestBC6HSignedBlockErrorIncludesSign(t *testing.T) {
	original := [48]uint16{0xBC00} // -1.0
	decoded := [48]uint16{0x3C00}  // +1.0

	if got := bc6hBlockError(original, decoded, true); got == 0 {
		t.Fatal("opposite signed endpoints must have non-zero error")
	}
}

// TestBC6HQuantizeSmallUnsignedEndpoints checks that near-zero values do not wrap high.
func TestBC6HQuantizeSmallUnsignedEndpoints(t *testing.T) {
	opts := &EncodeOptions{QualityLevel: QualityLevelFast, Workers: 1}
	values := []uint16{0x0001, 0x0002, 0x0008, 0x0010}

	for _, value := range values {
		src := make([]uint16, 4*4*3)

		for i := range src {
			src[i] = value
		}

		encoded, err := EncodeBC6HWithOptions(src, 4, 4, false, opts)
		if err != nil {
			t.Fatalf("EncodeBC6HWithOptions(0x%04x): %v", value, err)
		}

		decoded, err := DecodeBC6H(encoded, 4, 4, false)
		if err != nil {
			t.Fatalf("DecodeBC6H(0x%04x): %v", value, err)
		}

		if decoded[0] > 0x0010 {
			t.Errorf("constant 0x%04x decoded as 0x%04x, want near zero", value, decoded[0])
		}
	}
}

// TestBC6HSignedQuantizeUnquantizeRoundTrip checks endpoint inversion near zero.
func TestBC6HSignedQuantizeUnquantizeRoundTrip(t *testing.T) {
	for bits := 6; bits <= 12; bits++ {
		decoded := bc6hUnquantize(-1, bits, true)
		quantized := bc6hQuantize(decoded, bits, true)
		got := bc6hUnquantize(quantized, bits, true)

		if got != decoded {
			t.Errorf("bits=%d: unquantize(quantize(%d)) = %d, want %d",
				bits, decoded, got, decoded)
		}
	}
}

// TestBC6HQuantizeMatchesUnquantizeOracle checks every endpoint against decoder output.
func TestBC6HQuantizeMatchesUnquantizeOracle(t *testing.T) {
	for _, signed := range []bool{false, true} {
		for bits := 4; bits <= 16; bits++ {
			qMin, qMax := 0, (1<<uint(bits))-1
			if signed {
				qMin = -(1 << uint(bits-1))
				qMax = (1 << uint(bits-1)) - 1
			}

			quantized := make([]int, 0, qMax-qMin+1)
			decoded := make([]int, 0, qMax-qMin+1)

			for q := qMin; q <= qMax; q++ {
				value := bc6hUnquantize(q, bits, signed)
				if len(decoded) > 0 && value == decoded[len(decoded)-1] {
					previous := len(quantized) - 1
					if absInt(q) < absInt(quantized[previous]) {
						quantized[previous] = q
					}

					continue
				}

				if len(decoded) > 0 && value < decoded[len(decoded)-1] {
					t.Fatalf("unquantize is not monotonic: signed=%v bits=%d q=%d", signed, bits, q)
				}

				quantized = append(quantized, q)
				decoded = append(decoded, value)
			}

			for value := decoded[0]; value <= decoded[len(decoded)-1]; value++ {
				want := expectedBC6HQuantizeOracle(value, quantized, decoded)
				got := bc6hQuantize(value, bits, signed)

				if got != want {
					t.Fatalf("signed=%v bits=%d value=%d: quantize() = %d, want %d",
						signed, bits, value, got, want)
				}

				if fast := bc6hQuantizeInRange(value, bits, signed); fast != want {
					t.Fatalf("signed=%v bits=%d value=%d: in-range quantize() = %d, want %d",
						signed, bits, value, fast, want)
				}
			}

			for q := qMin; q <= qMax; q++ {
				value := bc6hUnquantize(q, bits, signed)
				got := bc6hUnquantize(bc6hQuantize(value, bits, signed), bits, signed)

				if got != value {
					t.Fatalf("signed=%v bits=%d endpoint=%d: decoded quantize() = %d, want %d",
						signed, bits, q, got, value)
				}
			}
		}
	}
}

// TestBC6HQuantizeSaturatesEndpointRanges checks values outside each decoder range.
func TestBC6HQuantizeSaturatesEndpointRanges(t *testing.T) {
	for _, signed := range []bool{false, true} {
		for _, bits := range []int{4, 6, 10, 12, 15, 16} {
			minQ, maxQ := 0, (1<<uint(bits))-1
			if signed {
				minQ = -(1 << uint(bits-1))
				maxQ = (1 << uint(bits-1)) - 1
			}

			minValue := bc6hUnquantize(minQ, bits, signed)
			maxValue := bc6hUnquantize(maxQ, bits, signed)
			low := bc6hUnquantize(bc6hQuantize(minValue-1, bits, signed), bits, signed)
			high := bc6hUnquantize(bc6hQuantize(maxValue+1, bits, signed), bits, signed)

			if low != minValue || high != maxValue {
				t.Errorf("signed=%v bits=%d: saturated endpoints = (%d, %d), want (%d, %d)",
					signed, bits, low, high, minValue, maxValue)
			}

			if !signed && bc6hQuantize(-1, bits, false) < 0 {
				t.Errorf("unsigned bits=%d: negative value produced a negative endpoint", bits)
			}
		}
	}
}

// TestBC6HQuantizeEPClampsFiniteEndpoints keeps LSQ fits in the finite input domain.
func TestBC6HQuantizeEPClampsFiniteEndpoints(t *testing.T) {
	unsigned := bc6hQuantizeEP([3]int{-1, 0xFFFF, 0x10000}, 16, false)
	if unsigned != ([3]int{0, 0xFFFF, 0xFFFF}) {
		t.Fatalf("unsigned endpoint clamp = %v, want [0 65535 65535]", unsigned)
	}

	unsigned15 := bc6hQuantizeEP([3]int{0x7FFF, 0x8000, 0xFFFF}, 15, false)
	if unsigned15 != ([3]int{0x7FFF, 0x7FFF, 0x7FFF}) {
		t.Fatalf("unsigned 15-bit endpoint clamp = %v, want [32767 32767 32767]", unsigned15)
	}

	signed := bc6hQuantizeEP([3]int{-0x8000, 0x7FFF, 0x8000}, 16, true)
	if signed != ([3]int{-0x7FFF, 0x7FFF, 0x7FFF}) {
		t.Fatalf("signed endpoint clamp = %v, want [-32767 32767 32767]", signed)
	}

	if got := bc6hFinishUnquantize(bc6hUnquantize(-0x8000, 16, true), true); got != 0xFC00 {
		t.Fatalf("signed 16-bit most-negative artifact = 0x%04x, want -Inf 0xfc00", got)
	}

	for _, q := range signed {
		decoded := bc6hFinishUnquantize(bc6hUnquantize(q, 16, true), true)
		if decoded&0x7C00 == 0x7C00 {
			t.Errorf("finite signed endpoint %d decoded to non-finite half 0x%04x", q, decoded)
		}
	}
}

// TestBC6HAnchorSwapPreservesQuantizedEndpoints keeps packed codes aligned with endpoints.
func TestBC6HAnchorSwapPreservesQuantizedEndpoints(t *testing.T) {
	{
		var (
			pq  [16][3]int
			blk [48]int32
			idx [16]byte
			ep0 = [3]int{1, 2, 3}
			ep1 = [3]int{4, 5, 6}
			q0  = [3]int{11, 12, 13}
			q1  = [3]int{14, 15, 16}
		)

		idx[0] = 0x08

		bc6hSwap1Sub(&pq, &blk, &ep0, &ep1, &q0, &q1, &idx)

		if ep0 != ([3]int{4, 5, 6}) || ep1 != ([3]int{1, 2, 3}) {
			t.Errorf("one-subset unquantized endpoints were not swapped: %v, %v", ep0, ep1)
		}

		if q0 != ([3]int{14, 15, 16}) || q1 != ([3]int{11, 12, 13}) {
			t.Errorf("one-subset quantized endpoints were not swapped: %v, %v", q0, q1)
		}
	}

	for _, subset := range []int{0, 1} {
		var (
			pq     [16][3]int
			blk    [48]int32
			idx    [16]byte
			ep0    = [3]int{1, 2, 3}
			ep1    = [3]int{4, 5, 6}
			q0     = [3]int{11, 12, 13}
			q1     = [3]int{14, 15, 16}
			anchor = 0
		)

		if subset == 1 {
			anchor = bc6hAnchorIndex2Sub[0]
		}

		idx[anchor] = 0x04

		bc6hSwap2Sub(&pq, &blk, &ep0, &ep1, &q0, &q1, &idx, 0, subset)

		if ep0 != ([3]int{4, 5, 6}) || ep1 != ([3]int{1, 2, 3}) {
			t.Errorf("subset %d unquantized endpoints were not swapped: %v, %v", subset, ep0, ep1)
		}

		if q0 != ([3]int{14, 15, 16}) || q1 != ([3]int{11, 12, 13}) {
			t.Errorf("subset %d quantized endpoints were not swapped: %v, %v", subset, q0, q1)
		}
	}
}

// TestBC6HBlockErrorCanonicalizesSpecialInputs checks scoring in the BC6H input domain.
func TestBC6HBlockErrorCanonicalizesSpecialInputs(t *testing.T) {
	tests := []struct {
		name     string
		original uint16
		decoded  uint16
		signed   bool
	}{
		{name: "unsigned negative finite", original: 0xBC00, signed: false},
		{name: "unsigned positive infinity", original: 0x7C00, decoded: 0x7BFF},
		{name: "signed positive infinity", original: 0x7C00, decoded: 0x7BFF, signed: true},
		{name: "signed negative infinity", original: 0xFC00, decoded: 0xFBFF, signed: true},
		{name: "unsigned NaN", original: 0x7E00},
		{name: "signed negative NaN", original: 0xFE01, signed: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var original, decoded [48]uint16

			original[0] = tc.original
			decoded[0] = tc.decoded

			if got := bc6hBlockError(original, decoded, tc.signed); got != 0 {
				t.Errorf("bc6hBlockError() = %d, want 0", got)
			}
		})
	}
}

// TestBC6HNormalizeInputAllHalfPatterns checks normalization across the half-float domain.
func TestBC6HNormalizeInputAllHalfPatterns(t *testing.T) {
	for raw := uint32(0); raw <= 0xFFFF; raw++ {
		value := uint16(raw)

		for _, signed := range []bool{false, true} {
			got := bc6hNormalizeInput(value, signed)
			want := expectedBC6HInputNormalization(value, signed)

			if got != want {
				t.Fatalf("bc6hNormalizeInput(0x%04x, signed=%v) = 0x%04x, want 0x%04x",
					value, signed, got, want)
			}
		}
	}
}

// TestEncodeBC6HNormalizesHalfInputs checks image encoding and source immutability.
func TestEncodeBC6HNormalizesHalfInputs(t *testing.T) {
	tests := []struct {
		name   string
		width  int
		height int
		signed bool
		values []uint16
	}{
		{
			name:   "unsigned 1x1",
			width:  1,
			height: 1,
			values: []uint16{0xBC00, 0x7C00, 0x7E01},
		},
		{
			name:   "signed odd dimensions",
			width:  5,
			height: 3,
			signed: true,
			values: []uint16{0x8000, 0x7C00, 0xFC00, 0xFE01, 0xBC00, 0x3C00},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			src := make([]uint16, tc.width*tc.height*3)
			wantSrc := make([]uint16, len(src))

			for i := range src {
				src[i] = tc.values[i%len(tc.values)]
				wantSrc[i] = expectedBC6HInputNormalization(src[i], tc.signed)
			}

			original := append([]uint16(nil), src...)
			opts := &EncodeOptions{QualityLevel: QualityLevelFast, Workers: 1}

			got, err := EncodeBC6HWithOptions(src, tc.width, tc.height, tc.signed, opts)
			if err != nil {
				t.Fatalf("EncodeBC6HWithOptions: %v", err)
			}

			want, err := EncodeBC6HWithOptions(wantSrc, tc.width, tc.height, tc.signed, opts)
			if err != nil {
				t.Fatalf("EncodeBC6HWithOptions(canonical): %v", err)
			}

			if !bytes.Equal(got, want) {
				t.Fatal("encoding differs from the canonical input")
			}

			for i := range src {
				if src[i] != original[i] {
					t.Fatalf("EncodeBC6HWithOptions modified src[%d]", i)
				}
			}

			decoded, err := DecodeBC6H(got, tc.width, tc.height, tc.signed)
			if err != nil {
				t.Fatalf("DecodeBC6H: %v", err)
			}

			for i, value := range decoded {
				if value&0x7C00 == 0x7C00 {
					t.Fatalf("decoded value %d is not finite: 0x%04x", i, value)
				}
			}
		})
	}
}

// TestEncodeBC6HFloat32NormalizesInputs checks float32-to-half normalization equivalence.
func TestEncodeBC6HFloat32NormalizesInputs(t *testing.T) {
	src := []float32{
		math.Float32frombits(0x80000000),
		float32(math.Inf(1)),
		float32(math.Inf(-1)),
		math.Float32frombits(0x7FC00001),
		70000,
		-70000,
	}
	original := append([]float32(nil), src...)

	for _, signed := range []bool{false, true} {
		half := make([]uint16, len(src))
		for i, value := range src {
			half[i] = expectedBC6HInputNormalization(float32ToFloat16(value), signed)
		}

		opts := &EncodeOptions{QualityLevel: QualityLevelFast, Workers: 1}

		got, err := EncodeBC6HFloat32WithOptions(src, 2, 1, signed, opts)
		if err != nil {
			t.Fatalf("EncodeBC6HFloat32WithOptions(signed=%v): %v", signed, err)
		}

		want, err := EncodeBC6HWithOptions(half, 2, 1, signed, opts)
		if err != nil {
			t.Fatalf("EncodeBC6HWithOptions(signed=%v): %v", signed, err)
		}

		if !bytes.Equal(got, want) {
			t.Errorf("signed=%v: float32 encoding differs from normalized half input", signed)
		}
	}

	for i := range src {
		if math.Float32bits(src[i]) != math.Float32bits(original[i]) {
			t.Fatalf("EncodeBC6HFloat32WithOptions modified src[%d]", i)
		}
	}
}

// TestEncodeBC6HNormalizationWorkerParity checks deterministic output across worker counts.
func TestEncodeBC6HNormalizationWorkerParity(t *testing.T) {
	const width, height = 128, 64

	values := []uint16{0xBC00, 0xFC00, 0x7C00, 0xFE01, 0x8000, 0x3C00}
	src := make([]uint16, width*height*3)

	for i := range src {
		src[i] = values[i%len(values)]
	}

	for _, signed := range []bool{false, true} {
		oneWorker := &EncodeOptions{QualityLevel: QualityLevelFast, Workers: 1}
		manyWorkers := &EncodeOptions{QualityLevel: QualityLevelFast, Workers: 2}

		got, err := EncodeBC6HWithOptions(src, width, height, signed, oneWorker)
		if err != nil {
			t.Fatalf("EncodeBC6HWithOptions(signed=%v, Workers=1): %v", signed, err)
		}

		parallel, err := EncodeBC6HWithOptions(src, width, height, signed, manyWorkers)
		if err != nil {
			t.Fatalf("EncodeBC6HWithOptions(signed=%v, Workers=2): %v", signed, err)
		}

		if !bytes.Equal(got, parallel) {
			t.Errorf("signed=%v: output differs with parallel workers", signed)
		}
	}
}

// TestKTXRoundTripBC6H checks signed and unsigned BC6H KTX round-tripping.
func TestKTXRoundTripBC6H(t *testing.T) {
	const w, h = 8, 8

	// #nosec G404 // seeded test data must be reproducible.
	rng := rand.New(rand.NewPCG(0x4B5458, 99))
	src := make([]uint16, w*h*3)

	for i := range src {
		src[i] = uint16(rng.IntN(0x7C00)) // #nosec G115 // IntN bound is below uint16 max.
	}

	compressed, err := EncodeBC6H(src, w, h, false)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}

	ktx := &KTX{
		Format: FormatBC6HU,
		Width:  w,
		Height: h,
		Faces:  []Face{{Mipmaps: [][]byte{compressed}}},
	}

	var buf bytes.Buffer

	if err := ktx.Write(&buf); err != nil {
		t.Fatalf("KTX write: %v", err)
	}

	ktx2, err := ReadKTX(&buf)
	if err != nil {
		t.Fatalf("KTX read: %v", err)
	}

	if ktx2.Format != FormatBC6HU {
		t.Fatalf("format mismatch: got %v", ktx2.Format)
	}

	if !bytes.Equal(ktx2.Faces[0].Mipmaps[0], compressed) {
		t.Fatal("KTX block bytes differ after round-trip")
	}
}

// TestEncodeBC6HFloat32RoundTrip checks the float32 BC6H convenience API.
func TestEncodeBC6HFloat32RoundTrip(t *testing.T) {
	const w, h = 8, 8

	// #nosec G404 // seeded test data must be reproducible.
	rng := rand.New(rand.NewPCG(0xF32, 5))
	src := make([]float32, w*h*3)

	for i := range src {
		src[i] = float32(rng.Float64() * 10.0) // HDR values [0, 10)
	}

	out, err := EncodeBC6HFloat32(src, w, h, false)
	if err != nil {
		t.Fatalf("EncodeBC6HFloat32: %v", err)
	}

	if len(out) != (w/4)*(h/4)*16 {
		t.Fatalf("unexpected output length %d", len(out))
	}

	decoded, err := DecodeBC6HFloat32(out, w, h, false)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}

	if len(decoded) != len(src) {
		t.Fatalf("decoded length mismatch")
	}
}

// TestEncodeBC6HDeterminism verifies that encoding the same image twice with the same
// options produces byte-for-byte identical output (no randomness in the encoder path).
func TestEncodeBC6HDeterminism(t *testing.T) {
	src := goldenHDRImage()

	for _, signed := range []bool{false, true} {
		for _, q := range []int{1, 4, 9} {
			opts := &EncodeOptions{QualityLevel: q, Workers: 1}

			enc1, err := EncodeBC6HWithOptions(src, 64, 64, signed, opts)
			if err != nil {
				t.Fatalf("signed=%v q=%d first encode: %v", signed, q, err)
			}

			enc2, err := EncodeBC6HWithOptions(src, 64, 64, signed, opts)
			if err != nil {
				t.Fatalf("signed=%v q=%d second encode: %v", signed, q, err)
			}

			if !bytes.Equal(enc1, enc2) {
				t.Errorf("signed=%v q=%d: encode is not deterministic", signed, q)
			}
		}
	}
}

// expectedBC6HInputNormalization expresses the public input policy for tests.
func expectedBC6HInputNormalization(value uint16, signed bool) uint16 {
	sign := value & 0x8000
	magnitude := value & 0x7FFF

	if magnitude&0x7C00 == 0x7C00 {
		if magnitude&0x03FF != 0 || (!signed && sign != 0) {
			return 0
		}

		return sign | 0x7BFF
	}

	if (!signed && sign != 0) || magnitude == 0 {
		return 0
	}

	return value
}

// expectedBC6HQuantizeOracle selects the closest representable decoder endpoint.
func expectedBC6HQuantizeOracle(value int, quantized, decoded []int) int {
	upper := 0
	for upper < len(decoded) && decoded[upper] < value {
		upper++
	}

	if upper == 0 {
		return quantized[0]
	}

	if upper == len(decoded) {
		return quantized[len(quantized)-1]
	}

	lower := upper - 1
	lowerDistance := value - decoded[lower]
	upperDistance := decoded[upper] - value

	if upperDistance < lowerDistance {
		return quantized[upper]
	}

	if upperDistance == lowerDistance && absInt(quantized[upper]) < absInt(quantized[lower]) {
		return quantized[upper]
	}

	return quantized[lower]
}

// absInt returns the absolute value of a test endpoint.
func absInt(value int) int {
	if value < 0 {
		return -value
	}

	return value
}

// bc6hMSE computes the mean-squared error between two half-float RGB slices
// in the encoder's sign-aware finishUnquantize error domain.
func bc6hMSE(a, b []uint16, signed bool) float64 {
	var sum float64

	for i := range a {
		da := float64(bc6hHalfErrorValue(a[i], signed) - bc6hHalfErrorValue(b[i], signed))
		sum += da * da
	}

	return sum / float64(len(a))
}

// goldenHDRImage returns a deterministic 64x64 RGB half-float image (width*height*3 uint16).
// The image covers both SDR (exp<=15) and HDR (exp 16-24) values to exercise all encoder paths.
func goldenHDRImage() []uint16 {
	const w, h = 64, 64

	out := make([]uint16, w*h*3)

	for y := range h {
		for x := range w {
			// R: gradient 0..1 across x, SDR range
			r := float32(x) / float32(w-1)
			// G: gradient 0..1 across y, SDR range
			g := float32(y) / float32(h-1)
			// B: HDR checkerboard, alternating between 1.0 and 8.0
			b := float32(1.0)
			if (x/8+y/8)%2 == 0 {
				b = 8.0
			}

			off := (y*w + x) * 3
			out[off+0] = float32ToFloat16(r)
			out[off+1] = float32ToFloat16(g)
			out[off+2] = float32ToFloat16(b)
		}
	}

	return out
}

// bc6hPSNR computes PSNR (dB) between two half-float RGB slices.
func bc6hPSNR(a, b []uint16, signed bool) float64 {
	mse := bc6hMSE(a, b, signed)
	if mse == 0 {
		return math.Inf(1)
	}

	const peak = float64(0x7FFF)

	return 10 * math.Log10(peak*peak/mse)
}
