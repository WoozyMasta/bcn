// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/bcn

package bcn

import (
	"bytes"
	"encoding/binary"
	"io"
	"testing"
)

// TestDDSDX10BCSRGBRead checks DX10 DDS decoding for BC sRGB and unknown formats.
func TestDDSDX10BCSRGBRead(t *testing.T) {
	tests := []struct {
		name   string
		dxgi   uint32
		format Format
		size   int
	}{
		{"BC1", 72, FormatBC1, 8},
		{"BC2", 75, FormatBC2, 16},
		{"BC3", 78, FormatBC3, 16},
		{"unsupported", 0xffffffff, FormatUnknown, 8},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer

			for _, value := range []any{
				uint32(DDSMagic),
				&DDSHeader{
					Size:              DDSHeaderSize,
					Flags:             DDSFlagCaps | DDSFlagHeight | DDSFlagWidth | DDSFlagLinearSize | DDSFlagPixelFormat,
					Width:             4,
					Height:            4,
					PitchOrLinearSize: uint32(tt.size), // #nosec G115 // fixture sizes are fixed at 8 or 16 bytes.
					Caps:              DDSCapsTexture,
					PixelFormat: DDSPixelFormat{
						Size:   DDSPixelFormatSize,
						Flags:  DDSPFFourCC,
						FourCC: DDSFourCCDX10,
					},
				},
				&DDSHeaderDX10{DXGIFormat: tt.dxgi, ResourceDimension: 3, ArraySize: 1},
			} {
				if err := binary.Write(&buf, binary.LittleEndian, value); err != nil {
					t.Fatal(err)
				}
			}

			buf.Write(make([]byte, tt.size))

			d, err := ReadDDS(&buf)
			if tt.format == FormatUnknown {
				requireAPIError(t, err, ErrUnsupportedFormat)

				return
			}

			if err != nil {
				t.Fatalf("ReadDDS: %v", err)
			}

			if d.Format != tt.format {
				t.Fatalf("format = %s, want %s", d.Format, tt.format)
			}
		})
	}
}

// TestReadDDSVolume checks slice order and mip chains that continue along depth.
func TestReadDDSVolume(t *testing.T) {
	header := CreateDDSHeaderRGBA8(2, 2, 3)
	header.Flags |= DDSFlagDepth
	header.Caps2 = ddsCaps2Volume
	header.Depth = 4

	var encoded bytes.Buffer

	if err := WriteDDSMagic(&encoded); err != nil {
		t.Fatal(err)
	}

	if err := WriteDDSHeader(&encoded, header); err != nil {
		t.Fatal(err)
	}

	base := bytes.Repeat([]byte{3, 2, 1, 255}, 16)
	middle := []byte{30, 20, 10, 255, 60, 50, 40, 255}
	last := []byte{90, 80, 70, 255}

	for _, level := range [][]byte{base, middle, last} {
		encoded.Write(level)
	}

	texture, decoded, err := DecodeDDS(bytes.NewReader(encoded.Bytes()))
	if err != nil {
		t.Fatal(err)
	}

	if texture.Depth != 4 || len(texture.Faces) != 1 || len(texture.Faces[0].Mipmaps) != 3 ||
		!bytes.Equal(texture.Faces[0].Mipmaps[1], middle) ||
		!bytes.Equal(texture.Faces[0].Mipmaps[2], last) ||
		!bytes.Equal(decoded.Pix[:4], []byte{1, 2, 3, 255}) {
		t.Fatalf("unexpected volume layout: %+v", texture)
	}

	_, err = ReadDDS(bytes.NewReader(encoded.Bytes()[:encoded.Len()-1]))
	requireAPIError(t, err, io.ErrUnexpectedEOF)
}

// TestReadDDSGeometry checks that malformed headers leave their payload unread.
func TestReadDDSGeometry(t *testing.T) {
	const cubeCaps = DDSCaps2Cubemap | ddsCaps2CubemapFaces

	tests := []struct {
		name         string
		want         error
		caps2        uint32
		misc         uint32
		depth        uint32
		dx10         bool
		badPixelSize bool
		rectangular  bool
	}{
		{name: "pixel format size", badPixelSize: true, want: ErrInvalidDDSPixelFormatSize},
		{name: "depth without volume flags", depth: 4, want: ErrUnsupportedDDSResourceDimension},
		{name: "DX10 cube only", dx10: true, misc: ddsMiscTextureCube, want: ErrInvalidFaceCount},
		{name: "legacy cube only", dx10: true, caps2: cubeCaps, want: ErrInvalidFaceCount},
		{name: "partial cube", caps2: cubeCaps &^ ddsCaps2CubemapNegZ, want: ErrInvalidFaceCount},
		{name: "orphan cube face", caps2: ddsCaps2CubemapPosX, want: ErrInvalidFaceCount},
		{name: "rectangular cube", caps2: cubeCaps, rectangular: true, want: ErrInvalidDimensions},
		{name: "valid DX10 cube", dx10: true, caps2: cubeCaps, misc: ddsMiscTextureCube},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			header := DDSHeader{
				Size:   DDSHeaderSize,
				Width:  4,
				Height: 4,
				Depth:  tt.depth,
				Caps2:  tt.caps2,
				PixelFormat: DDSPixelFormat{
					Size:   DDSPixelFormatSize,
					Flags:  DDSPFFourCC,
					FourCC: makeFourCC('D', 'X', 'T', '5'),
				},
			}
			if tt.badPixelSize {
				header.PixelFormat.Size = 0
			}

			if tt.rectangular {
				header.Height = 2
			}

			if tt.dx10 {
				header.PixelFormat.FourCC = DDSFourCCDX10
			}

			var buf bytes.Buffer

			if err := WriteDDSMagic(&buf); err != nil {
				t.Fatal(err)
			}

			if err := WriteDDSHeader(&buf, &header); err != nil {
				t.Fatal(err)
			}

			if tt.dx10 {
				dx10 := DDSHeaderDX10{
					DXGIFormat:        77,
					ResourceDimension: 3,
					ArraySize:         1,
					MiscFlag:          tt.misc,
				}
				if err := binary.Write(&buf, binary.LittleEndian, &dx10); err != nil {
					t.Fatal(err)
				}
			}

			const payloadSize = 6 * 16 // One BC3 block per face.

			buf.Write(make([]byte, payloadSize))

			texture, err := ReadDDS(&buf)
			if tt.want != nil {
				if buf.Len() != payloadSize {
					t.Errorf("remaining payload = %d bytes, want %d", buf.Len(), payloadSize)
				}

				requireAPIError(t, err, tt.want)

				return
			}

			if err != nil {
				t.Fatal(err)
			}

			if !texture.IsCubemap() || buf.Len() != 0 {
				t.Fatalf("ReadDDS returned %d faces with %d bytes unread", len(texture.Faces), buf.Len())
			}
		})
	}
}
