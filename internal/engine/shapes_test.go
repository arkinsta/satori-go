// SPDX-License-Identifier: MPL-2.0

package engine

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/arkinsta/satori-go/internal/slow"
)

// The expected results in testdata/shapes_*.json are those of the original
// TypeScript modules.

type shapesCase struct {
	F string
	A []any
	R *string
	E *string
}

var shapesTestStyle = obj("fontSize", 16.0, "_viewportWidth", 1200.0, "_viewportHeight", 630.0, "lineHeight", 1.5)

func shapesTestLength(value string) *float64 {
	return lengthToNumber(value, 16, 0, shapesTestStyle, false)
}

// shapesCanon writes a value like the script that made the test data.
func shapesCanon(v any) string {
	list := func(n int, item func(i int) any) string {
		parts := make([]string, n)
		for i := range parts {
			parts[i] = shapesCanon(item(i))
		}
		return "[" + strings.Join(parts, ",") + "]"
	}
	switch v := v.(type) {
	case nil:
		return "null"
	case string:
		return gridQuote(v)
	case *float64:
		if v == nil {
			return "null"
		}
		return numStr(*v)
	case int:
		return strconv.Itoa(v)
	case *calcLength:
		return "{calc:" + numStr(v.calc(200)) + "}"
	case *fitContent:
		return shapesCanon(obj("fitContent", v.limit))
	case gridTrackSize:
		return shapesCanon(obj("min", v.min, "max", v.max))
	case *gridRepeat:
		return shapesCanon(obj("count", v.count, "tracks", v.tracks, "lineNames", v.lineNames))
	case *gridTrackList:
		if v == nil {
			return "null"
		}
		return shapesCanon(obj("tracks", v.tracks, "lineNames", v.lineNames))
	case *Obj:
		if v == nil {
			return "null"
		}
		var parts []string
		for _, e := range v.entries {
			if e.val != nil {
				parts = append(parts, e.key+":"+shapesCanon(e.val))
			}
		}
		return "{" + strings.Join(parts, ",") + "}"
	case []any:
		return list(len(v), func(i int) any { return v[i] })
	case []gridTrackSize:
		return list(len(v), func(i int) any { return v[i] })
	case [][]string:
		return list(len(v), func(i int) any { return v[i] })
	case []string:
		return list(len(v), func(i int) any { return v[i] })
	case [][3]float64:
		return list(len(v), func(i int) any { return []any{v[i][0], v[i][1], v[i][2]} })
	case [][]point:
		return list(len(v), func(i int) any { return v[i] })
	case []point:
		return list(len(v), func(i int) any { return []any{v[i][0], v[i][1]} })
	}
	return str(v)
}

func shapesFilterObj(f *cssFilter) *Obj {
	o := obj("type", f.typ)
	optional := func(s string) any { return orUndef(s) }
	switch f.typ {
	case "blur":
		o.Assign(obj("value", f.value, "y", shapesAny(f.y)))
	case "drop-shadow":
		o.Assign(obj("offsetX", f.offsetX, "offsetY", f.offsetY, "blurRadius", f.blurRadius, "color", f.color))
	case "url":
		o.Set("id", f.id)
	case "noise":
		o.Assign(obj("amount", f.amount, "size", f.size, "seed", f.seed))
	case "motion-blur":
		o.Assign(obj("length", f.length, "angle", f.angle))
	case "gradient-map":
		o.Set("colors", f.colors)
	case "halftone":
		o.Assign(obj("cell", f.cell, "angle", f.angle, "color", f.color, "shape", f.shape))
	case "chromatic-aberration":
		o.Assign(obj("spread", f.spread, "angle", f.angle))
	case "erode", "dilate":
		o.Set("radius", f.radius)
	case "posterize":
		o.Set("levels", f.levels)
	case "threshold":
		o.Set("level", f.level)
	case "misregister":
		o.Assign(obj("offset", f.offset, "angle", f.angle, "color", f.color))
	case "roughen":
		o.Assign(obj("amount", f.amount, "scale", f.scale, "seed", f.seed))
	case "pixelate":
		o.Assign(obj("size", f.size, "height", f.height))
	case "dither":
		o.Assign(obj("cell", f.cell, "color", f.color, "levels", shapesAny(f.levels)))
	case "ascii":
		o.Assign(obj("cell", f.cell, "ramp", f.ramp, "color", f.color, "colored", f.colored))
	case "vignette":
		o.Assign(obj("amount", f.amount, "color", f.color))
	case "glitch":
		o.Assign(obj("amount", f.amount, "band", f.band, "seed", f.seed))
	case "progressive-blur":
		o.Assign(obj("radius", f.radius, "angle", f.angle))
	case "palette":
		o.Assign(obj("colors", f.colors, "dither", f.dither))
	case "scanlines":
		o.Assign(obj("period", f.period, "strength", f.strength))
	case "glow":
		o.Assign(obj("radius", f.radius, "amount", f.amount, "color", optional(f.color)))
	case "lens":
		o.Assign(obj("depth", f.depth, "edge", shapesAny(f.edge)))
	default:
		o.Set("value", f.value)
	}
	return o
}

