// SPDX-License-Identifier: MPL-2.0
// Derived from Satori's src/list-marker.ts.

package engine

import (
	"math"
	"strings"
)

// Counters and the markers of list items.
// https://www.w3.org/TR/css-lists-3/

type counterScope struct {
	value float64
	// scope is the parent of the element that created it, which ends its scope.
	scope    string
	reversed bool
}

// counters are the counters in scope while elements are laid out in tree order. A
// counter created by an element is in scope for its descendants, its following
// siblings and their descendants.
type counters struct{ stacks map[string][]counterScope }

func newCounters() *counters { return &counters{stacks: map[string][]counterScope{}} }

// closeScope ends the scope of the counters created by the children of an
// element.
func (c *counters) closeScope(parent string) {
	for name, stack := range c.stacks {
		n := len(stack)
		for n > 0 && stack[n-1].scope == parent {
			n--
		}
		if n == 0 {
			delete(c.stacks, name)
		} else if n < len(stack) {
			c.stacks[name] = stack[:n]
		}
	}
}

func (c *counters) reset(name string, value float64, scope string, reversed bool) {
	stack := c.stacks[name]
	// It replaces a counter created by a preceding sibling.
	if n := len(stack); n > 0 && stack[n-1].scope == scope {
		stack = stack[:n-1]
	}
	c.stacks[name] = append(stack, counterScope{value, scope, reversed})
}

func (c *counters) innermost(name, scope string) *counterScope {
	if len(c.stacks[name]) == 0 {
		c.reset(name, 0, scope, false)
	}
	stack := c.stacks[name]
	return &stack[len(stack)-1]
}

func (c *counters) increment(name string, by float64, scope string) {
	c.innermost(name, scope).value += by
}

func (c *counters) set(name string, value float64, scope string) {
	c.innermost(name, scope).value = value
}

func (c *counters) isReversed(name string) bool {
	stack := c.stacks[name]
	return len(stack) > 0 && stack[len(stack)-1].reversed
}

func (c *counters) value(name string) float64 {
	stack := c.stacks[name]
	if len(stack) == 0 {
		return 0
	}
	return stack[len(stack)-1].value
}

// values returns the values of the counters with a name, from the outermost one.
func (c *counters) values(name string) []float64 {
	stack := c.stacks[name]
	if len(stack) == 0 {
		return []float64{0}
	}
	values := make([]float64, len(stack))
	for i := range stack {
		values[i] = stack[i].value
	}
	return values
}

// getCounterText returns the text of `counter()`, or `counters()` with a
// separator, in generated content.
func getCounterText(c *counters, name string, separator any, counterStyle string) string {
	s, ok := separator.(string)
	if !ok {
		return formatCounter(c.value(name), counterStyle)
	}
	values := c.values(name)
	parts := make([]string, len(values))
	for i, value := range values {
		parts[i] = formatCounter(value, counterStyle)
	}
	return strings.Join(parts, s)
}

func markerStyleOf(e *Element) *Obj {
	style, _ := e.Props.Get("style").(*Obj)
	return style
}

// markerDisplay is the `display` of an element from its style and preset.
func markerDisplay(e *Element) string {
	display := markerStyleOf(e).Get("display")
	if isNullish(display) {
		display = presets[e.Type].Get("display")
	}
	return jsTrim(str(formNullish(display, "inline")))
}

func markerParseList(value any) []string {
	s, _ := value.(string)
	return treeFields(s)
}

var markerListElements = treeSet("ol", "ul", "menu", "dir")

// markerChanges returns how an element changes a counter, from its style and
// attributes.
func markerChanges(e *Element, name string) (increment, set *float64, resetsCounter bool) {
	style := markerStyleOf(e)
	amount := func(prop string, fallback float64) *float64 {
		tokens := markerParseList(style.Get(prop))
		for i, token := range tokens {
			if token != name && token != "reversed("+name+")" {
				continue
			}
			if i+1 < len(tokens) {
				if next := parseInt(tokens[i+1]); next == next {
					return &next
				}
			}
			return &fallback
		}
		return nil
	}
	increment = amount("counterIncrement", 1)
	set = amount("counterSet", 0)
	if name == "list-item" && markerDisplay(e) == "list-item" {
		if increment == nil {
			increment = ptr(-1.0)
		}
		if set == nil && e.Type == "li" {
			if value := parseInt(str(e.Props.Get("value"))); value == value {
				set = &value
			}
		}
	}
	resetsCounter = amount("counterReset", 0) != nil || name == "list-item" && markerListElements[e.Type]
	return increment, set, resetsCounter
}

