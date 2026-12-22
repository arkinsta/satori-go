// SPDX-License-Identifier: MPL-2.0

package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
)

// treeBuilder counts what the input has while it's converted.
type treeBuilder struct {
	limits     Limits
	nodes      int
	ctx        context.Context
	text       int
	styleBytes int
}

func (b *treeBuilder) limit(name string, value, limit int, path string) {
	if limit > 0 && value > limit {
		abort(&LimitError{Limit: name, Max: int64(limit), Path: path})
	}
}

func (b *treeBuilder) node(path string) {
	if err := context.Cause(b.ctx); err != nil {
		abort(err)
	}
	b.nodes++
	b.limit("MaxNodes", b.nodes, b.limits.MaxNodes, path)
}

func (b *treeBuilder) addText(s, path string) string {
	b.text += len(s)
	b.limit("MaxTextLength", b.text, b.limits.MaxTextLength, path)
	return validText(s)
}

func (b *treeBuilder) addStyle(name string, value any, path string) {
	b.styleBytes += len(name)
	if s, ok := value.(string); ok {
		b.styleBytes += len(s)
	}
	b.limit("MaxStyleBytes", b.styleBytes, b.limits.MaxStyleBytes, path)
}

// validText replaces invalid UTF-8, so that indices into text are consistent,
// and removes control characters that XML can't represent.
func validText(s string) string {
	s = strings.ToValidUTF8(s, "\uFFFD")
	if strings.IndexFunc(s, isInvalidXMLRune) < 0 {
		return s
	}
	return strings.Map(func(r rune) rune {
		if isInvalidXMLRune(r) {
			return -1
		}
		return r
	}, s)
}

func isInvalidXMLRune(r rune) bool {
	return r < 0x20 && r != '\t' && r != '\n' && r != '\r' || r == 0xFFFE || r == 0xFFFF
}

// NewNode makes an element of the builder of the public package.
func NewNode(typ string, props *Obj) *Element { return newElement(typ, props) }

// NewObject makes an empty ordered object.
func NewObject() *Obj { return obj() }

// Fragment is the type of elements that only group their children.
const Fragment = fragmentType

// InvalidValue is a Go value that isn't supported. Prepare rejects it with the
// path of its element.
type InvalidValue struct{ Type string }

// Prepare converts a tree of Go values to one that Render takes: maps and
// structs of the public package are already *Obj and *Element. It checks the
// limits, and gives every element its path.
func Prepare(ctx context.Context, tree any, limits Limits) (result any, err error) {
	defer boundary(&err)
	b := &treeBuilder{ctx: ctx, limits: limits}
	return b.convert(tree, "", "", 0), nil
}

func (b *treeBuilder) depth(depth int, path string) {
	b.limit("MaxDepth", depth, b.limits.MaxDepth, path)
	// Arrays and objects can be nested without elements.
	if depth > 10_000 {
		abort(&LimitError{Limit: "MaxDepth", Max: 10_000, Path: path})
	}
}

// elementPath names an element, like "div > p[1]". index is its position in its
// parent.
func elementPath(parent, typ string, index int) string {
	switch typ {
	case fragmentType:
		typ = "fragment"
	case "":
		typ = "?"
	}
	if len(typ) > 40 {
		typ = typ[:40] + "…"
	}
	name := strconv.QuoteToASCII(typ)
	name = name[1 : len(name)-1]
	if parent == "" {
		return name
	}
	if index >= 0 {
		name += "[" + strconv.Itoa(index) + "]"
	}
	// Only the end of very deep paths.
	if len(parent) > 400 {
		parent = "…" + strings.ToValidUTF8(parent[len(parent)-300:], "")
	}
	return parent + " > " + name
}

func (b *treeBuilder) convert(v any, parent, _ string, depth int) any {
	index := -1
	return b.convertChild(v, parent, &index, depth)
}

