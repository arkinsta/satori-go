// SPDX-License-Identifier: MPL-2.0

// Package raster draws SVG with resvg, compiled to WebAssembly. The module has
// no imports, so it can't read files or use the network, and its memory is
// capped.
package raster

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"runtime"
	"strings"
	"sync"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"

	"github.com/arkinsta/satori-go/internal/wasm"
)

const (
	wasmPage = 64 << 10
	// keepLimit is how large the memory of a pooled instance may be.
	keepLimit = 64 << 20
)

var (
	// ErrInvalidSVG is returned when resvg can't parse the SVG.
	ErrInvalidSVG = errors.New("the rasterizer can't parse the SVG")
	// ErrRasterizer is returned when the module fails, e.g. out of memory.
	ErrRasterizer = errors.New("the rasterizer failed")
)

type host struct {
	runtime  wazero.Runtime
	compiled wazero.CompiledModule
	mu       sync.Mutex
	idle     []api.Module
}

var (
	hostsMu sync.Mutex
	hosts   = map[uint32]*host{}
)

// hostFor compiles the module, once for each memory limit.
func hostFor(pages uint32) (*host, error) {
	hostsMu.Lock()
	defer hostsMu.Unlock()
	if h := hosts[pages]; h != nil {
		return h, nil
	}
	ctx := context.Background()
	rt := wazero.NewRuntimeWithConfig(ctx, wazero.NewRuntimeConfig().
		WithMemoryLimitPages(pages).WithCloseOnContextDone(true))
	compiled, err := rt.CompileModule(ctx, wasm.Raster)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrRasterizer, err)
	}
	h := &host{runtime: rt, compiled: compiled}
	hosts[pages] = h
	return h, nil
}

func (h *host) acquire(ctx context.Context) (api.Module, error) {
	h.mu.Lock()
	if n := len(h.idle); n > 0 {
		mod := h.idle[n-1]
		h.idle = h.idle[:n-1]
		h.mu.Unlock()
		return mod, nil
	}
	h.mu.Unlock()
	mod, err := h.runtime.InstantiateModule(context.WithoutCancel(ctx), h.compiled,
		wazero.NewModuleConfig().WithName("").WithStartFunctions())
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrRasterizer, err)
	}
	return mod, nil
}

func (h *host) release(mod api.Module, ok bool) {
	if ok && mod.Memory().Size() <= keepLimit {
		h.mu.Lock()
		keep := len(h.idle) < runtime.GOMAXPROCS(0)
		if keep {
			h.idle = append(h.idle, mod)
		}
		h.mu.Unlock()
		if keep {
			return
		}
	}
	_ = mod.Close(context.Background())
}

// Options are options of Render.
type Options struct {
	Width, Height int
	Background    color.Color
	// MaxMemory caps the memory of the module, in bytes.
	MaxMemory int64
}

// Render draws an SVG, stretched to the size.
func Render(ctx context.Context, svg string, o Options) (img *image.NRGBA, err error) {
	if o.Width <= 0 || o.Height <= 0 || int64(o.Width)*int64(o.Height) > 1<<29 {
		return nil, fmt.Errorf("invalid image size %dx%d", o.Width, o.Height)
	}
	pages := uint32(min(max(o.MaxMemory, 16<<20)/wasmPage, 65535))
	h, err := hostFor(pages)
	if err != nil {
		return nil, err
	}
	mod, err := h.acquire(ctx)
	if err != nil {
		return nil, err
	}
	healthy := false
	defer func() { h.release(mod, healthy) }()

	call := func(name string, args ...uint64) (uint64, error) {
		results, err := mod.ExportedFunction(name).Call(ctx, args...)
		if err != nil {
			if cause := context.Cause(ctx); cause != nil {
				return 0, cause
			}
			// Without the stack trace of the module.
			message, _, _ := strings.Cut(err.Error(), "\n")
			return 0, fmt.Errorf("%w: %s", ErrRasterizer, message)
		}
		if len(results) == 0 {
			return 0, nil
		}
		return results[0], nil
	}
	size := o.Width * o.Height * 4
	in, err := call("sg_alloc", uint64(len(svg)))
	if err != nil {
		return nil, err
	}
	out, err := call("sg_alloc", uint64(size))
	if err != nil {
		return nil, err
	}
	if in == 0 || out == 0 || !mod.Memory().WriteString(uint32(in), svg) {
		return nil, fmt.Errorf("%w: out of memory", ErrRasterizer)
	}
	var background uint32
	if o.Background != nil {
		c := color.NRGBAModel.Convert(o.Background).(color.NRGBA)
		background = uint32(c.R)<<24 | uint32(c.G)<<16 | uint32(c.B)<<8 | uint32(c.A)
	}
	status, err := call("sg_render", in, uint64(len(svg)), uint64(o.Width), uint64(o.Height), uint64(background), out)
	if err != nil {
		return nil, err
	}
	if status == 0 {
		pixels, ok := mod.Memory().Read(uint32(out), uint32(size))
		if !ok {
			return nil, ErrRasterizer
		}
		img = image.NewNRGBA(image.Rect(0, 0, o.Width, o.Height))
		copy(img.Pix, pixels)
	}
	if _, err := call("sg_free", in, uint64(len(svg))); err != nil {
		return nil, err
	}
	if _, err := call("sg_free", out, uint64(size)); err != nil {
		return nil, err
	}
	healthy = true
	if status != 0 {
		return nil, ErrInvalidSVG
	}
	return img, nil
}
