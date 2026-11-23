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
	"math"
	"testing"
)

// boundsImage reports caller-provided bounds without allocating pixel storage.
type boundsImage struct {
	bounds image.Rectangle
}

// TestPublicSizeArithmeticRejectsOverflow covers image sizes that wrap to zero.
func TestPublicSizeArithmeticRejectsOverflow(t *testing.T) {
	maxInt := int(^uint(0) >> 1)
	width := maxInt/2 + 1

	const height = 4

	tests := []struct {
		name string
		call func() error
	}{
		{
			name: "compressed encode",
			call: func() error {
				_, err := EncodeBC1(nil, width, height)

				return err
			},
		},
		{
			name: "raw encode",
			call: func() error {
				_, err := encodeBlocksWithOptions(nil, width, height, FormatRGB8, nil)

				return err
			},
		},
		{
			name: "compressed decode",
			call: func() error {
				_, err := DecodeBC1(nil, width, height)

				return err
			},
		},
		{
			name: "raw decode",
			call: func() error {
				_, err := decodeBlocks(nil, width, height, FormatRGB8)

				return err
			},
		},
		{
			name: "image decode",
			call: func() error {
				_, err := DecodeImage(nil, width, height, FormatBC1)

				return err
			},
		},
		{
			name: "image decode into",
			call: func() error {
				_, err := DecodeImageInto(nil, nil, width, height, FormatBC1, nil)

				return err
			},
		},
		{
			name: "HDR encode",
			call: func() error {
				_, err := EncodeBC6H(nil, width, height, false)

				return err
			},
		},
		{
			name: "HDR FP32 encode",
			call: func() error {
				_, err := EncodeBC6HFloat32(nil, width, height, false)

				return err
			},
		},
		{
			name: "HDR decode",
			call: func() error {
				_, err := DecodeBC6H(nil, width, height, false)

				return err
			},
		},
		{
			name: "HDR FP32 decode",
			call: func() error {
				_, err := DecodeBC6HFloat32(nil, width, height, false)

				return err
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := callWithoutPanic(t, test.call)
			if !errors.Is(err, ErrSizeOverflow) {
				t.Fatalf("error = %v, want ErrSizeOverflow", err)
			}
		})
	}
}

// TestImageEncodingRejectsInvalidLayouts ensures error-returning image APIs validate before copying.
func TestImageEncodingRejectsInvalidLayouts(t *testing.T) {
	maxInt := int(^uint(0) >> 1)
	minInt := -maxInt - 1

	var typedNil *image.NRGBA

	tests := []struct {
		name string
		img  image.Image
		want error
	}{
		{name: "nil image", want: ErrInvalidImage},
		{name: "typed nil image", img: typedNil, want: ErrInvalidImage},
		{
			name: "overflowing rectangle",
			img:  boundsImage{bounds: image.Rect(minInt, 0, maxInt, 1)},
			want: ErrSizeOverflow,
		},
		{
			name: "short NRGBA stride",
			img: &image.NRGBA{
				Pix:    make([]byte, 4),
				Stride: 1,
				Rect:   image.Rect(0, 0, 2, 2),
			},
			want: ErrInvalidImage,
		},
		{
			name: "short NRGBA pixels",
			img: &image.NRGBA{
				Pix:    make([]byte, 4),
				Stride: 8,
				Rect:   image.Rect(0, 0, 2, 2),
			},
			want: ErrInvalidImage,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, _, _, err := EncodeImageWithOptions(test.img, FormatBC1, nil)
			if !errors.Is(err, test.want) {
				t.Fatalf("EncodeImageWithOptions error = %v, want %v", err, test.want)
			}

			dst := bytes.Repeat([]byte{0xa5}, 64)
			before := bytes.Clone(dst)
			_, _, _, err = EncodeImageInto(dst, test.img, FormatBC1, nil)

			if !errors.Is(err, test.want) {
				t.Fatalf("EncodeImageInto error = %v, want %v", err, test.want)
			}

			if !bytes.Equal(dst, before) {
				t.Fatal("EncodeImageInto modified dst on validation error")
			}
		})
	}
}

