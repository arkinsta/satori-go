// SPDX-License-Identifier: MPL-2.0
// Derived from Satori's src/form-control.ts.

package engine

import (
	"math"
	"strings"
	"unicode/utf8"
)

// The content of form controls, which browsers render without elements.

// placeholderProp is the style of the placeholder of an input, from stylesheets.
const placeholderProp = "__satoriPlaceholder"

// formMaxRows is how many rows a list box shows at most.
const formMaxRows = 1000

// formTextInputs are the types of inputs whose value is text.
var formTextInputs = treeSet("", "text", "email", "search", "url", "tel", "password", "number")

// formButtonInputs are the types of button inputs, and their labels without a
// value.
var formButtonInputs = map[string]string{"submit": "Submit", "reset": "Reset", "button": ""}

// formNullish is `a ?? b`.
func formNullish(a, b any) any {
	if isNullish(a) {
		return b
	}
	return a
}

var formRemoveNewlines = strings.NewReplacer("\r", "", "\n", "")

// getInputContent returns the content of an <input>, like in browsers: the value
// of a text input, or else its placeholder, on a line that's vertically centered
// and clipped. By default, the line is `size` average characters wide. Button
// inputs show their value, or a default label, on a centered line. Other inputs
// have no content.
func getInputContent(props, style *Obj, font *fontLoader) any {
	return getInputContentWith(props, style, func() *float64 { return font.getAverageCharRatio(style) })
}

func getInputContentWith(props, style *Obj, averageCharRatio func() *float64) any {
	typ := strings.ToLower(str(formNullish(props.Get("type"), "")))
	value := formNullish(props.Get("value"), props.Get("defaultValue"))
	if label, ok := formButtonInputs[typ]; ok {
		if !isNullish(value) {
			label = str(value)
		}
		label = formRemoveNewlines.Replace(label)
		if label == "" {
			return []any{}
		}
		return []any{newElement("::input", obj(
			"style", obj(
				"display", "flex",
				"alignItems", "center",
				"justifyContent", "center",
				"height", "100%",
				"overflow", "hidden",
			),
			"children", newElement("::input-text", obj(
				"style", obj("whiteSpace", "pre"),
				"children", label,
			)),
		))}
	}
	if !formTextInputs[typ] {
		return []any{}
	}

	text := ""
	if !isNullish(value) {
		text = formRemoveNewlines.Replace(str(value))
	}
	if typ == "password" {
		text = strings.Repeat("\u2022", utf8.RuneCountInString(text))
	}
	hasPlaceholder := text == "" && !isNullish(props.Get("placeholder"))

	size := parseInt(str(props.Get("size")))
	if !(size > 0) {
		size = 20
	}
	ratio := 0.5
	if r := averageCharRatio(); r != nil {
		ratio = *r
	}
	width := math.Ceil(size * ratio * toNumber(style.Get("fontSize")))
	line := obj(
		// The width is the intrinsic width of the input, but the line fits the
		// input otherwise.
		"width", numStr(width)+"px",
		"flexGrow", 1.0,
		"flexShrink", 1.0,
		"minWidth", 0.0,
		// An empty input is as tall as a line.
		"minHeight", "1lh",
		"whiteSpace", "pre",
	)
	if hasPlaceholder {
		text = formRemoveNewlines.Replace(str(props.Get("placeholder")))
		line.Set("color", "#757575")
		if placeholder, ok := props.Get(placeholderProp).(*Obj); ok {
			line.Assign(placeholder)
		}
	}
	return []any{newElement("::input", obj(
		"style", obj(
			"display", "flex",
			"alignItems", "center",
			"height", "100%",
			"overflow", "hidden",
		),
		"children", newElement("::input-text", obj("style", line, "children", text)),
	))}
}

type selectOption struct {
	label, value       string
	selected, disabled bool
	// grouped is whether the option is in an <optgroup>.
	grouped bool
}

// selectRow is an option, or the label of a group.
type selectRow struct {
	group  string
	option *selectOption
}

// formTextContent is the text of an element's children.
func formTextContent(b *strings.Builder, node any, depth int) {
	treeCheckDepth(depth)
	switch node := node.(type) {
	case string, float64, int:
		b.WriteString(str(node))
	case []any:
		for _, child := range node {
			formTextContent(b, child, depth+1)
		}
	case *Element:
		if node != nil {
			formTextContent(b, node.Props.Get("children"), depth+1)
		}
	}
}