func shapesWarpObj(f warpFunction) *Obj {
	switch f.typ {
	case "bulge":
		return obj("type", f.typ, "amount", f.amount)
	case "wave":
		return obj("type", f.typ, "amplitude", f.amplitude, "wavelength", f.wavelength, "phase", f.phase)
	case "perspective":
		return obj("type", f.typ, "x", f.x, "y", f.y)
	}
	return obj("type", f.typ, "angle", f.angle)
}

// shapesTestFont has three simple glyphs.
type shapesTestFont struct{}

func (shapesTestFont) measure(s string, style measureStyle) float64 {
	if s == " " {
		return 0.3 * style.fontSize
	}
	return 0.6 * style.fontSize
}

var shapesTestNumber = regexp.MustCompile(`-?[\d.]+`)

func (shapesTestFont) getSVG(s string, style glyphStyle, _ *skipInkBand) glyphPaths {
	path := "M0.1 -0.3C0.1 -0.6 0.7 -0.6 0.7 -0.3C0.7 0 0.1 0 0.1 -0.3Z"
	switch s {
	case ".":
		path = "M0.4 -0.1L0.6 -0.1L0.6 0L0.4 0Z"
	case "#":
		path = "M0.1 -0.7Q0.5 -0.9 0.9 -0.7L0.9 0.1L0.1 0.1ZM0.3 -0.5L0.3 -0.2L0.7 -0.2L0.7 -0.5Z"
	}
	i := 0
	return glyphPaths{path: shapesTestNumber.ReplaceAllStringFunc(path, func(n string) string {
		offset := style.left
		if i%2 == 1 {
			offset = style.top
		}
		i++
		return numStr(jsRound((float64(parseFloat(n)*style.fontSize)+offset)*1000) / 1000)
	})}
}

