// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/bcn

package bcn

import "image"

// encodeFacesWithOptions validates face dimensions and produces encoded face mip payloads.
// It is shared by DDS and KTX container encoders to keep container behavior identical.
func encodeFacesWithOptions(images []image.Image, format Format, opts *EncodeOptions) ([]Face, int, int, error) {
	if len(images) != 1 && len(images) != 6 {
		return nil, 0, 0, ErrExpectedOneOrSixImages
	}

	if err := validateByteFormat(format); err != nil {
		return nil, 0, 0, err
	}

	_, width, height, _, _, err := checkedImageLayout(images[0])
	if err != nil {
		return nil, 0, 0, err
	}

	for _, img := range images[1:] {
		_, imageWidth, imageHeight, _, _, err := checkedImageLayout(img)
		if err != nil {
			return nil, 0, 0, err
		}

		if imageWidth != width || imageHeight != height {
			return nil, 0, 0, ErrFacesDifferentDimensions
		}
	}

	if len(images) == 6 && width != height {
		return nil, 0, 0, ErrInvalidDimensions
	}

	options := normalizeEncodeOptions(opts)
	faces := make([]Face, len(images))

	for i, img := range images {
		if options.GenerateMipmaps {
			mips := GenerateMipmaps(img, options.UseSRGB)
			mipData := make([][]byte, len(mips))

			for level, mip := range mips {
				data, _, _, err := EncodeImageWithOptions(mip, format, &options)
				if err != nil {
					return nil, 0, 0, err
				}

				mipData[level] = data
			}

			faces[i] = Face{Mipmaps: mipData}

			continue
		}

		data, _, _, err := EncodeImageWithOptions(img, format, &options)
		if err != nil {
			return nil, 0, 0, err
		}

		faces[i] = Face{Mipmaps: [][]byte{data}}
	}

	return faces, width, height, nil
}
