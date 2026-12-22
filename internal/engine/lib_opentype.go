// SPDX-License-Identifier: MIT
// Derived from the npm package @shuding/opentype.js 1.4.0-beta.0 (MIT,
// Copyright (c) 2020 Frederik De Bleser).

package engine

import (
	"errors"
	"fmt"
	"math"
	"sync"
	"sync/atomic"
)

// A bounds-checked reader of the parts of TrueType and OpenType fonts that
// font.go uses. Outlines are read when they're first drawn, and everything else
// that's read then is checked again, as fonts are untrusted. Like in
// opentype.js, tables can be read past their length, within the font.

const (
	// Of a single glyph, with its components.
	fontMaxGlyphPoints     = 1 << 18
	fontMaxGlyphComponents = 1 << 12
	fontMaxComponentDepth  = 32
	// Of the outlines that are cached of a font.
	fontMaxCachedOutlineBytes = 8 << 20
	// cmaps with ranges that aren't in order are searched linearly.
	fontMaxUnorderedRanges = 1 << 12
	// If there's no limit on the size of fonts.
	fontDefaultMaxBytes = 256 << 20
)

// parsedFont is immutable after parsing, apart from its synchronized cache of
// outlines, and shared by concurrent renders.
type parsedFont struct {
	// data is the uncompressed sfnt, for shaping. id identifies it. data may be
	// the slice that was parsed, which must not be modified.
	data []byte
	id   uint64

	unitsPerEm float64
	macStyle   int
	ascender   float64 // of the hhea table
	descender  float64
	lineGap    float64
	os2        *fontOS2 // or nil
	numGlyphs  int

	cmap      fontCmap
	glyf      int // offsets of tables
	loca      int
	shortLoca bool
	cff       *cffFont // nil for TrueType outlines

	mu           sync.RWMutex
	outlines     map[int]*glyphOutline
	outlineBytes int
}

// fontOS2 is the OS/2 table. xHeight is 0 when it's missing.
type fontOS2 struct {
	xAvgCharWidth float64
	usWeightClass int
	fsSelection   int
	sxHeight      float64
}

// glyphOutline has path commands in font units: M, L, Q, C and Z, with 2, 2, 4,
// 6 and 0 coordinates, control points first.
type glyphOutline struct {
	ops    []byte
	coords []float64
}

func (o *glyphOutline) add(op byte, coords ...float64) {
	if len(o.ops) >= fontMaxGlyphPoints {
		throw("The outline of a glyph is too complex.")
	}
	o.ops = append(o.ops, op)
	o.coords = append(o.coords, coords...)
}

var fontIDs atomic.Uint64

// fontReader reads big-endian numbers, and throws when they're out of bounds.
type fontReader []byte

func (r fontReader) check(offset, size int) {
	if offset < 0 || size < 0 || offset > len(r)-size {
		throw("Offset is outside the bounds of the font")
	}
}

func (r fontReader) u8(offset int) int {
	r.check(offset, 1)
	return int(r[offset])
}

func (r fontReader) u16(offset int) int {
	r.check(offset, 2)
	return int(r[offset])<<8 | int(r[offset+1])
}

func (r fontReader) i16(offset int) int { return int(int16(r.u16(offset))) }

func (r fontReader) u32(offset int) uint32 {
	r.check(offset, 4)
	return uint32(r[offset])<<24 | uint32(r[offset+1])<<16 | uint32(r[offset+2])<<8 | uint32(r[offset+3])
}

// offset reads a 32-bit offset or length. Those that don't fit throw.
func (r fontReader) offset(offset int) int {
	v := r.u32(offset)
	if v > math.MaxInt32 {
		throw("Offset is outside the bounds of the font")
	}
	return int(v)
}

func (r fontReader) tag(offset int) string {
	r.check(offset, 4)
	return string(r[offset : offset+4])
}

// errWOFF2 is returned for WOFF2 fonts that can't be decoded.
var errWOFF2 = errors.New("failed to decode the WOFF2 font")

