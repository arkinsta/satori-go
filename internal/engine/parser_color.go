// SPDX-License-Identifier: MPL-2.0
// Derived from Satori's src/parser/color.ts.

package engine

import (
	"math"
	"regexp"
	"strings"
)

// rgba has red, green and blue from 0 to 255, and alpha from 0 to 1.
type rgba [4]float64

// cssColor is a parsed color, which may be out of the sRGB gamut. Never modify
// its components, which are shared.
type cssColor struct {
	space  string
	coords [3]*float64 // nil is `none`
	alpha  *float64
}

type interpolationMethod struct{ space, hue string }

// Conversions, from the sample code of CSS Color 4. Products are converted
// explicitly, which prevents fused operations, and constants that JavaScript
// calculates are variables, because Go's constants are exact.

type (
	colorVector [3]float64
	colorMatrix [3]colorVector
)

func (m *colorMatrix) apply(v colorVector) (result colorVector) {
	for i := range m {
		result[i] = float64(m[i][0]*v[0]) + float64(m[i][1]*v[1]) + float64(m[i][2]*v[2])
	}
	return result
}

func colorInvert(m colorMatrix) *colorMatrix {
	a, b, c := m[0][0], m[0][1], m[0][2]
	d, e, f := m[1][0], m[1][1], m[1][2]
	g, h, i := m[2][0], m[2][1], m[2][2]
	diff := func(a, b, c, d float64) float64 { return float64(a*b) - float64(c*d) }
	A, B, C := diff(e, i, f, h), diff(f, g, d, i), diff(d, h, e, g)
	det := float64(a*A) + float64(b*B) + float64(c*C)
	return &colorMatrix{
		{A / det, diff(c, h, b, i) / det, diff(b, f, c, e) / det},
		{B / det, diff(a, i, c, g) / det, diff(c, d, a, f) / det},
		{C / det, diff(b, g, a, h) / det, diff(a, e, b, d) / det},
	}
}

const (
	colorRec2020Alpha      = 1.09929682680944
	colorRec2020AlphaMinus = 0.09929682680944008 // alpha - 1
	colorRec2020Beta       = 0.018053968510807
	colorRec2020BetaScaled = 0.08124285829863151 // beta * 4.5
)

var (
	colorD50 = colorVector{0.9642956764295677, 1, 0.8251046025104602}

	colorD65ToD50 = colorMatrix{
		{1.0479297925449969, 0.022946870601609652, -0.05019226628920524},
		{0.02962780877005599, 0.9904344267538799, -0.017073799063418826},
		{-0.009243040646204504, 0.015055191490298152, 0.7518742814281371},
	}
	colorD50ToD65 = colorInvert(colorD65ToD50)

	colorXYZToLMS = colorMatrix{
		{0.819022437996703, 0.3619062600528904, -0.1288737815209879},
		{0.0329836539323885, 0.9292868615863434, 0.0361446663506424},
		{0.0481771893596242, 0.2642395317527308, 0.6335478284694309},
	}
	colorLMSToOklab = colorMatrix{
		{0.210454268309314, 0.7936177747023054, -0.0040720430116193},
		{1.9779985324311684, -2.42859224204858, 0.450593709617411},
		{0.0259040424655478, 0.7827717124575296, -0.8086757548780773},
	}
	colorLMSToXYZ   = colorInvert(colorXYZToLMS)
	colorOklabToLMS = colorInvert(colorLMSToOklab)

	colorLabEpsilon = 216.0 / 24389
	colorLabKappa   = 24389.0 / 27
	colorLabLimit   = colorLabKappa * colorLabEpsilon
)

type colorRGBSpace struct {
	toXYZ, fromXYZ       *colorMatrix
	toLinear, fromLinear func(c float64) float64
	d50                  bool // The white point of toXYZ.
}

func colorNewRGBSpace(m colorMatrix, toLinear, fromLinear func(float64) float64) *colorRGBSpace {
	return &colorRGBSpace{toXYZ: &m, fromXYZ: colorInvert(m), toLinear: colorSigned(toLinear), fromLinear: colorSigned(fromLinear)}
}

func colorSigned(f func(float64) float64) func(float64) float64 {
	return func(c float64) float64 {
		if c < 0 {
			return -f(-c)
		}
		return f(c)
	}
}

func colorSRGBToLinear(c float64) float64 {
	if c <= 0.04045 {
		return c / 12.92
	}
	return colorPow((c+0.055)/1.055, 2.4)
}

func colorSRGBFromLinear(c float64) float64 {
	if c > 0.0031308 {
		return float64(1.055*colorPow(c, 0.4166666666666667)) - 0.055
	}
	return 12.92 * c
}

var colorRGBSpaces = colorNewRGBSpaces()

