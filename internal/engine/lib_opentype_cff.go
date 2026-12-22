// SPDX-License-Identifier: MIT
// Derived from the npm package @shuding/opentype.js 1.4.0-beta.0 (MIT,
// Copyright (c) 2020 Frederik De Bleser).

package engine

import (
	"math"
	"strings"
)

const (
	cffMaxStack     = 1024
	cffMaxSubrDepth = 64
	cffMaxSteps     = 1 << 20
)

// cffFont is a CFF table, which has outlines in the PostScript format.
// https://www.microsoft.com/typography/OTSPEC/cff.htm
type cffFont struct {
	charStrings cffIndex
	gsubrs      cffIndex
	subrs       []cffIndex // of each font dict
	fdSelect    []byte     // the font dict of each glyph, nil without CIDs
}

// cffIndex is an INDEX: a list of objects.
type cffIndex struct {
	data       fontReader
	offsets    int // where the offsets start
	offsetSize int
	objects    int // what the offsets are relative to
	count      int
	end        int
}

func parseCFFIndex(r fontReader, start int) cffIndex {
	x := cffIndex{data: r, count: r.u16(start), end: start + 2}
	if x.count == 0 {
		return x
	}
	x.offsetSize = r.u8(start + 2)
	if x.offsetSize < 1 || x.offsetSize > 4 {
		throw("Invalid offset size in a CFF index")
	}
	x.offsets = start + 3
	r.check(x.offsets, (x.count+1)*x.offsetSize)
	x.objects = start + (x.count+1)*x.offsetSize + 2
	x.end = x.objects + x.offset(x.count)
	r.check(x.end, 0)
	return x
}

func (x *cffIndex) offset(i int) int {
	v := 0
	for j := range x.offsetSize {
		v = v<<8 | x.data.u8(x.offsets+i*x.offsetSize+j)
	}
	return v
}

// object returns the bytes of an object, and false if it's not in the index.
func (x *cffIndex) object(i int) ([]byte, bool) {
	if i < 0 || i >= x.count {
		return nil, false
	}
	start, end := x.objects+x.offset(i), x.objects+x.offset(i+1)
	if end <= start {
		return nil, true
	}
	x.data.check(start, end-start)
	return x.data[start:end], true
}

// bias is added to the numbers of subroutines, which use the negative half of
// the number space.
func (x *cffIndex) bias() float64 {
	switch {
	case x.count < 1240:
		return 107
	case x.count < 33900:
		return 1131
	}
	return 32768
}

func parseCFF(r fontReader, start, numGlyphs int) *cffFont {
	r.check(start, 4)
	names := parseCFFIndex(r, start+4)
	topDicts := parseCFFIndex(r, names.end)
	strs := parseCFFIndex(r, topDicts.end)
	font := &cffFont{gsubrs: parseCFFIndex(r, strs.end)}
	if topDicts.count != 1 {
		throw("CFF table has too many fonts in 'FontSet' - count of fonts NameIndex.length = %d", topDicts.count)
	}
	data, _ := topDicts.object(0)
	top := parseCFFDict(data)
	if top.offset(17) == 0 {
		throw("CFF table has no charstrings")
	}
	font.charStrings = parseCFFIndex(r, start+top.offset(17))

	// The registry and ordering, which are strings.
	ros := top[1230]
	hasString := func(i int) bool {
		return i < len(ros) && ros[i] >= 0 && int(ros[i])-391 < strs.count
	}
	if !hasString(0) || !hasString(1) {
		font.subrs = []cffIndex{parseCFFSubrs(r, start, top)}
		return font
	}

	fdArrayOffset, fdSelectOffset := top.offset(1236), top.offset(1237)
	if fdArrayOffset == 0 || fdSelectOffset == 0 {
		throw("Font is marked as a CID font, but FDArray and/or FDSelect information is missing")
	}
	fdArray := parseCFFIndex(r, start+fdArrayOffset)
	font.subrs = make([]cffIndex, fdArray.count)
	for i := range font.subrs {
		data, _ := fdArray.object(i)
		font.subrs[i] = parseCFFSubrs(r, start, parseCFFDict(data))
	}
	font.fdSelect = parseCFFFDSelect(r, start+fdSelectOffset, numGlyphs, fdArray.count)
	return font
}

// parseCFFSubrs returns the local subroutines of the private dict of a dict.
func parseCFFSubrs(r fontReader, start int, dict cffDict) cffIndex {
	private := dict[18]
	if len(private) < 2 || private[0] == 0 || private[1] == 0 {
		return cffIndex{}
	}
	size, offset := cffOffset(private[0]), start+cffOffset(private[1])
	r.check(offset, size)
	subrs := parseCFFDict(r[offset : offset+size]).offset(19)
	if subrs == 0 {
		return cffIndex{}
	}
	return parseCFFIndex(r, offset+subrs)
}

