// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/bcn

package bcn

const (
	// CubeFacePosX is +X.
	CubeFacePosX CubeFace = iota
	// CubeFaceNegX is -X.
	CubeFaceNegX
	// CubeFacePosY is +Y.
	CubeFacePosY
	// CubeFaceNegY is -Y.
	CubeFaceNegY
	// CubeFacePosZ is +Z.
	CubeFacePosZ
	// CubeFaceNegZ is -Z.
	CubeFaceNegZ
)

// CubeFace identifies cubemap face order used by EncodeDDS/KTX.
type CubeFace int
