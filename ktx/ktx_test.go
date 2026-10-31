// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/bcn

package ktx

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"testing"

	"github.com/woozymasta/bcn"
)

// TestDecodeConfigRejectsZeroDimension checks malformed sizes through image.DecodeConfig.
func TestDecodeConfigRejectsZeroDimension(t *testing.T) {
	for _, size := range [][2]uint32{{0, 1}, {1, 0}} {
		header := bcn.KTXHeader{
			Identifier:  bcn.KTXIdentifier,
			Endianness:  bcn.KTXEndianness,
			PixelWidth:  size[0],
			PixelHeight: size[1],
		}

		var data bytes.Buffer

		if err := bcn.WriteKTXHeader(&data, &header); err != nil {
			t.Fatalf("write KTX header: %v", err)
		}

		_, _, err := image.DecodeConfig(&data)
		if !errors.Is(err, bcn.ErrInvalidDimensions) {
			t.Errorf("image.DecodeConfig for %dx%d = %v, want ErrInvalidDimensions", size[0], size[1], err)
		}
	}
}

// TestDecodeConfigRejectsDimensionsThatDoNotFitInt covers uint32-to-int conversion on 32-bit systems.
func TestDecodeConfigRejectsDimensionsThatDoNotFitInt(t *testing.T) {
	if uint64(^uint32(0)) <= uint64(int(^uint(0)>>1)) {
		t.Skip("int can represent every uint32 dimension")
	}

	header := bcn.KTXHeader{
		Identifier:  bcn.KTXIdentifier,
		Endianness:  bcn.KTXEndianness,
		PixelWidth:  ^uint32(0),
		PixelHeight: 1,
	}

	var data bytes.Buffer

	if err := binary.Write(&data, binary.LittleEndian, &header); err != nil {
		t.Fatalf("write KTX header: %v", err)
	}

	_, err := decodeConfig(&data)
	if !errors.Is(err, bcn.ErrSizeOverflow) {
		t.Fatalf("decodeConfig error = %v, want ErrSizeOverflow", err)
	}
}
