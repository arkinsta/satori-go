// SPDX-License-Identifier: MPL-2.0
// Derived from Satori's src/parser/backdrop-filter.ts.

package engine

import (
	"regexp"
	"slices"
	"strings"
)

// cssFilter is a function of `filter` or `backdrop-filter`. typ is its name,
// without the prefix of Satori's extensions, which are print and photographic
// effects that SVG filters can draw but CSS has no function for.
type cssFilter struct {
	typ string
	// value is the amount of the standard functions, the degrees of
	// hue-rotate and the radius of blur.
	value float64
	// y is the vertical radius of blur, if it's another.
	y                            *float64
	offsetX, offsetY, blurRadius float64 // drop-shadow
	color                        string  // "" = undefined
	id                           string  // url: the id of an SVG filter
	amount, size, seed           float64
	length, angle                float64 // in degrees
	colors                       [][3]float64
	cell                         float64
	shape                        string // halftone: dot or line
	spread, radius               float64
	level                        float64  // threshold
	levels                       *float64 // posterize, and dither with colors
	offset, scale                float64
	height, band, dither         float64
	ramp                         string // ascii
	colored                      bool
	glyphs                       map[string]asciiGlyph // added at layout
	period, strength             float64
	depth                        float64
	edge                         *float64
}

const (
	// filterMaxPosterizeLevels are the levels of 8-bit channels.
	filterMaxPosterizeLevels = 256
	filterMaxPaletteColors   = 64
	filterMaxASCIIRamp       = 64
)

// filterNamedPalettes has the palettes of `--satori-palette()`, from the
// hardware's published colors: the VIC-II colors as measured by Philip "Pepto"
// Timmermann, the Game Boy's four greens as emulators show them, the CGA's
// palette 1 in high intensity, the 16 EGA colors, the ZX Spectrum's colors
// (normal and bright), the 8 teletext colors and the PICO-8's 16.
var filterNamedPalettes = map[string][]string{
	"c64": {
		"#000000", "#ffffff", "#68372b", "#70a4b2", "#6f3d86", "#588d43",
		"#352879", "#b8c76f", "#6f4f25", "#433900", "#9a6759", "#444444",
		"#6c6c6c", "#9ad284", "#6c5eb5", "#959595",
	},
	"game-boy": {"#0f380f", "#306230", "#8bac0f", "#9bbc0f"},
	"cga":      {"#000000", "#55ffff", "#ff55ff", "#ffffff"},
	"ega": {
		"#000000", "#0000aa", "#00aa00", "#00aaaa", "#aa0000", "#aa00aa",
		"#aa5500", "#aaaaaa", "#555555", "#5555ff", "#55ff55", "#55ffff",
		"#ff5555", "#ff55ff", "#ffff55", "#ffffff",
	},
	"zx-spectrum": {
		"#000000", "#0000d7", "#d70000", "#d700d7", "#00d700", "#00d7d7",
		"#d7d700", "#d7d7d7", "#0000ff", "#ff0000", "#ff00ff", "#00ff00",
		"#00ffff", "#ffff00", "#ffffff",
	},
	"teletext": {
		"#000000", "#ff0000", "#00ff00", "#ffff00", "#0000ff", "#ff00ff",
		"#00ffff", "#ffffff",
	},
	"pico-8": {
		"#000000", "#1d2b53", "#7e2553", "#008751", "#ab5236", "#5f574f",
		"#c2c3c7", "#fff1e8", "#ff004d", "#ffa300", "#ffec27", "#00e436",
		"#29adff", "#83769c", "#ff77a8", "#ffccaa",
	},
	"mono": {"#000000", "#ffffff"},
}

// filterParser parses the functions of a value of property.
type filterParser struct {
	inheritedStyle         *Obj
	currentColor, property string
}

// parseBackdropFilter parses the filter functions of `filter` or
// `backdropFilter`. The defaults of currentColor and property are black and
// backdropFilter.
func parseBackdropFilter(value any, inheritedStyle *Obj, currentColor, property string) []*cssFilter {
	if currentColor == "" {
		currentColor = "black"
	}
	if property == "" {
		property = "backdropFilter"
	}
	text, ok := value.(string)
	if text == "none" {
		return []*cssFilter{}
	}
	var functions []string
	if ok {
		functions = shapesSplit(text)
	}
	if len(functions) == 0 {
		throw("%s", "Invalid `"+property+"` value: \""+str(value)+"\".")
	}
	p := filterParser{inheritedStyle, currentColor, property}
	filters := make([]*cssFilter, len(functions))
	for i, function := range functions {
		filters[i] = p.parse(function)
	}
	return filters
}

