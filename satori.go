// SPDX-License-Identifier: MPL-2.0

// Package satori turns HTML and CSS into SVG and PNG images. It's a Go port of
// Vercel's Satori (https://github.com/vercel/satori), made for generating
// images such as Open Graph cards on a server, without Node.js or a browser.
//
//	r, err := satori.New(satori.Config{Fonts: geist.Fonts()})
//	...
//	png, err := r.PNG(ctx, satori.El("div", satori.Props{
//		"style": satori.CSS("display: flex; font-size: 64px; color: #111"),
//	}, "Hello, world"), satori.Options{Width: 1200, Height: 630})
//
// A tree of elements is made with El, or parsed from JSON or HTML. The input
// may come from an untrusted source: see Limits and RemotePolicy.
package satori

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"sync"
	"time"

	"github.com/arkinsta/satori-go/internal/engine"
	"github.com/arkinsta/satori-go/internal/fetch"
	"github.com/arkinsta/satori-go/internal/raster"
)

// Font is a TTF, OTF, WOFF or WOFF2 font. Text is drawn as the outlines of its
// glyphs, so the images don't depend on installed fonts.
type Font struct {
	// Name is the font family that styles refer to. By default it's the one in
	// the font.
	Name string
	Data []byte
	// Weight is from 1 to 1000. By default it's the one in the font.
	Weight int
	// Style is "normal" or "italic". By default it's the one in the font.
	Style string
	// Lang is the locale the font is for, e.g. "ja-JP", so that it's preferred
	// for text with this language. See Locales.
	Lang string
}

// Asset is what Config.LoadAdditionalAsset returns: either an image or fonts.
type Asset struct {
	// Image draws an emoji: a data URI, or a URL if remote images are allowed.
	Image string
	Fonts []Font
}

// Config configures a Renderer.
type Config struct {
	// Fonts are the fonts of all renders. The first one is the default. Text
	// falls back to the others in order, for each glyph.
	Fonts []Font
	// Limits bounds what an input may use. Fields that aren't set have a safe
	// default, see DefaultLimits.
	Limits Limits
	// Remote allows images from the network. They're not loaded without it.
	Remote *RemotePolicy
	// LoadAdditionalAsset is called for text that no font has: with a code such
	// as "emoji" and one emoji, or "ja-JP" or "zh-CN|ja-JP" and the characters
	// in that language, or "unknown". It may be called concurrently, and its
	// result is only used by the current render, so cache what it loads.
	LoadAdditionalAsset func(ctx context.Context, code, segment string) (Asset, error)
	// TailwindConfig is the theme of `tw` props, like in tailwind.config.js,
	// e.g. {"theme": {"extend": {"colors": {"brand": "#f00"}}}}.
	TailwindConfig map[string]any
	// Stylesheet is CSS for all renders, such as what Tailwind generates. It's
	// like a <style> element before those in the input, but only parsed once.
	// Resets in it can change the cards of the templates package.
	Stylesheet string
	// Strict fails a render with an unsupported or invalid style, like the
	// original does by default. Otherwise the declaration is ignored, like in
	// browsers, and reported in Result.Warnings. Remote images that aren't
	// allowed fail it too.
	Strict bool
}

// Options are the options of one render.
type Options struct {
	// Width and Height are the size in CSS px. Without one of them, it's the
	// size of the content.
	Width, Height float64
	// Scale is the number of image pixels for each CSS px of PNG images, 1 by
	// default. Edges are sharp at this scale.
	Scale float64
	// Background is drawn behind PNG images, which are transparent by default.
	Background color.Color
	// GraphemeImages are images to draw instead of graphemes, e.g. emoji.
	GraphemeImages map[string]string
	// TextElements keeps text in <text> elements in SVG, instead of drawing the
	// outlines of its glyphs. The viewer then needs the fonts. It doesn't apply
	// to PNG images.
	TextElements bool
	// KeepColors keeps colors like oklch() in SVG, instead of converting them to
	// rgb(), which all SVG viewers support.
	KeepColors bool
	// UnroundedLayout doesn't snap boxes and text to pixels.
	UnroundedLayout bool
	// ExactPerspective draws CSS perspective exactly, by splitting elements into
	// many triangles, instead of approximating it.
	ExactPerspective bool
	// Debug outlines boxes and text.
	Debug bool
	// Legacy restores defaults of older versions of Satori.
	Legacy LegacyOptions
	// OnNode is called with the position of every element.
	OnNode func(NodeLayout)
}