// TestDecodeImageValidatesPayloadBeforeReusingDestination ensures validation errors do not mutate dst.
func TestDecodeImageValidatesPayloadBeforeReusingDestination(t *testing.T) {
	dst := &image.NRGBA{
		Pix:    bytes.Repeat([]byte{0xa5}, 64),
		Stride: 16,
		Rect:   image.Rect(3, 5, 7, 9),
	}
	beforePix := bytes.Clone(dst.Pix)
	beforeRect := dst.Rect
	beforeStride := dst.Stride

	got, err := DecodeImageInto(dst, nil, 4, 4, FormatBC1, nil)
	if got != nil {
		t.Fatalf("DecodeImageInto returned image %p, want nil", got)
	}

	if !errors.Is(err, ErrInsufficientData) {
		t.Fatalf("DecodeImageInto error = %v, want ErrInsufficientData", err)
	}

	if !bytes.Equal(dst.Pix, beforePix) || dst.Rect != beforeRect || dst.Stride != beforeStride {
		t.Fatal("DecodeImageInto modified dst before rejecting payload")
	}
}

// TestRawDecodeAllowsTrailingData preserves the raw decode length contract.
func TestRawDecodeAllowsTrailingData(t *testing.T) {
	decoded, err := decodeBlocks(make([]byte, 4*4*3+1), 4, 4, FormatRGB8)
	if err != nil {
		t.Fatalf("decodeBlocks returned error: %v", err)
	}

	if len(decoded) != 4*4*4 {
		t.Fatalf("decoded length = %d, want %d", len(decoded), 4*4*4)
	}
}

// TestBlockRangePartitioningAvoidsProductOverflow covers extreme totals and worker counts.
func TestBlockRangePartitioningAvoidsProductOverflow(t *testing.T) {
	maxInt := int(^uint(0) >> 1)
	if got := selectBlockWorkers(maxInt, maxInt, maxInt, blockGrain, 0); got != maxInt/blockGrain {
		t.Fatalf("selectBlockWorkers at MaxInt = %d, want %d", got, maxInt/blockGrain)
	}

	start, end := splitBlockRange(maxInt, 3, 2)
	if start < 0 || end < start || end != maxInt {
		t.Fatalf("splitBlockRange(MaxInt, 3, 2) = [%d, %d), want a valid final range ending at MaxInt", start, end)
	}

	start, end = splitBlockRange(maxInt, maxInt, maxInt-1)
	if start != maxInt-1 || end != maxInt {
		t.Fatalf("splitBlockRange(MaxInt, MaxInt, MaxInt-1) = [%d, %d), want [%d, %d)", start, end, maxInt-1, maxInt)
	}
}

// TestSelectBlockWorkers checks work bounds, auto selection, and explicit limits.
func TestSelectBlockWorkers(t *testing.T) {
	tests := []struct {
		name                                string
		total, requested, procs, auto, want int
	}{
		{name: "below two ranges", total: 511, procs: 8, want: 1},
		{name: "at two ranges", total: 512, procs: 8, want: 2},
		{name: "above threshold", total: 769, procs: 8, want: 3},
		{name: "one processor", total: 4096, requested: 8, procs: 1, want: 1},
		{name: "direct", total: 4096, requested: 1, procs: 8, want: 1},
		{name: "negative uses auto", total: 4096, requested: -2, procs: 8, auto: 4, want: 4},
		{name: "auto caps at processors", total: 4096, procs: 3, auto: 4, want: 3},
		{name: "explicit ignores auto cap", total: 4096, requested: 10, procs: 6, auto: 4, want: 6},
		{name: "explicit caps at work", total: 256, requested: 512, procs: 16, want: 1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := selectBlockWorkers(tt.total, tt.requested, tt.procs, blockGrain, tt.auto)
			if got != tt.want {
				t.Fatalf("workers = %d, want %d", got, tt.want)
			}
		})
	}
}

// TestBlockDecoderValidatesDstBeforeWriting checks the destination length guard.
func TestBlockDecoderValidatesDstBeforeWriting(t *testing.T) {
	dst := bytes.Repeat([]byte{0xa5}, 63)
	data := make([]byte, 8)

	err := decodeBlocksInto(dst, data, 4, 4, FormatBC1, nil)
	if err == nil {
		t.Fatal("decodeBlocksInto returned no error for a short destination")
	}

	if !bytes.Equal(dst, bytes.Repeat([]byte{0xa5}, len(dst))) {
		t.Fatal("decodeBlocksInto modified dst on validation error")
	}
}

