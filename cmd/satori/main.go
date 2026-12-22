// SPDX-License-Identifier: MPL-2.0

// Command satori turns HTML or JSON element trees into SVG and PNG images.
package main

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"image/color"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/arkinsta/satori-go"
	"github.com/arkinsta/satori-go/fonts/geist"
)

const usage = `satori turns HTML or JSON element trees into SVG and PNG images.

Usage:

	satori [flags] <input.html|input.json|->

The input is read from standard input with "-". Its format is detected, or set
with -format. The output format is the extension of -o.

	satori -width 1200 -height 630 -o card.png card.html
	satori -font Inter.ttf -font Inter-Bold.ttf -tailwind -o card.svg card.html

Flags:
`

type listFlag []string

func (l *listFlag) String() string     { return strings.Join(*l, ", ") }
func (l *listFlag) Set(v string) error { *l = append(*l, v); return nil }

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	err := run(ctx, os.Args[1:], os.Stdin, os.Stdout, os.Stderr)
	stop()
	switch {
	case errors.Is(err, flag.ErrHelp):
	case errors.Is(err, errUsage):
		os.Exit(2)
	case err != nil:
		fmt.Fprintln(os.Stderr, "satori:", err)
		os.Exit(1)
	}
}

var errUsage = errors.New("usage")

func run(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("satori", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() {
		fmt.Fprint(stderr, usage)
		flags.PrintDefaults()
	}
	var fonts, hosts listFlag
	flags.Var(&fonts, "font", "font `file` (TTF, OTF, WOFF or WOFF2), can be repeated; its name, weight and\nstyle are read from it, or set them like \"Inter:700:italic=file.ttf\" (default Geist)")
	flags.Var(&hosts, "allow-host", "load remote images from this `host`, e.g. \"example.com\" or \"*.example.com\", can be repeated")
	var (
		output     = flags.String("o", "-", "output `file`, .svg or .png; \"-\" is SVG on standard output")
		width      = flags.Float64("width", 1200, "width in px, 0 for the size of the content")
		height     = flags.Float64("height", 630, "height in px, 0 for the size of the content")
		scale      = flags.Float64("scale", 1, "image pixels for each px of PNG images")
		format     = flags.String("format", "", "input format: html or json")
		outFormat  = flags.String("to", "", "output format: svg or png")
		tailwind   = flags.Bool("tailwind", false, "apply class attributes of HTML as Tailwind classes, not only tw attributes")
		theme      = flags.String("tailwind-config", "", "JSON `file` with a Tailwind config")
		remote     = flags.Bool("allow-remote", false, "load remote images from any public host over https")
		background = flags.String("background", "", "background `color` of PNG images, e.g. #ffffff")
		strict     = flags.Bool("strict", false, "fail on invalid styles instead of ignoring them")
		quiet      = flags.Bool("quiet", false, "don't print warnings")
		debug      = flags.Bool("debug", false, "outline boxes and text")
		timeout    = flags.Duration("timeout", 30*time.Second, "time limit")
	)
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return err
		}
		return errUsage
	}
	if flags.NArg() != 1 {
		flags.Usage()
		return errUsage
	}
	input := flags.Arg(0)

	config := satori.Config{Strict: *strict, Limits: satori.Limits{Timeout: *timeout}}
	if len(fonts) == 0 {
		config.Fonts = geist.Fonts()
	}
	for _, spec := range fonts {
		font, err := loadFont(spec)
		if err != nil {
			return err
		}
		config.Fonts = append(config.Fonts, font)
	}
	if *remote || len(hosts) > 0 {
		config.Remote = &satori.RemotePolicy{AllowHosts: hosts}
	}
	if *theme != "" {
		data, err := os.ReadFile(*theme)
		if err != nil {
			return err
		}
		if err := json.Unmarshal(data, &config.TailwindConfig); err != nil {
			return fmt.Errorf("%s: %w", *theme, err)
		}
	}
	options := satori.Options{Width: *width, Height: *height, Scale: *scale, Debug: *debug}
	if *background != "" {
		c, err := parseColor(*background)
		if err != nil {
			return err
		}
		options.Background = c
	}
	if *outFormat == "" {
		*outFormat = "svg"
		if strings.EqualFold(filepath.Ext(*output), ".png") {
			*outFormat = "png"
		}
	}
	if *outFormat != "svg" && *outFormat != "png" {
		return fmt.Errorf("unknown output format %q", *outFormat)
	}

	var data []byte
	var err error
	if input == "-" {
		data, err = io.ReadAll(io.LimitReader(stdin, int64(satori.DefaultLimits().MaxInputBytes)+1))
	} else {
		data, err = os.ReadFile(input)
	}
	if err != nil {
		return err
	}
	if *format == "" {
		*format = detect(input, data)
	}

	renderer, err := satori.New(config)
	if err != nil {
		return err
	}
	var element satori.Element
	switch *format {
	case "json":
		element, err = renderer.ParseJSON(data)
	case "html":
		element, err = renderer.ParseHTML(string(data), satori.HTMLOptions{TailwindClasses: *tailwind})
	default:
		err = fmt.Errorf("unknown input format %q", *format)
	}
	if err != nil {
		return err
	}

	var result *satori.Result
	var out []byte
	if *outFormat == "png" {
		out, result, err = renderer.RenderPNG(ctx, element, options)
	} else if result, err = renderer.SVG(ctx, element, options); err == nil {
		out = []byte(result.SVG)
	}
	if err != nil {
		return err
	}
	if !*quiet {
		for _, w := range result.Warnings {
			fmt.Fprint(stderr, "warning: ")
			if w.Path != "" {
				fmt.Fprint(stderr, w.Path, ": ")
			}
			fmt.Fprint(stderr, w.Message)
			if w.Suggestion != "" {
				fmt.Fprint(stderr, ". ", w.Suggestion)
			}
			fmt.Fprintln(stderr)
		}
	}
	if *output == "-" {
		_, err = stdout.Write(out)
		return err
	}
	return os.WriteFile(*output, out, 0o644)
}

