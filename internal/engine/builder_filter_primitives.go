// SPDX-License-Identifier: MPL-2.0
// Derived from Satori's src/builder/backdrop-filter.ts.

package engine

import (
	"cmp"
	"math"
	"slices"
	"strings"
	"sync"
)

// The SVG filter primitives of filter functions.

// filterArea is a rectangle in the image's coordinates.
type filterArea struct{ x, y, width, height float64 }

type transformedBoxResult struct{ x, y, width, height, a, b, c, d float64 }

// transformedBox returns the bounding box of a box transformed by an SVG
// `matrix(…)`, if any, with the matrix's linear part.
func transformedBox(box filterArea, matrix string) transformedBoxResult {
	m, ok := shapesMatrixNumbers(matrix)
	if !ok {
		m = matrix2d{1, 0, 0, 1, 0, 0}
	}
	p0 := applyMatrix(m, point{box.x, box.y})
	p1 := applyMatrix(m, point{box.x + box.width, box.y})
	p2 := applyMatrix(m, point{box.x, box.y + box.height})
	p3 := applyMatrix(m, point{box.x + box.width, box.y + box.height})
	x := min(p0[0], p1[0], p2[0], p3[0])
	y := min(p0[1], p1[1], p2[1], p3[1])
	return transformedBoxResult{
		x:      x,
		y:      y,
		width:  max(p0[0], p1[0], p2[0], p3[0]) - x,
		height: max(p0[1], p1[1], p2[1], p3[1]) - y,
		a:      m[0], b: m[1], c: m[2], d: m[3],
	}
}

// filterPlacement is where a filter runs: its region, and the box of the
// element it's on, which Satori filter functions that draw images (gradients,
// screens) need, since those are drawn in the image's coordinates rather than
// tiled from pixels.
type filterPlacement struct{ region, box filterArea }

// filterBuilder adds up the primitives of a filter function.
type filterBuilder struct {
	strings.Builder
	input, result string
	region, box   filterArea
}

// name is the name of an intermediate result.
func (b *filterBuilder) name(suffix string) string { return b.result + "-" + suffix }

func (b *filterBuilder) add(typ string, attrs *Obj) { b.WriteString(xmlString(typ, attrs, "")) }

// composite adds an feComposite with an operator other than arithmetic.
func (b *filterBuilder) composite(in, in2, operator, result string) {
	b.add("feComposite", obj("in", in, "in2", in2, "operator", operator, "result", result))
}

// arithmetic adds an feComposite with some of k1 to k4, as names and values.
func (b *filterBuilder) arithmetic(in, in2, result string, k ...any) {
	b.add("feComposite", obj("in", in, "in2", in2, "operator", "arithmetic").Assign(obj(k...), obj("result", result)))
}

func (b *filterBuilder) matrix(in, values, result string) {
	b.add("feColorMatrix", obj("in", in, "type", "matrix", "values", values, "result", result))
}

func (b *filterBuilder) flood(color, result string) {
	b.add("feFlood", obj("flood-color", color, "result", result))
}

func (b *filterBuilder) offset(in string, dx, dy float64, result string) {
	b.add("feOffset", obj("in", in, "dx", dx, "dy", dy, "result", result))
}

func (b *filterBuilder) blur(in string, deviation any, result string) {
	b.add("feGaussianBlur", obj("in", in, "stdDeviation", deviation, "result", result))
}

func (b *filterBuilder) blend(in, in2, mode, result string) {
	b.add("feBlend", obj("in", in, "in2", in2, "mode", mode, "result", result))
}

func (b *filterBuilder) displace(in, in2 string, scale float64, result string) {
	b.add("feDisplacementMap", obj(
		"in", in, "in2", in2, "scale", scale,
		"xChannelSelector", "R", "yChannelSelector", "G", "result", result,
	))
}

// transfer adds an feComponentTransfer with tables for red, green and blue.
func (b *filterBuilder) transfer(in, result, typ string, tables ...string) {
	var functions strings.Builder
	for i, channel := range []string{"feFuncR", "feFuncG", "feFuncB"} {
		functions.WriteString(xmlString(channel, obj("type", typ, "tableValues", tables[min(i, len(tables)-1)]), ""))
	}
	b.WriteString(xmlString("feComponentTransfer", obj("in", in, "result", result), functions.String()))
}

// copy adds a primitive that changes nothing.
func (b *filterBuilder) copy() { b.add("feOffset", obj("in", b.input, "result", b.result)) }

const (
	filterStraightColors = "1 0 0 0 0 0 1 0 0 0 0 0 1 0 0 0 0 0 0 1"
	filterAlphaOnly      = "0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 1 0"
)

// buildFilterPrimitive returns the SVG filter primitives of a filter function.
// The shadow of `drop-shadow()` is cast by the input, or by the part of it
// inside the source graphic with clipToSource, for backdrops.
func buildFilterPrimitive(filter *cssFilter, input, result string, clipToSource bool, placement *filterPlacement) string {
	b := &filterBuilder{input: input, result: result}
	if placement != nil {
		b.region, b.box = placement.region, placement.box
	}
	amount := filter.value
	linear := func(channels string, attributes ...any) {
		var functions strings.Builder
		for _, channel := range channels {
			functions.WriteString(xmlString("feFunc"+string(channel), obj("type", "linear").Assign(obj(attributes...)), ""))
		}
		b.WriteString(xmlString("feComponentTransfer", obj("in", input, "result", result), functions.String()))
	}
	colorMatrix := func(typ string, value float64) {
		b.add("feColorMatrix", obj("in", input, "type", typ, "values", value, "result", result))
	}
	switch filter.typ {
	case "blur":
		var deviation any = filter.value
		if filter.y != nil {
			deviation = shapesCat(filter.value, " ", *filter.y)
		}
		b.blur(input, deviation, result)
	case "hue-rotate":
		colorMatrix("hueRotate", amount)
	case "saturate":
		colorMatrix("saturate", amount)
	case "grayscale":
		colorMatrix("saturate", 1-amount)
	case "sepia":
		inverse := 1 - amount
		b.matrix(input, filterJoin(
			inverse+float64(0.393*amount), 0.769*amount, 0.189*amount, 0, 0,
			0.349*amount, inverse+float64(0.686*amount), 0.168*amount, 0, 0,
			0.272*amount, 0.534*amount, inverse+float64(0.131*amount), 0, 0,
			0, 0, 0, 1, 0,
		), result)
	case "drop-shadow":
		// Built from primitives instead of `feDropShadow`, which resvg draws
		// with the wrong color when `color-interpolation-filters` is `sRGB`.
		shadowInput := input
		if clipToSource {
			shadowInput = b.name("input")
			b.composite(input, "SourceAlpha", "in", shadowInput)
		}
		b.flood(filter.color, b.name("flood"))
		b.composite(b.name("flood"), shadowInput, "in", b.name("shape"))
		b.blur(b.name("shape"), filter.blurRadius, b.name("blur"))
		b.offset(b.name("blur"), filter.offsetX, filter.offsetY, b.name("shadow"))
		b.WriteString(xmlString("feMerge", obj("result", result),
			xmlString("feMergeNode", obj("in", b.name("shadow")), "")+
				xmlString("feMergeNode", obj("in", shadowInput), "")))
	case "brightness":
		linear("RGB", "slope", amount)
	case "contrast":
		linear("RGB", "slope", amount, "intercept", 0.5-float64(0.5*amount))
	case "invert":
		linear("RGB", "slope", 1-float64(2*amount), "intercept", amount)
	case "opacity":
		linear("A", "slope", amount)
	default:
		b.satori(filter)
	}
	return b.String()
}

