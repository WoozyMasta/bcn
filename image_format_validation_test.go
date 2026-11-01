// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/bcn

package bcn

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"testing"
)

// TestContainerEncodersValidateBeforeMipmaps checks input rejection before pixel work.
func TestContainerEncodersValidateBeforeMipmaps(t *testing.T) {
	opts := &EncodeOptions{GenerateMipmaps: true}
	face := image.NewNRGBA(image.Rect(0, 0, 2, 1))
	faces := []image.Image{face, face, face, face, face, face}

	_, err := EncodeDDSWithOptions(faces, FormatBC1, opts)
	requireAPIError(t, err, ErrInvalidDimensions)

	_, err = EncodeKTXWithOptions([]image.Image{nil}, FormatUnknown, opts)
	requireAPIError(t, err, ErrUnsupportedFormat)
}

// TestImageAPIsValidateFormatsBeforeDispatch checks invalid formats across sizes and worker modes.
func TestImageAPIsValidateFormatsBeforeDispatch(t *testing.T) {
	formats := []struct {
		name   string
		format Format
		want   error
	}{
		{name: "BC6HU", format: FormatBC6HU, want: ErrBC6HUsesHDRAPI},
		{name: "BC6HS", format: FormatBC6HS, want: ErrBC6HUsesHDRAPI},
		{name: "unknown", format: FormatUnknown, want: ErrUnsupportedFormat},
		{name: "arbitrary", format: Format(255), want: ErrUnsupportedFormat},
	}
	sizes := []struct {
		width  int
		height int
	}{
		{width: 4, height: 4},
		{width: 128, height: 64},
	}
	workersList := []int{1, 2, 0}

	for _, format := range formats {
		for _, size := range sizes {
			for _, workers := range workersList {
				name := fmt.Sprintf("%s/%dx%d/workers-%d", format.name, size.width, size.height, workers)
				t.Run(name, func(t *testing.T) {
					input := image.NewNRGBA(image.Rect(0, 0, size.width, size.height))
					blockCount := ((size.width + 3) / 4) * ((size.height + 3) / 4)
					payload := make([]byte, blockCount*16)

					var encodeOptions *EncodeOptions

					var decodeOptions *DecodeOptions

					if workers != 0 {
						encodeOptions = &EncodeOptions{Workers: workers}
						decodeOptions = &DecodeOptions{Workers: workers}
					}

					encoded, _, _, err := EncodeImageWithOptions(input, format.format, encodeOptions)
					requireAPIError(t, err, format.want)

					if encoded != nil {
						t.Fatal("EncodeImageWithOptions returned output for invalid format")
					}

					if workers == 0 {
						encoded, _, _, err = EncodeImage(input, format.format)
						requireAPIError(t, err, format.want)

						if encoded != nil {
							t.Fatal("EncodeImage returned output for invalid format")
						}
					}

					encodeDst := bytes.Repeat([]byte{0xa5}, len(payload))
					encodeBefore := bytes.Clone(encodeDst)
					encoded, _, _, err = EncodeImageInto(encodeDst, input, format.format, encodeOptions)
					requireAPIError(t, err, format.want)

					if encoded != nil {
						t.Fatal("EncodeImageInto returned output for invalid format")
					}

					if !bytes.Equal(encodeDst, encodeBefore) {
						t.Fatal("EncodeImageInto modified dst for invalid format")
					}

					decoded, err := DecodeImageWithOptions(
						payload, size.width, size.height, format.format, decodeOptions,
					)

					requireAPIError(t, err, format.want)

					if decoded != nil {
						t.Fatal("DecodeImageWithOptions returned output for invalid format")
					}

					if workers == 0 {
						decoded, err = DecodeImage(payload, size.width, size.height, format.format)
						requireAPIError(t, err, format.want)

						if decoded != nil {
							t.Fatal("DecodeImage returned output for invalid format")
						}
					}

					decodeDst := image.NewNRGBA(image.Rect(0, 0, size.width, size.height))
					for i := range decodeDst.Pix {
						decodeDst.Pix[i] = 0xa5
					}

					decodeBefore := bytes.Clone(decodeDst.Pix)
					decoded, err = DecodeImageInto(
						decodeDst, payload, size.width, size.height, format.format, decodeOptions,
					)

					requireAPIError(t, err, format.want)

					if decoded != nil {
						t.Fatal("DecodeImageInto returned output for invalid format")
					}

					if !bytes.Equal(decodeDst.Pix, decodeBefore) {
						t.Fatal("DecodeImageInto modified dst for invalid format")
					}
				})
			}
		}
	}
}

