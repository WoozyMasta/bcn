// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/bcn

package bcn

import (
	"runtime"
	"slices"
	"sync"
	"testing"
)

// TestBlockPoolsConcurrentParity exercises mixed formats, worker limits, and pool growth.
func TestBlockPoolsConcurrentParity(t *testing.T) {
	const (
		width, height = 127, 125 // 1024 blocks, enough for four workers.
		ldrSize       = 512      // Enough blocks for four fast decode workers.
	)

	oldProcs := runtime.GOMAXPROCS(2)

	t.Cleanup(func() { runtime.GOMAXPROCS(oldProcs) })

	rgba := benchmarkRGBAOpaque(ldrSize, ldrSize)
	mixed := benchmarkRGBAOpaque(width, height)
	clear(mixed[:len(mixed)/4*3])

	half := benchmarkHDR(width, height)
	half[0] = 0xbc00
	formats := []Format{FormatBC1, FormatBC6HU, FormatBC6HS, FormatBC7}

	type result struct {
		blocks []byte
		pixels []byte
		half   []uint16
	}

	roundTrip := func(format Format, enc *EncodeOptions, dec *DecodeOptions) (result, error) {
		if format == FormatBC1 || format == FormatBC7 {
			src, w, h := rgba, ldrSize, ldrSize
			options := *enc

			if format == FormatBC7 {
				src, w, h = mixed, width, height
				options.QualityLevel = QualityLevelBalanced
			}

			blocks, err := encodeBlocksWithOptions(src, w, h, format, &options)
			if err != nil {
				return result{}, err
			}

			pixels, err := decodeBlocksWithOptions(blocks, w, h, format, dec)

			return result{blocks: blocks, pixels: pixels}, err
		}

		signed := format == FormatBC6HS

		blocks, err := EncodeBC6HWithOptions(half, width, height, signed, enc)
		if err != nil {
			return result{}, err
		}

		pixels, err := DecodeBC6HWithOptions(blocks, width, height, signed, dec)

		return result{blocks: blocks, half: pixels}, err
	}

	initialEnc := sharedEncodePool.workers
	initialDec := sharedDecodePool.workers
	encQueue := sharedEncodePool.jobs
	decQueue := sharedDecodePool.jobs
	want := make([]result, len(formats))

	for i, format := range formats {
		got, err := roundTrip(format,
			&EncodeOptions{QualityLevel: QualityLevelFast, Workers: 1},
			&DecodeOptions{Workers: 1})
		if err != nil {
			t.Fatalf("%v: prepare serial round trip: %v", format, err)
		}

		want[i] = got
	}

	if sharedEncodePool.jobs != encQueue || sharedDecodePool.jobs != decQueue ||
		sharedEncodePool.workers != initialEnc || sharedDecodePool.workers != initialDec {
		t.Fatal("serial calls changed pool state")
	}

	wantEnc, wantDec := initialEnc, initialDec

	for _, procs := range []int{2, 8, 2} {
		runtime.GOMAXPROCS(procs)

		var wg sync.WaitGroup

		for _, workers := range []int{2, 4} {
			enc := &EncodeOptions{QualityLevel: QualityLevelFast, Workers: workers}
			dec := &DecodeOptions{Workers: workers}

			for i, format := range formats {
				wg.Add(1)

				go func() {
					defer wg.Done()

					got, err := roundTrip(format, enc, dec)
					if err != nil {
						t.Errorf("%v at P=%d W=%d: %v", format, procs, workers, err)

						return
					}

					if !slices.Equal(got.blocks, want[i].blocks) ||
						!slices.Equal(got.pixels, want[i].pixels) ||
						!slices.Equal(got.half, want[i].half) {
						t.Errorf("%v at P=%d W=%d differs from serial output", format, procs, workers)
					}
				}()
			}
		}

		wg.Wait()

		if encQueue == nil {
			encQueue = sharedEncodePool.jobs
		}

		if decQueue == nil {
			decQueue = sharedDecodePool.jobs
		}

		wantEnc = max(wantEnc, procs)
		wantDec = max(wantDec, min(procs, 4))

		if sharedEncodePool.jobs != encQueue || sharedDecodePool.jobs != decQueue ||
			sharedEncodePool.workers != wantEnc ||
			sharedDecodePool.workers != wantDec {
			t.Fatalf("P=%d: unexpected queue or worker counts (encode=%d, decode=%d)",
				procs, sharedEncodePool.workers, sharedDecodePool.workers)
		}
	}
}
