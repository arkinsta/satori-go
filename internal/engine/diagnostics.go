// SPDX-License-Identifier: MPL-2.0

package engine

import (
	"fmt"
	"sort"
	"strings"
	"sync"
)

// The properties that have an effect, besides the longhands and logical
// properties that are derived from them. Satori ignores others silently.
const supportedProperties = `
display position float clear zIndex visibility color margin marginTop marginRight marginBottom marginLeft
marginInline marginInlineStart marginInlineEnd marginBlock marginBlockStart marginBlockEnd
top right bottom left inset insetInline insetInlineStart insetInlineEnd insetBlock insetBlockStart insetBlockEnd
padding paddingTop paddingRight paddingBottom paddingLeft paddingInline paddingInlineStart paddingInlineEnd
paddingBlock paddingBlockStart paddingBlockEnd
width height inlineSize blockSize aspectRatio minWidth minHeight maxWidth maxHeight
minInlineSize minBlockSize maxInlineSize maxBlockSize
border borderWidth borderStyle borderColor
borderTop borderRight borderBottom borderLeft borderTopWidth borderRightWidth borderBottomWidth borderLeftWidth
borderTopStyle borderRightStyle borderBottomStyle borderLeftStyle
borderTopColor borderRightColor borderBottomColor borderLeftColor
borderInline borderInlineWidth borderInlineStyle borderInlineColor borderInlineStart borderInlineEnd
borderInlineStartWidth borderInlineStartStyle borderInlineStartColor borderInlineEndWidth borderInlineEndStyle borderInlineEndColor
borderBlock borderBlockWidth borderBlockStyle borderBlockColor borderBlockStart borderBlockEnd
borderBlockStartWidth borderBlockStartStyle borderBlockStartColor borderBlockEndWidth borderBlockEndStyle borderBlockEndColor
outline outlineWidth outlineStyle outlineColor outlineOffset
borderRadius borderTopLeftRadius borderTopRightRadius borderBottomLeftRadius borderBottomRightRadius
borderStartStartRadius borderStartEndRadius borderEndStartRadius borderEndEndRadius
cornerShape cornerTopLeftShape cornerTopRightShape cornerBottomLeftShape cornerBottomRightShape
cornerTopShape cornerRightShape cornerBottomShape cornerLeftShape
flex flexFlow flexDirection flexWrap flexGrow flexShrink flexBasis alignItems alignContent alignSelf justifyContent
gap rowGap columnGap gridGap gridRowGap gridColumnGap order
gridTemplateColumns gridTemplateRows gridTemplateAreas gridTemplate gridAutoColumns gridAutoRows gridAutoFlow
gridRow gridColumn gridArea gridRowStart gridRowEnd gridColumnStart gridColumnEnd grid
justifyItems justifySelf placeItems placeContent placeSelf
listStyle listStyleType listStylePosition listStyleImage counterReset counterIncrement counterSet content
font fontFamily fontSize fontWeight fontStyle fontSynthesis fontSynthesisWeight fontSynthesisStyle
fontFeatureSettings fontKerning fontVariant fontVariantCaps fontVariantNumeric fontVariantLigatures
fontVariantPosition fontVariantEastAsian fontVariantAlternates fontVariantEmoji
direction tabSize writingMode textAlign textIndent verticalAlign textTransform textOverflow
textDecoration textDecorationLine textDecorationStyle textDecorationColor textDecorationThickness textDecorationSkipInk
textUnderlineOffset textShadow lineHeight letterSpacing wordSpacing whiteSpace whiteSpaceCollapse wordBreak
overflowWrap wordWrap textWrap textWrapMode textWrapStyle textFit
background backgroundColor backgroundImage backgroundPosition backgroundSize backgroundClip backgroundRepeat
backgroundOrigin backgroundBlendMode backgroundPositionX backgroundPositionY WebkitBackgroundClip
transform translate rotate scale transformOrigin transformStyle backfaceVisibility perspective perspectiveOrigin
objectFit objectPosition opacity mixBlendMode isolation boxSizing boxShadow overflow overflowX overflowY overflowClipMargin
filter backdropFilter WebkitBackdropFilter clipPath lineClamp WebkitLineClamp WebkitBoxOrient
mask maskImage maskPosition maskSize maskRepeat maskOrigin maskClip maskComposite
WebkitMask WebkitMaskImage WebkitMaskPosition WebkitMaskSize WebkitMaskRepeat WebkitMaskOrigin WebkitMaskClip
WebkitTextStroke WebkitTextStrokeWidth WebkitTextStrokeColor WebkitTextFillColor paintOrder all`

// Properties that can't have an effect in an image, so ignoring them isn't
// worth a warning.
const harmlessProperties = `
cursor pointerEvents userSelect WebkitUserSelect touchAction willChange WebkitFontSmoothing MozOsxFontSmoothing
textRendering transition transitionProperty transitionDuration transitionDelay transitionTimingFunction
scrollBehavior scrollbarWidth WebkitTapHighlightColor appearance WebkitAppearance resize caretColor accentColor
containerType containerName container contain contentVisibility colorScheme
containIntrinsicSize containIntrinsicWidth containIntrinsicHeight containIntrinsicBlockSize containIntrinsicInlineSize`

type propertyTable struct {
	known map[string]bool
	names []string
}

var knownProperties = sync.OnceValue(func() propertyTable {
	t := propertyTable{known: map[string]bool{}}
	for _, name := range strings.Fields(supportedProperties) {
		t.known[name] = true
		t.names = append(t.names, name)
	}
	for _, name := range strings.Fields(harmlessProperties) {
		t.known[name] = true
	}
	sort.Strings(t.names)
	return t
})

