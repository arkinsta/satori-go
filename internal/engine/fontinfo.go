// SPDX-License-Identifier: MPL-2.0

package engine

import (
	"encoding/binary"
	"strings"
	"unicode/utf16"
)

// sfntTable returns a table of a font, or nil.
func sfntTable(data []byte, tag string) []byte {
	if len(data) < 12 {
		return nil
	}
	count := int(binary.BigEndian.Uint16(data[4:]))
	for i := range count {
		record := 12 + i*16
		if record+16 > len(data) {
			return nil
		}
		if string(data[record:record+4]) != tag {
			continue
		}
		start, size := uint64(binary.BigEndian.Uint32(data[record+8:])), uint64(binary.BigEndian.Uint32(data[record+12:]))
		if start+size > uint64(len(data)) {
			return nil
		}
		return data[start : start+size]
	}
	return nil
}

// describeFont reads the family, weight and style that a font says it has.
func describeFont(data []byte) (family string, weight int, style string) {
	style = "normal"
	if os2 := sfntTable(data, "OS/2"); len(os2) >= 64 {
		weight = int(binary.BigEndian.Uint16(os2[4:]))
		if binary.BigEndian.Uint16(os2[62:])&1 != 0 {
			style = "italic"
		}
	}
	if weight < 1 || weight > 1000 {
		weight = 400
	}
	name := sfntTable(data, "name")
	if len(name) < 6 {
		return "", weight, style
	}
	count, storage := int(binary.BigEndian.Uint16(name[2:])), int(binary.BigEndian.Uint16(name[4:]))
	best := 0
	for i := range count {
		r := 6 + i*12
		if r+12 > len(name) {
			break
		}
		platform, language := binary.BigEndian.Uint16(name[r:]), binary.BigEndian.Uint16(name[r+4:])
		id := binary.BigEndian.Uint16(name[r+6:])
		start := storage + int(binary.BigEndian.Uint16(name[r+10:]))
		size := int(binary.BigEndian.Uint16(name[r+8:]))
		if start+size > len(name) || size > 512 || id != 1 && id != 16 {
			continue
		}
		raw := name[start : start+size]
		// The typographic family (16) is better than the one of old
		// applications (1), which can include the weight; and so is English.
		score := 1
		if id == 16 {
			score += 4
		}
		text := string(raw)
		if platform == 3 || platform == 0 {
			units := make([]uint16, len(raw)/2)
			for j := range units {
				units[j] = binary.BigEndian.Uint16(raw[j*2:])
			}
			text = string(utf16.Decode(units))
			score++
			if language == 0x409 {
				score++
			}
		}
		if text = strings.TrimSpace(validText(text)); score > best && text != "" {
			family, best = text, score
		}
	}
	return family, weight, style
}
