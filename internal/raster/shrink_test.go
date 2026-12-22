// SPDX-License-Identifier: MPL-2.0

package raster

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"
	"time"

	"github.com/arkinsta/satori-go/internal/slow"
)

func drawImage(t *testing.T, uri, attributes string, size int) *image.NRGBA {
	t.Helper()
	svg := fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d"><image href="%s" preserveAspectRatio="none" %s/></svg>`, size, size, uri, attributes)
	img, err := Render(context.Background(), svg, Options{Width: size, Height: size, MaxMemory: 512 << 20})
	if err != nil {
		t.Fatal(err)
	}
	return img
}

func pngURI(t *testing.T, img image.Image) string {
	t.Helper()
	var data bytes.Buffer
	if err := png.Encode(&data, img); err != nil {
		t.Fatal(err)
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(data.Bytes())
}

// TestShrink checks that all pixels of an image count when it gets smaller.
func TestShrink(t *testing.T) {
	// Lines of one pixel, of which a tenth is black.
	lines := image.NewNRGBA(image.Rect(0, 0, 1000, 1000))
	for i := range lines.Pix {
		lines.Pix[i] = 255
	}
	for y := range 1000 {
		for x := 0; x < 1000; x += 10 {
			lines.SetNRGBA(x, y, color.NRGBA{0, 0, 0, 255})
		}
	}
	uri := pngURI(t, lines)
	near := func(got uint8, want int) bool { return int(got) >= want-6 && int(got) <= want+6 }
	for name, attributes := range map[string]string{
		"plain":    `width="100" height="100"`,
		"turned":   `width="100" height="100" transform="rotate(90 50 50)"`,
		"slanted":  `width="100" height="100" transform="rotate(30 50 50)"`,
		"mirrored": `width="100" height="100" transform="translate(100 0) scale(-1 1)"`,
		"flat":     `width="100" height="1000"`,
		"nested":   `width="1000" height="1000" transform="scale(.1)"`,
	} {
		img := drawImage(t, uri, attributes, 100)
		for _, p := range [][2]int{{50, 50}, {43, 61}, {57, 38}, {35, 47}} {
			if c := img.NRGBAAt(p[0], p[1]); !near(c.R, 229) || c.A != 255 {
				t.Errorf("%s: %v at %v", name, c, p)
			}
		}
	}
	// Pixel art stays sharp.
	img := drawImage(t, uri, `width="100" height="100" image-rendering="pixelated" style="image-rendering:pixelated"`, 100)
	if c := img.NRGBAAt(50, 50); c.R != 0 && c.R != 255 {
		t.Errorf("pixelated: %v", c)
	}

	// Transparent pixels have no color.
	halves := image.NewNRGBA(image.Rect(0, 0, 400, 400))
	for y := range 400 {
		for x := range 400 {
			if x%2 == 0 {
				halves.SetNRGBA(x, y, color.NRGBA{255, 0, 0, 255})
			} else {
				halves.SetNRGBA(x, y, color.NRGBA{0, 255, 0, 0})
			}
		}
	}
	if c := drawImage(t, pngURI(t, halves), `width="50" height="50"`, 50).NRGBAAt(25, 25); c.R != 255 || c.G != 0 || !near(c.A, 128) {
		t.Errorf("transparent: %v", c)
	}

	// The edges and the place stay the same.
	corner := image.NewNRGBA(image.Rect(0, 0, 333, 777))
	for y := range 777 {
		for x := range 333 {
			c := color.NRGBA{0, 0, 255, 255}
			if x < 333/2 && y < 777/2 {
				c = color.NRGBA{255, 0, 0, 255}
			}
			corner.SetNRGBA(x, y, c)
		}
	}
	img = drawImage(t, pngURI(t, corner), `x="10" y="20" width="60" height="70"`, 100)
	for p, want := range map[[2]int]color.NRGBA{
		{9, 50}: {}, {70, 50}: {}, {50, 19}: {}, {50, 90}: {},
		{10, 20}: {255, 0, 0, 255}, {37, 52}: {255, 0, 0, 255}, {42, 52}: {0, 0, 255, 255}, {37, 58}: {0, 0, 255, 255}, {69, 89}: {0, 0, 255, 255},
	} {
		if got := img.NRGBAAt(p[0], p[1]); got != want {
			t.Errorf("%v at %v, want %v", got, p, want)
		}
	}

	// Sizes below a pixel don't fail.
	drawImage(t, uri, `width=".001" height="1"`, 10)
	drawImage(t, uri, `width="5" height="5" transform="scale(0 1)"`, 10)
}

// TestShrinkLarge draws the largest image that the default limits allow.
func TestShrinkLarge(t *testing.T) {
	photo := image.NewYCbCr(image.Rect(0, 0, 8192, 4096), image.YCbCrSubsampleRatio420)
	for i := range photo.Y {
		photo.Y[i] = uint8(i * 7)
	}
	var data bytes.Buffer
	if err := jpeg.Encode(&data, photo, nil); err != nil {
		t.Fatal(err)
	}
	uri := "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(data.Bytes())
	drawImage(t, uri, `width="1" height="1"`, 1) // Compiles the module.
	start := time.Now()
	drawImage(t, uri, `width="600" height="300"`, 600)
	d := time.Since(start)
	if d > 5*time.Second*slow.Factor {
		t.Errorf("took %v", d)
	}
	t.Log(d)
}