// filterJoin is numbers.join(' ').
func filterJoin(values ...float64) string {
	var b strings.Builder
	for i, v := range values {
		if i > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(numStr(v))
	}
	return b.String()
}

var filterLuminance = [3]float64{0.2126, 0.7152, 0.0722}

// filterLuminanceTimes is the luminance's weights times a number.
func filterLuminanceTimes(n float64) [3]float64 {
	return [3]float64{filterLuminance[0] * n, filterLuminance[1] * n, filterLuminance[2] * n}
}

// filterGrayMatrix is a color matrix that writes one weighted sum of R, G and B,
// plus an offset, into all three color channels, keeping alpha.
func filterGrayMatrix(weights [3]float64, offset float64) string {
	row := filterJoin(weights[0], weights[1], weights[2], 0, offset)
	return row + " " + row + " " + row + " 0 0 0 1 0"
}

// filterOpaqueMatrix is a color matrix that writes a gain of red plus an
// offset into the color channels, and is opaque.
func filterOpaqueMatrix(row string) string {
	return row + " " + row + " " + row + " 0 0 0 0 1"
}

// satori adds the primitives of a Satori filter function (`--satori-*`), or none
// for others.
func (b *filterBuilder) satori(filter *cssFilter) {
	n, input, result := b.name, b.input, b.result
	radians := (filter.angle * shapesPi) / 180

	switch filter.typ {
	case "noise":
		// Monochrome grain of about `size`, overlaid on the element where it's
		// painted, then mixed in by amount. It averages two layers of fractal
		// noise a golden ratio apart in frequency, so neither's lattice shows as
		// worm-like runs, then subtracts its blur: noise this fine has detail past
		// what pixels hold, which folds back as blotches a few grains wide. The
		// blur is at least 2px, below which renderers blur differently or not at
		// all. Every step is opaque grey (the inverted blur is made opaque again,
		// undoing what it blurs in at the region's edges), so the difference is a
		// sum with positive weights whose alpha stays 1, scaled to a spread of
		// about a quarter. Frequencies aren't simple fractions of a pixel, which
		// would put every pixel on the lattice, where noise is zero.
		gray := func(gain, offset string) string {
			return filterOpaqueMatrix(gain + " 0 0 0 " + offset)
		}
		const gain = 3.25
		layer := func(scale, seed float64, name string) {
			b.add("feTurbulence", obj(
				"type", "fractalNoise",
				"baseFrequency", shapesRound(float64(0.913*scale)/filter.size, 4),
				"numOctaves", 2.0,
				"seed", seed,
				"result", n(name+"-noise"),
			))
			b.matrix(n(name+"-noise"), gray("1", "0"), n(name))
		}
		ratio := 1.272
		layer(1/ratio, filter.seed, "coarse")
		layer(ratio, filter.seed+1000, "fine")
		b.arithmetic(n("coarse"), n("fine"), n("gray"), "k2", 0.5, "k3", 0.5)
		b.blur(n("gray"), shapesRound(max(2, filter.size), 3), n("blur"))
		b.matrix(n("blur"), gray("-1", "1"), n("low"))
		b.arithmetic(n("gray"), n("low"), n("grain"), "k2", gain, "k3", gain, "k4", 0.5-gain)
		b.blend(n("grain"), input, "overlay", n("blend"))
		b.composite(n("blend"), input, "in", n("clip"))
		b.arithmetic(n("clip"), input, result, "k2", filter.amount, "k3", shapesRound(1-filter.amount, 4))

	case "motion-blur":
		b.motionBlur(filter.length, radians)

	case "gradient-map":
		// Lightness, then each channel looked up in the gradient's colors.
		tables := make([]string, 3)
		for channel := range tables {
			table := make([]float64, len(filter.colors))
			for i, color := range filter.colors {
				table[i] = shapesRound(color[channel]/255, 4)
			}
			tables[channel] = filterJoin(table...)
		}
		b.matrix(input, filterGrayMatrix(filterLuminance, 0), n("gray"))
		b.transfer(n("gray"), result, "table", tables...)

	case "halftone":
		b.halftone(filter)

	case "chromatic-aberration":
		// Red shifted one way and blue the other, green in place, added back
		// together: the color fringes of a lens.
		dx := shapesRound(math.Cos(radians)*filter.spread, 3)
		dy := shapesRound(math.Sin(radians)*filter.spread, 3)
		b.matrix(input, "1 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 1 0", n("r"))
		b.offset(n("r"), -dx, -dy, n("rs"))
		b.matrix(input, "0 0 0 0 0 0 1 0 0 0 0 0 0 0 0 0 0 0 1 0", n("g"))
		b.matrix(input, "0 0 0 0 0 0 0 0 0 0 0 0 1 0 0 0 0 0 1 0", n("b"))
		b.offset(n("b"), dx, dy, n("bs"))
		b.arithmetic(n("rs"), n("g"), n("rg"), "k2", 1.0, "k3", 1.0)
		b.arithmetic(n("rg"), n("bs"), result, "k2", 1.0, "k3", 1.0)

	case "erode", "dilate":
		b.morphology(filter.typ, filter.radius)

	case "posterize":
		if filter.levels != nil {
			b.transfer(input, result, "discrete", filterSteps(*filter.levels))
		}

	case "threshold":
		// Lightness pushed to black or white around the level by a steep slope.
		const slope = 255
		b.matrix(input, filterGrayMatrix(filterLuminanceTimes(slope), shapesRound(-filter.level*slope, 3)), result)

	case "misregister":
		// The element's shape flooded with the plate's color, offset, then the
		// element multiplied over it, like two inks.
		b.flood(filter.color, n("flood"))
		b.composite(n("flood"), input, "in", n("plate"))
		b.offset(n("plate"),
			shapesRound(math.Cos(radians)*filter.offset, 3),
			shapesRound(math.Sin(radians)*filter.offset, 3),
			n("shifted"))
		b.blend(input, n("shifted"), "multiply", result)

	case "roughen":
		// Noise about the size of `scale` moves each pixel by about `amount`, so
		// edges fray while flat areas stay flat. Fractal noise is centered on 0.5,
		// so the shape doesn't move as a whole, and rarely goes past a quarter from
		// it, so the map is scaled by 4.
		b.add("feTurbulence", obj(
			"type", "fractalNoise",
			"baseFrequency", shapesRound(1/filter.scale, 4),
			"numOctaves", 2.0,
			"seed", filter.seed,
			"result", n("turbulence"),
		))
		b.displace(input, n("turbulence"), shapesRound(filter.amount*4, 3), result)

	case "pixelate":
		b.pixelate(filterOddPixels(filter.size), filterOddPixels(filter.height), result)

	case "palette":
		b.palette(filter.colors, filter.dither)

	case "lens":
		b.lens(filter.depth, filter.edge)

	case "scanlines":
		// A line profile like a CRT's beam: bright in the middle of each line,
		// darkest between lines, as a smooth repeating gradient (so it scales
		// smoothly in browsers), multiplied onto the element.
		stops := filterGrayStops(12, func(t float64) float64 {
			return 1 - float64(filter.strength*(1-math.Cos(2*shapesPi*t)))/2
		})
		b.image(shapesCat(
			`<linearGradient id="s" gradientUnits="userSpaceOnUse" spreadMethod="repeat" x1="0" y1="`, shapesRound(-filter.period/2, 3),
			`" x2="0" y2="`, shapesRound(filter.period/2, 3), `">`, stops, `</linearGradient>`,
			b.regionRect("url(#s)", ""),
		), n("lines"))
		b.arithmetic(input, n("lines"), result, "k1", 1.0)

	case "glow":
		// The element blurred, or its shape blurred in the color, added onto it:
		// light spreading from bright parts, like phosphor or neon. Dark parts add
		// no light.
		if shapesUnset(filter.radius) || shapesUnset(filter.amount) {
			b.copy()
			return
		}
		b.blur(input, filter.radius, n("blur"))
		// The light is the blur weighted by its brightness, so dark parts neither
		// glow nor cast dark halos.
		b.matrix(n("blur"), "1 0 0 0 0 0 1 0 0 0 0 0 1 0 0 "+filterJoin(filterLuminance[:]...)+" 0 0", n("bright"))
		b.composite(n("bright"), n("blur"), "in", n("light"))
		light := n("light")
		if filter.color != "" {
			b.flood(filter.color, n("color"))
			b.composite(n("color"), light, "in", n("tinted"))
			light = n("tinted")
		}
		b.arithmetic(input, light, result, "k2", 1.0, "k3", filter.amount)

	case "dither":
		b.dither(filter)

	case "ascii":
		b.ascii(filter)

	case "vignette":
		// A radial gradient from clear in the middle to the color at the corners
		// of the element's box, multiplied onto the element.
		color := escapeXML(filter.color)
		b.image(shapesCat(
			`<radialGradient id="v" cx="50%" cy="50%" r="71%"><stop offset="0.35" stop-color="`, color,
			`" stop-opacity="0"/><stop offset="1" stop-color="`, color, `" stop-opacity="`, filter.amount, `"/></radialGradient>`,
			b.regionRect("#fff", ""),
			filterRect(b.box, "url(#v)", ""),
		), n("shade"))
		b.blend(input, n("shade"), "multiply", n("blend"))
		b.composite(n("blend"), input, "in", result)

	case "glitch":
		// Noise that only changes from top to bottom, cut into steps, shifts rows
		// sideways: most steps stay put, some jump by up to `amount`.
		random := filterRandom(filter.seed)
		offsets := make([]float64, 24)
		for i := range offsets {
			offsets[i] = 0.5
			if !(random() < 0.55) {
				offsets[i] = shapesRound(random(), 3)
			}
		}
		b.add("feTurbulence", obj(
			"type", "fractalNoise",
			"baseFrequency", shapesCat("0 ", shapesRound(1/(filter.band*4), 5)),
			"numOctaves", 2.0,
			"seed", filter.seed,
			"result", n("noise"),
		))
		b.WriteString(xmlString("feComponentTransfer", obj("in", n("noise"), "result", n("rows")),
			xmlString("feFuncR", obj("type", "discrete", "tableValues", filterJoin(offsets...)), "")+
				xmlString("feFuncG", obj("type", "discrete", "tableValues", "0.5"), "")))
		b.displace(input, n("rows"), shapesRound(filter.amount*2, 3), result)

	case "progressive-blur":
		b.progressiveBlur(filter.radius, radians)
	}
}

