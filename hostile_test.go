// SPDX-License-Identifier: MPL-2.0

package satori_test

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/arkinsta/satori-go"
	"github.com/arkinsta/satori-go/internal/slow"
)

// TestHostile renders inputs that are made to use much time or memory. They may
// fail, but must stop in time.
func TestHostile(t *testing.T) {
	const timeout = 2 * time.Second
	r := renderer(t, func(c *satori.Config) {
		c.Limits.Timeout = timeout
		c.Limits.MaxRasterMemory = 128 << 20
	})
	// Compile the module for this memory limit, which takes long with the race
	// detector.
	warm := renderer(t, func(c *satori.Config) {
		c.Limits.Timeout = time.Minute
		c.Limits.MaxRasterMemory = 128 << 20
	})
	if _, err := warm.PNG(context.Background(), box("color: red", "warm up"), satori.Options{Width: 10, Height: 10}); err != nil {
		t.Fatal(err)
	}
	svgImage := func(source string) satori.Element {
		return satori.El("img", satori.Props{"src": "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString([]byte(source)), "width": 100, "height": 100})
	}
	uses := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 9 9"><defs><rect id="a0" width="9" height="9"/>`
	for i := 1; i < 30; i++ {
		uses += fmt.Sprintf(`<g id="a%d"><use href="#a%d"/><use href="#a%d"/></g>`, i, i-1, i-1)
	}
	nested := satori.El("div", satori.Props{"style": satori.CSS("display: grid; padding: 1%; filter: blur(3px); overflow: hidden")}, "x")
	for range 45 {
		nested = satori.El("div", satori.Props{"style": satori.CSS("display: grid; width: fit-content; padding: 1%; filter: blur(3px); overflow: hidden; mix-blend-mode: multiply")}, nested, "y")
	}
	variables := "--a0: xxxxxxxxxxxxxxxxxxxx;"
	for i := 1; i < 40; i++ {
		variables += fmt.Sprintf("--a%d: var(--a%d) var(--a%d);", i, i-1, i-1)
	}
	for name, e := range map[string]satori.Element{
		"use":            svgImage(uses + `</defs><use href="#a29"/></svg>`),
		"inline use":     satori.El("svg", satori.Props{"width": 50, "height": 50}, satori.El("use", satori.Props{"id": "a", "href": "#a"})),
		"entities":       svgImage(`<!DOCTYPE svg [<!ENTITY a "aaaaaaaaaaaaaaaa">` + strings.Repeat(`<!ENTITY b "&a;&a;&a;&a;&a;&a;">`, 20) + `]><svg xmlns="http://www.w3.org/2000/svg">&b;</svg>`),
		"nested effects": nested,
		"variables":      box(variables + "color: var(--a39); width: var(--a39)"),
		"grid":           box("display: grid; grid-template-columns: repeat(100000000, 1px); grid-template-rows: repeat(9999999, 1px)", "x"),
		"grid lines":     box("display: grid", box("grid-area: 1000000 / 1000000 / span 999999 / span 999999", "x")),
		"blur":           box("width: 100%; height: 100%; background: red; filter: blur(1e9px); box-shadow: 0 0 1e9px 1e9px red"),
		"sizes":          box("width: 1e300px; height: 1e300px; border: 1e300px dotted red; border-radius: 1e300px; font-size: 1e300px", "x"),
		"tiny tiles":     box("width: 100%; height: 100%; background: linear-gradient(red, blue) 0 0 / .001px .001px, repeating-conic-gradient(red 0 .0001deg, blue 0 .0002deg)"),
		"dashes":         box("width: 100%; height: 100%; border: .001px dashed red; border-radius: 9px"),
		"wavy":           box("text-decoration: underline wavy .001px; font-size: 20px", strings.Repeat("wavy ", 2000)),
		"letters":        box("word-break: break-all; text-wrap: balance; width: 3px", strings.Repeat("a", 90_000)),
		"ellipsis":       box("display: block; line-clamp: 3; text-overflow: ellipsis; width: 90px; overflow: hidden", strings.Repeat("אבג abc ", 7_500)),
		"shadows":        box("width: 50px; height: 50px; box-shadow: 0 0 1px red" + strings.Repeat(", 0 0 9px 1px red", 20_000)),
		"paths":          box("width: 50px; height: 50px; background: red; clip-path: path('M0 0" + strings.Repeat("L9 9L0 5", 50_000) + "')"),
		"transforms":     box("width: 50px; height: 50px; background: red; transform: " + strings.Repeat("rotate(1deg) scale(1.1) ", 20_000)),
		"parentheses":    box("width: " + strings.Repeat("calc(", 100_000) + "1px; background: " + strings.Repeat("linear-gradient(", 50_000)),
	} {
		t.Run(name, func(t *testing.T) {
			var before, after runtime.MemStats
			runtime.ReadMemStats(&before)
			start := time.Now()
			_, err := r.PNG(context.Background(), e, satori.Options{Width: 400, Height: 300})
			elapsed := time.Since(start)
			runtime.ReadMemStats(&after)
			var internal *satori.InternalError
			if errors.As(err, &internal) {
				t.Errorf("internal error: %v", err)
			}
			// The race detector makes checks for the timeout rarer.
			if elapsed > 4*timeout*slow.Factor {
				t.Errorf("stopped after %v", elapsed)
			}
			message := fmt.Sprint(err)
			t.Logf("%v, %d MB allocated, %.150s", elapsed.Round(time.Millisecond), (after.TotalAlloc-before.TotalAlloc)>>20, message)
		})
	}
}
