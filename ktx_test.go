// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/bcn

package bcn

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"io"
	"testing"
)

// TestKTXRoundTrip checks compressed image encoding and decoding through KTX.
func TestKTXRoundTrip(t *testing.T) {
	img := SolidImage(8, 8, color.NRGBA{R: 120, G: 80, B: 200, A: 255})

	ktx, err := EncodeKTXWithOptions([]image.Image{img}, FormatBC1, &EncodeOptions{QualityLevel: QualityLevelFast})
	if err != nil {
		t.Fatalf("encode ktx: %v", err)
	}

	buf := &bytes.Buffer{}
	if err := ktx.Write(buf); err != nil {
		t.Fatalf("write ktx: %v", err)
	}

	read, err := ReadKTX(bytes.NewReader(buf.Bytes()))
	if err != nil {
		t.Fatalf("read ktx: %v", err)
	}

	if read.Width != 8 || read.Height != 8 || read.Format != FormatBC1 {
		t.Fatalf("ktx header mismatch")
	}

	if len(read.Faces) != 1 || len(read.Faces[0].Mipmaps) != 1 {
		t.Fatalf("expected 1 face/1 mip")
	}
}

// TestKTXBC1AlphaMode checks that RGB BC1 cannot be mistaken for RGBA BC1.
func TestKTXBC1AlphaMode(t *testing.T) {
	// Equal endpoints and index 3 for all texels.
	block := []byte{0, 0, 0, 0, 0xff, 0xff, 0xff, 0xff}
	tex := KTX{
		Format: FormatBC1,
		Width:  4,
		Height: 4,
		Faces:  []Face{{Mipmaps: [][]byte{block}}},
	}

	var buf bytes.Buffer

	if err := tex.Write(&buf); err != nil {
		t.Fatal(err)
	}

	data := buf.Bytes()

	_, img, err := DecodeKTX(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}

	if got := img.NRGBAAt(0, 0); got != (color.NRGBA{}) {
		t.Fatalf("RGBA BC1 pixel = %v, want transparent black", got)
	}

	binary.LittleEndian.PutUint32(data[28:], KTXGLCompressedRGBS3TCBC1) // glInternalFormat
	binary.LittleEndian.PutUint32(data[32:], KTXGLRGB)                  // glBaseInternalFormat

	src := bytes.NewReader(data)
	_, _, err = DecodeKTX(src)
	requireAPIError(t, err, ErrUnsupportedFormat)

	if got := src.Len(); got != len(data)-ktxHeaderSize {
		t.Fatalf("RGB BC1 payload was read, %d bytes remaining", got)
	}
}

// TestKTXCubemapMipmaps checks KTX cubemap faces and mip levels round-trip.
func TestKTXCubemapMipmaps(t *testing.T) {
	images := []image.Image{
		SolidImage(8, 8, color.NRGBA{R: 255, G: 0, B: 0, A: 255}),
		SolidImage(8, 8, color.NRGBA{R: 0, G: 255, B: 0, A: 255}),
		SolidImage(8, 8, color.NRGBA{R: 0, G: 0, B: 255, A: 255}),
		SolidImage(8, 8, color.NRGBA{R: 255, G: 255, B: 0, A: 255}),
		SolidImage(8, 8, color.NRGBA{R: 255, G: 0, B: 255, A: 255}),
		SolidImage(8, 8, color.NRGBA{R: 0, G: 255, B: 255, A: 255}),
	}

	ktx, err := EncodeKTXWithOptions(
		images, FormatBC1, &EncodeOptions{GenerateMipmaps: true, QualityLevel: QualityLevelFast},
	)
	if err != nil {
		t.Fatalf("encode cubemap: %v", err)
	}

	buf := &bytes.Buffer{}
	if err := ktx.Write(buf); err != nil {
		t.Fatalf("write ktx: %v", err)
	}

	read, err := ReadKTX(bytes.NewReader(buf.Bytes()))
	if err != nil {
		t.Fatalf("read ktx: %v", err)
	}

	if !read.IsCubemap() {
		t.Fatalf("expected cubemap")
	}

	if len(read.Faces[0].Mipmaps) != len(ktx.Faces[0].Mipmaps) {
		t.Fatalf("mipmap count mismatch")
	}
}

