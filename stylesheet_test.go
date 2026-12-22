// SPDX-License-Identifier: MPL-2.0

package satori_test

import (
	"bytes"
	"context"
	"errors"
	"image/png"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/arkinsta/satori-go"
)

// TestStylesheet checks that Config.Stylesheet is like a first <style> element.
func TestStylesheet(t *testing.T) {
	const css = `@layer base { p { color: red } } p { font-size: 30px } .a > b { color: #00f } @media (width >= 500px) { p { padding: 9px } }`
	const body = `<style>p { font-size: 20px }</style><p class="a">Hi <b>you</b></p>`
	draw := func(r *satori.Renderer, source string) string {
		e, err := r.ParseHTML(source, satori.HTMLOptions{})
		if err != nil {
			t.Error(err)
			return ""
		}
		result, err := r.SVG(context.Background(), e, satori.Options{Width: 600, Height: 100})
		if err != nil || len(result.Warnings) > 0 {
			t.Error(err, result)
			return ""
		}
		return result.SVG
	}
	plain := renderer(t, nil)
	want := draw(plain, "<style>"+css+"</style>"+body)
	if want == draw(plain, "<style></style>"+body) {
		t.Fatal("the stylesheet has no effect")
	}
	shared := renderer(t, func(c *satori.Config) { c.Stylesheet = css })
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			// The empty element is for the same IDs.
			if draw(shared, "<style></style>"+body) != want {
				t.Error("not the same as a <style> element")
			}
		})
	}
	wg.Wait()

	// It also applies to elements made in Go.
	e := satori.El("p", satori.Props{"class": "a"}, "Hi ", satori.El("b", nil, "you"))
	if result := svg(t, shared, e, satori.Options{Width: 600, Height: 100}); !strings.Contains(result.SVG, `fill="#00f"`) {
		t.Error("no effect on elements made in Go")
	}

	var limit *satori.LimitError
	if _, err := satori.New(satori.Config{Stylesheet: css, Limits: satori.Limits{MaxStyleBytes: 10}}); !errors.As(err, &limit) {
		t.Errorf("limit: %v", err)
	}
	// Like in browsers, what's broken is left out.
	for _, broken := range []string{"}}}", "p {", "@layer", "/*", strings.Repeat("a{", 5000)} {
		r, err := satori.New(satori.Config{Stylesheet: broken, Fonts: nil})
		if err != nil {
			continue
		}
		if _, err := r.SVG(context.Background(), satori.El("div", nil), satori.Options{Width: 9, Height: 9}); err != nil {
			var internal *satori.InternalError
			if errors.As(err, &internal) {
				t.Errorf("%.20q: %v", broken, err)
			}
		}
	}
}

// TestTailwindCSS draws a card with the CSS that Tailwind itself generated.
func TestTailwindCSS(t *testing.T) {
	css, err := os.ReadFile("examples/tailwind/tailwind.css")
	if err != nil {
		t.Fatal(err)
	}
	r := renderer(t, func(c *satori.Config) { c.Stylesheet = string(css) })
	img, result, err := r.Image(context.Background(), example(t, r, "tailwind/card.html"), satori.Options{Width: 1200, Height: 630})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Warnings) > 0 {
		t.Errorf("warnings: %+v", result.Warnings)
	}
	const file = "examples/output/tailwind-css.png"
	if *update {
		var b bytes.Buffer
		if err := png.Encode(&b, img); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, b.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	want, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if d := differentPixels(img, want); d > 0 {
		t.Errorf("%d pixels differ from %s", d, file)
	}
}
