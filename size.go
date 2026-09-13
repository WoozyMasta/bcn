// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/bcn

package bcn

// maxIntValue is the largest positive size representable on the current architecture.
const maxIntValue = int(^uint(0) >> 1)

// checkedMulInt multiplies non-negative sizes without overflowing int.
func checkedMulInt(a, b int) (int, error) {
	if a < 0 || b < 0 {
		return 0, ErrSizeOverflow
	}

	if a != 0 && b != 0 && a > maxIntValue/b {
		return 0, ErrSizeOverflow
	}

	return a * b, nil
}

// checkedAddInt adds non-negative sizes without overflowing int.
func checkedAddInt(a, b int) (int, error) {
	if a < 0 || b < 0 || b > maxIntValue-a {
		return 0, ErrSizeOverflow
	}

	return a + b, nil
}

// checkedPositiveDifference returns max-min when it is positive and representable.
func checkedPositiveDifference(upperBound, lowerBound int) (int, error) {
	if upperBound <= lowerBound {
		return 0, ErrInvalidDimensions
	}

	if lowerBound < 0 && upperBound > maxIntValue+lowerBound {
		return 0, ErrSizeOverflow
	}

	return upperBound - lowerBound, nil
}

// checkedPixelCount validates dimensions and returns their product.
func checkedPixelCount(width, height int) (int, error) {
	if width <= 0 || height <= 0 {
		return 0, ErrInvalidDimensions
	}

	return checkedMulInt(width, height)
}

// checkedPixelBytes returns the byte size of a tight pixel buffer.
func checkedPixelBytes(width, height, bytesPerPixel int) (int, error) {
	if bytesPerPixel <= 0 {
		return 0, ErrSizeOverflow
	}

	pixels, err := checkedPixelCount(width, height)
	if err != nil {
		return 0, err
	}

	return checkedMulInt(pixels, bytesPerPixel)
}

// checkedHDRSizes validates BC6H sample counts, sample storage, and block bytes.
func checkedHDRSizes(width, height, bytesPerSample int) (
	sampleCount, blocksX, totalBlocks, compressedBytes int,
	err error,
) {
	if bytesPerSample <= 0 {
		return 0, 0, 0, 0, ErrSizeOverflow
	}

	pixelCount, err := checkedPixelCount(width, height)
	if err != nil {
		return 0, 0, 0, 0, err
	}

	sampleCount, err = checkedMulInt(pixelCount, 3)
	if err != nil {
		return 0, 0, 0, 0, err
	}

	if _, err := checkedMulInt(sampleCount, bytesPerSample); err != nil {
		return 0, 0, 0, 0, err
	}

	blocksX, totalBlocks, err = checkedBlockGrid(width, height)
	if err != nil {
		return 0, 0, 0, 0, err
	}

	compressedBytes, err = checkedMulInt(totalBlocks, 16)
	if err != nil {
		return 0, 0, 0, 0, err
	}

	return sampleCount, blocksX, totalBlocks, compressedBytes, nil
}

// checkedBlockGrid returns the 4x4 block dimensions and their product.
func checkedBlockGrid(width, height int) (blocksX, total int, err error) {
	if width <= 0 || height <= 0 {
		return 0, 0, ErrInvalidDimensions
	}

	blocksX = ceilDiv4(width)
	blocksY := ceilDiv4(height)

	total, err = checkedMulInt(blocksX, blocksY)
	if err != nil {
		return 0, 0, err
	}

	return blocksX, total, nil
}

// ceilDiv4 divides a positive dimension into 4-pixel blocks without addition overflow.
func ceilDiv4(value int) int {
	blocks := value / 4
	if value%4 != 0 {
		blocks++
	}

	return blocks
}

// checkedCompressedSize returns the byte size of a compressed block grid.
func checkedCompressedSize(width, height, bytesPerBlock int) (int, error) {
	if bytesPerBlock <= 0 {
		return 0, ErrSizeOverflow
	}

	_, blocks, err := checkedBlockGrid(width, height)
	if err != nil {
		return 0, err
	}

	return checkedMulInt(blocks, bytesPerBlock)
}

// checkedAlignedRowBytes returns tight and aligned row sizes.
func checkedAlignedRowBytes(width, bytesPerPixel, alignment int) (tight, aligned int, err error) {
	if width <= 0 || bytesPerPixel <= 0 || alignment <= 0 {
		return 0, 0, ErrInvalidDimensions
	}

	tight, err = checkedMulInt(width, bytesPerPixel)
	if err != nil {
		return 0, 0, err
	}

	padding := (alignment - tight%alignment) % alignment

	aligned, err = checkedAddInt(tight, padding)
	if err != nil {
		return 0, 0, err
	}

	return tight, aligned, nil
}

// shouldParallelizeBlocks decides whether each worker has enough blocks to justify dispatch.
func shouldParallelizeBlocks(total, workers int) bool {
	return workers > 1 && workers <= total && total/workers >= 256
}

// splitBlockRange partitions total blocks into balanced, contiguous worker ranges.
func splitBlockRange(total, workers, worker int) (start, end int) {
	quotient := total / workers
	remainder := total % workers
	start = worker*quotient + min(worker, remainder)
	end = start + quotient

	if worker < remainder {
		end++
	}

	return start, end
}