// cffDict has the operands of each operator. Two-byte operators are 1200 and up.
type cffDict map[int][]float64

func (d cffDict) offset(op int) int {
	if v := d[op]; len(v) > 0 {
		return cffOffset(v[0])
	}
	return 0
}

func cffOffset(v float64) int {
	if !(v >= 0 && v <= math.MaxInt32) {
		throw("Offset is outside the bounds of the font")
	}
	return int(v)
}

func parseCFFDict(data []byte) cffDict {
	dict := cffDict{}
	r := fontReader(data)
	var operands []float64
	for p := 0; p < len(r); {
		b := r.u8(p)
		p++
		switch {
		case b <= 21: // an operator
			if b == 12 {
				b = 1200 + r.u8(p)
				p++
			}
			dict[b] = operands
			operands = nil
		case b == 28:
			// opentype.js reads it as unsigned.
			operands = append(operands, float64(r.u16(p)))
			p += 2
		case b == 29:
			operands = append(operands, float64(int32(r.u32(p))))
			p += 4
		case b == 30:
			var s strings.Builder
		real:
			for {
				v := r.u8(p)
				p++
				for _, nibble := range [2]int{v >> 4, v & 15} {
					if nibble == 15 {
						break real
					}
					s.WriteString([15]string{"0", "1", "2", "3", "4", "5", "6", "7", "8", "9", ".", "E", "E-", "", "-"}[nibble])
				}
			}
			operands = append(operands, parseFloat(s.String()))
		case b >= 32 && b <= 246:
			operands = append(operands, float64(b-139))
		case b >= 247 && b <= 250:
			operands = append(operands, float64((b-247)*256+r.u8(p)+108))
			p++
		case b >= 251 && b <= 254:
			operands = append(operands, float64(-(b-251)*256-r.u8(p)-108))
			p++
		default:
			throw("Invalid b0 %d", b)
		}
	}
	return dict
}

func parseCFFFDSelect(r fontReader, start, numGlyphs, fdCount int) []byte {
	checkIndex := func(index int) {
		if index >= fdCount {
			throw("CFF table CID Font FDSelect has bad FD index value %d (FD count %d)", index, fdCount)
		}
	}
	format := r.u8(start)
	switch format {
	case 0:
		r.check(start+1, numGlyphs)
		for _, index := range r[start+1 : start+1+numGlyphs] {
			checkIndex(int(index))
		}
		return r[start+1 : start+1+numGlyphs]
	case 3:
		ranges := r.u16(start + 1)
		first := r.u16(start + 3)
		if first != 0 {
			throw("CFF Table CID Font FDSelect format 3 range has bad initial GID %d", first)
		}
		fdSelect := make([]byte, 0, numGlyphs)
		next := -1
		for i := range ranges {
			index := r.u8(start + 5 + i*3)
			next = r.u16(start + 6 + i*3)
			checkIndex(index)
			if next > numGlyphs {
				throw("CFF Table CID Font FDSelect format 3 range has bad GID %d", next)
			}
			for len(fdSelect) < next {
				fdSelect = append(fdSelect, byte(index))
			}
		}
		if next != numGlyphs || len(fdSelect) != numGlyphs {
			throw("CFF Table CID Font FDSelect format 3 range has bad final GID %d", next)
		}
		return fdSelect
	}
	throw("CFF Table CID Font FDSelect table has unsupported format %d", format)
	return nil
}

// outline runs the charstring of a glyph.
// https://www.microsoft.com/typography/OTSPEC/charstr2.htm
func (f *cffFont) outline(glyph int, o *glyphOutline) {
	c := cffCharString{font: f, out: o}
	fd := 0
	if f.fdSelect != nil {
		if glyph >= len(f.fdSelect) {
			throw("The font has no glyph %d.", glyph)
		}
		fd = int(f.fdSelect[glyph])
	}
	c.subrs = &f.subrs[fd]
	code, _ := f.charStrings.object(glyph)
	c.run(code, 0)
}

type cffCharString struct {
	font      *cffFont
	subrs     *cffIndex
	out       *glyphOutline
	stack     []float64
	buffer    [48]float64
	steps     int
	nStems    int
	haveWidth bool
	open      bool
	x, y      float64
}