// LegacyOptions restores defaults of older versions of Satori, for templates
// that were written for them. The zero value has the current defaults. They're
// the legacyCompatibility options of the original.
type LegacyOptions = engine.LegacyOptions

// Warning is something in the input that's probably a mistake, which didn't fail
// the render.
type Warning = engine.Warning

// NodeLayout is where an element was laid out, in CSS px.
type NodeLayout struct {
	Type string
	// Path is where the element is in the input, e.g. "div > p[1]".
	Path                     string
	ID                       string
	Left, Top, Width, Height float64
}

// Result is a rendered SVG.
type Result struct {
	SVG string
	// Width and Height are the size in CSS px.
	Width, Height float64
	Warnings      []Warning
}

// Renderer draws images. It parses the fonts once, and is safe for concurrent
// use, so make one and keep it.
type Renderer struct {
	config     Config
	limits     Limits
	fonts      []*engine.FontFile
	tailwind   *engine.Obj
	stylesheet *engine.StyleSheet
	client     *fetch.Client
}

// Locales are the values of Font.Lang.
func Locales() []string { return engine.Locales() }

// New makes a renderer. It fails if a font can't be parsed.
func New(c Config) (*Renderer, error) {
	r := &Renderer{config: c, limits: c.Limits.withDefaults()}
	if len(c.Fonts) > 0 && r.limits.MaxFonts > 0 && len(c.Fonts) > r.limits.MaxFonts {
		return nil, &LimitError{Limit: "MaxFonts", Max: int64(r.limits.MaxFonts)}
	}
	for i, f := range c.Fonts {
		file, err := r.parseFont(context.Background(), f)
		if err != nil {
			return nil, fmt.Errorf("font %d %q: %w", i, f.Name, err)
		}
		r.fonts = append(r.fonts, file)
	}
	if c.TailwindConfig != nil {
		converter := newConverter(r.limits)
		config, err := converter.run(func() any { return converter.value(c.TailwindConfig, 0) })
		if err != nil {
			return nil, fmt.Errorf("invalid TailwindConfig: %w", err)
		}
		r.tailwind = config.(*engine.Obj)
	}
	if c.Stylesheet != "" {
		if limit := r.limits.MaxStyleBytes; limit > 0 && len(c.Stylesheet) > limit {
			return nil, &LimitError{Limit: "MaxStyleBytes", Max: int64(limit)}
		}
		var err error
		if r.stylesheet, err = engine.ParseStyleSheet(context.Background(), c.Stylesheet); err != nil {
			return nil, fmt.Errorf("invalid Stylesheet: %w", err)
		}
	}
	if c.Remote != nil {
		r.client = c.Remote.client(r.limits)
	}
	return r, nil
}

func (r *Renderer) parseFont(ctx context.Context, f Font) (*engine.FontFile, error) {
	switch f.Style {
	case "", "normal", "italic":
	default:
		return nil, fmt.Errorf("invalid font style %q, it must be normal or italic", f.Style)
	}
	if f.Weight < 0 || f.Weight > 1000 {
		return nil, fmt.Errorf("invalid font weight %d", f.Weight)
	}
	file := &engine.FontFile{Name: f.Name, Data: bytes.Clone(f.Data), Weight: f.Weight, Style: f.Style, Lang: f.Lang, Describe: true}
	if err := engine.ParseFont(ctx, file, r.limits.MaxFontBytes); err != nil {
		return nil, err
	}
	return file, nil
}

func checkSize(name string, v float64) error {
	if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
		return fmt.Errorf("invalid %s %v", name, v)
	}
	return nil
}

// SVG draws a tree as SVG.
func (r *Renderer) SVG(ctx context.Context, element Element, o Options) (*Result, error) {
	if ctx == nil {
		return nil, errors.New("nil context")
	}
	if r.limits.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, r.limits.Timeout)
		defer cancel()
	}
	return r.svg(ctx, element, o)
}

