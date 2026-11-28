// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/bcn

package bcn

import (
	"fmt"
	"testing"
)

// BenchmarkEncodeImageBC2 benchmarks BC2 image encoding.
func BenchmarkEncodeImageBC2(b *testing.B) {
	sizes := benchmarkSizes(false)
	for _, size := range sizes {
		rgba := benchmarkRGBATranslucent(size, size)
		b.Run(fmt.Sprintf("%dx%d", size, size), func(b *testing.B) {
			for _, level := range benchmarkQualityLevels(size, true) {
				opts := &EncodeOptions{QualityLevel: level, AlphaThreshold: 128}
				b.Run(qualityName(level), func(b *testing.B) {
					b.ReportAllocs()
					b.ResetTimer()

					for i := 0; i < b.N; i++ {
						out, _ := encodeBlocksWithOptions(rgba, size, size, FormatBC2, opts)
						benchSinkBytes = out
					}

					reportMPixPerSecond(b, size*size)
				})
			}
		})
	}
}

// BenchmarkEncodeImageBC4 benchmarks BC4 image encoding.
func BenchmarkEncodeImageBC4(b *testing.B) {
	sizes := benchmarkSizes(false)
	for _, size := range sizes {
		rgba := benchmarkRGBAOpaque(size, size)
		b.Run(fmt.Sprintf("%dx%d", size, size), func(b *testing.B) {
			for _, level := range benchmarkQualityLevels(size, true) {
				opts := &EncodeOptions{QualityLevel: level, AlphaThreshold: 128}
				b.Run(qualityName(level), func(b *testing.B) {
					b.ReportAllocs()
					b.ResetTimer()

					for i := 0; i < b.N; i++ {
						out, _ := encodeBlocksWithOptions(rgba, size, size, FormatBC4, opts)
						benchSinkBytes = out
					}

					reportMPixPerSecond(b, size*size)
				})
			}
		})
	}
}

// BenchmarkEncodeImageBC5 benchmarks BC5 image encoding.
func BenchmarkEncodeImageBC5(b *testing.B) {
	sizes := benchmarkSizes(true)
	for _, size := range sizes {
		rgba := benchmarkRGBAOpaque(size, size)
		b.Run(fmt.Sprintf("%dx%d", size, size), func(b *testing.B) {
			for _, level := range benchmarkQualityLevels(size, true) {
				opts := &EncodeOptions{QualityLevel: level, AlphaThreshold: 128}
				b.Run(qualityName(level), func(b *testing.B) {
					b.ReportAllocs()
					b.ResetTimer()

					for i := 0; i < b.N; i++ {
						out, _ := encodeBlocksWithOptions(rgba, size, size, FormatBC5, opts)
						benchSinkBytes = out
					}

					reportMPixPerSecond(b, size*size)
				})
			}
		})
	}
}

// BenchmarkEncodeImageBC4S benchmarks signed BC4 image encoding.
func BenchmarkEncodeImageBC4S(b *testing.B) {
	sizes := benchmarkSizes(false)
	for _, size := range sizes {
		rgba := benchmarkRGBAOpaque(size, size)
		b.Run(fmt.Sprintf("%dx%d", size, size), func(b *testing.B) {
			for _, level := range benchmarkQualityLevels(size, false) {
				opts := &EncodeOptions{QualityLevel: level, AlphaThreshold: 128}
				b.Run(qualityName(level), func(b *testing.B) {
					b.ReportAllocs()
					b.ResetTimer()

					for i := 0; i < b.N; i++ {
						out, _ := encodeBlocksWithOptions(rgba, size, size, FormatBC4S, opts)
						benchSinkBytes = out
					}

					reportMPixPerSecond(b, size*size)
				})
			}
		})
	}
}

// BenchmarkEncodeImageBC5S benchmarks signed BC5 image encoding.
func BenchmarkEncodeImageBC5S(b *testing.B) {
	sizes := benchmarkSizes(false)
	for _, size := range sizes {
		rgba := benchmarkRGBAOpaque(size, size)
		b.Run(fmt.Sprintf("%dx%d", size, size), func(b *testing.B) {
			for _, level := range benchmarkQualityLevels(size, false) {
				opts := &EncodeOptions{QualityLevel: level, AlphaThreshold: 128}
				b.Run(qualityName(level), func(b *testing.B) {
					b.ReportAllocs()
					b.ResetTimer()

					for i := 0; i < b.N; i++ {
						out, _ := encodeBlocksWithOptions(rgba, size, size, FormatBC5S, opts)
						benchSinkBytes = out
					}

					reportMPixPerSecond(b, size*size)
				})
			}
		})
	}
}

