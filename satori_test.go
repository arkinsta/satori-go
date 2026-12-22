// SPDX-License-Identifier: MPL-2.0

package satori_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/arkinsta/satori-go"
	"github.com/arkinsta/satori-go/fonts/geist"
	"github.com/arkinsta/satori-go/internal/slow"
)

var update = flag.Bool("update", false, "rewrite the golden images")

func renderer(t testing.TB, change func(*satori.Config)) *satori.Renderer {
	t.Helper()
	c := satori.Config{Fonts: geist.Fonts(), Limits: satori.Limits{Timeout: 15 * time.Second * slow.Factor}}
	if change != nil {
		change(&c)
	}
	r, err := satori.New(c)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func box(style string, children ...any) *satori.Node {
	return satori.El("div", satori.Props{"style": satori.CSS(style)}, children...)
}

func svg(t testing.TB, r *satori.Renderer, e satori.Element, o satori.Options) *satori.Result {
	t.Helper()
	if o.Width == 0 && o.Height == 0 {
		o.Width, o.Height = 200, 100
	}
	result, err := r.SVG(context.Background(), e, o)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

// example parses a file of examples.
func example(t testing.TB, r *satori.Renderer, name string) satori.Element {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("examples", name))
	if err != nil {
		t.Fatal(err)
	}
	var e satori.Element
	if filepath.Ext(name) == ".json" {
		e, err = r.ParseJSON(data)
	} else {
		e, err = r.ParseHTML(string(data), satori.HTMLOptions{})
	}
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// TestGolden compares the examples with their images. After an intended change,
// run `go test -run Golden -update .` and look at them.
func TestGolden(t *testing.T) {
	r := renderer(t, nil)
	for _, name := range []string{"og-card.json", "pricing.json", "tailwind.json", "article.html"} {
		t.Run(name, func(t *testing.T) {
			got, result, err := r.Image(context.Background(), example(t, r, name), satori.Options{Width: 1200, Height: 630})
			if err != nil {
				t.Fatal(err)
			}
			for _, w := range result.Warnings {
				t.Errorf("warning: %+v", w)
			}
			file := filepath.Join("examples", "output", strings.TrimSuffix(name, filepath.Ext(name))+".png")
			if *update {
				var b bytes.Buffer
				if err := png.Encode(&b, got); err != nil {
					t.Fatal(err)
				}
				if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(file, b.Bytes(), 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}
			f, err := os.Open(file)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			want, err := png.Decode(f)
			if err != nil {
				t.Fatal(err)
			}
			if d := differentPixels(got, want); d > 0 {
				t.Errorf("%d pixels differ from %s", d, file)
			}
		})
	}
}

func differentPixels(a, b image.Image) int {
	if a.Bounds() != b.Bounds() {
		return math.MaxInt
	}
	count := 0
	for y := a.Bounds().Min.Y; y < a.Bounds().Max.Y; y++ {
		for x := a.Bounds().Min.X; x < a.Bounds().Max.X; x++ {
			p, q := color.NRGBAModel.Convert(a.At(x, y)).(color.NRGBA), color.NRGBAModel.Convert(b.At(x, y)).(color.NRGBA)
			for _, d := range []int{int(p.R) - int(q.R), int(p.G) - int(q.G), int(p.B) - int(q.B), int(p.A) - int(q.A)} {
				if d > 2 || d < -2 {
					count++
					break
				}
			}
		}
	}
	return count
}

func TestPNG(t *testing.T) {
	r := renderer(t, nil)
	red := box("background: red; width: 100%; height: 100%")
	data, err := r.PNG(context.Background(), red, satori.Options{Width: 30, Height: 20, Scale: 2})
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if img.Bounds() != image.Rect(0, 0, 60, 40) {
		t.Errorf("bounds: %v", img.Bounds())
	}
	if c := color.NRGBAModel.Convert(img.At(30, 20)); c != (color.NRGBA{255, 0, 0, 255}) {
		t.Errorf("color: %v", c)
	}
	// Without a size, it's the one of the content.
	got, _, err := r.Image(context.Background(), box("width: 40px; height: 25px; background: blue"), satori.Options{Width: 40})
	if err != nil || got.Bounds() != image.Rect(0, 0, 40, 25) {
		t.Errorf("content height: %v, %v", got.Bounds(), err)
	}
}

func TestInputsAgree(t *testing.T) {
	r := renderer(t, nil)
	built := svg(t, r, satori.El("div", satori.Props{"style": satori.Style{"color": "red", "font-size": 20, "marginTop": 4, "margin": 10}}, "Hi ", 5), satori.Options{})
	fromJSON, err := r.ParseJSON([]byte(`{"type":"div","props":{"style":{"color":"red","fontSize":20,"margin":10,"marginTop":4},"children":["Hi ",5]}}`))
	if err != nil {
		t.Fatal(err)
	}
	fromHTML, err := r.ParseHTML(`<div style="color:red;font-size:20px;margin:10px;margin-top:4px">Hi 5</div>`, satori.HTMLOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if got := svg(t, r, fromJSON, satori.Options{}); got.SVG != built.SVG {
		t.Errorf("JSON:\n%s\n%s", got.SVG, built.SVG)
	}
	a, _, err := r.Image(context.Background(), fromHTML, satori.Options{Width: 200, Height: 100})
	if err != nil {
		t.Fatal(err)
	}
	b, _, _ := r.Image(context.Background(), fromJSON, satori.Options{Width: 200, Height: 100})
	if d := differentPixels(a, b); d > 0 {
		t.Errorf("HTML: %d different pixels", d)
	}
}

func TestDeterministicAndConcurrent(t *testing.T) {
	r := renderer(t, nil)
	card := example(t, r, "og-card.json")
	want := svg(t, r, card, satori.Options{Width: 1200, Height: 630}).SVG
	var wg sync.WaitGroup
	for i := range 24 {
		wg.Go(func() {
			if i%3 == 0 {
				svg(t, r, box("color: red", "other"), satori.Options{})
			}
			if got := svg(t, r, card, satori.Options{Width: 1200, Height: 630}).SVG; got != want {
				t.Error("the output differs")
			}
		})
	}
	wg.Wait()
	if got := svg(t, renderer(t, nil), card, satori.Options{Width: 1200, Height: 630}).SVG; got != want {
		t.Error("the output of another renderer differs")
	}
}

func TestErrors(t *testing.T) {
	r := renderer(t, func(c *satori.Config) { c.Strict = true })
	cyclic := satori.El("div", nil)
	cyclic.Children = []any{cyclic, cyclic}
	deep := satori.El("div", nil)
	for range 300 {
		deep = satori.El("div", nil, deep)
	}
	many := satori.El("div", nil)
	for range 6000 {
		many.Children = append(many.Children, satori.El("br", nil))
	}
	node, limit := func(path string) func(error) bool {
		return func(err error) bool {
			var e *satori.NodeError
			return errors.As(err, &e) && e.Path == path
		}
	}, func(name string) func(error) bool {
		return func(err error) bool {
			var e *satori.LimitError
			return errors.As(err, &e) && e.Limit == name
		}
	}
	for name, c := range map[string]struct {
		element satori.Element
		options satori.Options
		ok      func(error) bool
	}{
		"nil":           {nil, satori.Options{}, func(err error) bool { return err != nil }},
		"value":         {satori.El("div", nil, satori.El("p", nil), satori.El("p", nil, make(chan int))), satori.Options{}, node("div > p[1]")},
		"prop":          {satori.El("div", satori.Props{"id": func() {}}), satori.Options{}, node("div")},
		"style":         {satori.El("div", satori.Props{"style": satori.Style{"color": struct{}{}}}), satori.Options{}, node("div")},
		"invalid style": {satori.El("div", nil, box("position: nowhere")), satori.Options{}, node("div > div[0]")},
		"tag":           {satori.El("a b", nil), satori.Options{}, node("a b")},
		"cyclic":        {cyclic, satori.Options{}, func(err error) bool { var e *satori.LimitError; return errors.As(err, &e) }},
		"deep":          {deep, satori.Options{}, limit("MaxDepth")},
		"many":          {many, satori.Options{}, limit("MaxNodes")},
		"text":          {satori.El("p", nil, strings.Repeat("a", 100_001)), satori.Options{}, limit("MaxTextLength")},
		"dimension":     {satori.El("p", nil), satori.Options{Width: 1e6, Height: 1}, limit("MaxDimension")},
		"pixels":        {satori.El("p", nil), satori.Options{Width: 16000, Height: 16000}, limit("MaxPixels")},
		"nan":           {satori.El("p", nil), satori.Options{Width: math.NaN(), Height: 10}, func(err error) bool { return err != nil }},
		"scale":         {satori.El("p", nil), satori.Options{Width: 100, Height: 100, Scale: -1}, func(err error) bool { return err != nil }},
	} {
		t.Run(name, func(t *testing.T) {
			if c.options.Width == 0 {
				c.options.Width, c.options.Height = 100, 100
			}
			_, err := r.PNG(context.Background(), c.element, c.options)
			if !c.ok(err) {
				t.Errorf("error: %v", err)
			}
			var internal *satori.InternalError
			if errors.As(err, &internal) {
				t.Errorf("internal error: %+v", internal)
			}
		})
	}
	if _, err := satori.New(satori.Config{Fonts: []satori.Font{{Name: "x", Data: []byte("not a font")}}}); err == nil {
		t.Error("no error for an invalid font")
	}
	if _, err := r.ParseJSON([]byte(`{"type":"div"`)); err == nil {
		t.Error("no error for invalid JSON")
	}
	// Content that's larger than the limits when the size depends on it.
	if _, err := r.SVG(context.Background(), box("height: 900000px"), satori.Options{Width: 100}); !limit("MaxDimension")(err) {
		t.Errorf("content height: %v", err)
	}
	if _, err := r.PNG(context.Background(), box("height: 9000px"), satori.Options{Width: 100, Scale: 2}); !limit("MaxDimension")(err) {
		t.Errorf("scaled content height: %v", err)
	}
}

func TestCancellation(t *testing.T) {
	r := renderer(t, nil)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := r.PNG(ctx, box("color: red", "x"), satori.Options{Width: 10, Height: 10}); !errors.Is(err, context.Canceled) {
		t.Errorf("canceled: %v", err)
	}
	quick := renderer(t, func(c *satori.Config) { c.Limits.Timeout = 30 * time.Millisecond })
	parent := satori.El("div", satori.Props{"style": satori.CSS("display: flex; flex-wrap: wrap")})
	for range 2000 {
		parent.Children = append(parent.Children, box("display: flex; box-shadow: 0 0 5px red; padding: 1%", "some text here"))
	}
	start := time.Now()
	if _, err := quick.PNG(context.Background(), parent, satori.Options{Width: 1000, Height: 1000}); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("deadline: %v", err)
	}
	if d := time.Since(start); d > 2*time.Second*slow.Factor {
		t.Errorf("stopped after %v", d)
	}
	// The renderer still works.
	svg(t, r, box("color: red", "x"), satori.Options{})
}

func TestWarnings(t *testing.T) {
	r := renderer(t, nil)
	result := svg(t, r, satori.El("div", nil,
		box("font-szie: 20px; cursor: pointer; --x: 1"),
		box("color: notacolor; justify-content: centre"),
		box("font-family: Giest", "text"),
		box("", "漢")), satori.Options{})
	for _, want := range []struct{ code, path, property, suggestion string }{
		{"unsupported-property", "div > div[0]", "fontSzie", "font-size"},
		{"unknown-font", "div > div[2]", "fontFamily", "Geist"},
		{"missing-glyph", "", "", ""},
	} {
		found := false
		for _, w := range result.Warnings {
			found = found || w.Code == want.code && w.Path == want.path && w.Property == want.property && strings.Contains(w.Suggestion, want.suggestion)
		}
		if !found {
			t.Errorf("no warning like %+v", want)
		}
	}
	for _, w := range result.Warnings {
		t.Logf("%+v", w)
	}
	invalid := 0
	for _, w := range result.Warnings {
		if w.Path == "div > div[1]" {
			invalid++
		}
	}
	if invalid == 0 {
		t.Error("no warning about invalid values")
	}
	if len(result.Warnings) > 7 {
		t.Errorf("%d warnings", len(result.Warnings))
	}
}

// checkSVG fails if an SVG isn't well-formed, or has something active.
func checkSVG(t testing.TB, source string) {
	t.Helper()
	d := xml.NewDecoder(strings.NewReader(source))
	for {
		token, err := d.Token()
		if errors.Is(err, io.EOF) {
			return
		}
		if err != nil {
			t.Fatalf("not well-formed: %v\n%.2000s", err, source)
		}
		start, ok := token.(xml.StartElement)
		if !ok {
			if _, ok := token.(xml.Directive); ok {
				t.Fatalf("directive in %.2000s", source)
			}
			continue
		}
		switch strings.ToLower(start.Name.Local) {
		case "script", "foreignobject", "iframe", "object", "embed", "animate", "set", "handler", "listener":
			t.Fatalf("<%s> in %.2000s", start.Name.Local, source)
		}
		for _, a := range start.Attr {
			name, value := strings.ToLower(a.Name.Local), strings.ToLower(strings.TrimSpace(a.Value))
			if strings.HasPrefix(name, "on") {
				t.Fatalf("attribute %s in %.2000s", name, source)
			}
			if name == "href" && !strings.HasPrefix(value, "#") && !strings.HasPrefix(value, "data:image/") {
				t.Fatalf("%s=%q in %.2000s", name, value, source)
			}
			// A font-family can't load anything.
			if name != "xmlns" && name != "font-family" && a.Name.Space != "xmlns" && !strings.HasPrefix(value, "data:") && strings.Contains(strings.ReplaceAll(value, " ", ""), "url(") &&
				!strings.Contains(strings.NewReplacer(" ", "", `"`, "", "'", "").Replace(value), "url(#") {
				t.Fatalf("%s=%q in %.2000s", name, value, source)
			}
		}
	}
}

func TestInjection(t *testing.T) {
	r := renderer(t, nil)
	const evil = `"><script>alert(1)</script><g a="`
	inline := func(source string) string {
		return "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString([]byte(source))
	}
	cases := []satori.Element{
		satori.El("div", satori.Props{"id": evil, "className": evil, "lang": evil, "onclick": "alert(1)"}, evil),
		satori.El("img", satori.Props{"src": inline(`<svg xmlns="http://www.w3.org/2000/svg" width="9" height="9" onload="alert(1)"><script>alert(1)</script></svg>`), "width": 10, "height": 10}),
		satori.El("svg", satori.Props{"width": 10, "height": 10, "viewBox": evil, "onload": "alert(1)"},
			satori.El("script", nil, "alert(1)"),
			satori.El("foreignObject", nil, satori.El("body", satori.Props{"onload": "alert(1)"})),
			satori.El("a", satori.Props{"href": "javascript:alert(1)"}, satori.El("rect", satori.Props{"width": 5, "height": 5, "onClick": "x"})),
			satori.El("use", satori.Props{"href": "https://example.com/x.svg#a"}),
			satori.El("image", satori.Props{"xlinkHref": "file:///etc/passwd", "width": 5, "height": 5}),
			satori.El("style", nil, "@import url(https://example.com/x.css)"),
			satori.El("animate", satori.Props{"attributeName": "href", "to": "javascript:alert(1)"}),
			satori.El("rect", satori.Props{"fill": "url(https://example.com/#x)", "style": satori.Style{"fill": evil, "filter": "url(//example.com/x)"}}),
			satori.El("path", satori.Props{"d": evil, evil: "x", "x y": "z"})),
	}
	for _, property := range []string{
		"color", "background", "backgroundColor", "backgroundImage", "backgroundPosition", "backgroundSize", "backgroundRepeat",
		"border", "borderColor", "borderRadius", "boxShadow", "textShadow", "fontFamily", "fontSize", "transform", "transformOrigin",
		"clipPath", "maskImage", "mask", "filter", "opacity", "width", "WebkitTextStroke", "textDecoration", "textDecorationColor",
		"mixBlendMode", "outline", "letterSpacing", "lineHeight", "objectPosition", "fontWeight", "fontFeatureSettings",
	} {
		for _, value := range []string{evil, "url(" + evil + ")", `red" onload="alert(1)`, "circle(" + evil + ")", "linear-gradient(" + evil + ", red)", "url('javascript:alert(1)')", "url(file:///etc/passwd)"} {
			cases = append(cases, satori.El("div", satori.Props{"style": satori.Style{"width": 50, "height": 50, property: value}}, "text"))
		}
	}
	for _, c := range cases {
		for _, text := range []bool{false, true} {
			result, err := r.SVG(context.Background(), c, satori.Options{Width: 100, Height: 100, TextElements: text, KeepColors: text})
			if err != nil {
				var internal *satori.InternalError
				if errors.As(err, &internal) {
					t.Errorf("internal error: %v", err)
				}
				continue
			}
			checkSVG(t, result.SVG)
			if strings.Contains(strings.ReplaceAll(result.SVG, `font-family="url(file:///etc/passwd)"`, ""), "passwd") {
				t.Errorf("local file in %.1000s", result.SVG)
			}
		}
	}
}

func onePixelPNG(w, h int) []byte {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for i := range img.Pix {
		img.Pix[i] = 255
	}
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i+1], img.Pix[i+2] = 0, 0
	}
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
}

func TestImages(t *testing.T) {
	red := onePixelPNG(4, 4)
	requests := 0
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests++
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(red)
	}))
	defer server.Close()
	remote := satori.El("img", satori.Props{"src": server.URL + "/a.png", "width": 20, "height": 20})

	center := func(r *satori.Renderer, e satori.Element) (color.NRGBA, *satori.Result, error) {
		img, result, err := r.Image(context.Background(), e, satori.Options{Width: 20, Height: 20})
		if err != nil {
			return color.NRGBA{}, nil, err
		}
		return img.NRGBAAt(10, 10), result, nil
	}
	r := renderer(t, nil)
	for name, src := range map[string]any{"bytes": red, "data URI": "data:image/png;base64," + base64.StdEncoding.EncodeToString(red)} {
		if c, _, err := center(r, satori.El("img", satori.Props{"src": src, "width": 20, "height": 20})); err != nil || c != (color.NRGBA{255, 0, 0, 255}) {
			t.Errorf("%s: %v, %v", name, c, err)
		}
	}
	// Off by default, and private addresses are blocked when it's on.
	for name, r := range map[string]*satori.Renderer{
		"off": r, "private": renderer(t, func(c *satori.Config) { c.Remote = &satori.RemotePolicy{} }),
	} {
		c, result, err := center(r, remote)
		if err == nil && (c.A != 0 || len(result.Warnings) == 0) {
			t.Errorf("%s: %v, %+v", name, c, result.Warnings)
		}
		t.Logf("%s: %v", name, err)
	}
	if requests != 0 {
		t.Errorf("%d requests", requests)
	}

	// A small file with huge dimensions.
	bomb := onePixelPNG(1, 1)
	copy(bomb[16:], []byte{0, 1, 0, 0, 0, 1, 0, 0})
	if c, result, err := center(r, satori.El("img", satori.Props{"src": bomb, "width": 20, "height": 20})); err == nil && c.A != 0 {
		t.Errorf("bomb: %v %+v", c, result)
	}
}

