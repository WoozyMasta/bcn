// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/bcn

package bcn

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"testing"
)

// TestStraightAlphaImageConversion checks both encoding and the mip base against draw.Src.
func TestStraightAlphaImageConversion(t *testing.T) {
	rgba := image.NewRGBA(image.Rect(0, 0, 74, 3))
	opaque := image.NewUniform(color.RGBA{R: 37, G: 65, B: 123, A: 255})
	draw.Draw(rgba, rgba.Bounds(), opaque, image.Point{}, draw.Src)
	rgba.SetRGBA(1, 1, color.RGBA{R: 128, A: 128})
	rgba.SetRGBA(36, 2, color.RGBA{R: 64, G: 22, B: 30, A: 96})
	rgba.SetRGBA(68, 2, color.RGBA{})

	red := rgba.SubImage(image.Rect(1, 1, 2, 2)).(*image.RGBA)
	strided := rgba.SubImage(image.Rect(1, 1, 70, 3)).(*image.RGBA)
	nrgba := image.NewNRGBA(image.Rect(0, 0, 2, 2))
	nrgba.SetNRGBA(1, 0, color.NRGBA{R: 31, G: 67, B: 129})

	offsetNRGBA := nrgba.SubImage(image.Rect(1, 0, 2, 2)).(*image.NRGBA)
	rgba64 := image.NewRGBA64(image.Rect(2, -3, 3, -2))
	rgba64.SetRGBA64(2, -3, color.RGBA64{R: 27913, G: 1500, B: 20831, A: 38193})

	for _, test := range []struct {
		name string
		img  image.Image
		pix  []byte
	}{
		{name: "half-alpha red", img: red, pix: red.Pix},
		{name: "tight RGBA", img: rgba, pix: rgba.Pix},
		{name: "strided RGBA", img: strided, pix: strided.Pix},
		{name: "hidden RGB", img: nrgba, pix: nrgba.Pix},
		{name: "offset hidden RGB", img: offsetNRGBA, pix: offsetNRGBA.Pix},
		{name: "RGBA64", img: rgba64, pix: rgba64.Pix},
	} {
		t.Run(test.name, func(t *testing.T) {
			before := bytes.Clone(test.pix)
			bounds := test.img.Bounds()
			want := image.NewNRGBA(image.Rect(0, 0, bounds.Dx(), bounds.Dy()))
			draw.Draw(want, want.Bounds(), test.img, bounds.Min, draw.Src)

			encoded, w, h, err := EncodeImage(test.img, FormatRGBA8)
			if err != nil {
				t.Fatal(err)
			}

			if w != bounds.Dx() || h != bounds.Dy() || !bytes.Equal(encoded, want.Pix) {
				t.Fatalf("EncodeImage = %dx%d %v, want %v", w, h, encoded, want.Pix)
			}

			base := GenerateMipmaps(test.img, false)[0]
			if base.Rect != want.Rect || !bytes.Equal(base.Pix, want.Pix) {
				t.Fatalf("mip base = %v %v, want %v %v", base.Rect, base.Pix, want.Rect, want.Pix)
			}

			if !bytes.Equal(test.pix, before) {
				t.Fatal("source pixels were modified")
			}
		})
	}
}

// TestEncodeImageIntoMatches checks that caller-buffer encoding matches allocation APIs.
func TestEncodeImageIntoMatches(t *testing.T) {
	// 18x14 is not a multiple of 4, exercising edge-block replication.
	img := intoGradient(18, 14)
	opts := &EncodeOptions{QualityLevel: QualityLevelFast}

	for _, format := range []Format{FormatBC1, FormatBC3} {
		want, w, h, err := EncodeImageWithOptions(img, format, opts)
		if err != nil {
			t.Fatalf("EncodeImageWithOptions(%v): %v", format, err)
		}

		got, gw, gh, err := EncodeImageInto(nil, img, format, opts)
		if err != nil {
			t.Fatalf("EncodeImageInto(%v): %v", format, err)
		}

		if gw != w || gh != h {
			t.Fatalf("dims %dx%d != %dx%d", gw, gh, w, h)
		}

		if !bytes.Equal(got, want) {
			t.Fatalf("format %v: EncodeImageInto output differs from EncodeImageWithOptions", format)
		}
	}
}

