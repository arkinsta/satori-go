// SPDX-License-Identifier: MPL-2.0
// Derived from Satori's src/handler/compute.ts.

package engine

import (
	"math"
	"regexp"
	"slices"
	"strings"
)

// This file updates the style of a layout node with the given element type and
// style. Each supported element has its own preset styles, and compute also
// returns the inherited style for children of the element.

type computeOptions struct {
	onStyleError     func(error) // nil = throw
	convertColors    bool
	pointScaleFactor float64 // already defaulted to 1
	listDepth        int
	legacy           LegacyOptions
}

var computeNumericAttribute = regexp.MustCompile(`^(?:\d+(?:\.\d+)?|\.\d+)$`)

// computeAdd is a + b, which concatenates strings.
func computeAdd(a, b any) any {
	x, ok := a.(float64)
	y, ok2 := b.(float64)
	if ok && ok2 {
		return x + y
	}
	return str(a) + str(b)
}

// setReplacedElementSize sizes a replaced element from its CSS size, falling
// back to its width and height attributes and natural aspect ratio.
func setReplacedElementSize(node *LayoutNode, style *Obj, naturalWidth, naturalHeight float64, attributeWidth, attributeHeight any) {
	r := naturalHeight / naturalWidth

	// Without one of the sizes, the content box has the natural ratio. The sizes
	// are of the border box with `box-sizing: border-box`.
	extra := func(props ...string) any {
		var sum any = 0.0
		if style.Str("boxSizing") == "border-box" {
			for i, prop := range props {
				value := style.Get(prop)
				if !truthy(value) {
					value = 0.0
				}
				if i == 0 {
					sum = value
				} else {
					sum = computeAdd(sum, value)
				}
			}
		}
		return sum
	}
	extraHorizontal := extra("borderLeftWidth", "borderRightWidth", "paddingLeft", "paddingRight")
	extraVertical := extra("borderTopWidth", "borderBottomWidth", "paddingTop", "paddingBottom")

	// Like in browsers, styles override the attributes, also with `auto`, which
	// then has the natural ratio, e.g. `height: auto` with a width attribute.
	size := func(value, attribute any) any {
		if value == nil {
			// Attributes are lengths in px.
			if s, ok := attribute.(string); ok && computeNumericAttribute.MatchString(jsTrim(s)) {
				return toNumber(s)
			}
			return attribute
		}
		if value == "auto" {
			return nil
		}
		return value
	}
	width := size(style.Get("width"), attributeWidth)
	height := size(style.Get("height"), attributeHeight)

	if width == nil && height == nil {
		width = "100%"
		node.style.aspectRatio = ptr(1 / r)
	} else if height == nil {
		if w, ok := width.(float64); ok {
			height = computeAdd(float64((w-toNumber(extraHorizontal))*r), extraVertical)
		} else {
			node.style.aspectRatio = ptr(1 / r)
		}
	} else if width == nil {
		if h, ok := height.(float64); ok {
			width = computeAdd((h-toNumber(extraVertical))/r, extraHorizontal)
		} else {
			node.style.aspectRatio = ptr(1 / r)
		}
	}

	style.Set("width", width)
	style.Set("height", height)
	style.Set("__naturalWidth", naturalWidth)
	style.Set("__naturalHeight", naturalHeight)
}

// computeItemAlignment returns the values of `align-items`, `align-self`,
// `justify-items` and `justify-self`, with others that are null.
func computeItemAlignment(isJustify bool, nulls ...string) *Obj {
	o := obj(
		"stretch", "stretch",
		"center", "center",
		"start", "start",
		"end", "end",
		"self-start", "start",
		"self-end", "end",
		"flex-start", "flex-start",
		"flex-end", "flex-end",
		"baseline", "baseline",
	)
	if isJustify {
		o.Set("left", "start")
		o.Set("right", "end")
	}
	for _, null := range nulls {
		o.Set(null, jsNull)
	}
	return o
}

// displayType is the outer and inner display type of a value of `display`.
type displayType struct{ outer, inner string }

