// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/bcn

package bcn

import (
	"bytes"
	"fmt"
	"testing"
)

// TestColorStepOverrideRange clamps RGB565 endpoint search radii and preserves options.
func TestColorStepOverrideRange(t *testing.T) {
	maxInt := int(^uint(0) >> 1)
	minInt := -maxInt - 1
	zero := 0
	one := 1

	steps := []struct {
		name  string
		value int
		want  int
	}{
		{name: "min-int", value: minInt, want: 1},
		{name: "zero", value: 0, want: 1},
		{name: "one", value: 1, want: 1},
		{name: "two", value: 2, want: 2},
		{name: "three", value: 3, want: 2},
		{name: "max-int", value: maxInt, want: 2},
	}
	tries := []struct {
		name  string
		value *int
		want  int
	}{
		{name: "default", want: 64},
		{name: "zero", value: &zero, want: 0},
		{name: "one", value: &one, want: 1},
	}

	for _, stepTest := range steps {
		for _, triesTest := range tries {
			t.Run(stepTest.name+"/tries-"+triesTest.name, func(t *testing.T) {
				step := stepTest.value
				opts := &EncodeOptions{
					QualityLevel: QualityLevelBalanced,
					Refinement: &RefinementOptions{
						ColorTries: triesTest.value,
						ColorStep:  &step,
					},
				}
				normalized := normalizeEncodeOptions(opts)

				settings := qualitySettingsForOpts(normalized)
				if settings.colorStep != stepTest.want {
					t.Errorf("normalized ColorStep = %d, want %d", settings.colorStep, stepTest.want)
				}

				if settings.colorTries != triesTest.want {
					t.Errorf("normalized ColorTries = %d, want %d", settings.colorTries, triesTest.want)
				}

				if step != stepTest.value || opts.Refinement.ColorStep != &step {
					t.Errorf("normalization changed caller ColorStep or its pointer")
				}
			})
		}
	}
}

// TestBC1ColorStepThreeDoesNotOverflowCandidateScratch uses the reported panic block.
func TestBC1ColorStepThreeDoesNotOverflowCandidateScratch(_ *testing.T) {
	var block [16]rgba8

	for i := range block {
		block[i] = rgba8{
			r: uint8(80 + 5*i),
			g: uint8(90 + 4*i),
			b: uint8(100 + 3*i),
			a: 255,
		}
	}

	tries := 1
	step := 3
	opts := normalizeEncodeOptions(&EncodeOptions{
		QualityLevel: QualityLevelBalanced,
		Refinement: &RefinementOptions{
			ColorTries: &tries,
			ColorStep:  &step,
		},
	})

	_ = encodeBlockBC1WithOptions(block, opts)
}

// TestPublicBCEncodersClampColorStep covers BC1/2/3 with sequential and parallel workers.
func TestPublicBCEncodersClampColorStep(t *testing.T) {
	const width, height = 128, 64

	rgba := make([]byte, width*height*4)

	for blockY := 0; blockY < height; blockY += 4 {
		for blockX := 0; blockX < width; blockX += 4 {
			for i := range 16 {
				x := blockX + i%4
				y := blockY + i/4
				offset := (y*width + x) * 4
				rgba[offset] = uint8(80 + 5*i)
				rgba[offset+1] = uint8(90 + 4*i)
				rgba[offset+2] = uint8(100 + 3*i)
				rgba[offset+3] = 255
			}
		}
	}

	encoders := []struct {
		name   string
		encode func([]byte, int, int, *EncodeOptions) ([]byte, error)
	}{
		{name: "BC1", encode: EncodeBC1WithOptions},
		{name: "BC2", encode: EncodeBC2WithOptions},
		{name: "BC3", encode: EncodeBC3WithOptions},
	}

	for _, workers := range []int{1, 2} {
		for _, encoder := range encoders {
			t.Run(fmt.Sprintf("%s-workers-%d", encoder.name, workers), func(t *testing.T) {
				tries := 1
				step := 3
				opts := &EncodeOptions{
					QualityLevel: QualityLevelBalanced,
					Workers:      workers,
					Refinement: &RefinementOptions{
						ColorTries: &tries,
						ColorStep:  &step,
					},
				}

				got, err := encoder.encode(rgba, width, height, opts)
				if err != nil {
					t.Fatalf("encode with ColorStep=3: %v", err)
				}

				stepTwo := 2
				wantOptions := &EncodeOptions{
					QualityLevel: QualityLevelBalanced,
					Workers:      workers,
					Refinement: &RefinementOptions{
						ColorTries: &tries,
						ColorStep:  &stepTwo,
					},
				}

				want, err := encoder.encode(rgba, width, height, wantOptions)
				if err != nil {
					t.Fatalf("encode with ColorStep=2: %v", err)
				}

				if !bytes.Equal(got, want) {
					t.Fatal("ColorStep=3 did not clamp to ColorStep=2")
				}

				if step != 3 || opts.Refinement.ColorStep != &step {
					t.Fatal("encoding changed caller ColorStep or its pointer")
				}
			})
		}
	}
}