func TestAdditionalAssets(t *testing.T) {
	var mu sync.Mutex
	var calls []string
	r := renderer(t, func(c *satori.Config) {
		c.LoadAdditionalAsset = func(_ context.Context, code, segment string) (satori.Asset, error) {
			mu.Lock()
			calls = append(calls, code+"|"+segment)
			mu.Unlock()
			if code == "emoji" {
				return satori.Asset{Image: "data:image/png;base64," + base64.StdEncoding.EncodeToString(onePixelPNG(4, 4))}, nil
			}
			return satori.Asset{}, errors.New("no font")
		}
	})
	img, result, err := r.Image(context.Background(), box("font-size: 40px; line-height: 1", "😀"), satori.Options{Width: 40, Height: 40})
	if err != nil {
		t.Fatal(err)
	}
	if c := img.NRGBAAt(20, 20); c != (color.NRGBA{255, 0, 0, 255}) {
		t.Errorf("emoji: %v, calls %q, warnings %+v", c, calls, result.Warnings)
	}
	result = svg(t, r, box("", "漢字"), satori.Options{})
	if len(result.Warnings) == 0 {
		t.Error("no warnings about the failed asset")
	}
	t.Logf("%q %+v", calls, result.Warnings)
}

func TestFontMetadata(t *testing.T) {
	fonts := geist.Fonts()
	r := renderer(t, func(c *satori.Config) {
		c.Fonts = nil
		for _, f := range fonts {
			c.Fonts = append(c.Fonts, satori.Font{Data: f.Data})
		}
	})
	for _, weight := range []string{"400", "500", "700"} {
		e := box("font-family: Geist; font-weight: "+weight, "Weight")
		if a, b := svg(t, r, e, satori.Options{}), svg(t, renderer(t, nil), e, satori.Options{}); a.SVG != b.SVG || len(a.Warnings) > 0 {
			t.Errorf("%s differs: %+v", weight, a.Warnings)
		}
	}
}

