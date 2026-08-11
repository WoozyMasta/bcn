// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/bcn

package bcn

import "testing"

// TestDXTCompatibilityAliases checks that legacy DXT names match their BC aliases.
func TestDXTCompatibilityAliases(t *testing.T) {
	if FormatDXT1 != FormatBC1 || FormatDXT3 != FormatBC2 || FormatDXT5 != FormatBC3 {
		t.Fatal("DXT format aliases do not match BC formats")
	}

	var (
		_ = EncodeDXT1
		_ = DecodeDXT1
		_ = EncodeDXT1WithOptions
		_ = DecodeDXT1WithOptions
		_ = EncodeDXT3
		_ = DecodeDXT3
		_ = EncodeDXT3WithOptions
		_ = DecodeDXT3WithOptions
		_ = EncodeDXT5
		_ = DecodeDXT5
		_ = EncodeDXT5WithOptions
		_ = DecodeDXT5WithOptions
	)

	if KTXGLCompressedRGBS3TCDXT1 != KTXGLCompressedRGBS3TCBC1 ||
		KTXGLCompressedRGBAS3TCDXT1 != KTXGLCompressedRGBAS3TCBC1 ||
		KTXGLCompressedRGBAS3TCDXT3 != KTXGLCompressedRGBAS3TCBC2 ||
		KTXGLCompressedRGBAS3TCDXT5 != KTXGLCompressedRGBAS3TCBC3 {
		t.Fatal("KTX DXT aliases do not match BC constants")
	}
}