// TestEncodeImageIntoReusesBuffer checks reuse of a sufficiently large output buffer.
func TestEncodeImageIntoReusesBuffer(t *testing.T) {
	big := intoGradient(64, 64)
	small := intoGradient(16, 16)

	buf, _, _, err := EncodeImageInto(nil, big, FormatBC3, nil)
	if err != nil {
		t.Fatal(err)
	}

	wantCap := cap(buf)

	got, _, _, err := EncodeImageInto(buf, small, FormatBC3, nil)
	if err != nil {
		t.Fatal(err)
	}

	if cap(got) != wantCap {
		t.Fatalf("expected buffer reuse, cap %d != %d", cap(got), wantCap)
	}

	want, _, _, err := EncodeImageWithOptions(small, FormatBC3, nil)
	if err != nil {
		t.Fatal(err)
	}

	if !bytes.Equal(got, want) {
		t.Fatal("reused encode output differs from EncodeImageWithOptions")
	}
}

// TestDecodeImageIntoMatchesAndReuses checks decode parity and destination buffer reuse.
func TestDecodeImageIntoMatchesAndReuses(t *testing.T) {
	img := intoGradient(32, 24)

	data, w, h, err := EncodeImageWithOptions(img, FormatBC3, nil)
	if err != nil {
		t.Fatal(err)
	}

	want, err := DecodeImageWithOptions(data, w, h, FormatBC3, nil)
	if err != nil {
		t.Fatal(err)
	}

	got, err := DecodeImageInto(nil, data, w, h, FormatBC3, nil)
	if err != nil {
		t.Fatal(err)
	}

	if !bytes.Equal(got.Pix, want.Pix) {
		t.Fatal("DecodeImageInto output differs from DecodeImageWithOptions")
	}

	// Reuse the larger image's Pix for a smaller decode: no reallocation expected.
	small := intoGradient(8, 8)

	sdata, sw, sh, err := EncodeImageWithOptions(small, FormatBC3, nil)
	if err != nil {
		t.Fatal(err)
	}

	wantCap := cap(got.Pix)

	got2, err := DecodeImageInto(got, sdata, sw, sh, FormatBC3, nil)
	if err != nil {
		t.Fatal(err)
	}

	if cap(got2.Pix) != wantCap {
		t.Fatalf("expected Pix reuse, cap %d != %d", cap(got2.Pix), wantCap)
	}

	swant, err := DecodeImageWithOptions(sdata, sw, sh, FormatBC3, nil)
	if err != nil {
		t.Fatal(err)
	}

	if !bytes.Equal(got2.Pix, swant.Pix) {
		t.Fatal("reused decode output differs from DecodeImageWithOptions")
	}
}

// TestGenerateMipmapsIntoMatches checks that caller-buffer mipmaps match generated levels.
func TestGenerateMipmapsIntoMatches(t *testing.T) {
	// The chain reaches odd dimensions and drops the unmatched edges.
	img := intoGradient(40, 24)
	want := GenerateMipmapsN(img, 0, false)
	got := GenerateMipmapsInto(nil, img, 0, false)

	if len(got) != len(want) {
		t.Fatalf("len %d != %d", len(got), len(want))
	}

	for i := range want {
		if got[i].Rect != want[i].Rect {
			t.Fatalf("level %d rect %v != %v", i, got[i].Rect, want[i].Rect)
		}

		if !bytes.Equal(got[i].Pix, want[i].Pix) {
			t.Fatalf("level %d pixels differ", i)
		}
	}
}

// TestGenerateMipmapsIntoReuses checks reuse of existing mip image buffers.
func TestGenerateMipmapsIntoReuses(t *testing.T) {
	big := intoGradient(64, 64)
	pool := GenerateMipmapsInto(nil, big, 0, false)

	if len(pool) < 2 {
		t.Fatalf("expected multiple mips, got %d", len(pool))
	}

	level1 := pool[1]
	level1Cap := cap(level1.Pix)

	// Reuse for a smaller image: the level-1 struct and Pix buffer must be reused.
	small := intoGradient(32, 32)
	got := GenerateMipmapsInto(pool, small, 0, false)

	if got[1] != level1 {
		t.Fatal("expected level-1 NRGBA struct to be reused")
	}

	if cap(got[1].Pix) != level1Cap {
		t.Fatalf("expected Pix reuse, cap %d != %d", cap(got[1].Pix), level1Cap)
	}

	want := GenerateMipmapsN(small, 0, false)
	if len(got) != len(want) {
		t.Fatalf("len %d != %d", len(got), len(want))
	}

	for i := range want {
		if !bytes.Equal(got[i].Pix, want[i].Pix) {
			t.Fatalf("reused level %d pixels differ", i)
		}
	}
}

// intoGradient builds a small deterministic NRGBA test image.
func intoGradient(w, h int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetNRGBA(x, y, color.NRGBA{
				R: uint8(x * 7),
				G: uint8(y * 5),
				B: uint8((x + y) * 3),
				A: uint8((x ^ y) & 0xFF),
			})
		}
	}

	return img
}