// TestContainerWritersRejectUnrepresentableDimensions checks uint32 header conversions.
func TestContainerWritersRejectUnrepresentableDimensions(t *testing.T) {
	if uint64(int(^uint(0)>>1)) <= math.MaxUint32 {
		t.Skip("int cannot represent a value above uint32 on this architecture")
	}

	width64 := uint64(math.MaxUint32)
	width64++
	width := int(width64)
	face := Face{Mipmaps: [][]byte{nil}}
	tests := []struct {
		name  string
		write func(*bytes.Buffer) error
	}{
		{
			name: "DDS",
			write: func(dst *bytes.Buffer) error {
				return (&DDS{Format: FormatBC1, Width: width, Height: 1, Faces: []Face{face}}).Write(dst)
			},
		},
		{
			name: "KTX",
			write: func(dst *bytes.Buffer) error {
				return (&KTX{Format: FormatBC1, Width: width, Height: 1, Faces: []Face{face}}).Write(dst)
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var dst bytes.Buffer

			err := callWithoutPanic(t, func() error { return test.write(&dst) })

			if !errors.Is(err, ErrSizeOverflow) {
				t.Fatalf("writer error = %v, want ErrSizeOverflow", err)
			}

			if dst.Len() != 0 {
				t.Fatalf("writer wrote %d bytes before rejecting dimensions", dst.Len())
			}
		})
	}
}

// TestContainerReadersRejectDimensionsThatDoNotFitInt checks header conversion on 32-bit systems.
func TestContainerReadersRejectDimensionsThatDoNotFitInt(t *testing.T) {
	if uint64(int(^uint(0)>>1)) >= math.MaxUint32 {
		t.Skip("int can represent every uint32 dimension")
	}

	t.Run("DDS", func(t *testing.T) {
		var data bytes.Buffer

		if err := binary.Write(&data, binary.LittleEndian, uint32(DDSMagic)); err != nil {
			t.Fatalf("write DDS magic: %v", err)
		}

		if err := binary.Write(&data, binary.LittleEndian, CreateDDSHeaderRGBA8(math.MaxUint32, 1, 1)); err != nil {
			t.Fatalf("write DDS header: %v", err)
		}

		_, err := ReadDDS(&data)
		if !errors.Is(err, ErrSizeOverflow) {
			t.Fatalf("ReadDDS error = %v, want ErrSizeOverflow", err)
		}
	})

	t.Run("KTX", func(t *testing.T) {
		header := KTXHeader{
			Identifier:           KTXIdentifier,
			Endianness:           KTXEndianness,
			GlType:               KTXGLUnsignedByte,
			GlTypeSize:           1,
			GlFormat:             KTXGLRGBA,
			GlInternalFormat:     KTXGLRGBA8,
			GlBaseInternalFormat: KTXGLRGBA,
			PixelWidth:           math.MaxUint32,
			PixelHeight:          1,
			NumberOfFaces:        1,
			NumberOfMipmapLevels: 1,
		}

		var data bytes.Buffer

		if err := binary.Write(&data, binary.LittleEndian, &header); err != nil {
			t.Fatalf("write KTX header: %v", err)
		}

		_, err := ReadKTX(&data)
		if !errors.Is(err, ErrSizeOverflow) {
			t.Fatalf("ReadKTX error = %v, want ErrSizeOverflow", err)
		}
	})
}

// TestDDSWriterRejectsInvalidLayout checks validation before writing any bytes.
func TestDDSWriterRejectsInvalidLayout(t *testing.T) {
	block := make([]byte, 8)
	face := Face{Mipmaps: [][]byte{block}}
	chain := Face{Mipmaps: [][]byte{block, block}}

	tests := []struct {
		want          error
		name          string
		faces         []Face
		width, height int
		format        Format
	}{
		{
			name:   "short BC1 mip",
			format: FormatBC1,
			width:  4,
			height: 4,
			faces:  []Face{{Mipmaps: [][]byte{block[:7]}}},
			want:   ErrMipmapSizeMismatch,
		},
		{
			name:   "empty BC1 mip",
			format: FormatBC1,
			width:  4,
			height: 4,
			faces:  []Face{{Mipmaps: [][]byte{nil}}},
			want:   ErrMipmapSizeMismatch,
		},
		{
			name:   "long RGB8 mip",
			format: FormatRGB8,
			width:  3,
			height: 2,
			faces:  []Face{{Mipmaps: [][]byte{make([]byte, 20)}}},
			want:   ErrMipmapSizeMismatch,
		},
		{
			name:   "excess mip levels",
			format: FormatBC1,
			width:  1,
			height: 1,
			faces:  []Face{chain},
			want:   ErrInvalidDDSMipmapCount,
		},
		{
			name:   "rectangular cubemap",
			format: FormatBC1,
			width:  4,
			height: 3,
			faces:  []Face{face, face, face, face, face, face},
			want:   ErrInvalidDimensions,
		},
		{
			name:   "unequal mip counts",
			format: FormatBC1,
			width:  4,
			height: 4,
			faces:  []Face{face, face, face, face, face, chain},
			want:   ErrMipmapCountMismatch,
		},
		{
			name:   "short mip on last cube face",
			format: FormatBC1,
			width:  4,
			height: 4,
			faces:  []Face{chain, chain, chain, chain, chain, {Mipmaps: [][]byte{block, block[:7]}}},
			want:   ErrMipmapSizeMismatch,
		},
		{
			name:   "unrepresentable linear size",
			format: FormatBC3,
			width:  65536,
			height: 65536,
			faces:  []Face{{Mipmaps: [][]byte{make([]byte, 16)}}},
			want:   ErrSizeOverflow,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			d := DDS{Format: test.format, Width: test.width, Height: test.height, Faces: test.faces}

			var dst bytes.Buffer

			if err := d.Write(&dst); !errors.Is(err, test.want) {
				t.Fatalf("DDS.Write error = %v, want %v", err, test.want)
			}

			if dst.Len() != 0 {
				t.Fatalf("DDS.Write wrote %d bytes before rejecting the layout", dst.Len())
			}
		})
	}
}