// TestKTXBC5RoundTrip checks BC5 channel data through KTX encoding and decoding.
func TestKTXBC5RoundTrip(t *testing.T) {
	img := SolidImage(8, 8, color.NRGBA{R: 40, G: 210, B: 10, A: 255})

	ktx, err := EncodeKTXWithOptions([]image.Image{img}, FormatBC5, &EncodeOptions{QualityLevel: QualityLevelFast})
	if err != nil {
		t.Fatalf("encode ktx: %v", err)
	}

	buf := &bytes.Buffer{}
	if err := ktx.Write(buf); err != nil {
		t.Fatalf("write ktx: %v", err)
	}

	read, err := ReadKTX(bytes.NewReader(buf.Bytes()))
	if err != nil {
		t.Fatalf("read ktx: %v", err)
	}

	if read.Format != FormatBC5 {
		t.Fatalf("expected bc5")
	}
}

// TestKTXBC4SBC5SRoundTrip checks signed BC4 and BC5 through KTX containers.
func TestKTXBC4SBC5SRoundTrip(t *testing.T) {
	img := SolidImage(4, 4, color.NRGBA{R: 128, G: 128, A: 255})
	for _, format := range []Format{FormatBC4S, FormatBC5S} {
		ktx, err := EncodeKTX(img, format)
		if err != nil {
			t.Fatalf("encode %s: %v", format, err)
		}

		var buf bytes.Buffer

		if err := ktx.Write(&buf); err != nil {
			t.Fatalf("write %s: %v", format, err)
		}

		read, err := ReadKTX(&buf)
		if err != nil {
			t.Fatalf("read %s: %v", format, err)
		}

		if read.Format != format {
			t.Fatalf("format = %s, want %s", read.Format, format)
		}
	}
}

// TestKTXUncompressedRoundTrip checks packed and byte-aligned KTX pixel formats.
func TestKTXUncompressedRoundTrip(t *testing.T) {
	const width, height = 257, 3

	img := intoGradient(width, height)
	for _, format := range []Format{FormatRGBA8, FormatBGRA8, FormatRGB10A2, FormatRGB565, FormatRGBA5551, FormatRGBA4444} {
		ktx, err := EncodeKTXWithOptions([]image.Image{img}, format, nil)
		if err != nil {
			t.Fatalf("encode ktx %s: %v", format, err)
		}

		buf := &bytes.Buffer{}
		if err := ktx.Write(buf); err != nil {
			t.Fatalf("write ktx %s: %v", format, err)
		}

		read, err := ReadKTX(bytes.NewReader(buf.Bytes()))
		if err != nil {
			t.Fatalf("read ktx %s: %v", format, err)
		}

		if read.Format != format || read.Width != width || read.Height != height {
			t.Fatalf("ktx %s header mismatch: got format %v %dx%d", format, read.Format, read.Width, read.Height)
		}

		if !bytes.Equal(read.Faces[0].Mipmaps[0], ktx.Faces[0].Mipmaps[0]) {
			t.Fatalf("ktx %s pixel bytes changed after round-trip", format)
		}

		_, decoded, err := DecodeKTX(bytes.NewReader(buf.Bytes()))
		if err != nil {
			t.Fatalf("decode ktx %s: %v", format, err)
		}

		if decoded == nil || decoded.Bounds().Dx() != width || decoded.Bounds().Dy() != height {
			t.Fatalf("ktx %s decode size mismatch", format)
		}
	}
}

