// SPDX-License-Identifier: MPL-2.0
// Derived from Satori's src/satori.ts.

package engine

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
)

// Asset is what LoadAdditionalAsset returns: an image for an emoji, as a data
// URI or a URL, or fonts for a text.
type Asset struct {
	Image string
	Fonts []*FontFile
}

// Options are the resolved options of a render.
type Options struct {
	// Width and Height are nil to size to the content.
	Width, Height  *float64
	Fonts          []*FontFile
	EmbedFont      bool
	Debug          bool
	GraphemeImages map[string]string
	TailwindConfig *Obj
	// StyleSheet comes before those in the tree. It can be nil.
	StyleSheet       *StyleSheet
	Strict           bool
	KeepColors       bool
	PointScaleFactor float64
	ExactPerspective bool
	Legacy           LegacyOptions
	Limits           Limits
	// LoadAdditionalAsset is called for text that no font has. It may be
	// called concurrently.
	LoadAdditionalAsset func(ctx context.Context, code, segment string) (Asset, error)
	OnNodeDetected      func(DetectedNode)
	Fetch               func(ctx context.Context, url string) ([]byte, string, error)
}

// Result is a rendered SVG with its size and diagnostics.
type Result struct {
	SVG           string
	Width, Height float64
	Warnings      []Warning
}

// Render draws a tree as SVG. It never panics.
func Render(ctx context.Context, tree any, o Options) (result *Result, err error) {
	defer boundary(&err)
	if err := context.Cause(ctx); err != nil {
		return nil, err
	}
	engine, err := acquireLayoutEngine(ctx)
	if err != nil {
		return nil, err
	}
	defer engine.release()

	r := &renderer{o: o, seen: map[string]bool{}, processed: map[string]bool{}, images: map[string]string{}}
	for k, v := range o.GraphemeImages {
		r.images[k] = v
	}
	r.env = &renderEnv{
		ctx: ctx, engine: engine, limits: o.Limits, convertColors: !o.KeepColors,
		warn: r.warn, fetch: o.Fetch, images: map[string]resolvedImage{}, styleSheet: o.StyleSheet,
	}
	if !o.Strict {
		r.env.onStyleError = r.styleError
	}
	r.font = newFontLoader(r.env, o.Fonts)
	diagnose(r.env, tree, o.Fonts)
	defer r.env.prefetch(tree)()
	svg, width, height := r.render(tree)
	r.reportMissingGlyphs()
	if limit := o.Limits.MaxOutputBytes; limit > 0 && len(svg) > limit {
		return nil, &LimitError{Limit: "MaxOutputBytes", Max: int64(limit)}
	}
	return &Result{SVG: svg, Width: width, Height: height, Warnings: r.warnings}, nil
}

type renderer struct {
	env      *renderEnv
	o        Options
	font     *fontLoader
	warnings []Warning
	seen     map[string]bool
	// processed are the segments that additional assets were asked for.
	processed map[string]bool
	images    map[string]string
	// pending collects the style errors of a first pass, which container
	// queries and vertical writing modes need. The second one reports them.
	pending *[]pendingError
}

type pendingError struct {
	path string
	err  error
}

func (r *renderer) warn(w Warning) {
	key := w.Code + "\x00" + w.Message
	if r.seen[key] || r.o.Limits.MaxWarnings > 0 && len(r.warnings) >= r.o.Limits.MaxWarnings {
		return
	}
	r.seen[key] = true
	r.warnings = append(r.warnings, w)
}

func (r *renderer) styleError(err error) {
	if r.pending != nil {
		if len(*r.pending) < 1000 {
			*r.pending = append(*r.pending, pendingError{r.env.path, err})
		}
		return
	}
	r.warn(Warning{Code: "invalid-style", Path: r.env.path, Message: strings.TrimSpace(err.Error())})
}

func (r *renderer) reportMissingGlyphs() {
	missing := r.font.missingCharacters()
	if len(missing) == 0 {
		return
	}
	const most = 20
	list := make([]string, 0, most)
	for _, c := range missing[:min(most, len(missing))] {
		list = append(list, fmt.Sprintf("%q (U+%04X)", c, c))
	}
	more := ""
	if n := len(missing) - most; n > 0 {
		more = fmt.Sprintf(" and %d more", n)
	}
	r.warn(Warning{
		Code:       "missing-glyph",
		Message:    "No font has a glyph for " + strings.Join(list, ", ") + more,
		Suggestion: "Add a font that covers them to Fonts, or return one from LoadAdditionalAsset",
	})
}

type renderPass struct {
	root       *LayoutNode
	iter       *layoutIter
	containers map[int]*LayoutNode
	bounds     *paintBounds
	canvas     *canvasState
	elements   *elementReferences
}

