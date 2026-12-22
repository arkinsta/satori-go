// SPDX-License-Identifier: MPL-2.0
// Derived from Satori's src/handler/preprocess.ts.

package engine

import (
	"math"
	"regexp"
	"strings"
)

// svgAttributeNames maps props to attributes. Based on
// https://raw.githubusercontent.com/facebook/react/master/packages/react-dom/src/shared/possibleStandardNames.js
var svgAttributeNames = map[string]string{
	"accentHeight":               "accent-height",
	"alignmentBaseline":          "alignment-baseline",
	"arabicForm":                 "arabic-form",
	"baselineShift":              "baseline-shift",
	"capHeight":                  "cap-height",
	"clipPath":                   "clip-path",
	"clipRule":                   "clip-rule",
	"colorInterpolation":         "color-interpolation",
	"colorInterpolationFilters":  "color-interpolation-filters",
	"colorProfile":               "color-profile",
	"colorRendering":             "color-rendering",
	"dominantBaseline":           "dominant-baseline",
	"enableBackground":           "enable-background",
	"fillOpacity":                "fill-opacity",
	"fillRule":                   "fill-rule",
	"floodColor":                 "flood-color",
	"floodOpacity":               "flood-opacity",
	"fontFamily":                 "font-family",
	"fontSize":                   "font-size",
	"fontSizeAdjust":             "font-size-adjust",
	"fontStretch":                "font-stretch",
	"fontStyle":                  "font-style",
	"fontVariant":                "font-variant",
	"fontWeight":                 "font-weight",
	"glyphName":                  "glyph-name",
	"glyphOrientationHorizontal": "glyph-orientation-horizontal",
	"glyphOrientationVertical":   "glyph-orientation-vertical",
	"horizAdvX":                  "horiz-adv-x",
	"horizOriginX":               "horiz-origin-x",
	"href":                       "href",
	"imageRendering":             "image-rendering",
	"letterSpacing":              "letter-spacing",
	"lightingColor":              "lighting-color",
	"markerEnd":                  "marker-end",
	"markerMid":                  "marker-mid",
	"markerStart":                "marker-start",
	"overlinePosition":           "overline-position",
	"overlineThickness":          "overline-thickness",
	"paintOrder":                 "paint-order",
	"panose1":                    "panose-1",
	"pointerEvents":              "pointer-events",
	"renderingIntent":            "rendering-intent",
	"shapeRendering":             "shape-rendering",
	"stopColor":                  "stop-color",
	"stopOpacity":                "stop-opacity",
	"strikethroughPosition":      "strikethrough-position",
	"strikethroughThickness":     "strikethrough-thickness",
	"strokeDasharray":            "stroke-dasharray",
	"strokeDashoffset":           "stroke-dashoffset",
	"strokeLinecap":              "stroke-linecap",
	"strokeLinejoin":             "stroke-linejoin",
	"strokeMiterlimit":           "stroke-miterlimit",
	"strokeOpacity":              "stroke-opacity",
	"strokeWidth":                "stroke-width",
	"textAnchor":                 "text-anchor",
	"textDecoration":             "text-decoration",
	"textRendering":              "text-rendering",
	"underlinePosition":          "underline-position",
	"underlineThickness":         "underline-thickness",
	"unicodeBidi":                "unicode-bidi",
	"unicodeRange":               "unicode-range",
	"unitsPerEm":                 "units-per-em",
	"vAlphabetic":                "v-alphabetic",
	"vHanging":                   "v-hanging",
	"vIdeographic":               "v-ideographic",
	"vMathematical":              "v-mathematical",
	"vectorEffect":               "vector-effect",
	"vertAdvY":                   "vert-adv-y",
	"vertOriginX":                "vert-origin-x",
	"vertOriginY":                "vert-origin-y",
	"wordSpacing":                "word-spacing",
	"writingMode":                "writing-mode",
	"xHeight":                    "x-height",
	"xlinkActuate":               "xlink:actuate",
	"xlinkArcrole":               "xlink:arcrole",
	"xlinkHref":                  "xlink:href",
	"xlinkRole":                  "xlink:role",
	"xlinkShow":                  "xlink:show",
	"xlinkTitle":                 "xlink:title",
	"xlinkType":                  "xlink:type",
	"xmlBase":                    "xml:base",
	"xmlLang":                    "xml:lang",
	"xmlSpace":                   "xml:space",
	"xmlnsXlink":                 "xmlns:xlink",
}

func svgAttributeName(prop string) string {
	if name, ok := svgAttributeNames[prop]; ok {
		return name
	}
	return prop
}