func colorNewRGBSpaces() map[string]*colorRGBSpace {
	spaces := map[string]*colorRGBSpace{
		"srgb": colorNewRGBSpace(colorMatrix{
			{506752.0 / 1228815, 87881.0 / 245763, 12673.0 / 70218},
			{87098.0 / 409605, 175762.0 / 245763, 12673.0 / 175545},
			{7918.0 / 409605, 87881.0 / 737289, 1001167.0 / 1053270},
		}, colorSRGBToLinear, colorSRGBFromLinear),
		"display-p3": colorNewRGBSpace(colorMatrix{
			{608311.0 / 1250200, 189793.0 / 714400, 198249.0 / 1000160},
			{35783.0 / 156275, 247089.0 / 357200, 198249.0 / 2500400},
			{0, 32229.0 / 714400, 5220557.0 / 5000800},
		}, colorSRGBToLinear, colorSRGBFromLinear),
		"a98-rgb": colorNewRGBSpace(colorMatrix{
			{573536.0 / 994567, 263643.0 / 1420810, 187206.0 / 994567},
			{591459.0 / 1989134, 6239551.0 / 9945670, 374412.0 / 4972835},
			{53769.0 / 1989134, 351524.0 / 4972835, 4929758.0 / 4972835},
		},
			func(c float64) float64 { return colorPow(c, 563.0/256) },
			func(c float64) float64 { return colorPow(c, 256.0/563) }),
		"prophoto-rgb": colorNewRGBSpace(colorMatrix{
			{0.7977666449006423, 0.13518129740053308, 0.0313477341283922},
			{0.2880748288194013, 0.711835234241873, 0.00008993693872564},
			{0, 0, 0.8251046025104602},
		},
			func(c float64) float64 {
				if c <= 16.0/512 {
					return c / 16
				}
				return colorPow(c, 1.8)
			},
			func(c float64) float64 {
				if c >= 1.0/512 {
					return colorPow(c, 0.5555555555555556)
				}
				return 16 * c
			}),
		"rec2020": colorNewRGBSpace(colorMatrix{
			{63426534.0 / 99577255, 20160776.0 / 139408157, 47086771.0 / 278816314},
			{26158966.0 / 99577255, 472592308.0 / 697040785, 8267143.0 / 139408157},
			{0, 19567812.0 / 697040785, 295819943.0 / 278816314},
		},
			func(c float64) float64 {
				if c < colorRec2020BetaScaled {
					return c / 4.5
				}
				return colorPow((c+colorRec2020Alpha-1)/colorRec2020Alpha, 2.2222222222222223)
			},
			func(c float64) float64 {
				if c > colorRec2020Beta {
					return float64(colorRec2020Alpha*colorPow(c, 0.45)) - colorRec2020AlphaMinus
				}
				return 4.5 * c
			}),
	}
	spaces["prophoto-rgb"].d50 = true
	linear := *spaces["srgb"]
	linear.toLinear = func(c float64) float64 { return c }
	linear.fromLinear = linear.toLinear
	spaces["srgb-linear"] = &linear
	return spaces
}

func colorLabToXYZD50(lab colorVector) colorVector {
	l, a, b := lab[0], lab[1], lab[2]
	f1 := (l + 16) / 116
	f0 := a/500 + f1
	f2 := f1 - b/200
	cube := func(f float64) float64 {
		if c := colorPow(f, 3); c > colorLabEpsilon {
			return c
		}
		return (float64(116*f) - 16) / colorLabKappa
	}
	y := l / colorLabKappa
	if l > colorLabLimit {
		y = colorPow(f1, 3)
	}
	return colorVector{cube(f0) * colorD50[0], y * colorD50[1], cube(f2) * colorD50[2]}
}

func colorXYZD50ToLab(xyz colorVector) colorVector {
	var f colorVector
	for i, v := range xyz {
		v /= colorD50[i]
		if v > colorLabEpsilon {
			f[i] = colorCbrt(v)
		} else {
			f[i] = (float64(colorLabKappa*v) + 16) / 116
		}
	}
	return colorVector{float64(116*f[1]) - 16, 500 * (f[0] - f[1]), 200 * (f[1] - f[2])}
}

func colorToPolar(c colorVector) colorVector {
	return colorVector{c[0], math.Hypot(c[1], c[2]), colorNormalizeHue(math.Atan2(c[2], c[1]) * 180 / math.Pi)}
}

func colorFromPolar(c colorVector) colorVector {
	angle := c[2] * math.Pi / 180
	return colorVector{c[0], c[1] * math.Cos(angle), c[1] * math.Sin(angle)}
}

func colorNormalizeHue(h float64) float64 { return math.Mod(math.Mod(h, 360)+360, 360) }

// colorHSLToSRGB converts s and l from 0 to 100. The result is from 0 to 1.
func colorHSLToSRGB(hsl colorVector) colorVector {
	h, s, l := hsl[0], hsl[1]/100, hsl[2]/100
	f := func(n float64) float64 {
		k := math.Mod(n+h/30, 12)
		a := s * min(l, 1-l)
		return l - float64(a*max(-1, min(k-3, 9-k, 1)))
	}
	return colorVector{f(0), f(8), f(4)}
}

// colorSRGBToHSL has NaN for the hue when it's powerless.
func colorSRGBToHSL(rgb colorVector) colorVector {
	r, g, b := rgb[0], rgb[1], rgb[2]
	high, low := max(r, g, b), min(r, g, b)
	l := (low + high) / 2
	d := high - low
	h, s := math.NaN(), 0.0
	if d != 0 {
		if l != 0 && l != 1 {
			s = (high - l) / min(l, 1-l)
		}
		switch high {
		case r:
			h = (g - b) / d
			if g < b {
				h += 6
			}
		case g:
			h = (b-r)/d + 2
		default:
			h = (r-g)/d + 4
		}
		h *= 60
	}
	// A negative saturation means the hue is opposite.
	if s < 0 {
		h += 180
		s = -s
	}
	return colorVector{colorNormalizeHue(h), s * 100, l * 100}
}

