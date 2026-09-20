// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/bcn

package bcn

import (
	"bytes"
	"image"
	"image/color"
	"testing"
)

// TestBC45AlphaCandidateLimit checks that repeated candidate passes leave the block unchanged.
func TestBC45AlphaCandidateLimit(t *testing.T) {
	samples := [16]uint8{7, 52, 68, 197, 246, 8, 87, 186, 45, 33, 198, 116, 129, 64, 77, 12}

	var signed [16]int

	for i, value := range samples {
		signed[i] = snormFromU8(value)
	}

	presetLSQ := qualitySettingsFromLevel(QualityLevelBalanced).lsqIters
	wantSigned := encodeSignedAlphaBlock(&signed, 9)

	for _, tries := range []int{10, 64, 512} {
		if got := encodeSignedAlphaBlock(&signed, tries); got != wantSigned {
			t.Errorf("signed, %d tries: got %x, want %x", tries, got, wantSigned)
		}

		for _, lsqIters := range []int{0, presetLSQ} {
			want := encodeAlphaBlock(samples, 9, lsqIters)
			if got := encodeAlphaBlock(samples, tries, lsqIters); got != want {
				t.Errorf("unsigned, %d tries, LSQ %d: got %x, want %x", tries, lsqIters, got, want)
			}
		}
	}
}

// TestBC4RoundTrip checks BC4 encoding and decoding of a single-channel image.
func TestBC4RoundTrip(t *testing.T) {
	img := SolidImage(8, 8, color.NRGBA{R: 10, G: 20, B: 30, A: 255})

	data, _, _, err := EncodeImageWithOptions(img, FormatBC4, &EncodeOptions{QualityLevel: QualityLevelBalanced})
	if err != nil {
		t.Fatalf("encode: %v", err)
	}

	decoded, err := DecodeImage(data, 8, 8, FormatBC4)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}

	for i := 0; i < len(decoded.Pix); i += 4 {
		if absDiffU8(decoded.Pix[i], img.Pix[i]) > 6 {
			t.Fatalf("bc4 mismatch")
		}
	}
}

// TestBC5RoundTrip checks BC5 encoding and decoding of a two-channel image.
func TestBC5RoundTrip(t *testing.T) {
	img := SolidImage(8, 8, color.NRGBA{R: 10, G: 200, B: 30, A: 255})

	data, _, _, err := EncodeImageWithOptions(img, FormatBC5, &EncodeOptions{QualityLevel: QualityLevelBalanced})
	if err != nil {
		t.Fatalf("encode: %v", err)
	}

	decoded, err := DecodeImage(data, 8, 8, FormatBC5)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}

	for i := 0; i < len(decoded.Pix); i += 4 {
		if absDiffU8(decoded.Pix[i], img.Pix[i]) > 6 || absDiffU8(decoded.Pix[i+1], img.Pix[i+1]) > 6 {
			t.Fatalf("bc5 mismatch")
		}
	}
}

// TestDDSBC4BC5 checks DDS read and write support for BC4 and BC5.
func TestDDSBC4BC5(t *testing.T) {
	img := SolidImage(8, 8, color.NRGBA{R: 100, G: 150, B: 200, A: 255})

	dds, err := EncodeDDSWithOptions([]image.Image{img}, FormatBC4, &EncodeOptions{QualityLevel: QualityLevelFast})
	if err != nil {
		t.Fatalf("encode dds: %v", err)
	}

	buf := &bytes.Buffer{}
	if err := dds.Write(buf); err != nil {
		t.Fatalf("write dds: %v", err)
	}

	read, err := ReadDDS(bytes.NewReader(buf.Bytes()))
	if err != nil {
		t.Fatalf("read dds: %v", err)
	}

	if read.Format != FormatBC4 {
		t.Fatalf("expected bc4")
	}
}

// TestBC4SDecodeSpecialPalette checks signed BC4's palette when endpoints are ordered.
func TestBC4SDecodeSpecialPalette(t *testing.T) {
	var block [8]byte

	block[0] = 0xC0 // int8(-64)
	block[1] = 0x40 // int8(64)

	var indices uint64

	for i := range 16 {
		indices |= uint64(i%8) << (3 * i)
	}

	putAlphaIndices(block[2:], indices)

	got := decodeSignedAlphaBlock(block[:])
	want := [16]int{-64, 64, -38, -13, 13, 38, -127, 127, -64, 64, -38, -13, 13, 38, -127, 127}

	if got != want {
		t.Fatalf("signed palette = %v, want %v", got, want)
	}

	rgba, err := DecodeBC4S(block[:], 4, 4)
	if err != nil {
		t.Fatalf("DecodeBC4S: %v", err)
	}

	for i, value := range [8]byte{63, 192, 89, 114, 141, 166, 0, 255} {
		pixel := rgba[i*4 : i*4+4]
		if got := [4]byte(pixel); got != [4]byte{value, value, value, 255} {
			t.Fatalf("pixel %d = %v, want {%d %d %d 255}", i, got, value, value, value)
		}
	}
}

// TestBC4SDecodeClampsNegativeOneEndpoint checks SNORM decoding at the -1 endpoint.
func TestBC4SDecodeClampsNegativeOneEndpoint(t *testing.T) {
	block := [8]byte{0x80, 0x7F} // int8(-128), int8(127)
	if got := decodeSignedAlphaBlock(block[:]); got[0] != -127 {
		t.Fatalf("endpoint = %d, want -127", got[0])
	}
}

// TestBC4SBC5SRoundTrip checks encoding and decoding of signed BC4 and BC5.
func TestBC4SBC5SRoundTrip(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 8, 8))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i] = 128
		img.Pix[i+1] = 128
		img.Pix[i+3] = 255
	}

	for _, format := range []Format{FormatBC4S, FormatBC5S} {
		data, _, _, err := EncodeImageWithOptions(img, format, &EncodeOptions{QualityLevel: QualityLevelBalanced})
		if err != nil {
			t.Fatalf("encode %s: %v", format, err)
		}

		decoded, err := DecodeImage(data, 8, 8, format)
		if err != nil {
			t.Fatalf("decode %s: %v", format, err)
		}

		for i := 0; i < len(decoded.Pix); i += 4 {
			if decoded.Pix[i] != 128 || (format == FormatBC5S && decoded.Pix[i+1] != 128) {
				t.Fatalf("%s pixel %d = %v, want normalized zero", format, i/4, decoded.Pix[i:i+4])
			}
		}
	}
}

// TestDDSBC4SBC5S checks DDS read and write support for signed BC4 and BC5.
func TestDDSBC4SBC5S(t *testing.T) {
	img := SolidImage(4, 4, color.NRGBA{R: 128, G: 128, A: 255})
	for _, format := range []Format{FormatBC4S, FormatBC5S} {
		dds, err := EncodeDDS(img, format)
		if err != nil {
			t.Fatalf("encode %s: %v", format, err)
		}

		var buf bytes.Buffer

		if err := dds.Write(&buf); err != nil {
			t.Fatalf("write %s: %v", format, err)
		}

		read, err := ReadDDS(&buf)
		if err != nil {
			t.Fatalf("read %s: %v", format, err)
		}

		if read.Format != format {
			t.Fatalf("format = %s, want %s", read.Format, format)
		}
	}
}
