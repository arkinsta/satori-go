// SPDX-License-Identifier: MPL-2.0

package engine

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"strings"
	"testing"
)

// The files of testdata have the results of Satori 0.67.1.

// styleTestDecode decodes JSON to the values of the engine, keeping the order of
// keys.
func styleTestDecode(d *json.Decoder) any {
	token, err := d.Token()
	if err != nil {
		panic(err)
	}
	switch token := token.(type) {
	case json.Delim:
		if token == '[' {
			list := []any{}
			for d.More() {
				list = append(list, styleTestDecode(d))
			}
			_, _ = d.Token()
			return list
		}
		o := &Obj{}
		for d.More() {
			key, _ := d.Token()
			o.Set(key.(string), styleTestDecode(d))
		}
		_, _ = d.Token()
		if n := o.Str("$n"); n != "" {
			return toNumber(n)
		}
		return o
	case nil:
		return jsNull
	}
	return token
}

func styleTestCases(t testing.TB, file string) []*Obj {
	t.Helper()
	data, err := os.ReadFile("testdata/" + file)
	if err != nil {
		t.Fatal(err)
	}
	var cases []*Obj
	for _, c := range styleTestDecode(json.NewDecoder(bytes.NewReader(data))).([]any) {
		cases = append(cases, c.(*Obj))
	}
	return cases
}

// styleTestFormat writes a value like the scripts that made testdata.
func styleTestFormat(b *strings.Builder, value any) {
	list := func(n int, item func(i int) any) {
		b.WriteByte('[')
		for i := range n {
			if i > 0 {
				b.WriteByte(',')
			}
			styleTestFormat(b, item(i))
		}
		b.WriteByte(']')
	}
	optional := func(kv ...any) {
		o := &Obj{}
		for i := 0; i < len(kv); i += 2 {
			value := kv[i+1]
			if p, ok := value.(*float64); ok {
				value = nil
				if p != nil {
					value = *p
				}
			}
			if value != nil && value != "" && value != false {
				o.Set(kv[i].(string), value)
			}
		}
		styleTestFormat(b, o)
	}
	switch v := value.(type) {
	case nil:
		b.WriteString("undefined")
	case *Obj:
		b.WriteByte('{')
		first := true
		for _, e := range v.entries {
			if e.val == nil {
				continue
			}
			if !first {
				b.WriteByte(',')
			}
			first = false
			b.WriteString(jsonQuote(e.key) + ":")
			styleTestFormat(b, e.val)
		}
		b.WriteByte('}')
	case string:
		b.WriteString(jsonQuote(v))
	case []any:
		list(len(v), func(i int) any { return v[i] })
	case []string:
		list(len(v), func(i int) any { return v[i] })
	case []float64:
		list(len(v), func(i int) any { return v[i] })
	case []bool:
		list(len(v), func(i int) any { return v[i] })
	case []shadowOffset:
		list(len(v), func(i int) any { return obj("height", v[i].height, "width", v[i].width) })
	case []counterChange:
		list(len(v), func(i int) any {
			c := obj("name", v[i].name, "value", nil, "reversed", nil)
			if v[i].value != nil {
				c.Set("value", *v[i].value)
			}
			if v[i].reversed {
				c.Set("reversed", true)
			}
			return c
		})
	case *transformList:
		list(len(v.functions), func(i int) any { return obj("name", v.functions[i].name, "args", v.functions[i].args) })
	case *transformOrigin:
		optional("xRelative", v.xRelative, "xAbsolute", v.xAbsolute, "yRelative", v.yRelative,
			"yAbsolute", v.yAbsolute, "zAbsolute", v.zAbsolute)
	case *calcLength:
		styleTestFormat(b, obj("$calc", []any{v.calc(0), v.calc(100), v.calc(333)}))
	case *fitContent:
		styleTestFormat(b, obj("fitContent", v.limit))
	case []*background:
		b.WriteByte('[')
		for i, l := range v {
			if i > 0 {
				b.WriteByte(',')
			}
			optional("attachment", l.attachment, "blendMode", l.blendMode, "clip", l.clip, "color", l.color, "image", l.image,
				"origin", l.origin, "position", l.position, "repeat", l.repeat, "size", l.size)
		}
		b.WriteByte(']')
	case []*maskProperty:
		b.WriteByte('[')
		for i, l := range v {
			if i > 0 {
				b.WriteByte(',')
			}
			optional("clip", l.clip, "composite", l.composite, "image", l.image, "mode", l.mode,
				"origin", l.origin, "position", l.position, "repeat", l.repeat, "size", l.size)
		}
		b.WriteByte(']')
	case []*boxShadowValue:
		b.WriteByte('[')
		for i, s := range v {
			if i > 0 {
				b.WriteByte(',')
			}
			optional("blurRadius", s.blurRadius, "color", s.color, "inset", s.inset,
				"offsetX", s.offsetX, "offsetY", s.offsetY, "spreadRadius", s.spreadRadius)
		}
		b.WriteByte(']')
	case []*cssFilter:
		list(len(v), func(i int) any { return v[i].typ })
	default:
		b.WriteString(str(v))
	}
}