func fuzzRender(t *testing.T, r *satori.Renderer, e satori.Element) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second*slow.Factor)
	defer cancel()
	result, err := r.SVG(ctx, e, satori.Options{Width: 200, Height: 100})
	var internal *satori.InternalError
	if errors.As(err, &internal) {
		t.Fatalf("internal error: %+v", internal)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("too slow")
	}
	if err == nil {
		checkSVG(t, result.SVG)
	}
}

func FuzzCSS(f *testing.F) {
	r := renderer(f, nil)
	for _, s := range []string{
		"color: red; background: linear-gradient(to right, red, blue 50%)", "transform: rotate(45deg) scale(2); filter: blur(2px)",
		"clip-path: polygon(0 0, 100% 0, 50% 50%); border: 1px dashed oklch(.5 .2 20)", "mask: radial-gradient(circle, black, transparent) 0 0 / 5px 5px",
		"display: grid; grid-template-columns: repeat(auto-fill, minmax(10px, 1fr)); grid-area: 1 / 2 / span 3 / -1",
		"width: calc(100% - (3px + 2em) * 2); font: italic bold 12px/2 Geist, serif", "text-shadow: 1px 1px 2px red, 0 0 1em; line-clamp: 2 '…'",
		"box-shadow: inset 0 0 5px 5px red; border-radius: 10px / 50%; corner-shape: squircle", "clip-path: path('M0 0L10 10H5z')",
		"background: url(data:image/png;base64,AAAA) no-repeat center / cover, repeating-conic-gradient(red 0 10%, blue 0 20%)",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		fuzzRender(t, r, satori.El("div", satori.Props{"style": satori.CSS(s)}, "Some text", satori.El("span", satori.Props{"style": satori.CSS(s)}, "more")))
	})
}

