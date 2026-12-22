// SPDX-License-Identifier: MPL-2.0

// Command satori turns HTML or JSON element trees into SVG and PNG images.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"image/color"
	"io"
	"math"
	"os"
	"os/signal"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/arkinsta/satori-go"
	"github.com/arkinsta/satori-go/fonts/geist"
	"github.com/arkinsta/satori-go/fonts/geistmono"
	"github.com/arkinsta/satori-go/internal/engine"
	"github.com/arkinsta/satori-go/templates"
)

const usage = `satori turns HTML or JSON element trees into SVG and PNG images.

Usage:

	satori [flags] <input.html|input.json|->

The input is read from standard input with "-". Its format is detected, or set
with -format. The output format is the extension of -o.

	satori -width 1200 -height 630 -o card.png card.html
	satori -font Inter.ttf -font Inter-Bold.ttf -tailwind -o card.svg card.html

Instead of an input, -template draws a ready-made card with the fields of -set.
Without -set, it lists the fields. Images are files or URLs.

	satori -template article -set title="Hello" -set author=Emma -theme dark -o card.png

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
	var fonts, hosts, fields listFlag
	flags.Var(&fields, "set", "`field=value` of the template, can be repeated")
	flags.Var(&fonts, "font", "font `file` (TTF, OTF, WOFF or WOFF2), can be repeated; its name, weight and\nstyle are read from it, or set them like \"Inter:700:italic=file.ttf\" (default Geist)")
	flags.Var(&hosts, "allow-host", "load remote images from this `host`, e.g. \"example.com\" or \"*.example.com\", can be repeated")
	var (
		template   = flags.String("template", "", "ready-made card by `name`: "+strings.Join(templateNames(), ", "))
		look       = flags.String("theme", "", "theme of the template: light, dark, or a `color` like #1d3fe0 for the background")
		accent     = flags.String("accent", "", "accent `color` of the template")
		output     = flags.String("o", "-", "output `file`, .svg or .png; \"-\" is SVG on standard output")
		width      = flags.Float64("width", 1200, "width in px, 0 for the size of the content")
		height     = flags.Float64("height", 630, "height in px, 0 for the size of the content")
		scale      = flags.Float64("scale", 1, "image pixels for each px of PNG images")
		format     = flags.String("format", "", "input format: html or json")
		outFormat  = flags.String("to", "", "output format: svg or png")
		tailwind   = flags.Bool("tailwind", false, "apply class attributes of HTML as Tailwind classes, not only tw attributes")
		css        = flags.String("css", "", "CSS `file` to apply, e.g. what Tailwind generates")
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
	inputs := 1
	if *template != "" {
		inputs = 0
	}
	if flags.NArg() > inputs && strings.HasPrefix(flags.Arg(inputs), "-") {
		return fmt.Errorf("flags such as %s must come before the input", flags.Arg(inputs))
	}
	if flags.NArg() != inputs {
		flags.Usage()
		return errUsage
	}
	input := flags.Arg(0)
	var card satori.Element
	if *template != "" {
		var err error
		if card, err = templateCard(*template, fields, *look, *accent); err != nil {
			return err
		}
	} else if len(fields) > 0 || *look != "" || *accent != "" {
		return errors.New("-set, -theme and -accent need -template")
	}

	for _, host := range hosts {
		if strings.ContainsAny(host, "/: ") {
			return fmt.Errorf("invalid -allow-host %q, it must be like example.com or *.example.com", host)
		}
	}
	allowed := *remote || len(hosts) > 0
	for _, f := range fields {
		if _, value, _ := strings.Cut(f, "="); !allowed && *template != "" && isURL(value) && isImage(f) {
			return fmt.Errorf("-set %q needs -allow-host or -allow-remote", f)
		}
	}
	for name, value := range map[string]string{"theme": *look, "accent": *accent} {
		if _, _, _, _, ok := engine.ParseColor(value); !ok && value != "" && !(name == "theme" && (value == "light" || value == "dark")) {
			return fmt.Errorf("invalid -%s %q, it must be a color like #1d3fe0", name, value)
		}
	}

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
	if allowed {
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
	if *css != "" {
		data, err := os.ReadFile(*css)
		if err != nil {
			return err
		}
		config.Stylesheet = string(data)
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
		switch strings.ToLower(filepath.Ext(*output)) {
		case ".png":
			*outFormat = "png"
		case ".svg", "":
			*outFormat = "svg"
		default:
			return fmt.Errorf("can't write %s, only .svg and .png, or set -to", *output)
		}
	}
	if *outFormat != "svg" && *outFormat != "png" {
		return fmt.Errorf("unknown output format %q", *outFormat)
	}

	if *template == "code" {
		config.Fonts = append(config.Fonts, geistmono.Fonts()...)
	}
	renderer, err := satori.New(config)
	if err != nil {
		return err
	}
	element := card
	if element == nil {
		element, err = readInput(renderer, input, *format, *tailwind, stdin)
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

func readInput(r *satori.Renderer, input, format string, tailwind bool, stdin io.Reader) (satori.Element, error) {
	var data []byte
	var err error
	if input == "-" {
		data, err = io.ReadAll(io.LimitReader(stdin, int64(satori.DefaultLimits().MaxInputBytes)+1))
	} else {
		data, err = os.ReadFile(input)
	}
	if err != nil {
		return nil, err
	}
	if format == "" {
		format = detect(input, data)
	}
	switch format {
	case "json":
		return r.ParseJSON(data)
	case "html":
		return r.ParseHTML(string(data), satori.HTMLOptions{TailwindClasses: tailwind})
	}
	return nil, fmt.Errorf("unknown input format %q", format)
}

func templateNames() []string {
	var names []string
	for _, t := range templates.All() {
		names = append(names, t.Name)
	}
	return names
}

func templateCard(name string, fields []string, theme, accent string) (satori.Element, error) {
	list := templates.All()
	i := slices.IndexFunc(list, func(t templates.Template) bool { return t.Name == name })
	if i < 0 {
		return nil, fmt.Errorf("unknown template %q, the templates are %s", name, strings.Join(templateNames(), ", "))
	}
	names := strings.ToLower(strings.Join(list[i].Fields, ", "))
	if len(fields) == 0 {
		return nil, fmt.Errorf("set the content of %s with -set field=value, the fields are %s", name, names)
	}
	var content templates.Content
	for _, f := range fields {
		key, value, ok := strings.Cut(f, "=")
		n := slices.IndexFunc(list[i].Fields, func(s string) bool { return strings.EqualFold(s, key) })
		if !ok || n < 0 {
			return nil, fmt.Errorf("invalid -set %q, the fields of %s are %s", f, name, names)
		}
		switch field := reflect.ValueOf(&content).Elem().FieldByName(list[i].Fields[n]); field.Kind() {
		case reflect.String:
			field.SetString(value)
		case reflect.Slice:
			for _, s := range strings.Split(value, ",") {
				number, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
				if err != nil {
					return nil, fmt.Errorf("invalid -set %q, want numbers like 1,2.5,3", f)
				}
				content.Values = append(content.Values, number)
			}
		default:
			var image any = value
			if !strings.HasPrefix(value, "data:") && !isURL(value) {
				data, err := os.ReadFile(value)
				if err != nil {
					return nil, err
				}
				image = data
			}
			field.Set(reflect.ValueOf(image))
		}
	}
	switch theme {
	case "":
	case "light":
		content.Theme = templates.Light
	case "dark":
		content.Theme = templates.Dark
	default:
		content.Theme = templates.Solid(theme)
	}
	if name == "code" {
		content.Theme.CodeFont = "Geist Mono"
	}
	if accent != "" {
		content.Theme.Accent = accent
	}
	return list[i].Draw(content), nil
}

func isURL(s string) bool {
	return strings.HasPrefix(s, "https://") || strings.HasPrefix(s, "http://")
}

// isImage tells whether a -set is for an image.
func isImage(field string) bool {
	key, _, _ := strings.Cut(strings.ToLower(field), "=")
	return key == "logo" || key == "avatar" || key == "image"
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
	r, g, b, a, ok := engine.ParseColor(s)
	if !ok {
		return nil, fmt.Errorf("invalid color %q, it must be like #ff0000", s)
	}
	channel := func(c float64) uint8 { return uint8(math.Round(c * 255)) }
	return color.NRGBA{channel(r), channel(g), channel(b), channel(a)}, nil
}