var dashLengthRegexp = regexp.MustCompile(`(?i)^[+-]?(?:\d+\.?\d*|\.\d+)(?:e[+-]?\d+)?(?:px)?$`)

// scaleDashes scales the lengths of `stroke-dasharray` or `stroke-dashoffset`
// without units, which are in user units like `pathLength`.
func scaleDashes(value any, scale float64) any {
	switch value := value.(type) {
	case float64:
		return value * scale
	case string:
		var b strings.Builder
		length := func(s string) {
			if dashLengthRegexp.MatchString(s) {
				s = numStr(jsRound(parseFloat(s)*scale*1000) / 1000)
			}
			b.WriteString(s)
		}
		start := 0
		for i, r := range value {
			if r == ',' || treeIsSpace(r) {
				length(value[start:i])
				b.WriteRune(r)
				start = i + len(string(r))
			}
		}
		length(value[start:])
		return b.String()
	}
	return value
}

// svgPaintProperties are the properties of the style of an <svg> that its content
// inherits.
var svgPaintProperties = [...]string{
	"fill", "fillOpacity", "fillRule", "stroke", "strokeWidth", "strokeOpacity",
	"strokeLinecap", "strokeLinejoin", "strokeDasharray", "strokeDashoffset",
	"strokeMiterlimit", "paintOrder", "shapeRendering",
}

// svgDataURLReplacer encodes what makes SVG unsuitable for a data URL. The other
// characters are kept. Ampersands are additionally encoded so inner XML entities
// survive the enclosing SVG parse.
var svgDataURLReplacer = strings.NewReplacer(
	"\r", "%0D", "\n", "%0A", "%", "%25", "#", "%23", "<", "%3C", ">", "%3E",
	"?", "%3F", "[", "%5B", "\\", "%5C", "]", "%5D", "^", "%5E", "`", "%60",
	"{", "%7B", "|", "%7C", "}", "%7D", `"`, "%22", "&", "%26",
)

// normalizePathData adds a move after `z`. After it, a command other than a move
// starts a subpath where the closed one started, which resvg can't parse. `m0 0`
// moves to that point first, which doesn't change the path.
func normalizePathData(data string) string {
	if !strings.ContainsAny(data, "zZ") {
		return data
	}
	var b strings.Builder
	for i := 0; i < len(data); i++ {
		b.WriteByte(data[i])
		if data[i]|0x20 != 'z' {
			continue
		}
		rest := strings.TrimLeft(data[i+1:], jsSpaces)
		if rest != "" && treeIsLetter(rest[0]) && rest[0]|0x20 != 'm' && rest[0]|0x20 != 'z' {
			b.WriteString("m0 0")
		}
	}
	return b.String()
}

// resolveSVGVariables resolves `var()` in an attribute or style value, like
// browsers do for presentation attributes. A value that is invalid then is nil, and
// left out.
func resolveSVGVariables(value any, variables cssVariables) any {
	s, ok := value.(string)
	if !ok || !strings.Contains(s, "var(") {
		return value
	}
	resolved := resolveVariables(s, variables)
	if s, ok := resolved.(string); ok && jsTrim(s) == "" {
		return nil
	}
	return resolved
}

// getSVGVariables returns the variables of an element of an SVG, with the inherited
// ones.
func getSVGVariables(style *Obj, inherited cssVariables) cssVariables {
	if style == nil {
		return inherited
	}
	variables, _ := extractCustomProperties(style)
	if variables.Len() == 0 {
		return inherited
	}
	return mergeVariables(inherited, variables)
}

// svgTextEngine is what drawing text needs of a font.
type svgTextEngine interface {
	xHeight() float64
	ascent(s string) float64
	descent(s string) float64
	measure(s string, style measureStyle) float64
	getSVG(s string, style glyphStyle, band *skipInkBand) glyphPaths
}

// svgSerializer serializes the elements of an inline SVG.
type svgSerializer struct {
	// env is nil for filters, whose images are resolved already.
	env           *renderEnv
	convertColors bool
	// getEngine returns the font for a style, or is nil if text isn't supported.
	getEngine func(style *svgTextStyle) svgTextEngine
}

// resolveColors resolves `currentColor` in an attribute or style value, and
// converts colors that SVG renderers may not support.
func (z *svgSerializer) resolveColors(value any, currentColor string) any {
	s, ok := value.(string)
	if !ok {
		return value
	}
	if strings.ToLower(s) == "currentcolor" {
		return currentColor
	}
	if z.convertColors {
		return convertColors(s, currentColor, nil)
	}
	return s
}