func (r *Renderer) svg(ctx context.Context, element Element, o Options) (*Result, error) {
	for name, v := range map[string]float64{"width": o.Width, "height": o.Height, "scale": o.Scale} {
		if err := checkSize(name, v); err != nil {
			return nil, err
		}
	}
	if o.Scale == 0 {
		o.Scale = 1
	}
	if err := r.checkCanvas(o.Width, o.Height); err != nil {
		return nil, err
	}
	if element == nil {
		return nil, errors.New("there's no element to draw")
	}
	c := newConverter(r.limits)
	tree, err := c.run(func() any { return element.tree(c) })
	if err != nil {
		return nil, err
	}
	tree, err = engine.Prepare(ctx, tree, r.limits.engine())
	if err != nil {
		return nil, err
	}
	eo := engine.Options{
		Fonts:            r.fonts,
		EmbedFont:        !o.TextElements,
		Debug:            o.Debug,
		GraphemeImages:   o.GraphemeImages,
		TailwindConfig:   r.tailwind,
		StyleSheet:       r.stylesheet,
		Strict:           r.config.Strict,
		KeepColors:       o.KeepColors,
		PointScaleFactor: o.Scale,
		ExactPerspective: o.ExactPerspective,
		Legacy:           o.Legacy,
		Limits:           r.limits.engine(),
		Fetch:            r.fetch,
	}
	if o.UnroundedLayout {
		eo.PointScaleFactor = 0
	}
	if o.Width > 0 {
		eo.Width = &o.Width
	}
	if o.Height > 0 {
		eo.Height = &o.Height
	}
	if load := r.config.LoadAdditionalAsset; load != nil {
		eo.LoadAdditionalAsset = r.assetLoader(load)
	}
	if o.OnNode != nil {
		eo.OnNodeDetected = func(n engine.DetectedNode) {
			id, _ := n.Props.Get("id").(string)
			o.OnNode(NodeLayout{Type: n.Type, Path: n.Path, ID: id, Left: n.Left, Top: n.Top, Width: n.Width, Height: n.Height})
		}
	}
	result, err := engine.Render(ctx, tree, eo)
	if err != nil {
		return nil, err
	}
	if err := r.checkCanvas(result.Width, result.Height); err != nil {
		return nil, err
	}
	return &Result{SVG: result.SVG, Width: result.Width, Height: result.Height, Warnings: result.Warnings}, nil
}

func (r *Renderer) checkCanvas(width, height float64) error {
	if limit := r.limits.MaxDimension; limit > 0 && math.Max(width, height) > float64(limit) {
		return &LimitError{Limit: "MaxDimension", Max: int64(limit)}
	}
	if limit := r.limits.MaxPixels; limit > 0 && width*height > float64(limit) {
		return &LimitError{Limit: "MaxPixels", Max: limit}
	}
	return nil
}

func (r *Renderer) fetch(ctx context.Context, url string) ([]byte, string, error) {
	var data []byte
	var contentType string
	err := ErrRemoteDisabled
	if r.client != nil {
		data, contentType, err = r.client.Fetch(ctx, url)
	}
	if r.config.Strict && (errors.Is(err, ErrRemoteDisabled) || errors.Is(err, ErrBlockedURL)) {
		err = &engine.FatalError{Err: err}
	}
	return data, contentType, err
}

// assetLoader parses fonts that LoadAdditionalAsset returns.
func (r *Renderer) assetLoader(load func(context.Context, string, string) (Asset, error)) func(context.Context, string, string) (engine.Asset, error) {
	var mu sync.Mutex
	count := len(r.fonts)
	return func(ctx context.Context, code, segment string) (engine.Asset, error) {
		asset, err := load(ctx, code, segment)
		if err != nil {
			return engine.Asset{}, err
		}
		result := engine.Asset{Image: asset.Image}
		for _, f := range asset.Fonts {
			mu.Lock()
			count++
			over := r.limits.MaxFonts > 0 && count > r.limits.MaxFonts
			mu.Unlock()
			if over {
				return engine.Asset{}, &LimitError{Limit: "MaxFonts", Max: int64(r.limits.MaxFonts)}
			}
			file, err := r.parseFont(ctx, f)
			if err != nil {
				return engine.Asset{}, fmt.Errorf("font %q: %w", f.Name, err)
			}
			result.Fonts = append(result.Fonts, file)
		}
		return result, nil
	}
}

// Image draws a tree as an image.
func (r *Renderer) Image(ctx context.Context, element Element, o Options) (*image.NRGBA, *Result, error) {
	if ctx == nil {
		return nil, nil, errors.New("nil context")
	}
	if r.limits.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, r.limits.Timeout)
		defer cancel()
	}
	o.TextElements, o.KeepColors = false, false
	result, err := r.svg(ctx, element, o)
	if err != nil {
		return nil, nil, err
	}
	scale := o.Scale
	if scale == 0 {
		scale = 1
	}
	width, height := math.Ceil(result.Width*scale-1e-6), math.Ceil(result.Height*scale-1e-6)
	if width < 1 || height < 1 {
		return nil, nil, fmt.Errorf("the image is empty: it's %v by %v px", result.Width, result.Height)
	}
	if err := r.checkCanvas(width, height); err != nil {
		return nil, nil, err
	}
	img, err := raster.Render(ctx, result.SVG, raster.Options{
		Width: int(width), Height: int(height), Background: o.Background, MaxMemory: r.limits.MaxRasterMemory,
	})
	if err != nil {
		return nil, nil, err
	}
	return img, result, nil
}