// filterSteps are the values of a channel reduced to a number of levels.
func filterSteps(levels float64) string {
	steps := make([]float64, 0, filterMaxPosterizeLevels)
	for i := 0.0; i < min(levels, filterMaxPosterizeLevels); i++ {
		steps = append(steps, shapesRound(i/(levels-1), 4))
	}
	return filterJoin(steps...)
}

// filterGrayStops are the stops of a gradient between greys of a level from 0
// to 1.
func filterGrayStops(steps int, level func(t float64) float64) string {
	var stops strings.Builder
	for i := range steps + 1 {
		t := float64(i) / float64(steps)
		gray := numStr(jsRound(level(t) * 255))
		stops.WriteString(shapesCat(`<stop offset="`, shapesRound(t, 3), `" stop-color="rgb(`, gray, ",", gray, ",", gray, `)"/>`))
	}
	return stops.String()
}

// motionBlur adds the average of copies stepped along the line (in user units,
// so it doesn't change with resolution like a convolution kernel would),
// smoothed by a blur across the gaps between the steps. Copies are averaged in
// pairs, level by level, so 8-bit rounding doesn't build up as it would in a
// running average.
func (b *filterBuilder) motionBlur(length, radians float64) {
	if shapesUnset(length) {
		b.copy()
		return
	}
	steps := min(32, math.Pow(2, max(1, math.Ceil(math.Log2(length/1.5)))))
	dx := math.Cos(radians)
	dy := math.Sin(radians)
	var level []string
	for i := 0.0; i < steps; i++ {
		t := (i/(steps-1) - 0.5) * length
		name := b.name("o" + numStr(i))
		b.offset(b.input, shapesRound(dx*t, 3), shapesRound(dy*t, 3), name)
		level = append(level, name)
	}
	for depth := 0; len(level) > 1; depth++ {
		var next []string
		for i := 0; i+1 < len(level); i += 2 {
			name := b.name(shapesCat("m", depth, "-", i/2))
			b.arithmetic(level[i], level[i+1], name, "k2", 0.5, "k3", 0.5)
			next = append(next, name)
		}
		level = next
	}
	gap := (length / (steps - 1)) * 0.6
	b.blur(level[0], shapesCat(shapesRound(math.Abs(dx)*gap, 3), " ", shapesRound(math.Abs(dy)*gap, 3)), b.result)
}