func detect(name string, data []byte) string {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".json":
		return "json"
	case ".html", ".htm":
		return "html"
	}
	if s := strings.TrimSpace(string(data[:min(len(data), 64)])); strings.HasPrefix(s, "{") || strings.HasPrefix(s, "[") {
		return "json"
	}
	return "html"
}

// loadFont parses "file" or "name:weight:style=file".
func loadFont(spec string) (satori.Font, error) {
	var font satori.Font
	file := spec
	if _, err := os.Stat(spec); err != nil {
		if description, path, ok := strings.Cut(spec, "="); ok {
			file = path
			parts := strings.Split(description, ":")
			font.Name = parts[0]
			if len(parts) > 1 && parts[1] != "" {
				weight, err := strconv.Atoi(parts[1])
				if err != nil {
					return font, fmt.Errorf("invalid font weight in %q", spec)
				}
				font.Weight = weight
			}
			if len(parts) > 2 {
				font.Style = parts[2]
			}
		}
	}
	data, err := os.ReadFile(file)
	font.Data = data
	return font, err
}

func parseColor(s string) (color.Color, error) {
	h := strings.TrimPrefix(s, "#")
	if len(h) == 3 || len(h) == 4 {
		var long strings.Builder
		for _, c := range h {
			long.WriteString(strings.Repeat(string(c), 2))
		}
		h = long.String()
	}
	if len(h) == 6 {
		h += "ff"
	}
	b, err := hex.DecodeString(h)
	if err != nil || len(b) != 4 {
		return nil, fmt.Errorf("invalid color %q, it must be like #ff0000", s)
	}
	return color.NRGBA{b[0], b[1], b[2], b[3]}, nil
}