func styleTestString(value any) string {
	var b strings.Builder
	styleTestFormat(&b, value)
	return b.String()
}

func styleTestOptional(o *Obj, key string) any {
	if value := o.Get(key); value != any(jsNull) {
		return value
	}
	return nil
}

// styleTestCompare compares the result of f with the one of a case.
func styleTestCompare(t *testing.T, c *Obj, input string, f func() any) {
	t.Helper()
	var got any
	err := tryCatch(func() { got = f() })
	// Unlike Satori, values that can't be painted are errors.
	for _, stricter := range []string{`{"color":"foo"}`, `{"color":"hsl(foo)"}`, `{"color":5}`, `{"backgroundColor":"foo"}`, `{"letterSpacing":"foo"}`, `{"boxShadow":"foo"}`, `{"boxShadow":"var(--c)"}`} {
		if strings.HasSuffix(input, stricter) {
			if message := styleTestString(got); (err == nil || !strings.Contains(err.Error(), "Invalid ")) && !strings.Contains(message, "Invalid ") {
				t.Errorf("%s\n got %s, error %v\nwant an error", input, message, err)
			}
			return
		}
	}
	if message, ok := c.Get("error").(string); ok {
		if err == nil {
			t.Errorf("%s\n got %s\nwant error %s", input, styleTestString(got), message)
		} else if err.Error() != message {
			t.Errorf("%s\n got error %s\nwant error %s", input, err, message)
		}
		return
	}
	want := styleTestString(c.Get("result"))
	if err != nil {
		t.Errorf("%s\n got error %v\nwant %s", input, err, want)
	} else if got := styleTestString(got); got != want {
		t.Errorf("%s\n got %s\nwant %s", input, got, want)
	}
}

func TestTailwind(t *testing.T) {
	for _, c := range styleTestCases(t, "tailwind.json") {
		dimension := func(key string) *float64 {
			if size, ok := c.Num(key); ok {
				return ptr(size)
			}
			return nil
		}
		config, _ := c.Get("config").(*Obj)
		style, _ := c.Get("style").(*Obj)
		styleTestCompare(t, c, styleTestString(c), func() any {
			unknown := 0
			tw := getTw(dimension("width"), dimension("height"), config, func(string) { unknown++ })
			results := []any{}
			for _, classes := range c.Get("classes").([]any) {
				results = append(results, tw(classes.(string), style))
			}
			if want, _ := c.Num("unknown"); want != float64(unknown) {
				t.Errorf("%s: %d unknown classes", styleTestString(c), unknown)
			}
			return results
		})
	}
}

func styleTestClose(a, b float64) bool {
	return a == b || a != a && b != b || math.Abs(a-b) <= 1e-9*math.Max(math.Abs(a), math.Abs(b))
}

