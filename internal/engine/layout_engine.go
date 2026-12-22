// SPDX-License-Identifier: MPL-2.0
// Derived from Satori's src/layout-engine/index.ts.

package engine

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"runtime"
	"sync"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"

	"github.com/arkinsta/satori-go/internal/wasm"
)

const (
	wasmPage = 64 << 10
	// layoutMemoryLimit bounds the memory of an instance, with its fonts.
	layoutMemoryLimit = 512 << 20
	// layoutKeepLimit is how large the memory of a pooled instance may be.
	// WebAssembly memory never shrinks.
	layoutKeepLimit = 96 << 20
	// layoutFontBudget is how many bytes of fonts an instance keeps loaded.
	layoutFontBudget = 48 << 20
	// layoutOutputStride is the number of f32s returned for each node.
	layoutOutputStride = 16
	// maxNestedLayouts bounds layouts within layouts, i.e. inline-blocks in
	// inline-blocks.
	maxNestedLayouts = 64
)

// layoutHost compiles the module once for the process.
type layoutHost struct {
	runtime  wazero.Runtime
	compiled wazero.CompiledModule
	mu       sync.Mutex
	idle     []*layoutEngine
}

var sharedLayoutHost = sync.OnceValues(newLayoutHost)

func newLayoutHost() (*layoutHost, error) {
	ctx := context.Background()
	rt := wazero.NewRuntimeWithConfig(ctx, wazero.NewRuntimeConfig().
		WithMemoryLimitPages(layoutMemoryLimit/wasmPage).
		WithCloseOnContextDone(true))
	_, err := rt.NewHostModuleBuilder("env").
		NewFunctionBuilder().WithFunc(hostMeasure).Export("sg_measure").
		NewFunctionBuilder().WithFunc(hostResolveCalc).Export("sg_resolve_calc").
		Instantiate(ctx)
	if err != nil {
		return nil, fmt.Errorf("layout engine: %w", err)
	}
	compiled, err := rt.CompileModule(ctx, wasm.Layout)
	if err != nil {
		return nil, fmt.Errorf("layout engine: %w", err)
	}
	return &layoutHost{runtime: rt, compiled: compiled}, nil
}

// layoutEngine is an instance of the layout module. It's used by one render at
// a time.
type layoutEngine struct {
	mod       api.Module
	ctx       context.Context
	fonts     map[uint64]*engineFont
	fontBytes int
	clock     uint64
	trees     []*engineTree
	broken    bool
	// err is what a callback threw, to throw it again outside of the module.
	err any
	// levels are the exported functions for each depth of nested layouts. An
	// api.Function can't be called again while it runs.
	levels [][]api.Function
}

type engineFunc int

const (
	fnAlloc engineFunc = iota
	fnFree
	fnCompute
	fnParseCSS
	fnDecodeWOFF2
	fnFontNew
	fnFontFree
	fnFontShape
)

var engineFuncNames = [...]string{
	fnAlloc: "sg_alloc", fnFree: "sg_free", fnCompute: "sg_compute",
	fnParseCSS: "sg_parse_css", fnDecodeWOFF2: "sg_decode_woff2",
	fnFontNew: "sg_font_new", fnFontFree: "sg_font_free", fnFontShape: "sg_font_shape",
}

type engineFont struct {
	handle uint32
	size   int
	used   uint64
}

type engineTree struct {
	nodes []*LayoutNode
	calcs []func(float64) float64
	scale float64
}

type layoutEngineKey struct{}

// acquireLayoutEngine takes an instance from the pool, or makes one.
func acquireLayoutEngine(ctx context.Context) (*layoutEngine, error) {
	host, err := sharedLayoutHost()
	if err != nil {
		return nil, err
	}
	var e *layoutEngine
	host.mu.Lock()
	if n := len(host.idle); n > 0 {
		e = host.idle[n-1]
		host.idle = host.idle[:n-1]
	}
	host.mu.Unlock()
	if e == nil {
		// The instance outlives the context of this render.
		mod, err := host.runtime.InstantiateModule(context.WithoutCancel(ctx), host.compiled,
			wazero.NewModuleConfig().WithName("").WithStartFunctions())
		if err != nil {
			return nil, fmt.Errorf("layout engine: %w", err)
		}
		e = &layoutEngine{mod: mod, fonts: map[uint64]*engineFont{}}
	}
	e.ctx = context.WithValue(ctx, layoutEngineKey{}, e)
	return e, nil
}