func colorHWBToSRGB(hwb colorVector) colorVector {
	w, b := hwb[1]/100, hwb[2]/100
	if w+b >= 1 {
		gray := w / (w + b)
		return colorVector{gray, gray, gray}
	}
	rgb := colorHSLToSRGB(colorVector{hwb[0], 100, 50})
	for i, c := range rgb {
		rgb[i] = float64(c*(1-w-b)) + w
	}
	return rgb
}

func colorSRGBToHWB(rgb colorVector) colorVector {
	h := colorSRGBToHSL(rgb)[0]
	w := min(rgb[0], rgb[1], rgb[2])
	b := 1 - max(rgb[0], rgb[1], rgb[2])
	if w+b >= 1 {
		h = math.NaN()
	}
	return colorVector{h, w * 100, b * 100}
}

// colorToXYZ converts known coordinates to XYZ with a D65 white point.
func colorToXYZ(space string, c colorVector) colorVector {
	if rgb := colorRGBSpaces[space]; rgb != nil {
		for i := range c {
			c[i] = rgb.toLinear(c[i])
		}
		c = rgb.toXYZ.apply(c)
		if rgb.d50 {
			c = colorD50ToD65.apply(c)
		}
		return c
	}
	switch space {
	case "xyz-d50":
		return colorD50ToD65.apply(c)
	case "lab":
		return colorD50ToD65.apply(colorLabToXYZD50(c))
	case "lch":
		return colorToXYZ("lab", colorFromPolar(c))
	case "oklab":
		lms := colorOklabToLMS.apply(c)
		for i := range lms {
			lms[i] = colorPow(lms[i], 3)
		}
		return colorLMSToXYZ.apply(lms)
	case "oklch":
		return colorToXYZ("oklab", colorFromPolar(c))
	case "hsl":
		return colorToXYZ("srgb", colorHSLToSRGB(c))
	case "hwb":
		return colorToXYZ("srgb", colorHWBToSRGB(c))
	}
	return c // xyz-d65
}

// colorFromXYZ converts XYZ with a D65 white point. A powerless hue is NaN.
func colorFromXYZ(space string, xyz colorVector) colorVector {
	if rgb := colorRGBSpaces[space]; rgb != nil {
		if rgb.d50 {
			xyz = colorD65ToD50.apply(xyz)
		}
		c := rgb.fromXYZ.apply(xyz)
		for i := range c {
			c[i] = rgb.fromLinear(c[i])
		}
		return c
	}
	switch space {
	case "xyz-d50":
		return colorD65ToD50.apply(xyz)
	case "lab":
		return colorXYZD50ToLab(colorD65ToD50.apply(xyz))
	case "lch":
		lch := colorToPolar(colorFromXYZ("lab", xyz))
		if lch[1] < 0.0015 {
			lch[2] = math.NaN()
		}
		return lch
	case "oklab":
		lms := colorXYZToLMS.apply(xyz)
		for i := range lms {
			lms[i] = colorCbrt(lms[i])
		}
		return colorLMSToOklab.apply(lms)
	case "oklch":
		oklch := colorToPolar(colorFromXYZ("oklab", xyz))
		if oklch[1] < 0.000004 {
			oklch[2] = math.NaN()
		}
		return oklch
	case "hsl":
		return colorSRGBToHSL(colorFromXYZ("srgb", xyz))
	case "hwb":
		return colorSRGBToHWB(colorFromXYZ("srgb", xyz))
	}
	return xyz // xyz-d65
}

// colorHueIndex returns the index of the hue in polar spaces, or else -1.
func colorHueIndex(space string) int {
	switch space {
	case "lch", "oklch":
		return 2
	case "hsl", "hwb":
		return 0
	}
	return -1
}

// colorAnalogous returns the components that are analogous across color spaces,
// so missing ones are carried forward to them.
func colorAnalogous(space string) [3]string {
	switch space {
	case "lab", "oklab":
		return [3]string{"lightness", "a", "b"}
	case "lch", "oklch":
		return [3]string{"lightness", "colorfulness", "hue"}
	case "hsl":
		return [3]string{"hue", "colorfulness", "lightness"}
	case "hwb":
		return [3]string{"hue", "", ""}
	}
	return [3]string{"red", "green", "blue"}
}

func colorOr0(c *float64) float64 {
	if c == nil {
		return 0
	}
	return *c
}

// colorConvert converts a color to another space. Missing components become 0,
// unless they're carried forward to an analogous component.
func colorConvert(c cssColor, space string) cssColor {
	if c.space == space {
		return c
	}
	var known colorVector
	for i := range known {
		known[i] = colorOr0(c.coords[i])
	}
	result := cssColor{space: space, alpha: c.alpha}
	for i, v := range colorFromXYZ(space, colorToXYZ(c.space, known)) {
		if v == v {
			result.coords[i] = ptr(v)
		}
	}
	from, to := colorAnalogous(c.space), colorAnalogous(space)
	for i := range c.coords {
		if c.coords[i] != nil || from[i] == "" {
			continue
		}
		for j := range to {
			if to[j] == from[i] {
				result.coords[j] = nil
				break
			}
		}
	}
	return result
}

