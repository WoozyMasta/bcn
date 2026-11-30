// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/bcn

package bcn

import (
	"bytes"
	"encoding/binary"
	"image/color"
	"testing"
)

// TestDDSUncompressedRGBA checks DDS round-tripping of uncompressed RGBA pixels.
func TestDDSUncompressedRGBA(t *testing.T) {
	assertDDSUncompressedRoundTrip(t, FormatRGBA8, color.NRGBA{R: 10, G: 20, B: 30, A: 40})
}

// TestDDSUncompressedBGRA checks DDS round-tripping of uncompressed BGRA pixels.
func TestDDSUncompressedBGRA(t *testing.T) {
	assertDDSUncompressedRoundTrip(t, FormatBGRA8, color.NRGBA{R: 5, G: 15, B: 25, A: 255})
}

// TestDDSLegacyL8 checks the luminance header used by DayZ's SMAA search texture.
func TestDDSLegacyL8(t *testing.T) {
	header := CreateDDSHeaderRGBA8(2, 1, 0)
	header.PitchOrLinearSize = 2
	header.PixelFormat = DDSPixelFormat{
		Size:        DDSPixelFormatSize,
		Flags:       DDSPFLuminance,
		RGBBitCount: 8,
		RBitMask:    0xff,
	}

	var data bytes.Buffer

	if err := WriteDDSMagic(&data); err != nil {
		t.Fatal(err)
	}

	if err := WriteDDSHeader(&data, header); err != nil {
		t.Fatal(err)
	}

	data.Write([]byte{0x20, 0xad})

	texture, decoded, err := DecodeDDS(&data)
	if err != nil {
		t.Fatal(err)
	}

	want := color.NRGBA{R: 0xad, G: 0xad, B: 0xad, A: 255}
	if got := decoded.NRGBAAt(1, 0); got != want || texture.Format != FormatR8 {
		t.Fatalf("decoded pixel = %v, format = %v; want %v R8", got, texture.Format, want)
	}
}

// TestDDSLegacySingleSlice checks the layout used by DayZ water normal maps.
func TestDDSLegacySingleSlice(t *testing.T) {
	header := CreateDDSHeaderRGBA8(2, 1, 0)
	header.Flags |= DDSFlagDepth
	header.Flags &^= DDSFlagPitch
	header.Depth = 1
	header.Caps2 = ddsCaps2Volume
	header.PitchOrLinearSize = 8

	var data bytes.Buffer

	if err := WriteDDSMagic(&data); err != nil {
		t.Fatal(err)
	}

	if err := WriteDDSHeader(&data, header); err != nil {
		t.Fatal(err)
	}

	data.Write([]byte{25, 15, 5, 255, 40, 30, 20, 128})

	texture, image, err := DecodeDDS(&data)
	if err != nil {
		t.Fatal(err)
	}

	want := color.NRGBA{R: 20, G: 30, B: 40, A: 128}
	if got := image.NRGBAAt(1, 0); got != want || texture.Format != FormatBGRA8 {
		t.Fatalf("decoded pixel = %v, format = %v; want %v BGRA8", got, texture.Format, want)
	}
}

// TestDDSUncompressedRejectsRowPadding checks that RGB8 padding is never decoded as pixels.
func TestDDSUncompressedRejectsRowPadding(t *testing.T) {
	header := CreateDDSHeaderRGBA8(2, 2, 1)
	header.PitchOrLinearSize = 8 // Six pixel bytes plus two padding bytes.
	header.PixelFormat.Flags = DDSPFRGB
	header.PixelFormat.RGBBitCount = 24
	header.PixelFormat.ABitMask = 0

	payload := []byte{
		255, 0, 0, 0, 255, 0, 0, 0,
		0, 0, 255, 255, 255, 255, 0, 0,
	}

	var buf bytes.Buffer

	if err := WriteDDSMagic(&buf); err != nil {
		t.Fatal(err)
	}

	if err := WriteDDSHeader(&buf, header); err != nil {
		t.Fatal(err)
	}

	buf.Write(payload)

	_, _, err := DecodeDDS(&buf)
	if buf.Len() != len(payload) {
		t.Errorf("remaining payload = %d bytes, want %d", buf.Len(), len(payload))
	}

	requireAPIError(t, err, ErrInvalidImage)
}