// shift takes the first number, or NaN without one, like JavaScript.
func (c *cffCharString) shift() float64 {
	if len(c.stack) == 0 {
		return math.NaN()
	}
	v := c.stack[0]
	c.stack = c.stack[1:]
	return v
}

func (c *cffCharString) pop() float64 {
	if len(c.stack) == 0 {
		return math.NaN()
	}
	v := c.stack[len(c.stack)-1]
	c.stack = c.stack[:len(c.stack)-1]
	return v
}

func (c *cffCharString) push(v float64) {
	if len(c.stack) >= cffMaxStack {
		throw("The outline of a glyph is too complex.")
	}
	if len(c.stack) == 0 {
		c.stack = c.buffer[:0]
	}
	c.stack = append(c.stack, v)
}

// skipWidth drops the width of the glyph, which is before the arguments of the
// first operator.
func (c *cffCharString) skipWidth(args int) {
	if len(c.stack) > args && !c.haveWidth {
		c.shift()
		c.haveWidth = true
	}
}

func (c *cffCharString) stems() {
	// The number of arguments is even, so with an odd one there's a width.
	if len(c.stack)%2 != 0 && !c.haveWidth {
		c.shift()
	}
	c.nStems += len(c.stack) >> 1
	c.stack = c.stack[:0]
	c.haveWidth = true
}

func (c *cffCharString) closePath() {
	if c.open {
		c.out.add('Z')
		c.open = false
	}
}

func (c *cffCharString) newContour() {
	c.closePath()
	c.out.add('M', c.x, c.y)
	c.open = true
}

func (c *cffCharString) line() { c.out.add('L', c.x, c.y) }

func (c *cffCharString) call(subrs *cffIndex, depth int) {
	index := c.pop() + subrs.bias()
	if index != math.Trunc(index) || math.Abs(index) > 1<<20 { // or NaN
		return
	}
	if code, ok := subrs.object(int(index)); ok {
		c.run(code, depth+1)
	}
}

// curve draws a curve with control points and an end that are each relative to
// the point before.
func (c *cffCharString) curve(dx1, dy1, dx2, dy2, dx3, dy3 float64) {
	x1, y1 := c.x+dx1, c.y+dy1
	x2, y2 := x1+dx2, y1+dy2
	c.x, c.y = x2+dx3, y2+dy3
	c.out.add('C', x1, y1, x2, y2, c.x, c.y)
}

// last takes the last argument if there's only one left.
func (c *cffCharString) last() float64 {
	if len(c.stack) == 1 {
		return c.shift()
	}
	return 0
}

func (c *cffCharString) run(code []byte, depth int) {
	if depth > cffMaxSubrDepth {
		throw("The subroutines of a glyph are nested too deeply.")
	}
	at := func(i int) int {
		if i < len(code) {
			return int(code[i])
		}
		return 0
	}
	// byteOperand is the second byte of an operand. Without it, it's NaN.
	byteOperand := func(i int) float64 {
		if i < len(code) {
			return float64(code[i])
		}
		return math.NaN()
	}
	for i := 0; i < len(code); {
		c.steps++
		if c.steps > cffMaxSteps {
			throw("The outline of a glyph is too complex.")
		}
		v := int(code[i])
		i++
		switch v {
		case 1, 3, 18, 23: // hstem, vstem, hstemhm, vstemhm
			c.stems()
		case 4: // vmoveto
			c.skipWidth(1)
			c.y += c.pop()
			c.newContour()
		case 5: // rlineto
			for len(c.stack) > 0 {
				c.x += c.shift()
				c.y += c.shift()
				c.line()
			}
		case 6, 7: // hlineto, vlineto
			for horizontal := v == 6; len(c.stack) > 0; horizontal = !horizontal {
				if horizontal {
					c.x += c.shift()
				} else {
					c.y += c.shift()
				}
				c.line()
			}
		case 8: // rrcurveto
			for len(c.stack) > 0 {
				c.curve(c.shift(), c.shift(), c.shift(), c.shift(), c.shift(), c.shift())
			}
		case 10: // callsubr
			c.call(c.subrs, depth)
		case 11: // return
			return
		case 12: // flex operators
			v = at(i)
			i++
			c.flex(v)
		case 14: // endchar
			c.skipWidth(0)
			c.closePath()
		case 19, 20: // hintmask, cntrmask
			c.stems()
			i += (c.nStems + 7) >> 3
		case 21: // rmoveto
			c.skipWidth(2)
			c.y += c.pop()
			c.x += c.pop()
			c.newContour()
		case 22: // hmoveto
			c.skipWidth(1)
			c.x += c.pop()
			c.newContour()
		case 24: // rcurveline
			for len(c.stack) > 2 {
				c.curve(c.shift(), c.shift(), c.shift(), c.shift(), c.shift(), c.shift())
			}
			c.x += c.shift()
			c.y += c.shift()
			c.line()
		case 25: // rlinecurve
			for len(c.stack) > 6 {
				c.x += c.shift()
				c.y += c.shift()
				c.line()
			}
			c.curve(c.shift(), c.shift(), c.shift(), c.shift(), c.shift(), c.shift())
		case 26: // vvcurveto
			if len(c.stack)%2 != 0 {
				c.x += c.shift()
			}
			for len(c.stack) > 0 {
				c.curve(0, c.shift(), c.shift(), c.shift(), 0, c.shift())
			}
		case 27: // hhcurveto
			if len(c.stack)%2 != 0 {
				c.y += c.shift()
			}
			for len(c.stack) > 0 {
				c.curve(c.shift(), 0, c.shift(), c.shift(), c.shift(), 0)
			}
		case 28: // shortint
			c.push(float64(int16(at(i)<<8 | at(i+1))))
			i += 2
		case 29: // callgsubr
			c.call(&c.font.gsubrs, depth)
		case 30, 31: // vhcurveto, hvcurveto
			for horizontal := v == 31; len(c.stack) > 0; horizontal = !horizontal {
				d1, dx2, dy2, d3 := c.shift(), c.shift(), c.shift(), c.shift()
				if horizontal {
					c.curve(d1, 0, dx2, dy2, c.last(), d3)
				} else {
					c.curve(0, d1, dx2, dy2, d3, c.last())
				}
			}
		default:
			switch {
			case v < 32: // unknown
			case v < 247:
				c.push(float64(v - 139))
			case v < 251:
				c.push(float64((v-247)*256+108) + byteOperand(i))
				i++
			case v < 255:
				c.push(float64(-(v-251)*256-108) - byteOperand(i))
				i++
			default:
				n := uint32(at(i))<<24 | uint32(at(i+1))<<16 | uint32(at(i+2))<<8 | uint32(at(i+3))
				c.push(float64(int32(n)) / 65536)
				i += 4
			}
		}
	}
}

