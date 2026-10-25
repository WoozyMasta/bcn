// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/bcn

package bcn

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"io"
)

const (
	// ktxEndianness is the canonical little-endian marker.
	ktxEndianness = KTXEndianness
	// ktxHeaderSize is the size of the fixed KTX v1 header, including the identifier.
	ktxHeaderSize = 64
	// maxKTXStreamBytes bounds header-driven allocations for readers of unknown length.
	maxKTXStreamBytes = 256 << 20
)

// KTX represents a KTX v1 texture with BCn payload.
//
// Faces is 1 for 2D textures or 6 for cubemaps.
type KTX struct {
	Faces  []Face // Faces of the texture.
	Format Format // Format of the texture.
	Width  int    // Width of the texture.
	Height int    // Height of the texture.
}

// IsCubemap reports whether the KTX contains six faces.
func (k *KTX) IsCubemap() bool {
	return len(k.Faces) == 6
}

// ReadKTX parses a KTX v1 stream with BCn or supported uncompressed payload.
// Arrays and 3D textures are rejected.
// For readers other than [bytes.Reader] and [bytes.Buffer], ReadKTX returns
// [ErrKTXStreamTooLarge] if the encoded size including headers exceeds 256 MiB.
func ReadKTX(r io.Reader) (*KTX, error) {
	var header KTXHeader

	if err := binary.Read(r, binary.LittleEndian, &header); err != nil {
		return nil, err
	}

	if header.Identifier != KTXIdentifier {
		return nil, ErrInvalidKTXIdentifier
	}

	if header.Endianness != ktxEndianness {
		return nil, ErrUnsupportedKTXEndianness
	}

	if header.NumberOfArrayElements > 0 {
		return nil, ErrKTXArraysNotSupported
	}

	if header.PixelDepth != 0 {
		return nil, ErrKTX3DNotSupported
	}

	format, err := ktxFormatFromHeader(&header)
	if err != nil {
		return nil, err
	}

	mipCount, err := intFromUint32(header.NumberOfMipmapLevels)
	if err != nil {
		return nil, err
	}

	faceCount, err := intFromUint32(header.NumberOfFaces)
	if err != nil {
		return nil, err
	}

	if faceCount != 1 && faceCount != 6 {
		return nil, ErrInvalidFaceCount
	}

	width, err := intFromUint32(header.PixelWidth)
	if err != nil {
		return nil, err
	}

	height, err := intFromUint32(header.PixelHeight)
	if err != nil {
		return nil, err
	}

	if width <= 0 || height <= 0 {
		return nil, ErrInvalidDimensions
	}

	if faceCount == 6 && width != height {
		return nil, fmt.Errorf("non-square KTX cubemap %dx%d: %w", width, height, ErrInvalidDimensions)
	}

	mipCount = max(mipCount, 1)

	// The larger dimension must still be at least one at the last mip level.
	if max(width, height)>>(mipCount-1) == 0 {
		return nil, ErrInvalidKTXMipmapCount
	}

	uncompressed := !format.isCompressed()
	metadataBytes := int64(header.BytesOfKeyValueData)

	// Dimensions are uint32, allowing at most 32 mip levels.
	var imageSizes [32]uint32

	remainingBytes := metadataBytes + 4*int64(mipCount)
	for mip := range mipCount {
		mipW, mipH := max(1, width>>mip), max(1, height>>mip)

		var expected uint32

		if uncompressed {
			expected, err = ktxUncompressedMipSize(mipW, mipH, format.blockSize())
		} else {
			size, sizeErr := mipSize(format, mipW, mipH)
			if sizeErr != nil {
				return nil, sizeErr
			}

			expected, err = uint32FromInt(size)
		}

		if err != nil {
			return nil, err
		}

		imageSizes[mip] = expected

		// BCn blocks and padded raw rows are 4-byte aligned, so cube and mip padding are empty.
		remainingBytes += int64(expected) * int64(faceCount)
	}

	remaining := -1

	switch src := r.(type) {
	case *bytes.Reader:
		remaining = src.Len()

	case *bytes.Buffer:
		remaining = src.Len()
	}

	if remaining < 0 {
		if remainingBytes > maxKTXStreamBytes-ktxHeaderSize {
			return nil, ErrKTXStreamTooLarge
		}
	} else if int64(remaining) < remainingBytes {
		if remaining == 0 {
			return nil, io.EOF
		}

		return nil, io.ErrUnexpectedEOF
	}

	if metadataBytes > 0 {
		if _, err := io.CopyN(io.Discard, r, metadataBytes); err != nil {
			return nil, err
		}
	}

	faces := make([]Face, faceCount)
	for face := range faceCount {
		faces[face].Mipmaps = make([][]byte, mipCount)
	}

	for mip, expected := range imageSizes[:mipCount] {
		var imageSize uint32

		if err := binary.Read(r, binary.LittleEndian, &imageSize); err != nil {
			return nil, err
		}

		// Keep accepting a zero imageSize for uncompressed KTX.
		if imageSize != expected && (!uncompressed || imageSize != 0) {
			return nil, fmt.Errorf("KTX mip %d imageSize %d, want %d: %w",
				mip, imageSize, expected, ErrMipmapSizeMismatch)
		}

		imageSizeInt, err := intFromUint32(expected)
		if err != nil {
			return nil, err
		}

		for face := range faceCount {
			buf := make([]byte, imageSizeInt)
			if _, err := io.ReadFull(r, buf); err != nil {
				return nil, err
			}

			if uncompressed {
				mipW, mipH := max(1, width>>mip), max(1, height>>mip)

				faces[face].Mipmaps[mip], err = ktxUncompressedToTight(
					buf, mipW, mipH, format, header.GlFormat,
				)
				if err != nil {
					return nil, err
				}
			} else {
				faces[face].Mipmaps[mip] = buf
			}
		}
	}

	return &KTX{Format: format, Width: width, Height: height, Faces: faces}, nil
}

