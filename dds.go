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
	// maxDDSStreamBytes bounds header-driven allocations for readers of unknown length.
	maxDDSStreamBytes = 256 << 20

	// ddsCaps2CubemapPosX marks the positive X face in DDS caps2.
	ddsCaps2CubemapPosX = 0x400
	// ddsCaps2CubemapNegX marks the negative X face in DDS caps2.
	ddsCaps2CubemapNegX = 0x800
	// ddsCaps2CubemapPosY marks the positive Y face in DDS caps2.
	ddsCaps2CubemapPosY = 0x1000
	// ddsCaps2CubemapNegY marks the negative Y face in DDS caps2.
	ddsCaps2CubemapNegY = 0x2000
	// ddsCaps2CubemapPosZ marks the positive Z face in DDS caps2.
	ddsCaps2CubemapPosZ = 0x4000
	// ddsCaps2CubemapNegZ marks the negative Z face in DDS caps2.
	ddsCaps2CubemapNegZ = 0x8000
	// ddsCaps2CubemapFaces masks all six face flags in DDS caps2.
	ddsCaps2CubemapFaces = ddsCaps2CubemapPosX | ddsCaps2CubemapNegX | ddsCaps2CubemapPosY |
		ddsCaps2CubemapNegY | ddsCaps2CubemapPosZ | ddsCaps2CubemapNegZ
	// ddsCaps2Volume marks a volume texture in DDS caps2.
	ddsCaps2Volume = 0x200000
	// ddsMiscTextureCube marks a cubemap in the DX10 extension.
	ddsMiscTextureCube = 0x4
)

// Face contains one mip chain. Volume levels store tightly packed slices in Z order.
type Face struct {
	Mipmaps [][]byte // Mipmaps of the face.
}

// DDS represents a DDS texture with BCn payload.
//
// Faces contains one mip chain for a 2D or volume texture, and six for a cubemap.
type DDS struct {
	Faces  []Face // Faces of the texture.
	Format Format // Format of the texture.
	Width  int    // Width of the texture.
	Height int    // Height of the texture.
	Depth  int    // Depth of a legacy volume texture, or zero for a 2D texture or cubemap.
}

// IsCubemap reports whether the DDS contains six faces.
func (d *DDS) IsCubemap() bool {
	return len(d.Faces) == 6
}

