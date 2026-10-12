// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/bcn

package bcn

import "encoding/binary"

// EncodeBC3 encodes an RGBA image (NRGBA layout) into BC3 blocks.
func EncodeBC3(rgba []byte, width, height int) ([]byte, error) {
	return encodeBlocksWithOptions(rgba, width, height, FormatBC3, nil)
}

// DecodeBC3 decodes BC3 blocks into an RGBA image (NRGBA layout).
func DecodeBC3(data []byte, width, height int) ([]byte, error) {
	return decodeBlocks(data, width, height, FormatBC3)
}

// DecodeBC3WithOptions decodes BC3 blocks with explicit options.
func DecodeBC3WithOptions(data []byte, width, height int, opts *DecodeOptions) ([]byte, error) {
	return decodeBlocksWithOptions(data, width, height, FormatBC3, opts)
}

// EncodeBC3WithOptions encodes with explicit options.
// QualityLevel affects color endpoint selection; alpha is interpolated (BC3).
func EncodeBC3WithOptions(rgba []byte, width, height int, opts *EncodeOptions) ([]byte, error) {
	return encodeBlocksWithOptions(rgba, width, height, FormatBC3, opts)
}

// encodeBlockBC3WithOptions encodes one BC3 block with interpolated alpha.
func encodeBlockBC3WithOptions(block [16]rgba8, opts EncodeOptions) [16]byte {
	minC, maxC := findMinMax(block)
	settings := qualitySettingsForOpts(opts)

	a0 := maxC.a
	a1 := minC.a
	alphaIdx := uint64(0)

	if a0 != a1 {
		var alpha [16]uint8

		for i := range block {
			alpha[i] = block[i].a
		}

		if settings.lsqIters > 0 {
			a0, a1 = lsqAlphaRefine(alpha, a0, a1, settings.lsqIters)
		}

		alphaIdx = packAlphaIndices(a0, a1, &alpha)
	}

	w := getRGBWeightsFP(&opts, minC.r == maxC.r)
	c0, c1 := bc1ColorEndpoints(block, opts, w)
	palette := bc1OpaquePalette(c0, c1)
	indices := packBC1IndicesWeighted(block, palette, false, opts.AlphaThreshold, w)

	var out [16]byte

	out[0] = a0
	out[1] = a1
	// 48-bit alpha indices, little-endian
	putAlphaIndices(out[2:8], alphaIdx)
	binary.LittleEndian.PutUint16(out[8:10], c0)
	binary.LittleEndian.PutUint16(out[10:12], c1)
	binary.LittleEndian.PutUint32(out[12:16], indices)

	return out
}

// decodeBlockBC3 decodes one BC3 block into 16 NRGBA pixels
// laid out as 4 rows of 16 bytes.
func decodeBlockBC3(data []byte) [64]byte {
	a0 := data[0]
	a1 := data[1]
	alphaPalette := bc3AlphaPalette(a0, a1)
	alphaIdx := uint64(data[2]) |
		uint64(data[3])<<8 |
		uint64(data[4])<<16 |
		uint64(data[5])<<24 |
		uint64(data[6])<<32 |
		uint64(data[7])<<40

	c0 := binary.LittleEndian.Uint16(data[8:10])
	c1 := binary.LittleEndian.Uint16(data[10:12])
	pal := bc1OpaquePaletteLE(c0, c1)
	idx := binary.LittleEndian.Uint32(data[12:16])

	var out [64]byte

	for i := 0; i < 64; i += 4 {
		a := uint32(alphaPalette[alphaIdx&0x7])
		binary.LittleEndian.PutUint32(out[i:i+4], pal[idx&0x3]&0x00FFFFFF|a<<24)

		idx >>= 2
		alphaIdx >>= 3
	}

	return out
}

// bc3AlphaPalette builds the 8-entry alpha palette defined by BC3 rules.
func bc3AlphaPalette(a0, a1 uint8) [8]uint8 {
	var p [8]uint8

	p[0] = a0
	p[1] = a1

	if a0 > a1 {
		p[2] = mix7(6, 1, a0, a1)
		p[3] = mix7(5, 2, a0, a1)
		p[4] = mix7(4, 3, a0, a1)
		p[5] = mix7(3, 4, a0, a1)
		p[6] = mix7(2, 5, a0, a1)
		p[7] = mix7(1, 6, a0, a1)
	} else {
		p[2] = mix5(4, 1, a0, a1)
		p[3] = mix5(3, 2, a0, a1)
		p[4] = mix5(2, 3, a0, a1)
		p[5] = mix5(1, 4, a0, a1)
		p[6] = 0
		p[7] = 255
	}

	return p
}

// bestAlphaIndex returns the nearest alpha palette index for one sample.
func bestAlphaIndex(palette *[8]uint8, a uint8) uint8 {
	idx, _ := bestAlphaIndexErr(palette, a)

	return idx
}

// bestAlphaIndexErr returns nearest alpha index and squared error.
func bestAlphaIndexErr(palette *[8]uint8, a uint8) (uint8, int) {
	best := 0
	bestErr := 1<<31 - 1
	av := int(a)

	for i := range 8 {
		d := av - int(palette[i])
		err := d * d

		if err < bestErr {
			bestErr = err
			best = i
		}
	}

	return clampU8(best), bestErr
}
