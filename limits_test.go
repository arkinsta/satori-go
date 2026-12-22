// SPDX-License-Identifier: MPL-2.0

package satori_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/arkinsta/satori-go"
	"github.com/arkinsta/satori-go/fonts/geist"
	"github.com/arkinsta/satori-go/internal/slow"
)

func hostileRenderer(t *testing.T, c satori.Config) *satori.Renderer {
	t.Helper()
	c.Fonts = geist.Fonts()
	c.Limits.Timeout = 15 * time.Second * slow.Factor
	r, err := satori.New(c)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// TestGeneratedText checks that stylesheets can't add more text than an input
// can have.
func TestGeneratedText(t *testing.T) {
	r := hostileRenderer(t, satori.Config{})
	elements := strings.Repeat("<i class='"+strings.Repeat("x", 90)+"'></i>", 900)
	for name, html := range map[string]string{
		"string":   "<style>i::before{content:'" + strings.Repeat("ab", 20_000) + "'}</style>" + elements,
		"attr":     "<style>i::before{content:" + strings.Repeat("attr(class) ", 5000) + "}</style>" + elements,
		"parts":    "<style>i::before{content:" + strings.Repeat("'a' ", 20_000) + "}</style>" + elements,
		"empty":    "<style>i::before{content:" + strings.Repeat("'' ", 20_000) + "}</style>" + elements,
		"variable": "<style>i{--a:'" + strings.Repeat("ab", 20_000) + "'}i::before{content:var(--a)}</style>" + elements,
		"counters": "<style>i{counter-reset:a}i::before{content:counters(a,'" + strings.Repeat("ab", 20_000) + "')}</style>" + strings.Repeat("<i>", 40) + "x",
	} {
		start := time.Now()
		tree, err := r.ParseHTML(html, satori.HTMLOptions{})
		if err != nil {
			t.Fatal(name, err)
		}
		_, err = r.SVG(context.Background(), tree, satori.Options{Width: 100, Height: 100})
		var limit *satori.LimitError
		if !errors.As(err, &limit) {
			t.Errorf("%s: %v", name, err)
		}
		if d := time.Since(start); d > 5*time.Second*slow.Factor {
			t.Errorf("%s took %v", name, d)
		}
	}
}

// TestRepeatedDeclarations checks that the time for a style attribute doesn't
// grow with the square of its length.
func TestRepeatedDeclarations(t *testing.T) {
	r := hostileRenderer(t, satori.Config{})
	var list strings.Builder
	for i := range 40_000 {
		fmt.Fprintf(&list, "--a%d:1;", i)
	}
	start := time.Now()
	if _, err := r.ParseHTML("<b style='"+list.String()+list.String()+"'>x</b>", satori.HTMLOptions{}); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > 5*time.Second*slow.Factor {
		t.Errorf("took %v", d)
	}
	tree, err := r.ParseHTML(`<b style="color:red;width:1px;color:blue">x</b>`, satori.HTMLOptions{})
	if err != nil {
		t.Fatal(err)
	}
	result, err := r.SVG(context.Background(), tree, satori.Options{Width: 100, Height: 100})
	if err != nil || !strings.Contains(result.SVG, `fill="blue"`) {
		t.Errorf("the last declaration doesn't win: %v", err)
	}
}

func TestRemoteErrors(t *testing.T) {
	image := satori.El("img", satori.Props{"src": "http://127.0.0.1:9/a.png", "width": 5, "height": 5})
	for _, c := range []struct {
		config satori.Config
		want   error
	}{
		{satori.Config{}, satori.ErrRemoteDisabled},
		{satori.Config{Remote: &satori.RemotePolicy{AllowHTTP: true}}, satori.ErrBlockedURL},
	} {
		result, err := hostileRenderer(t, c.config).SVG(context.Background(), image, satori.Options{Width: 9, Height: 9})
		if err != nil || len(result.Warnings) == 0 {
			t.Errorf("no warning: %v", err)
		}
		c.config.Strict = true
		if _, err := hostileRenderer(t, c.config).SVG(context.Background(), image, satori.Options{Width: 9, Height: 9}); !errors.Is(err, c.want) {
			t.Errorf("got %v, want %v", err, c.want)
		}
	}
}

// TestParallelImages checks that images load at the same time, and each once.
func TestParallelImages(t *testing.T) {
	var requests, active, most atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		n := active.Add(1)
		defer active.Add(-1)
		for old := most.Load(); n > old && !most.CompareAndSwap(old, n); old = most.Load() {
		}
		time.Sleep(100 * time.Millisecond)
		w.Header().Set("Content-Type", "image/svg+xml")
		fmt.Fprint(w, `<svg xmlns="http://www.w3.org/2000/svg" width="5" height="5"/>`)
	}))
	defer server.Close()
	r := hostileRenderer(t, satori.Config{Remote: &satori.RemotePolicy{AllowHTTP: true, AllowPrivateNetworks: true}})
	var images []any
	for i := range 24 {
		images = append(images, satori.El("img", satori.Props{"src": fmt.Sprintf("%s/%d", server.URL, i%12)}))
	}
	result, err := r.SVG(context.Background(), satori.El("div", nil, images...), satori.Options{Width: 300, Height: 100})
	if err != nil || len(result.Warnings) > 0 {
		t.Fatal(err, result)
	}
	if requests.Load() != 12 || most.Load() < 2 || most.Load() > 6 {
		t.Errorf("%d requests, %d at the same time", requests.Load(), most.Load())
	}
}

func TestTableWarning(t *testing.T) {
	r := hostileRenderer(t, satori.Config{})
	tree, err := r.ParseHTML("<table><tr><td>a</td></tr></table>", satori.HTMLOptions{})
	if err != nil {
		t.Fatal(err)
	}
	result, err := r.SVG(context.Background(), tree, satori.Options{Width: 100, Height: 100})
	if err != nil || len(result.Warnings) != 1 || !strings.Contains(result.Warnings[0].Message, "Tables") {
		t.Errorf("%v, %+v", err, result)
	}
}

// TestInheritedStyles checks that inherited custom properties are limited, but
// not those of a large, real page.
func TestInheritedStyles(t *testing.T) {
	r := hostileRenderer(t, satori.Config{})
	page := func(properties, elements int) error {
		var css strings.Builder
		for i := range properties {
			fmt.Fprintf(&css, "--a%d:1;", i)
		}
		tree, err := r.ParseHTML("<style>:root,div,b{"+css.String()+"}</style><b>"+strings.Repeat("<i>x</i>", elements)+"</b>", satori.HTMLOptions{})
		if err != nil {
			t.Fatal(err)
		}
		_, err = r.SVG(context.Background(), tree, satori.Options{Width: 100, Height: 100})
		return err
	}
	if err := page(6000, 2400); err == nil || !strings.Contains(err.Error(), "too many styles") {
		t.Errorf("got %v", err)
	}
	if err := page(300, 1500); err != nil {
		t.Error(err)
	}
}