// TestDDSUncompressedBGRX checks DDS decoding of BGRX pixels and opaque alpha.
func TestDDSUncompressedBGRX(t *testing.T) {
	img := SolidImage(1, 1, color.NRGBA{R: 5, G: 15, B: 25, A: 40})

	ds, err := EncodeDDS(img, FormatBGRX8)
	if err != nil {
		t.Fatalf("encode dds: %v", err)
	}

	if got := ds.Faces[0].Mipmaps[0]; !bytes.Equal(got, []byte{25, 15, 5, 255}) {
		t.Fatalf("encoded pixel = %v, want [25 15 5 255]", got)
	}

	// Write must also normalize caller-provided BGRX payloads.
	ds.Faces[0].Mipmaps[0][3] = 1

	var buf bytes.Buffer

	if err := ds.Write(&buf); err != nil {
		t.Fatalf("write dds: %v", err)
	}

	read, err := ReadDDS(&buf)
	if err != nil {
		t.Fatalf("read dds: %v", err)
	}

	if read.Format != FormatBGRX8 {
		t.Fatalf("format = %s, want BGRX8", read.Format)
	}

	if got := read.Faces[0].Mipmaps[0]; !bytes.Equal(got, []byte{25, 15, 5, 255}) {
		t.Fatalf("stored pixel = %v, want [25 15 5 255]", got)
	}
}

// TestDDSUncompressedR8RG8 checks DDS support for uncompressed R8 and RG8 data.
func TestDDSUncompressedR8RG8(t *testing.T) {
	img := SolidImage(3, 2, color.NRGBA{R: 10, G: 20, B: 30, A: 40})
	tests := []struct {
		format Format
		data   []byte
		pixel  [4]byte
	}{
		{FormatR8, []byte{10, 10, 10, 10, 10, 10}, [4]byte{10, 10, 10, 255}},
		{FormatRG8, []byte{10, 20, 10, 20, 10, 20, 10, 20, 10, 20, 10, 20}, [4]byte{10, 20, 0, 255}},
	}

	for _, tt := range tests {
		t.Run(tt.format.String(), func(t *testing.T) {
			ds, err := EncodeDDS(img, tt.format)
			if err != nil {
				t.Fatalf("EncodeDDS: %v", err)
			}

			if got := ds.Faces[0].Mipmaps[0]; !bytes.Equal(got, tt.data) {
				t.Fatalf("encoded data = %v, want %v", got, tt.data)
			}

			var buf bytes.Buffer

			if err := ds.Write(&buf); err != nil {
				t.Fatalf("Write: %v", err)
			}

			read, err := ReadDDS(&buf)
			if err != nil {
				t.Fatalf("ReadDDS: %v", err)
			}

			if read.Format != tt.format {
				t.Fatalf("format = %s, want %s", read.Format, tt.format)
			}

			if got := read.Faces[0].Mipmaps[0]; !bytes.Equal(got, tt.data) {
				t.Fatalf("stored data = %v, want %v", got, tt.data)
			}

			decoded, err := DecodeImage(read.Faces[0].Mipmaps[0], read.Width, read.Height, read.Format)
			if err != nil {
				t.Fatalf("DecodeImage: %v", err)
			}

			if got := [4]byte(decoded.Pix[:4]); got != tt.pixel {
				t.Fatalf("pixel = %v, want %v", got, tt.pixel)
			}
		})
	}
}

