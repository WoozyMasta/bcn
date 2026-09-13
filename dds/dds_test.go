// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/bcn

package dds

import (
	"bytes"
	"encoding/binary"
	"errors"
	"testing"

	"github.com/woozymasta/bcn"
)

// TestDecodeConfigRejectsDimensionsThatDoNotFitInt covers uint32-to-int conversion on 32-bit systems.
func TestDecodeConfigRejectsDimensionsThatDoNotFitInt(t *testing.T) {
	if uint64(^uint32(0)) <= uint64(int(^uint(0)>>1)) {
		t.Skip("int can represent every uint32 dimension")
	}

	var data bytes.Buffer

	if err := binary.Write(&data, binary.LittleEndian, uint32(bcn.DDSMagic)); err != nil {
		t.Fatalf("write DDS magic: %v", err)
	}

	if err := binary.Write(&data, binary.LittleEndian, bcn.CreateDDSHeaderRGBA8(^uint32(0), 1, 1)); err != nil {
		t.Fatalf("write DDS header: %v", err)
	}

	_, err := decodeConfig(&data)
	if !errors.Is(err, bcn.ErrSizeOverflow) {
		t.Fatalf("decodeConfig error = %v, want ErrSizeOverflow", err)
	}
}
