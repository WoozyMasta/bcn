// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/bcn

package bcn

import (
	"bytes"
	"encoding/binary"
	"math"
	"testing"
)

// rgbWeightsBenchmarkSink prevents fixedRGBWeights calls from being optimized away.
var rgbWeightsBenchmarkSink rgbWeightsFP

// TestFixedRGBWeightsDomain checks sanitization and normalization at float64 boundaries.
func TestFixedRGBWeightsDomain(t *testing.T) {
	nan := math.NaN()
	largest := math.MaxFloat64
	subnormal := math.SmallestNonzeroFloat64
	tests := []struct {
		name   string
		input  RGBWeights
		want   rgbWeightsFP
		active bool
	}{
		{
			name: "nan is ignored", input: RGBWeights{R: nan, G: 1, B: 1},
			want: rgbWeightsFP{g: 512, b: 512}, active: true,
		},
		{
			name: "positive infinity is ignored", input: RGBWeights{R: math.Inf(1), G: 1, B: 1},
			want: rgbWeightsFP{g: 512, b: 512}, active: true,
		},
		{
			name: "negative infinity is ignored", input: RGBWeights{R: math.Inf(-1), G: 1, B: 0},
			want: rgbWeightsFP{g: 1024}, active: true,
		},
		{name: "signed zero", input: RGBWeights{R: math.Copysign(0, -1), G: 0, B: 0}},
		{
			name: "negative values are zero", input: RGBWeights{R: -1, G: 2, B: 1},
			want: rgbWeightsFP{g: 683, b: 341}, active: true,
		},
		{name: "all zero", input: RGBWeights{}},
		{name: "all negative", input: RGBWeights{R: -1, G: -2, B: -3}},
		{
			name: "maximum finite values", input: RGBWeights{R: largest, G: largest},
			want: rgbWeightsFP{r: 512, g: 512}, active: true,
		},
		{name: "subnormal", input: RGBWeights{R: subnormal}, want: rgbWeightsFP{r: 1024}, active: true},
		{
			name: "smallest fast-path denominator", input: RGBWeights{R: minRGBWeightSum},
			want: rgbWeightsFP{r: 1024}, active: true,
		},
		{
			name: "mixed magnitudes", input: RGBWeights{R: largest, G: subnormal, B: 1},
			want: rgbWeightsFP{r: 1024}, active: true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := fixedRGBWeights(test.input.R, test.input.G, test.input.B)
			if got != test.want {
				t.Fatalf("fixedRGBWeights(%v) = %+v, want %+v", test.input, got, test.want)
			}

			if got.r < 0 || got.g < 0 || got.b < 0 {
				t.Fatalf("fixedRGBWeights(%v) returned negative weights: %+v", test.input, got)
			}

			if !test.active {
				return
			}

			sum := int64(got.r) + int64(got.g) + int64(got.b)
			if delta := sum - 1024; delta < -1 || delta > 1 {
				t.Fatalf("normalized weight sum = %d, want approximately 1024", sum)
			}
		})
	}
}

// TestFixedRGBWeightsScaleInvariance preserves relative weight semantics.
func TestFixedRGBWeightsScaleInvariance(t *testing.T) {
	want := fixedRGBWeights(1, 2, 1)
	for _, scale := range []float64{0.125, 0.5, 2, 8, 1024} {
		got := fixedRGBWeights(scale, 2*scale, scale)
		if got != want {
			t.Errorf("scale %g produced %+v, want %+v", scale, got, want)
		}
	}
}

// TestExplicitRGBWeightsPublicEncoders checks weighted error against decoded output.
func TestExplicitRGBWeightsPublicEncoders(t *testing.T) {
	var (
		source [64]byte
		block  [16]rgba8
	)

	for i := range block {
		px := rgba8{
			r: uint8(24 + i*11),
			g: uint8(32 + i*9),
			b: uint8(40 + i*7),
			a: 255,
		}
		block[i] = px
		source[4*i] = px.r
		source[4*i+1] = px.g
		source[4*i+2] = px.b
		source[4*i+3] = px.a
	}

	// BC2 currently packs indices with default weights; check its actual error against
	// the custom-weight lower bound and leave exact index semantics to T17.
	weights := &RGBWeights{R: 1, G: 2, B: 3}
	options := &EncodeOptions{QualityLevel: QualityLevelFast, Workers: 1, RGBWeights: weights}
	formats := []struct {
		name              string
		encode            func([]byte, int, int, *EncodeOptions) ([]byte, error)
		decode            func([]byte, int, int) ([]byte, error)
		offset            int
		requireExactError bool
	}{
		{name: "BC1", encode: EncodeBC1WithOptions, decode: DecodeBC1, offset: 0, requireExactError: true},
		{name: "BC2", encode: EncodeBC2WithOptions, decode: DecodeBC2, offset: 8},
		{name: "BC3", encode: EncodeBC3WithOptions, decode: DecodeBC3, offset: 8, requireExactError: true},
	}

	w := fixedRGBWeights(weights.R, weights.G, weights.B)

	for _, format := range formats {
		t.Run(format.name, func(t *testing.T) {
			encoded, err := format.encode(source[:], 4, 4, options)
			if err != nil {
				t.Fatal(err)
			}

			decoded, err := format.decode(encoded, 4, 4)
			if err != nil {
				t.Fatal(err)
			}

			c0 := binary.LittleEndian.Uint16(encoded[format.offset : format.offset+2])
			c1 := binary.LittleEndian.Uint16(encoded[format.offset+2 : format.offset+4])

			if c0 <= c1 {
				t.Fatalf("unexpected 3-color endpoint order: c0=%#04x c1=%#04x", c0, c1)
			}

			predicted := bc1BlockErrorScalar(block, c0, c1, false, 0, w, maxBlockErr)
			decodedError := decodedRGBError(source[:], decoded, w)

			if decodedError < 0 || decodedError < predicted || (format.requireExactError && decodedError != predicted) {
				t.Fatalf("decoded weighted error = %d, predicted = %d", decodedError, predicted)
			}

			if *options.RGBWeights != (RGBWeights{R: 1, G: 2, B: 3}) {
				t.Fatalf("encoder changed caller weights: %+v", *options.RGBWeights)
			}
		})
	}
}

