// SPDX-License-Identifier: MPL-2.0

package engine

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

// paintCase is a call of a builder of Satori with its result, see
// testdata/paint_*.json.
type paintCase struct {
	Fn     string
	Args   map[string]any
	Style  json.RawMessage
	Result *string
	Error  *string
}

func paintTestValue(t testing.TB, d *json.Decoder) any {
	token, err := d.Token()
	if err != nil {
		t.Fatal(err)
	}
	switch token {
	case json.Delim('{'):
		o := obj()
		for d.More() {
			key, _ := d.Token()
			o.Set(key.(string), paintTestValue(t, d))
		}
		_, _ = d.Token()
		return o
	case json.Delim('['):
		list := []any{}
		for d.More() {
			list = append(list, paintTestValue(t, d))
		}
		_, _ = d.Token()
		return list
	case nil:
		return jsNull
	}
	return token
}

func paintTestOptional(m any, key string) *float64 {
	switch m := m.(type) {
	case *Obj:
		if n, ok := m.Num(key); ok {
			return &n
		}
	case map[string]any:
		if n, ok := m[key].(float64); ok {
			return &n
		}
	}
	return nil
}

func paintTestOrigin(v any) *transformOrigin {
	if v == nil {
		return nil
	}
	return &transformOrigin{
		xRelative: paintTestOptional(v, "xRelative"),
		yRelative: paintTestOptional(v, "yRelative"),
		xAbsolute: paintTestOptional(v, "xAbsolute"),
		yAbsolute: paintTestOptional(v, "yAbsolute"),
		zAbsolute: paintTestOptional(v, "zAbsolute"),
	}
}

func paintTestStyle(t testing.TB, data json.RawMessage, b box) *Obj {
	if data == nil {
		return obj()
	}
	style := paintTestValue(t, json.NewDecoder(strings.NewReader(string(data)))).(*Obj)
	if v, ok := style.Get("transform").(*Obj); ok {
		var functions []transformFunction
		for _, fn := range v.Get("functions").([]any) {
			functions = append(functions, transformFunction{fn.(*Obj).Str("name"), fn.(*Obj).Get("args").([]any)})
		}
		style.Set("transform", &transformList{functions: functions, state: resolveTransformState(transformStateArgs{
			functions: functions, box: b, origin: paintTestOrigin(v.Get("origin")), parent: rootTransformState,
		})})
	}
	if v, ok := style.Get("backgroundImage").([]any); ok {
		var list []*background
		for _, item := range v {
			o := item.(*Obj)
			list = append(list, &background{
				image: o.Str("image"), size: o.Str("size"), position: o.Str("position"), repeat: o.Str("repeat"),
				origin: o.Str("origin"), clip: o.Str("clip"), blendMode: o.Str("blendMode"),
			})
		}
		style.Set("backgroundImage", list)
	}
	if v, ok := style.Get("maskImage").([]any); ok {
		var list []*maskProperty
		for _, item := range v {
			o := item.(*Obj)
			list = append(list, &maskProperty{
				image: o.Str("image"), size: o.Str("size"), position: o.Str("position"), repeat: o.Str("repeat"),
				origin: o.Str("origin"), clip: o.Str("clip"), composite: o.Str("composite"), mode: o.Str("mode"),
			})
		}
		style.Set("maskImage", list)
	}
	if v, ok := style.Get("boxShadow").([]any); ok {
		list := []*boxShadowValue{}
		for _, item := range v {
			o := item.(*Obj)
			list = append(list, &boxShadowValue{
				inset: o.Get("inset") == true, offsetX: o.Get("offsetX"), offsetY: o.Get("offsetY"),
				blurRadius: o.Get("blurRadius"), spreadRadius: o.Get("spreadRadius"), color: o.Str("color"),
			})
		}
		style.Set("boxShadow", list)
	}
	return style
}

func paintTestInheritable(style *Obj) *Obj {
	node := newLayoutNode(LayoutStyle{})
	node.layout.width, node.layout.height = 40, 20
	inherited := obj()
	for _, key := range []string{"fontSize", "color", "_viewportWidth", "_viewportHeight"} {
		if style.Has(key) {
			inherited.Set(key, style.Get(key))
		}
	}
	inherited.Set("_elements", &elementReferences{nodes: map[string]*LayoutNode{"ref": node}})
	return inherited
}