// toRGBA converts a color to sRGB, clipped to its gamut.
func toRGBA(c cssColor) rgba {
	srgb := colorConvert(c, "srgb")
	var result rgba
	for i := range srgb.coords {
		result[i] = min(max(colorOr0(srgb.coords[i]), 0), 1) * 255
	}
	result[3] = min(max(colorOr0(srgb.alpha), 0), 1)
	return result
}

// Parsing.

func colorSignificant(nodes []*cssNode) []*cssNode {
	result := make([]*cssNode, 0, len(nodes))
	for _, node := range nodes {
		if node.typ != "space" && node.typ != "comment" {
			result = append(result, node)
		}
	}
	return result
}

func colorIsComma(node *cssNode) bool { return node.typ == "div" && node.value == "," }
func colorIsSlash(node *cssNode) bool { return node.typ == "div" && node.value == "/" }

// colorIsWord is whether a node is a word, in any case.
func colorIsWord(node *cssNode, word string) bool {
	return node.typ == "word" && valuesLower(node.value) == word
}

// colorSplitArguments splits the arguments of a function at commas.
func colorSplitArguments(node *cssNode) [][]*cssNode {
	args := [][]*cssNode{nil}
	for _, child := range node.nodes {
		if child.typ == "space" || child.typ == "comment" {
			continue
		}
		if colorIsComma(child) {
			args = append(args, nil)
		} else {
			args[len(args)-1] = append(args[len(args)-1], child)
		}
	}
	return args
}

type colorChannel struct {
	percent float64 // The value of 100%, or 0 if percentages aren't allowed.
	hue     bool
}

type colorKeywords map[string]float64

var colorAngleUnits = map[string]float64{"": 1, "deg": 1, "grad": 0.9, "rad": 57.29577951308232, "turn": 360}

// colorParseNumber parses a number, percentage or angle.
func colorParseNumber(value string, channel colorChannel) (n float64, ok bool) {
	number, unit, ok := cssUnit(value)
	if !ok {
		return 0, false
	}
	n = toNumber(number)
	if !isFinite(n) {
		return 0, false
	}
	unit = valuesLower(unit)
	if unit == "%" {
		return n / 100 * channel.percent, channel.percent != 0
	}
	if channel.hue {
		factor, ok := colorAngleUnits[unit]
		return n * factor, ok
	}
	return n, unit == ""
}

// colorEvaluate evaluates calc() and other math functions in channels, with the
// channel keywords of relative colors.
func colorEvaluate(node *cssNode, channel colorChannel, keywords colorKeywords) (n float64, ok bool) {
	if node.typ == "word" {
		lower := valuesLower(node.value)
		if n, ok := keywords[lower]; ok {
			return n, true
		}
		switch lower {
		case "pi":
			return math.Pi, true
		case "e":
			return math.E, true
		}
		return colorParseNumber(node.value, channel)
	}
	if node.typ != "function" {
		return 0, false
	}
	split := colorSplitArguments(node)
	args := make([]float64, len(split))
	for i, tokens := range split {
		if args[i], ok = colorEvaluateSum(tokens, channel, keywords); !ok {
			return 0, false
		}
	}
	switch valuesLower(node.value) {
	case "", "calc":
		return args[0], len(args) == 1
	case "min":
		n = args[0]
		for _, arg := range args {
			n = min(n, arg)
		}
		return n, true
	case "max":
		n = args[0]
		for _, arg := range args {
			n = max(n, arg)
		}
		return n, true
	case "clamp":
		if len(args) == 3 {
			return max(args[0], min(args[1], args[2])), true
		}
	}
	return 0, false
}

// colorEvaluateSum evaluates `a + b - c * d / e`, with the usual precedence.
func colorEvaluateSum(tokens []*cssNode, channel colorChannel, keywords colorKeywords) (float64, bool) {
	sum, sign, product := 0.0, 1.0, 0.0
	hasProduct := false
	operator := byte('*') // 0 after a number.
	for _, token := range tokens {
		var op byte
		if colorIsSlash(token) {
			op = '/'
		} else if token.typ == "word" && (token.value == "*" || token.value == "+" || token.value == "-") {
			op = token.value[0]
		}
		if op == 0 {
			n, ok := colorEvaluate(token, channel, keywords)
			switch {
			case !ok:
				return 0, false
			case !hasProduct:
				product, hasProduct = n, true
			case operator == '*':
				product *= n
			case operator == '/':
				product /= n
			default:
				return 0, false
			}
			operator = 0
			continue
		}
		if !hasProduct || operator != 0 {
			return 0, false
		}
		if op == '*' || op == '/' {
			operator = op
			continue
		}
		sum += float64(sign * product)
		sign = 1
		if op == '-' {
			sign = -1
		}
		hasProduct, operator = false, '*'
	}
	if !hasProduct || operator != 0 {
		return 0, false
	}
	return sum + float64(sign*product), true
}

