// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/bcn

package bcn

import (
	"encoding/binary"
	"runtime"
	"sync"
)

// decodeBlocks is a convenience wrapper that decodes with default options.
func decodeBlocks(data []byte, width, height int, format Format) ([]byte, error) {
	return decodeBlocksWithOptions(data, width, height, format, nil)
}

// decodeBlocksWithOptions decodes compressed or uncompressed payload into tight RGBA.
func decodeBlocksWithOptions(data []byte, width, height int, format Format, opts *DecodeOptions) ([]byte, error) {
	outSize, sourceSize, err := checkedDecodeSizes(data, width, height, format)
	if err != nil {
		return nil, err
	}

	out := make([]byte, outSize)
	if err := decodeBlocksIntoSized(out, data, width, height, format, opts, outSize, sourceSize); err != nil {
		return nil, err
	}

	return out, nil
}

// decodeBlocksInto decodes data into dst, which must be a tight width*height*4 RGBA buffer.
// It lets callers (e.g. image.NRGBA.Pix) skip a second allocation and copy.
// The decoded bytes are identical to decodeBlocksWithOptions.
func decodeBlocksInto(dst, data []byte, width, height int, format Format, opts *DecodeOptions) error {
	outSize, sourceSize, err := checkedDecodeSizes(data, width, height, format)
	if err != nil {
		return err
	}

	return decodeBlocksIntoSized(dst, data, width, height, format, opts, outSize, sourceSize)
}

// checkedDecodeSizes validates dimensions and payload length before output allocation or writes.
func checkedDecodeSizes(data []byte, width, height int, format Format) (outSize, sourceSize int, err error) {
	if err := validateByteFormat(format); err != nil {
		return 0, 0, err
	}

	outSize, err = checkedPixelBytes(width, height, 4)
	if err != nil {
		return 0, 0, err
	}

	blockSize := format.blockSize()

	if format.isCompressed() {
		sourceSize, err = checkedCompressedSize(width, height, blockSize)
	} else {
		sourceSize, err = checkedPixelBytes(width, height, blockSize)
	}

	if err != nil {
		return 0, 0, err
	}

	if len(data) < sourceSize {
		return 0, 0, ErrInsufficientData
	}

	return outSize, sourceSize, nil
}