// TestDDSUncompressedR8SRG8S checks DDS support for signed R8S and RG8S data.
func TestDDSUncompressedR8SRG8S(t *testing.T) {
	img := SolidImage(3, 2, color.NRGBA{R: 0, G: 128, B: 30, A: 40})
	tests := []struct {
		format Format
		data   []byte
		pixel  [4]byte
	}{
		{FormatR8S, []byte{0x81, 0x81, 0x81, 0x81, 0x81, 0x81}, [4]byte{0, 0, 0, 255}},
		{FormatRG8S, []byte{0x81, 0, 0x81, 0, 0x81, 0, 0x81, 0, 0x81, 0, 0x81, 0}, [4]byte{0, 128, 0, 255}},
	}

	for _, tt := range tests {
		t.Run(tt.format.String(), func(t *testing.T) {
			ds, err := EncodeDDS(img, tt.format)
			if err != nil {
				t.Fatalf("EncodeDDS: %v", err)
			}

			if got := ds.Faces[0].Mipmaps[0]; !bytes.Equal(got, tt.data) {
				t.Fatalf("encoded data = %v, want %v", got, tt.data)
			}

			var buf bytes.Buffer

			if err := ds.Write(&buf); err != nil {
				t.Fatalf("Write: %v", err)
			}

			read, err := ReadDDS(&buf)
			if err != nil {
				t.Fatalf("ReadDDS: %v", err)
			}

			if read.Format != tt.format {
				t.Fatalf("format = %s, want %s", read.Format, tt.format)
			}

			decoded, err := DecodeImage(read.Faces[0].Mipmaps[0], read.Width, read.Height, read.Format)
			if err != nil {
				t.Fatalf("DecodeImage: %v", err)
			}

			if got := [4]byte(decoded.Pix[:4]); got != tt.pixel {
				t.Fatalf("pixel = %v, want %v", got, tt.pixel)
			}
		})
	}
}

// TestDDSUncompressedA8 checks DDS encoding and decoding of alpha-only pixels.
func TestDDSUncompressedA8(t *testing.T) {
	img := SolidImage(3, 2, color.NRGBA{R: 10, G: 20, B: 30, A: 40})

	ds, err := EncodeDDS(img, FormatA8)
	if err != nil {
		t.Fatalf("EncodeDDS: %v", err)
	}

	wantData := []byte{40, 40, 40, 40, 40, 40}
	if got := ds.Faces[0].Mipmaps[0]; !bytes.Equal(got, wantData) {
		t.Fatalf("encoded data = %v, want %v", got, wantData)
	}

	var buf bytes.Buffer

	if err := ds.Write(&buf); err != nil {
		t.Fatalf("Write: %v", err)
	}

	read, err := ReadDDS(&buf)
	if err != nil {
		t.Fatalf("ReadDDS: %v", err)
	}

	if read.Format != FormatA8 {
		t.Fatalf("format = %s, want A8", read.Format)
	}

	decoded, err := DecodeImage(read.Faces[0].Mipmaps[0], read.Width, read.Height, read.Format)
	if err != nil {
		t.Fatalf("DecodeImage: %v", err)
	}

	if got := [4]byte(decoded.Pix[:4]); got != [4]byte{0, 0, 0, 40} {
		t.Fatalf("pixel = %v, want [0 0 0 40]", got)
	}
}

// TestPacked16EncodeDecode checks RGB565, RGBA5551, and RGBA4444 conversion.
func TestPacked16EncodeDecode(t *testing.T) {
	tests := []struct {
		format Format
		data   []byte
		pixel  color.NRGBA
	}{
		{FormatRGB565, []byte{0x00, 0xf8}, color.NRGBA{R: 255, A: 255}},
		{FormatRGBA5551, []byte{0x00, 0xfc}, color.NRGBA{R: 255, A: 255}},
		{FormatRGBA5551, []byte{0x00, 0x7c}, color.NRGBA{R: 255}},
		{FormatRGBA4444, []byte{0x00, 0xff}, color.NRGBA{R: 255, A: 255}},
		{FormatRGBA4444, []byte{0x00, 0x8f}, color.NRGBA{R: 255, A: 136}},
	}

	for _, tt := range tests {
		t.Run(tt.format.String(), func(t *testing.T) {
			decoded, err := DecodeImage(tt.data, 1, 1, tt.format)
			if err != nil {
				t.Fatalf("DecodeImage: %v", err)
			}

			want := [4]byte{tt.pixel.R, tt.pixel.G, tt.pixel.B, tt.pixel.A}
			if got := [4]byte(decoded.Pix[:4]); got != want {
				t.Fatalf("pixel = %v, want %v", got, want)
			}

			encoded, _, _, err := EncodeImage(SolidImage(1, 1, tt.pixel), tt.format)
			if err != nil {
				t.Fatalf("EncodeImage: %v", err)
			}

			if !bytes.Equal(encoded, tt.data) {
				t.Fatalf("encoded data = %v, want %v", encoded, tt.data)
			}
		})
	}
}