// ReadDDS parses a DDS stream with BCn payload.
// Cubemaps and mipmaps are supported; arrays are not.
// Legacy volumes store all Z slices of each mip together. Depth 1 uses the 2D layout.
// Uncompressed textures require tightly packed rows.
// For readers other than [bytes.Reader] and [bytes.Buffer], ReadDDS returns
// [ErrDDSStreamTooLarge] if the declared size including headers exceeds 256 MiB.
func ReadDDS(r io.Reader) (*DDS, error) {
	var header DDSHeader

	if err := readDDSHeader(r, &header); err != nil {
		return nil, err
	}

	hasDepth := header.Flags&DDSFlagDepth != 0
	volume := header.Caps2&ddsCaps2Volume != 0

	var depth int

	if header.Depth > 1 || hasDepth || volume {
		if header.Depth == 0 || !hasDepth || !volume ||
			header.Caps2&(DDSCaps2Cubemap|ddsCaps2CubemapFaces) != 0 ||
			header.PixelFormat.FourCC == DDSFourCCDX10 {
			return nil, ErrUnsupportedDDSResourceDimension
		}

		if header.Depth > 1 {
			var err error

			depth, err = intFromUint32(header.Depth)
			if err != nil {
				return nil, err
			}
		}
	}

	cubemap := header.Caps2&DDSCaps2Cubemap != 0

	format, dx10, err := ddsFormatFromHeader(r, &header)
	if err != nil {
		return nil, err
	}

	if dx10 != nil {
		if dx10.ResourceDimension != 3 {
			return nil, ErrUnsupportedDDSResourceDimension
		}

		if dx10.ArraySize != 1 {
			return nil, ErrDDSArrayNotSupported
		}

		if cubemap != (dx10.MiscFlag&ddsMiscTextureCube != 0) {
			return nil, fmt.Errorf(
				"legacy and DX10 cubemap flags disagree: %w", ErrInvalidFaceCount,
			)
		}
	}

	width, err := intFromUint32(header.Width)
	if err != nil {
		return nil, err
	}

	height, err := intFromUint32(header.Height)
	if err != nil {
		return nil, err
	}

	mipCount, err := intFromUint32(header.MipMapCount)
	if err != nil {
		return nil, err
	}

	mipCount = max(mipCount, 1)

	if width <= 0 || height <= 0 {
		return nil, ErrInvalidDimensions
	}

	// The largest dimension must still be at least one at the last mip level.
	if max(width, height, depth)>>(mipCount-1) == 0 {
		return nil, ErrInvalidDDSMipmapCount
	}

	faceCount := 1

	faceFlags := header.Caps2 & ddsCaps2CubemapFaces
	if (cubemap && faceFlags != ddsCaps2CubemapFaces) || (!cubemap && faceFlags != 0) {
		return nil, fmt.Errorf(
			"DDS cubemap face flags %#x: %w", faceFlags, ErrInvalidFaceCount,
		)
	}

	if cubemap {
		if width != height {
			return nil, fmt.Errorf(
				"DDS cubemap dimensions %dx%d: %w", width, height, ErrInvalidDimensions,
			)
		}

		faceCount = 6
	}

	if header.Flags&DDSFlagPitch != 0 && !format.isCompressed() {
		rowBytes, err := checkedMulInt(width, format.blockSize())
		if err != nil {
			return nil, err
		}

		if int64(header.PitchOrLinearSize) != int64(rowBytes) {
			return nil, fmt.Errorf(
				"DDS row pitch %d, expected %d: %w",
				header.PitchOrLinearSize, rowBytes, ErrInvalidImage,
			)
		}
	}

	var faceBytes int

	mipBytes := make([]int, mipCount)
	for level := range mipBytes {
		sliceBytes, err := mipSize(format, max(1, width>>level), max(1, height>>level))
		if err != nil {
			return nil, err
		}

		mipBytes[level], err = checkedMulInt(sliceBytes, max(1, depth>>level))
		if err != nil {
			return nil, err
		}

		faceBytes, err = checkedAddInt(faceBytes, mipBytes[level])
		if err != nil {
			return nil, err
		}
	}

	payloadBytes, err := checkedMulInt(faceBytes, faceCount)
	if err != nil {
		return nil, err
	}

	remaining := -1

	switch src := r.(type) {
	case *bytes.Reader:
		remaining = src.Len()

	case *bytes.Buffer:
		remaining = src.Len()
	}

	if remaining < 0 {
		headerBytes := 4 + DDSHeaderSize
		if dx10 != nil {
			headerBytes += 20 // DDS_HEADER_DXT10.
		}

		if payloadBytes > maxDDSStreamBytes-headerBytes {
			return nil, ErrDDSStreamTooLarge
		}
	} else if remaining < payloadBytes {
		if remaining == 0 {
			return nil, io.EOF
		}

		return nil, io.ErrUnexpectedEOF
	}

	faces := make([]Face, faceCount)
	for face := 0; face < faceCount; face++ {
		mips := make([][]byte, mipCount)

		for i, size := range mipBytes {
			buf := make([]byte, size)

			if _, err := io.ReadFull(r, buf); err != nil {
				return nil, err
			}

			if format == FormatBGRX8 {
				for p := 3; p < len(buf); p += 4 {
					buf[p] = 255
				}
			}

			mips[i] = buf
		}

		faces[face] = Face{Mipmaps: mips}
	}

	return &DDS{Format: format, Width: width, Height: height, Depth: depth, Faces: faces}, nil
}