// decodeBlocksIntoSized decodes after the input and destination sizes are validated.
func decodeBlocksIntoSized(
	dst, data []byte,
	width, height int,
	format Format,
	opts *DecodeOptions,
	outSize, sourceSize int,
) error {
	if len(dst) < outSize {
		return errBufferTooSmall
	}

	if !format.isCompressed() {
		expected := sourceSize

		switch format {
		case FormatRGBA8:
			copy(dst, data[:expected])

			return nil

		case FormatBGRA8:
			for i := 0; i < expected; i += 4 {
				dst[i] = data[i+2]
				dst[i+1] = data[i+1]
				dst[i+2] = data[i]
				dst[i+3] = data[i+3]
			}

			return nil

		case FormatBGRX8:
			for i := 0; i < expected; i += 4 {
				dst[i] = data[i+2]
				dst[i+1] = data[i+1]
				dst[i+2] = data[i]
				dst[i+3] = 255
			}

			return nil

		case FormatR8:
			for i, value := range data[:expected] {
				out := i * 4
				dst[out] = value
				dst[out+1] = value
				dst[out+2] = value
				dst[out+3] = 255
			}

			return nil

		case FormatRG8:
			for i := 0; i < expected; i += 2 {
				out := i * 2
				dst[out] = data[i]
				dst[out+1] = data[i+1]
				dst[out+2] = 0
				dst[out+3] = 255
			}

			return nil

		case FormatR8S:
			for i, value := range data[:expected] {
				out := i * 4
				value = u8FromSNORM(int(int8(value))) // #nosec G115 // reinterpret raw SNORM byte.
				dst[out] = value
				dst[out+1] = value
				dst[out+2] = value
				dst[out+3] = 255
			}

			return nil

		case FormatA8:
			for i, value := range data[:expected] {
				out := i * 4
				dst[out] = 0
				dst[out+1] = 0
				dst[out+2] = 0
				dst[out+3] = value
			}

			return nil

		case FormatRGB565:
			for src, outOffset := 0, 0; src < expected; src, outOffset = src+2, outOffset+4 {
				pixel := binary.LittleEndian.Uint16(data[src:])
				dst[outOffset] = unormToU8((pixel>>11)&0x1f, 31)
				dst[outOffset+1] = unormToU8((pixel>>5)&0x3f, 63)
				dst[outOffset+2] = unormToU8(pixel&0x1f, 31)
				dst[outOffset+3] = 255
			}

			return nil

		case FormatRGB8:
			for src, outOffset := 0, 0; src < expected; src, outOffset = src+3, outOffset+4 {
				copy(dst[outOffset:outOffset+3], data[src:src+3])

				dst[outOffset+3] = 255
			}

			return nil

		case FormatBGR8:
			for src, outOffset := 0, 0; src < expected; src, outOffset = src+3, outOffset+4 {
				dst[outOffset] = data[src+2]
				dst[outOffset+1] = data[src+1]
				dst[outOffset+2] = data[src]
				dst[outOffset+3] = 255
			}

			return nil

		case FormatRGBA5551:
			for src, outOffset := 0, 0; src < expected; src, outOffset = src+2, outOffset+4 {
				pixel := binary.LittleEndian.Uint16(data[src:])
				dst[outOffset] = unormToU8((pixel>>10)&0x1f, 31)
				dst[outOffset+1] = unormToU8((pixel>>5)&0x1f, 31)
				dst[outOffset+2] = unormToU8(pixel&0x1f, 31)
				dst[outOffset+3] = unormToU8(pixel>>15, 1)
			}

			return nil

		case FormatRGBA4444:
			for src, outOffset := 0, 0; src < expected; src, outOffset = src+2, outOffset+4 {
				pixel := binary.LittleEndian.Uint16(data[src:])
				dst[outOffset] = unormToU8((pixel>>8)&0xf, 15)
				dst[outOffset+1] = unormToU8((pixel>>4)&0xf, 15)
				dst[outOffset+2] = unormToU8(pixel&0xf, 15)
				dst[outOffset+3] = unormToU8(pixel>>12, 15)
			}

			return nil

		case FormatRG8S:
			for i := 0; i < expected; i += 2 {
				out := i * 2
				dst[out] = u8FromSNORM(int(int8(data[i])))     // #nosec G115 // reinterpret raw SNORM byte.
				dst[out+1] = u8FromSNORM(int(int8(data[i+1]))) // #nosec G115 // reinterpret raw SNORM byte.
				dst[out+2] = 0
				dst[out+3] = 255
			}

			return nil

		case FormatRGB10A2:
			for src, outOffset := 0, 0; src < expected; src, outOffset = src+4, outOffset+4 {
				pixel := binary.LittleEndian.Uint32(data[src:])
				dst[outOffset] = unorm10ToU8(uint16(pixel & 0x3ff))
				dst[outOffset+1] = unorm10ToU8(uint16((pixel >> 10) & 0x3ff))
				dst[outOffset+2] = unorm10ToU8(uint16((pixel >> 20) & 0x3ff))
				dst[outOffset+3] = unorm2ToU8(uint8(pixel >> 30))
			}

			return nil

		default:
			return ErrUnsupportedFormat
		}
	}

	bx, totalBlocks, err := checkedBlockGrid(width, height)
	if err != nil {
		return err
	}

	workers := runtime.GOMAXPROCS(0)
	if opts != nil {
		workers = opts.Workers
		if workers == 0 {
			workers = runtime.GOMAXPROCS(0)
		}
	}

	if workers > totalBlocks {
		workers = totalBlocks
	}

	if shouldParallelizeBlocks(totalBlocks, workers) {
		// Split block-space into contiguous ranges to keep writes non-overlapping.
		pool := getDecodePool(workers)

		var wg sync.WaitGroup

		wg.Add(workers)

		for w := 0; w < workers; w++ {
			start, end := splitBlockRange(totalBlocks, workers, w)

			pool.jobs <- decodeJob{
				start:  start,
				end:    end,
				bx:     bx,
				width:  width,
				height: height,
				format: format,
				data:   data,
				out:    dst,
				wg:     &wg,
			}
		}

		wg.Wait()

		return nil
	}

	return decodeBlockRange(format, data, dst, width, height, bx, 0, totalBlocks)
}

// expandBC4Block replicates 16 scalar samples into NRGBA gray pixels.
func expandBC4Block(block *[64]byte, alpha *[16]uint8) {
	for i := range 16 {
		block[i*4+0] = alpha[i]
		block[i*4+1] = alpha[i]
		block[i*4+2] = alpha[i]
		block[i*4+3] = 255
	}
}