func shapesRun(c shapesCase) any {
	arg := func(i int) any {
		if i < len(c.A) {
			return c.A[i]
		}
		return nil
	}
	text := func(i int) string { s, _ := arg(i).(string); return s }
	num := func(i int) float64 { n, _ := arg(i).(float64); return n }
	field := func(v any, key string) float64 {
		m, _ := v.(map[string]any)
		n, _ := m[key].(float64)
		return n
	}
	area := func(v any) filterArea {
		return filterArea{field(v, "x"), field(v, "y"), field(v, "width"), field(v, "height")}
	}
	filters := func(v any, property string) []*cssFilter {
		return parseBackdropFilter(v, shapesTestStyle, "red", property)
	}
	b := box{10, 20, 300, 170}
	switch c.F {
	case "parseGridTrackList":
		return parseGridTrackList(arg(0), shapesTestLength, "gridTemplateRows")
	case "parseGridAutoTracks":
		return parseGridAutoTracks(arg(0), shapesTestLength, "gridAutoRows")
	case "parseGridAutoFlow":
		return parseGridAutoFlow(arg(0))
	case "parseGridLine":
		line := parseGridLine(arg(0), "gridRowStart")
		if line == nil {
			return nil
		}
		return obj(ternary(line.span, "span", "line"), line.number, "name", orUndef(line.name))
	case "expandGridPlacement":
		return expandGridPlacement(text(0), arg(1))
	case "parseGridTemplateAreas":
		areas := parseGridTemplateAreas(arg(0))
		if areas == nil {
			return nil
		}
		var list []any
		for _, a := range areas.areas {
			list = append(list, obj("name", a.name, "rowStart", a.rowStart, "rowEnd", a.rowEnd, "columnStart", a.columnStart, "columnEnd", a.columnEnd))
		}
		return obj("rowCount", areas.rowCount, "columnCount", areas.columnCount, "areas", list)
	case "expandGridTemplate":
		return expandGridTemplate(text(0), "")
	case "expandGrid":
		return expandGrid(text(0))
	case "getPathDataLength":
		return getPathDataLength(text(0))
	case "getShapeLength":
		attrs := obj()
		m, _ := arg(1).(map[string]any)
		for key, value := range m {
			attrs.Set(key, value)
		}
		return getShapeLength(text(0), attrs)
	case "parseCornerShapeValue":
		return parseCornerShapeValue(text(0))
	case "splitCornerShapeValues":
		return splitCornerShapeValues(text(0), int(num(1)))
	case "svgTransformToCSS":
		return orUndef(svgTransformToCSS(text(0)))
	case "shape":
		parser := createShapeParser(300, 170, obj("cornerTopLeftShape", "bevel", "fontSize", 16.0), shapesTestStyle)
		return map[string]func(string) *Obj{
			"parseCircle": parser.parseCircle, "parseEllipse": parser.parseEllipse, "parsePath": parser.parsePath,
			"parsePolygon": parser.parsePolygon, "parseInset": parser.parseInset, "parseShape": parser.parseShape,
		}[text(0)](text(1))
	case "parseBackdropFilter":
		var list []any
		for _, f := range filters(arg(0), text(1)) {
			list = append(list, shapesFilterObj(f))
		}
		return list
	case "buildFilter":
		var placement *filterPlacement
		if arg(2) != nil {
			placement = &filterPlacement{area(arg(2)), area(arg(3))}
		}
		clip, _ := arg(1).(bool)
		list := []any{}
		for _, f := range filters(arg(0), "filter") {
			if f.typ == "ascii" {
				width, height := asciiCell(f.cell)
				f.glyphs = asciiBuildGlyphs(f.ramp, width, height, shapesTestFont{})
			}
			list = append(list, buildFilterPrimitive(f, "In", "r-1", clip, placement))
		}
		return list
	case "backdropFilter":
		m, _ := arg(1).(map[string]any)
		s := func(key string) string { s, _ := m[key].(string); return s }
		defs, shape := backdropFilter(backdropFilterArgs{
			id: s("id"), left: field(m, "left"), top: field(m, "top"), width: field(m, "width"), height: field(m, "height"),
			path: s("path"), typ: s("type"), matrix: s("matrix"), currentClipPath: s("currentClipPath"), mask: s("mask"),
			filters: filters(arg(0), ""),
		})
		return []any{defs, shape}
	case "transformedBox":
		r := transformedBox(area(arg(0)), text(1))
		return obj("x", r.x, "y", r.y, "width", r.width, "height", r.height, "a", r.a, "b", r.b, "c", r.c, "d", r.d)
	case "extent":
		return []any{getFilterExtent(filters(arg(0), "filter"))}
	case "ascii":
		glyphs := asciiBuildGlyphs(text(0), num(1), num(2), shapesTestFont{})
		result := obj()
		for _, r := range text(0) {
			result.Set(string(r), obj("path", glyphs[string(r)].path, "ink", glyphs[string(r)].ink))
		}
		return result
	case "isOutside":
		m, _ := arg(0).(map[string]any)
		unbounded, _ := m["unbounded"].(bool)
		return isOutside(&paintBounds{field(m, "width"), field(m, "height"), unbounded}, num(1), num(2), num(3), num(4), num(5))
	case "resolveBackdrops":
		var image *paintBounds
		if v := arg(1); v != nil {
			image = &paintBounds{width: field(v, "width"), height: field(v, "height")}
		}
		return resolveBackdrops(text(0), image)
	case "parsePath":
		return serializePath(parsePathData(text(0)))
	case "flatten":
		return flattenPath(parsePathData(text(0)), num(1))
	case "subdivide":
		return serializePath(subdivide(parsePathData(text(0)), num(1), int(num(2))))
	case "parseLongShadow":
		var list []any
		for _, s := range parseLongShadow(text(0), 16, shapesTestStyle, "red") {
			list = append(list, obj("length", s.length, "angle", s.angle, "color", s.color, "fade", s.fade))
		}
		return list
	case "buildLongShadows":
		return buildLongShadows(text(0), parseLongShadow(text(1), 16, shapesTestStyle, "red"), "id")
	case "parseTextPathShape":
		d := parseTextPathShape(text(0), b, 16, shapesTestStyle, map[string]string{"a": text(1)})
		if d == "" && c.R != nil && *c.R == "null" {
			return nil
		}
		return d
	case "setOnPath":
		m, _ := arg(1).(map[string]any)
		s := func(key string) string { s, _ := m[key].(string); return s }
		o := textPathOptions{
			curve: s("curve"), start: s("start"), side: s("side"), corners: s("corners"), words: s("words"),
			offset: field(m, "offset"), anchorX: field(m, "anchorX"), fontSize: field(m, "fontSize"), style: shapesTestStyle,
		}
		list, _ := m["baselines"].([]any)
		for _, v := range list {
			o.baselines = append(o.baselines, v.(float64))
		}
		return setOnPath(text(0), o)
	case "parseWarp":
		var list []any
		for _, f := range parseWarp(text(0), 16, shapesTestStyle) {
			list = append(list, shapesWarpObj(f))
		}
		return list
	case "warpSVG":
		var m matrix2d
		list, _ := arg(2).([]any)
		for i, v := range list {
			m[i], _ = v.(float64)
		}
		return warpSVG(text(0), parseWarp(text(1), 16, shapesTestStyle), b, m)
	}
	panic("unknown function " + c.F)
}