// These are the allowed values of properties, in the order of error messages.
var (
	computeDisplayTypes = obj(
		"block", displayType{"block", "block"},
		"flow-root", displayType{"block", "flow-root"},
		// With a marker, see getListMarkers.
		"list-item", displayType{"block", "block"},
		"flex", displayType{"block", "flex"},
		// Prefixed aliases, like in browsers.
		"-webkit-flex", displayType{"block", "flex"},
		"-webkit-box", displayType{"block", "flex"},
		"grid", displayType{"block", "grid"},
		"inline", displayType{"inline", "inline"},
		"inline-block", displayType{"inline", "flow-root"},
		"inline-flex", displayType{"inline", "flex"},
		"-webkit-inline-flex", displayType{"inline", "flex"},
		"inline-grid", displayType{"inline", "grid"},
		"contents", displayType{"contents", "contents"},
		"none", displayType{"none", "none"},
	)
	computeVisibilities  = obj("visible", "visible", "hidden", "hidden", "collapse", "hidden")
	computeDirections    = expandKeywords("ltr", "rtl")
	computeAlignContents = obj(
		"stretch", "stretch",
		"center", "center",
		"start", "start",
		"end", "end",
		"flex-start", "flex-start",
		"flex-end", "flex-end",
		"space-between", "space-between",
		"space-around", "space-around",
		"space-evenly", "space-evenly",
		"baseline", "flex-start",
		"normal", jsNull,
	)
	computeJustifyContents = obj(
		"center", "center",
		"start", "start",
		"end", "end",
		"left", "start",
		"right", "end",
		"flex-start", "flex-start",
		"flex-end", "flex-end",
		"stretch", "stretch",
		"space-between", "space-between",
		"space-around", "space-around",
		"space-evenly", "space-evenly",
		"normal", jsNull,
	)
	computeAlignItems     = computeItemAlignment(false, "normal")
	computeAlignSelf      = computeItemAlignment(false, "normal", "auto")
	computeJustifyItems   = computeItemAlignment(true, "normal", "legacy")
	computeJustifySelf    = computeItemAlignment(true, "normal", "auto")
	computeFlexDirections = expandKeywords("row", "column", "row-reverse", "column-reverse")
	computeFlexWraps      = expandKeywords("wrap", "nowrap", "wrap-reverse")
	computeOverflows      = expandKeywords("visible", "hidden", "clip", "scroll", "auto")
	computeBoxSizings     = expandKeywords("border-box", "content-box")
	// Fixed elements are laid out in their containing block, and sticky ones are
	// moved after the layout, see getStickyOffset.
	computePositions = expandKeywords("absolute", "relative", "static", "fixed", "sticky")
	computeFloats    = [2]*Obj{
		obj("none", "none", "left", "left", "right", "right", "inline-start", "left", "inline-end", "right"),
		obj("none", "none", "left", "left", "right", "right", "inline-start", "right", "inline-end", "left"),
	}
	computeClears = [2]*Obj{
		obj("none", "none", "left", "left", "right", "right", "both", "both", "inline-start", "left", "inline-end", "right"),
		obj("none", "none", "left", "left", "right", "right", "both", "both", "inline-start", "right", "inline-end", "left"),
	}
)

func isListElement(typ string) bool {
	return typ == "ul" || typ == "ol" || typ == "menu" || typ == "dir"
}

var computeListTypes = map[string]string{
	"1":      "decimal",
	"a":      "lower-alpha",
	"A":      "upper-alpha",
	"i":      "lower-roman",
	"I":      "upper-roman",
	"disc":   "disc",
	"circle": "circle",
	"square": "square",
}

// computeListPresets returns the list styles of the user agent stylesheet, and
// the `type`, `start`, `reversed` and `value` attributes of lists. listDepth is
// the number of lists the element is in.
func computeListPresets(typ string, props *Obj, listDepth int) *Obj {
	preset := &Obj{}
	if isListElement(typ) {
		switch {
		case typ == "ol":
			preset.Set("listStyleType", "decimal")
		case listDepth == 0:
			preset.Set("listStyleType", "disc")
		case listDepth == 1:
			preset.Set("listStyleType", "circle")
		default:
			preset.Set("listStyleType", "square")
		}
		// Nested lists have no vertical margins.
		if listDepth > 0 {
			preset.Set("marginBottom", 0.0)
			preset.Set("marginTop", 0.0)
		}
		preset.Set("counterReset", "list-item")
	}
	if typ == "ol" || typ == "ul" || typ == "li" {
		if listType := computeListTypes[props.Str("type")]; listType != "" {
			preset.Set("listStyleType", listType)
		}
	}
	if typ == "ol" {
		start := parseInt(str(props.Get("start")))
		reversed := props.Get("reversed")
		if reversed != nil && reversed != false {
			if start != start {
				preset.Set("counterReset", "reversed(list-item)")
			} else {
				preset.Set("counterReset", "reversed(list-item) "+numStr(start+1))
			}
		} else if start == start {
			preset.Set("counterReset", "list-item "+numStr(start-1))
		}
	}
	if typ == "li" && props.Get("value") != nil {
		if value := parseInt(str(props.Get("value"))); value == value {
			preset.Set("counterSet", "list-item "+numStr(value))
		}
	}
	return preset
}