func (p filterParser) parse(function string) *cssFilter {
	name, argument, ok := shapesFunction(function, true, false)
	if !ok {
		throw("%s", "Invalid filter function in `"+p.property+"`.")
	}
	name = strings.ToLower(name)
	argument = jsTrim(argument)

	if satori, ok := strings.CutPrefix(name, "--satori-"); ok {
		return p.parseSatori(satori, argument)
	}
	switch name {
	case "blur":
		// Two radii (x and y) are a Satori extension, for directional blurs.
		radii := []float64{0}
		if argument != "" {
			radii = nil
			for _, part := range shapesSplit(argument) {
				radii = append(radii, p.length(part, "blur()"))
			}
		}
		if len(radii) > 2 || slices.ContainsFunc(radii, func(radius float64) bool { return radius < 0 }) {
			throw("%s", "Invalid `blur()` radius in `"+p.property+"`.")
		}
		filter := &cssFilter{typ: "blur", value: radii[0]}
		if len(radii) == 2 && radii[0] != radii[1] {
			filter.y = &radii[1]
		}
		return filter

	case "hue-rotate":
		angle := 0.0
		if argument != "0" && argument != "" {
			if angle, ok = shapesDegree(argument); !ok {
				throw("%s", "Invalid `hue-rotate()` angle in `"+p.property+"`.")
			}
		}
		return &cssFilter{typ: "hue-rotate", value: angle}

	case "drop-shadow":
		return p.parseDropShadow(argument)

	case "url":
		// `filter` can reference SVG filters of the document.
		if p.property != "filter" {
			break
		}
		url := argument
		if n := len(url); n >= 2 && (url[0] == '"' || url[0] == '\'') && url[n-1] == url[0] {
			url = url[1 : n-1]
		}
		url = jsTrim(url)
		if !strings.HasPrefix(url, "#") || len(url) < 2 {
			throw("%s", "Unsupported `url()` in `"+p.property+"`, only references to SVG filters of the document, e.g. `url(#filter)`, are supported.")
		}
		return &cssFilter{typ: "url", id: url[1:]}

	case "brightness", "contrast", "grayscale", "invert", "opacity", "saturate", "sepia":
		amount := 1.0
		if argument != "" {
			amount = p.amount(argument, name+"()")
		}
		if name == "grayscale" || name == "invert" || name == "opacity" || name == "sepia" {
			amount = min(amount, 1)
		}
		return &cssFilter{typ: name, value: amount}
	}
	throw("%s", "Unsupported `"+name+"()` in `"+p.property+"`.")
	return nil
}