func paintTestEnv() *renderEnv {
	return &renderEnv{ctx: context.Background(), images: map[string]resolvedImage{}, limits: Limits{
		MaxImages: 1000, MaxImageBytes: 1 << 20, MaxImagePixels: 1 << 30, MaxSVGBytes: 1 << 26,
	}}
}

func paintTestJSON(values ...any) string {
	parts := make([]string, len(values))
	for i, v := range values {
		switch v := v.(type) {
		case mat4:
			items := make([]any, len(v))
			for j := range v {
				items[j] = v[j]
			}
			parts[i] = "null"
			if v != nil {
				parts[i] = "[" + strings.TrimSuffix(strings.TrimPrefix(paintTestJSON(items...), "["), "]") + "]"
			}
		case float64:
			parts[i] = "null"
			if isFinite(v) {
				parts[i] = numStr(v)
			}
		case bool:
			parts[i] = str(v)
		case string:
			parts[i] = `"` + v + `"`
		}
	}
	return "[" + strings.Join(parts, ",") + "]"
}

func (c *paintCase) run(t testing.TB) string {
	num := func(key string) float64 { n, _ := c.Args[key].(float64); return n }
	text := func(key string) string { s, _ := c.Args[key].(string); return s }
	b := box{num("left"), num("top"), num("width"), num("height")}
	functions := func(v any) (list []transformFunction) {
		for _, fn := range v.([]any) {
			fn := fn.(map[string]any)
			list = append(list, transformFunction{fn["name"].(string), fn["args"].([]any)})
		}
		return list
	}
	var style *Obj
	if c.Fn != "transform" {
		style = paintTestStyle(t, c.Style, b)
	}
	switch c.Fn {
	case "rect":
		return rect(paintTestEnv(), rectArgs{
			id: text("id"), left: b.left, top: b.top, width: b.width, height: b.height, src: text("src"),
			svgAspectRatio: text("svgAspectRatio"), debug: c.Args["debug"] == true, opacity: num("opacity"), drawn: &drawnFlags{},
		}, style, paintTestInheritable(style))
	case "radius":
		var sides []bool
		if list, ok := c.Args["sides"].([]any); ok {
			for _, v := range list {
				sides = append(sides, v.(bool))
			}
		}
		var inset *[4]float64
		if list, ok := c.Args["inset"].([]any); ok {
			inset = &[4]float64{list[0].(float64), list[1].(float64), list[2].(float64), list[3].(float64)}
		}
		return borderRadiusPath(b, style, sides, c.Args["full"] == true, inset)
	case "outline":
		return outline(text("id"), b, false, style)
	case "transform":
		state := rootTransformState
		var last box
		for _, link := range c.Args["chain"].([]any) {
			link := link.(map[string]any)
			lb := link["box"].(map[string]any)
			last = box{lb["left"].(float64), lb["top"].(float64), lb["width"].(float64), lb["height"].(float64)}
			state = resolveTransformState(transformStateArgs{
				functions: functions(link["functions"]), box: last, origin: paintTestOrigin(link["origin"]), parent: state,
				preserve3d: link["preserve3d"] == true, perspectiveDistance: paintTestOptional(link, "perspectiveDistance"),
				perspectiveOrigin: paintTestOrigin(link["perspectiveOrigin"]), canProject: link["canProject"] == true,
			})
		}
		return paintTestJSON(state.world, state.projection, state.perspective, state.behindViewer,
			getDepth(state, last.left, last.top), isBackFacing(state), buildTransform(last, &transformList{state: state}, false))
	case "project":
		state := resolveTransformState(transformStateArgs{functions: functions(c.Args["functions"]), box: b, parent: rootTransformState, canProject: true})
		matrix := state.projection
		if matrix == nil {
			matrix = state.world
		}
		child := c.Args["child"].(map[string]any)
		inner, node := newLayoutNode(LayoutStyle{}), newLayoutNode(LayoutStyle{})
		inner.layout = computedLayout{left: child["left"].(float64), top: child["top"].(float64), width: child["width"].(float64), height: child["height"].(float64)}
		node.layout = computedLayout{left: b.left, top: b.top, width: b.width, height: b.height}
		node.insertChild(inner)
		return projectPlane(text("svg"), projectedElement{matrix: matrix, node: node, left: b.left, top: b.top, style: style, id: "id-1"})
	case "drop":
		s := shadowStyle{shadowColor: []string{}, shadowOffset: []shadowOffset{}, shadowRadius: []float64{}}
		for i, color := range c.Args["shadowColor"].([]any) {
			offset := c.Args["shadowOffset"].([]any)[i].(map[string]any)
			s.shadowColor = append(s.shadowColor, color.(string))
			s.shadowOffset = append(s.shadowOffset, shadowOffset{offset["width"].(float64), offset["height"].(float64)})
			s.shadowRadius = append(s.shadowRadius, c.Args["shadowRadius"].([]any)[i].(float64))
		}
		return buildDropShadow("x", b.width, b.height, s, c.Args["transparent"] == true)
	case "nest":
		return nestClipChains(text("svg"))
	}
	t.Fatalf("unknown function %q", c.Fn)
	return ""
}