func (b *treeBuilder) convertChild(v any, parent string, index *int, depth int) any {
	b.depth(depth, parent)
	switch v := v.(type) {
	case nil:
		return nil
	case nullType, bool:
		return v
	case string:
		return b.addText(v, parent)
	case float64:
		b.addText("0", parent)
		return v
	case []any:
		list := make([]any, len(v))
		for i, item := range v {
			list[i] = b.convertChild(item, parent, index, depth+1)
		}
		return list
	case *Element:
		if v == nil {
			return nil
		}
		*index++
		path := elementPath(parent, v.Type, ternary(parent == "", -1, *index))
		b.node(path)
		if v.Type != fragmentType {
			if err := tryCatch(func() { assertValidXMLName(v.Type, "element") }); err != nil {
				panic(&NodeError{Path: path, Err: err})
			}
		}
		el := &Element{Type: v.Type, Key: v.Key, Path: path}
		if el.Key == nil {
			el.Key = jsNull
		}
		b.limit("MaxPropsPerNode", v.Props.Len(), b.limits.MaxPropsPerNode, path)
		el.Props = &Obj{entries: make([]objEntry, 0, v.Props.Len())}
		if v.Props != nil {
			for _, e := range v.Props.entries {
				if html, ok := e.val.(*Obj); ok && v.Type == "style" && e.key == "dangerouslySetInnerHTML" {
					// The usual way to write stylesheets in React.
					el.Props.Set("children", b.convertChild(html.Get("__html"), path, new(int), depth+1))
					continue
				}
				switch e.key {
				case "children":
					childIndex := -1
					el.Props.Set(e.key, b.convertChild(e.val, path, &childIndex, depth+1))
				case "style":
					el.Props.Set(e.key, b.convertStyle(e.val, path))
				default:
					el.Props.Set(e.key, b.convertProp(e.key, e.val, path))
				}
			}
		}
		return el
	case InvalidValue:
		panic(&NodeError{Path: ternary(parent == "", "root", parent), Err: fmt.Errorf("a %s isn't a valid child", v.Type)})
	case *Obj:
		panic(&NodeError{Path: ternary(parent == "", "root", parent), Err: errors.New("an object isn't a valid child: elements have a \"type\" and \"props\"")})
	}
	panic(&NodeError{Path: ternary(parent == "", "root", parent), Err: fmt.Errorf("a %T isn't a valid child", v)})
}

// reservedProp are props that Satori sets itself. They'd be confused with its
// own when they come from the input.
func reservedProp(name string) bool { return strings.HasPrefix(name, "__") }

func (b *treeBuilder) convertProp(name string, v any, path string) any {
	if reservedProp(name) {
		return nil
	}
	switch v := v.(type) {
	case string:
		// Image sources are checked against MaxImageBytes instead.
		if name != "src" && name != "href" && name != "xlinkHref" {
			b.addStyle(name, v, path)
		}
		return validText(v)
	case float64, bool, nullType, nil, []byte:
		return v
	case *Obj:
		return b.convertObject(v, path, 0)
	case InvalidValue:
		panic(&NodeError{Path: path, Err: fmt.Errorf("a %s isn't a valid value of %q", v.Type, name)})
	case []any:
		list := make([]any, 0, len(v))
		for _, item := range v {
			switch item := item.(type) {
			case string:
				b.addStyle("", item, path)
				list = append(list, validText(item))
			case float64, bool:
				list = append(list, item)
			}
		}
		return list
	}
	return nil
}

func (b *treeBuilder) convertObject(o *Obj, path string, depth int) *Obj {
	if depth > 8 {
		return nil
	}
	result := obj()
	for _, e := range o.entries {
		if inner, ok := e.val.(*Obj); ok {
			result.Set(e.key, b.convertObject(inner, path, depth+1))
		} else {
			result.Set(e.key, b.convertProp(e.key, e.val, path))
		}
	}
	return result
}

