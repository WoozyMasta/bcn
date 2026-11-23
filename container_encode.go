// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/bcn

package bcn

import (
	"image"
	"runtime"
)

// bc7MipTail pairs the already prepared mip images with their output buffers.
type bc7MipTail struct {
	mips []*image.NRGBA // Read-only mip levels in order.
	data [][]byte       // Writable compressed payload for each level.
}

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
	search := format == FormatBC7 && options.qualitySettings.bc7Partitions > 0
	procs, mipWorkers := 1, 1

	// Keep the entry processor count as an upper bound across all faces and levels.
	if options.Workers != 1 {
		procs = runtime.GOMAXPROCS(0)
		mipWorkers = procs

		if options.Workers <= 0 {
			options.Workers = procs

			if search {
				options.Workers = min(procs, searchAutoLimit)
			}
		} else {
			options.Workers = min(options.Workers, procs)
			mipWorkers = options.Workers
		}
	}

	faces := make([]Face, len(images))

	for i, img := range images {
		if options.GenerateMipmaps {
			mips := generateMipmaps(img, 0, options.UseSRGB, mipWorkers, procs)
			mipData := make([][]byte, len(mips))

			for level, mip := range mips {
				if level == 1 && search && options.Workers != 1 {
					encoded, err := encodeBC7MipTail(mips[1:], mipData[1:], options)
					if err != nil {
						return nil, 0, 0, err
					}

					if encoded {
						break
					}
				}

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

// encodeBC7MipTail shares one worker limit across the prepared levels of one face.
func encodeBC7MipTail(mips []*image.NRGBA, data [][]byte, options EncodeOptions) (bool, error) {
	const (
		tailBlockGrain = 32
		tailChunkGrain = 16
	)

	first := mips[0].Bounds()

	_, largest, err := checkedBlockGrid(first.Dx(), first.Dy())
	if err != nil {
		return false, err
	}

	workers, procs := blockWorkers(largest, options.Workers, tailBlockGrain, searchAutoLimit)
	if workers <= 1 {
		return false, nil
	}

	total := 0

	for i, mip := range mips {
		width, height := mip.Rect.Dx(), mip.Rect.Dy()

		size, err := encodedBlocksSize(mip.Pix, width, height, FormatBC7)
		if err != nil {
			return false, err
		}

		total, err = checkedAddInt(total, size/16)
		if err != nil {
			return false, err
		}

		data[i] = make([]byte, size)
	}

	lanes := &encodeLanes{
		tail:   &bc7MipTail{mips: mips, data: data},
		total:  total,
		chunks: min(total/tailChunkGrain, workers*8),
	}
	runEncodeLaneJobs(&encodeJob{options: options}, lanes, workers, procs)

	return true, nil
}

// encodeRange maps one flat chunk onto the encoded buffers it overlaps.
func (tail *bc7MipTail) encodeRange(start, end int, options EncodeOptions) {
	for i, mip := range tail.mips {
		out := tail.data[i]
		blocks := len(out) / 16

		if start < blocks {
			width, height := mip.Rect.Dx(), mip.Rect.Dy()
			bx := 1 + (width-1)/4
			encodeRangeBC7(mip.Pix, out, width, height, bx, start, min(end, blocks), options)

			if end <= blocks {
				return
			}
		}

		start = max(0, start-blocks)
		end -= blocks
	}
}
