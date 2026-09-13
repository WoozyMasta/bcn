// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/bcn

package bcn

import "math"

// uint32FromInt converts an int when it is representable in a 32-bit header field.
func uint32FromInt(v int) (uint32, error) {
	if v < 0 || uint64(v) > math.MaxUint32 {
		return 0, ErrSizeOverflow
	}

	return uint32(v), nil
}

// intFromUint32 converts a header size only when it is representable as int.
func intFromUint32(v uint32) (int, error) {
	if uint64(v) > uint64(maxIntValue) {
		return 0, ErrSizeOverflow
	}

	return int(v), nil
}