// colorParseChannel parses a channel. It returns nil for `none`.
func colorParseChannel(node *cssNode, channel colorChannel, keywords colorKeywords, legacy bool) (value *float64, ok bool) {
	if colorIsWord(node, "none") {
		return nil, !legacy
	}
	if node.typ == "function" && node.value == "" {
		return nil, false
	}
	n, ok := colorEvaluate(node, channel, keywords)
	if !ok || !isFinite(n) {
		return nil, false
	}
	return &n, true
}

type colorLayout struct {
	space    string
	channels [3]colorChannel
	// names are the channel keywords of relative colors.
	names [3]string
	// scale converts parsed channel values to the coordinates of the space.
	scale       float64
	allowLegacy bool
	// clampLightness is the maximum of the first component, or 0.
	clampLightness float64
	clampChroma    bool
	normalizeHue   bool // of the first component
}

func (l *colorLayout) clamp(c *[3]*float64) {
	change := func(i int, f func(float64) float64) {
		if c[i] != nil {
			c[i] = ptr(f(*c[i]))
		}
	}
	if l.clampLightness != 0 {
		change(0, func(v float64) float64 { return min(max(v, 0), l.clampLightness) })
	}
	if l.clampChroma {
		change(1, func(v float64) float64 { return max(v, 0) })
		change(2, colorNormalizeHue)
	}
	if l.normalizeHue {
		change(0, colorNormalizeHue)
	}
	if l.space == "srgb" {
		for i := range c {
			change(i, func(v float64) float64 { return min(max(v, 0), 1) })
		}
	}
}

var colorLayouts = colorNewLayouts()

func colorNewLayouts() map[string]*colorLayout {
	percent := func(p float64) colorChannel { return colorChannel{percent: p} }
	hue := colorChannel{hue: true}
	layouts := map[string]*colorLayout{
		"rgb": {space: "srgb", channels: [3]colorChannel{percent(255), percent(255), percent(255)},
			names: [3]string{"r", "g", "b"}, scale: 255, allowLegacy: true},
		"hsl": {space: "hsl", channels: [3]colorChannel{hue, percent(100), percent(100)},
			names: [3]string{"h", "s", "l"}, scale: 1, allowLegacy: true, normalizeHue: true},
		"hwb": {space: "hwb", channels: [3]colorChannel{hue, percent(100), percent(100)},
			names: [3]string{"h", "w", "b"}, scale: 1, normalizeHue: true},
		"lab": {space: "lab", channels: [3]colorChannel{percent(100), percent(125), percent(125)},
			names: [3]string{"l", "a", "b"}, scale: 1, clampLightness: 100},
		"lch": {space: "lch", channels: [3]colorChannel{percent(100), percent(150), hue},
			names: [3]string{"l", "c", "h"}, scale: 1, clampLightness: 100, clampChroma: true},
		"oklab": {space: "oklab", channels: [3]colorChannel{percent(1), percent(0.4), percent(0.4)},
			names: [3]string{"l", "a", "b"}, scale: 1, clampLightness: 1},
		"oklch": {space: "oklch", channels: [3]colorChannel{percent(1), percent(0.4), hue},
			names: [3]string{"l", "c", "h"}, scale: 1, clampLightness: 1, clampChroma: true},
	}
	layouts["rgba"] = layouts["rgb"]
	layouts["hsla"] = layouts["hsl"]
	return layouts
}

// colorPredefinedSpace returns the space of color(), or "".
func colorPredefinedSpace(name string) string {
	switch name {
	case "srgb", "srgb-linear", "display-p3", "a98-rgb", "prophoto-rgb", "rec2020", "xyz-d65", "xyz-d50":
		return name
	case "xyz":
		return "xyz-d65"
	}
	return ""
}

// colorParseRelative splits `[from <color>] channels... [/ alpha]` of a color
// function.
func colorParseRelative(node *cssNode, currentColor string) (origin *cssColor, tokens []*cssNode, legacy, ok bool) {
	tokens = colorSignificant(node.nodes)
	if len(tokens) > 0 && colorIsWord(tokens[0], "from") {
		if len(tokens) > 1 {
			origin = colorParseNode(tokens[1], currentColor)
		}
		if origin == nil {
			return nil, nil, false, false
		}
		return origin, tokens[2:], false, true
	}
	for _, token := range tokens {
		legacy = legacy || colorIsComma(token)
	}
	if !legacy {
		return nil, tokens, false, true
	}
	// The legacy syntax separates all channels with commas.
	var values []*cssNode
	for i, token := range tokens {
		if i%2 == 0 {
			values = append(values, token)
		} else if !colorIsComma(token) {
			return nil, nil, false, false
		}
	}
	return nil, values, true, true
}

