// SPDX-License-Identifier: MIT
// Derived from twrnc 3.4.0 (MIT License, Copyright (c) Jared Henderson):
// dist/esm/*.js, for the platform `web`.

package engine

import (
	"math"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// The parser is ported bug for bug: e.g. a utility that isn't valid for a prefix
// is tried without it, and utilities with a prefix aren't ordered after others
// once the same utility was used without one.

type twKind int

const (
	twNull twKind = iota
	twComplete
	// twDependent styles depend on the other classes.
	twDependent
	// twOrdered styles have a prefix, and are applied after the others.
	twOrdered
)

// twStyle is the style of a utility.
type twStyle struct {
	kind     twKind
	style    *Obj             // twComplete
	complete func(style *Obj) // twDependent
	order    int              // twOrdered
	inner    *twStyle         // twOrdered
}

func twCompleteStyle(kv ...any) *twStyle { return &twStyle{kind: twComplete, style: obj(kv...)} }

func twFontVariant(name string) *twStyle {
	return &twStyle{kind: twDependent, complete: func(style *Obj) {
		variants, _ := style.Get("fontVariant").([]any)
		style.Set("fontVariant", append(slices.Clip(variants), name))
	}}
}

// twDefaultStyles are the utilities that aren't parsed. The box shadows are the
// ones of Satori's plugin, see src/handler/tailwind.ts.
var twDefaultStyles = map[string]*twStyle{
	"aspect-square":        twCompleteStyle("aspectRatio", 1.0),
	"aspect-video":         twCompleteStyle("aspectRatio", 16.0/9.0),
	"items-center":         twCompleteStyle("alignItems", "center"),
	"items-start":          twCompleteStyle("alignItems", "flex-start"),
	"items-end":            twCompleteStyle("alignItems", "flex-end"),
	"items-baseline":       twCompleteStyle("alignItems", "baseline"),
	"items-stretch":        twCompleteStyle("alignItems", "stretch"),
	"justify-start":        twCompleteStyle("justifyContent", "flex-start"),
	"justify-end":          twCompleteStyle("justifyContent", "flex-end"),
	"justify-center":       twCompleteStyle("justifyContent", "center"),
	"justify-between":      twCompleteStyle("justifyContent", "space-between"),
	"justify-around":       twCompleteStyle("justifyContent", "space-around"),
	"justify-evenly":       twCompleteStyle("justifyContent", "space-evenly"),
	"content-start":        twCompleteStyle("alignContent", "flex-start"),
	"content-end":          twCompleteStyle("alignContent", "flex-end"),
	"content-between":      twCompleteStyle("alignContent", "space-between"),
	"content-around":       twCompleteStyle("alignContent", "space-around"),
	"content-stretch":      twCompleteStyle("alignContent", "stretch"),
	"content-center":       twCompleteStyle("alignContent", "center"),
	"self-auto":            twCompleteStyle("alignSelf", "auto"),
	"self-start":           twCompleteStyle("alignSelf", "flex-start"),
	"self-end":             twCompleteStyle("alignSelf", "flex-end"),
	"self-center":          twCompleteStyle("alignSelf", "center"),
	"self-stretch":         twCompleteStyle("alignSelf", "stretch"),
	"self-baseline":        twCompleteStyle("alignSelf", "baseline"),
	"direction-inherit":    twCompleteStyle("direction", "inherit"),
	"direction-ltr":        twCompleteStyle("direction", "ltr"),
	"direction-rtl":        twCompleteStyle("direction", "rtl"),
	"hidden":               twCompleteStyle("display", "none"),
	"flex":                 twCompleteStyle("display", "flex"),
	"flex-row":             twCompleteStyle("flexDirection", "row"),
	"flex-row-reverse":     twCompleteStyle("flexDirection", "row-reverse"),
	"flex-col":             twCompleteStyle("flexDirection", "column"),
	"flex-col-reverse":     twCompleteStyle("flexDirection", "column-reverse"),
	"flex-wrap":            twCompleteStyle("flexWrap", "wrap"),
	"flex-wrap-reverse":    twCompleteStyle("flexWrap", "wrap-reverse"),
	"flex-nowrap":          twCompleteStyle("flexWrap", "nowrap"),
	"flex-auto":            twCompleteStyle("flexGrow", 1.0, "flexShrink", 1.0, "flexBasis", "auto"),
	"flex-initial":         twCompleteStyle("flexGrow", 0.0, "flexShrink", 1.0, "flexBasis", "auto"),
	"flex-none":            twCompleteStyle("flexGrow", 0.0, "flexShrink", 0.0, "flexBasis", "auto"),
	"overflow-hidden":      twCompleteStyle("overflow", "hidden"),
	"overflow-visible":     twCompleteStyle("overflow", "visible"),
	"overflow-scroll":      twCompleteStyle("overflow", "scroll"),
	"absolute":             twCompleteStyle("position", "absolute"),
	"relative":             twCompleteStyle("position", "relative"),
	"italic":               twCompleteStyle("fontStyle", "italic"),
	"not-italic":           twCompleteStyle("fontStyle", "normal"),
	"oldstyle-nums":        twFontVariant("oldstyle-nums"),
	"small-caps":           twFontVariant("small-caps"),
	"lining-nums":          twFontVariant("lining-nums"),
	"tabular-nums":         twFontVariant("tabular-nums"),
	"proportional-nums":    twFontVariant("proportional-nums"),
	"font-thin":            twCompleteStyle("fontWeight", "100"),
	"font-100":             twCompleteStyle("fontWeight", "100"),
	"font-extralight":      twCompleteStyle("fontWeight", "200"),
	"font-200":             twCompleteStyle("fontWeight", "200"),
	"font-light":           twCompleteStyle("fontWeight", "300"),
	"font-300":             twCompleteStyle("fontWeight", "300"),
	"font-normal":          twCompleteStyle("fontWeight", "normal"),
	"font-400":             twCompleteStyle("fontWeight", "400"),
	"font-medium":          twCompleteStyle("fontWeight", "500"),
	"font-500":             twCompleteStyle("fontWeight", "500"),
	"font-semibold":        twCompleteStyle("fontWeight", "600"),
	"font-600":             twCompleteStyle("fontWeight", "600"),
	"font-bold":            twCompleteStyle("fontWeight", "bold"),
	"font-700":             twCompleteStyle("fontWeight", "700"),
	"font-extrabold":       twCompleteStyle("fontWeight", "800"),
	"font-800":             twCompleteStyle("fontWeight", "800"),
	"font-black":           twCompleteStyle("fontWeight", "900"),
	"font-900":             twCompleteStyle("fontWeight", "900"),
	"include-font-padding": twCompleteStyle("includeFontPadding", true),
	"remove-font-padding":  twCompleteStyle("includeFontPadding", false),
	"max-w-none":           twCompleteStyle("maxWidth", "99999%"),
	"text-left":            twCompleteStyle("textAlign", "left"),
	"text-center":          twCompleteStyle("textAlign", "center"),
	"text-right":           twCompleteStyle("textAlign", "right"),
	"text-justify":         twCompleteStyle("textAlign", "justify"),
	"text-auto":            twCompleteStyle("textAlign", "auto"),
	"underline":            twCompleteStyle("textDecorationLine", "underline"),
	"line-through":         twCompleteStyle("textDecorationLine", "line-through"),
	"no-underline":         twCompleteStyle("textDecorationLine", "none"),
	"uppercase":            twCompleteStyle("textTransform", "uppercase"),
	"lowercase":            twCompleteStyle("textTransform", "lowercase"),
	"capitalize":           twCompleteStyle("textTransform", "capitalize"),
	"normal-case":          twCompleteStyle("textTransform", "none"),
	"w-auto":               twCompleteStyle("width", "auto"),
	"h-auto":               twCompleteStyle("height", "auto"),

	"shadow-sm":    twCompleteStyle("boxShadow", "0 1px 2px 0 rgb(0 0 0 / 0.05)"),
	"shadow":       twCompleteStyle("boxShadow", "0 1px 3px 0 rgb(0 0 0 / 0.1), 0 1px 2px -1px rgb(0 0 0 / 0.1)"),
	"shadow-md":    twCompleteStyle("boxShadow", "0 4px 6px -1px rgb(0 0 0 / 0.1), 0 2px 4px -2px rgb(0 0 0 / 0.1)"),
	"shadow-lg":    twCompleteStyle("boxShadow", "0 10px 15px -3px rgb(0 0 0 / 0.1), 0 4px 6px -4px rgb(0 0 0 / 0.1)"),
	"shadow-xl":    twCompleteStyle("boxShadow", "0 20px 25px -5px rgb(0 0 0 / 0.1), 0 8px 10px -6px rgb(0 0 0 / 0.1)"),
	"shadow-2xl":   twCompleteStyle("boxShadow", "0 25px 50px -12px rgb(0 0 0 / 0.25)"),
	"shadow-inner": twCompleteStyle("boxShadow", "inset 0 2px 4px 0 rgb(0 0 0 / 0.05)"),
	"shadow-none":  twCompleteStyle("boxShadow", "0 0 #0000"),
}

// tailwind is an instance of twrnc with a configuration and dimensions. It's
// used by one render.
type tailwind struct {
	theme         *twTheme
	width, height float64 // NaN = not set
	unknown       func(class string)
	screens       map[string]twScreen
	utilities     map[string]*twStyle // the cache of utilities
	styles        map[string]*Obj     // the cache of sets of classes
}

func newTailwind(config *Obj, width, height float64, unknown func(class string)) *tailwind {
	t := &tailwind{
		theme:     newTwTheme(config),
		width:     width,
		height:    height,
		unknown:   unknown,
		utilities: map[string]*twStyle{},
		styles:    map[string]*Obj{},
	}
	t.screens = twScreens(t.theme.section("screens"))
	return t
}

func (t *tailwind) cached(utility string) *twStyle {
	if style := t.utilities[utility]; style != nil {
		return style
	}
	return twDefaultStyles[utility]
}

// style returns the style of classes. It must not be modified.
func (t *tailwind) style(classes string) *Obj {
	var utilities []string
	seen := map[string]bool{}
	for _, utility := range strings.FieldsFunc(classes, isJSSpaceRune) {
		if !seen[utility] {
			seen[utility] = true
			utilities = append(utilities, utility)
		}
	}
	joined := strings.Join(utilities, " ")
	if style := t.styles[joined]; style != nil {
		return style
	}

	resolved := &Obj{}
	var dependents, ordered []*twStyle
	for _, utility := range utilities {
		style := t.parse(utility)
		switch style.kind {
		case twComplete:
			resolved.Assign(style.style)
			t.utilities[utility] = style
		case twDependent:
			dependents = append(dependents, style)
		case twOrdered:
			ordered = append(ordered, style)
		case twNull:
			t.utilities[utility] = style
		}
	}
	slices.SortStableFunc(ordered, func(a, b *twStyle) int { return a.order - b.order })
	for _, style := range ordered {
		switch style.inner.kind {
		case twComplete:
			resolved.Assign(style.inner.style)
		case twDependent:
			dependents = append(dependents, style.inner)
		}
	}
	if len(dependents) > 0 {
		for _, dependent := range dependents {
			dependent.complete(resolved)
		}
		for _, key := range resolved.Keys() {
			if strings.HasPrefix(key, "__opacity_") {
				resolved.Delete(key)
			}
		}
	}
	t.styles[joined] = resolved
	return resolved
}

// twScreen is a breakpoint. Its order is its position among the others.
type twScreen struct {
	min, max float64
	order    int
}

func twScreens(section *Obj) map[string]twScreen {
	type namedScreen struct {
		name string
		twScreen
	}
	var screens []namedScreen
	if section != nil {
		for _, e := range section.entries {
			screen := twScreen{max: math.Inf(1)}
			minimum, maximum := e.val, any(nil)
			if _, ok := minimum.(string); !ok {
				values, _ := e.val.(*Obj)
				minimum, maximum = values.Get("min"), values.Get("max")
			}
			if truthy(minimum) {
				if px, ok := twToPx(str(minimum)); ok {
					screen.min = px
				}
			}
			if truthy(maximum) {
				if px, ok := twToPx(str(maximum)); ok {
					screen.max = px
				}
			}
			screens = append(screens, namedScreen{e.key, screen})
		}
	}
	slices.SortStableFunc(screens, func(a, b namedScreen) int {
		x, y := a.max, b.max
		if math.IsInf(x, 1) || math.IsInf(y, 1) {
			x, y = a.min, b.min
		}
		switch {
		case x < y:
			return -1
		case x > y:
			return 1
		}
		return 0
	})
	result := make(map[string]twScreen, len(screens))
	for i, screen := range screens {
		screen.order = i
		result[screen.name] = screen.twScreen
	}
	return result
}

// --- helpers.js

// twNoUnit is the unit of numbers without one.
const twNoUnit = ""

type twContext struct {
	fractions, isNegative bool
	device                *tailwind
}

func parseTwNumber(value string, fractions bool) (number float64, unit string, ok bool) {
	if fractions && strings.Contains(value, "/") {
		parts := strings.SplitN(value, "/", 3)
		numerator, _, ok := parseTwNumber(parts[0], false)
		denominator, unit, ok2 := parseTwNumber(parts[1], false)
		return numerator / denominator, unit, ok && ok2
	}
	number = parseFloat(value)
	if number != number {
		return 0, "", false
	}
	switch unit = twSuffix(value); unit {
	case twNoUnit, "rem", "px", "em", "%", "vw", "vh":
		return number, unit, true
	}
	return 0, "", false
}

// twSuffix returns the unit at the end of a value: lowercase letters or `%`.
func twSuffix(value string) string {
	if strings.HasSuffix(value, "%") {
		return "%"
	}
	i := len(value)
	for i > 0 && value[i-1] >= 'a' && value[i-1] <= 'z' {
		i--
	}
	if len(value)-i < 2 {
		return ""
	}
	return value[i:]
}

// parseTwValue is parseStyleVal: it returns a float64, a string, or nil.
func parseTwValue(value any, context twContext) any {
	if value == nil {
		return nil
	}
	number, unit, ok := parseTwNumber(str(value), context.fractions)
	if !ok {
		return nil
	}
	return toTwValue(number, unit, context)
}

func toTwValue(number float64, unit string, context twContext) any {
	sign := ternary(context.isNegative, -1.0, 1.0)
	switch unit {
	case "rem":
		return number * 16 * sign
	case "px", twNoUnit:
		return number * sign
	case "%":
		return ternary(context.isNegative, "-", "") + numStr(number) + "%"
	case "vw":
		if context.device != nil {
			return context.device.width * (number / 100)
		}
	case "vh":
		if context.device != nil {
			return context.device.height * (number / 100)
		}
	}
	return nil
}

func twToPx(value string) (px float64, ok bool) {
	number, unit, ok := parseTwNumber(value, false)
	switch {
	case ok && unit == "rem":
		return number * 16, true
	case ok && unit == "px":
		return number, true
	}
	return 0, false
}

// twStyleOf is getCompleteStyle.
func twStyleOf(prop string, value any, context twContext) *twStyle {
	if value = parseTwValue(value, context); value != nil {
		return twCompleteStyle(prop, value)
	}
	return nil
}

func twDirection(direction string) string {
	switch direction {
	case "t":
		return "Top"
	case "tr":
		return "TopRight"
	case "tl":
		return "TopLeft"
	case "b":
		return "Bottom"
	case "br":
		return "BottomRight"
	case "bl":
		return "BottomLeft"
	case "l":
		return "Left"
	case "r":
		return "Right"
	case "x":
		return "Horizontal"
	case "y":
		return "Vertical"
	}
	return "All"
}

func twTrimDash(s string) string { return strings.TrimPrefix(s, "-") }

var twDirectionPrefix = regexp.MustCompile(`^-(t|b|r|l|tr|tl|br|bl)(-|$)`)

// takeTwDirection is parseAndConsumeDirection: the direction is "" for all.
func takeTwDirection(fragment string) (rest, direction string) {
	if m := twDirectionPrefix.FindStringSubmatch(fragment); m != nil {
		return fragment[len(m[0]):], twDirection(m[1])
	}
	return fragment, ""
}

// twInner is value.slice(1, -1).
func twInner(value string) string {
	_, first := utf8.DecodeRuneInString(value)
	_, last := utf8.DecodeLastRuneInString(value)
	if first+last > len(value) {
		return ""
	}
	return value[first : len(value)-last]
}

// parseTwUnconfigured is parseUnconfigged: a value that isn't in the theme.
func parseTwUnconfigured(value string, context twContext) any {
	if strings.Contains(value, "/") {
		fractions := context
		fractions.fractions = true
		if style := parseTwArbitrary(value, fractions); truthy(style) {
			return style
		}
	}
	if strings.HasPrefix(value, "[") {
		value = twInner(value)
	}
	return parseTwArbitrary(value, context)
}

func parseTwArbitrary(value string, context twContext) any {
	if value == "px" {
		return 1.0
	}
	number, unit, ok := parseTwNumber(value, context.fractions)
	if !ok {
		return nil
	}
	if context.fractions {
		unit = "%"
		number *= 100
	}
	// Numbers without brackets, like top-73, are of Tailwind's default scale for
	// spacing, which is 1 = 0.25rem.
	if unit == twNoUnit {
		number /= 4
		unit = "rem"
	}
	return toTwValue(number, unit, context)
}

func twUnconfiguredStyle(prop, value string, context twContext) *twStyle {
	if value := parseTwUnconfigured(value, context); value != nil {
		return twCompleteStyle(prop, value)
	}
	return nil
}

// --- ClassParser.js

type twParser struct {
	*tailwind
	class      string // with prefixes
	rest       string
	isNegative bool
	ordered    bool
	order      int
}

func (p *twParser) context() twContext {
	return twContext{isNegative: p.isNegative, device: p.tailwind}
}

func (p *twParser) incrementOrder(by int) {
	p.order += by
	p.ordered = true
}

func (t *tailwind) parse(class string) *twStyle {
	null := &twStyle{kind: twNull}
	p := &twParser{tailwind: t, class: class, rest: class}
	if i := strings.LastIndexByte(class, ':'); i >= 0 {
		p.rest = class[i+1:]
		if !p.matchPrefixes(strings.Split(class[:i], ":")) {
			return null
		}
	}

	// Resolves things like web:hidden, after the prefix is removed.
	if style := t.cached(p.rest); style != nil {
		return style
	}
	if strings.HasPrefix(p.rest, "-") {
		p.rest = p.rest[1:]
		p.isNegative = true
	}
	style := p.parseUtility()
	if style == nil {
		if t.unknown != nil {
			t.unknown(class)
		}
		return null
	}
	if p.ordered {
		return &twStyle{kind: twOrdered, order: p.order, inner: style}
	}
	return style
}

var twArbitraryBreakpoint = regexp.MustCompile(`^(min|max)-(w|h)-\[([^\]]+)\]$`)

// matchPrefixes returns whether the utility applies with its prefixes.
func (p *twParser) matchPrefixes(prefixes []string) bool {
	matches := true
	for _, prefix := range prefixes {
		if screen, ok := p.screens[prefix]; ok {
			p.incrementOrder(screen.order)
			if !truthy(p.width) || p.width <= screen.min || p.width > screen.max {
				matches = false
			}
			continue
		}
		switch prefix {
		case "ios", "android", "windows", "macos", "web":
			matches = prefix == "web"
		case "portrait", "landscape":
			if (p.width > p.height) == (prefix == "landscape") {
				p.incrementOrder(1)
			} else {
				matches = false
			}
		default:
			m := twArbitraryBreakpoint.FindStringSubmatch(prefix)
			if m == nil {
				// Also `dark` and `retina`.
				matches = false
				continue
			}
			dimension := ternary(m[2] == "w", p.width, p.height)
			bound, unit, ok := parseTwNumber(m[3], false)
			if !ok || unit != "px" {
				matches = false
			}
			if ok && (m[1] == "min" && dimension >= bound || m[1] == "max" && dimension <= bound) {
				p.incrementOrder(1)
			} else {
				matches = false
			}
		}
	}
	return matches
}

// take consumes a prefix.
func (p *twParser) take(prefix string) bool {
	rest, ok := strings.CutPrefix(p.rest, prefix)
	p.rest = rest
	return ok
}

// parseUtility returns nil for unknown utilities. When a prefix matches but the
// rest doesn't, the rest is tried as another utility.
func (p *twParser) parseUtility() *twStyle {
	theme := p.theme

	if p.rest != "" && (p.rest[0] == 'm' || p.rest[0] == 'p') {
		prop := ternary(p.rest[0] == 'm', "margin", "padding")
		direction, length := "", 0
		if strings.HasPrefix(p.rest[1:], "-") {
			length = 2
		} else if len(p.rest) > 2 && p.rest[2] == '-' && strings.IndexByte("tbrlxy", p.rest[1]) >= 0 {
			direction, length = p.rest[1:2], 3
		}
		if length > 0 {
			p.rest = p.rest[length:]
			if style := twSpacing(prop, twDirection(direction), p.isNegative, p.rest, theme.section(prop)); style != nil {
				return style
			}
		}
	}
	for _, size := range [...]struct{ prefix, prop string }{{"h-", "height"}, {"w-", "width"}} {
		if p.take(size.prefix) {
			var style *twStyle
			if value := theme.section(size.prop).Get(p.rest); value != nil {
				style = twStyleOf(size.prop, value, p.context())
			} else {
				style = twUnconfiguredStyle(size.prop, p.rest, p.context())
			}
			if style != nil {
				return style
			}
		}
	}
	for _, size := range [...]struct{ prefix, prop string }{
		{"min-w-", "minWidth"}, {"min-h-", "minHeight"}, {"max-w-", "maxWidth"}, {"max-h-", "maxHeight"},
	} {
		if p.take(size.prefix) {
			if value := parseTwValue(theme.section(size.prop).Get(p.rest), p.context()); truthy(value) {
				return twCompleteStyle(size.prop, value)
			}
			value := p.rest
			if value == "screen" {
				value = ternary(strings.HasSuffix(size.prop, "Width"), "100vw", "100vh")
			}
			if style := twUnconfiguredStyle(size.prop, value, p.context()); style != nil {
				return style
			}
		}
	}
	if p.take("leading-") {
		if style := twLineHeight(p.rest, theme.section("lineHeight")); style != nil {
			return style
		}
	}
	if p.take("text-") {
		if style := twFontSize(p.rest, theme.section("fontSize"), p.context()); style != nil {
			return style
		}
		if style := twColor("text", p.rest, theme.section("textColor")); style != nil {
			return style
		}
		if p.take("opacity-") {
			if style := twColorOpacity("text", p.rest); style != nil {
				return style
			}
		}
	}
	if p.take("font-") {
		family := theme.section("fontFamily").Get(p.rest)
		if list, ok := family.([]any); ok {
			family = nil
			if len(list) > 0 {
				family = list[0]
			}
		}
		if family, ok := family.(string); ok && family != "" {
			return twCompleteStyle("fontFamily", family)
		}
	}
	if p.take("aspect-") {
		p.take("ratio-")
		if style := twStyleOf("aspectRatio", p.rest, twContext{fractions: true}); style != nil {
			return style
		}
	}
	if p.take("tint-") {
		if style := twColor("tint", p.rest, theme.section("colors")); style != nil {
			return style
		}
	}
	if p.take("bg-") {
		if style := twColor("bg", p.rest, theme.section("backgroundColor")); style != nil {
			return style
		}
		if p.take("opacity-") {
			if style := twColorOpacity("bg", p.rest); style != nil {
				return style
			}
		}
	}
	if p.take("border") {
		if style := twBorder(p.rest, theme); style != nil {
			return style
		}
		if p.take("-opacity-") {
			if style := twColorOpacity("border", p.rest); style != nil {
				return style
			}
		}
	}
	if p.take("rounded") {
		if style := twBorderRadius(p.rest, theme.section("borderRadius")); style != nil {
			return style
		}
	}
	for _, side := range [...]string{"bottom", "top", "left", "right", "inset"} {
		if p.take(side + "-") {
			if style := twInset(side, p.rest, p.isNegative, theme.section("inset")); style != nil {
				return style
			}
		}
	}
	if p.take("flex-") {
		var style *twStyle
		if p.take("grow") {
			style = twFlexGrowShrink("flexGrow", p.rest, theme.section("flexGrow"))
		} else if p.take("shrink") {
			style = twFlexGrowShrink("flexShrink", p.rest, theme.section("flexShrink"))
		} else {
			style = twFlex(p.rest, theme.section("flex"))
		}
		if style != nil {
			return style
		}
	}
	if p.take("grow") {
		if style := twFlexGrowShrink("flexGrow", p.rest, theme.section("flexGrow")); style != nil {
			return style
		}
	}
	if p.take("shrink") {
		if style := twFlexGrowShrink("flexShrink", p.rest, theme.section("flexShrink")); style != nil {
			return style
		}
	}
	if p.take("shadow-color-opacity-") {
		if style := twColorOpacity("shadow", p.rest); style != nil {
			return style
		}
	}
	if p.take("shadow-opacity-") {
		if percentage := parseInt(p.rest); percentage == percentage {
			return twCompleteStyle("shadowOpacity", percentage/100)
		}
	}
	if p.take("shadow-offset-") {
		if style := twShadowOffset(p.rest); style != nil {
			return style
		}
	}
	if p.take("shadow-radius-") {
		if style := twUnconfiguredStyle("shadowRadius", p.rest, twContext{}); style != nil {
			return style
		}
	}
	if p.take("shadow-") {
		if style := twColor("shadow", p.rest, theme.section("colors")); style != nil {
			return style
		}
	}
	if p.take("elevation-") {
		if elevation := parseInt(p.rest); elevation == elevation {
			return twCompleteStyle("elevation", elevation)
		}
	}
	if p.take("opacity-") {
		if value := theme.section("opacity").Get(p.rest); truthy(value) {
			if opacity, _, ok := parseTwNumber(str(value), false); ok {
				return twCompleteStyle("opacity", opacity)
			}
		}
		if opacity, _, ok := parseTwNumber(p.rest, false); ok {
			return twCompleteStyle("opacity", opacity/100)
		}
	}
	if p.take("tracking-") {
		if style := twLetterSpacing(p.rest, p.isNegative, theme.section("letterSpacing")); style != nil {
			return style
		}
	}
	if p.take("z-") {
		value := theme.section("zIndex").Get(p.rest)
		if isNullish(value) {
			value = p.rest
		}
		if zIndex := toNumber(value); zIndex == zIndex {
			return twCompleteStyle("zIndex", zIndex)
		}
	}
	return nil
}

// --- resolve/spacing.js

func twSpacing(typ, direction string, isNegative bool, value string, config *Obj) *twStyle {
	var number float64
	var unit string
	numeric := ""
	if strings.HasPrefix(value, "[") {
		numeric = twInner(value)
	} else if configured := config.Get(value); truthy(configured) {
		numeric = str(configured)
	} else {
		if unconfigured, ok := parseTwUnconfigured(value, twContext{}).(float64); ok && truthy(unconfigured) {
			return twExpandSpacing(direction, typ, unconfigured)
		}
		return nil
	}
	if numeric == "auto" {
		return twExpandSpacing(direction, typ, "auto")
	}
	number, unit, ok := parseTwNumber(numeric, false)
	if !ok {
		return nil
	}
	if isNegative {
		number = -number
	}
	pixels := toTwValue(number, unit, twContext{})
	if pixels == nil {
		return nil
	}
	return twExpandSpacing(direction, typ, pixels)
}

func twExpandSpacing(direction, typ string, value any) *twStyle {
	switch direction {
	case "All":
		return twCompleteStyle(typ+"Top", value, typ+"Right", value, typ+"Bottom", value, typ+"Left", value)
	case "Vertical":
		return twCompleteStyle(typ+"Top", value, typ+"Bottom", value)
	case "Horizontal":
		return twCompleteStyle(typ+"Left", value, typ+"Right", value)
	}
	return twCompleteStyle(typ+direction, value)
}

// --- resolve/line-height.js

func twLineHeight(value string, config *Obj) *twStyle {
	if configured := config.Get(value); !isNullish(configured) {
		value = str(configured)
	} else if strings.HasPrefix(value, "[") {
		value = twInner(value)
	}
	number, unit, ok := parseTwNumber(value, false)
	if !ok {
		return nil
	}
	if unit == twNoUnit {
		// A relative line height, like `2` for `leading-loose`. It needs a font size.
		return &twStyle{kind: twDependent, complete: func(style *Obj) {
			if fontSize, ok := style.Num("fontSize"); ok {
				style.Set("lineHeight", fontSize*number)
			}
		}}
	}
	if height := toTwValue(number, unit, twContext{}); height != nil {
		return twCompleteStyle("lineHeight", height)
	}
	return nil
}

// --- resolve/font-size.js

func twFontSize(value string, config *Obj, context twContext) *twStyle {
	configured := config.Get(value)
	if !truthy(configured) {
		return twUnconfiguredStyle("fontSize", value, context)
	}
	list, ok := configured.([]any)
	if !ok {
		return twStyleOf("fontSize", configured, twContext{})
	}

	style := &Obj{}
	set := func(prop string, value any) {
		if value = parseTwValue(value, twContext{}); value != nil {
			style.Set(prop, value)
		}
	}
	var lineHeight, letterSpacing any
	if len(list) > 0 {
		set("fontSize", list[0])
	}
	if len(list) > 1 {
		lineHeight = list[1]
		if options, ok := list[1].(*Obj); ok {
			lineHeight, letterSpacing = options.Get("lineHeight"), options.Get("letterSpacing")
		}
	}
	if truthy(lineHeight) {
		// Relative line heights are of the font size.
		number, unit, ok := parseTwNumber(str(lineHeight), false)
		fontSize, hasFontSize := style.Num("fontSize")
		if ok && (unit == twNoUnit || unit == "em") && hasFontSize {
			lineHeight = fontSize * number
		}
		set("lineHeight", lineHeight)
	}
	if truthy(letterSpacing) {
		set("letterSpacing", letterSpacing)
	}
	return &twStyle{kind: twComplete, style: style}
}

// --- resolve/color.js

// twColorProps returns the properties of the opacity and the color.
func twColorProps(typ string) (opacity, color string) {
	switch typ {
	case "bg":
		return "__opacity_bg", "backgroundColor"
	case "text":
		return "__opacity_text", "color"
	case "shadow", "tint":
		return "__opacity_" + typ, typ + "Color"
	}
	return "__opacity_border", typ + "Color"
}

func twColor(typ, value string, config *Obj) *twStyle {
	if config == nil {
		return nil
	}
	// Supports the opacity shorthand, e.g. bg-red-200/50.
	shorthandOpacity := ""
	if strings.Contains(value, "/") {
		parts := strings.SplitN(value, "/", 3)
		value, shorthandOpacity = parts[0], parts[1]
	}
	// Arbitrary colors, e.g. bg-[#eaeaea] and text-[rgba(1,1,1,0.5)], or ones of
	// the theme.
	color := ""
	if strings.HasPrefix(value, "[#") || strings.HasPrefix(value, "[rgb") {
		color = twInner(value)
	} else {
		color = findTwColor(value, config)
	}
	if color == "" {
		return nil
	}
	opacityProp, colorProp := twColorProps(typ)
	if shorthandOpacity != "" {
		if opacity := toNumber(shorthandOpacity); opacity == opacity {
			return twCompleteStyle(colorProp, addTwOpacity(color, opacity/100))
		}
	}
	// Dependent, to support merging of classes like `bg-red-800 bg-opacity-75`.
	return &twStyle{kind: twDependent, complete: func(style *Obj) {
		color := color
		if opacity, ok := style.Num(opacityProp); ok {
			color = addTwOpacity(color, opacity)
		}
		style.Set(colorProp, color)
	}}
}

func twColorOpacity(typ, value string) *twStyle {
	percentage := parseInt(value)
	if percentage != percentage {
		return nil
	}
	opacityProp, _ := twColorProps(typ)
	return twCompleteStyle(opacityProp, percentage/100)
}

var twAlpha = regexp.MustCompile(`, ?\d*\.?(\d+)\)$`)

func addTwOpacity(color string, opacity float64) string {
	if strings.HasPrefix(color, "#") {
		color = twHexToRGBA(color)
	} else if strings.HasPrefix(color, "rgb(") {
		color = "rgba(" + color[len("rgb("):]
		if strings.HasSuffix(color, ")") {
			color = color[:len(color)-1] + ", 1)"
		}
	}
	return twAlpha.ReplaceAllLiteralString(color, ", "+numStr(opacity)+")")
}

func twHexToRGBA(hex string) string {
	hex = strings.TrimPrefix(hex, "#")
	if len(hex) == 3 {
		hex = string([]byte{hex[0], hex[0], hex[1], hex[1], hex[2], hex[2]})
	}
	if len(hex) != 6 {
		return "rgba(0, 0, 0, 1)"
	}
	var channels [3]float64
	for i := range len(hex) {
		digit := strings.IndexByte("0123456789abcdef", hex[i]|0x20)
		if hex[i] < '0' || digit < 0 {
			return "rgba(0, 0, 0, 1)"
		}
		channels[i/2] = float64(channels[i/2]*16) + float64(digit)
	}
	return "rgba(" + numStr(channels[0]) + ", " + numStr(channels[1]) + ", " + numStr(channels[2]) + ", 1)"
}

// findTwColor returns a color of the theme, or "".
func findTwColor(name string, config *Obj) string {
	for depth := 0; config != nil && depth < maxTailwindNesting; depth++ {
		switch color := config.Get(name).(type) {
		case string:
			return color
		case *Obj:
			if color, ok := color.Get("DEFAULT").(string); ok {
				return color
			}
		}
		// Search for a prefix at this level. Longer ones than the keys don't match.
		longest := 0
		for _, e := range config.entries {
			longest = max(longest, len(e.key))
		}
		var shades *Obj
		for i := 0; i < len(name) && i <= longest; i++ {
			if name[i] != '-' {
				continue
			}
			if s, ok := config.Get(name[:i]).(*Obj); ok && s != nil {
				shades = s
				name = name[i+1:]
				break
			}
		}
		config = shades
	}
	return ""
}

// --- resolve/borders.js

var twBorderWidthValue = regexp.MustCompile(`^(-?(\d)+)?$`)

func twBorder(value string, theme *twTheme) *twStyle {
	rest, direction := takeTwDirection(value)
	prop := "border" + direction + "Width"
	if twBorderWidthValue.MatchString(rest) {
		key := expandOr(twTrimDash(rest), "DEFAULT")
		return twStyleOf(prop, theme.section("borderWidth").Get(key), twContext{})
	}
	rest = twTrimDash(rest)
	switch rest {
	case "dashed", "solid", "dotted":
		return twCompleteStyle("borderStyle", rest)
	}
	colorType := "border"
	switch direction {
	case "Bottom", "Top", "Left", "Right":
		colorType += direction
	}
	if style := twColor(colorType, rest, theme.section("borderColor")); style != nil {
		return style
	}
	// An arbitrary width, e.g. border-[20px].
	if width, ok := parseTwUnconfigured(twInner(twTrimDash(rest)), twContext{}).(float64); ok {
		return twCompleteStyle(prop, width)
	}
	return nil
}

func twBorderRadius(value string, config *Obj) *twStyle {
	if config == nil {
		return nil
	}
	rest, direction := takeTwDirection(value)
	rest = expandOr(twTrimDash(rest), "DEFAULT")
	var radius any
	if configured := config.Get(rest); truthy(configured) {
		radius = parseTwValue(configured, twContext{})
	} else if arbitrary, ok := parseTwUnconfigured(rest, twContext{}).(float64); ok {
		radius = arbitrary
	}
	if radius == nil {
		return nil
	}
	switch direction {
	case "Top", "Bottom":
		return twCompleteStyle("border"+direction+"LeftRadius", radius, "border"+direction+"RightRadius", radius)
	case "Left", "Right":
		return twCompleteStyle("borderBottom"+direction+"Radius", radius, "borderTop"+direction+"Radius", radius)
	}
	return twCompleteStyle("border"+direction+"Radius", radius)
}

// --- resolve/inset.js

func twInset(typ, value string, isNegative bool, config *Obj) *twStyle {
	direction := ""
	if typ == "inset" && (strings.HasPrefix(value, "x-") || strings.HasPrefix(value, "y-")) {
		direction, value = value[:1], value[2:]
	}
	context := twContext{isNegative: isNegative}
	var inset any
	if configured := config.Get(value); truthy(configured) {
		inset = parseTwValue(configured, context)
	}
	if inset == nil {
		inset = parseTwUnconfigured(value, context)
	}
	switch {
	case inset == nil:
		return nil
	case typ != "inset":
		return twCompleteStyle(typ, inset)
	case direction == "y":
		return twCompleteStyle("top", inset, "bottom", inset)
	case direction == "x":
		return twCompleteStyle("left", inset, "right", inset)
	}
	return twCompleteStyle("top", inset, "left", inset, "right", inset, "bottom", inset)
}

// --- resolve/flex.js

func twFlexGrowShrink(prop, value string, config *Obj) *twStyle {
	value = twTrimDash(value)
	configured := config.Get(expandOr(value, "DEFAULT"))
	if isNullish(configured) {
		configured = value
	}
	if number := toNumber(configured); number == number {
		return twCompleteStyle(prop, number)
	}
	return nil
}

var (
	twFlexNumber = regexp.MustCompile(`^\d+(\.\d+)?$`)
	twFlexTwo    = regexp.MustCompile(`^(\d+)[` + jsSpaceClass + `]+(\d+)$`)
	twFlexBasis  = regexp.MustCompile(`^(\d+)[` + jsSpaceClass + `]+([^ ]+)$`)
	twFlexThree  = regexp.MustCompile(`^(\d+)[` + jsSpaceClass + `]+(\d+)[` + jsSpaceClass + `]+(.+)$`)
)

func twFlex(value string, config *Obj) *twStyle {
	if configured := config.Get(value); truthy(configured) {
		value = str(configured)
	}
	if twFlexNumber.MatchString(value) {
		return twCompleteStyle("flexGrow", toNumber(value), "flexBasis", "0%")
	}
	if m := twFlexTwo.FindStringSubmatch(value); m != nil {
		return twCompleteStyle("flexGrow", toNumber(m[1]), "flexShrink", toNumber(m[2]))
	}
	if m := twFlexBasis.FindStringSubmatch(value); m != nil {
		if basis := parseTwValue(m[2], twContext{}); truthy(basis) {
			return twCompleteStyle("flexGrow", toNumber(m[1]), "flexBasis", basis)
		}
		return nil
	}
	if m := twFlexThree.FindStringSubmatch(value); m != nil {
		if basis := parseTwValue(m[3], twContext{}); truthy(basis) {
			return twCompleteStyle("flexGrow", toNumber(m[1]), "flexShrink", toNumber(m[2]), "flexBasis", basis)
		}
	}
	return nil
}

// --- resolve/shadow.js

func twShadowOffset(value string) *twStyle {
	width, height := value, value
	if strings.Contains(value, "/") {
		parts := strings.SplitN(value, "/", 3)
		width, height = parts[0], parts[1]
	}
	w, ok := parseTwUnconfigured(width, twContext{}).(float64)
	h, ok2 := parseTwUnconfigured(height, twContext{}).(float64)
	if !ok || !ok2 {
		return nil
	}
	return twCompleteStyle("shadowOffset", obj("width", w, "height", h))
}

// --- resolve/letter-spacing.js

func twLetterSpacing(value string, isNegative bool, config *Obj) *twStyle {
	context := twContext{isNegative: isNegative}
	configured := config.Get(value)
	if !truthy(configured) {
		return twUnconfiguredStyle("letterSpacing", value, context)
	}
	number, unit, ok := parseTwNumber(str(configured), false)
	if !ok || unit == "%" {
		return nil
	}
	if unit == "em" {
		// Needs a font size.
		return &twStyle{kind: twDependent, complete: func(style *Obj) {
			if fontSize, ok := style.Num("fontSize"); ok && fontSize == fontSize {
				const epsilon = 0x1p-52
				style.Set("letterSpacing", jsRound((float64(number*fontSize)+epsilon)*100)/100)
			}
		}}
	}
	if spacing := toTwValue(number, unit, context); spacing != nil {
		return twCompleteStyle("letterSpacing", spacing)
	}
	return nil
}