// parseFontFile sniffs TTF, OTF, WOFF and WOFF2 (through e.decodeWOFF2) and
// parses it. It returns an error for bad data, and never panics. maxBytes
// limits the size of the font before and after decompressing it.
func parseFontFile(e *layoutEngine, data []byte, maxBytes int64) (font *parsedFont, err error) {
	defer func() {
		if r := recover(); r != nil {
			font = nil
			if e, ok := r.(error); ok {
				err = recoverErrorOnly(e)
			} else {
				err = fmt.Errorf("invalid font: %v", r)
			}
		}
	}()
	if maxBytes <= 0 {
		maxBytes = fontDefaultMaxBytes
	}
	if int64(len(data)) > maxBytes {
		return nil, fontLimitError(maxBytes)
	}
	r := fontReader(data)
	switch r.tag(0) {
	case "wOF2":
		// The size of the sfnt, which is only a hint for decoders.
		if int64(r.u32(16)) > maxBytes {
			return nil, fontLimitError(maxBytes)
		}
		data = e.decodeWOFF2(data)
		if data == nil {
			return nil, errWOFF2
		}
		if int64(len(data)) > maxBytes {
			return nil, fontLimitError(maxBytes)
		}
	case "wOFF":
		data = woffToSfnt(r, maxBytes)
	}
	return parseSfnt(data), nil
}

func fontLimitError(maxBytes int64) error {
	return &LimitError{Limit: "MaxFontBytes", Max: maxBytes}
}

// recoverErrorOnly is recoverError without panicking for aborts.
func recoverErrorOnly(err error) error {
	var a *abortError
	if errors.As(err, &a) {
		return a.err
	}
	return recoverError(err)
}

func parseSfnt(data []byte) *parsedFont {
	r := fontReader(data)
	font := &parsedFont{data: data}

	switch signature := r.tag(0); signature {
	case "\x00\x01\x00\x00", "true", "typ1", "OTTO":
		// Like in opentype.js, the tables tell which outlines there are.
	default:
		throw("Unsupported OpenType signature %q", signature)
	}

	// Like in opentype.js, later tables replace earlier ones with the same tag.
	tables := map[string]int{}
	numTables := r.u16(4)
	for i := range numTables {
		record := 12 + i*16
		r.check(record, 16)
		switch tag := r.tag(record); tag {
		case "cmap", "head", "hhea", "hmtx", "maxp", "OS/2", "glyf", "loca", "CFF ":
			tables[tag] = r.offset(record + 8)
		}
	}
	for _, tag := range []string{"cmap", "head", "hhea", "hmtx", "maxp"} {
		if _, ok := tables[tag]; !ok {
			throw("Font doesn't contain a %q table.", tag)
		}
	}

	head := tables["head"]
	if r.u32(head+12) != 0x5f0f3cf5 {
		throw("Font header has wrong magic number.")
	}
	unitsPerEm := r.u16(head + 18)
	if unitsPerEm == 0 {
		throw("Font has no units per em.")
	}
	font.unitsPerEm = float64(unitsPerEm)
	font.macStyle = r.u16(head + 44)
	font.shortLoca = r.i16(head+50) == 0

	hhea := tables["hhea"]
	font.ascender = float64(r.i16(hhea + 4))
	font.descender = float64(r.i16(hhea + 6))
	font.lineGap = float64(r.i16(hhea + 8))

	font.numGlyphs = r.u16(tables["maxp"] + 4)

	if os2, ok := tables["OS/2"]; ok {
		r.check(os2, 78)
		font.os2 = &fontOS2{
			xAvgCharWidth: float64(r.i16(os2 + 2)),
			usWeightClass: r.u16(os2 + 4),
			fsSelection:   r.u16(os2 + 62),
		}
		if r.u16(os2) >= 2 {
			font.os2.sxHeight = float64(r.i16(os2 + 86))
		}
	}

	font.cmap = parseCmap(r, tables["cmap"])

	glyf, hasGlyf := tables["glyf"]
	loca, hasLoca := tables["loca"]
	if hasGlyf && hasLoca {
		size := 4
		if font.shortLoca {
			size = 2
		}
		r.check(loca, (font.numGlyphs+1)*size)
		font.glyf, font.loca = glyf, loca
	} else if cff, ok := tables["CFF "]; ok {
		font.cff = parseCFF(r, cff, font.numGlyphs)
	} else {
		throw("Font doesn't contain TrueType or CFF outlines.")
	}
	font.id = fontIDs.Add(1)
	return font
}

