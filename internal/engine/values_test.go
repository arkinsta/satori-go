// SPDX-License-Identifier: MPL-2.0

package engine

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
)

// The files in testdata have what the original JavaScript returns. Arrays are
// arrays, objects are {"o": [[key, value]...]}, and undefined, NaN and Infinity
// are {"$": name}.

type valuesCase struct {
	Fn     string
	Args   []any
	Result any
	Error  *string
}

// valuesEncode converts a result to what encoding/json decodes for it.
func valuesEncode(v any) any {
	switch v := v.(type) {
	case nil:
		return map[string]any{"$": "undefined"}
	case nullType:
		return nil
	case int:
		return float64(v)
	case float64:
		if !isFinite(v) {
			return map[string]any{"$": numStr(v)}
		}
	case *float64:
		if v == nil {
			return nil // `none`
		}
		return valuesEncode(*v)
	case []any:
		list := make([]any, len(v))
		for i := range v {
			list[i] = valuesEncode(v[i])
		}
		return list
	case *Obj:
		if v == nil {
			return nil
		}
		entries := []any{}
		for _, key := range v.Keys() {
			entries = append(entries, []any{key, valuesEncode(v.Get(key))})
		}
		return map[string]any{"o": entries}
	case *calcLength:
		return valuesEncode(obj("calc", []any{v.calc(0), v.calc(200)}))
	}
	return v
}

func valuesEqual(a, b any) bool {
	switch a := a.(type) {
	case float64:
		b, ok := b.(float64)
		return ok && (a == b || math.Abs(a-b) <= 1e-9*max(1, math.Abs(a)))
	case []any:
		b, ok := b.([]any)
		if !ok || len(a) != len(b) {
			return false
		}
		for i := range a {
			if !valuesEqual(a[i], b[i]) {
				return false
			}
		}
		return true
	case map[string]any:
		b, ok := b.(map[string]any)
		if !ok || len(a) != len(b) {
			return false
		}
		for key := range a {
			if !valuesEqual(a[key], b[key]) {
				return false
			}
		}
		return true
	}
	return a == b
}

func valuesResolveLength(length string) *float64 {
	number, unit, ok := cssUnit(length)
	factor := map[string]float64{"px": 1, "deg": 1, "em": 20, "rem": 16}[unit]
	if !ok || factor == 0 {
		return nil
	}
	return ptr(toNumber(number) * factor)
}

func valuesEncodeNode(n *cssNode, ascii bool) any {
	start, end := n.sourceIndex, n.sourceEndIndex
	if !ascii {
		start, end = 0, 0
	}
	list := []any{n.typ, n.value, n.before, n.after, n.quote, n.unclosed, start, end}
	for _, child := range n.nodes {
		list = append(list, valuesEncodeNode(child, ascii))
	}
	return list
}

func valuesStrings(v []string) any {
	list := []any{}
	for _, s := range v {
		list = append(list, s)
	}
	return list
}

func valuesPairs(args []any) *Obj {
	o := obj()
	for _, arg := range args {
		pair := arg.([]any)
		o.Set(pair[0].(string), pair[1])
	}
	return o
}

func valuesColor(c *cssColor) any {
	if c == nil {
		return jsNull
	}
	return obj("space", c.space, "coords", []any{c.coords[0], c.coords[1], c.coords[2]}, "alpha", c.alpha)
}

func valuesRGBA(c *rgba) any {
	if c == nil {
		return jsNull
	}
	return []any{c[0], c[1], c[2], c[3]}
}

func valuesMethod(m *interpolationMethod) any {
	if m == nil {
		return nil
	}
	return obj("space", m.space, "hue", m.hue)
}

func valuesLength(l lengthUnit) *Obj {
	return obj("value", ternary[any](l.value == "undefined", nil, l.value), "unit", l.unit)
}

func valuesStops(stops []colorStop) any {
	list := []any{}
	for _, stop := range stops {
		o := obj("color", stop.color, "offset", nil)
		if stop.offset != nil {
			o.Set("offset", valuesLength(*stop.offset))
		}
		if stop.hint != nil {
			o.Set("hint", valuesLength(*stop.hint))
		}
		list = append(list, o)
	}
	return list
}

