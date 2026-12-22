// SPDX-License-Identifier: MPL-2.0
// Derived from Satori's src/font.ts.

package engine

import (
	"bytes"
	"compress/flate"
	"encoding/binary"
	"io"
	"math/bits"
)

// woffToSfnt converts WOFF to a TrueType or OpenType font. The size of the
// result is limited, and grows with what's decompressed, not with the sizes that
// the font claims. It throws if the font is invalid.
func woffToSfnt(r fontReader, maxBytes int64) []byte {
	if flavor := r.tag(4); flavor != "\x00\x01\x00\x00" && flavor != "OTTO" {
		throw("Unsupported OpenType flavor %q", flavor)
	}
	numTables := r.u16(12)
	if numTables == 0 {
		throw("The WOFF font has no tables.")
	}
	r.check(44, numTables*20)

	size := int64(12 + numTables*16)
	for i := range numTables {
		size += (int64(r.u32(44+i*20+12)) + 3) &^ 3
	}
	if size > maxBytes {
		throwErr(fontLimitError(maxBytes))
	}

	var out bytes.Buffer
	header := make([]byte, 12+numTables*16)
	copy(header, r[4:8])
	entrySelector := bits.Len(uint(numTables)) - 1
	searchRange := (1 << entrySelector) * 16
	binary.BigEndian.PutUint16(header[4:], uint16(numTables))
	binary.BigEndian.PutUint16(header[6:], uint16(searchRange))
	binary.BigEndian.PutUint16(header[8:], uint16(entrySelector))
	binary.BigEndian.PutUint16(header[10:], uint16(numTables*16-searchRange))
	out.Write(header)

	for i := range numTables {
		entry := 44 + i*20
		offset, compressed, length := r.offset(entry+4), r.offset(entry+8), r.offset(entry+12)

		record := header[12+i*16:]
		copy(record, r[entry:entry+4])
		copy(record[4:], r[entry+16:entry+20]) // checksum
		binary.BigEndian.PutUint32(record[8:], uint32(out.Len()))
		binary.BigEndian.PutUint32(record[12:], uint32(length))

		if compressed < length {
			// Without the header and checksum of zlib.
			r.check(offset, compressed)
			if compressed < 2 {
				throw("Decompression error: %q is too short", r.tag(entry))
			}
			inflate := flate.NewReader(bytes.NewReader(r[offset+2 : offset+compressed]))
			n, err := io.Copy(&out, io.LimitReader(inflate, int64(length)+1))
			if err != nil {
				throw("Decompression error: %q: %v", r.tag(entry), err)
			}
			if n != int64(length) {
				throw("Decompression error: %q decompressed length doesn't match recorded length", r.tag(entry))
			}
		} else {
			r.check(offset, length)
			out.Write(r[offset : offset+length])
		}
		for out.Len()%4 != 0 {
			out.WriteByte(0)
		}
	}
	sfnt := out.Bytes()
	copy(sfnt, header)
	return sfnt
}