// encodeBlocksWithOptions encodes tight RGBA pixels into the selected BCn format.
func encodeBlocksWithOptions(rgba []byte, width, height int, format Format, opts *EncodeOptions) ([]byte, error) {
	n, err := encodedBlocksSize(rgba, width, height, format)
	if err != nil {
		return nil, err
	}

	out := make([]byte, n)
	if err := encodeBlocksInto(out, rgba, width, height, format, opts); err != nil {
		return nil, err
	}

	return out, nil
}

// encodedBlocksSize validates the inputs
// and returns the encoded byte length for the format
// (block payload size when compressed, len(rgba) when uncompressed).
func encodedBlocksSize(rgba []byte, width, height int, format Format) (int, error) {
	if err := validateByteFormat(format); err != nil {
		return 0, err
	}

	inputSize, err := checkedPixelBytes(width, height, 4)
	if err != nil {
		return 0, err
	}

	blockSize := format.blockSize()

	if len(rgba) != inputSize {
		return 0, ErrInvalidRGBALength
	}

	if !format.isCompressed() {
		return checkedPixelBytes(width, height, blockSize)
	}

	return checkedCompressedSize(width, height, blockSize)
}

// encodeBlocksInto encodes rgba into dst,
// which must be at least encodedBlocksSize bytes.
// It lets callers reuse a buffer across encodes
// (the bytes are identical to encodeBlocksWithOptions).
func encodeBlocksInto(dst, rgba []byte, width, height int, format Format, opts *EncodeOptions) error {
	n, err := encodedBlocksSize(rgba, width, height, format)
	if err != nil {
		return err
	}

	if len(dst) < n {
		return errBufferTooSmall
	}

	out := dst[:n]

	if !format.isCompressed() {
		switch format {
		case FormatRGBA8:
			copy(out, rgba)

			return nil

		case FormatBGRA8:
			for i := 0; i < len(rgba); i += 4 {
				out[i] = rgba[i+2]
				out[i+1] = rgba[i+1]
				out[i+2] = rgba[i]
				out[i+3] = rgba[i+3]
			}

			return nil

		case FormatBGRX8:
			for i := 0; i < len(rgba); i += 4 {
				out[i] = rgba[i+2]
				out[i+1] = rgba[i+1]
				out[i+2] = rgba[i]
				out[i+3] = 255
			}

			return nil

		case FormatR8:
			for src, dst := 0, 0; src < len(rgba); src, dst = src+4, dst+1 {
				out[dst] = rgba[src]
			}

			return nil

		case FormatRG8:
			for src, dst := 0, 0; src < len(rgba); src, dst = src+4, dst+2 {
				out[dst] = rgba[src]
				out[dst+1] = rgba[src+1]
			}

			return nil

		case FormatR8S:
			for src, dst := 0, 0; src < len(rgba); src, dst = src+4, dst+1 {
				out[dst] = byte(int8(snormFromU8(rgba[src]))) // #nosec G115 // SNORM value is in [-127,127].
			}

			return nil

		case FormatA8:
			for src, dst := 0, 0; src < len(rgba); src, dst = src+4, dst+1 {
				out[dst] = rgba[src+3]
			}

			return nil

		case FormatRGB565:
			for src, dst := 0, 0; src < len(rgba); src, dst = src+4, dst+2 {
				pixel := u8ToUNORM(rgba[src], 31)<<11 |
					u8ToUNORM(rgba[src+1], 63)<<5 |
					u8ToUNORM(rgba[src+2], 31)
				binary.LittleEndian.PutUint16(out[dst:], pixel)
			}

			return nil

		case FormatRGB8:
			for src, dst := 0, 0; src < len(rgba); src, dst = src+4, dst+3 {
				copy(out[dst:dst+3], rgba[src:src+3])
			}

			return nil

		case FormatBGR8:
			for src, dst := 0, 0; src < len(rgba); src, dst = src+4, dst+3 {
				out[dst] = rgba[src+2]
				out[dst+1] = rgba[src+1]
				out[dst+2] = rgba[src]
			}

			return nil

		case FormatRGBA5551:
			for src, dst := 0, 0; src < len(rgba); src, dst = src+4, dst+2 {
				pixel := u8ToUNORM(rgba[src+3], 1)<<15 |
					u8ToUNORM(rgba[src], 31)<<10 |
					u8ToUNORM(rgba[src+1], 31)<<5 |
					u8ToUNORM(rgba[src+2], 31)
				binary.LittleEndian.PutUint16(out[dst:], pixel)
			}

			return nil

		case FormatRGBA4444:
			for src, dst := 0, 0; src < len(rgba); src, dst = src+4, dst+2 {
				pixel := u8ToUNORM(rgba[src+3], 15)<<12 |
					u8ToUNORM(rgba[src], 15)<<8 |
					u8ToUNORM(rgba[src+1], 15)<<4 |
					u8ToUNORM(rgba[src+2], 15)
				binary.LittleEndian.PutUint16(out[dst:], pixel)
			}

			return nil

		case FormatRG8S:
			for src, dst := 0, 0; src < len(rgba); src, dst = src+4, dst+2 {
				out[dst] = byte(int8(snormFromU8(rgba[src])))     // #nosec G115 // SNORM value is in [-127,127].
				out[dst+1] = byte(int8(snormFromU8(rgba[src+1]))) // #nosec G115 // SNORM value is in [-127,127].
			}

			return nil

		case FormatRGB10A2:
			for src, dst := 0, 0; src < len(rgba); src, dst = src+4, dst+4 {
				pixel := uint32(u8ToUNORM10(rgba[src])) |
					uint32(u8ToUNORM10(rgba[src+1]))<<10 |
					uint32(u8ToUNORM10(rgba[src+2]))<<20 |
					uint32(u8ToUNORM2(rgba[src+3]))<<30
				binary.LittleEndian.PutUint32(out[dst:], pixel)
			}

			return nil

		default:
			return ErrUnsupportedFormat
		}
	}

	options := normalizeEncodeOptions(opts)

	bx, totalBlocks, err := checkedBlockGrid(width, height)
	if err != nil {
		return err
	}

	workers := options.Workers
	if workers == 0 {
		workers = runtime.GOMAXPROCS(0)
	}

	if workers > totalBlocks {
		workers = totalBlocks
	}

	// Reuse one fallback pool when an expensive BC7 encode has too few blocks per requested worker.
	const bc7FallbackWorkers = 16

	parallel := shouldParallelizeBlocks(totalBlocks, workers)
	if !parallel &&
		format == FormatBC7 &&
		options.QualityLevel >= 4 &&
		workers > bc7FallbackWorkers &&
		shouldParallelizeBlocks(totalBlocks, bc7FallbackWorkers) {
		workers = bc7FallbackWorkers
		parallel = true
	}

	if parallel {
		// Encode worker ranges directly into preallocated output block slices.
		pool := getEncodePool(workers)

		var wg sync.WaitGroup

		wg.Add(workers)

		for w := 0; w < workers; w++ {
			start, end := splitBlockRange(totalBlocks, workers, w)

			pool.jobs <- encodeJob{
				start:   start,
				end:     end,
				bx:      bx,
				width:   width,
				height:  height,
				format:  format,
				options: options,
				rgba:    rgba,
				out:     out,
				wg:      &wg,
			}
		}

		wg.Wait()

		return nil
	}

	return encodeBlockRange(format, rgba, out, width, height, bx, 0, totalBlocks, options)
}

