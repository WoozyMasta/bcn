// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/bcn

package bcn

import (
	"fmt"
	"image"
	"testing"
)

// benchSinkMips retains generated mip chains so benchmark work remains observable.
var benchSinkMips []*image.NRGBA

// BenchmarkGenerateMipmapsFull1024NRGBA benchmarks a full 1024x1024 NRGBA mip chain.
func BenchmarkGenerateMipmapsFull1024NRGBA(b *testing.B) {
	img := benchmarkMipNRGBA(1024, 1024)

	b.ReportAllocs()
	b.ResetTimer()

	for i := 0; i < b.N; i++ {
		benchSinkMips = GenerateMipmaps(img, false)
	}

	reportMPixPerSecond(b, img.Rect.Dx()*img.Rect.Dy())
}

// BenchmarkGenerateMipmapsLimited1024NRGBA benchmarks a limited 1024x1024 mip chain.
func BenchmarkGenerateMipmapsLimited1024NRGBA(b *testing.B) {
	img := benchmarkMipNRGBA(1024, 1024)

	for _, maxMipmaps := range []int{1, 4} {
		b.Run(fmt.Sprintf("max%d", maxMipmaps), func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()

			for i := 0; i < b.N; i++ {
				benchSinkMips = GenerateMipmapsN(img, maxMipmaps, false)
			}

			reportMPixPerSecond(b, img.Rect.Dx()*img.Rect.Dy())
		})
	}
}

// BenchmarkGenerateMipmapsOddNRGBA benchmarks mip generation for odd NRGBA dimensions.
func BenchmarkGenerateMipmapsOddNRGBA(b *testing.B) {
	img := benchmarkMipNRGBA(1023, 777)

	b.ReportAllocs()
	b.ResetTimer()

	for i := 0; i < b.N; i++ {
		benchSinkMips = GenerateMipmaps(img, false)
	}

	reportMPixPerSecond(b, img.Rect.Dx()*img.Rect.Dy())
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