// fontCmap maps characters to glyphs with the ranges of the subtable, instead
// of a map with all characters, as ranges can be huge.
type fontCmap struct {
	data    fontReader
	format  int
	offset  int // of the first range
	count   int
	ordered bool // the ranges can be searched
}

func parseCmap(r fontReader, start int) fontCmap {
	if r.u16(start) != 0 {
		throw("cmap table version should be 0.")
	}
	// The last subtable with Unicode or Windows characters is used.
	offset := -1
	for i := r.u16(start+2) - 1; i >= 0; i-- {
		platform := r.u16(start + 4 + i*8)
		encoding := r.u16(start + 4 + i*8 + 2)
		if platform == 3 && (encoding == 0 || encoding == 1 || encoding == 10) || platform == 0 && encoding <= 4 {
			offset = start + r.offset(start+4+i*8+4)
			break
		}
	}
	if offset == -1 {
		throw("No valid cmap sub-tables found.")
	}
	c := fontCmap{data: r, format: r.u16(offset)}
	switch c.format {
	case 12:
		c.offset = offset + 16
		c.count = r.offset(offset + 12)
		if c.count > len(r)/12 {
			throw("Offset is outside the bounds of the font")
		}
		r.check(c.offset, c.count*12)
	case 4:
		segCount := r.u16(offset+6) >> 1
		c.offset = offset + 14
		r.check(c.offset, 2+segCount*8)
		// Like in opentype.js, without the last segment, which is U+FFFF.
		c.count = max(segCount-1, 0)
	default:
		throw("Only format 4 and 12 cmap tables are supported (found format %d).", c.format)
	}
	c.ordered = true
	previous := int64(-1)
	for i := range c.count {
		first, last := c.bounds(i)
		if first <= previous || last < first {
			c.ordered = false
			break
		}
		previous = last
	}
	if !c.ordered && c.count > fontMaxUnorderedRanges {
		throw("The ranges of the cmap table aren't in order.")
	}
	return c
}

// segCount is that of format 4.
func (c *fontCmap) segCount() int { return c.count + 1 }

func (c *fontCmap) bounds(i int) (first, last int64) {
	if c.format == 12 {
		return int64(c.data.u32(c.offset + i*12)), int64(c.data.u32(c.offset + i*12 + 4))
	}
	return int64(c.data.u16(c.offset + 2 + (c.segCount()+i)*2)), int64(c.data.u16(c.offset + i*2))
}

func (c *fontCmap) glyph(i int, r rune) int {
	first, _ := c.bounds(i)
	if c.format == 12 {
		return int(c.data.u32(c.offset+i*12+8) + uint32(int64(r)-first))
	}
	n := c.segCount()
	idDelta := c.data.u16(c.offset + 2 + (n*2+i)*2)
	position := c.offset + 2 + (n*3+i)*2
	idRangeOffset := c.data.u16(position)
	if idRangeOffset == 0 {
		return (int(r) + idDelta) & 0xffff
	}
	position += idRangeOffset + (int(r)-int(first))*2
	if position > len(c.data)-2 {
		return 0
	}
	glyph := c.data.u16(position)
	if glyph != 0 {
		glyph = (glyph + idDelta) & 0xffff
	}
	return glyph
}

func (c *fontCmap) lookup(r rune) int {
	if c.ordered {
		low, high := 0, c.count
		for low < high {
			i := int(uint(low+high) >> 1)
			first, last := c.bounds(i)
			if int64(r) < first {
				high = i
			} else if int64(r) > last {
				low = i + 1
			} else {
				return c.glyph(i, r)
			}
		}
		return 0
	}
	// Later ranges replace earlier ones.
	for i := c.count - 1; i >= 0; i-- {
		if first, last := c.bounds(i); int64(r) >= first && int64(r) <= last {
			return c.glyph(i, r)
		}
	}
	return 0
}