var shapesResultNumber = regexp.MustCompile(`-?\d+(?:\.\d+)?(?:e[-+]?\d+)?`)

// shapesClose reports whether texts only differ in the last digits of numbers.
func shapesClose(a, b string) bool {
	if shapesResultNumber.ReplaceAllString(a, "0") != shapesResultNumber.ReplaceAllString(b, "0") {
		return false
	}
	as, bs := shapesResultNumber.FindAllString(a, -1), shapesResultNumber.FindAllString(b, -1)
	for i := range as {
		x, y := parseFloat(as[i]), parseFloat(bs[i])
		if math.Abs(x-y) > 1e-9*max(1, math.Abs(x)) {
			return false
		}
	}
	return true
}

func shapesDiff(a, b string) string {
	i := 0
	for i < len(a) && i < len(b) && a[i] == b[i] {
		i++
	}
	cut := func(s string) string { return s[max(0, i-60):min(len(s), i+100)] }
	return "\n got ..." + cut(a) + "\nwant ..." + cut(b)
}

func TestShapesLikeUpstream(t *testing.T) {
	files, _ := filepath.Glob("testdata/shapes_*.json")
	if len(files) == 0 {
		t.Fatal("no test data")
	}
	for _, file := range files {
		t.Run(strings.TrimSuffix(filepath.Base(file), ".json"), func(t *testing.T) {
			data, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			var cases []shapesCase
			if err := json.Unmarshal(data, &cases); err != nil {
				t.Fatal(err)
			}
			inexact := 0
			for _, c := range cases {
				var got string
				err := tryCatch(func() { got = shapesCanon(shapesRun(c)) })
				name := c.F + "(" + shapesCanon(c.A[0])
				if len(name) > 200 {
					name = name[:200] + "..."
				}
				switch {
				case err != nil && strings.Contains(err.Error(), "unported"):
					t.Skip("needs functions that aren't ported yet")
				case c.E != nil && err == nil:
					t.Errorf("%s): got %.200s, want error %q", name, got, *c.E)
				case c.E != nil:
					if _, ok := err.(*jsError); !ok || err.Error() != *c.E {
						t.Errorf("%s): got error %q, want %q", name, err, *c.E)
					}
				case err != nil:
					t.Errorf("%s): got error %q, want %.200s", name, err, *c.R)
				case got == *c.R:
				case shapesClose(got, *c.R):
					inexact++
					t.Logf("%s): inexact %s", name, shapesDiff(got, *c.R))
				default:
					t.Errorf("%s): %s", name, shapesDiff(got, *c.R))
				}
			}
			t.Logf("%d cases, %d with other last digits", len(cases), inexact)
		})
	}
}