// PNG draws a tree as a PNG image.
func (r *Renderer) PNG(ctx context.Context, element Element, o Options) ([]byte, error) {
	data, _, err := r.RenderPNG(ctx, element, o)
	return data, err
}

// RenderPNG is PNG, also with the SVG, the size and the warnings.
func (r *Renderer) RenderPNG(ctx context.Context, element Element, o Options) ([]byte, *Result, error) {
	img, result, err := r.Image(ctx, element, o)
	if err != nil {
		return nil, nil, err
	}
	var b bytes.Buffer
	encoder := png.Encoder{CompressionLevel: png.DefaultCompression, BufferPool: &pngBuffers}
	if err := encoder.Encode(&b, img); err != nil {
		return nil, nil, err
	}
	return b.Bytes(), result, nil
}

type pngPool struct{ pool sync.Pool }

func (p *pngPool) Get() *png.EncoderBuffer {
	b, _ := p.pool.Get().(*png.EncoderBuffer)
	return b
}
func (p *pngPool) Put(b *png.EncoderBuffer) { p.pool.Put(b) }

var pngBuffers pngPool

// Limits bounds what an input may use. A field that's 0 has the value of
// DefaultLimits, and a negative one is unlimited, except for MaxRasterMemory.
type Limits struct {
	// MaxInputBytes is the size of JSON and HTML.
	MaxInputBytes int
	// MaxDimension and MaxPixels bound the size of SVG and PNG images. For PNG
	// images, they include Options.Scale.
	MaxDimension int
	MaxPixels    int64
	// MaxNodes and MaxDepth bound the tree of elements. Lists of children count
	// as a level too, so elements with siblings can be nested half as deep.
	MaxNodes, MaxDepth int
	// MaxPropsPerNode bounds the attributes and the styles of an element.
	MaxPropsPerNode int
	// MaxTextLength is the size of all text in bytes, with that of <style>
	// elements. The text that `content` adds has the same limit again.
	MaxTextLength int
	// MaxStyleBytes is the size of all styles and attributes, except for images.
	MaxStyleBytes int
	// MaxImages is how many different images may be loaded.
	MaxImages int
	// MaxImageBytes and MaxImagePixels bound each image. The pixels are checked
	// before it's decoded.
	MaxImageBytes, MaxImagePixels int64
	// MaxSVGBytes bounds each embedded or inline SVG.
	MaxSVGBytes int
	// MaxFonts and MaxFontBytes bound the fonts, also when they're decompressed.
	MaxFonts     int
	MaxFontBytes int64
	// MaxOutputBytes is the size of the SVG.
	MaxOutputBytes int
	// MaxRasterMemory is what drawing a PNG image may allocate, in bytes, on
	// top of the image itself.
	MaxRasterMemory int64
	// MaxWarnings is how many warnings are reported.
	MaxWarnings int
	// Timeout is the time for a render, with loading its images.
	Timeout time.Duration
}

// DefaultLimits are the limits of a renderer. They leave room for large designs,
// and stop inputs that are made to exhaust a server.
func DefaultLimits() Limits {
	return Limits{
		MaxInputBytes:   10 << 20,
		MaxDimension:    16384,
		MaxPixels:       4096 * 4096,
		MaxNodes:        5000,
		MaxDepth:        100,
		MaxPropsPerNode: 500,
		MaxTextLength:   100_000,
		MaxStyleBytes:   2 << 20,
		MaxImages:       64,
		MaxImageBytes:   10 << 20,
		MaxImagePixels:  32 << 20,
		MaxSVGBytes:     2 << 20,
		MaxFonts:        64,
		MaxFontBytes:    40 << 20,
		MaxOutputBytes:  64 << 20,
		MaxRasterMemory: 512 << 20,
		MaxWarnings:     100,
		Timeout:         15 * time.Second,
	}
}

func limitOr[T int | int64 | time.Duration](v, fallback T) T {
	if v == 0 {
		return fallback
	}
	return max(v, 0)
}