// TestKTXPackedChannelOrder checks the GL_RGBA input and GL_BGRA output layouts.
func TestKTXPackedChannelOrder(t *testing.T) {
	tests := []struct {
		format   Format
		glType   uint32
		internal uint32
		pixel    color.NRGBA
		rgbaWord uint16
		bgraWord uint16
	}{
		{
			format: FormatRGBA5551, glType: KTXGLUnsignedShort1555Rev, internal: KTXGLRGB5A1,
			pixel: color.NRGBA{R: 255, G: 132, B: 8, A: 255}, rgbaWord: 0x861f, bgraWord: 0xfe01,
		},
		{
			format: FormatRGBA4444, glType: KTXGLUnsignedShort4444Rev, internal: KTXGLRGBA4,
			pixel: color.NRGBA{R: 255, G: 136, B: 17, A: 170}, rgbaWord: 0xa18f, bgraWord: 0xaf81,
		},
	}

	for _, tt := range tests {
		t.Run(tt.format.String(), func(t *testing.T) {
			header := KTXHeader{
				Identifier:           KTXIdentifier,
				Endianness:           KTXEndianness,
				GlType:               tt.glType,
				GlTypeSize:           2,
				GlFormat:             KTXGLRGBA,
				GlInternalFormat:     tt.internal,
				GlBaseInternalFormat: KTXGLRGBA,
				PixelWidth:           5,
				PixelHeight:          1,
				NumberOfFaces:        1,
				NumberOfMipmapLevels: 1,
			}

			var buf bytes.Buffer

			if err := binary.Write(&buf, binary.LittleEndian, &header); err != nil {
				t.Fatal(err)
			}

			mip := [16]byte{12} // imageSize, five uint16 pixels, then two bytes of row padding.
			for i := 4; i < 14; i += 4 {
				binary.LittleEndian.PutUint16(mip[i:], tt.rgbaWord)
			}

			buf.Write(mip[:])

			_, img, err := DecodeKTX(&buf)
			if err != nil {
				t.Fatal(err)
			}

			for x := range 5 {
				want := color.NRGBA{}
				if x%2 == 0 {
					want = tt.pixel
				}

				if got := img.NRGBAAt(x, 0); got != want {
					t.Errorf("GL_RGBA decoded pixel %d = %v, want %v", x, got, want)
				}
			}

			tex, err := EncodeKTX(SolidImage(1, 1, tt.pixel), tt.format)
			if err != nil {
				t.Fatal(err)
			}

			buf.Reset()

			if err := tex.Write(&buf); err != nil {
				t.Fatal(err)
			}

			data := buf.Bytes()
			if got := binary.LittleEndian.Uint32(data[24:]); got != KTXGLBGRA {
				t.Errorf("glFormat = %#x, want GL_BGRA", got)
			}

			if got := binary.LittleEndian.Uint16(data[ktxHeaderSize+4:]); got != tt.bgraWord {
				t.Errorf("GL_BGRA pixel = %#04x, want %#04x", got, tt.bgraWord)
			}
		})
	}
}

// TestKTXUncompressedR8RG8 checks uncompressed single- and two-channel KTX data.
func TestKTXUncompressedR8RG8(t *testing.T) {
	img := SolidImage(3, 2, color.NRGBA{R: 10, G: 20, B: 30, A: 40})
	assertKTXUncompressedChannel(
		t,
		img,
		FormatR8,
		[]byte{10, 10, 10, 10, 10, 10},
		[4]byte{10, 10, 10, 255},
	)
	assertKTXUncompressedChannel(
		t,
		img,
		FormatRG8,
		[]byte{10, 20, 10, 20, 10, 20, 10, 20, 10, 20, 10, 20},
		[4]byte{10, 20, 0, 255},
	)
}

// TestKTXUncompressedR8SRG8S checks signed single- and two-channel KTX data.
func TestKTXUncompressedR8SRG8S(t *testing.T) {
	img := SolidImage(3, 2, color.NRGBA{R: 0, G: 128, B: 30, A: 40})
	assertKTXUncompressedChannel(
		t,
		img,
		FormatR8S,
		[]byte{0x81, 0x81, 0x81, 0x81, 0x81, 0x81},
		[4]byte{0, 0, 0, 255},
	)
	assertKTXUncompressedChannel(
		t,
		img,
		FormatRG8S,
		[]byte{0x81, 0, 0x81, 0, 0x81, 0, 0x81, 0, 0x81, 0, 0x81, 0},
		[4]byte{0, 128, 0, 255},
	)
}

// TestKTXUncompressedA8 checks KTX encoding and decoding of alpha-only pixels.
func TestKTXUncompressedA8(t *testing.T) {
	img := SolidImage(3, 2, color.NRGBA{R: 10, G: 20, B: 30, A: 40})

	ktx, err := EncodeKTX(img, FormatA8)
	if err != nil {
		t.Fatalf("EncodeKTX: %v", err)
	}

	var buf bytes.Buffer

	if err := ktx.Write(&buf); err != nil {
		t.Fatalf("Write: %v", err)
	}

	read, err := ReadKTX(&buf)
	if err != nil {
		t.Fatalf("ReadKTX: %v", err)
	}

	if read.Format != FormatA8 {
		t.Fatalf("format = %s, want A8", read.Format)
	}

	if got := read.Faces[0].Mipmaps[0]; !bytes.Equal(got, []byte{40, 40, 40, 40, 40, 40}) {
		t.Fatalf("stored data = %v, want [40 40 40 40 40 40]", got)
	}

	decoded, err := DecodeImage(read.Faces[0].Mipmaps[0], read.Width, read.Height, read.Format)
	if err != nil {
		t.Fatalf("DecodeImage: %v", err)
	}

	if got := [4]byte(decoded.Pix[:4]); got != [4]byte{0, 0, 0, 40} {
		t.Fatalf("pixel = %v, want [0 0 0 40]", got)
	}
}

