// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/bcn

package bcn

import (
	"fmt"
	"os"
	"testing"
)

// benchSinkBytes retains image data so benchmark work remains observable.
var benchSinkBytes []byte

// BenchmarkEncodeImageBC1 benchmarks BC1 image encoding at several dimensions.
func BenchmarkEncodeImageBC1(b *testing.B) {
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
						out, _ := encodeBlocksWithOptions(rgba, size, size, FormatBC1, opts)
						benchSinkBytes = out
					}

					reportMPixPerSecond(b, size*size)
				})
			}
		})
	}
}

// BenchmarkEncodeImageBC3 benchmarks BC3 image encoding at several dimensions.
func BenchmarkEncodeImageBC3(b *testing.B) {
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
						out, _ := encodeBlocksWithOptions(rgba, size, size, FormatBC3, opts)
						benchSinkBytes = out
					}

					reportMPixPerSecond(b, size*size)
				})
			}
		})
	}
}

// reportMPixPerSecond reports pixel throughput outside the timed benchmark loop.
func reportMPixPerSecond(b *testing.B, pixelsPerOp int) {
	b.StopTimer()

	if seconds := b.Elapsed().Seconds(); seconds > 0 {
		b.ReportMetric(float64(pixelsPerOp)*float64(b.N)/(seconds*1e6), "MPix/s")
	}
}

// benchmarkMulti reports whether the multi baseline is selected.
func benchmarkMulti() bool {
	return os.Getenv("BCN_BENCH_LARGE") != ""
}

// benchmarkQualityLevels returns the presets retained for each image size.
func benchmarkQualityLevels(size int, fastLarge bool) []int {
	if !benchmarkMulti() {
		return []int{QualityLevelFast, QualityLevelBalanced, QualityLevelBest}
	}

	if size == 2048 && fastLarge {
		return []int{QualityLevelFast, QualityLevelBalanced}
	}

	return []int{QualityLevelBalanced}
}

// benchmarkSizes returns square sizes, with an optional small case in multi.
func benchmarkSizes(smallInMulti bool) []int {
	if !benchmarkMulti() {
		return []int{256}
	}

	if smallInMulti {
		return []int{256, 2048}
	}

	return []int{2048}
}

// qualityName returns the benchmark label for a quality level.
func qualityName(level int) string {
	switch level {
	case QualityLevelFast:
		return "fast"

	case QualityLevelBalanced:
		return "balanced"

	case QualityLevelBest:
		return "best"

	default:
		return fmt.Sprintf("q%d", level)
	}
}

// benchmarkBlockOpaque builds deterministic opaque pixels for block benchmarks.
func benchmarkBlockOpaque() [16]rgba8 {
	var block [16]rgba8

	for i := range 16 {
		block[i] = rgba8{
			r: uint8((i*37 + 11) & 0xFF),
			g: uint8((i*17 + 53) & 0xFF),
			b: uint8((i*29 + 97) & 0xFF),
			a: 255,
		}
	}

	return block
}

// benchmarkBlockAlpha builds deterministic translucent pixels for block benchmarks.
func benchmarkBlockAlpha() [16]rgba8 {
	var block [16]rgba8

	for i := range 16 {
		block[i] = rgba8{
			r: uint8((i*23 + 7) & 0xFF),
			g: uint8((i*41 + 19) & 0xFF),
			b: uint8((i*13 + 101) & 0xFF),
			a: uint8((i*31 + 5) & 0xFF),
		}
	}

	return block
}

// benchmarkRGBAOpaque builds a deterministic opaque RGBA image for benchmarks.
func benchmarkRGBAOpaque(width, height int) []byte {
	rgba := make([]byte, width*height*4)
	idx := 0

	for y := range height {
		for x := range width {
			r := uint8((x*13 + y*7 + 11) & 0xFF)
			g := uint8((x*3 + y*11 + 29) & 0xFF)
			b := uint8((x*17 + y*5 + 71) & 0xFF)
			rgba[idx+0] = r
			rgba[idx+1] = g
			rgba[idx+2] = b
			rgba[idx+3] = 255
			idx += 4
		}
	}

	return rgba
}

// benchmarkRGBATranslucent builds deterministic RGBA pixels with varying alpha.
func benchmarkRGBATranslucent(width, height int) []byte {
	rgba := make([]byte, width*height*4)
	idx := 0

	for y := range height {
		for x := range width {
			r := uint8((x*13 + y*7 + 11) & 0xFF)
			g := uint8((x*3 + y*11 + 29) & 0xFF)
			b := uint8((x*17 + y*5 + 71) & 0xFF)
			a := uint8((x*5 + y*9 + 101) & 0xFF)
			rgba[idx+0] = r
			rgba[idx+1] = g
			rgba[idx+2] = b
			rgba[idx+3] = a
			idx += 4
		}
	}

	return rgba
}