func colorParseChannels(tokens []*cssNode, layout *colorLayout, origin *cssColor, legacy bool) *cssColor {
	var keywords colorKeywords
	alpha := ptr(1.0)
	if origin != nil {
		converted := colorConvert(*origin, layout.space)
		keywords = colorKeywords{}
		for i, name := range layout.names {
			keywords[name] = colorOr0(converted.coords[i]) * layout.scale
		}
		alpha = ptr(colorOr0(converted.alpha))
		keywords["alpha"] = *alpha
	}

	channels := tokens
	var alphaToken *cssNode
	if legacy {
		if len(tokens) == 4 {
			channels, alphaToken = tokens[:3], tokens[3]
		}
	} else {
		for i, token := range tokens {
			if colorIsSlash(token) {
				if i != len(tokens)-2 {
					return nil
				}
				channels, alphaToken = tokens[:i], tokens[i+1]
				break
			}
		}
	}
	if len(channels) != 3 {
		return nil
	}

	result := &cssColor{space: layout.space}
	for i, token := range channels {
		value, ok := colorParseChannel(token, layout.channels[i], keywords, legacy)
		if !ok {
			return nil
		}
		if value != nil {
			result.coords[i] = ptr(*value / layout.scale)
		}
	}
	if alphaToken != nil {
		var ok bool
		if alpha, ok = colorParseChannel(alphaToken, colorChannel{percent: 1}, keywords, legacy); !ok {
			return nil
		}
	}
	if alpha != nil {
		result.alpha = ptr(min(max(*alpha, 0), 1))
	}
	layout.clamp(&result.coords)
	return result
}

// colorParseFunction parses `color([from <color>] <space> channels... [/ alpha])`.
func colorParseFunction(node *cssNode, currentColor string) *cssColor {
	origin, tokens, legacy, ok := colorParseRelative(node, currentColor)
	if !ok || legacy || len(tokens) == 0 || tokens[0].typ != "word" {
		return nil
	}
	space := colorPredefinedSpace(valuesLower(tokens[0].value))
	if space == "" {
		return nil
	}
	channel := colorChannel{percent: 1}
	layout := &colorLayout{
		space:    space,
		channels: [3]colorChannel{channel, channel, channel},
		names:    [3]string{"r", "g", "b"},
		scale:    1,
	}
	if strings.HasPrefix(space, "xyz") {
		layout.names = [3]string{"x", "y", "z"}
	}
	return colorParseChannels(tokens[1:], layout, origin, false)
}

// colorParseMix parses and computes color-mix().
func colorParseMix(node *cssNode, currentColor string) *cssColor {
	args := colorSplitArguments(node)
	method := &interpolationMethod{"oklab", "shorter"}
	if first := args[0]; len(first) > 0 && colorIsWord(first[0], "in") {
		args = args[1:]
		tokens := make([]string, len(first))
		for i, token := range first {
			if token.typ == "word" {
				tokens[i] = token.value
			}
		}
		if method = parseInterpolationMethod(tokens); method == nil {
			return nil
		}
	}
	if len(args) != 2 {
		return nil
	}

	var colors [2]*cssColor
	var percents [2]*float64
	for i, tokens := range args {
		if len(tokens) != 1 && len(tokens) != 2 {
			return nil
		}
		for _, token := range tokens {
			var percent float64
			ok := false
			if token.typ == "word" && strings.HasSuffix(token.value, "%") {
				percent, ok = colorParseNumber(token.value, colorChannel{percent: 100})
			} else if token.typ == "function" {
				switch valuesLower(token.value) {
				case "calc", "min", "max", "clamp":
					percent, ok = colorEvaluate(token, colorChannel{percent: 100}, nil)
				}
			}
			if ok {
				if percents[i] != nil {
					return nil
				}
				percents[i] = &percent
				continue
			}
			if colors[i] != nil {
				return nil
			}
			if colors[i] = colorParseNode(token, currentColor); colors[i] == nil {
				return nil
			}
		}
		if colors[i] == nil || percents[i] != nil && (*percents[i] < 0 || *percents[i] > 100) {
			return nil
		}
	}

	p1, p2 := 50.0, 50.0
	switch {
	case percents[0] != nil && percents[1] != nil:
		p1, p2 = *percents[0], *percents[1]
	case percents[0] != nil:
		p1 = *percents[0]
		p2 = 100 - p1
	case percents[1] != nil:
		p2 = *percents[1]
		p1 = 100 - p2
	}
	sum := p1 + p2
	if sum == 0 {
		return nil
	}
	mixed := colorInterpolate(*colors[0], *colors[1], p2/sum, *method)
	// Percentages that add up to less than 100% make the result transparent.
	if sum < 100 && mixed.alpha != nil {
		mixed.alpha = ptr(*mixed.alpha * (sum / 100))
	}
	return &mixed
}