// currentColor is the color of an element with a style.
func (z *svgSerializer) currentColor(style *Obj, inherited string, variables cssVariables) string {
	color := resolveSVGVariables(style.Get("color"), variables)
	if !truthy(color) {
		return inherited
	}
	return str(z.resolveColors(color, inherited))
}

// textStyle is the text style of an element with props and a style.
func (z *svgSerializer) textStyle(props, style *Obj, inherited *svgTextStyle, variables cssVariables, currentColor string) *svgTextStyle {
	return getSVGTextStyle(props, style, inherited, func(value any) any {
		return z.resolveColors(resolveSVGVariables(value, variables), currentColor)
	})
}

func svgStyleOf(props *Obj) *Obj {
	style, _ := props.Get("style").(*Obj)
	return style
}

// svgRestProps returns props without the given ones.
func svgRestProps(props *Obj, without ...string) *Obj {
	rest := props.Clone()
	for _, name := range without {
		rest.Delete(name)
	}
	return rest
}

func (z *svgSerializer) translate(node any, inheritedColor string, inheritedVariables cssVariables, text *svgTextStyle, depth int) string {
	treeCheckDepth(depth)
	z.env.tick()
	switch n := node.(type) {
	case []any:
		var b strings.Builder
		for _, child := range n {
			b.WriteString(z.translate(child, inheritedColor, inheritedVariables, text, depth+1))
		}
		return b.String()
	case *Element:
		if n == nil {
			return ""
		}
		return z.translateElement(n, inheritedColor, inheritedVariables, text, depth)
	}
	if !truthy(node) {
		return ""
	}
	return escapeXML(node)
}

func (z *svgSerializer) translateElement(node *Element, inheritedColor string, inheritedVariables cssVariables, text *svgTextStyle, depth int) string {
	typ := node.Type
	style := svgStyleOf(node.Props)
	variables := getSVGVariables(style, inheritedVariables)
	currentColor := z.currentColor(style, inheritedColor, variables)

	if typ == "text" {
		if text == nil {
			throw("<text> nodes are not currently supported, please convert them to <path>")
		}
		// Text is drawn as the paths of its glyphs, in groups with the other
		// attributes of the text and its spans.
		colorOf := func(element *Element) string {
			if element == node {
				return currentColor
			}
			return z.currentColor(svgStyleOf(element.Props), currentColor, variables)
		}
		return z.renderText(node, text, func(element *Element, inherited *svgTextStyle) *svgTextStyle {
			return z.textStyle(element.Props, svgStyleOf(element.Props), inherited, variables, colorOf(element))
		}, func(element *Element, content string) string {
			return z.serialize("g", svgRestProps(element.Props, "children", "style"), svgStyleOf(element.Props),
				variables, colorOf(element), content, isSVGTextProperty)
		})
	}

	children := node.Props.Get("children")
	if typ == fragmentType {
		return z.translate(children, currentColor, variables, text, depth+1)
	}

	local := svgLocalName(typ)
	attributeName := node.Props.Get("attributeName")
	if attributeName == nil {
		attributeName = node.Props.Get("attributename")
	}
	if svgDeniedElements[local] || svgAnimatesUnsafe(local, str(attributeName)) {
		if z.env != nil && z.env.warn != nil {
			z.env.warn(Warning{Code: "svg-sanitized", Message: "<" + typ + "> was removed from an <svg>", Path: node.Path})
		}
		return ""
	}

	rest := svgRestProps(node.Props, "children", "style")
	var content string
	if local == "style" {
		// It only has text, which is CSS.
		var b strings.Builder
		formTextContent(&b, children, depth+1)
		css, _ := safeCSS(z.cssEnv(), b.String(), 0)
		content = escapeXML(css)
	} else {
		if text != nil {
			text = z.textStyle(rest, style, text, variables, currentColor)
		}
		content = z.translate(children, currentColor, variables, text, depth+1)
	}
	return z.serialize(typ, rest, style, variables, currentColor, content, nil)
}

func (z *svgSerializer) cssEnv() *renderEnv {
	if z.env == nil {
		return &renderEnv{}
	}
	return z.env
}