func TestStyleUtils(t *testing.T) {
	inherited := obj("_viewportWidth", 1200.0, "_viewportHeight", 631.0, "_chRatio", 0.6, "lineHeight", 1.7, "fontSize", 18.0)
	nullable := func(p *float64) any {
		if p == nil {
			return jsNull
		}
		return *p
	}
	var variables *Obj
	for _, c := range styleTestCases(t, "style_utils.json") {
		fn := c.Str("fn")
		args, _ := c.Get("args").([]any)
		arg := func(i int) any {
			if i < len(args) && args[i] != any(jsNull) {
				return args[i]
			}
			return nil
		}
		text := func(i int) string { s, _ := arg(i).(string); return s }
		num := func(i int) float64 { n, _ := arg(i).(float64); return n }
		object := func(i int) *Obj { o, _ := arg(i).(*Obj); return o }
		if fn == "vars" {
			variables = object(0)
			continue
		}
		styleTestCompare(t, c, fn+" "+styleTestString(args), func() any {
			switch fn {
			case "lengthToNumber":
				return nullable(lengthToNumber(arg(0), num(1), num(2), inherited, arg(3) == true))
			case "lengthToNumberNoStyle":
				return nullable(lengthToNumber(arg(0), num(1), num(2), nil, arg(3) == true))
			case "asSize", "asPointPercentageLength", "asPointAutoPercentageLength":
				f := map[string]func(any, string, func(error)) any{"asSize": asSize,
					"asPointPercentageLength": asPointPercentageLength, "asPointAutoPercentageLength": asPointAutoPercentageLength}[fn]
				errs := []any{}
				value := f(arg(0), text(1), func(err error) { errs = append(errs, err.Error()) })
				if value == nil {
					value = jsNull
				}
				return []any{value, errs}
			case "segmentWords":
				return segmentWords(text(0), "en")
			case "segmentGraphemes":
				return segmentGraphemes(text(0))
			case "splitImages":
				return splitImages(text(0), func(s string) bool { return strings.ContainsAny(s, "👍\ufe0f") })
			case "xmlString":
				return xmlString(text(0), object(1), text(2))
			case "parseViewBox":
				if values := parseViewBox(text(0)); values != nil {
					return values
				}
				return jsNull
			case "midline":
				return midline(text(0))
			case "splitEffects":
				return splitEffects(text(0), nil)
			case "splitEffectsSpace":
				return splitEffects(text(0), isJSSpace)
			case "pickBalancedLimit":
				return pickBalancedLimit(num(0), num(1), func(l float64) []float64 {
					if l > 180 {
						return nil
					}
					return []float64{l * 0.9, l * 0.7, math.Max(0, 120-l)}
				})
			case "roundToLayout":
				return roundToLayout(num(0), num(1))
			case "snapToDevicePixels":
				return snapToDevicePixels(num(0), num(1))
			case "roundUpToLayout":
				return roundUpToLayout(num(0), num(1), num(2))
			case "toLayoutScale":
				return toLayoutScale(num(0))
			case "checkValue":
				return checkValue(arg(0), obj("a", "1", "n", jsNull), "fb", text(1))
			case "resolveVariables":
				if value := resolveVariables(arg(0), variables); value != nil {
					return value
				}
				return jsNull
			case "mergeVariables":
				return mergeVariables(object(0), object(1))
			case "extract":
				variables, remaining := extractCustomProperties(object(0))
				return []any{variables, remaining}
			case "toPhysical":
				return toPhysicalProperties(object(0), text(1))
			case "parseFontVariant":
				return parseFontVariant(text(0), arg(1))
			case "expandFontVariant":
				return expandFontVariant(arg(0))
			case "getFontFeatureSettings":
				return getFontFeatureSettings(object(0))
			case "parseTextFit":
				fit := parseTextFit(arg(0))
				if fit == nil {
					return jsNull
				}
				result := obj("mode", fit.mode, "method", fit.method)
				if fit.limit != nil {
					result.Set("limit", *fit.limit)
				}
				return result
			case "getLineScales":
				fit := &textFitValue{mode: object(0).Str("mode"), method: object(0).Str("method")}
				if limit, ok := object(0).Num("limit"); ok {
					fit.limit = &limit
				}
				var lines []fitLine
				for _, line := range arg(1).([]any) {
					l := line.(*Obj)
					lines = append(lines, fitLine{l.NumOr("scalable", 0), l.NumOr("remaining", 0), l.Get("forcedBreak") == true})
				}
				return getLineScales(fit, lines)
			case "isInherited":
				return isInherited(text(0))
			case "longhandCount":
				return float64(len(longhandSets[text(0)]))
			}
			t.Fatalf("unknown function %s", fn)
			return nil
		})
	}
}

var styleTestInherited = obj(
	"fontSize", 20.0, "fontWeight", "normal", "fontFamily", "serif", "fontStyle", "normal", "lineHeight", "normal",
	"color", "rgb(9, 8, 7)", "whiteSpace", "normal", "_viewportWidth", 1000.0, "_viewportHeight", 500.0, "_chRatio", 0.55,
	"--c", "blue", "--kw", "unset", "--sp", "  ")

