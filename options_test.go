// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/bcn

package bcn

import (
	"bytes"
	"fmt"
	"image"
	"sync"
	"testing"
)

// normalizedEncodeOptionsSink keeps allocation measurements observable.
var normalizedEncodeOptionsSink EncodeOptions

// TestNormalizeEncodeOptionsKeepsRefinementImmutable verifies clamping does not mutate caller values.
func TestNormalizeEncodeOptionsKeepsRefinementImmutable(t *testing.T) {
	usePCA := false
	colorTries := -2
	alphaTries := -3
	colorStep := -4
	lsqIters := -5
	refinement := &RefinementOptions{
		UsePCA:     &usePCA,
		ColorTries: &colorTries,
		AlphaTries: &alphaTries,
		ColorStep:  &colorStep,
		LSQIters:   &lsqIters,
	}
	opts := &EncodeOptions{QualityLevel: QualityLevelBest, Refinement: refinement}

	normalized := normalizeEncodeOptions(opts)

	if opts.Refinement != refinement {
		t.Error("normalization changed the caller refinement pointer")
	}

	if normalized.Refinement != refinement {
		t.Error("normalized options copied the caller refinement pointer")
	}

	if refinement.UsePCA != &usePCA || refinement.ColorTries != &colorTries ||
		refinement.AlphaTries != &alphaTries || refinement.ColorStep != &colorStep ||
		refinement.LSQIters != &lsqIters {
		t.Fatal("normalization changed a caller refinement field pointer")
	}

	if usePCA || colorTries != -2 || alphaTries != -3 || colorStep != -4 || lsqIters != -5 {
		t.Fatalf(
			"normalization changed caller values: UsePCA=%t ColorTries=%d AlphaTries=%d ColorStep=%d LSQIters=%d",
			usePCA, colorTries, alphaTries, colorStep, lsqIters,
		)
	}

	want := qualitySettings{
		usePCA:        false,
		colorTries:    0,
		colorStep:     1,
		alphaTries:    0,
		lsqIters:      0,
		bc7Partitions: 16,
	}
	if normalized.qualitySettings == nil || *normalized.qualitySettings != want {
		t.Fatalf("normalized settings = %+v, want %+v", normalized.qualitySettings, want)
	}
}

// TestNormalizeEncodeOptionsDefaultsAndOverrides preserves default and override resolution.
func TestNormalizeEncodeOptionsDefaultsAndOverrides(t *testing.T) {
	usePCA := true
	colorTries := 5
	alphaTries := 7
	colorStep := 3
	lsqIters := 2

	overrides := &EncodeOptions{
		QualityLevel: QualityLevelFast,
		Refinement: &RefinementOptions{
			UsePCA:     &usePCA,
			ColorTries: &colorTries,
			AlphaTries: &alphaTries,
			ColorStep:  &colorStep,
			LSQIters:   &lsqIters,
		},
	}

	wantDefault := qualitySettingsFromLevel(QualityLevelBalanced)
	wantOverrides := qualitySettings{
		usePCA:        true,
		colorTries:    5,
		colorStep:     3,
		alphaTries:    7,
		lsqIters:      2,
		bc7Partitions: 0,
	}
	tests := []struct {
		name string
		opts *EncodeOptions
		want qualitySettings
	}{
		{name: "nil", want: wantDefault},
		{name: "zero value", opts: &EncodeOptions{}, want: wantDefault},
		{
			name: "explicit default",
			opts: &EncodeOptions{QualityLevel: QualityLevelBalanced},
			want: wantDefault,
		},
		{name: "overrides", opts: overrides, want: wantOverrides},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := qualitySettingsForOpts(normalizeEncodeOptions(test.opts))
			if got != test.want {
				t.Fatalf("quality settings = %+v, want %+v", got, test.want)
			}
		})
	}
}