// kebabCase is the name of a property in CSS.
func kebabCase(name string) string {
	var b strings.Builder
	for i := 0; i < len(name); i++ {
		if c := name[i]; c >= 'A' && c <= 'Z' {
			b.WriteByte('-')
			b.WriteByte(c + 'a' - 'A')
		} else {
			b.WriteByte(c)
		}
	}
	return b.String()
}

// nearest returns the candidate with the fewest edits, if it's close enough to be
// what was meant.
func nearest(name string, candidates []string) string {
	if len(name) < 3 || len(name) > 40 {
		return ""
	}
	limit := max(1, len(name)/5)
	best := ""
	for _, c := range candidates {
		if d := editDistance(strings.ToLower(name), strings.ToLower(c), limit); d <= limit {
			best, limit = c, d-1
		}
		if limit < 0 {
			break
		}
	}
	return best
}

// editDistance counts insertions, deletions, substitutions and swaps of
// neighbours. It returns limit+1 when there are more than limit.
func editDistance(a, b string, limit int) int {
	if len(a)-len(b) > limit || len(b)-len(a) > limit {
		return limit + 1
	}
	before, previous, current := make([]int, len(b)+1), make([]int, len(b)+1), make([]int, len(b)+1)
	for j := range previous {
		previous[j] = j
	}
	for i := 1; i <= len(a); i++ {
		current[0] = i
		least := i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			current[j] = min(previous[j]+1, current[j-1]+1, previous[j-1]+cost)
			if i > 1 && j > 1 && a[i-1] == b[j-2] && a[i-2] == b[j-1] {
				current[j] = min(current[j], before[j-2]+1)
			}
			least = min(least, current[j])
		}
		if least > limit {
			return limit + 1
		}
		before, previous, current = previous, current, before
	}
	return previous[len(b)]
}

// genericFamilies don't name a font, so text uses the first font for them.
var genericFamilies = map[string]bool{
	"serif": true, "sans-serif": true, "monospace": true, "cursive": true, "fantasy": true, "system-ui": true,
	"ui-serif": true, "ui-sans-serif": true, "ui-monospace": true, "ui-rounded": true, "math": true, "emoji": true,
	"inherit": true, "initial": true, "unset": true, "revert": true, "-apple-system": true, "blinkmacsystemfont": true,
}

// diagnose warns about properties that have no effect, and fonts that aren't
// loaded, in inline styles. Satori ignores both silently.
func diagnose(env *renderEnv, tree any, fonts []*FontFile) {
	families := map[string]bool{}
	var familyNames []string
	for _, f := range fonts {
		if lower := strings.ToLower(f.Name); !families[lower] {
			families[lower] = true
			familyNames = append(familyNames, f.Name)
		}
	}
	if len(fonts) == 0 {
		env.warn(Warning{Code: "no-fonts", Message: "There are no fonts, so text can't be drawn", Suggestion: "Add at least one font to Fonts"})
	}
	var visit func(node any)
	visit = func(node any) {
		switch n := node.(type) {
		case []any:
			for _, child := range n {
				visit(child)
			}
		case *Element:
			env.tick()
			if n.Type == "svg" {
				// SVG has other properties, which are kept for the renderer.
				return
			}
			if n.Type == "table" {
				env.warn(Warning{
					Code: "unsupported-element", Path: n.Path, Message: "Tables aren't supported, so the cells are laid out like other text",
					Suggestion: "Use elements with display: grid or flex",
				})
			}
			style, _ := n.Props.Get("style").(*Obj)
			for _, prop := range style.Keys() {
				diagnoseProperty(env, n.Path, CSSPropertyName(prop))
			}
			if family, ok := style.Get("fontFamily").(string); ok && len(fonts) > 0 && !strings.Contains(family, "var(") {
				diagnoseFamily(env, n.Path, family, families, familyNames)
			}
			visit(n.Props.Get("children"))
		}
	}
	visit(tree)
}

func diagnoseProperty(env *renderEnv, path, prop string) {
	table := knownProperties()
	if strings.HasPrefix(prop, "--") || strings.HasPrefix(prop, "_") || table.known[prop] {
		return
	}
	if len(prop) > 60 {
		prop = strings.ToValidUTF8(prop[:60], "") + "…"
	}
	w := Warning{
		Code: "unsupported-property", Path: path, Property: prop,
		Message: fmt.Sprintf("The CSS property %q isn't supported, so it's ignored", kebabCase(prop)),
	}
	if name := nearest(prop, table.names); name != "" {
		w.Suggestion = fmt.Sprintf("Did you mean %q?", kebabCase(name))
	}
	env.warn(w)
}

// diagnoseFamily warns when none of the families is loaded.
func diagnoseFamily(env *renderEnv, path, family string, loaded map[string]bool, names []string) {
	first := ""
	for _, name := range splitCSS(family, ',') {
		name = strings.Trim(jsTrim(name), `"'`)
		lower := strings.ToLower(name)
		if name == "" || loaded[lower] || genericFamilies[lower] {
			return
		}
		if first == "" {
			first = name
		}
	}
	if first == "" {
		return
	}
	if len(first) > 60 {
		first = strings.ToValidUTF8(first[:60], "") + "…"
	}
	w := Warning{
		Code: "unknown-font", Path: path, Property: "fontFamily",
		Message: fmt.Sprintf("The font %q isn't loaded, so %q is used instead", first, names[0]),
	}
	if name := nearest(first, names); name != "" {
		w.Suggestion = fmt.Sprintf("Did you mean %q?", name)
	}
	env.warn(w)
}