// TestExplicitRGBWeightsNormalizeBoundaryValues exercises public encoder weight normalization.
func TestExplicitRGBWeightsNormalizeBoundaryValues(t *testing.T) {
	var source [64]byte

	for i := range source {
		if i%4 == 3 {
			source[i] = 255
		} else {
			source[i] = uint8(i * 3)
		}
	}

	formats := []struct {
		name   string
		encode func([]byte, int, int, *EncodeOptions) ([]byte, error)
	}{
		{name: "BC1", encode: EncodeBC1WithOptions},
		{name: "BC2", encode: EncodeBC2WithOptions},
		{name: "BC3", encode: EncodeBC3WithOptions},
	}
	tests := []struct {
		name  string
		input RGBWeights
		want  RGBWeights
	}{
		{
			name:  "NaN",
			input: RGBWeights{R: math.NaN(), G: 1, B: 1},
			want:  RGBWeights{G: 1, B: 1},
		},
		{
			name:  "positive infinity",
			input: RGBWeights{R: math.Inf(1), G: 1, B: 1},
			want:  RGBWeights{G: 1, B: 1}},
		{
			name:  "negative infinity",
			input: RGBWeights{R: math.Inf(-1), G: 1, B: 0},
			want:  RGBWeights{G: 1},
		},
		{
			name:  "maximum finite values",
			input: RGBWeights{R: math.MaxFloat64, G: math.MaxFloat64},
			want:  RGBWeights{R: 1, G: 1},
		},
		{
			name:  "subnormal",
			input: RGBWeights{R: math.SmallestNonzeroFloat64},
			want:  RGBWeights{R: 1},
		},
	}

	for _, format := range formats {
		for _, test := range tests {
			t.Run(format.name+"/"+test.name, func(t *testing.T) {
				got, err := format.encode(source[:], 4, 4, &EncodeOptions{RGBWeights: &test.input})
				if err != nil {
					t.Fatal(err)
				}

				want, err := format.encode(source[:], 4, 4, &EncodeOptions{RGBWeights: &test.want})
				if err != nil {
					t.Fatal(err)
				}

				if !bytes.Equal(got, want) {
					t.Fatalf("non-finite weight output %x differs from sanitized output %x", got, want)
				}
			})
		}
	}
}

// TestFixedRGBWeightsScoreKernelParity compares scalar and SIMD scores after normalization.
func TestFixedRGBWeightsScoreKernelParity(t *testing.T) {
	var block [16]rgba8

	for i := range block {
		block[i] = rgba8{r: uint8(i * 13), g: uint8(255 - i*9), b: uint8(i * 7), a: 255}
	}

	weights := []RGBWeights{
		{R: math.NaN(), G: 1, B: 1},
		{R: math.Inf(1), G: math.MaxFloat64, B: math.MaxFloat64},
		{R: math.MaxFloat64, G: math.MaxFloat64},
		{R: math.SmallestNonzeroFloat64},
	}
	for _, input := range weights {
		w := fixedRGBWeights(input.R, input.G, input.B)
		got, ok := scoreBC1PaletteASM(&block, 0xF800, 0x07E0, w)
		want := bc1BlockErrorScalar(block, 0xF800, 0x07E0, false, 0, w, maxBlockErr)

		if want < 0 {
			t.Fatalf("scalar score for %+v weights is negative: %d", w, want)
		}

		if ok && got != want {
			t.Fatalf("SIMD score for %+v weights = %d, want %d", w, got, want)
		}
	}
}

// BenchmarkFixedRGBWeights records normal-input normalization cost.
func BenchmarkFixedRGBWeights(b *testing.B) {
	tests := []struct {
		name   string
		weight RGBWeights
	}{
		{name: "default", weight: RGBWeights{R: 0.3, G: 0.6, B: 0.1}},
		{name: "custom", weight: RGBWeights{R: 1, G: 2, B: 3}},
	}

	for _, test := range tests {
		b.Run(test.name, func(b *testing.B) {
			for range b.N {
				rgbWeightsBenchmarkSink = fixedRGBWeights(test.weight.R, test.weight.G, test.weight.B)
			}
		})
	}
}

// decodedRGBError calculates fixed-point RGB SSE for an encoded block's decoded pixels.
func decodedRGBError(source, decoded []byte, weights rgbWeightsFP) int64 {
	var total int64

	for i := 0; i < len(source); i += 4 {
		pixel := rgba8{r: source[i], g: source[i+1], b: source[i+2], a: source[i+3]}
		palette := rgba8{r: decoded[i], g: decoded[i+1], b: decoded[i+2], a: decoded[i+3]}
		total += int64(weightedDist(palette, int32(pixel.r), int32(pixel.g), int32(pixel.b), weights))
	}

	return total
}