// formCollapse is text.replace(/[ \t\n\f\r]+/g, ' ').trim().
func formCollapse(text string) string {
	var b strings.Builder
	space := false
	for i := 0; i < len(text); i++ {
		switch c := text[i]; c {
		case ' ', '\t', '\n', '\f', '\r':
			if !space {
				b.WriteByte(' ')
			}
			space = true
		default:
			b.WriteByte(c)
			space = false
		}
	}
	return jsTrim(b.String())
}

// isListBox is whether a select is a list box, rather than a drop-down.
func isListBox(props *Obj) bool {
	return treeIsSet(props.Get("multiple")) || parseInt(str(props.Get("size"))) > 1
}

// getSelectRows returns the options and groups of a select, and which options are
// selected, like in browsers: the options with `selected`, or the ones with the
// `value` or `defaultValue` of the select, as in React. Only one is selected in a
// select without `multiple`: the last one, or else the first one that isn't
// disabled in a drop-down.
func getSelectRows(props *Obj) (rows []selectRow, options []*selectOption) {
	var visit func(node any, grouped, disabled bool, depth int)
	visit = func(node any, grouped, disabled bool, depth int) {
		treeCheckDepth(depth)
		if list, ok := node.([]any); ok {
			for _, child := range list {
				visit(child, grouped, disabled, depth+1)
			}
			return
		}
		e, ok := node.(*Element)
		if !ok || e == nil {
			return
		}
		p := e.Props
		switch {
		case e.Type == "option":
			var b strings.Builder
			formTextContent(&b, p.Get("children"), depth+1)
			text := formCollapse(b.String())
			option := &selectOption{
				label:    p.Str("label"),
				value:    text,
				selected: treeIsSet(p.Get("selected")),
				disabled: treeIsSet(p.Get("disabled")) || disabled,
				grouped:  grouped,
			}
			if option.label == "" {
				option.label = text
			}
			if value := p.Get("value"); treeIsSet(value) {
				option.value = str(value)
			}
			rows = append(rows, selectRow{option: option})
			options = append(options, option)
		case e.Type == "optgroup" && !grouped:
			rows = append(rows, selectRow{group: str(formNullish(p.Get("label"), ""))})
			visit(p.Get("children"), true, treeIsSet(p.Get("disabled")), depth+1)
		case e.Type == fragmentType:
			visit(p.Get("children"), grouped, disabled, depth+1)
		}
	}
	visit(props.Get("children"), false, false, 0)

	if value := formNullish(props.Get("value"), props.Get("defaultValue")); !isNullish(value) {
		values := map[string]bool{}
		if list, ok := value.([]any); ok {
			for _, v := range list {
				values[str(v)] = true
			}
		} else {
			values[str(value)] = true
		}
		for _, option := range options {
			option.selected = values[option.value]
		}
	}
	if !treeIsSet(props.Get("multiple")) {
		last := -1
		for i, option := range options {
			if option.selected {
				last = i
			}
		}
		for i, option := range options {
			option.selected = i == last
		}
		if last == -1 && !isListBox(props) {
			for _, option := range options {
				if !option.disabled {
					option.selected = true
					break
				}
			}
		}
	}
	return rows, options
}

// newSelectArrow is the arrow of a drop-down, like the one of Chrome.
func newSelectArrow() *Element {
	return newElement("svg", obj(
		"width", 9.0,
		"height", 6.0,
		"viewBox", "0 0 9 6",
		"fill", "none",
		"children", newElement("path", obj(
			"d", "M1 1l3.5 3.5L8 1",
			"stroke", "currentColor",
			"strokeWidth", 1.5,
			"strokeLinecap", "round",
			"strokeLinejoin", "round",
		)),
	))
}

// getSelectContent returns the content of a <select>, like in Chrome. A drop-down
// shows its selected option, as wide as its widest option, and an arrow, unless
// its `appearance` is `none`. A list box shows `size` rows of options, 4 with
// `multiple`, and highlights the selected ones.
func getSelectContent(props, style *Obj, font *fontLoader) any {
	var measure func(labels []string) []float64
	if font != nil {
		measure = func(labels []string) []float64 {
			fontSize := toNumber(style.Get("fontSize"))
			engine := font.getEngine(fontSize, "normal", style, "")
			letterSpacing, _ := style.Num("letterSpacing")
			widths := make([]float64, len(labels))
			for i, label := range labels {
				font.env.tick()
				widths[i] = engine.measure(label, measureStyle{fontSize: fontSize, letterSpacing: letterSpacing})
			}
			return widths
		}
	}
	return getSelectContentWith(props, style, measure)
}