// Tests of what isn't in the test data.

func shapesWinding(d string, p point) int {
	total := 0
	for _, polygon := range flattenPath(parsePathData(d), 0.1) {
		for i, a := range polygon {
			b := polygon[(i+1)%len(polygon)]
			cross := (b[0]-a[0])*(p[1]-a[1]) - (p[0]-a[0])*(b[1]-a[1])
			if a[1] <= p[1] && b[1] > p[1] && cross > 0 {
				total++
			} else if a[1] > p[1] && b[1] <= p[1] && cross < 0 {
				total--
			}
		}
	}
	return total
}

func TestLongShadowKeepsHoles(t *testing.T) {
	for _, outline := range []string{
		"M0 0L100 0L100 100L0 100Z M20 20L20 80L80 80L80 20Z",
		"M0 0L0 100L100 100L100 0Z M20 20L80 20L80 80L20 80Z",
	} {
		var svg string
		shapesFuzz(t, func() { svg = buildLongShadows(outline, []longShadow{{length: 12, angle: 90, color: "red"}}, "t") })
		_, d, _ := strings.Cut(svg, ` d="`)
		d, _, _ = strings.Cut(d, `"`)
		for _, c := range []struct {
			p      point
			filled bool
		}{
			{point{50, 50}, false}, {point{50, 25}, true}, {point{10, 50}, true},
			{point{50, 108}, true}, {point{50, 115}, false}, {point{-5, 50}, false},
		} {
			if got := shapesWinding(d, c.p) != 0; got != c.filled {
				t.Errorf("%v: filled = %v", c.p, got)
			}
		}
	}
}

// Values of attributes that look like attributes of their own aren't mistaken
// for them.
func TestResolveBackdropsWithDataURIs(t *testing.T) {
	const marker = `<g data-satori-backdrop="0 0 9 9" filter="url(#f)"/>`
	const resolved = `<g data-satori-backdrop-region="0 0 9 9" filter="url(#f)">`
	for _, c := range [][2]string{
		{
			`<image href="data:image/svg+xml,%3Csvg id=" width="5"/>` + marker,
			`<image id="satori_bd-0" href="data:image/svg+xml,%3Csvg id=" width="5"/>` + resolved + `<use href="#satori_bd-0"/></g>`,
		},
		{
			`<rect/><g data-uri="data:, opacity=" x="mix-blend-mode"><image href="data:,</g><g>'/>"/>` + marker + `</g>`,
			`<rect id="satori_bd-0"/><g data-uri="data:, opacity=" x="mix-blend-mode"><image id="satori_bd-1" href="data:,</g><g>'/>"/>` +
				resolved + `<use href="#satori_bd-0"/><use href="#satori_bd-1"/></g></g>`,
		},
	} {
		if got := resolveBackdrops(c[0], nil); got != c[1] {
			t.Errorf("%s: %s", c[0], shapesDiff(got, c[1]))
		}
	}
}