// markerFlatChildren is [].concat(children ?? []).flat().
func markerFlatChildren(children any) []any {
	if isNullish(children) {
		return nil
	}
	list, ok := children.([]any)
	if !ok {
		return []any{children}
	}
	flat := make([]any, 0, len(list))
	for _, item := range list {
		if nested, ok := item.([]any); ok {
			flat = append(flat, nested...)
		} else {
			flat = append(flat, item)
		}
	}
	return flat
}

// getReversedStart returns the initial value of a `reversed()` counter without a
// value, from the elements in its scope that change it: the number of list items
// in a reversed list.
// https://www.w3.org/TR/css-lists-3/#instantiating-counters
func getReversedStart(children []any, name string) float64 {
	num := 0.0
	first, done := true, false
	var visit func(nodes []any, depth int)
	visit = func(nodes []any, depth int) {
		treeCheckDepth(depth)
		for _, node := range nodes {
			e, ok := node.(*Element)
			if done || !ok || e == nil || markerDisplay(e) == "none" {
				continue
			}
			increment, set, resetsCounter := markerChanges(e, name)
			if increment != nil || set != nil {
				negated := 0.0
				if increment != nil {
					negated = -*increment
				}
				if first {
					num += negated
					first = false
				}
				if set != nil {
					num += *set
					done = true
					return
				}
				num += negated
			}
			// Descendants of a nested counter are in its scope.
			if !resetsCounter {
				visit(markerFlatChildren(e.Props.Get("children")), depth+1)
			}
		}
	}
	visit(children, 0)
	return num
}

// applyCounters applies `counter-reset`, `counter-increment` and `counter-set`, in
// order.
func applyCounters(c *counters, style *Obj, scope string, children []any) {
	resets, _ := style.Get("counterReset").([]counterChange)
	increments, _ := style.Get("counterIncrement").([]counterChange)
	sets, _ := style.Get("counterSet").([]counterChange)
	valueOr := func(value *float64, fallback float64) float64 {
		if value == nil {
			return fallback
		}
		return *value
	}
	for _, change := range resets {
		value := 0.0
		if change.value != nil {
			value = *change.value
		} else if change.reversed {
			value = getReversedStart(children, change.name)
		}
		c.reset(change.name, value, scope, change.reversed)
	}
	explicit := false
	for _, change := range increments {
		c.increment(change.name, valueOr(change.value, 1), scope)
		explicit = explicit || change.name == "list-item"
	}
	// List items increment `list-item`, unless it's incremented explicitly.
	if truthy(style.Get("__listItem")) && !explicit {
		c.increment("list-item", ternary(c.isReversed("list-item"), -1.0, 1), scope)
	}
	for _, change := range sets {
		c.set(change.name, valueOr(change.value, 0), scope)
	}
}

func markerSpan(style *Obj, children any) *Element {
	return newElement("span", obj("style", style, "children", children, "__marker", true))
}

// markerFont is the styles of the marker that it inherits from its list item.
func markerFont(style *Obj) *Obj {
	font := obj()
	for _, prop := range [...]string{
		"color", "fontFamily", "fontSize", "fontWeight", "fontStyle",
		"lineHeight", "letterSpacing", "wordSpacing",
	} {
		if value := style.Get(prop); value != nil {
			font.Set(prop, value)
		}
	}
	return font.Assign(obj(
		"textTransform", "none",
		"textDecoration", "none",
		"whiteSpace", "pre",
		// Like `font-variant-numeric: tabular-nums` of `::marker`.
		"fontFeatureSettings", `"tnum"`,
	))
}

// markerTrailingSpace is the spaces at the end of an inside marker. Like in
// browsers, the line can break after them, as the `white-space` of the list item
// applies there.
func markerTrailingSpace(font *Obj, spaces string) *Element {
	return markerSpan(font.Clone().Assign(obj("whiteSpace", "pre-wrap")), spaces)
}

// markerURL returns the URL of `url(...)`, without quotes.
func markerURL(image string) (string, bool) {
	image = jsTrim(image)
	n := len(image)
	if n < 5 || !strings.EqualFold(image[:4], "url(") || image[n-1] != ')' {
		return "", false
	}
	url := image[4 : n-1]
	if n := len(url); n >= 2 && (url[0] == '"' || url[0] == '\'') && url[n-1] == url[0] {
		url = url[1 : n-1]
	}
	return url, true
}

