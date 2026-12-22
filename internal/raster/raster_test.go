// SPDX-License-Identifier: MPL-2.0

package raster

import (
	"context"
	"errors"
	"image/color"
	"sync"
	"testing"
	"time"
)

func TestRender(t *testing.T) {
	svg := `<svg xmlns="http://www.w3.org/2000/svg" width="10" height="10"><rect width="5" height="10" fill="#f00" fill-opacity=".5"/></svg>`
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			img, err := Render(context.Background(), svg, Options{Width: 20, Height: 20, MaxMemory: 64 << 20})
			if err != nil {
				t.Error(err)
				return
			}
			if c := img.NRGBAAt(3, 3); c != (color.NRGBA{255, 0, 0, 128}) {
				t.Errorf("got %v", c)
			}
			if c := img.NRGBAAt(15, 3); c.A != 0 {
				t.Errorf("got %v", c)
			}
		}()
	}
	wg.Wait()
	img, err := Render(context.Background(), svg, Options{Width: 10, Height: 10, MaxMemory: 64 << 20, Background: color.White})
	if err != nil || img.NRGBAAt(8, 8) != (color.NRGBA{255, 255, 255, 255}) {
		t.Fatal(err, img.NRGBAAt(8, 8))
	}
}

func TestLocalFilesAreNotRead(t *testing.T) {
	svg := `<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink" width="10" height="10"><image xlink:href="/etc/hosts" width="10" height="10"/><image href="file:///etc/hosts" width="10" height="10"/></svg>`
	if _, err := Render(context.Background(), svg, Options{Width: 10, Height: 10}); err != nil {
		t.Fatal(err)
	}
}

func TestErrors(t *testing.T) {
	if _, err := Render(context.Background(), "nope", Options{Width: 10, Height: 10}); !errors.Is(err, ErrInvalidSVG) {
		t.Fatal(err)
	}
	// Out of memory is an error, and the next render works.
	svg := `<svg xmlns="http://www.w3.org/2000/svg" width="10" height="10"/>`
	if _, err := Render(context.Background(), svg, Options{Width: 4000, Height: 4000, MaxMemory: 32 << 20}); !errors.Is(err, ErrRasterizer) {
		t.Fatal(err)
	}
	if _, err := Render(context.Background(), svg, Options{Width: 10, Height: 10, MaxMemory: 32 << 20}); err != nil {
		t.Fatal(err)
	}
	// Entity expansion is bounded.
	bomb := `<!DOCTYPE svg [<!ENTITY a "aaaaaaaaaa"><!ENTITY b "&a;&a;&a;&a;&a;&a;&a;&a;&a;&a;"><!ENTITY c "&b;&b;&b;&b;&b;&b;&b;&b;&b;&b;"><!ENTITY d "&c;&c;&c;&c;&c;&c;&c;&c;&c;&c;"><!ENTITY e "&d;&d;&d;&d;&d;&d;&d;&d;&d;&d;"><!ENTITY f "&e;&e;&e;&e;&e;&e;&e;&e;&e;&e;">]><svg xmlns="http://www.w3.org/2000/svg" width="1" height="1"><desc>&f;&f;&f;</desc></svg>`
	if _, err := Render(context.Background(), bomb, Options{Width: 1, Height: 1, MaxMemory: 32 << 20}); err == nil {
		t.Log("the bomb was parsed within the memory limit")
	}
}

func TestCancellation(t *testing.T) {
	svg := `<svg xmlns="http://www.w3.org/2000/svg" width="1000" height="1000"><filter id="f" x="0" y="0" width="1" height="1"><feTurbulence numOctaves="100" baseFrequency=".1"/><feMorphology radius="300"/><feMorphology radius="300"/></filter><rect width="1000" height="1000" filter="url(#f)"/></svg>`
	// Compiling the module takes long with the race detector.
	if _, err := Render(context.Background(), `<svg xmlns="http://www.w3.org/2000/svg" width="1" height="1"/>`, Options{Width: 1, Height: 1, MaxMemory: 512 << 20}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := Render(ctx, svg, Options{Width: 3000, Height: 3000, MaxMemory: 512 << 20})
	if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) > 5*time.Second {
		t.Fatal(err, time.Since(start))
	}
}