// These take minutes if the time isn't linear.
func TestShapesLinearTime(t *testing.T) {
	marker := `<g data-satori-backdrop="0 0 9 9" filter="url(#f)"/>`
	uri := `<image href="data:image/png;base64,` + strings.Repeat("iVBORw0KGgo", 1<<19) + `"/>`
	warp := []warpFunction{{typ: "bulge", amount: 0.1}}
	resolve := func(svg string) func() {
		return func() { resolveBackdrops(marker+svg, &paintBounds{width: 5, height: 5}) }
	}
	bend := func(svg string) func() {
		return func() { warpSVG(svg, warp, box{0, 0, 10, 10}, warpIdentity) }
	}
	for name, f := range map[string]func(){
		"backdrops":            resolve(strings.Repeat(`<rect x="1"/>`+marker, 100000)),
		"culled backdrops":     resolve(strings.Repeat(`<g data-satori-backdrop="20 0 29 9"/>`, 200000)),
		"backdrops and image":  resolve(strings.Repeat(uri+marker, 3)),
		"unclosed tags":        resolve(strings.Repeat("<a ", 500000)),
		"unclosed quotes":      resolve(strings.Repeat(`<a b='"`, 300000)),
		"nested groups":        resolve(strings.Repeat("<g>", 300000) + marker),
		"warp":                 bend(strings.Repeat(`<g><rect x="1" width="9" height="9"/></g>`, 30000)),
		"warp and image":       bend(uri + uri),
		"warp unclosed tags":   bend(strings.Repeat("<a ", 500000)),
		"warp unclosed quotes": bend(strings.Repeat(`<a b="`, 300001)),
		"warp nested groups":   bend(strings.Repeat("<g>", 9000) + strings.Repeat("</g>", 9000)),
		"contours":             func() { parsePathData(strings.Repeat("--..", 1<<20)) },
		"overlapping contours": func() {
			buildLongShadows(strings.Repeat("M0 0L9 0L9 9Z", 50000), []longShadow{{length: 5, color: "red"}}, "a")
		},
		"corners": func() {
			curve := "M0 0" + strings.Repeat("l1 0 0 1", 30000)
			setOnPath(strings.Repeat("M0 0h5v5zm20 0h5v5z", 500), textPathOptions{curve: curve, corners: "avoid", baselines: []float64{0}, fontSize: 1000, style: obj()})
		},
	} {
		start := time.Now()
		if err := tryCatch(f); err != nil {
			if strings.Contains(err.Error(), "unported") {
				t.Skip("needs functions that aren't ported yet")
			}
			t.Errorf("%s: %v", name, err)
		}
		if took := time.Since(start); took > 5*time.Second*slow.Factor {
			t.Errorf("%s took %v", name, took)
		} else {
			t.Logf("%s took %v", name, took)
		}
	}
}

// shapesFuzz runs functions that may only fail with errors of their own.
func shapesFuzz(t testing.TB, functions ...func()) {
	t.Helper()
	for _, f := range functions {
		switch err := tryCatch(f).(type) {
		case nil, *jsError:
		default:
			if strings.Contains(err.Error(), "unported") {
				t.Skip()
			}
			t.Fatal(err)
		}
	}
}

func shapesSeeds(f *testing.F, functions string) {
	files, _ := filepath.Glob("testdata/shapes_*.json")
	for _, file := range files {
		data, _ := os.ReadFile(file)
		var cases []shapesCase
		_ = json.Unmarshal(data, &cases)
		for _, c := range cases {
			if !strings.Contains(functions, c.F) {
				continue
			}
			for _, a := range c.A {
				if s, ok := a.(string); ok && len(s) < 2000 {
					f.Add(s)
				}
			}
		}
	}
}

