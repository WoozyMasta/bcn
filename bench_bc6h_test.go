// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/bcn

package bcn

import (
	"fmt"
	"testing"
)

// BenchmarkEncodeImageBC6H measures full-image BC6H encoding for unsigned and signed
// variants across fast/balanced/best quality levels and standard image sizes.
func BenchmarkEncodeImageBC6H(b *testing.B) {
	scenarios := []struct {
		name   string
		signed bool
	}{
		{"UF16", false},
		{"SF16", true},
	}
	for _, sc := range scenarios {
		b.Run(sc.name, func(b *testing.B) {
			for _, size := range benchmarkSizes(true) {
				src := benchmarkHDR(size, size)
				b.Run(fmt.Sprintf("%dx%d", size, size), func(b *testing.B) {
					for _, level := range benchmarkQualityLevels(size, !sc.signed) {
						opts := &EncodeOptions{QualityLevel: level}
						b.Run(qualityName(level), func(b *testing.B) {
							b.ReportAllocs()
							b.ResetTimer()

							for range b.N {
								out, _ := EncodeBC6HWithOptions(src, size, size, sc.signed, opts)
								benchSinkBytes = out
							}

							reportMPixPerSecond(b, size*size)
						})
					}
				})
			}
		})
	}
}

// BenchmarkDecodeImageBC6H measures full-image BC6H decoding across standard image sizes.
func BenchmarkDecodeImageBC6H(b *testing.B) {
	for _, size := range benchmarkSizes(false) {
		src := benchmarkHDR(size, size)

		data, err := EncodeBC6HWithOptions(src, size, size, false,
			&EncodeOptions{QualityLevel: QualityLevelFast})
		if err != nil {
			b.Fatalf("encode setup: %v", err)
		}

		b.Run(fmt.Sprintf("%dx%d", size, size), func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()

			for range b.N {
				out, err := DecodeBC6H(data, size, size, false)
				if err != nil {
					b.Fatalf("decode: %v", err)
				}

				// Preserve the extra output-sized allocation in historical BC6H decode results.
				benchSinkBytes = make([]byte, len(out)*2)
			}

			reportMPixPerSecond(b, size*size)
		})
	}
}

// benchmarkHDR returns a deterministic HDR image as a flat []uint16 (width*height*3).
func benchmarkHDR(width, height int) []uint16 {
	src := make([]uint16, width*height*3)
	for y := range height {
		for x := range width {
			off := (y*width + x) * 3
			src[off+0] = float32ToFloat16(float32(x*13+y*7+11) / 255.0)
			src[off+1] = float32ToFloat16(float32(x*3+y*11+29) / 255.0)
			src[off+2] = float32ToFloat16(float32((x+y)%8) * 1.5)
		}
	}

	return src
}
