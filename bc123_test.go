// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/bcn

package bcn

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"io"
	"runtime"
	"slices"
	"testing"
)

// TestBC1SolidBlock checks encoding and decoding of a solid BC1 block.
func TestBC1SolidBlock(t *testing.T) {
	c := color.NRGBA{R: 248, G: 252, B: 248, A: 255}
	img := SolidImage(4, 4, c)

	data, _, _, err := EncodeImage(img, FormatBC1)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}

	decoded, err := DecodeImage(data, 4, 4, FormatBC1)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}

	want := rgba8{c.R, c.G, c.B, c.A}

	for i := 0; i < len(decoded.Pix); i += 4 {
		got := rgba8{decoded.Pix[i], decoded.Pix[i+1], decoded.Pix[i+2], decoded.Pix[i+3]}
		if absDiffU8(got.r, want.r) > 12 || absDiffU8(got.g, want.g) > 12 || absDiffU8(got.b, want.b) > 12 ||
			got.a != want.a {
			t.Fatalf("pixel mismatch: got=%v want=%v", got, want)
		}
	}
}

// TestBC2AlphaQuantization checks BC2's explicit 4-bit alpha quantization.
func TestBC2AlphaQuantization(t *testing.T) {
	img := SolidImage(4, 4, color.NRGBA{R: 100, G: 150, B: 200, A: 0})
	for i := range 16 {
		img.Pix[i*4+3] = uint8(i * 17)
	}

	data, _, _, err := EncodeImage(img, FormatBC2)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}

	decoded, err := DecodeImage(data, 4, 4, FormatBC2)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}

	for i := range 16 {
		orig := img.Pix[i*4+3]
		want := (uint16(orig) + 8) / 17 * 17
		got := decoded.Pix[i*4+3]

		if uint16(got) != want {
			t.Fatalf("alpha mismatch at %d: got=%d want=%d", i, got, want)
		}
	}
}

// TestBC3AlphaConstant checks that BC3 preserves a constant alpha block.
func TestBC3AlphaConstant(t *testing.T) {
	img := SolidImage(4, 4, color.NRGBA{R: 10, G: 20, B: 30, A: 200})

	data, _, _, err := EncodeImage(img, FormatBC3)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}

	decoded, err := DecodeImage(data, 4, 4, FormatBC3)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}

	for i := range 16 {
		got := decoded.Pix[i*4+3]
		if got != 200 {
			t.Fatalf("alpha mismatch: got=%d want=200", got)
		}
	}
}

// TestBC3NohqStyle verifies that BC3 preserves B when R is constant (nohq normal map case).
func TestBC3NohqStyle(t *testing.T) {
	// One block: R=0, G and B varying so min/max B should be in the palette.
	img := image.NewNRGBA(image.Rect(0, 0, 4, 4))
	for i := range 16 {
		img.Pix[i*4+0] = 0
		img.Pix[i*4+1] = uint8(i * 17)
		img.Pix[i*4+2] = uint8(255 - i*17)
		img.Pix[i*4+3] = 255
	}

	opts := &EncodeOptions{QualityLevel: QualityLevelFast}

	data, _, _, err := EncodeImageWithOptions(img, FormatBC3, opts)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}

	decoded, err := DecodeImage(data, 4, 4, FormatBC3)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}

	// Input had B from 255 down to 0; decoded block must have non-zero B somewhere.
	maxB := uint8(0)

	for i := range 16 {
		b := decoded.Pix[i*4+2]
		if b > maxB {
			maxB = b
		}
	}

	if maxB == 0 {
		t.Fatalf("BC3 nohq-style roundtrip: B channel is all zero after decode (input had varying B)")
	}
}

// TestBC3NohqStyleMultiBlock verifies that BC3 with QualityLevelBest preserves B for multi-block nohq-style (R=0).
func TestBC3NohqStyleMultiBlock(t *testing.T) {
	const size = 16

	img := image.NewNRGBA(image.Rect(0, 0, size, size))

	for y := range size {
		for x := range size {
			i := y*size + x
			img.Pix[i*4+0] = 0
			img.Pix[i*4+1] = uint8((x * 255) / (size - 1))
			img.Pix[i*4+2] = uint8((y * 255) / (size - 1))
			img.Pix[i*4+3] = 255
		}
	}

	opts := &EncodeOptions{QualityLevel: QualityLevelBest}

	data, w, h, err := EncodeImageWithOptions(img, FormatBC3, opts)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}

	if w != size || h != size {
		t.Fatalf("encode size: got %dx%d", w, h)
	}

	decoded, err := DecodeImage(data, size, size, FormatBC3)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}

	maxB := uint8(0)
	for i := 0; i < size*size*4; i += 4 {
		if decoded.Pix[i+2] > maxB {
			maxB = decoded.Pix[i+2]
		}
	}

	if maxB == 0 {
		t.Fatalf("BC3 nohq-style multi-block (QualityLevelBest): B channel is all zero after decode")
	}
}