func getSelectContentWith(props, style *Obj, measure func(labels []string) []float64) any {
	rows, options := getSelectRows(props)

	if isListBox(props) {
		count := 4
		if size := parseInt(str(props.Get("size"))); size > 0 {
			count = int(min(size, formMaxRows))
		}
		children := make([]any, 0, max(len(rows), count))
		for i, row := range rows {
			line := obj(
				"whiteSpace", "pre",
				"overflow", "hidden",
				"flexShrink", 0.0,
				"minHeight", "1.2em",
				"padding", "0 2px 1px",
			)
			label := row.group
			if option := row.option; option == nil {
				line.Set("fontWeight", "bold")
			} else {
				label = option.label
				if option.grouped {
					line.Set("paddingLeft", 20.0)
				}
				if option.disabled {
					line.Set("color", "#808080")
				}
				if option.selected {
					line.Set("backgroundColor", "#cecece")
					line.Set("color", "#101010")
				}
			}
			// Rows after the visible ones are still as wide as they are.
			if i >= count {
				line.Set("height", 0.0)
				line.Set("minHeight", 0.0)
				line.Set("padding", 0.0)
			}
			children = append(children, newElement("::option", obj("style", line, "children", label)))
		}
		// Empty rows fill the list box.
		for i := len(rows); i < count; i++ {
			children = append(children, newElement("::option", obj(
				"style", obj("flexShrink", 0.0, "minHeight", "1.2em", "paddingBottom", 1.0),
			)))
		}
		return []any{newElement("::select", obj(
			"style", obj(
				"display", "flex",
				"flexDirection", "column",
				"height", "100%",
				"overflow", "hidden",
			),
			"children", children,
		))}
	}

	selected := ""
	for _, option := range options {
		if option.selected {
			selected = option.label
			break
		}
	}
	appearance := str(formNullish(formNullish(style.Get("appearance"), style.Get("WebkitAppearance")), "auto"))
	hasArrow := strings.ToLower(appearance) != "none"

	textStyle := obj(
		"display", "flex",
		"flexDirection", "column",
		"flexGrow", 1.0,
		"flexShrink", 1.0,
	)
	// Like in Chrome, the drop-down is as wide as the widest option, rounded up
	// to pixels.
	if measure != nil && len(options) > 0 {
		labels := make([]string, len(options))
		for i, option := range options {
			labels[i] = option.label
		}
		fontSize := toNumber(style.Get("fontSize"))
		widest := math.Inf(-1)
		for i, width := range measure(labels) {
			if options[i].grouped {
				width += float64(1.1 * fontSize)
			}
			widest = math.Max(widest, width)
		}
		textStyle.Set("flexBasis", numStr(math.Ceil(widest))+"px")
	}
	textStyle.Set("minWidth", 0.0)
	textStyle.Set("overflow", "hidden")

	lines := make([]any, 0, len(options)+1)
	lines = append(lines, newElement("::option", obj(
		"style", obj("whiteSpace", "pre", "overflow", "hidden", "minHeight", "1lh"),
		"children", selected,
	)))
	// Every option, without a height, makes the drop-down as wide as the widest
	// one. Options in groups are indented in the menu.
	for _, option := range options {
		line := obj("whiteSpace", "pre", "overflow", "hidden", "height", 0.0)
		if option.grouped {
			line.Set("paddingLeft", "1.1em")
		}
		lines = append(lines, newElement("::option", obj("style", line, "children", option.label)))
	}

	selectStyle := obj("display", "flex", "alignItems", "center", "height", "100%")
	children := []any{newElement("::select-text", obj("style", textStyle, "children", lines))}
	if hasArrow {
		selectStyle.Set("padding", "1px 0 1px 4px")
		arrowStyle := obj(
			"display", "flex",
			"justifyContent", "flex-end",
			"alignItems", "center",
			"flexShrink", 0.0,
			"boxSizing", "border-box",
			"width", 12.0,
			"paddingRight", 3.0,
		)
		// Chrome draws the arrow at the end of the padding box.
		if padding, ok := style.Num("paddingRight"); ok {
			arrowStyle.Set("position", "relative")
			arrowStyle.Set("left", padding)
		}
		children = append(children, newElement("::select-arrow", obj("style", arrowStyle, "children", newSelectArrow())))
	}
	return []any{newElement("::select", obj("style", selectStyle, "children", children))}
}