// DecodeKTX decodes the first face/mip level of a KTX into an image.
// This is a convenience wrapper around ReadKTX + DecodeImageWithOptions with nil options.
func DecodeKTX(r io.Reader) (*KTX, *image.NRGBA, error) {
	return DecodeKTXWithOptions(r, nil)
}

// DecodeKTXWithOptions decodes the first face/mip level of a KTX into an image with options.
// This is a convenience wrapper around ReadKTX + DecodeImageWithOptions.
func DecodeKTXWithOptions(r io.Reader, opts *DecodeOptions) (*KTX, *image.NRGBA, error) {
	k, err := ReadKTX(r)
	if err != nil {
		return nil, nil, err
	}

	if len(k.Faces) == 0 || len(k.Faces[0].Mipmaps) == 0 {
		return k, nil, ErrNoMipmaps
	}

	img, err := DecodeImageWithOptions(k.Faces[0].Mipmaps[0], k.Width, k.Height, k.Format, opts)
	if err != nil {
		return k, nil, err
	}

	return k, img, nil
}

// Write serializes the KTX to a stream.
// Each mipmap must contain exactly the bytes for its dimensions and format.
// Uncompressed mipmaps use tightly packed rows.
func (k *KTX) Write(w io.Writer) error {
	if k == nil {
		return ErrNilKTX
	}

	if k.Width <= 0 || k.Height <= 0 {
		return ErrInvalidDimensions
	}

	compressed := k.Format.isCompressed()
	if !compressed {
		switch k.Format {
		case FormatR8, FormatRG8,
			FormatRGB8, FormatBGR8,
			FormatRGBA8, FormatBGRA8,
			FormatR8S, FormatRG8S,
			FormatA8,
			FormatRGB565, FormatRGBA5551, FormatRGBA4444,
			FormatRGB10A2:
		default:
			return fmt.Errorf("KTX encode format %d: %w", k.Format, ErrUnsupportedFormat)
		}
	}

	if len(k.Faces) == 0 {
		return ErrNoFaces
	}

	if len(k.Faces) != 1 && len(k.Faces) != 6 {
		return ErrInvalidFaceCount
	}

	mipCount := len(k.Faces[0].Mipmaps)
	if mipCount == 0 {
		return ErrNoMipmaps
	}

	for i := range k.Faces {
		if len(k.Faces[i].Mipmaps) != mipCount {
			return ErrMipmapCountMismatch
		}
	}

	width, err := uint32FromInt(k.Width)
	if err != nil {
		return err
	}

	height, err := uint32FromInt(k.Height)
	if err != nil {
		return err
	}

	if k.IsCubemap() && width != height {
		return fmt.Errorf("non-square KTX cubemap %dx%d: %w", width, height, ErrInvalidDimensions)
	}

	// The larger dimension must still be at least one at the last mip level.
	if max(width, height)>>(mipCount-1) == 0 {
		return ErrInvalidKTXMipmapCount
	}

	faceCount, err := uint32FromInt(len(k.Faces))
	if err != nil {
		return err
	}

	mipCount32, err := uint32FromInt(mipCount)
	if err != nil {
		return err
	}

	// Dimensions are uint32, allowing at most 32 mip levels.
	var imageSizes [32]uint32

	var totalPayload int

	for mip := range mipCount {
		mipW, mipH := max(1, k.Width>>mip), max(1, k.Height>>mip)

		tightSize, err := mipSize(k.Format, mipW, mipH)
		if err != nil {
			return err
		}

		if compressed {
			imageSizes[mip], err = uint32FromInt(tightSize)
		} else {
			imageSizes[mip], err = ktxUncompressedMipSize(mipW, mipH, k.Format.blockSize())
		}

		if err != nil {
			return err
		}

		for i, face := range k.Faces {
			if got := len(face.Mipmaps[mip]); got != tightSize {
				return fmt.Errorf("KTX face %d mip %d has %d bytes, want %d: %w",
					i, mip, got, tightSize, ErrMipmapSizeMismatch)
			}
		}

		imageSizeInt, err := intFromUint32(imageSizes[mip])
		if err != nil {
			return err
		}

		allFacesSize, err := checkedMulInt(imageSizeInt, len(k.Faces))
		if err != nil {
			return err
		}

		padCount := 1
		if len(k.Faces) == 6 {
			padCount += len(k.Faces)
		}

		paddingBytes, err := checkedMulInt(int(padding4(imageSizes[mip])), padCount)
		if err != nil {
			return err
		}

		allFacesSize, err = checkedAddInt(allFacesSize, paddingBytes)
		if err != nil {
			return err
		}

		totalPayload, err = checkedAddInt(totalPayload, allFacesSize)
		if err != nil {
			return err
		}
	}

	glType, glTypeSize, glFormat, internal, base, err := ktxHeaderFormats(k.Format)
	if err != nil {
		return err
	}

	header := KTXHeader{
		Identifier:            KTXIdentifier,
		Endianness:            ktxEndianness,
		GlType:                glType,
		GlTypeSize:            glTypeSize,
		GlFormat:              glFormat,
		GlInternalFormat:      internal,
		GlBaseInternalFormat:  base,
		PixelWidth:            width,
		PixelHeight:           height,
		PixelDepth:            0,
		NumberOfArrayElements: 0,
		NumberOfFaces:         faceCount,
		NumberOfMipmapLevels:  mipCount32,
		BytesOfKeyValueData:   0,
	}

	if err := binary.Write(w, binary.LittleEndian, &header); err != nil {
		return err
	}

	for mip := range mipCount {
		imageSize := imageSizes[mip]

		if err := binary.Write(w, binary.LittleEndian, imageSize); err != nil {
			return err
		}

		// Encode each face/mipmap
		for face := 0; face < len(k.Faces); face++ {
			faceMip := k.Faces[face].Mipmaps[mip]
			if compressed {
				if _, err := w.Write(faceMip); err != nil {
					return err
				}
			} else {
				mipW := k.Width
				for i := 0; i < mip && mipW > 1; i++ {
					mipW >>= 1
				}

				mipH := k.Height
				for i := 0; i < mip && mipH > 1; i++ {
					mipH >>= 1
				}

				if err := ktxWriteUncompressedMip(w, faceMip, mipW, mipH, k.Format.blockSize()); err != nil {
					return err
				}
			}

			if len(k.Faces) == 6 {
				pad := padding4(imageSize)
				if err := writePadding(w, pad); err != nil {
					return err
				}
			}
		}

		pad := padding4(imageSize)
		if err := writePadding(w, pad); err != nil {
			return err
		}
	}

	return nil
}