func (r *renderer) render(tree any) (svg string, width, height float64) {
	tree = resolveRawText(tree)
	containers := &containerQueries{}
	vertical := &verticalWriting{elements: map[string]*verticalElement{}}

	var pending []pendingError
	r.pending = &pending
	p := r.layOut(tree, containers, vertical)
	r.pending = nil
	// Vertical writing modes size elements by what the first pass measured.
	vertical.sizes = getVerticalSizes(vertical)
	vertical.elements = map[string]*verticalElement{}
	if containers.queried || vertical.sizes != nil {
		// Container queries use the content box of containers.
		containers.sizes = map[int]containerSize{}
		for index, node := range p.containers {
			l := &node.layout
			containers.sizes[index] = containerSize{
				width:  node.contentWidth(),
				height: l.height - l.padding.top - l.padding.bottom - l.border.top - l.border.bottom,
			}
		}
		p = r.layOut(tree, containers, vertical)
	} else {
		for _, p := range pending {
			r.env.path = p.path
			r.styleError(p.err)
		}
		r.env.path = ""
	}

	// What's entirely outside of the image isn't drawn, unless `element()`
	// draws elements again, which can be anywhere, e.g. off the image.
	width, height = p.root.layout.width, p.root.layout.height
	p.bounds.unbounded = len(p.elements.referenced) > 0
	p.bounds.width, p.bounds.height = width, height
	content := p.iter.render(0, 0)
	content = resolveElementReferences(content, p.elements)
	if p.canvas.background != "" {
		content = xmlString("rect", obj(
			"x", 0.0, "y", 0.0, "width", width, "height", height, "fill", p.canvas.background,
		), "") + content
	}
	image := p.bounds
	if p.bounds.unbounded {
		image = nil
	}
	return svgDocument(width, height, nestClipChains(resolveBackdrops(content, image))), width, height
}

// layOut applies the stylesheets and lays out the tree.
func (r *renderer) layOut(element any, containers *containerQueries, vertical *verticalWriting) *renderPass {
	o := &r.o
	r.env.generated, r.env.parts, r.env.computed = 0, 0, 0
	// Like in browsers, invalid declarations of stylesheets are dropped.
	tree := applyStyleSheets(r.env, element, viewport{o.Width, o.Height}, styleValidation{
		getError: func(name string, value any) error {
			return getStyleError(r.env, obj(name, value), r.env.convertColors)
		},
		onError: r.styleError,
	}, containers)
	svgFilters := map[string]*Element{}
	preProcessNode(r.env, tree, svgFilters)

	optional := func(v *float64) any {
		if v == nil {
			return nil
		}
		return *v
	}
	size := func(v *float64) any {
		if v == nil || *v == 0 {
			return "auto"
		}
		return *v
	}
	// Like the initial containing block, the root element is laid out in a block
	// formatting context. In Satori 0.29, it's an item of a wrapping flex row
	// instead.
	root := newLayoutNode(LayoutStyle{
		display: "flow-root", width: size(o.Width), height: size(o.Height),
		overflowX: "hidden", overflowY: "hidden",
	})
	if o.Legacy.Display == "flex" {
		root.style.display = "flex"
		root.style.flexDirection = "row"
		root.style.flexWrap = "wrap"
		root.style.alignItems = "flex-start"
		root.style.alignContent = "flex-start"
		root.style.justifyContent = "flex-start"
	}

	scale := toLayoutScale(o.PointScaleFactor)
	var fixedElements []*fixedElement
	p := &renderPass{
		root: root, containers: map[int]*LayoutNode{}, bounds: &paintBounds{}, canvas: &canvasState{},
		elements: &elementReferences{
			nodes: map[string]*LayoutNode{}, referenced: map[string]bool{}, positions: map[string][2]float64{},
		},
	}
	inherited := rootStyle.Clone()
	inherited.Set("_viewportWidth", optional(o.Width))
	inherited.Set("_viewportHeight", optional(o.Height))
	origin := func() *fixedContainingBlock { return &fixedContainingBlock{node: root, offset: &offset{}} }
	p.iter = layout(tree, &layoutContext{
		env:                     r.env,
		id:                      "id",
		parentStyle:             obj(),
		inheritedStyle:          inherited,
		parent:                  root,
		font:                    r.font,
		embedFont:               o.EmbedFont,
		debug:                   o.Debug,
		graphemeImages:          r.images,
		canLoadAdditionalAssets: o.LoadAdditionalAsset != nil,
		getTwStyles: getTw(o.Width, o.Height, o.TailwindConfig, func(class string) {
			r.warn(Warning{Code: "unknown-tailwind-class", Message: fmt.Sprintf("Unknown Tailwind class %q", class), Suggestion: "Satori has a subset of Tailwind. Use a style for the rest"})
		}),
		onNodeDetected:   o.OnNodeDetected,
		pointScaleFactor: o.PointScaleFactor,
		legacy:           o.Legacy,
		exactPerspective: o.ExactPerspective,
		// Fixed elements are positioned relative to the viewport by default.
		fixedContainingBlock: origin(),
		counters:             newCounters(),
		// Sticky elements stick to the viewport by default.
		parentBox:  &positionedBox{node: root, offset: &offset{}},
		scrollport: &positionedBox{node: root, offset: &offset{}},
		// So are absolutely positioned ones without a positioned ancestor.
		absoluteContainingBlock: origin(),
		fixedElements:           &fixedElements,
		paintBounds:             p.bounds,
		svgFilters:              svgFilters,
		canvas:                  p.canvas,
		floats:                  &floatsState{},
		formattingContext:       "root",
		containers:              p.containers,
		vertical:                vertical,
		outlines:                map[string]string{},
		elements:                p.elements,
		computeLayout: func(node *LayoutNode, width, height any) {
			r.env.engine.computeLayout(node, width, height, scale)
		},
	})
	if o.LoadAdditionalAsset != nil && len(p.iter.missing) > 0 {
		r.loadAssets(p.iter.missing)
	}
	p.iter.prepare()
	compute := func() { r.env.engine.computeLayout(root, optional(o.Width), optional(o.Height), scale) }
	compute()
	// The static position of a fixed element depends on its size.
	if sizeStaticPositionPlaceholders(fixedElements) {
		compute()
	}
	return p
}