func FuzzJSON(f *testing.F) {
	r := renderer(f, nil)
	f.Add([]byte(`{"type":"div","props":{"style":{"color":"red","width":1e3},"children":["a",1,null,{"type":"img","props":{"src":"data:,"}}]}}`))
	f.Add([]byte(`[{"type":"svg","props":{"viewBox":"0 0 1 1","children":{"type":"path","props":{"d":"M0 0"}}}},{"type":"p","props":{"tw":"p-4 text-red-500"}}]`))
	f.Fuzz(func(t *testing.T, data []byte) {
		e, err := r.ParseJSON(data)
		var internal *satori.InternalError
		if errors.As(err, &internal) {
			t.Fatal(err)
		}
		if err == nil {
			fuzzRender(t, r, e)
		}
	})
}

func FuzzHTML(f *testing.F) {
	r := renderer(f, nil)
	f.Add(`<style>.a > b:nth-child(2n+1)::before { content: "x"; color: var(--c, red) } @media (min-width: 1px) { p { margin: 1em } }</style><p class=a>x<b>y</b></p>`)
	f.Add(`<svg viewBox="0 0 9 9"><defs><linearGradient id=g><stop offset=1 /></linearGradient></defs><rect fill="url(#g)" width=9 height=9 /></svg>`)
	f.Add(`<table><tr><td>1<td>2</table><ul><li>a<li>b</ul><img src=x><br>&nbsp;&#0;<script>x</script>`)
	f.Fuzz(func(t *testing.T, s string) {
		e, err := r.ParseHTML(s, satori.HTMLOptions{TailwindClasses: true})
		if err == nil {
			fuzzRender(t, r, e)
		}
	})
}