// halftone adds a screen field drawn over the region, highest at the middle of
// each dot (or line), and ink wherever the element's darkness plus the field
// exceeds one. The darkness is first remapped so the share of ink equals it, as
// on a calibrated press.
func (b *filterBuilder) halftone(filter *cssFilter) {
	n := b.name
	// About a pixel of soft edge: the field's slope is about 2.2 / cell for dots
	// and 3.1 / cell for lines.
	line := filter.shape == "line"
	sharpness := shapesRound(max(2, filter.cell*ternary(line, 0.32, 0.45)), 3)
	// The field starts at 1 / sharpness instead of 0, so solid black inks
	// everything and white nothing, and the tone carries the half edge that
	// centres each dot's soft edge on its exact outline.
	floor := 1 / sharpness
	base := filterDotTone()
	if line {
		base = filterLineTone()
	}
	tone := make([]float64, len(base))
	for i, value := range base {
		switch i {
		case 0:
			tone[i] = 0
		case len(base) - 1:
			tone[i] = 1
		default:
			tone[i] = shapesRound(min(1, float64((1-floor)*value)+0.5/sharpness), 3)
		}
	}
	b.onPaper(b.input, "#fff", n("paper"))
	b.matrix(n("paper"), filterGrayMatrix(filterLuminanceTimes(-1), 1), n("dark"))
	b.transfer(n("dark"), n("tone"), "table", filterJoin(tone...))
	b.image(b.halftoneScreen(filter.cell, filter.angle, line, floor), n("field"))
	b.arithmetic(n("tone"), n("field"), n("over"), "k2", sharpness, "k3", sharpness, "k4", -sharpness)
	b.matrix(n("over"), "0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 1 0 0 0 0", n("mask"))
	b.flood(filter.color, n("ink"))
	b.composite(n("ink"), n("mask"), "in", n("dots"))
	b.composite(n("dots"), b.input, "in", b.result)
}

// halftoneScreen returns a halftone screen over the region: a square grid of
// dots (or parallel lines) of the cell at the angle, from the image's top left,
// as a field that's highest at the middle of each dot.
//
// The field is the average of two cosines across the grid's two directions, each
// a repeating linear gradient: round dots in the light tones, joined in a
// checkerboard at 50%, round holes in the dark tones. Lines use one.
func (b *filterBuilder) halftoneScreen(cell, angle float64, line bool, floor float64) string {
	radians := (angle * shapesPi) / 180
	// Unit vectors along the grid and across it.
	ux := math.Cos(radians)
	uy := math.Sin(radians)
	stops := filterGrayStops(16, func(t float64) float64 {
		return floor + float64((1-floor)*(1+math.Cos(2*shapesPi*t)))/2
	})
	gradient := func(id string, dx, dy float64) string {
		return shapesCat(`<linearGradient id="`, id, `" gradientUnits="userSpaceOnUse" spreadMethod="repeat" x1="0" y1="0" x2="`,
			shapesRound(dx*cell, 3), `" y2="`, shapesRound(dy*cell, 3), `">`, stops, `</linearGradient>`)
	}
	// Lines run along the angle, so their field varies across it.
	if line {
		return gradient("a", -uy, ux) + b.regionRect("url(#a)", "")
	}
	return gradient("a", -uy, ux) + gradient("b", ux, uy) +
		b.regionRect("url(#a)", "") + b.regionRect("url(#b)", ` opacity="0.5"`)
}

var (
	filterDotTone  = sync.OnceValue(func() []float64 { return filterHalftoneTone(false) })
	filterLineTone = sync.OnceValue(func() []float64 { return filterHalftoneTone(true) })
)

// filterHalftoneTone returns a transfer table from darkness to the level that,
// added to the screen field, inks the same share of each cell: the field's
// distribution, sampled over one cell and inverted.
func filterHalftoneTone(line bool) []float64 {
	const samples = 96
	var values []float64
	for i := range samples {
		u := math.Cos((2 * shapesPi * (float64(i) + 0.5)) / samples)
		if line {
			values = append(values, (1+u)/2)
			continue
		}
		for j := range samples {
			v := math.Cos((2 * shapesPi * (float64(j) + 0.5)) / samples)
			values = append(values, (2+u+v)/4)
		}
	}
	slices.Sort(values)
	const steps = 32
	tone := make([]float64, steps+1)
	for k := 1; k < steps; k++ {
		share := float64(k) / steps
		tone[k] = 1 - values[min(len(values)-1, int((1-share)*float64(len(values))))]
	}
	tone[steps] = 1
	return tone
}