// EncodeKTX encodes an image into a KTX with a single mip level.
func EncodeKTX(img image.Image, format Format) (*KTX, error) {
	return EncodeKTXWithOptions([]image.Image{img}, format, nil)
}

// EncodeKTXWithOptions encodes 1 image (2D) or 6 images (cubemap) into a KTX.
// Mipmaps are generated when EncodeOptions.GenerateMipmaps is true.
func EncodeKTXWithOptions(images []image.Image, format Format, opts *EncodeOptions) (*KTX, error) {
	faces, width, height, err := encodeFacesWithOptions(images, format, opts)
	if err != nil {
		return nil, err
	}

	return &KTX{Format: format, Width: width, Height: height, Faces: faces}, nil
}

// ktxHeaderFormats returns GlType, GlTypeSize, GlFormat, GlInternalFormat, GlBaseInternalFormat for the KTX header.
func ktxHeaderFormats(
	format Format,
) (glType, glTypeSize, glFormat, glInternalFormat, glBaseInternalFormat uint32, err error) {
	switch format {
	case FormatBC1:
		return 0, 1, 0, KTXGLCompressedRGBAS3TCBC1, KTXGLRGBA, nil

	case FormatBC2:
		return 0, 1, 0, KTXGLCompressedRGBAS3TCBC2, KTXGLRGBA, nil

	case FormatBC3:
		return 0, 1, 0, KTXGLCompressedRGBAS3TCBC3, KTXGLRGBA, nil

	case FormatBC4:
		return 0, 1, 0, KTXGLCompressedRedRGTC1, KTXGLRed, nil

	case FormatBC4S:
		return 0, 1, 0, KTXGLCompressedSignedRedRGTC1, KTXGLRed, nil

	case FormatBC5:
		return 0, 1, 0, KTXGLCompressedRGRGTC2, KTXGLRG, nil

	case FormatBC5S:
		return 0, 1, 0, KTXGLCompressedSignedRGRGTC2, KTXGLRG, nil

	case FormatBC7:
		return 0, 1, 0, KTXGLCompressedRGBABPTCUnorm, KTXGLRGBA, nil

	case FormatBC6HU:
		return 0, 1, 0, KTXGLCompressedRGBBPTCUnsignedFloat, KTXGLRGB, nil

	case FormatBC6HS:
		return 0, 1, 0, KTXGLCompressedRGBBPTCSignedFloat, KTXGLRGB, nil

	case FormatRGBA8:
		return KTXGLUnsignedByte, 1, KTXGLRGBA, KTXGLRGBA8, KTXGLRGBA, nil

	case FormatBGRA8:
		return KTXGLUnsignedByte, 1, KTXGLBGRA, KTXGLRGBA8, KTXGLRGBA, nil

	case FormatR8:
		return KTXGLUnsignedByte, 1, KTXGLRed, KTXGLR8, KTXGLRed, nil

	case FormatRG8:
		return KTXGLUnsignedByte, 1, KTXGLRG, KTXGLRG8, KTXGLRG, nil

	case FormatRGB10A2:
		return KTXGLUnsignedInt2101010Rev, 4, KTXGLRGBA, KTXGLRGB10A2, KTXGLRGBA, nil

	case FormatR8S:
		return KTXGLByte, 1, KTXGLRed, KTXGLR8SNORM, KTXGLRed, nil

	case FormatRG8S:
		return KTXGLByte, 1, KTXGLRG, KTXGLRG8SNORM, KTXGLRG, nil

	case FormatA8:
		return KTXGLUnsignedByte, 1, KTXGLAlpha, KTXGLAlpha8, KTXGLAlpha, nil

	case FormatRGB565:
		return KTXGLUnsignedShort565, 2, KTXGLRGB, KTXGLRGB565, KTXGLRGB, nil

	case FormatRGBA5551:
		return KTXGLUnsignedShort1555Rev, 2, KTXGLBGRA, KTXGLRGB5A1, KTXGLRGBA, nil

	case FormatRGBA4444:
		return KTXGLUnsignedShort4444Rev, 2, KTXGLBGRA, KTXGLRGBA4, KTXGLRGBA, nil

	case FormatRGB8:
		return KTXGLUnsignedByte, 1, KTXGLRGB, KTXGLRGB8, KTXGLRGB, nil

	case FormatBGR8:
		return KTXGLUnsignedByte, 1, KTXGLBGR, KTXGLRGB8, KTXGLRGB, nil

	default:
		return 0, 0, 0, 0, 0, fmt.Errorf("KTX encode format %d: %w", format, ErrUnsupportedFormat)
	}
}