func FuzzFont(f *testing.F) {
	font := geist.Fonts()[0].Data
	f.Add(0, []byte{0, 0})
	f.Add(12, []byte{255, 255, 255, 255})
	f.Fuzz(func(t *testing.T, at int, patch []byte) {
		data := bytes.Clone(font)
		if at < 0 || at > len(data) {
			return
		}
		copy(data[at:], patch)
		if at%7 == 0 {
			data = data[:at]
		}
		r, err := satori.New(satori.Config{Fonts: []satori.Font{{Name: "x", Data: data}}})
		var internal *satori.InternalError
		if errors.As(err, &internal) {
			t.Fatal(err)
		}
		if err == nil {
			fuzzRender(t, r, box("", "AVA fi é→"))
		}
	})
}

func FuzzSVGImage(f *testing.F) {
	r := renderer(f, nil)
	f.Add(`<svg xmlns="http://www.w3.org/2000/svg" width="10" height="10"><rect width="5" height="5" fill="red"/></svg>`)
	f.Add(`<!DOCTYPE svg [<!ENTITY a "b"><!ENTITY c "&a;&a;">]><svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1 1">&c;<use href="#x"/></svg>`)
	f.Add(`<svg xmlns:xlink="http://www.w3.org/1999/xlink"><image xlink:href="https://example.com"/><style>*{fill:url(x)}</style></svg>`)
	f.Fuzz(func(t *testing.T, s string) {
		src := "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString([]byte(s))
		e := satori.El("div", nil, satori.El("img", satori.Props{"src": src, "width": 10, "height": 10}))
		fuzzRender(t, r, e)
		_, err := r.PNG(context.Background(), e, satori.Options{Width: 20, Height: 20})
		if err != nil && errors.Is(err, satori.ErrRasterizer) {
			t.Skip()
		}
	})
}

func BenchmarkCard(b *testing.B) {
	r := renderer(b, nil)
	card := example(b, r, "og-card.json")
	o := satori.Options{Width: 1200, Height: 630}
	b.Run("SVG", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			svg(b, r, card, o)
		}
	})
	b.Run("PNG", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if _, err := r.PNG(context.Background(), card, o); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("PNGParallel", func(b *testing.B) {
		b.RunParallel(func(pb *testing.PB) {
			for pb.Next() {
				if _, err := r.PNG(context.Background(), card, o); err != nil {
					b.Error(err)
				}
			}
		})
	})
}

func ExampleRenderer_PNG() {
	r, err := satori.New(satori.Config{Fonts: geist.Fonts()})
	if err != nil {
		panic(err)
	}
	data, err := r.PNG(context.Background(), satori.El("div", satori.Props{
		"style": satori.CSS("display: flex; font-size: 64px; color: #111; background: white"),
	}, "Hello, world"), satori.Options{Width: 1200, Height: 630})
	if err != nil {
		panic(err)
	}
	fmt.Println(http.DetectContentType(data))
	// Output: image/png
}
