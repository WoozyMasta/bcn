// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/bcn

package bcn

import (
	"fmt"
	"testing"
)

// benchSinkBlock retains decoded bytes so benchmark work remains observable.
var benchSinkBlock [64]byte

// BenchmarkDecodeBlockBC1 benchmarks decoding one BC1 block.
func BenchmarkDecodeBlockBC1(b *testing.B) {
	src := benchmarkBlockOpaque()
	opts := normalizeEncodeOptions(&EncodeOptions{QualityLevel: QualityLevelFast, AlphaThreshold: 128})
	encoded := encodeBlockBC1WithOptions(src, opts)
	data := encoded[:]

	b.ReportAllocs()
	b.ResetTimer()

	for i := 0; i < b.N; i++ {
		benchSinkBlock = decodeBlockBC1(data)
	}

	reportMPixPerSecond(b, 16)
}

// BenchmarkDecodeBlockBC3 benchmarks decoding one BC3 block.
func BenchmarkDecodeBlockBC3(b *testing.B) {
	src := benchmarkBlockAlpha()
	opts := normalizeEncodeOptions(&EncodeOptions{QualityLevel: QualityLevelFast, AlphaThreshold: 128})
	encoded := encodeBlockBC3WithOptions(src, opts)
	data := encoded[:]

	b.ReportAllocs()
	b.ResetTimer()

	for i := 0; i < b.N; i++ {
		benchSinkBlock = decodeBlockBC3(data)
	}

	reportMPixPerSecond(b, 16)
}

// BenchmarkDecodeImageBC1 benchmarks BC1 image decoding at several dimensions.
func BenchmarkDecodeImageBC1(b *testing.B) {
	sizes := benchmarkSizes()
	opts := &EncodeOptions{QualityLevel: QualityLevelFast, AlphaThreshold: 128}

	for _, size := range sizes {
		rgba := benchmarkRGBAOpaque(size, size)

		data, err := encodeBlocksWithOptions(rgba, size, size, FormatBC1, opts)
		if err != nil {
			b.Fatalf("encode setup: %v", err)
		}

		b.Run(fmt.Sprintf("%dx%d", size, size), func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()

			for i := 0; i < b.N; i++ {
				out, err := decodeBlocks(data, size, size, FormatBC1)
				if err != nil {
					b.Fatalf("decode: %v", err)
				}

				benchSinkBytes = out
			}

			reportMPixPerSecond(b, size*size)
		})
	}
}

// BenchmarkDecodeImageBC3 benchmarks BC3 image decoding at several dimensions.
func BenchmarkDecodeImageBC3(b *testing.B) {
	sizes := benchmarkSizes()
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