// TestKTXWriterRejectsInvalidLayout checks validation before writing any bytes.
func TestKTXWriterRejectsInvalidLayout(t *testing.T) {
	block := make([]byte, 8)
	face := Face{Mipmaps: [][]byte{block}}
	shortChain := Face{Mipmaps: [][]byte{block, block[:7]}}

	tests := []struct {
		want          error
		name          string
		faces         []Face
		width, height int
		format        Format
	}{
		{
			name:   "short RGBA8 mip",
			format: FormatRGBA8,
			width:  2,
			height: 2,
			faces:  []Face{{Mipmaps: [][]byte{make([]byte, 4)}}},
			want:   ErrMipmapSizeMismatch,
		},
		{
			name:   "trailing RGB8 bytes",
			format: FormatRGB8,
			width:  3,
			height: 2,
			faces:  []Face{{Mipmaps: [][]byte{make([]byte, 19)}}},
			want:   ErrMipmapSizeMismatch,
		},
		{
			name:   "long BC1 mip",
			format: FormatBC1,
			width:  4,
			height: 4,
			faces:  []Face{{Mipmaps: [][]byte{make([]byte, 9)}}},
			want:   ErrMipmapSizeMismatch,
		},
		{
			name:   "same short mip on all cube faces",
			format: FormatBC1,
			width:  4,
			height: 4,
			faces:  []Face{shortChain, shortChain, shortChain, shortChain, shortChain, shortChain},
			want:   ErrMipmapSizeMismatch,
		},
		{
			name:   "excess mip levels",
			format: FormatBC1,
			width:  1,
			height: 1,
			faces:  []Face{{Mipmaps: [][]byte{block, block}}},
			want:   ErrInvalidKTXMipmapCount,
		},
		{
			name:   "rectangular cubemap",
			format: FormatBC1,
			width:  4,
			height: 3,
			faces:  []Face{face, face, face, face, face, face},
			want:   ErrInvalidDimensions,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			k := KTX{Format: test.format, Width: test.width, Height: test.height, Faces: test.faces}

			var dst bytes.Buffer

			if err := k.Write(&dst); !errors.Is(err, test.want) {
				t.Fatalf("KTX.Write error = %v, want %v", err, test.want)
			}

			if dst.Len() != 0 {
				t.Fatalf("KTX.Write wrote %d bytes before rejecting the layout", dst.Len())
			}
		})
	}
}

// requireErrorWithoutPanic fails when a size validation path panics or accepts the input.
// callWithoutPanic returns the function error and fails the current test on panic.
func callWithoutPanic(t *testing.T, call func() error) (err error) {
	t.Helper()

	defer func() {
		if recovered := recover(); recovered != nil {
			t.Fatalf("call panicked: %v", recovered)
		}
	}()

	return call()
}

// ColorModel returns NRGBA for boundsImage.
func (i boundsImage) ColorModel() color.Model {
	return color.NRGBAModel
}

// Bounds returns the configured rectangle.
func (i boundsImage) Bounds() image.Rectangle {
	return i.bounds
}

// At returns an opaque black sample.
func (boundsImage) At(int, int) color.Color {
	return color.NRGBA{A: 255}
}
