// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/bcn

package bcn

import (
	"fmt"
	"testing"
)

// BenchmarkEncodeImageBC7 measures full-image BC7 encoding for opaque and
// alpha content across the fast/balanced/best quality levels.
func BenchmarkEncodeImageBC7(b *testing.B) {
	scenarios := []struct {
		name string
		gen  func(width, height int) []byte
	}{
		{"opaque", benchmarkRGBAOpaque},
		{"alpha", benchmarkRGBATranslucent},
	}
	for _, sc := range scenarios {
		b.Run(sc.name, func(b *testing.B) {
			for _, size := range benchmarkSizes(true) {
				rgba := sc.gen(size, size)
				b.Run(fmt.Sprintf("%dx%d", size, size), func(b *testing.B) {
					for _, level := range benchmarkQualityLevels(size, sc.name == "opaque") {
						opts := &EncodeOptions{QualityLevel: level, AlphaThreshold: 128}
						b.Run(qualityName(level), func(b *testing.B) {
							b.ReportAllocs()
							b.ResetTimer()

							for range b.N {
								out, _ := encodeBlocksWithOptions(rgba, size, size, FormatBC7, opts)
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

// BenchmarkDecodeImageBC7 measures full-image BC7 decoding (alpha content
// exercises the rotation/separate-alpha modes).
func BenchmarkDecodeImageBC7(b *testing.B) {
	opts := &EncodeOptions{QualityLevel: QualityLevelBalanced, AlphaThreshold: 128}

	for _, size := range benchmarkSizes(true) {
		rgba := benchmarkRGBATranslucent(size, size)

		data, err := encodeBlocksWithOptions(rgba, size, size, FormatBC7, opts)
		if err != nil {
			b.Fatalf("encode setup: %v", err)
		}

		b.Run(fmt.Sprintf("%dx%d", size, size), func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()

			for range b.N {
				out, err := decodeBlocks(data, size, size, FormatBC7)
				if err != nil {
					b.Fatalf("decode: %v", err)
				}

				benchSinkBytes = out
			}

			reportMPixPerSecond(b, size*size)
		})
	}
}