func valuesCoord(typ, keyword string, length lengthUnit) any {
	if typ == "keyword" {
		return obj("type", typ, "value", keyword)
	}
	return obj("type", typ, "value", valuesLength(length))
}

func valuesTransforms(functions []transformFunction) any {
	list := []any{}
	for _, f := range functions {
		list = append(list, obj("name", f.name, "args", append([]any{}, f.args...)))
	}
	return list
}

func valuesCall(fn string, args []any) any {
	arg := func(i int) string {
		if i < len(args) {
			s, _ := args[i].(string)
			return s
		}
		return ""
	}
	s := arg(0)
	switch fn {
	case "parseValue":
		nodes := parseValue(s)
		list := []any{stringifyValue(nodes...)}
		ascii := utf8.RuneCountInString(s) == len(s)
		for _, node := range nodes {
			list = append(list, valuesEncodeNode(node, ascii))
		}
		return list
	case "unit":
		if number, unit, ok := cssUnit(s); ok {
			return []any{number, unit}
		}
		return false
	case "getPropertyName":
		return getPropertyName(s)
	case "styles":
		return getStylesForProperty(s, arg(1), args[2].(bool))
	case "elementStyle":
		list := []any{}
		for _, b := range parseElementStyle(valuesPairs(args)) {
			list = append(list, []any{b.color, b.image, b.attachment, b.clip, b.origin, b.position, b.size, b.repeat})
		}
		return list
	case "cssColorParse":
		c := cssColorParse(s)
		if c == nil {
			return jsNull
		}
		return []any{c.typ, c.values[0], c.values[1], c.values[2], c.alpha}
	case "linear":
		g := parseLinearGradient(s)
		orientation := obj("type", g.orientationType, "value", g.orientationValue)
		if g.orientationType == "angular" {
			orientation.Set("value", valuesLength(g.angle))
		}
		return obj("orientation", orientation, "repeating", g.repeating, "stops", valuesStops(g.stops))
	case "radial":
		g := parseRadialGradient(s)
		size := []any{}
		for _, v := range g.size {
			size = append(size, valuesCoord(v.typ, v.keyword, v.length))
		}
		x, y := g.position.x, g.position.y
		return obj("shape", g.shape, "repeating", g.repeating, "size", size, "position",
			obj("x", valuesCoord(x.typ, x.keyword, x.length), "y", valuesCoord(y.typ, y.keyword, y.length)),
			"stops", valuesStops(g.stops))
	case "conic":
		g := parseConicGradient(s)
		stops := make([]colorStop, len(g.stops))
		for i, stop := range g.stops {
			stops[i] = colorStop(stop)
		}
		return obj("angle", g.angle, "repeating", g.repeating, "position", g.position,
			"color", []any{g.colorSpace, g.colorMethod}, "stops", valuesStops(stops))
	case "dimension":
		value, unit := parseCSSDimension(s)
		return []any{cssDimensionTypes[unit], value, unit}
	case "parseCSSColor":
		return valuesColor(parseCSSColor(s, arg(1)))
	case "parseColor":
		if isColor(s) != (parseColor(s, "#000") != nil) {
			return "isColor differs"
		}
		return valuesRGBA(parseColor(s, arg(1)))
	case "serialize":
		return serializeColor(rgba{args[0].(float64), args[1].(float64), args[2].(float64), args[3].(float64)})
	case "method", "mix":
		if fn == "mix" {
			a, b := parseCSSColor(s, ""), parseCSSColor(arg(1), "")
			return valuesRGBA(ptr(mixColors(*a, *b, args[2].(float64), parseInterpolationMethod(strings.Split(arg(3), " ")))))
		}
		tokens := make([]string, len(args))
		for i := range args {
			tokens[i] = arg(i)
		}
		return valuesMethod(parseInterpolationMethod(tokens))
	case "convert":
		list := []any{""}
		list[0] = convertColors(s, arg(1), func(converted, original string) { list = append(list, converted, original) })
		return list
	case "math":
		m := parseMath(s, valuesResolveLength)
		if m == nil {
			return nil
		}
		return obj("type", m.typ, "percentage", m.percentage, "values", []any{m.evaluate(0), m.evaluate(1), m.evaluate(200), m.evaluate(-37.5)})
	case "background":
		return expandBackground(s)
	case "radius":
		return expandBorderRadius(s)
	case "splitRadius":
		list := []any{}
		for _, component := range splitRadius(s) {
			list = append(list, component, isRadius(component))
		}
		return list
	case "boxShadow":
		list := []any{}
		for _, b := range parseBoxShadow(s) {
			list = append(list, obj("inset", b.inset, "offsetX", b.offsetX, "offsetY", b.offsetY,
				"blurRadius", b.blurRadius, "spreadRadius", b.spreadRadius, "color", orUndef(b.color)))
		}
		return list
	case "font":
		return parseFontShorthand(s)
	case "mask":
		return expandMask(s)
	case "parseMask":
		list := []any{}
		for _, m := range parseMask(valuesPairs(args)) {
			list = append(list, obj("image", m.image, "position", m.position, "size", m.size, "repeat", m.repeat,
				"origin", m.origin, "clip", m.clip, "composite", m.composite, "mode", m.mode))
		}
		return list
	case "transform":
		functions := parseTransform(s)
		return []any{valuesTransforms(functions), valuesTransforms(resolveTransform(functions, valuesResolveLength))}
	case "origin":
		o := parseTransformOrigin(args[0], 20)
		list := []any{}
		for _, v := range []*float64{o.xRelative, o.yRelative, o.xAbsolute, o.yAbsolute, o.zAbsolute} {
			if v == nil {
				list = append(list, nil)
			} else {
				list = append(list, *v)
			}
		}
		return list
	}
	panic("unknown function " + fn)
}