// TestHDRImageAPIsRejectBeforeOutputAllocation checks HDR byte APIs allocate no output.
func TestHDRImageAPIsRejectBeforeOutputAllocation(t *testing.T) {
	const width, height = 128, 64

	input := image.NewNRGBA(image.Rect(0, 0, width, height))
	payload := make([]byte, ((width+3)/4)*((height+3)/4)*16)

	for _, format := range []Format{FormatBC6HU, FormatBC6HS} {
		for _, workers := range []int{1, 2} {
			encodeOptions := &EncodeOptions{Workers: workers}
			decodeOptions := &DecodeOptions{Workers: workers}

			encodeWithOptionsAllocs := testing.AllocsPerRun(5, func() {
				_, _, _, _ = EncodeImageWithOptions(input, format, encodeOptions)
			})
			if encodeWithOptionsAllocs != 0 {
				t.Errorf(
					"EncodeImageWithOptions(%v, workers=%d) allocations = %.0f, want 0",
					format, workers, encodeWithOptionsAllocs,
				)
			}

			encodeAllocs := testing.AllocsPerRun(5, func() {
				_, _, _, _ = EncodeImageInto(nil, input, format, encodeOptions)
			})
			if encodeAllocs != 0 {
				t.Errorf(
					"EncodeImageInto(%v, workers=%d) allocations = %.0f, want 0",
					format, workers, encodeAllocs,
				)
			}

			decodeAllocs := testing.AllocsPerRun(5, func() {
				_, _ = DecodeImageWithOptions(payload, width, height, format, decodeOptions)
			})
			if decodeAllocs != 0 {
				t.Errorf(
					"DecodeImageWithOptions(%v, workers=%d) allocations = %.0f, want 0",
					format, workers, decodeAllocs,
				)
			}

			decodeIntoAllocs := testing.AllocsPerRun(5, func() {
				_, _ = DecodeImageInto(nil, payload, width, height, format, decodeOptions)
			})
			if decodeIntoAllocs != 0 {
				t.Errorf(
					"DecodeImageInto(%v, workers=%d) allocations = %.0f, want 0",
					format, workers, decodeIntoAllocs,
				)
			}
		}
	}
}

// TestByteAPIValidationErrorOrder checks format, dimension, and input precedence.
func TestByteAPIValidationErrorOrder(t *testing.T) {
	formats := []struct {
		format Format
		want   error
	}{
		{format: FormatBC6HU, want: ErrBC6HUsesHDRAPI},
		{format: FormatBC6HS, want: ErrBC6HUsesHDRAPI},
		{format: FormatUnknown, want: ErrUnsupportedFormat},
		{format: Format(255), want: ErrUnsupportedFormat},
	}
	emptyImage := image.NewNRGBA(image.Rectangle{})
	validImage := image.NewNRGBA(image.Rect(0, 0, 4, 4))

	for _, test := range formats {
		t.Run(test.format.String(), func(t *testing.T) {
			_, _, _, err := EncodeImageWithOptions(nil, test.format, nil)
			requireAPIError(t, err, test.want)

			_, _, _, err = EncodeImageInto(nil, nil, test.format, nil)
			requireAPIError(t, err, test.want)

			_, _, _, err = EncodeImageWithOptions(emptyImage, test.format, nil)
			requireAPIError(t, err, test.want)

			_, _, _, err = EncodeImageInto(nil, emptyImage, test.format, nil)
			requireAPIError(t, err, test.want)

			_, err = DecodeImageWithOptions(nil, 0, 4, test.format, nil)
			requireAPIError(t, err, test.want)

			_, err = DecodeImageInto(nil, nil, 0, 4, test.format, nil)
			requireAPIError(t, err, test.want)

			_, err = encodeBlocksWithOptions(nil, 0, 4, test.format, nil)
			requireAPIError(t, err, test.want)

			_, err = decodeBlocksWithOptions(nil, 0, 4, test.format, nil)
			requireAPIError(t, err, test.want)

			_, err = encodeBlocksWithOptions(nil, 4, 4, test.format, nil)
			requireAPIError(t, err, test.want)

			_, err = decodeBlocksWithOptions(nil, 4, 4, test.format, nil)
			requireAPIError(t, err, test.want)

			_, _, _, err = EncodeImageWithOptions(validImage, test.format, nil)
			requireAPIError(t, err, test.want)

			_, err = DecodeImageWithOptions(nil, 4, 4, test.format, nil)
			requireAPIError(t, err, test.want)
		})
	}

	t.Run("valid format then invalid dimensions", func(t *testing.T) {
		_, _, _, err := EncodeImageWithOptions(emptyImage, FormatBC1, nil)
		requireAPIError(t, err, ErrInvalidDimensions)

		_, err = DecodeImageWithOptions(nil, 0, 4, FormatBC1, nil)
		requireAPIError(t, err, ErrInvalidDimensions)
	})

	t.Run("valid format then invalid payload", func(t *testing.T) {
		_, err := encodeBlocksWithOptions(nil, 4, 4, FormatBC1, nil)
		requireAPIError(t, err, ErrInvalidRGBALength)

		_, err = decodeBlocksWithOptions(nil, 4, 4, FormatBC1, nil)
		requireAPIError(t, err, ErrInsufficientData)
	})
}

// requireAPIError checks that err matches want through errors.Is.
func requireAPIError(t *testing.T, err, want error) {
	t.Helper()

	if !errors.Is(err, want) {
		t.Fatalf("error = %v, want errors.Is(_, %v)", err, want)
	}
}