// TestNormalizeEncodeOptionsDoesNotAddRefinementAllocation compares the normalization paths.
func TestNormalizeEncodeOptionsDoesNotAddRefinementAllocation(t *testing.T) {
	defaults := &EncodeOptions{}
	withRefinement := &EncodeOptions{Refinement: &RefinementOptions{}}

	defaultAllocs := testing.AllocsPerRun(100, func() {
		normalizedEncodeOptionsSink = normalizeEncodeOptions(defaults)
	})
	refinementAllocs := testing.AllocsPerRun(100, func() {
		normalizedEncodeOptionsSink = normalizeEncodeOptions(withRefinement)
	})

	if refinementAllocs > defaultAllocs {
		t.Fatalf(
			"normalization with empty refinement allocates %.0f times, defaults allocate %.0f times",
			refinementAllocs, defaultAllocs,
		)
	}
}

// TestEncodeOptionsConcurrentUse shares immutable options across encoders and container mip generation.
func TestEncodeOptionsConcurrentUse(t *testing.T) {
	usePCA := false
	colorTries := -1
	alphaTries := -1
	colorStep := 0
	lsqIters := -1
	opts := &EncodeOptions{
		QualityLevel:    QualityLevelFast,
		Workers:         1,
		GenerateMipmaps: true,
		Refinement: &RefinementOptions{
			UsePCA:     &usePCA,
			ColorTries: &colorTries,
			AlphaTries: &alphaTries,
			ColorStep:  &colorStep,
			LSQIters:   &lsqIters,
		},
	}
	img := image.NewNRGBA(image.Rect(0, 0, 8, 8))

	for i := range img.Pix {
		img.Pix[i] = byte(i * 17)
	}

	formats := []Format{FormatRGBA8, FormatBC1, FormatBC3, FormatBC4, FormatBC5, FormatBC7}

	zero := 0
	one := 1
	expectedOptions := &EncodeOptions{
		QualityLevel:    QualityLevelFast,
		Workers:         1,
		GenerateMipmaps: true,
		Refinement: &RefinementOptions{
			UsePCA:     &usePCA,
			ColorTries: &zero,
			AlphaTries: &zero,
			ColorStep:  &one,
			LSQIters:   &zero,
		},
	}
	want := make(map[Format][]byte, len(formats))

	for _, format := range formats {
		data, _, _, err := EncodeImageWithOptions(img, format, expectedOptions)
		if err != nil {
			t.Fatalf("prepare expected %v output: %v", format, err)
		}

		want[format] = data
	}

	const goroutineCount = 8

	errCh := make(chan error, goroutineCount*(len(formats)+2))

	var wg sync.WaitGroup

	wg.Add(goroutineCount)

	for worker := range goroutineCount {
		go func(worker int) {
			defer wg.Done()

			for _, format := range formats {
				data, _, _, err := EncodeImageWithOptions(img, format, opts)
				if err != nil {
					errCh <- fmt.Errorf("goroutine %d encode %v: %w", worker, format, err)

					continue
				}

				if !bytes.Equal(data, want[format]) {
					errCh <- fmt.Errorf("goroutine %d encode %v changed output", worker, format)
				}
			}

			if _, err := EncodeDDSWithOptions([]image.Image{img}, FormatBC3, opts); err != nil {
				errCh <- fmt.Errorf("goroutine %d encode DDS mipmaps: %w", worker, err)
			}

			if _, err := EncodeKTXWithOptions([]image.Image{img}, FormatBC3, opts); err != nil {
				errCh <- fmt.Errorf("goroutine %d encode KTX mipmaps: %w", worker, err)
			}
		}(worker)
	}

	wg.Wait()

	close(errCh)

	for err := range errCh {
		t.Error(err)
	}

	if colorTries != -1 || alphaTries != -1 || colorStep != 0 || lsqIters != -1 {
		t.Fatalf(
			"concurrent encoding changed caller values: ColorTries=%d AlphaTries=%d ColorStep=%d LSQIters=%d",
			colorTries, alphaTries, colorStep, lsqIters,
		)
	}
}