// release returns the instance to the pool, or closes it when it failed or
// grew too much.
func (e *layoutEngine) release() {
	e.trees, e.err, e.ctx = nil, nil, nil
	host, err := sharedLayoutHost()
	if err != nil {
		return
	}
	if !e.broken && e.mod.Memory().Size() <= layoutKeepLimit {
		host.mu.Lock()
		keep := len(host.idle) < runtime.GOMAXPROCS(0)
		if keep {
			host.idle = append(host.idle, e)
		}
		host.mu.Unlock()
		if keep {
			return
		}
	}
	_ = e.mod.Close(context.Background())
}

var errLayoutEngine = errors.New("layout engine failed")

// call calls an exported function. When the module traps, e.g. out of memory,
// its state is unknown, so the instance is discarded and the render aborted.
func (e *layoutEngine) call(fn engineFunc, args ...uint64) uint64 {
	if e.broken {
		abort(errLayoutEngine)
	}
	level := len(e.trees)
	for len(e.levels) <= level {
		e.levels = append(e.levels, make([]api.Function, len(engineFuncNames)))
	}
	f := e.levels[level][fn]
	if f == nil {
		f = e.mod.ExportedFunction(engineFuncNames[fn])
		e.levels[level][fn] = f
	}
	results, err := f.Call(e.ctx, args...)
	if err != nil {
		e.broken = true
		if cause := context.Cause(e.ctx); cause != nil {
			abort(cause)
		}
		abort(fmt.Errorf("%w: %w", errLayoutEngine, err))
	}
	if len(results) == 0 {
		return 0
	}
	return results[0]
}

// give copies data into the module. The caller frees it.
func (e *layoutEngine) give(data []byte) uint64 {
	p := e.call(fnAlloc, uint64(len(data)))
	if p == 0 || !e.mod.Memory().Write(uint32(p), data) {
		e.broken = true
		abort(fmt.Errorf("%w: out of memory", errLayoutEngine))
	}
	return p
}

func (e *layoutEngine) drop(p uint64, size int) { e.call(fnFree, p, uint64(size)) }

// take copies a returned buffer out of the module and frees it. It returns nil
// for 0.
func (e *layoutEngine) take(packed uint64) []byte {
	if packed == 0 {
		return nil
	}
	p, size := uint32(packed>>32), uint32(packed)
	view, ok := e.mod.Memory().Read(p, size)
	if !ok {
		e.broken = true
		abort(errLayoutEngine)
	}
	data := append(make([]byte, 0, size), view...)
	e.drop(uint64(p), int(size))
	return data
}

// parseCSS returns the JSON of a parsed stylesheet, see wasm/layout/src/css.rs.
func (e *layoutEngine) parseCSS(css string) string {
	p := e.give([]byte(css))
	out := e.take(e.call(fnParseCSS, p, uint64(len(css))))
	e.drop(p, len(css))
	return string(out)
}

// decodeWOFF2 returns nil if the font can't be decoded.
func (e *layoutEngine) decodeWOFF2(data []byte) []byte {
	p := e.give(data)
	out := e.take(e.call(fnDecodeWOFF2, p, uint64(len(data))))
	e.drop(p, len(data))
	return out
}

// shapedGlyph is a glyph positioned in font units. cl is the byte index of its
// cluster.
type shapedGlyph struct {
	g, cl          int
	ax, ay, dx, dy float64
}

func (e *layoutEngine) loadFont(font *parsedFont) uint32 {
	e.clock++
	if f := e.fonts[font.id]; f != nil {
		f.used = e.clock
		return f.handle
	}
	for len(e.fonts) > 0 && e.fontBytes+len(font.data) > layoutFontBudget {
		var oldest uint64
		for id, f := range e.fonts {
			if o := e.fonts[oldest]; o == nil || f.used < o.used {
				oldest = id
			}
		}
		f := e.fonts[oldest]
		e.call(fnFontFree, uint64(f.handle))
		e.fontBytes -= f.size
		delete(e.fonts, oldest)
	}
	p := e.give(font.data)
	handle := uint32(e.call(fnFontNew, p, uint64(len(font.data))))
	e.drop(p, len(font.data))
	if handle != 0 {
		e.fonts[font.id] = &engineFont{handle: handle, size: len(font.data), used: e.clock}
		e.fontBytes += len(font.data)
	}
	return handle
}