var paintTestNumber = regexp.MustCompile(`-?(?:\d+\.?\d*|\.\d+)(?:e[+-]?\d+)?`)

// paintTestSame compares numbers with a relative tolerance, since the results
// of trigonometric functions differ in the last digits.
func paintTestSame(a, b string) bool {
	if a == b {
		return true
	}
	na, nb := paintTestNumber.FindAllString(a, -1), paintTestNumber.FindAllString(b, -1)
	if len(na) != len(nb) || paintTestNumber.ReplaceAllString(a, "#") != paintTestNumber.ReplaceAllString(b, "#") {
		return false
	}
	for i := range na {
		x, _ := strconv.ParseFloat(na[i], 64)
		y, _ := strconv.ParseFloat(nb[i], 64)
		if math.Abs(x-y) > 1e-9*max(1, math.Abs(x), math.Abs(y)) {
			return false
		}
	}
	return true
}

func TestPaint(t *testing.T) {
	files, _ := filepath.Glob("testdata/paint_*.json")
	if extra := os.Getenv("PAINT_CASES"); extra != "" {
		more, _ := filepath.Glob(extra)
		files = append(files, more...)
	}
	if len(files) == 0 {
		t.Fatal("no cases")
	}
	for _, file := range files {
		t.Run(filepath.Base(file), func(t *testing.T) {
			data, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			var cases []paintCase
			if err := json.Unmarshal(data, &cases); err != nil {
				t.Fatal(err)
			}
			exact, failures := 0, 0
			for i, c := range cases {
				var got string
				err := tryCatch(func() { got = c.run(t) })
				ok := false
				switch {
				case c.Error != nil:
					// TypeErrors of JavaScript are errors with any message.
					ok = err != nil && (*c.Error == "TypeError" || err.Error() == *c.Error)
					if ok {
						exact++
					}
				case err == nil && c.Result != nil:
					ok = paintTestSame(got, *c.Result)
					if got == *c.Result {
						exact++
					}
				}
				if !ok {
					if failures++; failures <= 5 {
						args, _ := json.Marshal(c.Args)
						want := "error " + str(orUndef(paintDerefString(c.Error)))
						if c.Result != nil {
							want = *c.Result
							// Only the part that differs.
							n := 0
							for n < len(want) && n < len(got) && want[n] == got[n] {
								n++
							}
							n = max(0, n-60)
							want, got = want[n:min(len(want), n+400)], got[min(n, len(got)):min(len(got), n+400)]
						}
						t.Errorf("%d: %s %s %s\n got %s (error %v)\nwant %s", i, c.Fn, args, c.Style, got, err, want)
					}
				}
			}
			t.Logf("%d cases, %d identical, %d failed", len(cases), exact, failures)
		})
	}
}