func (b *treeBuilder) convertStyle(v any, path string) any {
	switch v := v.(type) {
	case string:
		b.addStyle("", v, path)
		return b.convertStyle(ParseInlineStyle(v), path)
	case *Obj:
		b.limit("MaxPropsPerNode", v.Len(), b.limits.MaxPropsPerNode, path)
		style := &Obj{entries: make([]objEntry, 0, v.Len())}
		for _, e := range v.entries {
			b.addStyle(e.key, e.val, path)
			switch value := e.val.(type) {
			case string:
				style.Set(e.key, validText(value))
			case float64:
				style.Set(e.key, value)
			case nil, nullType:
				style.Set(e.key, nil)
			case bool:
				// Like in React, booleans aren't values.
			case []any:
				// fontFamily can be a list.
				var names []string
				for _, item := range value {
					names = append(names, validText(str(item)))
				}
				style.Set(e.key, strings.Join(names, ", "))
			default:
				panic(&NodeError{Path: path, Err: fmt.Errorf("the value of the style %q must be a string or a number", e.key)})
			}
		}
		return style
	}
	return nil
}

// ParseJSON parses an element tree in the {type, props} shape of React elements.
// Keys keep their order, because it matters for styles.
func ParseJSON(data []byte, limits Limits) (tree any, err error) {
	defer boundary(&err)
	d := json.NewDecoder(bytes.NewReader(data))
	p := &jsonParser{d: d, maxDepth: limits.MaxDepth*4 + 64}
	if limits.MaxDepth <= 0 {
		p.maxDepth = 10_000
	}
	value := p.value(0)
	if _, err := d.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("parse JSON: unexpected data after the element")
	}
	return p.child(value, ""), nil
}

type jsonParser struct {
	d        *json.Decoder
	maxDepth int
}

func (p *jsonParser) token() json.Token {
	t, err := p.d.Token()
	if err != nil {
		if errors.Is(err, io.EOF) {
			err = io.ErrUnexpectedEOF
		}
		abort(fmt.Errorf("parse JSON: %w", err))
	}
	return t
}

func (p *jsonParser) value(depth int) any {
	if depth > p.maxDepth {
		abort(&LimitError{Limit: "MaxDepth", Max: int64(p.maxDepth)})
	}
	switch t := p.token().(type) {
	case json.Delim:
		switch t {
		case '{':
			o := obj()
			for p.d.More() {
				key, _ := p.token().(string)
				o.Set(key, p.value(depth+1))
			}
			p.token()
			return o
		case '[':
			list := []any{}
			for p.d.More() {
				list = append(list, p.value(depth+1))
			}
			p.token()
			return list
		}
	case nil:
		return jsNull
	default:
		return t
	}
	return nil
}

// child turns the objects of a tree into elements. Prepare checks the rest.
func (p *jsonParser) child(v any, path string) any {
	switch v := v.(type) {
	case []any:
		for i := range v {
			v[i] = p.child(v[i], path)
		}
		return v
	case *Obj:
		typ, ok := v.Get("type").(string)
		if !ok {
			where := "the root"
			if path != "" {
				where = "a child of " + path
			}
			abort(fmt.Errorf("parse JSON: %s must be an element with a string \"type\"", where))
		}
		if typ == "react.fragment" || typ == "" {
			typ = fragmentType
		}
		props, _ := v.Get("props").(*Obj)
		if props == nil {
			props = obj()
		}
		el := &Element{Type: typ, Key: v.Get("key"), Props: props}
		if children := props.Get("children"); children != nil {
			props.Set("children", p.child(children, elementPath(path, typ, -1)))
		}
		return el
	}
	return v
}

// ParseInlineStyle parses the declarations of a style attribute, e.g.
// "color: red; margin: 0". Invalid ones are skipped, like in browsers.
func ParseInlineStyle(css string) *Obj {
	var entries []objEntry
	for _, declaration := range splitCSS(css, ';') {
		i := strings.IndexByte(declaration, ':')
		if i <= 0 {
			continue
		}
		name, value := jsTrim(declaration[:i]), jsTrim(declaration[i+1:])
		if lower := strings.ToLower(value); strings.HasSuffix(lower, "important") {
			if bang := strings.TrimRight(value[:len(value)-len("important")], jsSpaces); strings.HasSuffix(bang, "!") {
				value = jsTrim(bang[:len(bang)-1])
			}
		}
		if name == "" || value == "" || strings.HasPrefix(name, "_") {
			continue
		}
		entries = append(entries, objEntry{CSSPropertyName(name), value})
	}
	// The last one of repeated declarations wins, in its position.
	return cascadeEntries(entries)
}

