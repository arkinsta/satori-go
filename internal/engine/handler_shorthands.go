// SPDX-License-Identifier: MPL-2.0
// Derived from Satori's src/handler/shorthands.ts.

package engine

// shorthandLonghands are the longhands of shorthand properties, in the camel
// case of inline styles. Shorthands of shorthands, e.g. `border`, list both.
// Properties with the same prefix aren't always longhands, e.g. `flexDirection`
// isn't one of `flex`, and `borderRadius` isn't one of `border`.
var shorthandLonghands = map[string][]string{
	"margin":  {"marginTop", "marginRight", "marginBottom", "marginLeft"},
	"padding": {"paddingTop", "paddingRight", "paddingBottom", "paddingLeft"},
	"inset":   {"top", "right", "bottom", "left"},
	"border": {
		"borderWidth", "borderStyle", "borderColor",
		"borderTop", "borderRight", "borderBottom", "borderLeft",
		"borderImage",
	},
	"borderWidth":  {"borderTopWidth", "borderRightWidth", "borderBottomWidth", "borderLeftWidth"},
	"borderStyle":  {"borderTopStyle", "borderRightStyle", "borderBottomStyle", "borderLeftStyle"},
	"borderColor":  {"borderTopColor", "borderRightColor", "borderBottomColor", "borderLeftColor"},
	"borderTop":    {"borderTopWidth", "borderTopStyle", "borderTopColor"},
	"borderRight":  {"borderRightWidth", "borderRightStyle", "borderRightColor"},
	"borderBottom": {"borderBottomWidth", "borderBottomStyle", "borderBottomColor"},
	"borderLeft":   {"borderLeftWidth", "borderLeftStyle", "borderLeftColor"},
	"borderRadius": {
		"borderTopLeftRadius", "borderTopRightRadius", "borderBottomRightRadius", "borderBottomLeftRadius",
	},
	"borderImage": {
		"borderImageSource", "borderImageSlice", "borderImageWidth", "borderImageOutset", "borderImageRepeat",
	},
	"outline": {"outlineColor", "outlineStyle", "outlineWidth"},
	"background": {
		"backgroundColor", "backgroundImage", "backgroundPosition", "backgroundSize", "backgroundRepeat",
		"backgroundOrigin", "backgroundClip", "backgroundAttachment",
	},
	"backgroundPosition": {"backgroundPositionX", "backgroundPositionY"},
	"font": {
		"fontStyle", "fontVariant", "fontWeight", "fontStretch", "fontSize", "lineHeight", "fontFamily",
		"fontKerning", "fontSizeAdjust",
	},
	"fontVariant": {
		"fontVariantCaps", "fontVariantNumeric", "fontVariantLigatures", "fontVariantEastAsian",
		"fontVariantPosition", "fontVariantAlternates", "fontVariantEmoji",
	},
	"fontSynthesis": {
		"fontSynthesisWeight", "fontSynthesisStyle", "fontSynthesisSmallCaps", "fontSynthesisPosition",
	},
	"textDecoration": {
		"textDecorationLine", "textDecorationStyle", "textDecorationColor", "textDecorationThickness",
	},
	"listStyle":    {"listStyleType", "listStylePosition", "listStyleImage"},
	"flex":         {"flexGrow", "flexShrink", "flexBasis"},
	"flexFlow":     {"flexDirection", "flexWrap"},
	"gap":          {"rowGap", "columnGap"},
	"grid":         {"gridTemplate", "gridAutoRows", "gridAutoColumns", "gridAutoFlow"},
	"gridTemplate": {"gridTemplateRows", "gridTemplateColumns", "gridTemplateAreas"},
	"gridArea":     {"gridRow", "gridColumn"},
	"gridRow":      {"gridRowStart", "gridRowEnd"},
	"gridColumn":   {"gridColumnStart", "gridColumnEnd"},
	"placeContent": {"alignContent", "justifyContent"},
	"placeItems":   {"alignItems", "justifyItems"},
	"placeSelf":    {"alignSelf", "justifySelf"},
	"overflow":     {"overflowX", "overflowY"},
	"mask": {
		"maskImage", "maskPosition", "maskSize", "maskRepeat", "maskOrigin", "maskClip", "maskComposite", "maskMode",
	},
	// Satori stores these shorthands as its own longhands.
	"textShadow":       {"textShadowOffset", "textShadowColor", "textShadowRadius"},
	"WebkitTextStroke": {"WebkitTextStrokeWidth", "WebkitTextStrokeColor"},
}

// longhandSets has the longhands of each shorthand, recursively.
var longhandSets = func() map[string]map[string]bool {
	sets := make(map[string]map[string]bool, len(shorthandLonghands))
	var add func(set map[string]bool, prop string)
	add = func(set map[string]bool, prop string) {
		for _, longhand := range shorthandLonghands[prop] {
			set[longhand] = true
			add(set, longhand)
		}
	}
	for prop := range shorthandLonghands {
		sets[prop] = map[string]bool{}
		add(sets[prop], prop)
	}
	return sets
}()

// isLonghandOf tells whether key is the property prop or one of its longhands.
func isLonghandOf(key, prop string) bool { return key == prop || longhandSets[prop][key] }