func styleTestObject(c *Obj, key string, fallback *Obj) *Obj {
	if o, ok := c.Get(key).(*Obj); ok {
		return o
	}
	return fallback
}

func TestExpandStyle(t *testing.T) {
	for _, c := range styleTestCases(t, "expand.json") {
		input := "convert=" + str(c.Get("convert")) + " " + styleTestString(c.Get("style"))
		styleTestCompare(t, c, input, func() any {
			errs := []any{}
			var onError func(error)
			if c.Get("lenient") == true {
				onError = func(err error) { errs = append(errs, err.Error()) }
			}
			result := expandStyle(styleTestObject(c, "style", nil), styleTestObject(c, "inh", styleTestInherited),
				onError, c.Get("convert") == true)
			if onError != nil {
				result.Set("errs", errs)
			}
			return result
		})
	}
}

// styleTestLayout has the fields that aren't the default, sorted.
func styleTestLayout(s *LayoutStyle) *Obj {
	o := &Obj{}
	add := func(name string, value, initial any) {
		switch v := value.(type) {
		case *float64:
			value = nil
			if v != nil {
				value = *v
			}
		case string:
			value = orUndef(v)
		}
		if value != nil && value != initial {
			o.Set(name, value)
		}
	}
	set := func(name string, isSet bool) {
		if isSet {
			o.Set(name, "set")
		}
	}
	add("alignContent", s.alignContent, nil)
	add("alignItems", s.alignItems, "stretch")
	add("alignSelf", s.alignSelf, nil)
	add("aspectRatio", s.aspectRatio, nil)
	add("borderBottomWidth", s.borderBottomWidth, 0.0)
	add("borderLeftWidth", s.borderLeftWidth, 0.0)
	add("borderRightWidth", s.borderRightWidth, 0.0)
	add("borderTopWidth", s.borderTopWidth, 0.0)
	add("bottom", s.bottom, nil)
	add("boxSizing", s.boxSizing, "content-box")
	add("clear", s.clear, "none")
	add("columnGap", s.columnGap, nil)
	add("direction", s.direction, "ltr")
	add("display", s.display, nil)
	add("flexBasis", s.flexBasis, nil)
	add("flexDirection", s.flexDirection, "row")
	add("flexGrow", s.flexGrow, 0.0)
	add("flexShrink", s.flexShrink, 1.0)
	add("flexWrap", s.flexWrap, "nowrap")
	add("float", s.float, nil)
	set("gridAutoColumns", s.gridAutoColumns != nil)
	add("gridAutoFlow", s.gridAutoFlow, nil)
	set("gridAutoRows", s.gridAutoRows != nil)
	set("gridColumnEnd", s.gridColumnEnd != nil)
	set("gridColumnStart", s.gridColumnStart != nil)
	set("gridRowEnd", s.gridRowEnd != nil)
	set("gridRowStart", s.gridRowStart != nil)
	set("gridTemplateAreas", s.gridTemplateAreas != nil)
	set("gridTemplateColumns", s.gridTemplateColumns != nil)
	set("gridTemplateRows", s.gridTemplateRows != nil)
	add("height", s.height, "auto")
	add("justifyContent", s.justifyContent, nil)
	add("justifyItems", s.justifyItems, nil)
	add("justifySelf", s.justifySelf, nil)
	add("left", s.left, nil)
	add("marginBottom", s.marginBottom, 0.0)
	add("marginLeft", s.marginLeft, 0.0)
	add("marginRight", s.marginRight, 0.0)
	add("marginTop", s.marginTop, 0.0)
	add("maxHeight", s.maxHeight, nil)
	add("maxWidth", s.maxWidth, nil)
	add("minHeight", s.minHeight, nil)
	add("minWidth", s.minWidth, nil)
	add("order", s.order, 0.0)
	add("overflowX", s.overflowX, "visible")
	add("overflowY", s.overflowY, "visible")
	add("paddingBottom", s.paddingBottom, 0.0)
	add("paddingLeft", s.paddingLeft, 0.0)
	add("paddingRight", s.paddingRight, 0.0)
	add("paddingTop", s.paddingTop, 0.0)
	add("position", s.position, "relative")
	if s.replaced {
		o.Set("replaced", true)
	}
	add("right", s.right, nil)
	add("rowGap", s.rowGap, nil)
	add("top", s.top, nil)
	add("width", s.width, "auto")
	return o
}