// charToGlyphIndex returns the glyph of the first character of a string, or 0.
func (f *parsedFont) charToGlyphIndex(s string) int {
	for _, r := range s {
		return f.cmap.lookup(r)
	}
	return 0
}

// outline returns the path of a glyph in font units. It throws if it's invalid.
func (f *parsedFont) outline(glyph int) *glyphOutline {
	f.mu.RLock()
	o := f.outlines[glyph]
	f.mu.RUnlock()
	if o != nil {
		return o
	}
	if glyph < 0 || glyph >= f.numGlyphs {
		throw("The font has no glyph %d.", glyph)
	}
	o = &glyphOutline{}
	if f.cff != nil {
		f.cff.outline(glyph, o)
	} else {
		points, _ := (&glyfReader{font: f}).points(glyph, 0)
		glyfPath(points, o)
	}

	size := 128 + cap(o.ops) + cap(o.coords)*8
	if size > fontMaxCachedOutlineBytes/4 {
		return o
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if cached := f.outlines[glyph]; cached != nil {
		return cached
	}
	if f.outlines == nil || f.outlineBytes+size > fontMaxCachedOutlineBytes {
		f.outlines = map[int]*glyphOutline{}
		f.outlineBytes = 0
	}
	f.outlines[glyph] = o
	f.outlineBytes += size
	return o
}

// glyfPoint is a point of a TrueType outline.
type glyfPoint struct {
	x, y          float64
	onCurve, last bool // last is that of a contour
}

// glyfReader reads a glyph with its components, and limits their total size.
type glyfReader struct {
	font               *parsedFont
	total, nComponents int
}

func (g *glyfReader) grow(points int) {
	g.total += points
	if g.total > fontMaxGlyphPoints {
		throw("The outline of a glyph is too complex.")
	}
}

// points returns the points of a glyph, and false if it has no outline.
func (g *glyfReader) points(glyph, depth int) ([]glyfPoint, bool) {
	f := g.font
	if glyph < 0 || glyph >= f.numGlyphs {
		return nil, false // a missing component
	}
	r := fontReader(f.data)
	var offset, next int
	if f.shortLoca {
		offset, next = r.u16(f.loca+glyph*2)*2, r.u16(f.loca+glyph*2+2)*2
	} else {
		offset, next = r.offset(f.loca+glyph*4), r.offset(f.loca+glyph*4+4)
	}
	if offset == next {
		return nil, false
	}
	p := f.glyf + offset
	r.check(p, 10)
	contours := r.i16(p)
	p += 10
	switch {
	case contours > 0:
		return g.simple(r, p, contours), true
	case contours == 0:
		return nil, true
	}
	if depth >= fontMaxComponentDepth {
		throw("The components of a glyph are nested too deeply.")
	}
	return g.composite(r, p, depth), true
}

func (g *glyfReader) simple(r fontReader, p, contours int) []glyfPoint {
	ends := p
	p += contours * 2
	count := r.u16(p-2) + 1
	p += 2 + r.u16(p) // instructions
	g.grow(count)

	flags := make([]byte, 0, count)
	for len(flags) < count {
		flag := byte(r.u8(p))
		p++
		flags = append(flags, flag)
		if flag&8 != 0 {
			repeat := r.u8(p)
			p++
			if repeat > count-len(flags) {
				throw("Bad flags.")
			}
			for range repeat {
				flags = append(flags, flag)
			}
		}
	}

	points := make([]glyfPoint, count)
	for i := range contours {
		if end := r.u16(ends + i*2); end < count {
			points[end].last = true
		}
	}
	// Coordinates are relative to the previous point.
	coordinate := func(flag byte, previous int, short, same byte) int {
		if flag&short != 0 {
			v := r.u8(p)
			p++
			if flag&same == 0 {
				v = -v
			}
			return previous + v
		}
		if flag&same != 0 {
			return previous
		}
		p += 2
		return previous + r.i16(p-2)
	}
	x := 0
	for i, flag := range flags {
		x = coordinate(flag, x, 2, 16)
		points[i].x = float64(x)
		points[i].onCurve = flag&1 != 0
	}
	y := 0
	for i, flag := range flags {
		y = coordinate(flag, y, 4, 32)
		points[i].y = float64(y)
	}
	return points
}

type glyfTransform struct{ xScale, scale01, scale10, yScale, dx, dy float64 }

func (t *glyfTransform) apply(p glyfPoint) glyfPoint {
	p.x, p.y = float64(t.xScale*p.x)+float64(t.scale01*p.y)+t.dx,
		float64(t.scale10*p.x)+float64(t.yScale*p.y)+t.dy
	return p
}

func (g *glyfReader) composite(r fontReader, p, depth int) []glyfPoint {
	var points []glyfPoint
	f2dot14 := func() float64 {
		p += 2
		return float64(r.i16(p-2)) / 16384
	}
	for more := true; more; {
		g.nComponents++
		if g.nComponents > fontMaxGlyphComponents {
			throw("The outline of a glyph is too complex.")
		}
		flags := r.u16(p)
		glyph := r.u16(p + 2)
		p += 4
		more = flags&32 != 0
		t := glyfTransform{xScale: 1, yScale: 1}

		// The arguments are offsets, or the points to match.
		var match [2]int
		isOffset := flags&2 != 0
		switch {
		case flags&1 != 0 && isOffset:
			t.dx, t.dy = float64(r.i16(p)), float64(r.i16(p+2))
			p += 4
		case flags&1 != 0:
			match = [2]int{r.u16(p), r.u16(p + 2)}
			p += 4
		case isOffset:
			t.dx, t.dy = float64(int8(r.u8(p))), float64(int8(r.u8(p+1)))
			p += 2
		default:
			match = [2]int{r.u8(p), r.u8(p + 1)}
			p += 2
		}
		switch {
		case flags&8 != 0:
			t.xScale = f2dot14()
			t.yScale = t.xScale
		case flags&64 != 0:
			t.xScale = f2dot14()
			t.yScale = f2dot14()
		case flags&128 != 0:
			t.xScale = f2dot14()
			t.scale01 = f2dot14()
			t.scale10 = f2dot14()
			t.yScale = f2dot14()
		}

		component, ok := g.points(glyph, depth+1)
		if !ok {
			continue
		}
		if !isOffset {
			if match[0] >= len(points) || match[1] >= len(component) {
				throw("Matched points out of range in glyph %d", glyph)
			}
			first := points[match[0]]
			second := t.apply(component[match[1]])
			t.dx = first.x - second.x
			t.dy = first.y - second.y
		}
		g.grow(len(component))
		for _, point := range component {
			points = append(points, t.apply(point))
		}
	}
	return points
}

// glyfPath converts the points of a TrueType outline to a path.
func glyfPath(points []glyfPoint, o *glyphOutline) {
	o.ops = make([]byte, 0, len(points)+4)
	o.coords = make([]float64, 0, len(points)*3)
	for start := 0; start < len(points); {
		end := start
		for end < len(points) && !points[end].last {
			end++
		}
		if end == len(points) {
			throw("There are still points left in the current contour.")
		}
		contour := points[start : end+1]
		start = end + 1

		curr := contour[len(contour)-1]
		next := contour[0]
		switch {
		case curr.onCurve:
			o.add('M', curr.x, curr.y)
		case next.onCurve:
			o.add('M', next.x, next.y)
		default:
			// If both first and last points are off-curve, start at their middle.
			o.add('M', (curr.x+next.x)*0.5, (curr.y+next.y)*0.5)
		}
		for i := range contour {
			curr = next
			next = contour[(i+1)%len(contour)]
			if curr.onCurve {
				o.add('L', curr.x, curr.y)
				continue
			}
			x, y := next.x, next.y
			if !next.onCurve {
				x, y = (curr.x+next.x)*0.5, (curr.y+next.y)*0.5
			}
			o.add('Q', curr.x, curr.y, x, y)
		}
		o.add('Z')
	}
}
