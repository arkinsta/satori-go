// SPDX-License-Identifier: MPL-2.0

package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRun(t *testing.T) {
	out := filepath.Join(t.TempDir(), "out.png")
	for _, c := range []struct {
		args          []string
		input         string
		stdout        string
		stderr, fails string
	}{
		{args: []string{"-"}, input: `<p>Hi</p>`, stdout: `<svg width="1200" height="630"`},
		{args: []string{"-width", "50", "-height", "0", "-"}, input: ` {"type":"p","props":{"children":"Hi"}}`, stdout: `<svg width="50" height="`},
		{args: []string{"-to", "png", "-background", "#fff", "-width", "9", "-height", "9", "-"}, input: `<p>Hi</p>`, stdout: "\x89PNG"},
		{args: []string{"-tailwind", "-"}, input: `<p class="p-4 nope">Hi</p>`, stdout: "<svg", stderr: `"nope"`},
		{args: []string{"-css", "../../examples/tailwind/tailwind.css", "../../examples/tailwind/card.html"}, stdout: "<svg"},
		{args: []string{"-css", "missing.css", "-"}, fails: "missing.css"},
		{args: []string{"-font", "Body:700=../../fonts/geist/Geist-Bold.ttf", "-"}, input: `<p style="font-family:Bodi">Hi</p>`, stdout: "<svg", stderr: `Did you mean "Body"?`},
		{args: []string{"-quiet", "-"}, input: `<p style="colour:red">Hi</p>`, stdout: "<svg"},
		{args: []string{"-strict", "-"}, input: `<p style="position:nowhere">Hi</p>`, fails: "position"},
		{args: []string{"-background", "reddish", "-"}, fails: "invalid color"},
		{args: []string{"missing.html"}, fails: "missing.html"},
		{args: nil, fails: "usage", stderr: "Usage:"},
		{args: []string{"-nope"}, fails: "usage", stderr: "Usage:"},
		{args: []string{"-template", "article", "-set", "title=Hi", "-set", "logo=../../examples/output/basic.png", "-theme", "dark"}, stdout: "<svg"},
		{args: []string{"-template", "event", "-set", "title=Hi", "-accent", "#0f0"}, stdout: "<svg"},
		{args: []string{"-template", "event"}, fails: "title, text, date"},
		{args: []string{"-template", "event", "-set", "theme=x"}, fails: "invalid -set"},
		{args: []string{"-template", "event", "-set", "values=1"}, fails: "invalid -set"},
		{args: []string{"-template", "chart", "-set", "title=9", "-set", "values=1, 2.5"}, stdout: "<svg"},
		{args: []string{"-template", "chart", "-set", "values=1,x"}, fails: "want numbers"},
		{args: []string{"-template", "nope"}, fails: "article, launch"},
		{args: []string{"-template", "poster", "-set", "title=Hi", "-theme", "Dark"}, fails: "invalid -theme"},
		{args: []string{"-template", "poster", "-set", "title=Hi", "-accent", "bananas"}, fails: "invalid -accent"},
		{args: []string{"-template", "photo", "-set", "image=https://example.com/a.png"}, fails: "needs -allow-host"},
		{args: []string{"-allow-host", "https://example.com", "-"}, fails: "invalid -allow-host"},
		{args: []string{"-o", "card.jpg", "-"}, input: "<p>Hi</p>", fails: "only .svg and .png"},
		{args: []string{"page.html", "-o", "x.png"}, fails: "before the input"},
		{args: []string{"-theme", "dark", "-"}, fails: "need -template"},
		{args: []string{"-o", out, "../../examples/tailwind.json"}},
	} {
		var stdout, stderr bytes.Buffer
		err := run(context.Background(), c.args, strings.NewReader(c.input), &stdout, &stderr)
		if (err != nil) != (c.fails != "") || err != nil && !strings.Contains(err.Error(), c.fails) {
			t.Errorf("%q: error %v", c.args, err)
		}
		if !strings.HasPrefix(stdout.String(), c.stdout) || c.stdout == "" && stdout.Len() > 0 {
			t.Errorf("%q: stdout %.100q", c.args, stdout.String())
		}
		if !strings.Contains(stderr.String(), c.stderr) || c.stderr == "" && c.fails == "" && stderr.Len() > 0 {
			t.Errorf("%q: stderr %q", c.args, stderr.String())
		}
	}
	if data, err := os.ReadFile(out); err != nil || !bytes.HasPrefix(data, []byte("\x89PNG")) {
		t.Errorf("output file: %v", err)
	}
	if err := run(context.Background(), []string{"-h"}, nil, &bytes.Buffer{}, &bytes.Buffer{}); err == nil || errors.Is(err, errUsage) {
		t.Errorf("-h: %v", err)
	}
}

// TestFlags checks that flags have an effect.
func TestFlags(t *testing.T) {
	draw := func(input string, args ...string) string {
		var stdout, stderr bytes.Buffer
		if err := run(context.Background(), args, strings.NewReader(input), &stdout, &stderr); err != nil {
			t.Fatalf("%q: %v", args, err)
		}
		return stdout.String()
	}
	card := func(name string, args ...string) string {
		return draw("", append([]string{"-template", name}, args...)...)
	}
	for _, c := range [][2]string{
		{card("article", "-set", "title=Hi"), card("article", "-set", "title=Ho")},
		{card("article", "-set", "title=Hi"), card("article", "-set", "title=Hi", "-set", "author=Emma")},
		{card("article", "-set", "title=Hi", "-theme", "dark"), card("article", "-set", "title=Hi", "-theme", "light")},
		{card("article", "-set", "title=Hi", "-theme", "navy"), card("article", "-set", "title=Hi", "-theme", "#fff")},
		{card("article", "-set", "title=Hi", "-accent", "navy"), card("article", "-set", "title=Hi", "-accent", "#f00")},
		{card("chart", "-set", "values=1,2"), card("chart", "-set", "values=2,1")},
		{card("code", "-set", "text=a"), card("code", "-set", "text=a", "-font", "../../fonts/geist/Geist-Bold.ttf")},
		{draw("<p>Hi</p>", "-to", "png", "-background", "red", "-"), draw("<p>Hi</p>", "-to", "png", "-background", "blue", "-")},
		{draw("<p>Hi</p>", "-debug", "-"), draw("<p>Hi</p>", "-")},
		{draw("<p>Hi</p>", "-to", "png", "-scale", "2", "-"), draw("<p>Hi</p>", "-to", "png", "-")},
	} {
		if c[0] == c[1] {
			t.Errorf("a flag has no effect: %.80s", c[0])
		}
	}

	// Hosts that aren't allowed are never contacted.
	var stdout, stderr bytes.Buffer
	err := run(context.Background(), []string{"-allow-host", "images.example.com", "-"}, strings.NewReader(`<img src="https://other.example.com/a.png" width="9" height="9">`), &stdout, &stderr)
	if err != nil || !strings.Contains(stderr.String(), "other.example.com") || !strings.Contains(stderr.String(), "allow") {
		t.Errorf("%v, %s", err, stderr.String())
	}
}
