// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/bcn

package bcn

import "testing"

// Reference implementations frozen at the pre-optimization state. Optimized
// helpers (LUT, mul-shift interpolation, SIMD kernels) must stay byte-exact
// with these over the full input domain.

// refRGBAFrom565 expands RGB565 channels with the test oracle's exact rounding.
func refRGBAFrom565(v uint16) rgba8 {
	r := int((v >> 11) & 0x1F)
	g := int((v >> 5) & 0x3F)
	b := int(v & 0x1F)

	return rgba8{
		r: clampU8((r*255 + 15) / 31),
		g: clampU8((g*255 + 31) / 63),
		b: clampU8((b*255 + 15) / 31),
		a: 255,
	}
}

// refBC1Palette builds a BC1 palette using the independent test oracle.
func refBC1Palette(c0, c1 uint16) [4]rgba8 {
	p0 := refRGBAFrom565(c0)
	p1 := refRGBAFrom565(c1)

	var palette [4]rgba8

	palette[0] = p0
	palette[1] = p1

	if c0 > c1 {
		palette[2] = rgba8{
			r: clampU8((2*int(p0.r) + int(p1.r) + 1) / 3),
			g: clampU8((2*int(p0.g) + int(p1.g) + 1) / 3),
			b: clampU8((2*int(p0.b) + int(p1.b) + 1) / 3),
			a: 255,
		}
		palette[3] = rgba8{
			r: clampU8((int(p0.r) + 2*int(p1.r) + 1) / 3),
			g: clampU8((int(p0.g) + 2*int(p1.g) + 1) / 3),
			b: clampU8((int(p0.b) + 2*int(p1.b) + 1) / 3),
			a: 255,
		}
	} else {
		palette[2] = rgba8{
			r: clampU8((int(p0.r) + int(p1.r)) / 2),
			g: clampU8((int(p0.g) + int(p1.g)) / 2),
			b: clampU8((int(p0.b) + int(p1.b)) / 2),
			a: 255,
		}
		palette[3] = rgba8{0, 0, 0, 0}
	}

	return palette
}

// refBC3AlphaPalette builds the BC3 alpha palette using the independent test oracle.
func refBC3AlphaPalette(a0, a1 uint8) [8]uint8 {
	var p [8]uint8

	p[0] = a0
	p[1] = a1

	if a0 > a1 {
		p[2] = clampU8((6*int(a0) + 1*int(a1) + 3) / 7)
		p[3] = clampU8((5*int(a0) + 2*int(a1) + 3) / 7)
		p[4] = clampU8((4*int(a0) + 3*int(a1) + 3) / 7)
		p[5] = clampU8((3*int(a0) + 4*int(a1) + 3) / 7)
		p[6] = clampU8((2*int(a0) + 5*int(a1) + 3) / 7)
		p[7] = clampU8((1*int(a0) + 6*int(a1) + 3) / 7)
	} else {
		p[2] = clampU8((4*int(a0) + 1*int(a1) + 2) / 5)
		p[3] = clampU8((3*int(a0) + 2*int(a1) + 2) / 5)
		p[4] = clampU8((2*int(a0) + 3*int(a1) + 2) / 5)
		p[5] = clampU8((1*int(a0) + 4*int(a1) + 2) / 5)
		p[6] = 0
		p[7] = 255
	}

	return p
}

// TestRGBAFrom565Exhaustive checks all 65536 packed values.
func TestRGBAFrom565Exhaustive(t *testing.T) {
	for v := 0; v <= 0xFFFF; v++ {
		got := rgbaFrom565(uint16(v))
		want := refRGBAFrom565(uint16(v))

		if got != want {
			t.Fatalf("rgbaFrom565(%#04x) = %v, want %v", v, got, want)
		}
	}
}

// TestBC1PaletteExhaustivePerChannel sweeps every endpoint pair per channel.
// Per-channel interpolation is independent, so full 5-bit (R/B) and 6-bit (G)
// pair sweeps cover the whole arithmetic domain in both BC1 modes.
func TestBC1PaletteExhaustivePerChannel(t *testing.T) {
	check := func(c0, c1 uint16) {
		t.Helper()

		got := bc1Palette(c0, c1)
		want := refBC1Palette(c0, c1)

		if got != want {
			t.Fatalf("bc1Palette(%#04x, %#04x) = %v, want %v", c0, c1, got, want)
		}
	}

	// Red and blue: all 32x32 5-bit pairs; green fixed at both extremes to hit
	// c0>c1 and c0<=c1 orderings for the same channel pair.
	for r0 := range 32 {
		for r1 := range 32 {
			check(uint16(r0<<11), uint16(r1<<11))
			check(uint16(r0<<11|0x7FF), uint16(r1<<11|0x7FF))
			check(uint16(r0), uint16(r1))               // blue channel sweep
			check(uint16(r0|0xFFE0), uint16(r1|0xFFE0)) // blue with c0>c1 bias
		}
	}

	// Green: all 64x64 6-bit pairs, with low/high R+B to exercise both modes.
	for g0 := range 64 {
		for g1 := range 64 {
			check(uint16(g0<<5), uint16(g1<<5))
			check(uint16(g0<<5|0xF81F), uint16(g1<<5|0xF81F))
		}
	}
}

// TestBC1PaletteRandomPairs adds joint-channel coverage over random pairs.
func TestBC1PaletteRandomPairs(t *testing.T) {
	// Deterministic LCG; full uint16 pair space is 2^32, sampled instead.
	state := uint32(0x12345678)
	next := func() uint16 {
		state = state*1664525 + 1013904223

		return uint16(state >> 16)
	}

	for range 1_000_000 {
		c0, c1 := next(), next()
		got := bc1Palette(c0, c1)
		want := refBC1Palette(c0, c1)

		if got != want {
			t.Fatalf("bc1Palette(%#04x, %#04x) = %v, want %v", c0, c1, got, want)
		}
	}
}

// TestBC3AlphaPaletteExhaustive checks all 65536 (a0, a1) pairs.
func TestBC3AlphaPaletteExhaustive(t *testing.T) {
	for a0 := 0; a0 <= 255; a0++ {
		for a1 := 0; a1 <= 255; a1++ {
			got := bc3AlphaPalette(uint8(a0), uint8(a1))
			want := refBC3AlphaPalette(uint8(a0), uint8(a1))

			if got != want {
				t.Fatalf("bc3AlphaPalette(%d, %d) = %v, want %v", a0, a1, got, want)
			}
		}
	}
}
