// SPDX-License-Identifier: MPL-2.0

package satori

import (
	"encoding/json"
	"fmt"
	"reflect"
	"sort"

	"github.com/arkinsta/satori-go/internal/engine"
)

// Element is a tree to draw: a *Node, or what Renderer.ParseJSON and
// Renderer.ParseHTML return.
type Element interface{ tree(*converter) any }

// Props are the attributes of an element, named like in React: "style", "tw" for
// Tailwind classes, "className", "id", "lang", "dir", "src", "width", "height"
// and so on. The src of an <img> can also be a []byte with the image.
type Props map[string]any

// Style is a style with properties named like in React, e.g. "fontSize", or like
// in CSS, e.g. "font-size". Numbers are px, except for properties without a unit
// such as "lineHeight".
//
// Shorthands apply before their longhands, e.g. "margin" before "marginTop". Use
// CSS when declarations need another order.
type Style map[string]any

// CSS is a style as inline CSS, e.g. "color: red; margin: 0 auto".
type CSS string

// Node is an element.
type Node struct {
	Type     string
	Props    Props
	Children []any
}

// El makes an element. Children are *Node, strings, numbers, slices of them, or
// nil, which draws nothing.
func El(typ string, props Props, children ...any) *Node {
	return &Node{Type: typ, Props: props, Children: children}
}

// Fragment groups elements without an element around them.
func Fragment(children ...any) *Node { return &Node{Type: engine.Fragment, Children: children} }

func (n *Node) tree(c *converter) any { return c.value(n, 0) }

type parsed struct{ root any }

func (p parsed) tree(*converter) any { return p.root }

// converter converts Go values to those of the engine. It's bounded, because
// nodes that contain themselves would never end.
type converter struct {
	values, maxValues int
}

// maxConvertDepth is more than MaxDepth allows by default, as slices count too.
const maxConvertDepth = 10_000

func newConverter(l Limits) *converter {
	c := &converter{maxValues: 100_000_000}
	if l.MaxNodes > 0 && l.MaxPropsPerNode > 0 {
		c.maxValues = min(c.maxValues, max(1_000_000, 4*l.MaxNodes))
	}
	return c
}

// run fails instead of panicking for values that can't be converted.
func (c *converter) run(convert func() any) (result any, err error) {
	defer func() {
		switch r := recover().(type) {
		case nil:
		case *LimitError:
			result, err = nil, r
		default:
			// A method of a value of the caller, such as String.
			result, err = nil, fmt.Errorf("convert the element: %v", r)
		}
	}()
	return convert(), nil
}

func (c *converter) value(v any, depth int) any {
	if depth > maxConvertDepth {
		panic(&LimitError{Limit: "MaxDepth", Max: maxConvertDepth})
	}
	if c.values++; c.values > c.maxValues {
		panic(&LimitError{Limit: "MaxNodes", Max: int64(c.maxValues)})
	}
	depth++
	switch v := v.(type) {
	case nil:
		return nil
	case string, float64, bool, []byte:
		return v
	case CSS:
		return engine.ParseInlineStyle(string(v))
	case Style:
		return c.style(v, depth)
	case *Node:
		if v == nil {
			return nil
		}
		return c.node(v, depth)
	case Node:
		return c.node(&v, depth)
	case Props:
		return convertMap(c, v, depth)
	case map[string]any:
		return convertMap(c, v, depth)
	case json.Number:
		if f, err := v.Float64(); err == nil {
			return f
		}
		return string(v)
	case []any:
		list := make([]any, len(v))
		for i, item := range v {
			list[i] = c.value(item, depth)
		}
		return list
	case parsed:
		return v.root
	}
	// Other kinds of numbers, named types, and slices like []*Node.
	switch r := reflect.ValueOf(v); r.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return float64(r.Int())
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return float64(r.Uint())
	case reflect.Float32, reflect.Float64:
		return r.Float()
	case reflect.Bool:
		return r.Bool()
	case reflect.Slice, reflect.Array:
		list := make([]any, r.Len())
		for i := range list {
			list[i] = c.value(r.Index(i).Interface(), depth)
		}
		return list
	case reflect.Pointer, reflect.Interface:
		if r.IsNil() {
			return nil
		}
	case reflect.String:
		return r.String()
	case reflect.Map:
		if r.Type().Key().Kind() == reflect.String {
			m := make(map[string]any, r.Len())
			for iter := r.MapRange(); iter.Next(); {
				m[iter.Key().String()] = iter.Value().Interface()
			}
			return convertMap(c, m, depth)
		}
	}
	if s, ok := v.(fmt.Stringer); ok {
		return s.String()
	}
	return engine.InvalidValue{Type: fmt.Sprintf("%T", v)}
}

func (c *converter) node(n *Node, depth int) *engine.Element {
	props := engine.NewObject()
	for _, key := range sortedKeys(n.Props) {
		value := n.Props[key]
		if key == "style" {
			if m, ok := value.(map[string]any); ok {
				value = Style(m)
			}
		}
		if key == "class" {
			key = "className"
		}
		if key == "children" && len(n.Children) > 0 {
			continue
		}
		props.Set(key, c.value(value, depth))
	}
	switch len(n.Children) {
	case 0:
	case 1:
		props.Set("children", c.value(n.Children[0], depth))
	default:
		props.Set("children", c.value(n.Children, depth))
	}
	return engine.NewNode(n.Type, props)
}

func sortedKeys[M ~map[string]any](m M) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func convertMap[M ~map[string]any](c *converter, m M, depth int) *engine.Obj {
	o := engine.NewObject()
	for _, key := range sortedKeys(m) {
		o.Set(key, c.value(m[key], depth))
	}
	return o
}

func (c *converter) style(s Style, depth int) *engine.Obj {
	named := make(map[string]any, len(s))
	for _, key := range sortedKeys(s) {
		named[engine.CSSPropertyName(key)] = s[key]
	}
	keys := sortedKeys(named)
	engine.SortDeclarations(keys)
	o := engine.NewObject()
	for _, key := range keys {
		o.Set(key, c.value(named[key], depth))
	}
	return o
}

// ParseJSON parses a tree in the shape of React elements, which is also the one
// the original takes without JSX:
//
//	{"type": "div", "props": {"style": {"color": "red"}, "children": ["Hi"]}}
func (r *Renderer) ParseJSON(data []byte) (Element, error) {
	if err := r.checkInput(len(data)); err != nil {
		return nil, err
	}
	tree, err := engine.ParseJSON(data, r.limits.engine())
	if err != nil {
		return nil, err
	}
	return parsed{tree}, nil
}

// HTMLOptions are options of Renderer.ParseHTML.
type HTMLOptions = engine.HTMLOptions

// ParseHTML parses a fragment of HTML, or a whole document with stylesheets in
// <style> elements. Scripts and external resources are ignored. A `tw`
// attribute has Tailwind classes.
//
// Values must be escaped when they're inserted into HTML: use html/template.
func (r *Renderer) ParseHTML(source string, o HTMLOptions) (Element, error) {
	if err := r.checkInput(len(source)); err != nil {
		return nil, err
	}
	tree, err := engine.ParseHTML(source, r.limits.engine(), o)
	if err != nil {
		return nil, err
	}
	return parsed{tree}, nil
}

func (r *Renderer) checkInput(size int) error {
	if limit := r.limits.MaxInputBytes; limit > 0 && size > limit {
		return &LimitError{Limit: "MaxInputBytes", Max: int64(limit)}
	}
	return nil
}