// colorInterpolate interpolates two colors with premultiplied alpha, t from 0
// to 1. See https://www.w3.org/TR/css-color-4/#interpolation.
func colorInterpolate(colorA, colorB cssColor, t float64, method interpolationMethod) cssColor {
	a, b := colorConvert(colorA, method.space), colorConvert(colorB, method.space)
	hueIndex := colorHueIndex(method.space)

	// Missing components take the value of the other color. They're nil if
	// they're missing in both.
	fill := func(x, y **float64) {
		if *x == nil {
			*x = *y
		} else if *y == nil {
			*y = *x
		}
	}
	fill(&a.alpha, &b.alpha)
	for i := range a.coords {
		fill(&a.coords[i], &b.coords[i])
	}

	if hueIndex >= 0 && a.coords[hueIndex] != nil {
		h1, h2 := *a.coords[hueIndex], *b.coords[hueIndex]
		diff := h2 - h1
		switch method.hue {
		case "shorter":
			if diff > 180 {
				h1 += 360
			} else if diff < -180 {
				h2 += 360
			}
		case "longer":
			if diff > 0 && diff < 180 {
				h1 += 360
			} else if diff > -180 && diff <= 0 {
				h2 += 360
			}
		case "increasing":
			if diff < 0 {
				h2 += 360
			}
		default:
			if diff > 0 {
				h1 += 360
			}
		}
		a.coords[hueIndex], b.coords[hueIndex] = &h1, &h2
	}

	result := cssColor{space: method.space}
	if a.alpha != nil {
		result.alpha = ptr(*a.alpha + float64((*b.alpha-*a.alpha)*t))
	}
	for i := range a.coords {
		if a.coords[i] == nil {
			continue
		}
		c, d := *a.coords[i], *b.coords[i]
		var mixed float64
		if i == hueIndex || result.alpha == nil {
			mixed = c + float64((d-c)*t)
		} else {
			start := float64(c * *a.alpha)
			mixed = start + float64((float64(d**b.alpha)-start)*t)
			if *result.alpha != 0 {
				mixed /= *result.alpha
			}
		}
		if i == hueIndex {
			mixed = colorNormalizeHue(mixed)
		}
		result.coords[i] = &mixed
	}
	return result
}

// mixColors interpolates two colors, t from 0 to 1. Colors out of the sRGB
// gamut are clipped after they're interpolated. The default method is sRGB.
func mixColors(a, b cssColor, t float64, method *interpolationMethod) rgba {
	if method == nil {
		method = &interpolationMethod{"srgb", "shorter"}
	}
	return toRGBA(colorInterpolate(a, b, t, *method))
}

// parseInterpolationMethod parses `in <space> [<hue-method> hue]`, the tokens of
// a color interpolation method. It returns nil if they're invalid.
func parseInterpolationMethod(tokens []string) *interpolationMethod {
	if len(tokens) != 2 && len(tokens) != 4 || valuesLower(tokens[0]) != "in" {
		return nil
	}
	name := valuesLower(tokens[1])
	space := colorPredefinedSpace(name)
	if layout := colorLayouts[name]; layout != nil {
		space = layout.space
	}
	if space == "" {
		return nil
	}
	if len(tokens) == 2 {
		return &interpolationMethod{space, "shorter"}
	}
	if colorHueIndex(space) >= 0 && valuesLower(tokens[3]) == "hue" {
		switch hue := valuesLower(tokens[2]); hue {
		case "shorter", "longer", "increasing", "decreasing":
			return &interpolationMethod{space, hue}
		}
	}
	return nil
}

func colorIsAlphanumeric(s string) bool {
	for i := 0; i < len(s); i++ {
		if !valuesIsWord(s[i]) || s[i] == '_' {
			return false
		}
	}
	return s != ""
}

func colorParseNode(node *cssNode, currentColor string) *cssColor {
	if node == nil {
		return nil
	}
	if node.typ == "word" {
		lower := valuesLower(node.value)
		switch lower {
		case "transparent":
			return &cssColor{"srgb", [3]*float64{ptr(0.0), ptr(0.0), ptr(0.0)}, ptr(0.0)}
		case "currentcolor":
			if currentColor == "" || valuesLower(currentColor) == "currentcolor" {
				return nil
			}
			return colorParseString(currentColor, "")
		}
		if !colorIsAlphanumeric(strings.TrimPrefix(lower, "#")) {
			return nil
		}
		parsed := cssColorParse(lower)
		if parsed == nil || parsed.typ != "rgb" {
			return nil
		}
		color := &cssColor{space: "srgb", alpha: &parsed.alpha}
		for i, c := range parsed.values {
			color.coords[i] = ptr(c / 255)
		}
		return color
	}
	if node.typ != "function" {
		return nil
	}
	name := valuesLower(node.value)
	switch name {
	case "color":
		return colorParseFunction(node, currentColor)
	case "color-mix":
		return colorParseMix(node, currentColor)
	case "light-dark":
		// Without `color-scheme`, the light color is used.
		args := colorSplitArguments(node)
		if len(args) != 2 || len(args[0]) != 1 || len(args[1]) != 1 {
			return nil
		}
		return colorParseNode(args[0][0], currentColor)
	}
	layout := colorLayouts[name]
	if layout == nil {
		return nil
	}
	origin, tokens, legacy, ok := colorParseRelative(node, currentColor)
	if !ok || legacy && !layout.allowLegacy {
		return nil
	}
	return colorParseChannels(tokens, layout, origin, legacy)
}

func colorParseString(value, currentColor string) *cssColor {
	nodes := colorSignificant(parseValue(jsTrim(value)))
	if len(nodes) != 1 {
		return nil
	}
	return colorParseNode(nodes[0], currentColor)
}

// parseCSSColor parses a color. It returns nil if the value isn't a color. An
// empty currentColor is undefined.
func parseCSSColor(value, currentColor string) *cssColor {
	return colorParseString(value, currentColor)
}

// parseColor parses a color to sRGB. Out of gamut colors are clipped. It returns
// nil if the value isn't a color.
func parseColor(value, currentColor string) *rgba {
	color := parseCSSColor(value, currentColor)
	if color == nil {
		return nil
	}
	return ptr(toRGBA(*color))
}