// flex draws two curves.
func (c *cffCharString) flex(op int) {
	x, y := c.x, c.y
	var x1, y1, x2, y2, x3, y3, x4, y4, x5, y5 float64
	switch op {
	case 35: // flex
		// dx1 dy1 dx2 dy2 dx3 dy3 dx4 dy4 dx5 dy5 dx6 dy6 fd
		x1, y1 = x+c.shift(), y+c.shift()
		x2, y2 = x1+c.shift(), y1+c.shift()
		x3, y3 = x2+c.shift(), y2+c.shift()
		x4, y4 = x3+c.shift(), y3+c.shift()
		x5, y5 = x4+c.shift(), y4+c.shift()
		x, y = x5+c.shift(), y5+c.shift()
		c.shift() // flex depth
	case 34: // hflex
		// dx1 dx2 dy2 dx3 dx4 dx5 dx6
		x1, y1 = x+c.shift(), y
		x2, y2 = x1+c.shift(), y1+c.shift()
		x3, y3 = x2+c.shift(), y2
		x4, y4 = x3+c.shift(), y2
		x5, y5 = x4+c.shift(), y
		x = x5 + c.shift()
	case 36: // hflex1
		// dx1 dy1 dx2 dy2 dx3 dx4 dx5 dy5 dx6
		x1, y1 = x+c.shift(), y+c.shift()
		x2, y2 = x1+c.shift(), y1+c.shift()
		x3, y3 = x2+c.shift(), y2
		x4, y4 = x3+c.shift(), y2
		x5, y5 = x4+c.shift(), y4+c.shift()
		x = x5 + c.shift()
	case 37: // flex1
		// dx1 dy1 dx2 dy2 dx3 dy3 dx4 dy4 dx5 dy5 d6
		x1, y1 = x+c.shift(), y+c.shift()
		x2, y2 = x1+c.shift(), y1+c.shift()
		x3, y3 = x2+c.shift(), y2+c.shift()
		x4, y4 = x3+c.shift(), y3+c.shift()
		x5, y5 = x4+c.shift(), y4+c.shift()
		if math.Abs(x5-x) > math.Abs(y5-y) {
			x = x5 + c.shift()
		} else {
			y = y5 + c.shift()
		}
	default:
		c.stack = c.stack[:0]
		return
	}
	c.x, c.y = x, y
	c.out.add('C', x1, y1, x2, y2, x3, y3)
	c.out.add('C', x4, y4, x5, y5, x, y)
}