// Write serializes a 2D texture or cubemap to a DDS stream.
// Inconsistent faces or mipmaps are rejected before writing.
func (d *DDS) Write(w io.Writer) error {
	if d == nil {
		return ErrNilDDS
	}

	if d.Depth != 0 {
		return ErrUnsupportedDDSResourceDimension
	}

	if d.Width <= 0 || d.Height <= 0 {
		return ErrInvalidDimensions
	}

	width, err := uint32FromInt(d.Width)
	if err != nil {
		return err
	}

	height, err := uint32FromInt(d.Height)
	if err != nil {
		return err
	}

	compressed := d.Format.isCompressed()
	if !compressed {
		switch d.Format {
		case FormatRGBA8,
			FormatBGRA8,
			FormatBGRX8,
			FormatR8,
			FormatRG8,
			FormatRGB10A2,
			FormatR8S,
			FormatRG8S,
			FormatA8,
			FormatRGB565,
			FormatRGBA5551,
			FormatRGBA4444,
			FormatRGB8,
			FormatBGR8:
		default:
			return fmt.Errorf("DDS encode format %d: %w", d.Format, ErrUnsupportedFormat)
		}
	}

	if len(d.Faces) == 0 {
		return ErrNoFaces
	}

	if len(d.Faces) != 1 && len(d.Faces) != 6 {
		return ErrInvalidFaceCount
	}

	if d.IsCubemap() && width != height {
		return fmt.Errorf("non-square DDS cubemap %dx%d: %w", width, height, ErrInvalidDimensions)
	}

	mipCount := len(d.Faces[0].Mipmaps)
	if mipCount == 0 {
		return ErrEmptyMipmaps
	}

	for _, face := range d.Faces[1:] {
		if len(face.Mipmaps) == 0 {
			return ErrEmptyMipmaps
		}

		if len(face.Mipmaps) != mipCount {
			return ErrMipmapCountMismatch
		}
	}

	// The larger dimension must still be at least one at the last mip level.
	if max(width, height)>>(mipCount-1) == 0 {
		return ErrInvalidDDSMipmapCount
	}

	mipCount32, err := uint32FromInt(mipCount)
	if err != nil {
		return err
	}

	var (
		faceBytes  int
		linearSize uint32
	)

	for mip := range mipCount {
		mipW, mipH := max(1, d.Width>>mip), max(1, d.Height>>mip)

		size, err := mipSize(d.Format, mipW, mipH)
		if err != nil {
			return err
		}

		if compressed && mip == 0 {
			linearSize, err = uint32FromInt(size)
			if err != nil {
				return err
			}
		}

		for i, face := range d.Faces {
			if got := len(face.Mipmaps[mip]); got != size {
				return fmt.Errorf("DDS face %d mip %d has %d bytes, want %d: %w",
					i, mip, got, size, ErrMipmapSizeMismatch)
			}
		}

		faceBytes, err = checkedAddInt(faceBytes, size)
		if err != nil {
			return err
		}
	}

	if _, err := checkedMulInt(faceBytes, len(d.Faces)); err != nil {
		return err
	}

	pitch := uint32(0)

	if !compressed {
		pitchBytes, err := checkedMulInt(d.Width, d.Format.blockSize())
		if err != nil {
			return err
		}

		pitch, err = uint32FromInt(pitchBytes)
		if err != nil {
			return err
		}
	}

	hdr := DDSHeader{}
	hdr.Size = DDSHeaderSize
	hdr.Flags = DDSFlagCaps | DDSFlagHeight | DDSFlagWidth | DDSFlagPixelFormat
	hdr.Width = width
	hdr.Height = height
	hdr.Depth = 1
	hdr.MipMapCount = mipCount32
	hdr.PitchOrLinearSize = linearSize
	hdr.Caps = DDSCapsTexture

	if mipCount > 1 {
		hdr.Flags |= DDSFlagMipmapCount
		hdr.Caps |= DDSCapsComplex | DDSCapsMipmap
	}

	if len(d.Faces) == 6 {
		hdr.Caps |= DDSCapsComplex
		hdr.Caps2 |= DDSCaps2Cubemap | ddsCaps2CubemapFaces
	}

	hdr.PixelFormat.Size = DDSPixelFormatSize
	// dx10Format is the DXGI format written via the DX10 extended header
	// for formats with no legacy FourCC (0 means classic header only).
	var dx10Format uint32

	switch d.Format {
	case FormatBC1:
		hdr.Flags |= DDSFlagLinearSize
		hdr.PixelFormat.Flags = DDSPFFourCC
		hdr.PixelFormat.FourCC = makeFourCC('D', 'X', 'T', '1')

	case FormatBC2:
		hdr.Flags |= DDSFlagLinearSize
		hdr.PixelFormat.Flags = DDSPFFourCC
		hdr.PixelFormat.FourCC = makeFourCC('D', 'X', 'T', '3')

	case FormatBC3:
		hdr.Flags |= DDSFlagLinearSize
		hdr.PixelFormat.Flags = DDSPFFourCC
		hdr.PixelFormat.FourCC = makeFourCC('D', 'X', 'T', '5')

	case FormatBC4:
		hdr.Flags |= DDSFlagLinearSize
		hdr.PixelFormat.Flags = DDSPFFourCC
		hdr.PixelFormat.FourCC = makeFourCC('A', 'T', 'I', '1')

	case FormatBC5:
		hdr.Flags |= DDSFlagLinearSize
		hdr.PixelFormat.Flags = DDSPFFourCC
		hdr.PixelFormat.FourCC = makeFourCC('A', 'T', 'I', '2')

	case FormatBC4S:
		hdr.Flags |= DDSFlagLinearSize
		hdr.PixelFormat.Flags = DDSPFFourCC
		hdr.PixelFormat.FourCC = makeFourCC('D', 'X', '1', '0')
		dx10Format = 81 // DXGI_FORMAT_BC4_SNORM

	case FormatBC5S:
		hdr.Flags |= DDSFlagLinearSize
		hdr.PixelFormat.Flags = DDSPFFourCC
		hdr.PixelFormat.FourCC = makeFourCC('D', 'X', '1', '0')
		dx10Format = 84 // DXGI_FORMAT_BC5_SNORM

	case FormatBC6HU:
		hdr.Flags |= DDSFlagLinearSize
		hdr.PixelFormat.Flags = DDSPFFourCC
		hdr.PixelFormat.FourCC = makeFourCC('D', 'X', '1', '0')
		dx10Format = 95 // DXGI_FORMAT_BC6H_UF16

	case FormatBC6HS:
		hdr.Flags |= DDSFlagLinearSize
		hdr.PixelFormat.Flags = DDSPFFourCC
		hdr.PixelFormat.FourCC = makeFourCC('D', 'X', '1', '0')
		dx10Format = 96 // DXGI_FORMAT_BC6H_SF16

	case FormatBC7:
		hdr.Flags |= DDSFlagLinearSize
		hdr.PixelFormat.Flags = DDSPFFourCC
		hdr.PixelFormat.FourCC = makeFourCC('D', 'X', '1', '0')
		dx10Format = 98 // DXGI_FORMAT_BC7_UNORM

	case FormatRGBA8:
		hdr.Flags |= DDSFlagPitch
		hdr.PixelFormat.Flags = DDSPFRGB | DDSPFAlphaPixels
		hdr.PixelFormat.RGBBitCount = 32
		hdr.PixelFormat.RBitMask = 0x000000ff
		hdr.PixelFormat.GBitMask = 0x0000ff00
		hdr.PixelFormat.BBitMask = 0x00ff0000
		hdr.PixelFormat.ABitMask = 0xff000000
		hdr.PitchOrLinearSize = pitch

	case FormatBGRA8:
		hdr.Flags |= DDSFlagPitch
		hdr.PixelFormat.Flags = DDSPFRGB | DDSPFAlphaPixels
		hdr.PixelFormat.RGBBitCount = 32
		hdr.PixelFormat.RBitMask = 0x00ff0000
		hdr.PixelFormat.GBitMask = 0x0000ff00
		hdr.PixelFormat.BBitMask = 0x000000ff
		hdr.PixelFormat.ABitMask = 0xff000000
		hdr.PitchOrLinearSize = pitch

	case FormatBGRX8:
		hdr.Flags |= DDSFlagPitch
		hdr.PixelFormat.Flags = DDSPFFourCC
		hdr.PixelFormat.FourCC = makeFourCC('D', 'X', '1', '0')
		hdr.PitchOrLinearSize = pitch
		dx10Format = 88 // DXGI_FORMAT_B8G8R8X8_UNORM

	case FormatR8:
		hdr.Flags |= DDSFlagPitch
		hdr.PixelFormat.Flags = DDSPFFourCC
		hdr.PixelFormat.FourCC = makeFourCC('D', 'X', '1', '0')
		hdr.PitchOrLinearSize = pitch
		dx10Format = 61 // DXGI_FORMAT_R8_UNORM

	case FormatRG8:
		hdr.Flags |= DDSFlagPitch
		hdr.PixelFormat.Flags = DDSPFFourCC
		hdr.PixelFormat.FourCC = makeFourCC('D', 'X', '1', '0')
		hdr.PitchOrLinearSize = pitch
		dx10Format = 49 // DXGI_FORMAT_R8G8_UNORM

	case FormatRGB10A2:
		hdr.Flags |= DDSFlagPitch
		hdr.PixelFormat.Flags = DDSPFFourCC
		hdr.PixelFormat.FourCC = makeFourCC('D', 'X', '1', '0')
		hdr.PitchOrLinearSize = pitch
		dx10Format = 24 // DXGI_FORMAT_R10G10B10A2_UNORM

	case FormatR8S:
		hdr.Flags |= DDSFlagPitch
		hdr.PixelFormat.Flags = DDSPFFourCC
		hdr.PixelFormat.FourCC = makeFourCC('D', 'X', '1', '0')
		hdr.PitchOrLinearSize = pitch
		dx10Format = 63 // DXGI_FORMAT_R8_SNORM

	case FormatRG8S:
		hdr.Flags |= DDSFlagPitch
		hdr.PixelFormat.Flags = DDSPFFourCC
		hdr.PixelFormat.FourCC = makeFourCC('D', 'X', '1', '0')
		hdr.PitchOrLinearSize = pitch
		dx10Format = 51 // DXGI_FORMAT_R8G8_SNORM

	case FormatA8:
		hdr.Flags |= DDSFlagPitch
		hdr.PixelFormat.Flags = DDSPFFourCC
		hdr.PixelFormat.FourCC = makeFourCC('D', 'X', '1', '0')
		hdr.PitchOrLinearSize = pitch
		dx10Format = 65 // DXGI_FORMAT_A8_UNORM

	case FormatRGB565:
		hdr.Flags |= DDSFlagPitch
		hdr.PixelFormat.Flags = DDSPFFourCC
		hdr.PixelFormat.FourCC = makeFourCC('D', 'X', '1', '0')
		hdr.PitchOrLinearSize = pitch
		dx10Format = 85 // DXGI_FORMAT_B5G6R5_UNORM

	case FormatRGBA5551:
		hdr.Flags |= DDSFlagPitch
		hdr.PixelFormat.Flags = DDSPFFourCC
		hdr.PixelFormat.FourCC = makeFourCC('D', 'X', '1', '0')
		hdr.PitchOrLinearSize = pitch
		dx10Format = 86 // DXGI_FORMAT_B5G5R5A1_UNORM

	case FormatRGBA4444:
		hdr.Flags |= DDSFlagPitch
		hdr.PixelFormat.Flags = DDSPFFourCC
		hdr.PixelFormat.FourCC = makeFourCC('D', 'X', '1', '0')
		hdr.PitchOrLinearSize = pitch
		dx10Format = 115 // DXGI_FORMAT_B4G4R4A4_UNORM

	case FormatRGB8:
		hdr.Flags |= DDSFlagPitch
		hdr.PixelFormat.Flags = DDSPFRGB
		hdr.PixelFormat.RGBBitCount = 24
		hdr.PixelFormat.RBitMask = 0x000000ff
		hdr.PixelFormat.GBitMask = 0x0000ff00
		hdr.PixelFormat.BBitMask = 0x00ff0000
		hdr.PitchOrLinearSize = pitch

	case FormatBGR8:
		hdr.Flags |= DDSFlagPitch
		hdr.PixelFormat.Flags = DDSPFRGB
		hdr.PixelFormat.RGBBitCount = 24
		hdr.PixelFormat.RBitMask = 0x00ff0000
		hdr.PixelFormat.GBitMask = 0x0000ff00
		hdr.PixelFormat.BBitMask = 0x000000ff
		hdr.PitchOrLinearSize = pitch

	default:
		return fmt.Errorf("DDS encode format %d: %w", d.Format, ErrUnsupportedFormat)
	}

	if err := WriteDDSMagic(w); err != nil {
		return err
	}

	if err := binary.Write(w, binary.LittleEndian, &hdr); err != nil {
		return err
	}

	if dx10Format != 0 {
		dx10 := DDSHeaderDX10{
			DXGIFormat:        dx10Format,
			ResourceDimension: 3, // D3D10_RESOURCE_DIMENSION_TEXTURE2D
			ArraySize:         1,
		}
		if len(d.Faces) == 6 {
			dx10.MiscFlag = ddsMiscTextureCube
		}

		if err := binary.Write(w, binary.LittleEndian, &dx10); err != nil {
			return err
		}
	}

	for _, face := range d.Faces {
		for _, mip := range face.Mipmaps {
			if d.Format == FormatBGRX8 {
				mip = append([]byte(nil), mip...)
				for p := 3; p < len(mip); p += 4 {
					mip[p] = 255
				}
			}

			if _, err := w.Write(mip); err != nil {
				return err
			}
		}
	}

	return nil
}