func paintDerefString(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// paintFuzz fails for panics other than thrown errors.
func paintFuzz(t *testing.T, f func()) {
	defer func() {
		switch r := recover().(type) {
		case nil, *jsError, *abortError:
		case runtime.Error:
			panic(r)
		default:
			t.Fatalf("panic: %v", r)
		}
	}()
	f()
}

func FuzzBackgroundImage(f *testing.F) {
	for _, s := range []string{
		"linear-gradient(45deg in oklch longer hue, red 0 10%, 20%, blue calc(50% + 1px))",
		"repeating-linear-gradient(to top left, red, #0000 5px)",
		"radial-gradient(closest-side, red, 20%, blue)",
		"repeating-radial-gradient(circle 0 at left 10px, red, blue 1e3%)",
		"repeating-conic-gradient(from 1turn at 10% top, red 0, blue 0.00001deg)",
		"conic-gradient(red 0 0, 5rad, transparent)",
		"element(#ref)", "red", "url(",
	} {
		f.Add(s, "round space", "10% auto", "right 1px bottom", 10.0, 0.5)
	}
	f.Fuzz(func(t *testing.T, image, repeat, size, position string, width, height float64) {
		style := obj("fontSize", 16.0, "color", "red", "_viewportWidth", 100.0, "_viewportHeight", 100.0)
		for _, asMask := range []bool{false, true} {
			paintFuzz(t, func() {
				b := box{1, 2, width, height}
				_, def := backgroundImage(paintTestEnv(), backgroundImageArgs{
					id: "x", box: b, origin: b, image: image, repeat: repeat, size: size, position: position, asMask: asMask,
				}, paintTestInheritable(style))
				if strings.Contains(def, "<script") {
					t.Fatal("injection")
				}
			})
		}
	})
}

func FuzzBorderRadius(f *testing.F) {
	f.Add("10px 5%", "calc(1px + 5%)", "scoop", "solid", "dashed", 1.0, 5.0, 100.0)
	f.Add("1e300px", "50%", "superellipse(-1e9)", "groove", "double", 1e300, 3.0, 0.0)
	f.Fuzz(func(t *testing.T, a, b, shape, s1, s2 string, w1, w2, size float64) {
		style := obj("fontSize", 16.0, "borderTopLeftRadius", a, "borderBottomRightRadius", b, "cornerTopLeftShape", shape,
			"borderTopWidth", w1, "borderLeftWidth", w2, "borderTopStyle", s1, "borderLeftStyle", s2,
			"outlineStyle", s1, "outlineWidth", w1, "objectPosition", a, "clipPath", b, "objectFit", "cover")
		paintFuzz(t, func() {
			rect(paintTestEnv(), rectArgs{id: "x", width: size, height: 10, opacity: 1, src: "a"}, style, style)
			outline("x", box{0, 0, size, 10}, false, style)
		})
	})
}

func FuzzNestClipChains(f *testing.F) {
	f.Add(`<clipPath id="a" clip-path="url(#b)"/><clipPath id="b" clip-path="url(#a)"/><g clip-path="url(#a)"><rect/></g>`)
	f.Fuzz(func(t *testing.T, svg string) {
		paintFuzz(t, func() {
			nestClipChains(svg)
			perspectiveDrawsShapes(svg)
			shadowShiftPath(svg, 1, 2)
		})
	})
}

func TestPaintLimits(t *testing.T) {
	style := obj("fontSize", 16.0, "color", "red")
	b := box{0, 0, 100, 100}
	stops := strings.Repeat("red,transparent,", 5000) + "red"
	for _, image := range []string{
		"repeating-conic-gradient(red 0, blue 0.0000001deg)",
		"repeating-conic-gradient(#000 0, #fff 0.5deg)",
		"conic-gradient(" + stops + ")",
		"linear-gradient(in oklab, " + stops + ")",
		"repeating-linear-gradient(" + stops + ")",
	} {
		env := paintTestEnv()
		_, def := backgroundImage(env, backgroundImageArgs{id: "x", box: b, origin: b, image: image}, style)
		if len(def) == 0 || len(def) > 20<<20 {
			t.Errorf("%.40s: %d bytes", image, len(def))
		}
	}
	env := paintTestEnv()
	env.limits.MaxSVGBytes = 1000
	defer func() {
		if a, _ := recover().(*abortError); a == nil {
			t.Error("over the limit without an abort")
		}
	}()
	backgroundImage(env, backgroundImageArgs{id: "x", box: b, origin: b, image: "conic-gradient(red, blue)"}, style)
}

func TestPaintToFixed(t *testing.T) {
	for _, c := range []struct {
		n      float64
		digits int
		want   string
	}{
		{0.125, 2, "0.13"}, {-0.125, 2, "-0.13"}, {2.5, 0, "3"}, {1.005, 2, "1.00"}, {0.0078125, 6, "0.007813"},
		{-1e-9, 6, "-0.000000"}, {1e21, 2, "1e+21"}, {0.5, 0, "1"}, {10, 2, "10.00"},
	} {
		if got := toFixed(c.n, c.digits); got != c.want {
			t.Errorf("%v.toFixed(%d) = %s, want %s", c.n, c.digits, got, c.want)
		}
	}
}

func BenchmarkPaintPow(b *testing.B) {
	for b.Loop() {
		paintPow(0.3, 1.7)
	}
}