// ktxFormatFromHeader maps KTX header GL fields to internal BCn/uncompressed format.
func ktxFormatFromHeader(header *KTXHeader) (Format, error) {
	if header.GlType == KTXGLUnsignedInt2101010Rev && header.GlTypeSize == 4 &&
		header.GlFormat == KTXGLRGBA && header.GlInternalFormat == KTXGLRGB10A2 {
		return FormatRGB10A2, nil
	}

	if header.GlTypeSize == 2 {
		rgbaOrBGRA := header.GlFormat == KTXGLRGBA || header.GlFormat == KTXGLBGRA

		switch {
		case header.GlType == KTXGLUnsignedShort565 &&
			header.GlFormat == KTXGLRGB &&
			header.GlInternalFormat == KTXGLRGB565:
			return FormatRGB565, nil

		case rgbaOrBGRA &&
			header.GlType == KTXGLUnsignedShort1555Rev &&
			header.GlInternalFormat == KTXGLRGB5A1:
			return FormatRGBA5551, nil

		case rgbaOrBGRA &&
			header.GlType == KTXGLUnsignedShort4444Rev &&
			header.GlInternalFormat == KTXGLRGBA4:
			return FormatRGBA4444, nil
		}
	}

	if header.GlType == KTXGLByte && header.GlTypeSize == 1 {
		switch header.GlFormat {
		case KTXGLRed:
			if header.GlInternalFormat == KTXGLR8SNORM {
				return FormatR8S, nil
			}

		case KTXGLRG:
			if header.GlInternalFormat == KTXGLRG8SNORM {
				return FormatRG8S, nil
			}
		}
	}

	if header.GlType != 0 || header.GlFormat != 0 {
		if header.GlType == KTXGLUnsignedByte && header.GlTypeSize == 1 {
			switch header.GlFormat {
			case KTXGLRGBA:
				return FormatRGBA8, nil

			case KTXGLRGB:
				return FormatRGB8, nil

			case KTXGLBGRA:
				return FormatBGRA8, nil

			case KTXGLBGR:
				return FormatBGR8, nil

			case KTXGLRed:
				return FormatR8, nil

			case KTXGLRG:
				return FormatRG8, nil

			case KTXGLAlpha:
				return FormatA8, nil
			}
		}

		return FormatUnknown, fmt.Errorf(
			"KTX uncompressed format (GL type %#x, type size %d, format %#x, internal format %#x): %w",
			header.GlType, header.GlTypeSize, header.GlFormat, header.GlInternalFormat, ErrUnsupportedFormat,
		)
	}

	switch header.GlInternalFormat {
	case KTXGLCompressedRGBAS3TCBC1:
		// Only the RGBA variant matches FormatBC1's transparent palette entry.
		return FormatBC1, nil

	case KTXGLCompressedRGBAS3TCBC2:
		return FormatBC2, nil

	case KTXGLCompressedRGBAS3TCBC3:
		return FormatBC3, nil

	case KTXGLCompressedRedRGTC1:
		return FormatBC4, nil

	case KTXGLCompressedSignedRedRGTC1:
		return FormatBC4S, nil

	case KTXGLCompressedRGRGTC2:
		return FormatBC5, nil

	case KTXGLCompressedSignedRGRGTC2:
		return FormatBC5S, nil

	case KTXGLCompressedRGBABPTCUnorm, KTXGLCompressedSRGBAlphaBPTCUnorm:
		return FormatBC7, nil

	case KTXGLCompressedRGBBPTCUnsignedFloat:
		return FormatBC6HU, nil

	case KTXGLCompressedRGBBPTCSignedFloat:
		return FormatBC6HS, nil

	default:
		return FormatUnknown, fmt.Errorf(
			"KTX GL internal format %#x: %w",
			header.GlInternalFormat, ErrUnsupportedFormat,
		)
	}
}