func FuzzGrid(f *testing.F) {
	shapesSeeds(f, "parseGridTrackList parseGridLine expandGridPlacement parseGridTemplateAreas expandGrid parseGridAutoFlow")
	f.Fuzz(func(t *testing.T, s string) {
		shapesFuzz(t,
			func() { parseGridTrackList(s, shapesTestLength, "a") },
			func() { parseGridAutoTracks(s, shapesTestLength, "a") },
			func() { parseGridLine(s, "a") },
			func() { parseGridAutoFlow(s) },
			func() { expandGridPlacement("gridArea", s) },
			func() { parseGridTemplateAreas(s) },
			func() { expandGrid(s) },
		)
	})
}

func FuzzShapePaths(f *testing.F) {
	shapesSeeds(f, "getPathDataLength svgTransformToCSS splitCornerShapeValues shape")
	f.Fuzz(func(t *testing.T, s string) {
		parser := createShapeParser(300, 170, obj(), shapesTestStyle)
		shapesFuzz(t,
			func() { getPathDataLength(s) },
			func() { getShapeLength("polygon", obj("points", s)) },
			func() { splitCornerShapeValues(s, 4) },
			func() { svgTransformToCSS(s) },
			func() { parser.parseCircle(s) },
			func() { parser.parseEllipse(s) },
			func() { parser.parsePath(s) },
			func() { parser.parsePolygon(s) },
			func() { parser.parseInset(s) },
			func() { parser.parseShape(s) },
			func() { asciiInk(asciiPolygons(s), 5, 5) },
		)
	})
}

func FuzzFilters(f *testing.F) {
	shapesSeeds(f, "parseBackdropFilter")
	f.Fuzz(func(t *testing.T, s string) {
		shapesFuzz(t, func() {
			filters := parseBackdropFilter(s, shapesTestStyle, "red", "filter")
			if len(filters) > 5 {
				return
			}
			placement := &filterPlacement{region: filterArea{0, 0, 10, 10}, box: filterArea{1, 1, 8, 8}}
			for _, filter := range filters {
				buildFilterPrimitive(filter, "a", "b", true, placement)
			}
			getExpansion(filters)
		})
	})
}

func FuzzGeometry(f *testing.F) {
	shapesSeeds(f, "parsePath buildLongShadows parseTextPathShape setOnPath parseWarp")
	f.Fuzz(func(t *testing.T, s string) {
		b := box{0, 0, 50, 50}
		glyphs := "M0 0L5 0L5 5ZM10 0L15 0L15 5Z"
		shapesFuzz(t,
			func() { subdivide(parsePathData(s), 1, 1000) },
			func() { buildLongShadows(s, []longShadow{{length: 5, angle: 30, color: "red", fade: true}}, "a") },
			func() { buildLongShadows(glyphs, parseLongShadow(s, 16, shapesTestStyle, "red"), "a") },
			func() { parseTextPathShape(s, b, 16, shapesTestStyle, map[string]string{"a": glyphs}) },
			func() {
				setOnPath(glyphs, textPathOptions{curve: s, start: "10%", corners: "avoid", baselines: []float64{0, 5}, fontSize: 5, style: shapesTestStyle})
			},
			func() { warpSVG(`<path d="M0 0L9 9"/>`, parseWarp(s, 16, shapesTestStyle), b, warpIdentity) },
		)
	})
}

func FuzzSVG(f *testing.F) {
	shapesSeeds(f, "warpSVG resolveBackdrops")
	f.Fuzz(func(t *testing.T, s string) {
		shapesFuzz(t,
			func() { resolveBackdrops(s, &paintBounds{width: 50, height: 50}) },
			func() { warpSVG(s, []warpFunction{{typ: "arc", angle: 30}}, box{0, 0, 50, 50}, warpIdentity) },
		)
	})
}