// morphology adds a round brush rather than feMorphology's square one, which
// would square off round shapes and the joins of type: the disc is the union of
// rectangles with corners on its edge, each applied by feMorphology, so the
// result is the maximum (dilate) or minimum (erode) of theirs. Rectangles are at
// most about a pixel apart along the edge. The ones along the axes are half a
// pixel thick rather than flat, since a zero radius turns the primitive off.
func (b *filterBuilder) morphology(operator string, radius float64) {
	n := b.name
	add := func(rx, ry float64, result string) {
		var value any = shapesRound(rx, 3)
		if rx != ry {
			value = shapesCat(shapesRound(rx, 3), " ", shapesRound(ry, 3))
		}
		b.add("feMorphology", obj("in", b.input, "operator", operator, "radius", value, "result", result))
	}
	if !(radius > 0.75) {
		add(radius, radius, b.result)
		return
	}
	var rects []point
	start := math.Atan2(0.5, radius)
	arc := shapesPi/2 - float64(2*start)
	count := min(10, max(2, math.Ceil(radius*arc)+1))
	for i := 0.0; i < count; i++ {
		angle := start + float64((i/(count-1))*arc)
		switch i {
		case 0:
			rects = append(rects, point{radius, 0.5})
		case count - 1:
			rects = append(rects, point{0.5, radius})
		default:
			rects = append(rects, point{radius * math.Cos(angle), radius * math.Sin(angle)})
		}
	}
	// Lighten and darken take the exact maximum and minimum of opaque images, but
	// join alphas like `over`, which would build up through translucent areas. So
	// each rectangle's result is split into its premultiplied colors, laid over
	// opaque black, and its alpha as an opaque grey; each is combined on its own,
	// as feMorphology does per premultiplied channel, and the two are put back
	// together exactly: the colors less a black of the joined alpha's complement.
	mode := ternary(operator == "dilate", "lighten", "darken")
	b.flood("#000", n("black"))
	colors, alpha := n("colors0"), n("alpha0")
	for i, rect := range rects {
		index := numStr(float64(i))
		brush := n("brush" + index)
		add(rect[0], rect[1], brush)
		b.composite(brush, n("black"), "over", n("colors"+index))
		b.matrix(brush, "0 0 0 1 0 0 0 0 1 0 0 0 0 1 0 0 0 0 0 1", n("alpha"+index))
		if i > 0 {
			b.blend(colors, n("colors"+index), mode, n("colors-joined"+index))
			b.blend(alpha, n("alpha"+index), mode, n("alpha-joined"+index))
			colors, alpha = n("colors-joined"+index), n("alpha-joined"+index)
		}
	}
	b.matrix(alpha, "0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 -1 0 0 0 1", n("clear"))
	b.arithmetic(colors, n("clear"), b.result, "k2", 1.0, "k3", -1.0)
}

// dither adds an 8×8 Bayer matrix of thresholds, each a square of `cell`, tiled.
// Cells of 3px and more take the average of their area first, so each is all ink
// or none.
func (b *filterBuilder) dither(filter *cssFilter) {
	n := b.name
	cell := filterDitherCell(filter.cell)
	source := b.input
	if cell >= 3 {
		source = n("pixels")
		b.pixelate(cell, cell, source)
	}
	b.bayerField(cell, n("field"))
	if filter.levels != nil {
		// Each color channel is snapped to one of `levels` steps after the
		// threshold t moves it: floor(c · (levels − 1) + t), in bins of 1 / levels,
		// so colors between two steps become a pattern of both. Arithmetic
		// compositing works on premultiplied colors, so the colors are made opaque
		// first (feColorMatrix works on straight ones), and the element's alpha is
		// put back at the end.
		levels := *filter.levels
		b.matrix(source, filterStraightColors, n("straight"))
		b.arithmetic(n("straight"), n("field"), n("moved"),
			"k2", shapesRound((levels-1)/levels, 6), "k3", shapesRound(1/levels, 6))
		b.transfer(n("moved"), n("snapped"), "discrete", filterSteps(levels))
		b.composite(n("snapped"), source, "in", b.result)
		return
	}
	// Otherwise ink wherever the element is darker than the threshold there.
	// Transparent areas count as paper.
	b.onPaper(source, "#fff", n("paper"))
	b.matrix(n("paper"), filterGrayMatrix(filterLuminanceTimes(-filterToneScale), filterToneOffset), n("dark"))
	b.arithmetic(n("dark"), n("field"), n("over"), "k2", 1.0, "k3", 1.0, "k4", -1.0)
	b.matrix(n("over"), "0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 255 0 0 0 0", n("mask"))
	b.flood(filter.color, n("ink"))
	b.composite(n("ink"), n("mask"), "in", b.result)
}

func filterDitherCell(cell float64) float64 {
	if cell < 3 {
		return max(1, jsRound(cell))
	}
	return filterOddPixels(cell)
}

// ascii picks a character of the ramp by each cell's average darkness: one layer
// per character, its glyph tiled over the cells of its band. A ramp from dense
// to sparse is light on dark: brightness picks instead, and transparent areas
// count as black rather than paper.
func (b *filterBuilder) ascii(filter *cssFilter) {
	n := b.name
	width, height := asciiCell(filter.cell)
	chars := strings.Split(filter.ramp, "")
	inverted := len(chars) > 0 && filter.glyphs[chars[0]].ink > filter.glyphs[chars[len(chars)-1]].ink
	bands := filterASCIIBands(chars, filter.glyphs, inverted)
	b.pixelate(width, height, n("pixels"))
	b.onPaper(n("pixels"), ternary(inverted, "#000", "#fff"), n("paper"))
	weights := filterLuminanceTimes(-filterToneScale)
	b.matrix(n("paper"), shapesCat("0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 ", filterJoin(weights[:]...), " 0 ", filterToneOffset), n("dark"))

	color := escapeXML(filter.color)
	seen := map[string]bool{}
	var layers strings.Builder
	count := 0
	for _, char := range bands {
		path := filter.glyphs[char].path
		if seen[char] || path == "" {
			continue
		}
		seen[char] = true
		index := numStr(float64(count))
		count++
		table := make([]float64, len(bands))
		for i, c := range bands {
			if c == char {
				table[i] = 1
			}
		}
		b.WriteString(xmlString("feComponentTransfer", obj("in", n("dark"), "result", n("band"+index)),
			xmlString("feFuncA", obj("type", "discrete", "tableValues", filterJoin(table...)), "")))
		b.image(b.pattern("g", width, height,
			`<path d="`+escapeXML(path)+`" fill="`+color+`" shape-rendering="geometricPrecision"/>`), n("field"+index))
		b.composite(n("field"+index), n("band"+index), "in", n("layer"+index))
		layers.WriteString(xmlString("feMergeNode", obj("in", n("layer"+index)), ""))
	}
	if count == 0 {
		b.add("feFlood", obj("flood-opacity", 0.0, "result", b.result))
		return
	}
	if !filter.colored {
		b.WriteString(xmlString("feMerge", obj("result", b.result), layers.String()))
		return
	}
	// In color, the glyphs take the colors of their cells.
	b.WriteString(xmlString("feMerge", obj("result", n("glyphs")), layers.String()))
	b.composite(n("pixels"), n("glyphs"), "in", b.result)
}