// withDefaults returns limits in which 0 is unlimited.
func (l Limits) withDefaults() Limits {
	d := DefaultLimits()
	raster := l.MaxRasterMemory
	if raster <= 0 {
		raster = d.MaxRasterMemory
	}
	return Limits{
		MaxInputBytes:   limitOr(l.MaxInputBytes, d.MaxInputBytes),
		MaxDimension:    limitOr(l.MaxDimension, d.MaxDimension),
		MaxPixels:       limitOr(l.MaxPixels, d.MaxPixels),
		MaxNodes:        limitOr(l.MaxNodes, d.MaxNodes),
		MaxDepth:        limitOr(l.MaxDepth, d.MaxDepth),
		MaxPropsPerNode: limitOr(l.MaxPropsPerNode, d.MaxPropsPerNode),
		MaxTextLength:   limitOr(l.MaxTextLength, d.MaxTextLength),
		MaxStyleBytes:   limitOr(l.MaxStyleBytes, d.MaxStyleBytes),
		MaxImages:       limitOr(l.MaxImages, d.MaxImages),
		MaxImageBytes:   limitOr(l.MaxImageBytes, d.MaxImageBytes),
		MaxImagePixels:  limitOr(l.MaxImagePixels, d.MaxImagePixels),
		MaxSVGBytes:     limitOr(l.MaxSVGBytes, d.MaxSVGBytes),
		MaxFonts:        limitOr(l.MaxFonts, d.MaxFonts),
		MaxFontBytes:    limitOr(l.MaxFontBytes, d.MaxFontBytes),
		MaxOutputBytes:  limitOr(l.MaxOutputBytes, d.MaxOutputBytes),
		MaxRasterMemory: raster,
		MaxWarnings:     limitOr(l.MaxWarnings, d.MaxWarnings),
		Timeout:         limitOr(l.Timeout, d.Timeout),
	}
}

func (l Limits) engine() engine.Limits {
	return engine.Limits{
		MaxNodes: l.MaxNodes, MaxDepth: l.MaxDepth, MaxTextLength: l.MaxTextLength, MaxStyleBytes: l.MaxStyleBytes,
		MaxPropsPerNode: l.MaxPropsPerNode, MaxImageBytes: l.MaxImageBytes, MaxImagePixels: l.MaxImagePixels,
		MaxImages: l.MaxImages, MaxSVGBytes: l.MaxSVGBytes, MaxFontBytes: l.MaxFontBytes, MaxFonts: l.MaxFonts,
		MaxOutputBytes: l.MaxOutputBytes, MaxWarnings: l.MaxWarnings,
	}
}

// RemotePolicy allows images from the network. Only public addresses are
// reachable: loopback, private, link-local and cloud metadata addresses are
// blocked when connecting, after DNS resolution, and for every redirect.
type RemotePolicy struct {
	// AllowHosts are the hosts that images may come from: "example.com", or
	// "*.example.com" for its subdomains. Without it, any public host is
	// allowed, so that anyone who controls the input can make your server send
	// GET requests to any website.
	AllowHosts []string
	// AllowHTTP also allows http URLs, not only https.
	AllowHTTP bool
	// AllowPrivateNetworks allows all addresses. Never use it with untrusted
	// input.
	AllowPrivateNetworks bool
	// Timeout is for each image, 5 seconds by default.
	Timeout time.Duration
	// MaxRedirects is 3 by default. A negative value allows none.
	MaxRedirects int
}

func (p *RemotePolicy) client(l Limits) *fetch.Client {
	limit := l.MaxImageBytes
	if limit <= 0 {
		limit = math.MaxInt64 - 1
	}
	return fetch.New(fetch.Policy{
		AllowHosts: p.AllowHosts, AllowHTTP: p.AllowHTTP, AllowPrivateNetworks: p.AllowPrivateNetworks,
		Timeout: p.Timeout, MaxBytes: limit, MaxRedirects: p.MaxRedirects,
	})
}

// LimitError is returned when an input exceeds one of the Limits.
type LimitError = engine.LimitError

// NodeError is an error of an element of the input, with its path.
type NodeError = engine.NodeError

// InternalError is returned instead of panicking when an input triggers a bug.
// Please report it.
type InternalError = engine.InternalError

var (
	// ErrRemoteDisabled is returned for images from the network without
	// Config.Remote if Config.Strict is set. Otherwise, the image is left out
	// with a warning.
	ErrRemoteDisabled = errors.New("remote images are disabled, see Config.Remote")
	// ErrBlockedURL is returned for images that RemotePolicy doesn't allow if
	// Config.Strict is set. Otherwise, the image is left out with a warning.
	ErrBlockedURL = fetch.ErrBlocked
	// ErrRasterizer is returned when an image can't be drawn, e.g. because it
	// needs more than Limits.MaxRasterMemory.
	ErrRasterizer = raster.ErrRasterizer
)
