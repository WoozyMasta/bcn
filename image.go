// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/bcn

package bcn

import (
	"encoding/binary"
	"image"
	"image/color"
	"image/draw"
	"reflect"
)

// EncodeImage encodes an image.Image into BCn blocks using default options.
//
// The input is sampled as NRGBA (8-bit per channel).
func EncodeImage(img image.Image, format Format) ([]byte, int, int, error) {
	return EncodeImageWithOptions(img, format, nil)
}

// EncodeImageWithOptions encodes an image.Image into BCn blocks with options.
//
// This is the main entry point for quality level and mipmap behavior.
func EncodeImageWithOptions(img image.Image, format Format, opts *EncodeOptions) ([]byte, int, int, error) {
	if err := validateByteFormat(format); err != nil {
		return nil, 0, 0, err
	}

	rgba, width, height, err := imageToTightRGBA(img)
	if err != nil {
		return nil, 0, 0, err
	}

	data, err := encodeBlocksWithOptions(rgba, width, height, format, opts)

	return data, width, height, err
}

// EncodeImageInto encodes img into dst, a caller-owned buffer reused across calls,
// and returns the encoded slice plus the image dimensions.
// dst is reallocated only when its capacity is too small;
// pass the returned slice back on the next call to reuse it.
// The output is identical to EncodeImageWithOptions.
func EncodeImageInto(dst []byte, img image.Image, format Format, opts *EncodeOptions) ([]byte, int, int, error) {
	if err := validateByteFormat(format); err != nil {
		return nil, 0, 0, err
	}

	rgba, width, height, err := imageToTightRGBA(img)
	if err != nil {
		return nil, 0, 0, err
	}

	n, err := encodedBlocksSize(rgba, width, height, format)
	if err != nil {
		return nil, 0, 0, err
	}

	if cap(dst) < n {
		dst = make([]byte, n)
	} else {
		dst = dst[:n]
	}

	if err := encodeBlocksInto(dst, rgba, width, height, format, opts); err != nil {
		return nil, 0, 0, err
	}

	return dst, width, height, nil
}

// DecodeImage decodes BCn blocks into a new image.NRGBA.
func DecodeImage(data []byte, width, height int, format Format) (*image.NRGBA, error) {
	return DecodeImageWithOptions(data, width, height, format, nil)
}

// DecodeImageWithOptions decodes BCn blocks into a new image.NRGBA with options.
func DecodeImageWithOptions(data []byte, width, height int, format Format, opts *DecodeOptions) (*image.NRGBA, error) {
	if err := validateByteFormat(format); err != nil {
		return nil, err
	}

	outSize, sourceSize, err := checkedDecodeSizes(data, width, height, format)
	if err != nil {
		return nil, err
	}

	// Decode straight into the destination Pix to skip a second width*height*4 allocation and copy.
	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	if err := decodeBlocksIntoSized(img.Pix, data, width, height, format, opts, outSize, sourceSize); err != nil {
		return nil, err
	}

	return img, nil
}

// DecodeImageInto decodes BCn blocks into a reusable destination image and returns it.
// When dst is non-nil and its Pix capacity is large enough,
// the existing buffer is reused (no allocation); otherwise a new image is allocated.
// Pass the returned image back on the next call
// to reuse its buffer across decodes of varying sizes.
func DecodeImageInto(
	dst *image.NRGBA,
	data []byte,
	width, height int,
	format Format,
	opts *DecodeOptions,
) (*image.NRGBA, error) {
	if err := validateByteFormat(format); err != nil {
		return nil, err
	}

	outSize, sourceSize, err := checkedDecodeSizes(data, width, height, format)
	if err != nil {
		return nil, err
	}

	var pix []byte

	if dst != nil && cap(dst.Pix) >= outSize {
		pix = dst.Pix[:outSize]
	} else {
		pix = make([]byte, outSize)
	}

	img := &image.NRGBA{Pix: pix, Stride: width * 4, Rect: image.Rect(0, 0, width, height)}
	if err := decodeBlocksIntoSized(img.Pix, data, width, height, format, opts, outSize, sourceSize); err != nil {
		return nil, err
	}

	return img, nil
}

// AsNRGBA converts a slice of RGBA bytes into an image.NRGBA without copying.
// The caller must provide positive dimensions whose RGBA byte size fits in int,
// and a slice with at least that many bytes.
func AsNRGBA(rgba []byte, width, height int) *image.NRGBA {
	return &image.NRGBA{
		Pix:    rgba,
		Stride: width * 4,
		Rect:   image.Rect(0, 0, width, height),
	}
}

// SolidImage returns a solid-color NRGBA image for tests and examples.
// width and height must be positive and their RGBA byte size must fit in int.
func SolidImage(width, height int, c color.NRGBA) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, width, height))

	for y := range height {
		for x := range width {
			i := y*img.Stride + x*4
			img.Pix[i+0] = c.R
			img.Pix[i+1] = c.G
			img.Pix[i+2] = c.B
			img.Pix[i+3] = c.A
		}
	}

	return img
}

