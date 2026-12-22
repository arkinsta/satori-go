// SPDX-License-Identifier: MPL-2.0

package engine

import (
	"encoding/json"
	"math"
	"os"
	"reflect"
	"strings"
	"testing"
)

type textCase struct {
	Fn     string
	Args   []any
	Result any
	Error  string
}

// textFromJSON converts JSON to the values of the engine.
func textFromJSON(d *json.Decoder) any {
	token, err := d.Token()
	if err != nil {
		panic(err)
	}
	switch token := token.(type) {
	case json.Delim:
		if token == '[' {
			list := []any{}
			for d.More() {
				list = append(list, textFromJSON(d))
			}
			d.Token()
			return list
		}
		o := obj()
		for d.More() {
			key, _ := d.Token()
			o.Set(key.(string), textFromJSON(d))
		}
		d.Token()
		if n, ok := o.Get("$num").(string); ok {
			return toNumber(n)
		}
		return o
	case nil:
		return nil
	}
	return token
}

func readTextCases(t *testing.T, name string) []textCase {
	data, err := os.ReadFile("testdata/" + name + ".json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []textCase
	for _, item := range textFromJSON(json.NewDecoder(strings.NewReader(string(data)))).([]any) {
		o := item.(*Obj)
		cases = append(cases, textCase{o.Str("fn"), o.Get("args").([]any), o.Get("result"), o.Str("error")})
	}
	return cases
}

func textSame(a, b any) bool {
	if x, ok := a.(float64); ok && x != x {
		y, ok := b.(float64)
		return ok && y != y
	}
	if x, ok := a.(*Obj); ok {
		y, ok := b.(*Obj)
		if !ok || x.Len() != y.Len() {
			return false
		}
		for _, key := range x.Keys() {
			if !y.Has(key) || !textSame(x.Get(key), y.Get(key)) {
				return false
			}
		}
		return true
	}
	if x, ok := a.([]any); ok {
		y, ok := b.([]any)
		if !ok || len(x) != len(y) {
			return false
		}
		for i := range x {
			if !textSame(x[i], y[i]) {
				return false
			}
		}
		return true
	}
	return reflect.DeepEqual(a, b)
}

func textDump(v any) string {
	if o, ok := v.(*Obj); ok {
		var parts []string
		for _, key := range o.Keys() {
			parts = append(parts, key+": "+textDump(o.Get(key)))
		}
		return "{" + strings.Join(parts, ", ") + "}"
	}
	if list, ok := v.([]any); ok {
		var parts []string
		for _, item := range list {
			parts = append(parts, textDump(item))
		}
		return "[" + strings.Join(parts, " | ") + "]"
	}
	return str(v)
}

func textAnyList[T any](list []T) []any {
	out := make([]any, len(list))
	for i, item := range list {
		out[i] = item
	}
	return out
}

func runTextCases(t *testing.T, name string, call func(c textCase) any) {
	for _, c := range readTextCases(t, name) {
		var got any
		err := tryCatch(func() { got = call(c) })
		if c.Error != "" {
			if err == nil || err.Error() != c.Error {
				t.Errorf("%s(%s): error %v, want %s", c.Fn, textDump(c.Args), err, c.Error)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s(%s): %v", c.Fn, textDump(c.Args), err)
		} else if !textSame(got, c.Result) {
			t.Errorf("%s(%s):\n got %s\nwant %s", c.Fn, textDump(c.Args), textDump(got), textDump(c.Result))
		}
	}
}

func TestTextProcessor(t *testing.T) {
	runTextCases(t, "text_processor", func(c textCase) any {
		num := func(i int) float64 { n, _ := c.Args[i].(float64); return n }
		switch c.Fn {
		case "transform":
			return processTextTransform(c.Args[0].(string), c.Args[1], "")
		case "preprocess":
			p := preprocessText(c.Args[0].(string), c.Args[1].(*Obj), "")
			result := obj(
				"words", textAnyList(p.words),
				"requiredBreaks", textAnyList(p.requiredBreaks),
				"allowSoftWrap", p.allowSoftWrap,
				"allowBreakWord", p.allowBreakWord,
				"allowBreakWordInMinContent", p.allowBreakWordInMinContent,
				"processedContent", p.processedContent,
				"shouldCollapseTabsAndSpaces", p.shouldCollapseTabsAndSpaces,
				"lineLimit", p.lineLimit,
			)
			if !math.IsInf(p.lineLimit, 1) {
				result.Set("blockEllipsis", p.blockEllipsis)
			}
			return result
		case "align":
			return resolveTextAlign(c.Args[0], c.Args[1])
		case "canBreak":
			always, inMinContent := canBreakWords(c.Args[0].(string), c.Args[1].(string))
			return obj("allowBreakWord", always, "allowBreakWordInMinContent", inMinContent)
		case "tabWidth":
			return getTabWidth(c.Args[0].(*Obj), num(1))
		case "tabAdvance":
			return getTabAdvance(num(0), int(num(1)), num(2), num(3))
		}
		t.Fatalf("unknown function %s", c.Fn)
		return nil
	})
}

func TestTextBuilders(t *testing.T) {
	boxes := []glyphBox{
		{x1: 12.3, x2: 15.1, y1: 20, y2: 40},
		{x1: 14, x2: 20.7, y1: 20, y2: 40},
		{x1: 50, x2: 60, y1: 20, y2: 21},
		{x1: 80, x2: 200, y1: 1, y2: 99},
	}
	runTextCases(t, "text_builder", func(c textCase) any {
		switch c.Fn {
		case "decoration":
			a := c.Args[0].(*Obj)
			return buildDecoration(decorationArgs{
				width: a.NumOr("width", 0), left: a.NumOr("left", 0), top: a.NumOr("top", 0),
				ascender: a.NumOr("ascender", 0), clipPathId: a.Str("clipPathId"),
				matrix: a.Str("matrix"), glyphBoxes: boxes,
			}, c.Args[1].(*Obj))
		case "text":
			a := c.Args[0].(*Obj)
			markup, shape := buildText(textArgs{
				content: a.Str("content"), filter: a.Str("filter"), id: a.Str("id"),
				left: a.NumOr("left", 0), top: a.NumOr("top", 0),
				width: a.NumOr("width", 0), height: a.NumOr("height", 0),
				matrix: a.Str("matrix"), image: a.Str("image"), clipPathId: a.Str("clipPathId"),
				debug: truthy(a.Get("debug")), shape: truthy(a.Get("shape")),
			}, c.Args[1].(*Obj))
			return []any{markup, shape}
		case "glyphPaths":
			return buildGlyphPaths(c.Args[0].(string), c.Args[1].(string), c.Args[2].(*Obj), c.Args[3].(float64), c.Args[4].(string))
		}
		t.Fatalf("unknown function %s", c.Fn)
		return nil
	})
}

func TestTextLongestPrefix(t *testing.T) {
	for _, n := range []int{0, 1, 2, 999, 1000, 1001, 1002, 5000} {
		for _, first := range []int{1, 2, 1000, 1001, 1002, 4999, 5000, 5001} {
			want := min(n, first-1)
			if got := textLongestPrefix(n, func(count int) bool {
				if count < 1 || count > n {
					t.Fatalf("exceeds(%d) of %d", count, n)
				}
				return count >= first
			}); got != want {
				t.Errorf("n %d, first %d: %d, want %d", n, first, got, want)
			}
		}
	}
}

func TestDecorationWavyPathIsBounded(t *testing.T) {
	for _, x2 := range []float64{1e6, 1e18, math.Inf(1), math.NaN()} {
		if path := decorationWavyPath(0, x2, 1, 1); len(path) > 1000 {
			t.Errorf("%v: %d bytes", x2, len(path))
		}
	}
}

func FuzzTextProcessor(f *testing.F) {
	f.Add("a b\n c\t", "capitalize full-width", "pre-line", `2 "x"`)
	f.Add("ΑΣ. İ", "lowercase", "normal", "3")
	f.Fuzz(func(t *testing.T, content, transform, whiteSpace, clamp string) {
		if err := tryCatch(func() {
			p := preprocessText(content, obj(
				"textTransform", transform, "whiteSpace", whiteSpace,
				"lineClamp", clamp, "display", "block",
			), "")
			if got := strings.Join(p.words, ""); got != p.processedContent {
				t.Errorf("words %q of %q", got, p.processedContent)
			}
		}); err != nil {
			t.Error(err)
		}
	})
}