// ktxUncompressedMipSize returns an uncompressed KTX mip size including row padding.
func ktxUncompressedMipSize(width, height, bytesPerPixel int) (uint32, error) {
	_, rowStride, err := checkedAlignedRowBytes(width, bytesPerPixel, 4)
	if err != nil {
		return 0, err
	}

	size, err := checkedMulInt(rowStride, height)
	if err != nil {
		return 0, err
	}

	return uint32FromInt(size)
}

// ktxUncompressedToTight converts a reader-owned mip to tight top-down rows.
func ktxUncompressedToTight(buf []byte, width, height int, format Format, glFormat uint32) ([]byte, error) {
	tightRowBytes, rowStride, err := checkedAlignedRowBytes(width, format.blockSize(), 4)
	if err != nil {
		return nil, err
	}

	inputSize, err := checkedMulInt(rowStride, height)
	if err != nil {
		return nil, err
	}

	if len(buf) < inputSize {
		return nil, ErrInsufficientData
	}

	tightSize, err := checkedMulInt(tightRowBytes, height)
	if err != nil {
		return nil, err
	}

	// Copy short rows once. Swapping them costs more and retains their padding.
	const minSwapRowBytes = 512

	reuseMip := height == 1 || tightRowBytes >= minSwapRowBytes
	srcOffset, srcStep := inputSize-rowStride, -rowStride

	var tight []byte

	if reuseMip {
		tight = buf[:tightSize:tightSize]
		srcOffset, srcStep = 0, rowStride

		if height > 1 {
			ktxReverseRows(buf[:inputSize], tightRowBytes, rowStride)
		}
	} else {
		tight = make([]byte, tightSize)
	}

	// GL_RGBA REV puts red in the low bits. The internal layout puts blue there.
	var rbBits uint

	if glFormat == KTXGLRGBA {
		switch format {
		case FormatRGBA5551:
			rbBits = 5

		case FormatRGBA4444:
			rbBits = 4
		}
	}

	if reuseMip && rbBits == 0 && (rowStride == tightRowBytes || height == 1) {
		return tight, nil
	}

	mask := (uint16(1) << rbBits) - 1
	shift := 2 * rbBits
	wordMask := uint64(mask) * 0x0001000100010001

	// In-place compaction runs forward, with each destination at or before its source.
	for y := 0; y < height; y, srcOffset = y+1, srcOffset+srcStep {
		src := buf[srcOffset:][:tightRowBytes]
		dst := tight[y*tightRowBytes:][:tightRowBytes]

		if rbBits == 0 {
			copy(dst, src)

			continue
		}

		// Toggle the bits that differ between red and blue in four 16-bit pixels at a time.
		for len(src) >= 8 {
			pixels := binary.LittleEndian.Uint64(src)
			diff := (pixels ^ (pixels >> shift)) & wordMask
			binary.LittleEndian.PutUint64(dst, pixels^diff^(diff<<shift))

			src, dst = src[8:], dst[8:]
		}

		for len(src) != 0 {
			pixel := binary.LittleEndian.Uint16(src)
			diff := (pixel ^ (pixel >> shift)) & mask
			binary.LittleEndian.PutUint16(dst, pixel^diff^(diff<<shift))

			src, dst = src[2:], dst[2:]
		}
	}

	return tight, nil
}