// TestValues compares the parsers of CSS values with the original ones. More
// cases can be in the directory SATORI_VALUES_TESTDATA.
func TestValues(t *testing.T) {
	for _, name := range []string{"lib_valueparser", "lib_csstorn", "lib_background", "lib_color", "lib_gradient",
		"lib_dimension", "parser_color", "parser_math", "parser_shorthands", "parser_transform"} {
		t.Run(name, func(t *testing.T) {
			dir := os.Getenv("SATORI_VALUES_TESTDATA")
			if dir == "" {
				dir = "testdata"
			}
			data, err := os.ReadFile(filepath.Join(dir, name+".json"))
			if err != nil {
				t.Fatal(err)
			}
			var cases []valuesCase
			if err := json.Unmarshal(data, &cases); err != nil {
				t.Fatal(err)
			}
			failures := map[string]int{}
			for _, c := range cases {
				var result any
				err := tryCatch(func() { result = valuesEncode(valuesCall(c.Fn, c.Args)) })
				ok := false
				switch {
				case c.Error != nil && err != nil:
					// The property names of objects aren't found in our maps.
					ok = err.Error() == *c.Error || *c.Error == "definition is not iterable"
				case c.Error == nil && err == nil:
					ok = valuesEqual(c.Result, result)
				}
				if ok {
					continue
				}
				if failures[c.Fn]++; failures[c.Fn] > 5 {
					continue
				}
				got, _ := json.Marshal(result)
				want, _ := json.Marshal(c.Result)
				if c.Error != nil {
					want = []byte(*c.Error)
				}
				t.Errorf("%s(%q)\n got %s, error %v\nwant %s", c.Fn, c.Args, got, err, want)
			}
			for fn, n := range failures {
				t.Errorf("%s: %d failures", fn, n)
			}
		})
	}
}

