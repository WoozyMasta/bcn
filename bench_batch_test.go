// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/bcn

package bcn

import (
	"image"
	"sync"
	"testing"
)

// BenchmarkMixedBatch measures eight texture operations with four concurrent callers
// and automatic internal workers. Each caller reuses its own output buffers.
func BenchmarkMixedBatch(b *testing.B) {
	if !benchmarkMulti() {
		b.Skip("multi baseline only")
	}

	const callers = 4

	var operations [8]func() error

	pixels := 0

	for i := range operations {
		size, format, quality := 256, FormatBC1, QualityLevelFast
		if i%callers == 0 {
			size, format, quality = 128, FormatBC7, QualityLevelBalanced
		}

		rgba := benchmarkRGBAOpaque(size, size)
		if format == FormatBC7 {
			// Mix uniform and patterned blocks, as in the parallelism probe.
			for j := 0; j < len(rgba)*3/4; j += 4 {
				rgba[j], rgba[j+1], rgba[j+2] = 0, 0, 0
			}
		}

		src := AsNRGBA(rgba, size, size)
		options := &EncodeOptions{QualityLevel: quality, Workers: 0}

		data, _, _, err := EncodeImageWithOptions(src, format, options)
		if err != nil {
			b.Fatalf("encode setup: %v", err)
		}

		pixels += size * size

		if i%callers == 1 {
			dst := image.NewNRGBA(src.Rect)
			operations[i] = func() error {
				_, err := DecodeImageInto(dst, data, size, size, format, nil)

				return err
			}
		} else {
			operations[i] = func() error {
				_, _, _, err := EncodeImageInto(data, src, format, options)

				return err
			}
		}
	}

	b.ReportAllocs()
	b.ResetTimer()

	var failures [len(operations)]error

	for range b.N {
		var wg sync.WaitGroup

		wg.Add(callers)

		for lane := range callers {
			go func() {
				defer wg.Done()

				for i := lane; i < len(operations); i += callers {
					failures[i] = operations[i]()
				}
			}()
		}

		wg.Wait()

		for _, err := range failures {
			if err != nil {
				b.Fatal(err)
			}
		}
	}

	reportMPixPerSecond(b, pixels)
}