func (p filterParser) parseSatori(name, argument string) *cssFilter {
	fn := "--satori-" + name + "()"
	parts := shapesSplit(argument)
	// Missing parts are "".
	length := func(part string, fallback float64) float64 {
		if part == "" {
			return fallback
		}
		return p.length(part, fn)
	}
	angle := func(part string, fallback float64) float64 {
		if part == "" {
			return fallback
		}
		if part == "0" {
			return 0
		}
		degrees, ok := shapesDegree(part)
		if !ok {
			throw("%s", "Invalid angle `"+part+"` in `"+fn+"` for `"+p.property+"`.")
		}
		return degrees
	}
	invalid := func() { throw("%s", "Invalid `"+fn+"` value in `"+p.property+"`.") }
	positive := func(value float64) float64 {
		if !(value > 0) {
			invalid()
		}
		return value
	}
	// share is an amount up to 1.
	share := func(part, fallback string) float64 {
		if part == "" {
			part = fallback
		}
		return min(p.amount(part, fn), 1)
	}
	seed := func(part string) float64 {
		if part == "" {
			return 0
		}
		n := jsRound(toNumber(part))
		if shapesUnset(n) {
			return 0
		}
		return n
	}
	// colorAndRest finds the last color, and the parts that aren't colors.
	colorAndRest := func(color string) (string, []string) {
		var rest []string
		for _, part := range parts {
			if c := p.color(part); c != "" {
				color = c
			} else {
				rest = append(rest, part)
			}
		}
		return color, rest
	}
	invalidColor := func(color string) {
		throw("%s", "Invalid color `"+color+"` in `"+fn+"` for `"+p.property+"`.")
	}

	first, second, third := shapesAt(parts, 0), shapesAt(parts, 1), shapesAt(parts, 2)
	filter := &cssFilter{typ: name}
	switch name {
	case "noise":
		// Grain: fractal noise of size, blended onto the element by amount.
		filter.amount = share(first, "0.2")
		filter.size = positive(length(second, 1))
		filter.seed = seed(third)

	case "motion-blur":
		// A blur along a line of length at angle (0 is horizontal).
		filter.length = max(0, length(first, 0))
		filter.angle = angle(second, 0)

	case "gradient-map":
		// Lightness mapped to a gradient of colors, from dark to light.
		for _, color := range shapesSplitCommas(argument) {
			parsed, ok := p.rgb(color)
			if !ok {
				invalidColor(color)
			}
			filter.colors = append(filter.colors, parsed)
		}
		if len(filter.colors) < 2 {
			throw("%s", "`"+fn+"` needs at least two colors in `"+p.property+"`.")
		}

	case "halftone":
		// A dot screen: dots of color on a grid of cell turned by angle, as
		// large as the element is dark there; transparent between the dots.
		var lengths []string
		filter.color = "black"
		filter.shape = "dot"
		for _, part := range parts {
			if part == "dot" || part == "line" {
				filter.shape = part
			} else if color := p.color(part); color != "" {
				filter.color = color
			} else {
				lengths = append(lengths, part)
			}
		}
		filter.cell = positive(length(shapesAt(lengths, 0), 6))
		filter.angle = angle(shapesAt(lengths, 1), ternary(filter.shape == "line", 0.0, 45.0))

	case "chromatic-aberration":
		// The red and blue channels shifted apart by spread, along angle.
		filter.spread = length(first, 4)
		filter.angle = angle(second, 0)

	case "erode", "dilate":
		filter.radius = max(0, length(first, 1))

	case "posterize":
		// Each color channel reduced to a number of steps.
		levels := 4.0
		if first != "" {
			levels = jsRound(toNumber(first))
		}
		if !(levels >= 2) {
			throw("%s", "Invalid `"+fn+"` levels in `"+p.property+"`.")
		}
		// More levels than 8-bit channels have look the same, and would only
		// grow the transfer tables.
		filter.levels = ptr(min(levels, filterMaxPosterizeLevels))

	case "threshold":
		// Black where lightness is under level, white elsewhere.
		filter.level = share(first, "0.5")

	case "misregister":
		// A second printing plate: the element's shape in color, offset along
		// angle, under it, the two multiplied where they overlap. The default
		// is process cyan, the plate that's most often off.
		color, lengths := colorAndRest("#00aeef")
		filter.offset = length(shapesAt(lengths, 0), 4)
		filter.angle = angle(shapesAt(lengths, 1), 45)
		filter.color = color

	case "roughen":
		// Edges pushed in and out by up to amount, with turbulence of scale:
		// the uneven edge of letterpress, cut paper or a worn stamp.
		filter.amount = max(0, length(first, 1))
		filter.scale = positive(length(second, 3))
		filter.seed = seed(third)

	case "pixelate":
		// Blocks of size × height, each the average color of its area.
		if len(parts) > 2 {
			invalid()
		}
		filter.size = positive(length(first, 8))
		filter.height = positive(length(second, filter.size))

	case "palette":
		p.parsePalette(filter, argument, fn, length, positive, invalidColor)

	case "scanlines":
		// Horizontal lines period apart, darkening by strength between them.
		if len(parts) > 2 {
			invalid()
		}
		filter.period = positive(length(first, 3))
		filter.strength = share(second, "0.4")

	case "glow":
		// A blur of the element added onto it, tinted by color if set.
		color, rest := colorAndRest("")
		if len(rest) > 2 {
			invalid()
		}
		filter.radius = max(0, length(shapesAt(rest, 0), 8))
		amount := shapesAt(rest, 1)
		if amount == "" {
			amount = "0.6"
		}
		filter.amount = p.amount(amount, fn)
		filter.color = color

	case "lens":
		// Refraction at the rim of the element's border box, like the edge of
		// a glass pane: within edge of each side, pixels sample up to depth
		// towards the inside (outside when negative).
		if len(parts) > 2 {
			invalid()
		}
		filter.depth = length(first, 16)
		if second != "" {
			filter.edge = ptr(positive(length(second, 1)))
		}

	case "dither":
		// Ordered (Bayer) dithering: pixels of cell in color wherever the
		// element is darker than the matrix's threshold there. With levels,
		// each color channel is dithered between that many levels instead.
		// `<length>? [ <color> | color <integer [2,∞]>? ]?`
		filter.color = "black"
		colors := 0
		var rest []string
		for i := 0; i < len(parts); i++ {
			if strings.ToLower(parts[i]) == "color" {
				filter.levels = ptr(4.0)
				colors++
				if gridCountPattern.MatchString(shapesAt(parts, i+1)) {
					i++
					filter.levels = ptr(toNumber(parts[i]))
				}
			} else if color := p.color(parts[i]); color != "" {
				filter.color = color
				colors++
			} else {
				rest = append(rest, parts[i])
			}
		}
		if len(rest) > 1 || colors > 1 || filter.levels != nil && *filter.levels < 2 {
			invalid()
		}
		filter.cell = positive(length(shapesAt(rest, 0), 2))
		if filter.levels != nil {
			filter.levels = ptr(min(*filter.levels, filterMaxPosterizeLevels))
		}

	case "vignette":
		// Edges darkened towards color by amount, like an old lens.
		color, rest := colorAndRest("black")
		if len(rest) > 1 {
			invalid()
		}
		filter.amount = share(shapesAt(rest, 0), "0.5")
		filter.color = color

	case "ascii":
		p.parseASCII(filter, argument, fn, parts, length, positive, invalid)

	case "glitch":
		// Horizontal bands shifted sideways by up to amount.
		filter.amount = max(0, length(first, 12))
		filter.band = positive(length(second, 8))
		filter.seed = seed(third)

	case "progressive-blur":
		// A blur growing from none to radius along angle, like a gradient.
		filter.radius = max(0, length(first, 8))
		filter.angle = angle(second, 180)

	default:
		throw("%s", "Unsupported `"+fn+"` in `"+p.property+"`.")
	}
	return filter
}