// TestKTXHeaderGeometry checks that ReadKTX validates its header before reading metadata.
func TestKTXHeaderGeometry(t *testing.T) {
	tests := []struct {
		want   error
		name   string
		width  uint32
		depth  uint32
		arrays uint32
		faces  uint32
		mips   uint32
	}{
		{name: "single face", width: 1, faces: 1, mips: 1},
		{name: "cube", width: 1, faces: 6, mips: 1},
		{name: "zero mip count", width: 1, faces: 1},
		{name: "zero faces", width: 1, mips: 1, want: ErrInvalidFaceCount},
		{name: "two faces", width: 1, faces: 2, mips: 1, want: ErrInvalidFaceCount},
		{name: "huge face count", width: 1, faces: 1 << 30, mips: 1, want: ErrInvalidFaceCount},
		{name: "excess mip", width: 1, faces: 1, mips: 2, want: ErrInvalidKTXMipmapCount},
		{name: "non-square cube", width: 2, faces: 6, mips: 1, want: ErrInvalidDimensions},
		{name: "zero width", faces: 1, mips: 1, want: ErrInvalidDimensions},
		{name: "depth one", width: 1, depth: 1, faces: 1, mips: 1, want: ErrKTX3DNotSupported},
		{name: "array", width: 1, arrays: 2, faces: 1, mips: 1, want: ErrKTXArraysNotSupported},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			const metadataSize = 8

			header := KTXHeader{
				Identifier:            KTXIdentifier,
				Endianness:            KTXEndianness,
				GlTypeSize:            1,
				GlInternalFormat:      KTXGLCompressedRGBAS3TCBC1,
				GlBaseInternalFormat:  KTXGLRGBA,
				PixelWidth:            test.width,
				PixelHeight:           1,
				PixelDepth:            test.depth,
				NumberOfArrayElements: test.arrays,
				NumberOfFaces:         test.faces,
				NumberOfMipmapLevels:  test.mips,
				BytesOfKeyValueData:   metadataSize,
			}

			var buf bytes.Buffer

			if err := WriteKTXHeader(&buf, &header); err != nil {
				t.Fatal(err)
			}

			if test.want == nil {
				buf.Write([]byte{3, 0, 0, 0, 'x', 0, 1, 0}) // metadata
				buf.Write([]byte{8, 0, 0, 0})               // imageSize

				for range test.faces {
					buf.Write([]byte{1, 2, 3, 4, 5, 6, 7, 8})
				}
			} else {
				// Truncate metadata so a regression cannot reach payload allocation.
				buf.WriteByte(3)
			}

			tex, err := ReadKTX(&buf)
			if !errors.Is(err, test.want) {
				t.Fatalf("ReadKTX error = %v, want %v", err, test.want)
			}

			if test.want != nil {
				if got := buf.Len(); got != 1 {
					t.Fatalf("unread metadata = %d bytes, want 1", got)
				}

				return
			}

			if uint64(len(tex.Faces)) != uint64(test.faces) {
				t.Fatalf("face count = %d, want %d", len(tex.Faces), test.faces)
			}

			if len(tex.Faces[0].Mipmaps) != 1 || buf.Len() != 0 {
				t.Fatalf("expected one mip level and no unread payload, got %+v and %d bytes", tex, buf.Len())
			}
		})
	}
}