// rootStyle is the inherited style of the root, the initial values of these
// properties. Never modify it.
var rootStyle = obj(
	"fontSize", 16.0,
	"fontWeight", "normal",
	"fontFamily", "serif",
	"fontStyle", "normal",
	"lineHeight", "normal",
	"color", "black",
	"whiteSpace", "normal",
)

// resolveKeywords resolves the CSS-wide keywords of a style, which override
// earlier declarations and the preset. It returns the other declarations, and
// the properties that get their initial value: with `initial`, and `unset` and
// `inherit` for properties that aren't inherited, as the values of the parent
// aren't known here. Other inherited properties keep the inherited value.
func resolveKeywords(style, preset *Obj) (defined *Obj, initial []string) {
	defined = &Obj{}
	if style == nil {
		return defined, nil
	}
	for _, e := range style.entries {
		prop := e.key
		keyword := ""
		if value, ok := e.val.(string); ok && !strings.HasPrefix(prop, "--") {
			keyword = strings.ToLower(jsTrim(value))
		}
		if !isCSSWideKeyword(keyword) {
			// `all` only accepts CSS-wide keywords.
			if prop != "all" {
				defined.Set(prop, e.val)
			}
			continue
		}

		// `all` is every property but custom properties and `direction`.
		remove := func(o *Obj) {
			for _, key := range o.Keys() {
				if prop == "all" && !strings.HasPrefix(key, "--") && key != "direction" ||
					prop != "all" && isLonghandOf(key, prop) {
					o.Delete(key)
				}
			}
		}
		remove(defined)
		if keyword == "revert" || keyword == "revert-layer" {
			continue
		}

		remove(preset)
		i := slices.Index(initial, prop)
		if keyword == "initial" || prop != "all" && !isInherited(prop) {
			if i < 0 {
				initial = append(initial, prop)
			}
		} else if i >= 0 {
			initial = slices.Delete(initial, i, i+1)
		}
	}
	return defined, initial
}

// computeHiddenPreset hides the elements that browsers hide: with the `hidden`
// attribute, unless it's `until-found`, hidden inputs, and dialogs that aren't
// open.
func computeHiddenPreset(typ string, props *Obj) *Obj {
	hidden, open := props.Get("hidden"), props.Get("open")
	if !isNullish(hidden) && hidden != false && strings.ToLower(str(hidden)) != "until-found" ||
		typ == "input" && strings.ToLower(str(props.Get("type"))) == "hidden" ||
		typ == "dialog" && (isNullish(open) || open == false) {
		return obj("display", "none")
	}
	return nil
}

// computeSelectPreset: list boxes of Chrome have rounded corners.
func computeSelectPreset(typ string, props *Obj) *Obj {
	if typ == "select" && isListBox(props) {
		return obj("borderRadius", 2.0)
	}
	return nil
}

// computeDirPreset sets `direction` from the `dir` attribute like the user agent
// stylesheet, so the `direction` property overrides it.
func computeDirPreset(props *Obj) *Obj {
	if dir := strings.ToLower(props.Str("dir")); dir == "ltr" || dir == "rtl" {
		return obj("direction", dir)
	}
	return nil
}

// snapLineWidth snaps a border or outline width to device pixels: widths between
// 0 and 1 device pixel are rounded up, and wider ones down. Layouts that aren't
// rounded, with a pointScaleFactor of 0, aren't snapped either.
// https://www.w3.org/TR/css-values-4/#snap-a-length-as-a-border-width
func snapLineWidth(width, pointScaleFactor float64) float64 {
	if !truthy(pointScaleFactor) || width <= 0 {
		return width
	}
	pixels := width * pointScaleFactor
	if math.Abs(pixels-jsRound(pixels)) < 1e-6 {
		return width
	}
	return math.Max(1, math.Floor(pixels)) / pointScaleFactor
}

// getStyleError returns the first error of a style, if it has an invalid or
// unsupported value, from computing it for an element without context.
// Stylesheets drop these declarations, like browsers.
func getStyleError(env *renderEnv, style *Obj, convertColors bool) error {
	var firstError error
	onStyleError := func(err error) {
		if firstError == nil {
			firstError = err
		}
	}
	err := tryCatch(func() {
		compute(env, newLayoutNode(LayoutStyle{}), "div", rootStyle, style, nil, computeOptions{
			onStyleError:     onStyleError,
			convertColors:    convertColors,
			pointScaleFactor: 1,
		})
	})
	if firstError == nil {
		firstError = err
	}
	return firstError
}

// computeLength returns a value that LayoutStyle allows for lengths, or nil.
func computeLength(value any) any {
	switch value.(type) {
	case float64, string, *calcLength, *fitContent:
		return value
	}
	return nil
}

