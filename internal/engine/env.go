// SPDX-License-Identifier: MPL-2.0

package engine

import "context"

// renderEnv is what a single render shares: its context, limits and engine.
type renderEnv struct {
	ctx           context.Context
	engine        *layoutEngine
	limits        Limits
	convertColors bool
	// onStyleError is nil when invalid styles fail the render.
	onStyleError func(error)
	// styleSheet is applied before those in the tree. It can be nil.
	styleSheet *StyleSheet
	// warn reports something that's probably a mistake, at most once per message.
	warn func(Warning)
	// fetch loads a remote image, or fails when that's not allowed.
	fetch func(ctx context.Context, url string) (data []byte, contentType string, err error)
	// images caches resolved images by their source.
	images map[string]resolvedImage
	// downloads are the images that prefetch loads.
	downloads map[string]*download
	ticks     int
	// generated and parts are the size of the text that stylesheets add, and its
	// number of pieces, see charge.
	generated, parts int
	// computed is how many properties the elements have, with inherited ones.
	computed int
	// path is of the element whose styles are being computed, for warnings.
	path string
}

// maxComputedProperties is enough for thousands of elements that inherit
// hundreds of custom properties.
const maxComputedProperties = 2_000_000

// tick aborts the render if its context is done. Call it in loops whose length
// depends on the input.
func (e *renderEnv) tick() {
	if e == nil || e.ctx == nil {
		return
	}
	e.ticks++
	if e.ticks&63 != 0 {
		return
	}
	if err := context.Cause(e.ctx); err != nil {
		abort(err)
	}
}

// charge counts a piece of generated text against the limits of the input. A
// short stylesheet can add a long text to every element.
func (e *renderEnv) charge(size int, path string) {
	e.tick()
	e.generated += size
	e.parts++
	if limit := e.limits.MaxTextLength; limit > 0 && e.generated > limit {
		abort(&LimitError{Limit: "MaxTextLength", Max: int64(limit), Path: path})
	}
	if limit := e.limits.MaxNodes; limit > 0 && e.parts > limit {
		abort(&LimitError{Limit: "MaxNodes", Max: int64(limit), Path: path})
	}
}

// Limits bounds what a render may use. See the public package for defaults.
type Limits struct {
	MaxNodes        int
	MaxDepth        int
	MaxTextLength   int
	MaxStyleBytes   int
	MaxPropsPerNode int
	MaxImageBytes   int64
	MaxImagePixels  int64
	MaxImages       int
	MaxSVGBytes     int
	MaxFontBytes    int64
	MaxFonts        int
	MaxOutputBytes  int
	MaxWarnings     int
}

// Warning is a diagnostic that doesn't fail the render.
type Warning struct {
	Code       string
	Message    string
	Path       string
	Property   string
	Suggestion string
}

// LegacyOptions restores defaults of older versions of Satori. Empty values are
// the current defaults. See src/legacy-compatibility.ts.
type LegacyOptions struct {
	Display, BoxSizing, Position, BorderStyle string
	FlexShrinkZero, MinSizeZero               bool
	AlignContent, SVGSize, SVGAspectRatio     string
}