// TestDDSRoundTrip checks BCn image encoding and decoding through DDS.
func TestDDSRoundTrip(t *testing.T) {
	img := SolidImage(1, 1, color.NRGBA{R: 180, G: 60, B: 220, A: 255})

	ds, err := EncodeDDS(img, FormatBC1)
	if err != nil {
		t.Fatalf("encode dds: %v", err)
	}

	buf := &bytes.Buffer{}
	if err := ds.Write(buf); err != nil {
		t.Fatalf("write dds: %v", err)
	}

	header, err := ReadDDSHeader(bytes.NewReader(buf.Bytes()))
	if err != nil {
		t.Fatal(err)
	}

	if header.Flags&DDSFlagLinearSize == 0 || header.PitchOrLinearSize != 8 {
		t.Fatalf(
			"expected BC1 linear size of 8 bytes, got %d with flags %#x",
			header.PitchOrLinearSize, header.Flags,
		)
	}

	read, err := ReadDDS(bytes.NewReader(buf.Bytes()))
	if err != nil {
		t.Fatalf("read dds: %v", err)
	}

	if read.Width != 1 || read.Height != 1 || read.Format != FormatBC1 {
		t.Fatalf("dds header mismatch")
	}

	if len(read.Faces) != 1 || len(read.Faces[0].Mipmaps) != 1 {
		t.Fatalf("expected 1 mipmap")
	}

	if len(read.Faces[0].Mipmaps[0]) != len(ds.Faces[0].Mipmaps[0]) {
		t.Fatalf("mipmap size mismatch")
	}

	t.Run("truncated payload", func(t *testing.T) {
		src := bytes.NewReader(buf.Bytes()[:buf.Len()-1])
		if _, err := ReadDDS(src); !errors.Is(err, io.ErrUnexpectedEOF) {
			t.Fatalf("ReadDDS error = %v, want %v", err, io.ErrUnexpectedEOF)
		}

		if want := len(ds.Faces[0].Mipmaps[0]) - 1; src.Len() != want {
			t.Fatalf("unread payload = %d bytes, want %d", src.Len(), want)
		}
	})
}

// TestDDSCubemapMipmaps checks DDS cubemap face and mipmap round-tripping.
func TestDDSCubemapMipmaps(t *testing.T) {
	images := []image.Image{
		SolidImage(7, 7, color.NRGBA{R: 255, G: 0, B: 0, A: 255}),
		SolidImage(7, 7, color.NRGBA{R: 0, G: 255, B: 0, A: 255}),
		SolidImage(7, 7, color.NRGBA{R: 0, G: 0, B: 255, A: 255}),
		SolidImage(7, 7, color.NRGBA{R: 255, G: 255, B: 0, A: 255}),
		SolidImage(7, 7, color.NRGBA{R: 255, G: 0, B: 255, A: 255}),
		SolidImage(7, 7, color.NRGBA{R: 0, G: 255, B: 255, A: 255}),
	}
	opts := &EncodeOptions{GenerateMipmaps: true, QualityLevel: QualityLevelFast}

	ds, err := EncodeDDSWithOptions(images, FormatBC3, opts)
	if err != nil {
		t.Fatalf("encode cubemap: %v", err)
	}

	if len(ds.Faces) != 6 {
		t.Fatalf("expected 6 faces")
	}

	if len(ds.Faces[0].Mipmaps) < 2 {
		t.Fatalf("expected mipmaps")
	}

	buf := &bytes.Buffer{}
	if err := ds.Write(buf); err != nil {
		t.Fatalf("write dds: %v", err)
	}

	header, err := ReadDDSHeader(bytes.NewReader(buf.Bytes()))
	if err != nil {
		t.Fatal(err)
	}

	if header.Flags&DDSFlagLinearSize == 0 || header.PitchOrLinearSize != 64 {
		t.Fatalf(
			"expected BC3 linear size of 64 bytes, got %d with flags %#x",
			header.PitchOrLinearSize, header.Flags,
		)
	}

	read, err := ReadDDS(bytes.NewReader(buf.Bytes()))
	if err != nil {
		t.Fatalf("read dds: %v", err)
	}

	if !read.IsCubemap() {
		t.Fatalf("expected cubemap")
	}

	if len(read.Faces[0].Mipmaps) != len(ds.Faces[0].Mipmaps) {
		t.Fatalf("mipmap count mismatch")
	}
}

// TestDDSParallelMipmapsParity checks parallel row filtering and BC7 tail order.
func TestDDSParallelMipmapsParity(t *testing.T) {
	oldProcs := runtime.GOMAXPROCS(4)

	t.Cleanup(func() { runtime.GOMAXPROCS(oldProcs) })

	tests := []struct {
		name        string
		format      Format
		size, faces int
		quality     int
		srgb        bool
	}{
		{name: "sRGB rows", format: FormatBC1, size: 513, faces: 1, quality: QualityLevelFast, srgb: true},
		{name: "BC7 cube tail", format: FormatBC7, size: 129, faces: 6, quality: QualityLevelBalanced},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			images := make([]image.Image, tt.faces)
			for i := range images {
				img := testMipImage(tt.size, tt.size)
				img.Pix[0] += byte(i) // #nosec G115 // A cubemap has six faces.
				images[i] = img
			}

			opts := EncodeOptions{GenerateMipmaps: true, UseSRGB: tt.srgb, QualityLevel: tt.quality, Workers: 1}

			serial, err := EncodeDDSWithOptions(images, tt.format, &opts)
			if err != nil {
				t.Fatal(err)
			}

			opts.Workers = 0

			parallel, err := EncodeDDSWithOptions(images, tt.format, &opts)
			if err != nil {
				t.Fatal(err)
			}

			if !slices.EqualFunc(serial.Faces, parallel.Faces, func(a, b Face) bool {
				return slices.EqualFunc(a.Mipmaps, b.Mipmaps, bytes.Equal)
			}) {
				t.Fatal("parallel container output differs from serial output")
			}
		})
	}
}

// absDiffU8 returns the absolute difference between two 8-bit values.
func absDiffU8(a, b uint8) uint8 {
	if a > b {
		return a - b
	}

	return b - a
}