// computeLengthOr0 is `value || 0`.
func computeLengthOr0(value any) any {
	if value = computeLength(value); truthy(value) {
		return value
	}
	return 0.0
}

func compute(env *renderEnv, node *LayoutNode, typ string, inheritedStyle, definedStyle, props *Obj, opts computeOptions) (style, inheritableStyle *Obj) {
	legacy, onStyleError := &opts.legacy, opts.onStyleError
	// Satori's own elements, like pseudo-elements, keep the current defaults.
	legacyFlex := legacy.Display == "flex" && !strings.HasPrefix(typ, "::")

	// With onStyleError, invalid values are reported and ignored, as if the
	// declaration wasn't there: the results of resolve aren't set.
	lenient := func(resolve func()) {
		if onStyleError == nil {
			resolve()
		} else if err := tryCatch(resolve); err != nil {
			onStyleError(err)
		}
	}
	v := func(field any, m *Obj, fallback any, property string) any {
		value := fallback
		lenient(func() { value = checkValue(field, m, fallback, property) })
		return value
	}
	// vs is v() for strings, where null and undefined are "".
	vs := func(field any, m *Obj, fallback any, property string) string {
		s, _ := v(field, m, fallback, property).(string)
		return s
	}

	// Extend the default style with defined and inherited styles. Like the user
	// agent stylesheet, the preset is computed together with the defined style,
	// e.g. `em` margins use the defined font size. Defined properties come after
	// the remaining preset ones, so they override them in order.
	var preset *Obj
	if legacyFlex {
		preset = legacyPresets[typ].Clone().Assign(computeDirPreset(props))
	} else {
		preset = presets[typ].Clone().Assign(
			computeListPresets(typ, props, opts.listDepth),
			computeSelectPreset(typ, props),
			computeDirPreset(props),
			computeHiddenPreset(typ, props),
		)
	}
	// Logical properties are physical ones of the element's direction.
	logicalDirection := ""
	if own := definedStyle.Get("direction"); !isNullish(own) {
		logicalDirection = strings.ToLower(jsTrim(str(own)))
	}
	if logicalDirection != "ltr" && logicalDirection != "rtl" {
		logicalDirection = "ltr"
		if direction := preset.Get("direction"); !isNullish(direction) {
			logicalDirection = str(direction)
		} else if direction := inheritedStyle.Get("direction"); !isNullish(direction) {
			logicalDirection = str(direction)
		}
	}
	// In Satori 0.29, the whole preset is computed on its own, e.g. with its own
	// `fontSize` for its `em` margins.
	defined, initial := resolveKeywords(toPhysicalProperties(definedStyle, logicalDirection), preset)
	ownPreset := preset.Clone()
	for _, e := range defined.entries {
		preset.Delete(e.key)
	}

	// Properties without a value have their initial value, except the root ones.
	// Satori's own properties are kept.
	style = inheritedStyle.Clone()
	for _, prop := range initial {
		resets := func(key string) bool {
			if prop == "all" {
				return !strings.HasPrefix(key, "_") && !strings.HasPrefix(key, "--") && key != "direction"
			}
			return isLonghandOf(key, prop)
		}
		for _, key := range style.Keys() {
			if resets(key) {
				style.Delete(key)
			}
		}
		for _, e := range rootStyle.entries {
			if resets(e.key) {
				style.Set(e.key, e.val)
			}
		}
	}
	if legacyFlex {
		style.Assign(expandStyle(ownPreset, style, onStyleError, opts.convertColors).
			Assign(expandStyle(defined, style, onStyleError, opts.convertColors)))
	} else {
		style.Assign(expandStyle(preset.Assign(defined), style, onStyleError, opts.convertColors))
	}
	if legacy.BoxSizing == "border-box" && style.Get("boxSizing") == nil {
		style.Set("boxSizing", "border-box")
	}

	// An `aspect-ratio` replaces the natural ratio of replaced elements, unless
	// it's `auto <ratio>`.
	aspectRatio, hasAspectRatio := style.Num("aspectRatio")
	replacesNaturalRatio := hasAspectRatio && !truthy(style.Get("_aspectRatioAuto"))

	if typ == "img" {
		image := resolveImageData(env, props.Get("src"))
		imageWidth, imageHeight := math.NaN(), math.NaN()
		if image.width != nil {
			imageWidth = *image.width
		}
		if image.height != nil {
			imageHeight = *image.height
		}

		// Cannot parse the image size (e.g. base64 data URI).
		if image.width == nil && image.height == nil {
			if props.Get("width") == nil || props.Get("height") == nil {
				throw("Image size cannot be determined. Please provide the width and height of the image.")
			}
			imageWidth = parseInt(str(props.Get("width")))
			imageHeight = parseInt(str(props.Get("height")))
		}
		if replacesNaturalRatio {
			imageHeight = imageWidth / aspectRatio
		}

		// Images of list markers and generated content have their natural size.
		attributeWidth := props.Get("width")
		if isNullish(attributeWidth) {
			attributeWidth = nil
			if truthy(props.Get("__naturalSize")) {
				attributeWidth = imageWidth
			}
		}
		setReplacedElementSize(node, style, imageWidth, imageHeight, attributeWidth, props.Get("height"))
		style.Set("__src", orUndef(image.src))
	}

	svgAspectRatio := 0.0
	if typ == "svg" {
		svgAspectRatio = computeSVGSize(style, inheritedStyle, props, legacy, aspectRatio, hasAspectRatio, replacesNaturalRatio)
	}

	// Set the layout style.
	layout := &node.style

	if hasAspectRatio && typ != "img" {
		layout.aspectRatio = ptr(aspectRatio)
	} else if truthy(svgAspectRatio) {
		layout.aspectRatio = ptr(svgAspectRatio)
	}

	if value := style.Get("order"); value != nil {
		lenient(func() {
			order := expandToNumber(value)
			if !isFinite(order) || order != math.Trunc(order) {
				throw(`Invalid value for CSS property "order": %s`, str(value))
			}
			layout.order = order
		})
	}

	// `visibility` is inherited, so only the element's own value is checked.
	if visibility, inherited := style.Get("visibility"), inheritedStyle.Get("visibility"); !sameKeyword(visibility, inherited) {
		if isNullish(inherited) {
			inherited = "visible"
		}
		style.Set("visibility", v(visibility, computeVisibilities, inherited, "visibility"))
	}

	// The outer display type, how the element takes part in the layout of its
	// parent, and the inner one, how its children are laid out. Elements are inline
	// by default, and blockified in flex and grid containers, see layout.
	// Like in Satori 0.29, elements are flex containers by default, and so are
	// blocks. The `display` style is kept, as the text engine clamps the lines of
	// blocks with `lineClamp`.
	display := style.Get("display")
	defaultDisplay := displayType{"inline", "inline"}
	displayField := display
	if legacyFlex {
		defaultDisplay = displayType{"block", "flex"}
		if style.Str("display") == "block" {
			displayField = "flex"
		}
	}
	displayTypes, _ := v(displayField, computeDisplayTypes, defaultDisplay, "display").(displayType)
	innerDisplay := displayTypes.inner
	// Like in browsers, a vertical `-webkit-box` with a line clamp is a block
	// container, whose lines are clamped. Otherwise, it's laid out like flex, which
	// it always is in Satori 0.29, where the text engine clamps its lines.
	// https://drafts.csswg.org/css-overflow-4/#webkit-line-clamp
	if !legacyFlex && style.Str("display") == "-webkit-box" && style.Str("WebkitBoxOrient") == "vertical" &&
		expandToNumber(style.Get("WebkitLineClamp")) > 0 {
		innerDisplay = "flow-root"
	}
	style.Set("__outerDisplay", displayTypes.outer)
	style.Set("__innerDisplay", innerDisplay)
	style.Set("__listItem", style.Str("display") == "list-item")
	layout.display = ternary(innerDisplay == "inline", "block", innerDisplay)

	// The inline base direction, which is inherited. Flex rows, grid columns and
	// lines of text start at the right with `rtl`.
	direction := vs(style.Get("direction"), computeDirections,
		ternary(inheritedStyle.Str("direction") == "rtl", "rtl", "ltr"), "direction")
	style.Set("direction", direction)
	layout.direction = direction
	isRTL := direction == "rtl"

	// `align-content` defaults to `normal`. In block containers, other values
	// prevent margins from collapsing.
	var defaultAlignContent any
	if legacy.AlignContent == "flex-start" && layout.display == "flex" {
		defaultAlignContent = "flex-start"
	}
	layout.alignContent = vs(style.Get("alignContent"), computeAlignContents, defaultAlignContent, "alignContent")
	layout.alignItems = vs(style.Get("alignItems"), computeAlignItems, "stretch", "alignItems")
	layout.alignSelf = vs(style.Get("alignSelf"), computeAlignSelf, nil, "alignSelf")
	// Unlike CSS, `justify-content` defaults to `flex-start` in flex containers.
	var defaultJustifyContent any
	if layout.display == "flex" {
		defaultJustifyContent = "flex-start"
	}
	layout.justifyContent = vs(style.Get("justifyContent"), computeJustifyContents, defaultJustifyContent, "justifyContent")
	layout.justifyItems = vs(style.Get("justifyItems"), computeJustifyItems, nil, "justifyItems")
	layout.justifySelf = vs(style.Get("justifySelf"), computeJustifySelf, nil, "justifySelf")

	if layout.display == "grid" {
		fontSize, ok := style.Num("fontSize")
		if !ok {
			fontSize = inheritedStyle.NumOr("fontSize", math.NaN())
		}
		resolveLength := func(length string) *float64 {
			return lengthToNumber(length, fontSize, 0, inheritedStyle, false)
		}
		lenient(func() {
			layout.gridTemplateColumns = parseGridTrackList(style.Get("gridTemplateColumns"), resolveLength, "gridTemplateColumns")
		})
		lenient(func() {
			layout.gridTemplateRows = parseGridTrackList(style.Get("gridTemplateRows"), resolveLength, "gridTemplateRows")
		})
		lenient(func() {
			layout.gridAutoColumns = parseGridAutoTracks(style.Get("gridAutoColumns"), resolveLength, "gridAutoColumns")
		})
		lenient(func() {
			layout.gridAutoRows = parseGridAutoTracks(style.Get("gridAutoRows"), resolveLength, "gridAutoRows")
		})
		lenient(func() { layout.gridAutoFlow = parseGridAutoFlow(style.Get("gridAutoFlow")) })
		lenient(func() { layout.gridTemplateAreas = parseGridTemplateAreas(style.Get("gridTemplateAreas")) })
	}
	lenient(func() { layout.gridRowStart = parseGridLine(style.Get("gridRowStart"), "gridRowStart") })
	lenient(func() { layout.gridRowEnd = parseGridLine(style.Get("gridRowEnd"), "gridRowEnd") })
	lenient(func() { layout.gridColumnStart = parseGridLine(style.Get("gridColumnStart"), "gridColumnStart") })
	lenient(func() { layout.gridColumnEnd = parseGridLine(style.Get("gridColumnEnd"), "gridColumnEnd") })

	layout.flexDirection = vs(style.Get("flexDirection"), computeFlexDirections, "row", "flexDirection")
	layout.flexWrap = vs(style.Get("flexWrap"), computeFlexWraps, "nowrap", "flexWrap")

	// `left` and `right` are physical. On the inline axis, they're the end and the
	// start with `rtl`, and otherwise they're the start.
	if isRTL {
		physical := func(prop string, alignment *string) {
			switch style.Str(prop) {
			case "left":
				*alignment = "end"
			case "right":
				*alignment = "start"
			}
		}
		if layout.display == "grid" || layout.display == "flex" &&
			(layout.flexDirection == "row" || layout.flexDirection == "row-reverse") {
			physical("justifyContent", &layout.justifyContent)
		}
		physical("justifyItems", &layout.justifyItems)
		physical("justifySelf", &layout.justifySelf)
	}

	if gap := style.Get("gap"); gap != nil {
		layout.rowGap = computeLength(gap)
		layout.columnGap = layout.rowGap
	}
	if gap := style.Get("rowGap"); gap != nil {
		layout.rowGap = computeLength(gap)
	}
	if gap := style.Get("columnGap"); gap != nil {
		layout.columnGap = computeLength(gap)
	}

	// Invalid lengths are reported to onStyleError if there is one, so they're
	// handled like other invalid values, e.g. dropped in stylesheets, or else as a
	// warning.
	onLengthError := func(property string) func(error) {
		if onStyleError != nil {
			return onStyleError
		}
		return func(err error) {
			if env != nil && env.warn != nil {
				env.warn(Warning{Code: "invalid-value", Path: env.path, Message: err.Error(), Property: property})
			}
		}
	}
	size := func(prop string) any {
		value := style.Get(prop)
		if value == nil {
			return nil
		}
		return asSize(value, prop, onLengthError(prop))
	}

	layout.flexBasis = size("flexBasis")
	layout.flexGrow = ptr(0.0)
	if grow, ok := style.Num("flexGrow"); ok {
		layout.flexGrow = ptr(grow)
	}
	layout.flexShrink = ptr(ternary(legacy.FlexShrinkZero, 0.0, 1.0))
	if shrink, ok := style.Num("flexShrink"); ok {
		layout.flexShrink = ptr(shrink)
	}

	layout.maxHeight = size("maxHeight")
	layout.maxWidth = size("maxWidth")
	layout.minHeight = size("minHeight")
	layout.minWidth = size("minWidth")
	// Like in Yoga, flex items have no automatic minimum size.
	if legacy.MinSizeZero {
		if layout.minWidth == nil {
			layout.minWidth = 0.0
		}
		if layout.minHeight == nil {
			layout.minHeight = 0.0
		}
	}

	// `visible` and `clip` don't make the box a scroll container, so with a value
	// that does on the other axis, they're `auto` and `hidden`.
	// https://drafts.csswg.org/css-overflow-3/#overflow-control
	overflowX := vs(style.Get("overflowX"), computeOverflows, "visible", "overflowX")
	overflowY := vs(style.Get("overflowY"), computeOverflows, "visible", "overflowY")
	isScrolling := func(value string) bool { return value != "visible" && value != "clip" }
	if isScrolling(overflowX) != isScrolling(overflowY) {
		toScrolling := func(value string) string {
			switch value {
			case "visible":
				return "auto"
			case "clip":
				return "hidden"
			}
			return value
		}
		overflowX = toScrolling(overflowX)
		overflowY = toScrolling(overflowY)
	}
	style.Set("overflowX", overflowX)
	style.Set("overflowY", overflowY)
	// Whether the content is clipped on any axis.
	style.Set("overflow", ternary(overflowX == "visible" && overflowY == "visible", "visible", "hidden"))
	layout.overflowX = ternary(overflowX == "auto", "hidden", overflowX)
	layout.overflowY = ternary(overflowY == "auto", "hidden", overflowY)

	margin := func(prop string) any {
		value := style.Get(prop)
		if !truthy(value) {
			value = 0.0
		}
		return asPointAutoPercentageLength(value, prop, onLengthError(prop))
	}
	layout.marginTop = margin("marginTop")
	layout.marginBottom = margin("marginBottom")
	layout.marginLeft = margin("marginLeft")
	layout.marginRight = margin("marginRight")

	// A side without a border style has no width. The width defaults to `medium`,
	// and the color to the current color.
	for _, side := range [...]struct{ width, style, color string }{
		{"borderTopWidth", "borderTopStyle", "borderTopColor"},
		{"borderRightWidth", "borderRightStyle", "borderRightColor"},
		{"borderBottomWidth", "borderBottomStyle", "borderBottomColor"},
		{"borderLeftWidth", "borderLeftStyle", "borderLeftColor"},
	} {
		// Like in Satori 0.29, a border with a width and no style is solid.
		if legacy.BorderStyle == "solid" && style.Get(side.style) == nil && truthy(style.Get(side.width)) {
			style.Set(side.style, "solid")
		}
		lineStyle := style.Get(side.style)
		if !truthy(lineStyle) || lineStyle == "none" || lineStyle == "hidden" {
			style.Set(side.width, 0.0)
			continue
		}
		if style.Get(side.width) == nil {
			style.Set(side.width, 3.0)
		}
		if style.Get(side.color) == nil {
			style.Set(side.color, style.Get("color"))
		}
	}

	// Border and outline widths are snapped to device pixels.
	for _, prop := range [...]string{
		"borderTopWidth", "borderRightWidth", "borderBottomWidth", "borderLeftWidth", "outlineWidth",
	} {
		if width, ok := style.Num(prop); ok {
			style.Set(prop, snapLineWidth(width, opts.pointScaleFactor))
		}
	}

	layout.borderTopWidth = computeLengthOr0(style.Get("borderTopWidth"))
	layout.borderBottomWidth = computeLengthOr0(style.Get("borderBottomWidth"))
	layout.borderLeftWidth = computeLengthOr0(style.Get("borderLeftWidth"))
	layout.borderRightWidth = computeLengthOr0(style.Get("borderRightWidth"))

	layout.paddingTop = computeLengthOr0(style.Get("paddingTop"))
	layout.paddingBottom = computeLengthOr0(style.Get("paddingBottom"))
	layout.paddingLeft = computeLengthOr0(style.Get("paddingLeft"))
	layout.paddingRight = computeLengthOr0(style.Get("paddingRight"))

	layout.boxSizing = vs(style.Get("boxSizing"), computeBoxSizings, "content-box", "boxSizing")

	position := vs(style.Get("position"), computePositions,
		ternary(legacy.Position == "relative", "relative", "static"), "position")
	style.Set("position", position)
	layout.position = ternary(position == "absolute" || position == "fixed", "absolute", "relative")

	// Floats only apply in block containers, see layout.
	rtl := ternary(isRTL, 1, 0)
	layout.float = vs(style.Get("float"), computeFloats[rtl], "none", "float")
	if layout.float == "none" || layout.position == "absolute" {
		layout.float = ""
	}
	layout.clear = vs(style.Get("clear"), computeClears[rtl], "none", "clear")

	// Static elements ignore insets, and sticky elements are moved after the
	// layout.
	if position != "static" && position != "sticky" {
		inset := func(prop string, length *any) {
			value := style.Get(prop)
			// `auto`, the initial value, leaves the inset unset.
			if value != nil && strings.ToLower(jsTrim(str(value))) != "auto" {
				*length = asPointPercentageLength(value, prop, onLengthError(prop))
			}
		}
		inset("top", &layout.top)
		inset("bottom", &layout.bottom)
		inset("left", &layout.left)
		inset("right", &layout.right)
	}

	layout.height, layout.width = "auto", "auto"
	if style.Get("height") != nil {
		layout.height = size("height")
	}
	if style.Get("width") != nil {
		layout.width = size("width")
	}

	layout.replaced = typ == "img" || typ == "svg"

	return style, inheritable(style)
}

