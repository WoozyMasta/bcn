// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/bcn

package bcn

import (
	"io"
	"testing"
)

// ddsShortWriter deliberately accepts one fewer byte than requested.
type ddsShortWriter struct {
	err error // Error returned alongside the short byte count.
}

// TestDDSHeaderShortWrite covers short writes in the magic and header helpers.
func TestDDSHeaderShortWrite(t *testing.T) {
	header := CreateDDSHeaderRGBA8(4, 4, 1)
	tests := []struct {
		name  string
		write func(io.Writer) error
	}{
		{name: "magic", write: WriteDDSMagic},
		{
			name: "header",
			write: func(w io.Writer) error {
				return WriteDDSHeader(w, header)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			requireAPIError(t, tt.write(ddsShortWriter{}), io.ErrShortWrite)
			requireAPIError(t, tt.write(ddsShortWriter{err: io.ErrClosedPipe}), io.ErrClosedPipe)
		})
	}
}

// Write returns a short count together with the configured error.
func (w ddsShortWriter) Write(p []byte) (int, error) {
	return len(p) - 1, w.err
}