// CSSPropertyName is the name of a CSS property in styles: background-color is
// backgroundColor, and -webkit-line-clamp is WebkitLineClamp.
func CSSPropertyName(name string) string {
	if strings.HasPrefix(name, "--") {
		return name
	}
	if !strings.Contains(name, "-") {
		return name
	}
	name = strings.ToLower(name)
	name = strings.TrimPrefix(name, "-ms-")
	parts := strings.Split(name, "-")
	for i := 1; i < len(parts); i++ {
		if parts[i] != "" {
			parts[i] = strings.ToUpper(parts[i][:1]) + parts[i][1:]
		}
	}
	return strings.Join(parts, "")
}

// splitCSS splits declarations at a separator outside of strings, parentheses
// and comments. Comments are removed.
func splitCSS(s string, separator byte) []string {
	var parts []string
	var b strings.Builder
	depth := 0
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == '\\' && i+1 < len(s):
			b.WriteByte(c)
			i++
			b.WriteByte(s[i])
		case c == '/' && i+1 < len(s) && s[i+1] == '*' && depth == 0:
			end := strings.Index(s[i+2:], "*/")
			if end < 0 {
				i = len(s)
			} else {
				i += end + 3
			}
		case c == '"' || c == '\'':
			j := i + 1
			for j < len(s) && s[j] != c {
				if s[j] == '\\' {
					j++
				}
				j++
			}
			j = min(j, len(s)-1)
			b.WriteString(s[i : j+1])
			i = j
		case c == separator && depth == 0:
			parts = append(parts, b.String())
			b.Reset()
		default:
			if c == '(' {
				depth++
			} else if c == ')' && depth > 0 {
				depth--
			}
			b.WriteByte(c)
		}
	}
	return append(parts, b.String())
}

// resolveRawText moves dangerouslySetInnerHTML of <style> and <script> to their
// children, like resolveComponents of src/handler/components.ts. Their content
// is text.
func resolveRawText(node any) any {
	switch n := node.(type) {
	case []any:
		list := make([]any, len(n))
		for i, item := range n {
			list[i] = resolveRawText(item)
		}
		return list
	case *Element:
		el := *n
		if html := n.Props.Get("dangerouslySetInnerHTML"); html != nil && slices.Contains([]string{"style", "script"}, n.Type) {
			el.Props = n.Props.Clone()
			el.Props.Delete("dangerouslySetInnerHTML")
			text := ""
			if o, ok := html.(*Obj); ok && !isNullish(o.Get("__html")) {
				text = str(o.Get("__html"))
			}
			el.Props.Set("children", text)
			return &el
		}
		if n.Props.Get("children") == nil {
			return n
		}
		el.Props = n.Props.Clone()
		el.Props.Set("children", resolveRawText(n.Props.Get("children")))
		return &el
	}
	return node
}

// Locales are the languages that fonts can be for.
func Locales() []string { return slices.Clone(locales) }

// SortDeclarations orders the properties of a style without an order:
// shorthands first, so that longhands override them. Names must be sorted.
func SortDeclarations(names []string) {
	slices.SortStableFunc(names, func(a, b string) int { return longhandCount(b) - longhandCount(a) })
}

// longhandCount is how many properties a shorthand sets.
func longhandCount(prop string) int { return len(longhandSets[prop]) }

// ParseColor returns the channels of any CSS color, from 0 to 1.
func ParseColor(value string) (r, g, b, a float64, ok bool) {
	c := parseColor(jsTrim(value), "#000")
	if c == nil {
		return 0, 0, 0, 0, false
	}
	return c[0] / 255, c[1] / 255, c[2] / 255, c[3], true
}