// progressiveBlur adds blurs of growing radius, each mixed in along its stretch
// of a linear gradient across the element's box, so the blur grows smoothly.
// Beyond the box, the gradient's ends continue.
func (b *filterBuilder) progressiveBlur(radius, radians float64) {
	if shapesUnset(radius) {
		b.copy()
		return
	}
	const steps = 4
	n, box := b.name, b.box
	dx := math.Sin(radians) / 2
	dy := -math.Cos(radians) / 2
	current := b.input
	for i := 1.0; i <= steps; i++ {
		index := numStr(i)
		image := shapesCat(
			`<linearGradient id="p" gradientUnits="userSpaceOnUse" x1="`, shapesRound(box.x+float64((0.5-dx)*box.width), 3),
			`" y1="`, shapesRound(box.y+float64((0.5-dy)*box.height), 3),
			`" x2="`, shapesRound(box.x+float64((0.5+dx)*box.width), 3),
			`" y2="`, shapesRound(box.y+float64((0.5+dy)*box.height), 3),
			`"><stop offset="`, shapesRound((i-1)/steps, 3), `" stop-opacity="0"/><stop offset="`, shapesRound(i/steps, 3),
			`" stop-opacity="1"/></linearGradient>`,
			b.regionRect("url(#p)", ""),
		)
		next := n("mix" + index)
		if i == steps {
			next = b.result
		}
		b.blur(b.input, shapesRound((radius*i)/steps, 3), n("blur"+index))
		b.image(image, n("mask"+index))
		b.composite(n("blur"+index), n("mask"+index), "in", n("in"+index))
		b.composite(current, n("mask"+index), "out", n("out"+index))
		b.arithmetic(n("in"+index), n("out"+index), next, "k2", 1.0, "k3", 1.0)
		current = next
	}
}

// Darkness, one minus luminance, is stretched so the lightest tenth counts as
// paper and the darkest tenth as solid ink: near-white paper stays clean and
// near-black type solid. d' = 1.25 · (d − 0.1).
const (
	filterToneScale  = 1.25
	filterToneOffset = 1.125
)

// asciiCell returns the cell of `--satori-ascii()` of a width: odd sizes, 4/3 as
// tall.
func asciiCell(cell float64) (width, height float64) {
	return filterOddPixels(cell), filterOddPixels((cell * 4) / 3)
}

// filterASCIIBands returns the character for each of 64 bands of darkness: the
// one whose ink, as a share of the most inked character's, is nearest the band's
// darkness, so the ramp is matched to the glyphs of the font. Light on dark, the
// bands are of brightness.
func filterASCIIBands(chars []string, glyphs map[string]asciiGlyph, inverted bool) []string {
	var unique []string
	seen := map[string]bool{}
	for _, char := range chars {
		if !seen[char] {
			seen[char] = true
			unique = append(unique, char)
		}
	}
	if len(unique) == 0 {
		return nil
	}
	slices.SortStableFunc(unique, func(a, b string) int { return cmp.Compare(glyphs[a].ink, glyphs[b].ink) })
	most := glyphs[unique[len(unique)-1]].ink
	if shapesUnset(most) {
		most = 1
	}
	bands := make([]string, 64)
	for k := range bands {
		darkness := (float64(k) + 0.5) / 64
		best := unique[0]
		for _, char := range unique {
			if math.Abs(glyphs[char].ink/most-darkness) < math.Abs(glyphs[best].ink/most-darkness) {
				best = char
			}
		}
		bands[k] = best
	}
	if inverted {
		slices.Reverse(bands)
	}
	return bands
}

// filterOddPixels returns a whole, odd number of pixels, at least one: a cell
// with a middle pixel.
func filterOddPixels(value float64) float64 {
	return max(1, float64(2*jsRound((value-1)/2))+1)
}

// filterRounded are the attributes that place an area.
func filterRounded(area filterArea) filterArea {
	return filterArea{shapesRound(area.x, 3), shapesRound(area.y, 3), shapesRound(area.width, 3), shapesRound(area.height, 3)}
}

func filterRect(area filterArea, fill, extra string) string {
	a := filterRounded(area)
	return shapesCat(`<rect x="`, a.x, `" y="`, a.y, `" width="`, a.width, `" height="`, a.height, `" fill="`, fill, `"`, extra, `/>`)
}

// regionRect is a rectangle that covers the region, in an image drawn by image.
func (b *filterBuilder) regionRect(fill, extra string) string {
	return filterRect(b.region, fill, extra)
}

// image adds an `feImage` of SVG content drawn in the image's coordinates over
// the whole filter region. Renderers draw it as vectors at their resolution, so
// patterns and gradients in it stay aligned to the image at any scale, which
// small tiles repeated by `feTile` don't: browsers filter at device pixels,
// where tiles get rounded sizes and leave seams.
func (b *filterBuilder) image(content, result string) {
	a := filterRounded(b.region)
	image := shapesCat(`<svg xmlns="http://www.w3.org/2000/svg" width="`, a.width, `" height="`, a.height,
		`" viewBox="`, a.x, " ", a.y, " ", a.width, " ", a.height, `">`, content, `</svg>`)
	// The image is placed by the default subregion, the filter region: librsvg
	// fails to render an `feImage` with an explicit size of more than about
	// 185px.
	b.add("feImage", obj(
		"href", "data:image/svg+xml;utf8,"+filterEncodeURIComponent(image),
		"preserveAspectRatio", "none",
		"result", result,
	))
}

// filterEncodeURIComponent is encodeURIComponent(s).
func filterEncodeURIComponent(s string) string {
	const hex = "0123456789ABCDEF"
	b := make([]byte, 0, len(s)*3/2)
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.IndexByte("-_.!~*'()", c) != -1 {
			b = append(b, c)
		} else {
			b = append(b, '%', hex[c>>4], hex[c&15])
		}
	}
	return string(b)
}