func isColor(value string) bool { return parseCSSColor(value, "#000") != nil }

func serializeColor(c rgba) string {
	channels := numStr(jsRound(c[0])) + "," + numStr(jsRound(c[1])) + "," + numStr(jsRound(c[2]))
	if c[3] == 1 {
		return "rgb(" + channels + ")"
	}
	return "rgba(" + channels + "," + numStr(jsRound(c[3]*1000)/1000) + ")"
}

var colorLegacyNumber = regexp.MustCompile(`^[+-]?(?:\d*\.)?\d+(?:[eE][+-]?\d+)?%?$`)

// colorNeedsConversion is whether SVG renderers may not support a color
// function. Of rgb() and hsl(), only the comma separated syntax of CSS Color 3
// is kept.
func colorNeedsConversion(node *cssNode) bool {
	switch valuesLower(node.value) {
	case "hwb", "lab", "lch", "oklab", "oklch", "color", "color-mix", "light-dark":
		return true
	case "rgb", "rgba", "hsl", "hsla":
	default:
		return false
	}
	tokens := colorSignificant(node.nodes)
	if len(tokens) != 5 && len(tokens) != 7 {
		return true
	}
	for i, token := range tokens {
		if i%2 == 1 && !colorIsComma(token) ||
			i%2 == 0 && !(token.typ == "word" && colorLegacyNumber.MatchString(token.value)) {
			return true
		}
	}
	return false
}

// colorHasNonLegacy is whether a gradient has a color that isn't in a legacy
// syntax (hex colors, named colors, rgb(), hsl() and hwb()), so it's
// interpolated in Oklab.
func colorHasNonLegacy(node *cssNode) bool {
	found := false
	walkValue(node.nodes, func(child *cssNode, _ int, _ []*cssNode) bool {
		if found || child.typ != "function" {
			return !found
		}
		switch valuesLower(child.value) {
		case "url":
			return false
		case "lab", "lch", "oklab", "oklch", "color", "color-mix":
			found = true
		case "rgb", "rgba", "hsl", "hsla", "hwb":
			tokens := colorSignificant(child.nodes)
			found = len(tokens) > 0 && colorIsWord(tokens[0], "from")
			return false
		}
		return true
	})
	return found
}

// colorAddInterpolationMethod adds `in oklab` to a gradient with colors that
// aren't in a legacy syntax and without an interpolation method, because they're
// converted to rgb(). It returns whether it did.
// See https://www.w3.org/TR/css-images-4/#linear-gradient-syntax.
func colorAddInterpolationMethod(node *cssNode) bool {
	comma := -1
	for i, child := range node.nodes {
		if colorIsComma(child) {
			comma = i
			break
		}
	}
	if comma < 0 {
		return false
	}
	first := colorSignificant(node.nodes[:comma])
	for _, token := range first {
		if colorIsWord(token, "in") {
			return false
		}
	}
	if !colorHasNonLegacy(node) {
		return false
	}
	method := &cssNode{typ: "word", value: "in oklab"}
	nodes := make([]*cssNode, 0, len(node.nodes)+2)
	if len(first) > 0 && colorParseNode(first[0], "#000") != nil {
		// The first argument is a color stop.
		nodes = append(nodes, method, &cssNode{typ: "div", value: ",", after: " "})
		nodes = append(nodes, node.nodes...)
	} else {
		nodes = append(nodes, node.nodes[:comma]...)
		nodes = append(nodes, &cssNode{typ: "space", value: " "}, method)
		nodes = append(nodes, node.nodes[comma:]...)
	}
	node.nodes = nodes
	return true
}

var colorMaybeConverted = regexp.MustCompile(
	`(?:` + valuesFold("hwb|lab|lch|oklab|oklch|color|color-mix|light-dark|rgba?|hsla?") + `)\(`)

// convertColors converts the colors in a CSS value that SVG renderers may not
// support, like oklch() and color-mix(), to rgb() and rgba(). onConvert, if it's
// not nil, receives each converted color with its original value.
func convertColors(value, currentColor string, onConvert func(converted, original string)) string {
	if !strings.Contains(value, "(") || !colorMaybeConverted.MatchString(value) {
		return value
	}
	nodes := parseValue(value)
	changed := false
	walkValue(nodes, func(node *cssNode, _ int, _ []*cssNode) bool {
		if node.typ != "function" {
			return true
		}
		switch strings.TrimPrefix(valuesLower(node.value), "repeating-") {
		case "url":
			if len(node.value) == len("url") {
				return false
			}
		case "linear-gradient", "radial-gradient", "conic-gradient":
			// Colors in gradients are converted when the gradient is drawn, with
			// the colors out of the sRGB gamut interpolated before they're clipped.
			if colorAddInterpolationMethod(node) {
				changed = true
			}
			return false
		}
		if !colorNeedsConversion(node) {
			return true
		}
		color := colorParseNode(node, currentColor)
		if color == nil {
			return false
		}
		converted := serializeColor(toRGBA(*color))
		if onConvert != nil {
			onConvert(converted, stringifyValue(node))
		}
		*node = cssNode{typ: "word", value: converted}
		changed = true
		return false
	})
	if !changed {
		return value
	}
	return stringifyValue(nodes...)
}
