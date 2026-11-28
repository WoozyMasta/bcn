// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/bcn

package bcn

import (
	"fmt"
	"testing"
)

// BenchmarkDecodeImageBC1 benchmarks BC1 image decoding at several dimensions.
func BenchmarkDecodeImageBC1(b *testing.B) {
	for _, size := range benchmarkSizes(true) {
		benchmarkDecodeImageBC1(b, size, size)
	}

	if benchmarkMulti() {
		benchmarkDecodeImageBC1(b, 257, 255)
	}
}

// BenchmarkDecodeImageBC3 benchmarks BC3 image decoding at several dimensions.
func BenchmarkDecodeImageBC3(b *testing.B) {
	sizes := benchmarkSizes(false)
	opts := &EncodeOptions{QualityLevel: QualityLevelFast, AlphaThreshold: 128}

	for _, size := range sizes {
		rgba := benchmarkRGBATranslucent(size, size)

		data, err := encodeBlocksWithOptions(rgba, size, size, FormatBC3, opts)
		if err != nil {
			b.Fatalf("encode setup: %v", err)
		}

		b.Run(fmt.Sprintf("%dx%d", size, size), func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()

			for i := 0; i < b.N; i++ {
				out, err := decodeBlocks(data, size, size, FormatBC3)
				if err != nil {
					b.Fatalf("decode: %v", err)
				}

				benchSinkBytes = out
			}

			reportMPixPerSecond(b, size*size)
		})
	}
}

// benchmarkDecodeImageBC1 measures the same decoder for aligned and cropped images.
func benchmarkDecodeImageBC1(b *testing.B, width, height int) {
	b.Helper()

	rgba := benchmarkRGBAOpaque(width, height)
	opts := &EncodeOptions{QualityLevel: QualityLevelFast, AlphaThreshold: 128}

	data, err := encodeBlocksWithOptions(rgba, width, height, FormatBC1, opts)
	if err != nil {
		b.Fatalf("encode setup: %v", err)
	}

	b.Run(fmt.Sprintf("%dx%d", width, height), func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()

		for range b.N {
			out, err := decodeBlocks(data, width, height, FormatBC1)
			if err != nil {
				b.Fatalf("decode: %v", err)
			}

			benchSinkBytes = out
		}

		reportMPixPerSecond(b, width*height)
	})
}