// lens adds refraction at the rim of the box: `feDisplacementMap` by a map
// that's neutral in the middle and rises towards each side within `edge` (a
// quarter of the shorter side by default), in red across and green down. Each
// channel is a gradient over the box drawn by `feImage`, so it scales smoothly in
// browsers; the two are added. The profile is steepest at the rim and flat where
// it meets the middle, so the bend has no seam.
func (b *filterBuilder) lens(depth float64, edge *float64) {
	n, box := b.name, b.box
	band := min(box.width, box.height) / 4
	if edge != nil {
		band = *edge
	}
	band = min(band, box.width/2, box.height/2)
	if shapesUnset(depth) || !(band > 0) {
		b.copy()
		return
	}
	const steps = 8
	a := filterRounded(box)
	channel := func(name, before, after string, size, x2, y2 float64) {
		color := func(level float64) string {
			return "rgb(" + before + numStr(jsRound(255*level)) + after + ")"
		}
		// Sampling `depth` inwards at the rim, nothing at the band's inner edge.
		near, far := "", ""
		for i := range steps + 1 {
			t := float64(i) / steps
			bend := 0.5 * float64((1-t)*(1-t))
			at := (t * band) / size
			near += shapesCat(`<stop offset="`, shapesRound(at, 5), `" stop-color="`, color(0.5+bend), `"/>`)
			far = shapesCat(`<stop offset="`, shapesRound(1-at, 5), `" stop-color="`, color(0.5-bend), `"/>`) + far
		}
		id := n(name)
		b.image(shapesCat(
			b.regionRect(color(0.5), ""),
			`<linearGradient id="`, escapeXML(id), `" gradientUnits="userSpaceOnUse" x1="`, a.x, `" y1="`, a.y, `" x2="`, x2, `" y2="`, y2, `">`,
			near, far, `</linearGradient>`,
			filterRect(box, "url(#"+escapeXML(id)+")", ""),
		), id)
	}
	channel("lens-x", "", ",0,0", box.width, a.x+a.width, a.y)
	channel("lens-y", "0,", ",0", box.height, a.x, a.y+a.height)
	b.arithmetic(n("lens-x"), n("lens-y"), n("lens-map"), "k2", 1.0, "k3", 1.0)
	b.displace(b.input, n("lens-map"), shapesRound(depth*2, 3), b.result)
}

// pattern is a pattern of content repeated from the image's top left, over the
// region.
func (b *filterBuilder) pattern(id string, width, height float64, content string) string {
	return shapesCat(`<pattern id="`, id, `" patternUnits="userSpaceOnUse" width="`, width, `" height="`, height,
		`" shape-rendering="crispEdges">`, content, `</pattern>`, b.regionRect("url(#"+id+")", ""))
}

// stripes is a pattern over the region of blocks of size along the axis, each
// with one of the colors.
func (b *filterBuilder) stripes(id string, size float64, vertical bool, colors []string) string {
	// Across the stripes, the tile is long: librsvg draws nothing for a pattern
	// whose tile is smaller than a pixel, e.g. 1px drawn at half size.
	const across = 64
	var rects strings.Builder
	for i, color := range colors {
		at := float64(i) * size
		if vertical {
			rects.WriteString(shapesCat(`<rect y="`, at, `" width="`, across, `" height="`, size, `" fill="`, color, `"/>`))
		} else {
			rects.WriteString(shapesCat(`<rect x="`, at, `" width="`, size, `" height="`, across, `" fill="`, color, `"/>`))
		}
	}
	along := size * float64(len(colors))
	if vertical {
		return b.pattern(id, across, along, rects.String())
	}
	return b.pattern(id, along, across, rects.String())
}

// sharpen makes the channels of an image of hard-edged stripes (see stripes) all
// or nothing again. Chrome draws `feImage` at CSS pixels and scales it up to
// device pixels smoothly, which blurs hard edges by a pixel; halfway between two
// stripes is still exactly their edge.
func (b *filterBuilder) sharpen(in, result string) { b.transfer(in, result, "discrete", "0 1") }

// pixelate adds blocks of width × height from the top left of the image, each
// the average color of its area. The element is blurred by a Gaussian with a
// box's variance (size² / 12), then every pixel is moved by `feDisplacementMap`
// to sample the middle of its block, so this works at any resolution (browsers
// run filters at device pixels), and whole pixels are moved, so translucent
// samples keep their exact alpha.
//
// The map is a sawtooth across each block, in red for x and green for y. Since
// Chrome scales `feImage` up smoothly from CSS pixels, a drawn sawtooth would be
// smeared where it jumps, so it's made of what survives that: a triangle wave
// rising across even blocks and falling across odd ones, which has no jumps, and
// stripes marking the odd blocks, made hard again by sharpen. The sawtooth is
// the triangle in odd blocks and its inverse in even ones.
func (b *filterBuilder) pixelate(width, height float64, result string) {
	n, input := b.name, b.input
	if width <= 1 && height <= 1 {
		b.add("feOffset", obj("in", input, "result", result))
		return
	}
	// feColorMatrix works on unpremultiplied colors, so setting alpha to one
	// gives the average color of the opaque parts only: blocks straddling the
	// element's edge don't fade into what's outside. Alpha is the union of the
	// average's and the pixel's own, a + b − ab, so opaque areas stay opaque, then
	// doubled: blocks mostly over the element are opaque too, and thin shapes on
	// transparent become blocks twice as opaque as their coverage.
	root := math.Sqrt(12)
	b.blur(input, shapesCat(shapesRound(width/root, 3), " ", shapesRound(height/root, 3)), n("avg"))
	b.matrix(n("avg"), filterStraightColors, n("avgColor"))
	b.matrix(n("avg"), filterAlphaOnly, n("avgAlpha"))
	b.matrix(input, filterAlphaOnly, n("ownAlpha"))
	b.arithmetic(n("avgAlpha"), n("ownAlpha"), n("union"), "k1", -1.0, "k2", 1.0, "k3", 1.0)
	b.WriteString(xmlString("feComponentTransfer", obj("in", n("union"), "result", n("alpha")),
		xmlString("feFuncA", obj("type", "table", "tableValues", "0 1 1"), "")))
	b.composite(n("avgColor"), n("alpha"), "in", n("averaged"))

	// The displacement is scale × (channel − 0.5), so a channel falling from
	// 0.5 + length / 2scale to 0.5 − length / 2scale across a block moves its
	// pixels from up to half a block after the middle to half a block before. The
	// sample is a little past the middle, so it isn't on the edge of a pixel at
	// common device pixel ratios, where the map's rounding to 8 bits would sample
	// pixels on both sides of it.
	scale := max(width, height)
	const nudge = 0.1
	axisMap := func(length float64, vertical bool) {
		axis, x2, y2 := "x", length, 0.0
		if vertical {
			axis, x2, y2 = "y", 0, length
		}
		b.image(shapesCat(
			`<linearGradient id="t" gradientUnits="userSpaceOnUse" spreadMethod="reflect" x1="0" y1="0" x2="`, x2, `" y2="`, y2, `">`,
			`<stop offset="0" stop-color="#000"/><stop offset="1" stop-color="#f00"/></linearGradient>`,
			b.regionRect("url(#t)", ""),
		), n(axis+"t"))
		b.image(b.stripes("p", length, vertical, []string{"#000", "#f00"}), n(axis+"o"))
		b.sharpen(n(axis+"o"), n(axis+"odd"))
		// u = 1 − t − odd + 2 · t · odd: 1 − t in even blocks, t in odd ones.
		b.arithmetic(n(axis+"t"), n(axis+"odd"), n(axis+"u"), "k1", 2.0, "k2", -1.0, "k3", -1.0, "k4", 1.0)
		// From the sawtooth u, from 1 to 0 across each block, to the channel.
		value := shapesCat(shapesRound(length/scale, 6), " 0 0 0 ", shapesRound(0.5+nudge/scale-length/(2*scale), 6))
		const row = "0 0 0 0 0"
		values := value + " " + row
		if vertical {
			values = row + " " + value
		}
		b.matrix(n(axis+"u"), values+" "+row+" 0 0 0 0 1", n(axis+"map"))
	}
	axisMap(width, false)
	axisMap(height, true)
	b.arithmetic(n("xmap"), n("ymap"), n("map"), "k2", 1.0, "k3", 1.0)
	b.displace(n("averaged"), n("map"), scale, n("once"))
	// Next to the edges of blocks, Chrome's smooth scaling of the triangle's
	// corners moves pixels up to a quarter pixel off the middle, which can pick a
	// different device pixel there. Moved again, every pixel samples the inside of
	// its block, which is already its block's color.
	b.displace(n("once"), n("map"), scale, result)
}