// TestValuesHostile checks that long and nested values end quickly, without
// stack overflows.
func TestValuesHostile(t *testing.T) {
	const n = 50_000
	inputs := []string{}
	for _, s := range []string{"(", "a(", "calc(", "calc(1+", "rgb(from ", "color-mix(in srgb,", "light-dark(", "min(1,", "-", "\\",
		"\"", "/*", "url(", ",", "1 ", "a ", "calc(1px+", "+", ")", "calc(", "u+", "\\)", "red,", "scale(1)"} {
		inputs = append(inputs, strings.Repeat(s, n/len(s)), "calc("+strings.Repeat(s, n/len(s)), "url("+strings.Repeat(s, n/len(s))+")")
	}
	inputs = append(inputs, "calc(1"+strings.Repeat("+1", n)+")", "calc("+strings.Repeat("(", 150)+"1"+strings.Repeat(")", 150)+")")
	for i, input := range inputs {
		t.Run(strconv.Itoa(i), func(t *testing.T) {
			t.Parallel() // It takes most of the time of a race run.
			valuesParseAll(t, input)
		})
	}
	if m := parseMath("calc(1"+strings.Repeat("+1", n)+")", valuesResolveLength); m == nil || m.evaluate(0) != n+1 {
		t.Error("long sum failed")
	}
}

func valuesParseAll(t *testing.T, s string) {
	for _, fn := range []string{"parseValue", "unit", "getPropertyName", "cssColorParse", "linear", "radial", "conic", "dimension",
		"parseCSSColor", "parseColor", "convert", "math", "background", "radius", "splitRadius", "boxShadow", "font",
		"mask", "transform", "origin"} {
		valuesTry(t, fn, []any{s, "red"})
	}
	for name := range cssToRNTransforms {
		valuesTry(t, "styles", []any{name, s, true})
	}
	valuesTry(t, "styles", []any{"width", s, true})
	valuesTry(t, "elementStyle", []any{[]any{"backgroundImage", s}, []any{"backgroundSize", s}})
	valuesTry(t, "parseMask", []any{[]any{"maskImage", s}, []any{"maskComposite", s}})
	for _, prefix := range []string{"linear-gradient(", "radial-gradient(", "conic-gradient("} {
		valuesTry(t, prefix[:strings.Index(prefix, "-")], []any{prefix + s + ")"})
	}
}

func valuesTry(t *testing.T, fn string, args []any) {
	err := tryCatch(func() { valuesCall(fn, args) })
	if _, ok := err.(*jsError); err != nil && !ok {
		t.Fatalf("%s(%.200q): %v", fn, args, err)
	}
}

func FuzzValues(f *testing.F) {
	for _, s := range []string{"rgb(from red r g calc(b * 2) / 50%)", "color-mix(in oklch longer hue, red 20%, #fff)",
		"url(a.png) center / 50% auto no-repeat, linear-gradient(to right, red 10%, 20%, blue) red",
		"calc(100% - (2px + 3em) * 2)", "round(up, 10%, 3px)", "italic bold 12px/1.5 \"a b\", c",
		"translate(10px, calc(50% - 1px)) rotate(45deg)", "circle at 10px 20%", "from 45deg at center, red",
		"inset 0 1px 2px red, 1em 2em", "10px 20px / 5%", "underline line-through dotted red", "'\\41 b' /* c */ u+00-ff"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		valuesParseAll(t, s)
	})
}

func FuzzValuesColor(f *testing.F) {
	for _, s := range []string{"rgb(1 2 3)", "hsl(none 5% 5%)", "lab(50 1 2 / .5)", "color(from red xyz x y z)", "color-mix(red, blue 5%)"} {
		f.Add(s, 0.3)
	}
	f.Fuzz(func(t *testing.T, s string, at float64) {
		valuesTry(t, "convert", []any{"a " + s, "red"})
		_ = tryCatch(func() {
			if c := parseCSSColor(s, "red"); c != nil {
				for _, space := range []string{"srgb", "oklch", "hsl", "hwb", "lab", "prophoto-rgb"} {
					mixColors(*c, *parseCSSColor("blue", ""), at, &interpolationMethod{space, "longer"})
				}
			}
		})
	})
}