// DecodeDDS decodes the first face or slice at the top level into an image.
// This is a convenience wrapper around ReadDDS + DecodeImageWithOptions with nil options.
func DecodeDDS(r io.Reader) (*DDS, *image.NRGBA, error) {
	return DecodeDDSWithOptions(r, nil)
}

// DecodeDDSWithOptions decodes the first face or slice at the top level with options.
// This is a convenience wrapper around ReadDDS + DecodeImageWithOptions.
func DecodeDDSWithOptions(r io.Reader, opts *DecodeOptions) (*DDS, *image.NRGBA, error) {
	d, err := ReadDDS(r)
	if err != nil {
		return nil, nil, err
	}

	if len(d.Faces) == 0 || len(d.Faces[0].Mipmaps) == 0 {
		return d, nil, ErrNoMipmaps
	}

	data := d.Faces[0].Mipmaps[0]

	img, err := DecodeImageWithOptions(data[:len(data)/max(1, d.Depth)], d.Width, d.Height, d.Format, opts)
	if err != nil {
		return d, nil, err
	}

	return d, img, nil
}

// EncodeDDS encodes an image into a DDS with a single mip level.
func EncodeDDS(img image.Image, format Format) (*DDS, error) {
	return EncodeDDSWithOptions([]image.Image{img}, format, nil)
}

