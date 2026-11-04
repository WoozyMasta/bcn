// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/bcn

package bcn

import (
	"encoding/binary"
	"io"
)

// ddsCheckedWriter detects short writes while encoding DDS headers.
type ddsCheckedWriter struct {
	dst io.Writer // Destination for the encoded bytes.
}

// ReadDDSHeader reads DDS magic + header.
func ReadDDSHeader(r io.Reader) (*DDSHeader, error) {
	var h DDSHeader

	if err := readDDSHeader(r, &h); err != nil {
		return nil, err
	}

	return &h, nil
}

// ReadDDSHeaderDX10 reads the optional DX10 header.
func ReadDDSHeaderDX10(r io.Reader, h *DDSHeader) (*DDSHeaderDX10, error) {
	if h == nil {
		return nil, nil
	}

	if (h.PixelFormat.Flags&DDSPFFourCC == 0) || h.PixelFormat.FourCC != DDSFourCCDX10 {
		return nil, nil
	}

	var dx10 DDSHeaderDX10

	if err := binary.Read(r, binary.LittleEndian, &dx10); err != nil {
		return nil, err
	}

	return &dx10, nil
}

// WriteDDSMagic writes DDS magic.
func WriteDDSMagic(w io.Writer) error {
	var magic [4]byte

	binary.LittleEndian.PutUint32(magic[:], DDSMagic)

	_, err := (ddsCheckedWriter{dst: w}).Write(magic[:])

	return err
}

// WriteDDSHeader writes DDS header (without magic).
func WriteDDSHeader(w io.Writer, h *DDSHeader) error {
	if h == nil {
		return ErrNilDDSHeader
	}

	return binary.Write(ddsCheckedWriter{dst: w}, binary.LittleEndian, h)
}

// Write propagates writer errors and reports a short write with a nil error.
func (w ddsCheckedWriter) Write(p []byte) (int, error) {
	n, err := w.dst.Write(p)
	if err == nil && n < len(p) {
		return n, io.ErrShortWrite
	}

	return n, err
}

// readDDSHeader reads and validates the common header into caller-owned storage.
func readDDSHeader(r io.Reader, h *DDSHeader) error {
	var magic uint32

	if err := binary.Read(r, binary.LittleEndian, &magic); err != nil {
		return err
	}

	if magic != DDSMagic {
		return ErrInvalidDDSMagic
	}

	if err := binary.Read(r, binary.LittleEndian, h); err != nil {
		return err
	}

	if h.Size != DDSHeaderSize {
		return ErrInvalidDDSHeaderSize
	}

	if h.PixelFormat.Size != DDSPixelFormatSize {
		return ErrInvalidDDSPixelFormatSize
	}

	return nil
}
