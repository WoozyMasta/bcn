// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/bcn

package bcn

import (
	"image"
	"testing"
)

// benchSinkMips retains generated mip chains so benchmark work remains observable.
var benchSinkMips []*image.NRGBA

// BenchmarkGenerateMipmapsFull2048NRGBA measures a full mip chain with both filters.
func BenchmarkGenerateMipmapsFull2048NRGBA(b *testing.B) {
	const size = 2048

	img := benchmarkMipNRGBA(size, size)

	for _, filter := range []struct {
		name string
		srgb bool
	}{
		{name: "Linear"},
		{name: "sRGB", srgb: true},
	} {
		b.Run(filter.name, func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()

			for range b.N {
				benchSinkMips = GenerateMipmaps(img, filter.srgb)
			}

			reportMPixPerSecond(b, size*size)
		})
	}
}

// benchmarkMipNRGBA builds a deterministic NRGBA image for mip benchmarks.
func benchmarkMipNRGBA(width, height int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	for y := range height {
		for x := range width {
			i := y*img.Stride + x*4
			img.Pix[i+0] = uint8((x*13 + y*7 + 11) & 0xFF)
			img.Pix[i+1] = uint8((x*3 + y*11 + 29) & 0xFF)
			img.Pix[i+2] = uint8((x*17 + y*5 + 71) & 0xFF)
			img.Pix[i+3] = uint8((x*5 + y*9 + 101) & 0xFF)
		}
	}

	return img
}