// EncodeDDSWithOptions encodes 1 image (2D) or 6 images (cubemap) into a DDS.
// Mipmaps are generated when EncodeOptions.GenerateMipmaps is true.
func EncodeDDSWithOptions(images []image.Image, format Format, opts *EncodeOptions) (*DDS, error) {
	faces, width, height, err := encodeFacesWithOptions(images, format, opts)
	if err != nil {
		return nil, err
	}

	return &DDS{Format: format, Width: width, Height: height, Faces: faces}, nil
}

// ddsFormatFromHeader resolves BCn/uncompressed format from classic or DX10 DDS headers.
func ddsFormatFromHeader(r io.Reader, header *DDSHeader) (Format, *DDSHeaderDX10, error) {
	pf := header.PixelFormat
	if pf.Flags&DDSPFFourCC == 0 {
		if pf.Flags == DDSPFLuminance &&
			pf.RGBBitCount == 8 &&
			pf.RBitMask == 0xff &&
			pf.GBitMask == 0 &&
			pf.BBitMask == 0 &&
			pf.ABitMask == 0 {
			return FormatR8, nil, nil
		}

		if pf.Flags&DDSPFRGB != 0 && pf.RGBBitCount == 24 && pf.ABitMask == 0 {
			if pf.RBitMask == 0x000000ff && pf.GBitMask == 0x0000ff00 && pf.BBitMask == 0x00ff0000 {
				return FormatRGB8, nil, nil
			}

			if pf.RBitMask == 0x00ff0000 && pf.GBitMask == 0x0000ff00 && pf.BBitMask == 0x000000ff {
				return FormatBGR8, nil, nil
			}
		}

		if pf.Flags&DDSPFRGB != 0 && pf.RGBBitCount == 32 && (pf.Flags&DDSPFAlphaPixels) != 0 {
			if pf.RBitMask == 0x000000ff && pf.GBitMask == 0x0000ff00 &&
				pf.BBitMask == 0x00ff0000 && pf.ABitMask == 0xff000000 {
				return FormatRGBA8, nil, nil
			}

			if pf.RBitMask == 0x00ff0000 && pf.GBitMask == 0x0000ff00 &&
				pf.BBitMask == 0x000000ff && pf.ABitMask == 0xff000000 {
				return FormatBGRA8, nil, nil
			}
		}

		return FormatUnknown, nil, fmt.Errorf(
			"DDS pixel format flags %#x, %d bits, RGBA masks %#x/%#x/%#x/%#x: %w",
			pf.Flags, pf.RGBBitCount, pf.RBitMask, pf.GBitMask, pf.BBitMask, pf.ABitMask, ErrUnsupportedFormat,
		)
	}

	if pf.FourCC == makeFourCC('D', 'X', '1', '0') {
		var dx10 DDSHeaderDX10

		if err := binary.Read(r, binary.LittleEndian, &dx10); err != nil {
			return FormatUnknown, nil, err
		}

		switch dx10.DXGIFormat {
		case 24: // DXGI_FORMAT_R10G10B10A2_UNORM
			return FormatRGB10A2, &dx10, nil

		case 28, 29: // DXGI_FORMAT_R8G8B8A8_UNORM, DXGI_FORMAT_R8G8B8A8_UNORM_SRGB
			return FormatRGBA8, &dx10, nil

		case 49: // DXGI_FORMAT_R8G8_UNORM
			return FormatRG8, &dx10, nil

		case 51: // DXGI_FORMAT_R8G8_SNORM
			return FormatRG8S, &dx10, nil

		case 61: // DXGI_FORMAT_R8_UNORM
			return FormatR8, &dx10, nil

		case 63: // DXGI_FORMAT_R8_SNORM
			return FormatR8S, &dx10, nil

		case 65: // DXGI_FORMAT_A8_UNORM
			return FormatA8, &dx10, nil

		case 85: // DXGI_FORMAT_B5G6R5_UNORM
			return FormatRGB565, &dx10, nil

		case 86: // DXGI_FORMAT_B5G5R5A1_UNORM
			return FormatRGBA5551, &dx10, nil

		case 115: // DXGI_FORMAT_B4G4R4A4_UNORM
			return FormatRGBA4444, &dx10, nil

		case 71, 72: // DXGI_FORMAT_BC1_UNORM, DXGI_FORMAT_BC1_UNORM_SRGB
			return FormatBC1, &dx10, nil

		case 74, 75: // DXGI_FORMAT_BC2_UNORM, DXGI_FORMAT_BC2_UNORM_SRGB
			return FormatBC2, &dx10, nil

		case 77, 78: // DXGI_FORMAT_BC3_UNORM, DXGI_FORMAT_BC3_UNORM_SRGB
			return FormatBC3, &dx10, nil

		case 80: // DXGI_FORMAT_BC4_UNORM
			return FormatBC4, &dx10, nil

		case 81: // DXGI_FORMAT_BC4_SNORM
			return FormatBC4S, &dx10, nil

		case 83: // DXGI_FORMAT_BC5_UNORM
			return FormatBC5, &dx10, nil

		case 84: // DXGI_FORMAT_BC5_SNORM
			return FormatBC5S, &dx10, nil

		case 87, 91: // DXGI_FORMAT_B8G8R8A8_UNORM, DXGI_FORMAT_B8G8R8A8_UNORM_SRGB
			return FormatBGRA8, &dx10, nil

		case 88, 93: // DXGI_FORMAT_B8G8R8X8_UNORM, DXGI_FORMAT_B8G8R8X8_UNORM_SRGB
			return FormatBGRX8, &dx10, nil

		case 95: // DXGI_FORMAT_BC6H_UF16
			return FormatBC6HU, &dx10, nil

		case 96: // DXGI_FORMAT_BC6H_SF16
			return FormatBC6HS, &dx10, nil

		case 98, 99: // DXGI_FORMAT_BC7_UNORM, DXGI_FORMAT_BC7_UNORM_SRGB
			return FormatBC7, &dx10, nil

		default:
			return FormatUnknown, &dx10, fmt.Errorf(
				"DDS DXGI format %d: %w", dx10.DXGIFormat, ErrUnsupportedFormat,
			)
		}
	}

	switch pf.FourCC {
	case makeFourCC('D', 'X', 'T', '1'):
		return FormatBC1, nil, nil

	case makeFourCC('D', 'X', 'T', '3'):
		return FormatBC2, nil, nil

	case makeFourCC('D', 'X', 'T', '5'):
		return FormatBC3, nil, nil

	case makeFourCC('A', 'T', 'I', '1'):
		return FormatBC4, nil, nil

	case makeFourCC('A', 'T', 'I', '2'):
		return FormatBC5, nil, nil

	case makeFourCC('B', 'C', '4', 'U'):
		return FormatBC4, nil, nil

	case makeFourCC('B', 'C', '4', 'S'):
		return FormatBC4S, nil, nil

	case makeFourCC('B', 'C', '5', 'U'):
		return FormatBC5, nil, nil

	case makeFourCC('B', 'C', '5', 'S'):
		return FormatBC5S, nil, nil

	default:
		var fourCC [4]byte

		binary.LittleEndian.PutUint32(fourCC[:], pf.FourCC)

		return FormatUnknown, nil, fmt.Errorf("DDS FourCC %q: %w", fourCC, ErrUnsupportedFormat)
	}
}

// makeFourCC packs four ASCII bytes into DDS little-endian FOURCC form.
func makeFourCC(a, b, c, d byte) uint32 {
	return uint32(a) | uint32(b)<<8 | uint32(c)<<16 | uint32(d)<<24
}

// mipSize computes byte size for one mip level for compressed or raw pixel formats.
func mipSize(format Format, width, height int) (int, error) {
	if width < 1 {
		width = 1
	}

	if height < 1 {
		height = 1
	}

	blockSize := format.blockSize()
	if format.isCompressed() {
		return checkedCompressedSize(width, height, blockSize)
	}

	return checkedPixelBytes(width, height, blockSize)
}