var styleTestDefaults = obj("overflowX", "visible", "overflowY", "visible", "overflow", "visible",
	"borderTopWidth", 0.0, "borderRightWidth", 0.0, "borderBottomWidth", 0.0, "borderLeftWidth", 0.0,
	"position", "static", "__listItem", false, "direction", "ltr")

func TestCompute(t *testing.T) {
	const unsized = "data:image/foo,abc"
	env := &renderEnv{images: map[string]resolvedImage{unsized: {src: unsized}}}
	env.limits.MaxImageBytes = 1 << 20
	env.limits.MaxImagePixels = 1 << 20
	env.limits.MaxImages = 1000
	for _, c := range styleTestCases(t, "compute.json") {
		input := c.Str("type") + " " + styleTestString(c.Get("style")) + " " + styleTestString(c.Get("props")) +
			" " + styleTestString(c.Get("legacy"))
		inherited := styleTestObject(c, "inh", styleTestInherited)
		styleTestCompare(t, c, input, func() any {
			errs := []any{}
			opts := computeOptions{convertColors: true, pointScaleFactor: 1, listDepth: int(c.NumOr("depth", 0))}
			if c.Get("lenient") == true {
				opts.onStyleError = func(err error) { errs = append(errs, err.Error()) }
			}
			if psf, ok := c.Num("psf"); ok {
				opts.pointScaleFactor = psf
			}
			if legacy := styleTestObject(c, "legacy", nil); legacy != nil {
				opts.legacy = LegacyOptions{
					Display:        legacy.Str("display"),
					BoxSizing:      legacy.Str("boxSizing"),
					Position:       legacy.Str("position"),
					BorderStyle:    legacy.Str("borderStyle"),
					FlexShrinkZero: legacy.Get("flexShrink") == 0.0,
					MinSizeZero:    legacy.Get("minSize") == 0.0,
					AlignContent:   legacy.Str("alignContent"),
					SVGSize:        legacy.Str("svgSize"),
				}
			}
			node := newLayoutNode(LayoutStyle{})
			style, inheritableStyle := compute(env, node, c.Str("type"), inherited,
				styleTestObject(c, "style", nil), styleTestObject(c, "props", nil), opts)
			style = style.Clone()
			for _, base := range []*Obj{inherited, styleTestDefaults} {
				for _, e := range base.entries {
					if styleTestString(style.Get(e.key)) == styleTestString(e.val) {
						style.Delete(e.key)
					}
				}
			}
			result := obj("style", style, "layout", styleTestLayout(&node.style))
			if want, _ := c.Get("result").(*Obj); want.Has("inheritable") {
				var keys []string
				for _, e := range inheritableStyle.entries {
					if e.val != nil {
						keys = append(keys, e.key)
					}
				}
				result.Set("inheritable", strings.Join(keys, " "))
			}
			result.Set("errs", errs)
			return result
		})
	}
}

func TestGetStyleError(t *testing.T) {
	for _, c := range styleTestCases(t, "style_error.json") {
		styleTestCompare(t, c, styleTestString(c.Get("style")), func() any {
			if err := getStyleError(&renderEnv{}, styleTestObject(c, "style", nil), true); err != nil {
				return err.Error()
			}
			return jsNull
		})
	}
}

// styleTestNoCrash fails for errors that aren't thrown on purpose.
func styleTestNoCrash(t *testing.T, f func()) {
	t.Helper()
	if err := tryCatch(f); err != nil && strings.Contains(err.Error(), "runtime error") {
		t.Fatal(err)
	}
}

func FuzzExpandStyle(f *testing.F) {
	for _, c := range styleTestCases(f, "expand.json") {
		if style := styleTestObject(c, "style", nil); style.Len() == 1 {
			if value, ok := style.entries[0].val.(string); ok {
				f.Add(style.entries[0].key, value)
			}
		}
	}
	f.Fuzz(func(t *testing.T, prop, value string) {
		for _, convert := range []bool{true, false} {
			styleTestNoCrash(t, func() {
				expandStyle(obj("--v", value, prop, value), styleTestInherited, func(err error) { throwErr(err) }, convert)
			})
		}
		styleTestNoCrash(t, func() {
			compute(&renderEnv{}, newLayoutNode(LayoutStyle{}), "svg", styleTestInherited, obj(prop, value),
				obj("viewBox", value, "width", value, "start", value), computeOptions{pointScaleFactor: 1, convertColors: true})
		})
	})
}

