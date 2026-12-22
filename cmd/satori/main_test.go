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
		{args: []string{"-font", "Body:700=../../fonts/geist/Geist-Bold.ttf", "-"}, input: `<p style="font-family:Bodi">Hi</p>`, stdout: "<svg", stderr: `Did you mean "Body"?`},
		{args: []string{"-quiet", "-"}, input: `<p style="colour:red">Hi</p>`, stdout: "<svg"},
		{args: []string{"-strict", "-"}, input: `<p style="position:nowhere">Hi</p>`, fails: "position"},
		{args: []string{"-background", "red", "-"}, fails: "invalid color"},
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
