// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/bcn

package bcn_test

import (
	"bytes"
	"fmt"
	"image"

	"github.com/woozymasta/bcn"
)

// ExampleEncodeImage shows how to encode an image as BC1 blocks.
func ExampleEncodeImage() {
	img := image.NewNRGBA(image.Rect(0, 0, 4, 4))

	blocks, width, height, err := bcn.EncodeImage(img, bcn.FormatBC1)
	if err != nil {
		panic(err)
	}

	decoded, err := bcn.DecodeImage(blocks, width, height, bcn.FormatBC1)
	if err != nil {
		panic(err)
	}

	fmt.Println(len(blocks), decoded.Bounds())

	// Output:
	// 8 (0,0)-(4,4)
}

// ExampleEncodeDDSWithOptions shows how to encode an image and mipmaps into DDS.
func ExampleEncodeDDSWithOptions() {
	img := image.NewNRGBA(image.Rect(0, 0, 4, 4))

	dds, err := bcn.EncodeDDSWithOptions([]image.Image{img}, bcn.FormatBC3, &bcn.EncodeOptions{
		GenerateMipmaps: true,
	})
	if err != nil {
		panic(err)
	}

	var dst bytes.Buffer

	if err := dds.Write(&dst); err != nil {
		panic(err)
	}

	fmt.Println(dds.Format, len(dds.Faces), len(dds.Faces[0].Mipmaps), dst.Len() > 0)

	// Output:
	// BC3 1 3 true
}

// ExampleEncodeBC6H shows how to encode RGB half-float pixels as BC6H.
func ExampleEncodeBC6H() {
	const width, height = 4, 4

	// 0x3c00 is float16 1.0.
	src := make([]uint16, width*height*3)
	for i := range src {
		src[i] = 0x3c00
	}

	blocks, err := bcn.EncodeBC6H(src, width, height, false)
	if err != nil {
		panic(err)
	}

	decoded, err := bcn.DecodeBC6H(blocks, width, height, false)
	if err != nil {
		panic(err)
	}

	fmt.Println(len(blocks), len(decoded))

	// Output:
	// 16 48
}