// TestRGB8BGR8DDSAndKTX checks 24-bit RGB and BGR data in both containers.
func TestRGB8BGR8DDSAndKTX(t *testing.T) {
	img := SolidImage(3, 2, color.NRGBA{R: 10, G: 20, B: 30, A: 40})
	tests := []struct {
		format Format
		data   []byte
	}{
		{FormatRGB8, []byte{10, 20, 30, 10, 20, 30, 10, 20, 30, 10, 20, 30, 10, 20, 30, 10, 20, 30}},
		{FormatBGR8, []byte{30, 20, 10, 30, 20, 10, 30, 20, 10, 30, 20, 10, 30, 20, 10, 30, 20, 10}},
	}

	for _, tt := range tests {
		t.Run(tt.format.String(), func(t *testing.T) {
			decoded, err := DecodeImage(tt.data, 1, 1, tt.format)
			if err != nil {
				t.Fatalf("DecodeImage: %v", err)
			}

			if got := [4]byte(decoded.Pix[:4]); got != [4]byte{10, 20, 30, 255} {
				t.Fatalf("pixel = %v, want [10 20 30 255]", got)
			}

			ds, err := EncodeDDS(img, tt.format)
			if err != nil {
				t.Fatalf("EncodeDDS: %v", err)
			}

			if got := ds.Faces[0].Mipmaps[0]; !bytes.Equal(got, tt.data) {
				t.Fatalf("DDS data = %v, want %v", got, tt.data)
			}

			var ddsBuf bytes.Buffer

			if err := ds.Write(&ddsBuf); err != nil {
				t.Fatalf("DDS Write: %v", err)
			}

			readDDS, err := ReadDDS(&ddsBuf)
			if err != nil {
				t.Fatalf("ReadDDS: %v", err)
			}

			if readDDS.Format != tt.format {
				t.Fatalf("DDS format = %v, want %v", readDDS.Format, tt.format)
			}

			ktx, err := EncodeKTX(img, tt.format)
			if err != nil {
				t.Fatalf("EncodeKTX: %v", err)
			}

			var ktxBuf bytes.Buffer

			if err := ktx.Write(&ktxBuf); err != nil {
				t.Fatalf("KTX Write: %v", err)
			}

			readKTX, err := ReadKTX(&ktxBuf)
			if err != nil {
				t.Fatalf("ReadKTX: %v", err)
			}

			if readKTX.Format != tt.format {
				t.Fatalf("KTX format = %v, want %v", readKTX.Format, tt.format)
			}

			if got := readKTX.Faces[0].Mipmaps[0]; !bytes.Equal(got, tt.data) {
				t.Fatalf("KTX data = %v, want %v", got, tt.data)
			}
		})
	}
}

// TestRGB10A2EncodeDecode checks conversion of packed RGB10A2 channel values.
func TestRGB10A2EncodeDecode(t *testing.T) {
	const packed = uint32(0xA02003FF) // R=1023, G=0, B=514, A=2.

	data := make([]byte, 4)
	binary.LittleEndian.PutUint32(data, packed)

	decoded, err := DecodeImage(data, 1, 1, FormatRGB10A2)
	if err != nil {
		t.Fatalf("DecodeImage: %v", err)
	}

	if got := [4]byte(decoded.Pix[:4]); got != [4]byte{255, 0, 128, 170} {
		t.Fatalf("decoded pixel = %v, want [255 0 128 170]", got)
	}

	encoded, _, _, err := EncodeImage(SolidImage(1, 1, color.NRGBA{R: 255, G: 0, B: 128, A: 170}), FormatRGB10A2)
	if err != nil {
		t.Fatalf("EncodeImage: %v", err)
	}

	if got := binary.LittleEndian.Uint32(encoded); got != packed {
		t.Fatalf("encoded pixel = %#08x, want %#08x", got, packed)
	}
}