type languageSegment struct{ code, segment string }

// languageSegments groups the missing segments by language, with every
// character once.
func languageSegments(missing []missingSegment) []languageSegment {
	words := obj()
	for _, m := range missing {
		code := strings.Join(detectLanguageCode(m.word, m.locale), "|")
		b, _ := words.Get(code).(*strings.Builder)
		if b == nil {
			b = &strings.Builder{}
			words.Set(code, b)
		}
		b.WriteString(m.word)
	}
	var segments []languageSegment
	for _, code := range words.Keys() {
		seen := map[string]bool{}
		var unique []string
		for _, g := range segmentGraphemes(words.Get(code).(*strings.Builder).String()) {
			if !seen[g] {
				seen[g] = true
				unique = append(unique, g)
			}
		}
		if code == "emoji" {
			for _, g := range unique {
				segments = append(segments, languageSegment{code, g})
			}
		} else {
			segments = append(segments, languageSegment{code, strings.Join(unique, "")})
		}
	}
	return segments
}

// loadAssets asks for the fonts and images of text that no font has. Requests
// are concurrent, but the results are added in order, so the output doesn't
// depend on their timing.
func (r *renderer) loadAssets(missing []missingSegment) {
	const maxAssetRequests = 500
	var segments []languageSegment
	for _, s := range languageSegments(missing) {
		key := s.code + "_" + s.segment
		if !r.processed[key] && len(r.processed) < maxAssetRequests {
			r.processed[key] = true
			segments = append(segments, s)
		}
	}
	assets := make([]Asset, len(segments))
	errs := make([]error, len(segments))
	var wg sync.WaitGroup
	slots := make(chan struct{}, 8)
	for i, s := range segments {
		wg.Add(1)
		slots <- struct{}{}
		go func() {
			defer func() {
				if p := recover(); p != nil {
					errs[i] = fmt.Errorf("LoadAdditionalAsset panicked: %v", p)
				}
				<-slots
				wg.Done()
			}()
			assets[i], errs[i] = r.o.LoadAdditionalAsset(r.env.ctx, s.code, s.segment)
		}()
	}
	wg.Wait()
	var fonts []*FontFile
	for i, asset := range assets {
		if err := errs[i]; err != nil {
			if cause := context.Cause(r.env.ctx); cause != nil {
				abort(cause)
			}
			if r.o.Strict {
				abort(fmt.Errorf("load asset for %q (%s): %w", segments[i].segment, segments[i].code, err))
			}
			r.warn(Warning{Code: "asset-error", Message: fmt.Sprintf("Loading an asset for %q (%s) failed: %v", segments[i].segment, segments[i].code, err)})
			continue
		}
		if asset.Image != "" {
			r.images[segments[i].segment] = asset.Image
		}
		fonts = append(fonts, asset.Fonts...)
	}
	if len(fonts) > 0 {
		r.font.addFonts(fonts)
	}
}

// ParseFont parses a font once, so that it can be reused by many renders.
func ParseFont(ctx context.Context, f *FontFile, maxBytes int64) (err error) {
	defer boundary(&err)
	if len(f.Data) == 0 {
		return errors.New("the font has no data")
	}
	if maxBytes > 0 && int64(len(f.Data)) > maxBytes {
		return &LimitError{Limit: "MaxFontBytes", Max: maxBytes}
	}
	if f.Lang != "" && !isValidLocale(f.Lang) {
		return fmt.Errorf("invalid language %q, it must be one of %s", f.Lang, strings.Join(locales, ", "))
	}
	engine, err := acquireLayoutEngine(ctx)
	if err != nil {
		return err
	}
	defer engine.release()
	limit := maxBytes
	if limit <= 0 {
		limit = math.MaxInt64
	}
	f.parsed, err = parseFontFile(engine, f.Data, limit)
	if err != nil {
		return err
	}
	family, weight, style := describeFont(f.parsed.data)
	if f.Name == "" {
		f.Name = family
	}
	if f.Name == "" {
		return errors.New("the font doesn't have a name, so one must be set")
	}
	if f.Describe {
		if f.Weight == 0 {
			f.Weight = weight
		}
		if f.Style == "" {
			f.Style = style
		}
	}
	return nil
}