// TestKTXMipPayload checks the declared imageSize and the bytes left unread on failure.
func TestKTXMipPayload(t *testing.T) {
	tests := []struct {
		want          error
		name          string
		unread        int
		payload       int
		width, height uint32
		imageSize     uint32
		metadata      uint32
		format        Format
	}{
		{
			name:      "short BC1 size",
			format:    FormatBC1,
			width:     8,
			height:    4,
			imageSize: 8,
			payload:   16,
			unread:    16,
			want:      ErrMipmapSizeMismatch,
		},
		{
			name:      "long BC1 size",
			format:    FormatBC1,
			width:     8,
			height:    4,
			imageSize: 20,
			payload:   20,
			unread:    20,
			want:      ErrMipmapSizeMismatch,
		},
		{
			name:      "short RGB8 size",
			format:    FormatRGB8,
			width:     3,
			height:    2,
			imageSize: 20,
			payload:   24,
			unread:    24,
			want:      ErrMipmapSizeMismatch,
		},
		{
			name:      "long RGB8 size",
			format:    FormatRGB8,
			width:     3,
			height:    2,
			imageSize: 28,
			payload:   28,
			unread:    28,
			want:      ErrMipmapSizeMismatch,
		},
		{
			name:    "zero RGB8 size",
			format:  FormatRGB8,
			width:   3,
			height:  2,
			payload: 24,
		},
		{
			name:      "truncated BC1 payload",
			format:    FormatBC1,
			width:     8,
			height:    4,
			imageSize: 16,
			payload:   15,
			unread:    19,
			want:      io.ErrUnexpectedEOF,
		},
		{
			name:      "stream budget includes header",
			format:    FormatBC1,
			width:     32768,
			height:    16384,
			imageSize: 8,
			payload:   8,
			unread:    12,
			want:      ErrKTXStreamTooLarge,
		},
		{
			name:      "stream budget includes metadata",
			format:    FormatBC1,
			width:     4,
			height:    4,
			imageSize: 8,
			metadata:  maxKTXStreamBytes - ktxHeaderSize - 4,
			payload:   8,
			unread:    12,
			want:      ErrKTXStreamTooLarge,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			glType, typeSize, glFormat, internal, base, err := ktxHeaderFormats(test.format)
			if err != nil {
				t.Fatal(err)
			}

			header := KTXHeader{
				Identifier:           KTXIdentifier,
				Endianness:           KTXEndianness,
				GlType:               glType,
				GlTypeSize:           typeSize,
				GlFormat:             glFormat,
				GlInternalFormat:     internal,
				GlBaseInternalFormat: base,
				PixelWidth:           test.width,
				PixelHeight:          test.height,
				NumberOfFaces:        1,
				NumberOfMipmapLevels: 1,
				BytesOfKeyValueData:  test.metadata,
			}

			var data bytes.Buffer

			if err := WriteKTXHeader(&data, &header); err != nil {
				t.Fatal(err)
			}

			data.Write(binary.LittleEndian.AppendUint32(nil, test.imageSize))
			data.Write(make([]byte, test.payload))

			var r io.Reader = &data

			if errors.Is(test.want, ErrKTXStreamTooLarge) {
				r = io.LimitReader(r, int64(data.Len()))
			}

			tex, err := ReadKTX(r)
			if !errors.Is(err, test.want) || data.Len() != test.unread {
				t.Fatalf(
					"ReadKTX error = %v, unread bytes = %d, want %v and %d",
					err, data.Len(), test.want, test.unread,
				)
			}

			if test.want == nil && len(tex.Faces[0].Mipmaps[0]) != 18 {
				t.Fatal("expected 18 bytes of tight RGB8 data")
			}
		})
	}
}

// assertKTXUncompressedChannel checks the stored bytes and decoded pixel for one KTX format.
func assertKTXUncompressedChannel(
	t *testing.T,
	img image.Image,
	format Format,
	wantData []byte,
	wantPixel [4]byte,
) {
	t.Helper()
	t.Run(format.String(), func(t *testing.T) {
		ktx, err := EncodeKTX(img, format)
		if err != nil {
			t.Fatalf("EncodeKTX: %v", err)
		}

		var buf bytes.Buffer

		if err := ktx.Write(&buf); err != nil {
			t.Fatalf("Write: %v", err)
		}

		read, err := ReadKTX(&buf)
		if err != nil {
			t.Fatalf("ReadKTX: %v", err)
		}

		if read.Format != format {
			t.Fatalf("format = %s, want %s", read.Format, format)
		}

		if got := read.Faces[0].Mipmaps[0]; !bytes.Equal(got, wantData) {
			t.Fatalf("stored data = %v, want %v", got, wantData)
		}

		decoded, err := DecodeImage(read.Faces[0].Mipmaps[0], read.Width, read.Height, read.Format)
		if err != nil {
			t.Fatalf("DecodeImage: %v", err)
		}

		if got := [4]byte(decoded.Pix[:4]); got != wantPixel {
			t.Fatalf("pixel = %v, want %v", got, wantPixel)
		}
	})
}