// TestDDSDX10UncompressedRead checks reading supported DX10 uncompressed formats.
func TestDDSDX10UncompressedRead(t *testing.T) {
	tests := []struct {
		name    string
		dxgi    uint32
		payload []byte
		format  Format
	}{
		{"RGBA8", 28, []byte{10, 20, 30, 40}, FormatRGBA8},
		{"RGBA8SRGB", 29, []byte{10, 20, 30, 40}, FormatRGBA8},
		{"BGRA8", 87, []byte{30, 20, 10, 40}, FormatBGRA8},
		{"BGRA8SRGB", 91, []byte{30, 20, 10, 40}, FormatBGRA8},
		{"BGRX8", 88, []byte{30, 20, 10, 40}, FormatBGRX8},
		{"BGRX8SRGB", 93, []byte{30, 20, 10, 40}, FormatBGRX8},
		{"R8", 61, []byte{10}, FormatR8},
		{"RG8", 49, []byte{10, 20}, FormatRG8},
		{"R8SNORM", 63, []byte{0x80}, FormatR8S},
		{"RG8SNORM", 51, []byte{0x80, 0x7f}, FormatRG8S},
		{"A8", 65, []byte{40}, FormatA8},
		{"RGB565", 85, []byte{0x00, 0xf8}, FormatRGB565},
		{"RGBA5551", 86, []byte{0x00, 0xfc}, FormatRGBA5551},
		{"RGBA4444", 115, []byte{0x00, 0xff}, FormatRGBA4444},
		{"RGB10A2", 24, []byte{0xff, 0x03, 0x20, 0xa0}, FormatRGB10A2},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer

			for _, value := range []any{
				uint32(DDSMagic),
				&DDSHeader{
					Size:              DDSHeaderSize,
					Flags:             DDSFlagCaps | DDSFlagHeight | DDSFlagWidth | DDSFlagPitch | DDSFlagPixelFormat,
					Width:             1,
					Height:            1,
					PitchOrLinearSize: uint32(len(tt.payload)), // #nosec G115 // Each fixture contains one pixel of at most four bytes.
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

			buf.Write(tt.payload)

			d, err := ReadDDS(&buf)
			if err != nil {
				t.Fatalf("ReadDDS: %v", err)
			}

			if d.Format != tt.format {
				t.Fatalf("format = %s, want %s", d.Format, tt.format)
			}

			img, err := DecodeImage(d.Faces[0].Mipmaps[0], d.Width, d.Height, d.Format)
			if err != nil {
				t.Fatalf("DecodeImage: %v", err)
			}

			want := [4]byte{10, 20, 30, 40}

			switch tt.format {
			case FormatBGRX8:
				want[3] = 255

				if got := d.Faces[0].Mipmaps[0][3]; got != 255 {
					t.Fatalf("stored X = %d, want 255", got)
				}

			case FormatR8:
				want = [4]byte{10, 10, 10, 255}

			case FormatRG8:
				want = [4]byte{10, 20, 0, 255}

			case FormatRGB10A2:
				want = [4]byte{255, 0, 128, 170}

			case FormatR8S:
				want = [4]byte{0, 0, 0, 255}

			case FormatRG8S:
				want = [4]byte{0, 255, 0, 255}

			case FormatA8:
				want = [4]byte{0, 0, 0, 40}

			case FormatRGB565, FormatRGBA5551, FormatRGBA4444:
				want = [4]byte{255, 0, 0, 255}
			}

			if got := [4]byte(img.Pix[:4]); got != want {
				t.Fatalf("pixel = %v, want %v", got, want)
			}
		})
	}
}

// assertDDSUncompressedRoundTrip checks DDS encoding, writing, reading, and pixel decoding.
func assertDDSUncompressedRoundTrip(t *testing.T, format Format, pixel color.NRGBA) {
	t.Helper()

	img := SolidImage(4, 4, pixel)

	ds, err := EncodeDDS(img, format)
	if err != nil {
		t.Fatalf("encode dds: %v", err)
	}

	var buf bytes.Buffer

	if err := ds.Write(&buf); err != nil {
		t.Fatalf("write dds: %v", err)
	}

	read, err := ReadDDS(bytes.NewReader(buf.Bytes()))
	if err != nil {
		t.Fatalf("read dds: %v", err)
	}

	if read.Format != format {
		t.Fatalf("format = %s, want %s", read.Format, format)
	}

	decoded, err := DecodeImage(read.Faces[0].Mipmaps[0], read.Width, read.Height, read.Format)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}

	want := [4]byte{pixel.R, pixel.G, pixel.B, pixel.A}
	for i := 0; i < len(decoded.Pix); i += 4 {
		if got := [4]byte(decoded.Pix[i : i+4]); got != want {
			t.Fatalf("pixel %d = %v, want %v", i/4, got, want)
		}
	}
}