// shape shapes text with the features of a font-feature-settings value.
// direction is "" to guess it, "ltr" or "rtl". It returns nil on failure.
func (e *layoutEngine) shape(font *parsedFont, text, features, direction string) []shapedGlyph {
	if text == "" {
		return nil
	}
	handle := e.loadFont(font)
	if handle == 0 {
		throw("Invalid font data")
	}
	p := e.give([]byte(text))
	var fp uint64
	if features != "" {
		fp = e.give([]byte(features))
	}
	dir := map[string]uint64{"ltr": 1, "rtl": 2}[direction]
	out := e.take(e.call(fnFontShape, uint64(handle), p, uint64(len(text)), fp, uint64(len(features)), dir))
	e.drop(p, len(text))
	if features != "" {
		e.drop(fp, len(features))
	}
	if len(out) == 0 {
		return nil
	}
	glyphs := make([]shapedGlyph, len(out)/24)
	for i := range glyphs {
		at := func(n int) int { return int(int32(binary.LittleEndian.Uint32(out[i*24+n*4:]))) }
		glyphs[i] = shapedGlyph{
			g: at(0), cl: at(1),
			ax: float64(at(2)), ay: float64(at(3)),
			dx: float64(at(4)), dy: float64(at(5)),
		}
	}
	return glyphs
}

func engineFrom(ctx context.Context) *layoutEngine {
	e, _ := ctx.Value(layoutEngineKey{}).(*layoutEngine)
	return e
}

// guard runs a callback of the module. Panics must not unwind through it, so
// they're kept and thrown again by computeLayout.
func (e *layoutEngine) guard(f func()) (ok bool) {
	defer func() {
		if r := recover(); r != nil {
			e.err = r
			ok = false
		}
	}()
	f()
	return true
}

func hostResolveCalc(ctx context.Context, _ api.Module, index uint32, basis float32) (value float32) {
	e := engineFrom(ctx)
	if e == nil || len(e.trees) == 0 || e.err != nil {
		return 0
	}
	t := e.trees[len(e.trees)-1]
	if int(index) >= len(t.calcs) {
		return 0
	}
	e.guard(func() { value = float32(t.calcs[index](float64(basis)/t.scale) * t.scale) })
	return value
}

func hostMeasure(ctx context.Context, mod api.Module, index uint32,
	knownWidth, knownHeight, availableWidth, availableHeight float32,
	exclusions, exclusionsLen, out uint32,
) uint32 {
	e := engineFrom(ctx)
	if e == nil || len(e.trees) == 0 || e.err != nil {
		return 1
	}
	t := e.trees[len(e.trees)-1]
	if int(index) >= len(t.nodes) || t.nodes[index].measure == nil {
		return 1
	}
	// Measuring may call the module again, so the floats are read first.
	var floats []floatExclusion
	if exclusionsLen >= 4 {
		data, ok := mod.Memory().Read(exclusions, exclusionsLen*4)
		if !ok {
			return 1
		}
		at := func(i int) float64 {
			return float64(math.Float32frombits(binary.LittleEndian.Uint32(data[i*4:]))) / t.scale
		}
		for i := 0; i+3 < int(exclusionsLen); i += 4 {
			floats = append(floats, floatExclusion{at(i), at(i + 1), at(i + 2), at(i + 3)})
		}
	}
	width, height := float64(knownWidth), float64(knownHeight)
	unknownWidth := width != width
	if unknownWidth {
		width = max(0, float64(availableWidth))
	}
	if height != height {
		height = float64(availableHeight)
		if height < 0 {
			height = math.NaN()
		}
	}
	var r measureResult
	if !e.guard(func() {
		r = t.nodes[index].measure(width/t.scale, height/t.scale, floats, unknownWidth && availableWidth < 0)
	}) {
		return 1
	}
	var buf [16]byte
	put := func(i int, v float64) {
		binary.LittleEndian.PutUint32(buf[i*4:], math.Float32bits(float32(v*t.scale)))
	}
	baseline := func(v *float64) float64 {
		if v == nil {
			return math.NaN()
		}
		return *v
	}
	put(0, r.width)
	put(1, r.height)
	put(2, baseline(r.firstBaseline))
	put(3, baseline(r.lastBaseline))
	if !mod.Memory().Write(out, buf[:]) {
		return 1
	}
	return 0
}