// safeAttributes removes what's unsafe from the attributes of an element.
func (z *svgSerializer) safeAttributes(typ string, attrs *Obj) *Obj {
	safe := &Obj{entries: make([]objEntry, 0, attrs.Len())}
	local := svgLocalName(typ)
	for _, entry := range attrs.entries {
		switch value := entry.val.(type) {
		case nil, float64, int, bool, nullType:
			// Event handlers can't do anything with these, but have no use either.
			if strings.HasPrefix(svgLocalName(entry.key), "on") {
				continue
			}
		default:
			text := str(value)
			name := strings.ToLower(entry.key)
			if name == "xmlns" || strings.HasPrefix(name, "xmlns:") {
				if isUnsafeNamespace(text) {
					continue
				}
			} else if s, ok := safeSVGAttribute(z.cssEnv(), local, entry.key, text, 0); !ok {
				continue
			} else if s != text {
				entry.val = s
			}
		}
		safe.Set(entry.key, entry.val)
	}
	return safe
}

// serialize serializes an element of an SVG with its attributes and style, without
// the ones that skip returns true for.
func (z *svgSerializer) serialize(typ string, props, style *Obj, variables cssVariables, currentColor, content string, skip func(name string) bool) string {
	attrs := &Obj{}
	for _, entry := range props.entries {
		if skip != nil && skip(entry.key) {
			continue
		}
		value := resolveSVGVariables(entry.val, variables)
		if value == nil {
			continue
		}
		value = z.resolveColors(value, currentColor)
		if (entry.key == "href" || entry.key == "xlinkHref") && typ == "image" && z.env != nil {
			if !truthy(value) {
				continue
			}
			value = orUndef(resolveImageData(z.env, value).src)
		}
		if entry.key == "d" {
			if d, ok := value.(string); ok {
				value = normalizePathData(d)
			}
		}
		attrs.Set(svgAttributeName(entry.key), value)
	}

	// Dashes are scaled by the `pathLength` of the shape, which renderers like
	// resvg don't support, so they're scaled to its actual length instead.
	dashScale := 1.0
	if value := attrs.Get("pathLength"); value != nil {
		pathLength := parseFloat(str(value))
		if length := getShapeLength(typ, attrs); pathLength > 0 && length != nil && *length > 0 {
			dashScale = *length / pathLength
		}
		attrs.Delete("pathLength")
	}
	if dashScale != 1 {
		for _, name := range [...]string{"stroke-dasharray", "stroke-dashoffset"} {
			if value := attrs.Get(name); value != nil {
				attrs.Set(name, scaleDashes(value, dashScale))
			}
		}
	}

	if style != nil {
		var declarations []string
		for _, entry := range style.entries {
			// Custom properties are resolved above.
			if strings.HasPrefix(entry.key, "--") || skip != nil && skip(entry.key) {
				continue
			}
			var resolved any = currentColor
			if entry.key != "color" {
				resolved = resolveSVGVariables(entry.val, variables)
				if resolved == nil {
					continue
				}
				if dashScale != 1 && (entry.key == "strokeDasharray" || entry.key == "strokeDashoffset") {
					resolved = scaleDashes(resolved, dashScale)
				}
				resolved = z.resolveColors(resolved, currentColor)
			}
			declarations = append(declarations, midline(entry.key)+":"+str(resolved))
		}
		if len(declarations) > 0 {
			attrs.Set("style", strings.Join(declarations, ";"))
		}
	}

	return xmlString(typ, z.safeAttributes(typ, attrs), content)
}

// serializeSVGFilter serializes an SVG <filter> of the document with an id, for the
// elements that reference it with `filter: url(#id)`.
func serializeSVGFilter(node *Element, id, inheritedColor string, convertColors bool) string {
	clone := *node
	clone.Props = node.Props.Clone()
	clone.Props.Set("id", id)
	z := &svgSerializer{convertColors: convertColors}
	return z.translate(&clone, inheritedColor, nil, nil, 0)
}

// preProcessNode resolves the images of the tree. The SVG <filter> elements with an
// id are added to filters, the first one for each id, like getElementById().
func preProcessNode(env *renderEnv, node any, filters map[string]*Element) {
	var sources []any
	seen := map[string]bool{}
	add := func(src any) {
		if s, ok := src.(string); ok {
			if seen[s] {
				return
			}
			seen[s] = true
		}
		sources = append(sources, src)
	}
	var walk func(node any, depth int)
	walk = func(node any, depth int) {
		treeCheckDepth(depth)
		switch node := node.(type) {
		case []any:
			for _, child := range node {
				walk(child, depth+1)
			}
		case *Element:
			if node == nil {
				return
			}
			env.tick()
			switch node.Type {
			case "image":
				src := node.Props.Get("href")
				if !truthy(src) {
					src = node.Props.Get("xlinkHref")
				}
				if truthy(src) {
					add(src)
				}
			case "img":
				add(node.Props.Get("src"))
			case "filter":
				if id, ok := node.Props.Get("id").(string); ok && filters != nil && filters[id] == nil {
					filters[id] = node
				}
			}
			walk(node.Props.Get("children"), depth+1)
		}
	}
	walk(node, 0)

	for _, src := range sources {
		resolveImageData(env, src)
	}
	for id, filter := range filters {
		filters[id] = resolveFilterImages(env, filter, 0).(*Element)
	}
}