// sameKeyword is a === b for undefined, null and strings. Other values aren't
// the same.
func sameKeyword(a, b any) bool {
	switch a := a.(type) {
	case nil:
		return b == nil
	case nullType:
		return b == any(jsNull)
	case string:
		s, ok := b.(string)
		return ok && a == s
	}
	return false
}

// computeSVGSize sets the size of an inline SVG from its attributes, and returns
// its natural ratio for a size that's `auto`, or 0.
func computeSVGSize(style, inheritedStyle, props *Obj, legacy *LegacyOptions, aspectRatio float64, hasAspectRatio, replacesNaturalRatio bool) float64 {
	viewBox := props.Get("viewBox")
	if !truthy(viewBox) {
		viewBox = props.Get("viewbox")
	}
	var viewBoxSize []float64
	if truthy(viewBox) {
		s, ok := viewBox.(string)
		if !ok {
			throw("viewBox.split is not a function")
		}
		viewBoxSize = parseViewBox(s)
		for len(viewBoxSize) < 4 {
			viewBoxSize = append(viewBoxSize, math.NaN())
		}
	}
	var ratio *float64
	if replacesNaturalRatio {
		ratio = ptr(1 / aspectRatio)
	} else if viewBoxSize != nil {
		ratio = ptr(viewBoxSize[3] / viewBoxSize[2])
	}

	fontSize := inheritedStyle.NumOr("fontSize", math.NaN())
	toPixels := func(length any) *float64 { return lengthToNumber(length, fontSize, 1, inheritedStyle, false) }

	// other returns the size of the other axis for a size, and that size in px.
	other := func(size any, scale func(size float64) float64) (resolved, otherSize any) {
		if s, ok := size.(string); ok && strings.HasSuffix(s, "%") {
			return size, numStr(scale(parseInt(s))) + "%"
		}
		if pixels := toPixels(size); pixels != nil {
			return *pixels, scale(*pixels)
		}
		return nil, math.NaN()
	}

	width, height := props.Get("width"), props.Get("height")
	switch {
	case width == nil && truthy(height):
		if ratio == nil {
			width = 0.0
		} else {
			height, width = other(height, func(size float64) float64 { return size / *ratio })
		}
	case height == nil && truthy(width):
		if ratio == nil {
			width = 0.0
		} else {
			width, height = other(width, func(size float64) float64 { return size * *ratio })
		}
	default:
		// `0` is a size too.
		if pixels := toPixels(width); pixels != nil {
			width = *pixels
		}
		if pixels := toPixels(height); pixels != nil {
			height = *pixels
		}
	}

	// Like in browsers, an SVG without a size has none, only the natural ratio of
	// its viewBox, so it's as wide as its container, or 300 by 150 without a
	// viewBox.
	isAuto := func(prop string) bool {
		size := style.Get(prop)
		return size == nil || size == "auto"
	}
	if width == nil && height == nil {
		if legacy.SVGSize == "viewBox" && viewBoxSize != nil {
			// Like in Satori 0.29, the size is the one of the viewBox, unless the style
			// sets it.
			width, height = viewBoxSize[2], viewBoxSize[3]
		} else if isAuto("width") && isAuto("height") {
			if ratio != nil && truthy(*ratio) {
				width = "100%"
			} else {
				width, height = 300.0, 150.0
			}
		}
	}

	if width != nil && style.Get("width") == nil {
		style.Set("width", width)
	}
	if height != nil && style.Get("height") == nil {
		style.Set("height", height)
	}

	// The natural ratio of the SVG, for a size that's `auto`, e.g. with
	// `width: auto` and the `height` attribute.
	naturalRatio := 0.0
	if ratio != nil {
		naturalRatio = *ratio
	} else if w, ok := props.Num("width"); ok && w > 0 {
		if h, ok := props.Num("height"); ok {
			naturalRatio = h / w
		}
	}
	if !hasAspectRatio && truthy(naturalRatio) {
		return 1 / naturalRatio
	}
	return 0
}