// getListMarker returns the elements of the marker of a list item, to be laid out
// at the start of its first line. Outside markers take no space. ascent is the
// rounded ascent of the list item's font.
//
// Symbols are drawn as shapes, sized and positioned like in Chrome.
func getListMarker(style *Obj, value, ascent float64) []*Element {
	typ := str(formNullish(style.Get("listStyleType"), "disc"))
	image := str(formNullish(style.Get("listStyleImage"), "none"))
	outside := style.Get("listStylePosition") != any("inside")
	font := markerFont(style)

	if url, ok := markerURL(image); ok {
		// Images sit on the baseline, 7px from the content.
		imgStyle := obj("marginRight", 7.0)
		if outside {
			imgStyle.Set("flexShrink", 0.0)
		}
		img := newElement("img", obj("src", url, "style", imgStyle, "__naturalSize", true))
		if !outside {
			return []*Element{img}
		}
		return []*Element{markerSpan(font.Assign(obj(
			"display", "inline-flex",
			"width", 0.0,
			"justifyContent", "flex-end",
			"alignItems", "baseline",
		)), []any{img})}
	}

	if typ == "none" {
		return nil
	}

	name := strings.ToLower(typ)
	if symbolMarkers[name] {
		offset := math.Floor(ascent * 2 / 3)
		disclosure := strings.HasPrefix(name, "disclosure")
		size := math.Floor((offset + 1) / 2)
		top := math.Floor(3 * (ascent - offset) / 2)
		if disclosure {
			size = float64(toNumber(style.Get("fontSize")) * 0.66)
			top = ascent - size
		}
		// Outside markers start before the content, and take no space.
		left := 0.0
		var marginRight any
		switch {
		case outside:
			left = -(offset + 7)
			if disclosure {
				left = -(size + 8)
			}
			marginRight = -left - size
		case disclosure:
			marginRight = "0.4em"
		default:
			marginRight = "calc(1.1em - " + numStr(size) + "px)"
		}
		color := style.Get("color")
		shape := font.Clone().Assign(obj(
			"display", "inline-block",
			"width", size,
			"height", size,
			// Its baseline is the bottom of its margin box.
			"marginBottom", ascent-top-size,
			"marginLeft", left,
			"marginRight", marginRight,
			"backgroundColor", color,
		))
		switch name {
		case "disc":
			shape.Set("borderRadius", "50%")
		case "circle":
			// A 1px stroke centered on the edge of the circle.
			if outside {
				marginRight = -left - size - 0.5
			} else {
				marginRight = "calc(1.1em - " + numStr(size+0.5) + "px)"
			}
			shape.Assign(obj(
				"width", size+1,
				"height", size+1,
				"marginLeft", left-0.5,
				"marginBottom", ascent-top-size-0.5,
				"marginRight", marginRight,
				"backgroundColor", "transparent",
				"boxSizing", "border-box",
				"border", "1px solid "+str(color),
				"borderRadius", "50%",
			))
		case "disclosure-open":
			shape.Set("clipPath", "polygon(0 0, 100% 0, 50% 86.6%)")
		case "disclosure-closed":
			shape.Set("clipPath", "polygon(0 0, 86.6% 50%, 0 100%)")
		}
		marker := markerSpan(shape, nil)
		if outside || disclosure {
			return []*Element{marker}
		}
		// Inside disc, circle and square markers are followed by a space.
		return []*Element{marker, markerTrailingSpace(font, " ")}
	}

	text := getMarkerText(value, typ)
	if !outside {
		content := strings.TrimRight(text, jsSpaces)
		if spaces := text[len(content):]; spaces != "" {
			return []*Element{markerSpan(font, content), markerTrailingSpace(font, spaces)}
		}
		return []*Element{markerSpan(font, text)}
	}
	// The text ends at the start of the content.
	return []*Element{markerSpan(font.Assign(obj(
		"display", "inline-flex",
		"width", 0.0,
		"justifyContent", "flex-end",
	)), []any{markerSpan(obj("flexShrink", 0.0), text)})}
}

// markerContainers are the elements that pass markers to their first line, or
// their first item.
var markerContainers = treeSet("block", "list-item", "flow-root", "flex", "grid")

type markerTarget struct {
	index        int
	nested, wrap bool
}

// findMarkerTarget returns where the markers of an element go. In a block
// container, they go into its first in-flow child if it's a block-level container,
// to be in its first line, or before the first in-flow child. In a flex or grid
// container, they go into its first item.
func findMarkerTarget(children []any, isItemContainer bool) markerTarget {
	for index, child := range children {
		if s, ok := child.(string); ok {
			if jsTrim(s) == "" {
				continue
			}
			// Text in a flex or grid container is wrapped in an item with them.
			return markerTarget{index: index, wrap: isItemContainer}
		}
		e, ok := child.(*Element)
		if !ok || e == nil {
			continue
		}
		style := markerStyleOf(e)
		display := markerDisplay(e)
		position := style.Get("position")
		float := style.Get("float")
		if display == "none" || position == any("absolute") || position == any("fixed") ||
			truthy(float) && float != any("none") {
			continue
		}
		return markerTarget{
			index: index,
			nested: e.Type != "img" && e.Type != "svg" && e.Type != fragmentType &&
				(isItemContainer || markerContainers[display]),
		}
	}
	return markerTarget{index: len(children)}
}