// u8ToUNORM10 maps an 8-bit normalized value to 10 bits with nearest rounding.
func u8ToUNORM10(v byte) uint16 {
	return uint16((uint32(v)*1023 + 127) / 255) // #nosec G115 // result is in [0,1023].
}

// unorm10ToU8 maps a 10-bit normalized value to 8 bits with nearest rounding.
func unorm10ToU8(v uint16) byte {
	return byte((uint32(v&0x3ff)*255 + 511) / 1023) // #nosec G115 // result is in [0,255].
}

// u8ToUNORM2 maps an 8-bit normalized value to 2 bits with nearest rounding.
func u8ToUNORM2(v byte) uint8 {
	return uint8((uint16(v)*3 + 127) / 255) // #nosec G115 // result is in [0,3].
}

// unorm2ToU8 maps a 2-bit normalized value to 8 bits with nearest rounding.
func unorm2ToU8(v uint8) byte {
	return byte((uint16(v&3)*255 + 1) / 3) // #nosec G115 // result is in [0,255].
}

// u8ToUNORM maps an 8-bit normalized value to limit with nearest rounding.
func u8ToUNORM(v byte, limit uint16) uint16 {
	return uint16((uint32(v)*uint32(limit) + 127) / 255) // #nosec G115 // result is in [0,limit].
}

// unormToU8 maps a normalized value in [0,limit] to 8 bits with nearest rounding.
func unormToU8(v, limit uint16) byte {
	return byte((uint32(v)*255 + uint32(limit)/2) / uint32(limit)) // #nosec G115 // result is in [0,255].
}