// parsePalette parses colors and palette names, separated by commas, then
// `dither` with an optional cell size. Every color is snapped to the nearest
// of them.
func (p filterParser) parsePalette(filter *cssFilter, argument, fn string, length func(string, float64) float64, positive func(float64) float64, invalidColor func(string)) {
	// Repeated colors, such as those two palettes share, count once.
	seen := map[[3]float64]bool{}
	listed := 0
	items := shapesSplitCommas(argument)
	for _, item := range items {
		head := shapesSplit(item)
		if at := slices.Index(head, "dither"); at != -1 {
			words := head
			head = words[:at]
			if len(words) > at+2 || item != items[len(items)-1] {
				throw("%s", "Invalid `"+fn+"` value in `"+p.property+"`.")
			}
			filter.dither = positive(length(shapesAt(words, at+1), 2))
		}
		for _, word := range head {
			values, named := filterNamedPalettes[strings.ToLower(word)]
			if !named {
				values = []string{word}
			}
			for _, value := range values {
				parsed, ok := p.rgb(value)
				if !ok || !named && len(head) > 1 {
					invalidColor(word)
				}
				listed++
				if seen[parsed] {
					continue
				}
				seen[parsed] = true
				filter.colors = append(filter.colors, parsed)
				if len(filter.colors) > filterMaxPaletteColors {
					throw("%s", "`"+fn+"` takes at most "+numStr(filterMaxPaletteColors)+" colors in `"+p.property+"`.")
				}
			}
		}
	}
	if listed < 2 {
		throw("%s", "`"+fn+"` needs a palette name or at least two colors in `"+p.property+"`.")
	}
}