// imageToTightRGBA returns image pixels as a tight width*height*4 buffer.
// An already-tight, origin-anchored NRGBA image is read in place.
func imageToTightRGBA(img image.Image) (rgba []byte, width, height int, err error) {
	bounds, width, height, byteSize, rowBytes, err := checkedImageLayout(img)
	if err != nil {
		return nil, 0, 0, err
	}

	switch source := img.(type) {
	case *image.NRGBA:
		if err := validateImagePix(source.Stride, len(source.Pix), rowBytes, height); err != nil {
			return nil, 0, 0, err
		}

		if source.Rect.Min.X == 0 && source.Rect.Min.Y == 0 && source.Stride == rowBytes {
			return source.Pix[:byteSize:byteSize], width, height, nil
		}

		rgba = make([]byte, byteSize)

		for y := range height {
			srcOffset := source.PixOffset(bounds.Min.X, bounds.Min.Y+y)
			copy(rgba[y*rowBytes:(y+1)*rowBytes], source.Pix[srcOffset:srcOffset+rowBytes])
		}

		return rgba, width, height, nil

	case *image.RGBA:
		if err := validateImagePix(source.Stride, len(source.Pix), rowBytes, height); err != nil {
			return nil, 0, 0, err
		}

		rgba = make([]byte, byteSize)
		copyRGBAAsNRGBA(rgba, source, rowBytes)

		return rgba, width, height, nil
	}

	rgba = make([]byte, byteSize)
	dst := &image.NRGBA{
		Pix:    rgba,
		Stride: rowBytes,
		Rect:   image.Rect(0, 0, width, height),
	}

	draw.Draw(dst, dst.Bounds(), img, bounds.Min, draw.Src)

	return rgba, width, height, nil
}

// copyRGBAAsNRGBA copies RGBA pixels into a tight buffer with straight alpha.
func copyRGBAAsNRGBA(dst []byte, src *image.RGBA, rowBytes int) {
	if len(dst) == 0 {
		return
	}

	if src.Stride == rowBytes {
		copy(dst, src.Pix[:len(dst)])
	} else {
		for row := range len(dst) / rowBytes {
			dstOffset := row * rowBytes
			srcOffset := row * src.Stride
			copy(dst[dstOffset:dstOffset+rowBytes], src.Pix[srcOffset:srcOffset+rowBytes])
		}
	}

	unpremultiplyRGBA(dst)
}

// unpremultiplyRGBA converts copied RGBA pixels in place, skipping opaque runs.
func unpremultiplyRGBA(pix []byte) {
	// Each 64-bit word holds two pixels, with alpha in the high byte of each.
	const opaque = 0xff000000ff000000

	for len(pix) >= 32 {
		block := pix[:32]
		alpha := binary.LittleEndian.Uint64(block) &
			binary.LittleEndian.Uint64(block[8:]) &
			binary.LittleEndian.Uint64(block[16:]) &
			binary.LittleEndian.Uint64(block[24:])

		if alpha&opaque != opaque {
			unpremultiplyRGBAPixels(block)
		}

		pix = pix[32:]
	}

	unpremultiplyRGBAPixels(pix)
}

// unpremultiplyRGBAPixels applies the same conversion as color.NRGBAModel.
func unpremultiplyRGBAPixels(pix []byte) {
	for ; len(pix) >= 4; pix = pix[4:] {
		pixel := pix[:4]
		alpha := uint32(pixel[3])

		switch alpha {
		case 0:
			clear(pixel[:3])

		case 255:
			// Opaque pixels already store straight RGB.

		default:
			// The expansion of both samples and alpha to 16 bits cancels in the ratio.
			for c := range 3 {
				pixel[c] = uint8((uint32(pixel[c]) * 0xffff / alpha) >> 8) // #nosec G115 // Match NRGBAModel.
			}
		}
	}
}

// checkedImageLayout validates image bounds and known pixel-buffer layouts.
func checkedImageLayout(img image.Image) (
	bounds image.Rectangle,
	width, height, byteSize, rowBytes int,
	err error,
) {
	if isNilImage(img) {
		return image.Rectangle{}, 0, 0, 0, 0, ErrInvalidImage
	}

	bounds = img.Bounds()

	width, err = checkedPositiveDifference(bounds.Max.X, bounds.Min.X)
	if err != nil {
		return image.Rectangle{}, 0, 0, 0, 0, err
	}

	height, err = checkedPositiveDifference(bounds.Max.Y, bounds.Min.Y)
	if err != nil {
		return image.Rectangle{}, 0, 0, 0, 0, err
	}

	byteSize, err = checkedPixelBytes(width, height, 4)
	if err != nil {
		return image.Rectangle{}, 0, 0, 0, 0, err
	}

	rowBytes, err = checkedMulInt(width, 4)
	if err != nil {
		return image.Rectangle{}, 0, 0, 0, 0, err
	}

	switch source := img.(type) {
	case *image.NRGBA:
		err = validateImagePix(source.Stride, len(source.Pix), rowBytes, height)

	case *image.RGBA:
		err = validateImagePix(source.Stride, len(source.Pix), rowBytes, height)
	}

	if err != nil {
		return image.Rectangle{}, 0, 0, 0, 0, err
	}

	return bounds, width, height, byteSize, rowBytes, nil
}

// validateImagePix verifies a concrete image's row layout and backing slice.
func validateImagePix(stride, pixLength, rowBytes, height int) error {
	if stride < rowBytes || stride < 0 {
		return ErrInvalidImage
	}

	lastRow, err := checkedMulInt(height-1, stride)
	if err != nil {
		return err
	}

	need, err := checkedAddInt(lastRow, rowBytes)
	if err != nil {
		return err
	}

	if need > pixLength {
		return ErrInvalidImage
	}

	return nil
}

// isNilImage detects nil values stored in an image.Image interface.
func isNilImage(img image.Image) bool {
	if img == nil {
		return true
	}

	value := reflect.ValueOf(img)
	switch value.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return value.IsNil()

	default:
		return false
	}
}