// computeLayout lays out a tree and sets the layout of every node. width is
// nil to size to the content, a float64, or "min-content"; height is nil or a
// float64. Layouts are rounded to multiples of 1/pointScaleFactor px, or not
// with 0.
func (e *layoutEngine) computeLayout(root *LayoutNode, width, height any, pointScaleFactor float64) {
	if len(e.trees) >= maxNestedLayouts {
		throw("Inline layouts are nested too deeply")
	}
	scale := pointScaleFactor
	if scale == 0 {
		scale = 1
	}
	enc := encodeTree(root, scale)
	available := func(v any) uint64 {
		switch v := v.(type) {
		case float64:
			return api.EncodeF32(float32(v * scale))
		case string:
			return api.EncodeF32(-1)
		}
		return api.EncodeF32(float32(math.Inf(1)))
	}
	data := make([]byte, len(enc.data)*4)
	for i, v := range enc.data {
		binary.LittleEndian.PutUint32(data[i*4:], math.Float32bits(float32(v)))
	}
	p := e.give(data)
	depth := len(e.trees)
	e.trees = append(e.trees, &engineTree{enc.nodes, enc.calcs, scale})
	packed := e.call(fnCompute, p, uint64(len(enc.data)), available(width), available(height))
	e.trees = e.trees[:depth]
	out := e.take(packed)
	e.drop(p, len(data))
	if r := e.err; r != nil {
		e.err = nil
		panic(r)
	}
	if len(out) != len(enc.nodes)*layoutOutputStride*4 {
		e.broken = true
		abort(errLayoutEngine)
	}
	for i, node := range enc.nodes {
		at := func(n int) float64 {
			return float64(math.Float32frombits(binary.LittleEndian.Uint32(out[(i*layoutOutputStride+n)*4:]))) / scale
		}
		side := func(n int) edges { return edges{at(n), at(n + 1), at(n + 2), at(n + 3)} }
		node.layout = computedLayout{
			left: at(0), top: at(1), width: at(2), height: at(3),
			padding: side(4), border: side(8), margin: side(12),
		}
	}
	if pointScaleFactor != 0 {
		roundLayouts(enc.nodes, enc.childIndices, scale)
	}
	for _, node := range enc.contents {
		node.layout = computedLayout{}
	}
}

// roundLayouts rounds boxes to multiples of 1/scale px. Edges are rounded in
// absolute coordinates, so adjacent boxes stay adjacent. The size of measured
// leaves, e.g. text, is rounded up, so that the text still fits.
func roundLayouts(nodes []*LayoutNode, childIndices [][]int, scale float64) {
	// Absorb floating point errors before rounding up.
	round := func(v float64) float64 { return jsRound(v*scale) / scale }
	ceil := func(v float64) float64 { return math.Ceil(float64(v*scale)-1e-3) / scale }
	var visit func(index int, parentLeft, parentTop, roundedParentLeft, roundedParentTop float64)
	visit = func(index int, parentLeft, parentTop, roundedParentLeft, roundedParentTop float64) {
		node := nodes[index]
		l := &node.layout
		left, top := parentLeft+l.left, parentTop+l.top
		roundedLeft, roundedTop := round(left), round(top)
		var right, bottom float64
		if node.measure != nil {
			right, bottom = roundedLeft+ceil(l.width), roundedTop+ceil(l.height)
		} else {
			right, bottom = round(left+l.width), round(top+l.height)
		}
		l.left, l.top = roundedLeft-roundedParentLeft, roundedTop-roundedParentTop
		l.width, l.height = right-roundedLeft, bottom-roundedTop
		for _, child := range childIndices[index] {
			visit(child, left, top, roundedLeft, roundedTop)
		}
	}
	visit(0, 0, 0, 0, 0)
}