// ktxReverseRows swaps pixel rows in chunks so the scratch space fits on the stack.
func ktxReverseRows(buf []byte, rowBytes, stride int) {
	var scratch [4096]byte

	for top, bottom := 0, len(buf)-stride; top < bottom; top, bottom = top+stride, bottom-stride {
		first := buf[top:][:rowBytes]
		last := buf[bottom:][:rowBytes]

		for len(first) > 0 {
			n := copy(scratch[:], first)
			copy(first[:n], last[:n])
			copy(last[:n], scratch[:n])

			first, last = first[n:], last[n:]
		}
	}
}

// ktxWriteUncompressedMip writes tight pixels as bottom-up, row-padded KTX data.
func ktxWriteUncompressedMip(w io.Writer, tight []byte, width, height, bytesPerPixel int) error {
	tightRowBytes, rowStride, err := checkedAlignedRowBytes(width, bytesPerPixel, 4)
	if err != nil {
		return err
	}

	tightSize, err := checkedMulInt(tightRowBytes, height)
	if err != nil {
		return err
	}

	if len(tight) < tightSize {
		return ErrMipmapSizeMismatch
	}

	for y := height - 1; y >= 0; y-- {
		row := tight[y*tightRowBytes:]
		if _, err := w.Write(row[:tightRowBytes]); err != nil {
			return err
		}

		if pad := rowStride - tightRowBytes; pad > 0 {
			var zeros [4]byte

			if _, err := w.Write(zeros[:pad]); err != nil {
				return err
			}
		}
	}

	return nil
}

// padding4 returns the number of bytes needed to align to 4 bytes.
func padding4(size uint32) uint32 {
	return (4 - (size % 4)) % 4
}

// writePadding emits up to 3 zero bytes to maintain 4-byte KTX alignment.
func writePadding(w io.Writer, pad uint32) error {
	if pad == 0 {
		return nil
	}

	var zeros [4]byte

	_, err := w.Write(zeros[:pad])

	return err
}