// BenchmarkDecodeImageBC2 benchmarks BC2 image decoding.
func BenchmarkDecodeImageBC2(b *testing.B) {
	sizes := benchmarkSizes(false)
	opts := &EncodeOptions{QualityLevel: QualityLevelFast, AlphaThreshold: 128}

	for _, size := range sizes {
		rgba := benchmarkRGBATranslucent(size, size)

		data, err := encodeBlocksWithOptions(rgba, size, size, FormatBC2, opts)
		if err != nil {
			b.Fatalf("encode setup: %v", err)
		}

		b.Run(fmt.Sprintf("%dx%d", size, size), func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()

			for i := 0; i < b.N; i++ {
				out, err := decodeBlocks(data, size, size, FormatBC2)
				if err != nil {
					b.Fatalf("decode: %v", err)
				}

				benchSinkBytes = out
			}

			reportMPixPerSecond(b, size*size)
		})
	}
}

// BenchmarkDecodeImageBC4 benchmarks BC4 image decoding.
func BenchmarkDecodeImageBC4(b *testing.B) {
	sizes := benchmarkSizes(false)
	opts := &EncodeOptions{QualityLevel: QualityLevelFast, AlphaThreshold: 128}

	for _, size := range sizes {
		rgba := benchmarkRGBAOpaque(size, size)

		data, err := encodeBlocksWithOptions(rgba, size, size, FormatBC4, opts)
		if err != nil {
			b.Fatalf("encode setup: %v", err)
		}

		b.Run(fmt.Sprintf("%dx%d", size, size), func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()

			for i := 0; i < b.N; i++ {
				out, err := decodeBlocks(data, size, size, FormatBC4)
				if err != nil {
					b.Fatalf("decode: %v", err)
				}

				benchSinkBytes = out
			}

			reportMPixPerSecond(b, size*size)
		})
	}
}

// BenchmarkDecodeImageBC5 benchmarks BC5 image decoding.
func BenchmarkDecodeImageBC5(b *testing.B) {
	sizes := benchmarkSizes(false)
	opts := &EncodeOptions{QualityLevel: QualityLevelFast, AlphaThreshold: 128}

	for _, size := range sizes {
		rgba := benchmarkRGBAOpaque(size, size)

		data, err := encodeBlocksWithOptions(rgba, size, size, FormatBC5, opts)
		if err != nil {
			b.Fatalf("encode setup: %v", err)
		}

		b.Run(fmt.Sprintf("%dx%d", size, size), func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()

			for i := 0; i < b.N; i++ {
				out, err := decodeBlocks(data, size, size, FormatBC5)
				if err != nil {
					b.Fatalf("decode: %v", err)
				}

				benchSinkBytes = out
			}

			reportMPixPerSecond(b, size*size)
		})
	}
}

// BenchmarkDecodeImageBC4S benchmarks signed BC4 image decoding.
func BenchmarkDecodeImageBC4S(b *testing.B) {
	sizes := benchmarkSizes(false)
	opts := &EncodeOptions{QualityLevel: QualityLevelFast, AlphaThreshold: 128}

	for _, size := range sizes {
		rgba := benchmarkRGBAOpaque(size, size)

		data, err := encodeBlocksWithOptions(rgba, size, size, FormatBC4S, opts)
		if err != nil {
			b.Fatalf("encode setup: %v", err)
		}

		b.Run(fmt.Sprintf("%dx%d", size, size), func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()

			for i := 0; i < b.N; i++ {
				out, err := decodeBlocks(data, size, size, FormatBC4S)
				if err != nil {
					b.Fatalf("decode: %v", err)
				}

				benchSinkBytes = out
			}

			reportMPixPerSecond(b, size*size)
		})
	}
}

// BenchmarkDecodeImageBC5S benchmarks signed BC5 image decoding.
func BenchmarkDecodeImageBC5S(b *testing.B) {
	sizes := benchmarkSizes(false)
	opts := &EncodeOptions{QualityLevel: QualityLevelFast, AlphaThreshold: 128}

	for _, size := range sizes {
		rgba := benchmarkRGBAOpaque(size, size)

		data, err := encodeBlocksWithOptions(rgba, size, size, FormatBC5S, opts)
		if err != nil {
			b.Fatalf("encode setup: %v", err)
		}

		b.Run(fmt.Sprintf("%dx%d", size, size), func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()

			for i := 0; i < b.N; i++ {
				out, err := decodeBlocks(data, size, size, FormatBC5S)
				if err != nil {
					b.Fatalf("decode: %v", err)
				}

				benchSinkBytes = out
			}

			reportMPixPerSecond(b, size*size)
		})
	}
}