// filterBayerColors are the bits of an index from 0 to 7, as colors.
var filterBayerColors = []string{
	"rgb(0,0,0)", "rgb(255,0,0)", "rgb(0,255,0)", "rgb(255,255,0)",
	"rgb(0,0,255)", "rgb(255,0,255)", "rgb(0,255,255)", "rgb(255,255,255)",
}

// bayerField adds the thresholds of an 8×8 Bayer matrix of cells of `cell` from
// the top left of the image, inverted: 1 − (threshold + 0.5) / 64. The matrix is
// computed from the bits of each cell's column and row, i and j: with
// a = i XOR j and b = i, the threshold is 32a₀ + 16b₀ + 8a₁ + 4b₁ + 2a₂ + b₂. The
// bits are drawn as stripes, made hard by sharpen, so the cells stay square at
// any resolution.
func (b *filterBuilder) bayerField(cell float64, result string) {
	n := b.name
	b.image(b.stripes("x", cell, false, filterBayerColors), n("cx"))
	b.image(b.stripes("y", cell, true, filterBayerColors), n("cy"))
	b.sharpen(n("cx"), n("bx"))
	b.sharpen(n("cy"), n("by"))
	// The bits of NOT (i XOR j), 1 − i − j + 2ij, which keeps alpha at one.
	b.arithmetic(n("bx"), n("by"), n("same"), "k1", 2.0, "k2", -1.0, "k3", -1.0, "k4", 1.0)
	// (32n₀ + 8n₁ + 2n₂) / 64, where n = 1 − a.
	b.matrix(n("same"), filterOpaqueMatrix("0.5 0.125 0.03125 0 0"), n("ga"))
	// 1 − (16b₀ + 4b₁ + b₂) / 64.
	b.matrix(n("by"), filterOpaqueMatrix("-0.25 -0.0625 -0.015625 0 1"), n("gb"))
	// 1 − (42 − (32n₀ + 8n₁ + 2n₂) + 16b₀ + 4b₁ + b₂ + 0.5) / 64.
	b.arithmetic(n("ga"), n("gb"), result, "k2", 1.0, "k3", 1.0, "k4", shapesRound(-42.5/64, 6))
}

// onPaper adds the input over white (or other) paper, so transparent areas count
// as light.
func (b *filterBuilder) onPaper(input, paper, result string) {
	b.flood(paper, b.name("white"))
	b.composite(input, b.name("white"), "over", result)
}

// filterRandom returns a repeatable sequence of numbers in [0, 1) from a seed
// (mulberry32).
func filterRandom(seed float64) func() float64 {
	state := uint32(0)
	if isFinite(seed) {
		state = uint32(int64(math.Mod(math.Trunc(seed), 1<<32)))
	}
	return func() float64 {
		state += 0x6d2b79f5
		t := state
		t = (t ^ t>>15) * (t | 1)
		t ^= t + (t^t>>7)*(t|61)
		return float64(t^t>>14) / (1 << 32)
	}
}

// getExpansion returns how far the filter functions draw outside of their input.
func getExpansion(filters []*cssFilter) edges {
	var e edges
	grow := func(left, top, right, bottom float64) {
		e.left = max(e.left, left)
		e.top = max(e.top, top)
		e.right = max(e.right, right)
		e.bottom = max(e.bottom, bottom)
	}
	for _, filter := range filters {
		reach := 0.0
		switch filter.typ {
		case "blur":
			x := filter.value * 3
			y := x
			if filter.y != nil {
				y = *filter.y * 3
			}
			grow(x, y, x, y)
			continue
		case "drop-shadow":
			blur := float64(filter.blurRadius * 3)
			grow(blur-filter.offsetX, blur-filter.offsetY, blur+filter.offsetX, blur+filter.offsetY)
			continue
		case "lens":
			reach = -filter.depth
		case "glitch", "roughen":
			reach = filter.amount
		case "progressive-blur", "glow":
			reach = filter.radius * 3
		case "motion-blur":
			reach = filter.length/2 + 2
		case "chromatic-aberration":
			reach = math.Abs(filter.spread)
		case "misregister":
			reach = math.Abs(filter.offset)
		case "dilate":
			reach = filter.radius
		}
		grow(reach, reach, reach, reach)
	}
	return e
}