func FuzzTailwind(f *testing.F) {
	for _, c := range styleTestCases(f, "tailwind.json") {
		if classes, _ := c.Get("classes").([]any); len(classes) == 1 {
			f.Add(str(classes[0]))
		}
	}
	f.Fuzz(func(t *testing.T, classes string) {
		styleTestNoCrash(t, func() {
			style := getTw(ptr(1200.0), nil, nil, nil)(classes, nil)
			expandStyle(style, styleTestInherited, func(err error) {
				if strings.Contains(err.Error(), "runtime error") {
					t.Fatal(err)
				}
			}, true)
		})
	})
}

func FuzzStyleUtils(f *testing.F) {
	for _, s := range []string{"a\u00a0b c", "क्षत्रिय", "👩‍👩‍👧 🇩🇪", "var(--a, var(--b))", "calc(1px + 2em)", "\xff\u00a0"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		for _, parts := range [][]string{segmentWords(s, ""), segmentGraphemes(s), splitImages(s, containsEmoji)} {
			if strings.Join(parts, "") != s {
				t.Fatalf("%q: %q", s, parts)
			}
		}
		styleTestNoCrash(t, func() {
			resolveVariables(s, obj("--a", s, "--b", "var(--a) var(--a)"))
			lengthToNumber(s, 16, 100, nil, true)
			asSize(s, "minWidth", nil)
			parseTextFit(s)
		})
		styleTestNoCrash(t, func() { xmlString(s, obj(s, s), s) })
	})
}

func TestHostileStyles(t *testing.T) {
	// Nested variables that would grow exponentially.
	style := obj("--v0", "0123456789")
	for i := range 60 {
		name := "var(--v" + str(float64(i)) + ")"
		style.Set("--v"+str(float64(i+1)), name+" "+name)
	}
	style.Set("width", "var(--v60)")
	if err := tryCatch(func() { expandStyle(style, styleTestInherited, nil, true) }); err == nil {
		t.Error("nested variables aren't limited")
	}
	// A long chain.
	style = obj("--v0", "1px")
	for i := range 5000 {
		style.Set("--v"+str(float64(i+1)), "var(--v"+str(float64(i))+")")
	}
	style.Set("width", "var(--v5000)")
	if err := tryCatch(func() { expandStyle(style, styleTestInherited, nil, true) }); err == nil {
		t.Error("chains of variables aren't limited")
	}
	// A long value that is only used once is fine.
	long := "url(data:" + strings.Repeat("a", 300_000) + ")"
	style = expandStyle(obj("--image", long, "backgroundImage", "var(--image)"), styleTestInherited, nil, true)
	if layers, _ := style.Get("backgroundImage").([]*background); len(layers) != 1 || layers[0].image != long {
		t.Error("long values of variables aren't allowed")
	}
	// Replacing `currentColor` by a long color.
	style = obj("color", strings.Repeat("a", 60_000), "border", strings.Repeat("currentColor ", 5000))
	if err := tryCatch(func() { expandStyle(style, styleTestInherited, nil, true) }); err == nil {
		t.Error("currentColor isn't limited")
	}
	for _, value := range []string{
		strings.Repeat("(", 100_000), strings.Repeat("a ", 50_000), strings.Repeat("a\u00a0", 50_000),
		strings.Repeat("var(--a,", 10_000), strings.Repeat("anchor(a,", 10_000), strings.Repeat("a-", 50_000),
		strings.Repeat("red,", 25_000), strings.Repeat("rgb(1 2 3 / .5) ", 6_000),
	} {
		for _, prop := range []string{"width", "color", "font", "background", "border", "textShadow", "counterReset", "transform"} {
			styleTestNoCrash(t, func() { expandStyle(obj(prop, value), styleTestInherited, func(error) {}, false) })
		}
		segmentWords(value, "")
		segmentGraphemes(value)
		getTw(nil, nil, nil, nil)("bg-"+value, nil)
	}
}