// resolveFilterImages replaces the sources of images in a filter, as
// serializeSVGFilter can't resolve them.
func resolveFilterImages(env *renderEnv, node any, depth int) any {
	treeCheckDepth(depth)
	switch node := node.(type) {
	case []any:
		list := make([]any, len(node))
		for i, child := range node {
			list[i] = resolveFilterImages(env, child, depth+1)
		}
		return list
	case *Element:
		if node == nil {
			return node
		}
		clone := *node
		clone.Props = node.Props.Clone()
		if children := node.Props.Get("children"); children != nil {
			clone.Props.Set("children", resolveFilterImages(env, children, depth+1))
		}
		if node.Type == "image" {
			for _, prop := range [...]string{"href", "xlinkHref"} {
				if src := node.Props.Get(prop); truthy(src) {
					clone.Props.Set(prop, orUndef(resolveImageData(env, src).src))
				}
			}
		}
		return &clone
	}
	return node
}

// svgNodeToImage is SVGNodeToImage: it returns a data URI.
func svgNodeToImage(env *renderEnv, node *Element, inheritedColor string, variables cssVariables, text *svgTextContext) string {
	z := &svgSerializer{env: env, convertColors: env.convertColors}
	var inherited *svgTextStyle
	if text != nil {
		inherited = &text.style
		z.getEngine = func(style *svgTextStyle) svgTextEngine {
			return text.font.getEngine(style.fontSize, "normal", obj(
				"fontFamily", style.fontFamily,
				"fontWeight", style.fontWeight,
				"fontStyle", style.fontStyle,
			), text.locale)
		}
	}
	return z.image(node, inheritedColor, variables, inherited)
}

func (z *svgSerializer) image(node *Element, inheritedColor string, inheritedVariables cssVariables, text *svgTextStyle) string {
	props := node.Props
	style := svgStyleOf(props)
	// Its transform is of the element's box instead, see layout.
	rest := svgRestProps(props, "viewBox", "viewbox", "width", "height", "className", "style", "children", "transform")
	viewBox := props.Get("viewBox")
	if !truthy(viewBox) {
		viewBox = props.Get("viewbox")
	}

	// We directly assign the xmlns attribute here to deduplicate.
	rest.Set("xmlns", svgNS)

	variables := getSVGVariables(style, inheritedVariables)
	currentColor := z.currentColor(style, inheritedColor, variables)

	// ratio = height / width
	ratio := math.NaN()
	if truthy(viewBox) {
		width, height := imageViewBoxSize(parseViewBox(str(viewBox)))
		ratio = height / width
	}
	// A missing size follows from the other one and the ratio of the viewBox.
	width, height := props.Get("width"), props.Get("height")
	if !truthy(width) {
		width = nil
		if truthy(ratio) && truthy(height) {
			width = toNumber(height) / ratio
		}
	}
	if !truthy(height) {
		height = nil
		if truthy(ratio) && truthy(width) {
			height = toNumber(width) * ratio
		}
	}
	// Sizes that are still missing are left out.
	rest.Set("width", width)
	rest.Set("height", height)
	if truthy(viewBox) {
		rest.Set("viewBox", viewBox)
	}

	attrs := &Obj{}
	for _, entry := range rest.entries {
		value := resolveSVGVariables(entry.val, variables)
		if value == nil {
			continue
		}
		attrs.Set(svgAttributeName(entry.key), z.resolveColors(value, currentColor))
	}
	// Its style overrides its presentation attributes, and is inherited by its
	// content. Other properties, e.g. its size, are of its box.
	for _, prop := range svgPaintProperties {
		value := resolveSVGVariables(style.Get(prop), variables)
		if isNullish(value) || value == any("") {
			continue
		}
		attrs.Set(svgAttributeName(prop), z.resolveColors(value, currentColor))
	}

	if text != nil {
		text = z.textStyle(rest, style, text, variables, currentColor)
	}
	content := z.translate(props.Get("children"), currentColor, variables, text, 0)
	svg := xmlString("svg", z.safeAttributes("svg", attrs), content)
	checkSVGSize(z.cssEnv(), len(svg))
	return "data:image/svg+xml;utf8," + svgDataURLReplacer.Replace(svg)
}