// parseASCII parses `<length>? <string>? [ <color> | color ]?`: the element in
// cells `cell` wide (and 4/3 as tall), each drawn as the character of the ramp,
// from light to dark, matching its darkness, in a color, or in the cell's own.
func (p filterParser) parseASCII(filter *cssFilter, argument, fn string, parts []string, length func(string, float64) float64, positive func(float64) float64, invalid func()) {
	filter.ramp = asciiRamp
	filter.color = "black"
	// The ramp is a quoted string, which can hold spaces.
	for start := 0; start < len(argument); start++ {
		if argument[start] != '"' && argument[start] != '\'' {
			continue
		}
		end := strings.IndexByte(argument[start+1:], argument[start])
		if end == -1 {
			continue
		}
		end += start + 1
		filter.ramp = argument[start+1 : end]
		parts = shapesSplit(argument[:start] + " " + argument[end+1:])
		break
	}
	colors := 0
	var rest []string
	for _, part := range parts {
		if strings.ToLower(part) == "color" {
			filter.colored = true
			colors++
		} else if color := p.color(part); color != "" {
			filter.color = color
			colors++
		} else {
			rest = append(rest, part)
		}
	}
	chars := []rune(filter.ramp)
	if len(chars) > filterMaxASCIIRamp {
		throw("%s", "`"+fn+"` takes a ramp of at most "+numStr(filterMaxASCIIRamp)+" characters in `"+p.property+"`.")
	}
	if !slices.ContainsFunc(chars, func(c rune) bool { return c != chars[0] }) {
		throw("%s", "Invalid `"+fn+"` value in `"+p.property+"`: the ramp needs two or more different characters.")
	}
	if len(rest) > 1 || colors > 1 {
		invalid()
	}
	filter.cell = positive(length(shapesAt(rest, 0), 10))
}

// color returns a color as `rgb()` or `rgba()` in sRGB, which every renderer
// reads in filter attributes, or "" if the value isn't a color.
func (p filterParser) color(value string) string {
	if color := parseColor(value, p.currentColor); color != nil {
		return serializeColor(*color)
	}
	return ""
}

// rgb returns a color's sRGB channels, from 0 to 255.
func (p filterParser) rgb(value string) (channels [3]float64, ok bool) {
	color := parseColor(value, p.currentColor)
	if color == nil {
		return channels, false
	}
	for i := range channels {
		channels[i] = jsRound(color[i]*1000) / 1000
	}
	return channels, true
}

func (p filterParser) parseDropShadow(value string) *cssFilter {
	filter := &cssFilter{typ: "drop-shadow", color: p.currentColor}
	var lengths []string
	for _, part := range shapesSplit(value) {
		if isColor(part) {
			filter.color = part
		} else {
			lengths = append(lengths, part)
		}
	}
	if len(lengths) < 2 || len(lengths) > 3 {
		throw("%s", "Invalid `drop-shadow()` value in `"+p.property+"`.")
	}
	filter.offsetX = p.length(lengths[0], "drop-shadow()")
	filter.offsetY = p.length(lengths[1], "drop-shadow()")
	if len(lengths) == 3 {
		filter.blurRadius = p.length(lengths[2], "drop-shadow()")
	}
	if filter.blurRadius < 0 {
		throw("%s", "Invalid `drop-shadow()` blur radius in `"+p.property+"`.")
	}
	return filter
}

func (p filterParser) length(value, functionName string) float64 {
	resolved := lengthToNumber(value, shapesFontSize(p.inheritedStyle), 0, p.inheritedStyle, false)
	if resolved == nil {
		throw("%s", "Invalid length `"+value+"` in `"+functionName+"` for `"+p.property+"`.")
	}
	return *resolved
}

var filterPercentagePattern = regexp.MustCompile(`^([+-]?(?:\d+(?:\.\d*)?|\.\d+))%$`)

func (p filterParser) amount(value, functionName string) float64 {
	amount := 0.0
	if percentage := filterPercentagePattern.FindStringSubmatch(value); percentage != nil {
		amount = toNumber(percentage[1]) / 100
	} else {
		amount = toNumber(value)
	}
	if !isFinite(amount) || amount < 0 {
		throw("%s", "Invalid amount `"+value+"` in `"+functionName+"` for `"+p.property+"`.")
	}
	return amount
}
