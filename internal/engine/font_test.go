// SPDX-License-Identifier: MPL-2.0

package engine

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
)

// The fixtures were recorded with the original. With SATORI_FONT_FIXTURES, a
// folder of more of them is used too, with SATORI_FONT_DIRS for their fonts.

func fontFixtures(t *testing.T, name string, value any) bool {
	t.Helper()
	data, err := os.ReadFile(name)
	if os.IsNotExist(err) {
		return false
	}
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, value); err != nil {
		t.Fatal(err)
	}
	return true
}

func fontFixtureFiles(name, extra string) []string {
	files := []string{filepath.Join("testdata", name)}
	if dir := os.Getenv("SATORI_FONT_FIXTURES"); dir != "" {
		files = append(files, filepath.Join(dir, extra))
	}
	return files
}

func fontTestData(t testing.TB, name string) []byte {
	t.Helper()
	for _, dir := range append([]string{filepath.Join("testdata", "fonts")}, filepath.SplitList(os.Getenv("SATORI_FONT_DIRS"))...) {
		if data, err := os.ReadFile(filepath.Join(dir, name)); err == nil {
			return data
		}
	}
	t.Fatalf("no font %q", name)
	return nil
}

func fontSHA(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func TestFontGlyphs(t *testing.T) {
	t.Parallel()
	type fixture struct {
		Glyphs                             int
		Upem, Ascender, Descender, LineGap float64
		MacStyle                           int
		OS2                                []float64
		Cmap, Paths                        string
		Hashes                             []string
	}
	e := testEngine(t)
	for _, file := range fontFixtureFiles("font_glyphs.json", "all.json") {
		var fixtures map[string]fixture
		fontFixtures(t, file, &fixtures)
		for name, want := range fixtures {
			f, err := parseFontFile(e, fontTestData(t, name), 0)
			if err != nil {
				t.Errorf("%s: %v", name, err)
				continue
			}
			got := fixture{f.numGlyphs, f.unitsPerEm, f.ascender, f.descender, f.lineGap, f.macStyle, nil, "", "", want.Hashes}
			if f.os2 != nil {
				got.OS2 = []float64{f.os2.xAvgCharWidth, float64(f.os2.usWeightClass), float64(f.os2.fsSelection), f.os2.sxHeight}
			}
			var s strings.Builder
			for r := rune(0); r <= 0x10ffff; r++ {
				if g := f.cmap.lookup(r); g != 0 {
					fmt.Fprintf(&s, "%d:%d,", r, g)
				}
			}
			got.Cmap = fontSHA(s.String())
			s.Reset()
			bad := 0
			for g := range f.numGlyphs {
				start := s.Len()
				o := f.outline(g)
				coords := o.coords
				for _, op := range o.ops {
					s.WriteByte(op)
					n := glyphOpCoords(op)
					for _, c := range coords[:n] {
						s.WriteString(numStr(c) + " ")
					}
					coords = coords[n:]
				}
				if len(want.Hashes) > 0 && fontSHA(s.String()[start:])[:12] != want.Hashes[g] {
					if bad++; bad < 3 {
						t.Errorf("%s: glyph %d is %.300s", name, g, s.String()[start:])
					}
				}
				s.WriteByte('\n')
			}
			got.Paths = fontSHA(s.String())
			if !reflect.DeepEqual(got, want) {
				got.Hashes, want.Hashes = nil, nil
				t.Errorf("%s:\n got %+v\nwant %+v", name, got, want)
			}
		}
	}
}

func fontShort(s string) string {
	if len(s) > 120 {
		return "sha256:" + fontSHA(s)[:32]
	}
	return s
}

func fontNum(v any) float64 {
	switch v := v.(type) {
	case float64:
		return v
	case string:
		return toNumber(v)
	}
	return math.NaN()
}

func fontSame(got float64, want any) bool {
	w := fontNum(want)
	return got == w || got != got && w != w
}

func TestFontEngine(t *testing.T) {
	type fixture struct {
		Styles []struct {
			LetterSpacing, WordSpacing float64
			FontFeatureSettings        string
		}
		Groups []struct {
			Fonts []struct {
				File, Name, Style, Lang string
				Weight                  int
			}
			Engines []struct {
				FontSize         float64
				LineHeight       any
				Style            map[string]any
				Locale           string
				Ch, Avg, XHeight any
				Defaults         []any
				Texts            []struct {
					T       string
					Has     bool
					M       []any
					Measure []any
					SVG     []*struct {
						Dir        string
						Top, Left  float64
						Band       *struct{ UnderlineY, StrokeWidth float64 }
						Path, Bold string
						Boxes      [][4]float64
					}
				}
			}
		}
	}
	e := testEngine(t)
	for _, file := range fontFixtureFiles("font.json", "font_big.json") {
		var f fixture
		fontFixtures(t, file, &f)
		failures := 0
		fail := func(format string, args ...any) {
			t.Helper()
			if failures++; failures < 20 {
				t.Errorf(format, args...)
			}
		}
		for _, group := range f.Groups {
			var fonts []*FontFile
			for _, font := range group.Fonts {
				file := &FontFile{Name: font.Name, Data: fontTestData(t, font.File), Weight: font.Weight, Style: font.Style}
				if font.Lang != "" {
					// As if it was added with a language.
					file.Lang = font.Lang
				}
				fonts = append(fonts, file)
			}
			loader := newFontLoader(&renderEnv{engine: e}, fonts)
			for _, c := range group.Engines {
				style := obj()
				for k, v := range c.Style {
					style.Set(k, v)
				}
				engine := loader.getEngine(c.FontSize, c.LineHeight, style, c.Locale)
				if v := loader.getChRatio(style); !fontSame(*v, c.Ch) {
					fail("ch %v != %v", *v, c.Ch)
				}
				if v := loader.getAverageCharRatio(style); !fontSame(*v, c.Avg) {
					fail("avg %v != %v", *v, c.Avg)
				}
				if v := engine.xHeight(); !fontSame(v, c.XHeight) {
					fail("xHeight %v != %v", v, c.XHeight)
				}
				metrics := []func(string) float64{engine.baseline, engine.height, engine.ascent, engine.descent}
				for i, metric := range metrics {
					var v float64
					err := tryCatch(func() { v = metric("") })
					if want, ok := c.Defaults[i].(string); ok && strings.HasPrefix(want, "Cannot") {
						if err == nil || err.Error() != want {
							fail("metric %d: %v != %v", i, err, want)
						}
					} else if err != nil || !fontSame(v, c.Defaults[i]) {
						fail("metric %d: %v, %v != %v", i, v, err, c.Defaults[i])
					}
				}
				for _, text := range c.Texts {
					where := fmt.Sprintf("%s %s %v %q", group.Fonts[0].File, group.Fonts[1].File, c.Style, text.T)
					if v := engine.has(text.T); v != text.Has {
						fail("%s: has %v", where, v)
					}
					for i, metric := range metrics {
						if v := metric(text.T); !fontSame(v, text.M[i]) {
							fail("%s: metric %d: %v != %v", where, i, v, text.M[i])
						}
					}
					for i, s := range f.Styles {
						m := measureStyle{c.FontSize, s.LetterSpacing, s.WordSpacing, s.FontFeatureSettings}
						if v := engine.measure(text.T, m); !fontSame(v, text.Measure[i]) {
							fail("%s: measure %d: %v != %v", where, i, v, text.Measure[i])
						}
						want := text.SVG[i]
						if want == nil {
							continue
						}
						var band *skipInkBand
						if want.Band != nil {
							band = &skipInkBand{want.Band.UnderlineY, want.Band.StrokeWidth}
						}
						got := engine.getSVG(text.T, glyphStyle{m, want.Top, want.Left, want.Dir}, band)
						if fontShort(got.path) != want.Path || fontShort(got.boldPath) != want.Bold {
							fail("%s: svg %d: %.200s | %.200s != %s | %s", where, i, got.path, got.boldPath, want.Path, want.Bold)
						}
						var boxes [][4]float64
						for _, b := range got.boxes {
							boxes = append(boxes, [4]float64{b.x1, b.x2, b.y1, b.y2})
						}
						if !slices.Equal(boxes, want.Boxes) {
							fail("%s: boxes %d: %v != %v", where, i, boxes, want.Boxes)
						}
					}
				}
			}
		}
		if failures > 0 {
			t.Errorf("%s: %d failures", file, failures)
		}
	}
}

func TestFontText(t *testing.T) {
	for _, file := range fontFixtureFiles("font_text.json", "text_big.json") {
		var f struct {
			Breaks, Bidi, Levels, Reorder, Match [][]any
			Bold                                 [][2]float64
		}
		fontFixtures(t, file, &f)
		failures := 0
		fail := func(format string, args ...any) {
			t.Helper()
			if failures++; failures < 10 {
				t.Errorf(format, args...)
			}
		}
		numbers := func(v any) []float64 {
			var out []float64
			for _, n := range v.([]any) {
				out = append(out, n.(float64))
			}
			return out
		}
		ints := func(v any) []int {
			var out []int
			for _, n := range numbers(v) {
				out = append(out, int(n))
			}
			return out
		}
		for _, c := range f.Breaks {
			var got []int
			for _, b := range lineBreaks(c[0].(string)) {
				if b.required {
					b.position = -b.position - 1
				}
				got = append(got, b.position)
			}
			if want := ints(c[1]); !slices.Equal(got, want) {
				fail("lineBreaks(%q) = %v, want %v", c[0], got, want)
			}
		}
		for _, c := range f.Bidi {
			s := c[0].(string)
			if got := hasRTL(s); got != c[1].(bool) {
				fail("hasRTL(%q) = %v", s, got)
			}
			if got := getBidiClass(s); got != c[2].(string) {
				fail("getBidiClass(%q) = %v", s, got)
			}
			if got := splitByDirection(s); fmt.Sprint(got) != fmt.Sprint(c[3]) {
				fail("splitByDirection(%q) = %q, want %q", s, got, c[3])
			}
			if got := containsEmoji(s); got != c[4].(bool) {
				fail("containsEmoji(%q) = %v", s, got)
			}
		}
		for _, c := range f.Levels {
			classes := strings.Fields(c[0].(string))
			for base, want := range c[1].([]any) {
				if got := resolveLevels(classes, base); !slices.Equal(got, ints(want)) {
					fail("resolveLevels(%v, %d) = %v, want %v", classes, base, got, want)
				}
			}
		}
		for _, c := range f.Reorder {
			var pieces []bidiPiece
			for _, p := range c[0].([]any) {
				n := numbers(p)
				pieces = append(pieces, bidiPiece{n[0], n[1]})
			}
			if got := reorderLine(pieces, ints(c[1]), c[2].(float64)); !slices.Equal(got, numbers(c[3])) {
				fail("reorderLine(%v) = %v", c, got)
			}
		}
		for _, c := range f.Match {
			loader := &fontLoader{faces: map[string][]*fontFace{}}
			for i, font := range c[0].([]any) {
				font := font.([]any)
				loader.faces["f"] = append(loader.faces["f"], &fontFace{&parsedFont{id: uint64(i)}, font[0].(float64), font[1].(string)})
			}
			if got := loader.get("f", c[1], c[2].(string)); float64(got.id) != c[3].(float64) {
				fail("get(%v) = %d", c, got.id)
			}
		}
		for _, c := range f.Bold {
			if got := getSyntheticBoldWidth(c[0]); got != c[1] {
				fail("getSyntheticBoldWidth(%v) = %v", c, got)
			}
		}
		if failures > 0 {
			t.Errorf("%s: %d failures", file, failures)
		}
	}
}

func TestFontMissingGlyphs(t *testing.T) {
	loader := newFontLoader(&renderEnv{engine: testEngine(t)}, []*FontFile{{Name: "Geist", Data: fontTestData(t, "Geist-Regular.otf")}})
	e := loader.getEngine(16, "normal", obj("fontFamily", "Geist"), "")
	e.measure("測", measureStyle{fontSize: 16})
	if got := loader.missingCharacters(); len(got) != 0 {
		t.Errorf("measuring recorded %q", got)
	}
	for _, direction := range []string{"", "ltr", "rtl"} {
		clear(loader.missingGlyphs)
		e.getSVG("a日b\u200d本\tשx\u0301", glyphStyle{measureStyle: measureStyle{fontSize: 16}, direction: direction}, nil)
		if got := string(loader.missingCharacters()); got != "ש日本" {
			t.Errorf("%q: missing %q", direction, got)
		}
	}
}

func TestFontWOFFLimits(t *testing.T) {
	data := fontTestData(t, "Geist-Regular.woff")
	e := testEngine(t)
	font, err := parseFontFile(e, data, 0)
	if err != nil {
		t.Fatal(err)
	}
	size := int64(len(font.data))
	if _, err := parseFontFile(e, data, size); err != nil {
		t.Error(err)
	}
	if _, err := parseFontFile(e, data, size-1); err == nil {
		t.Error("the limit is ignored")
	}
	if _, err := parseFontFile(e, fontTestData(t, "Inter-HelloWorld.woff2"), 2000); err == nil {
		t.Error("the limit is ignored for WOFF2")
	}
	// A table that's larger than it claims.
	bomb := bytes.Clone(data)
	binary.BigEndian.PutUint32(bomb[44+12:], binary.BigEndian.Uint32(bomb[44+12:])-1)
	if _, err := parseFontFile(e, bomb, 0); err == nil {
		t.Error("a wrong length is ignored")
	}
	// And one that claims to be huge.
	binary.BigEndian.PutUint32(bomb[44+12:], math.MaxInt32)
	if _, err := parseFontFile(e, bomb, 100<<20); err == nil {
		t.Error("a huge length is ignored")
	}
}

func TestFontErrors(t *testing.T) {
	e := testEngine(t)
	for data, want := range map[string]string{
		"":                                  "Offset is outside the bounds of the font",
		"ttcf\x00\x01\x00\x00":              `Unsupported OpenType signature "ttcf"`,
		"wOF2" + strings.Repeat("\x00", 60): errWOFF2.Error(),
	} {
		if _, err := parseFontFile(e, []byte(data), 0); err == nil || err.Error() != want {
			t.Errorf("%.8q: %v", data, err)
		}
	}
	loader := newFontLoader(&renderEnv{engine: e}, nil)
	err := tryCatch(func() {
		loader.addFonts([]*FontFile{{Name: "Broken", Data: []byte("wOF2" + strings.Repeat("\x00", 60))}})
	})
	if err == nil || err.Error() != `Failed to decode the WOFF2 font "Broken".` {
		t.Error(err)
	}
	if err := tryCatch(func() { loader.getEngine(16, nil, nil, "") }); err == nil {
		t.Error("no error without fonts")
	}
}

// TestFontConcurrent is for the race detector.
func TestFontConcurrent(t *testing.T) {
	file := &FontFile{Name: "Geist", Data: fontTestData(t, "Geist-Regular.otf")}
	var group sync.WaitGroup
	paths := make([]string, 4)
	for i := range paths {
		e := testEngine(t)
		group.Go(func() {
			loader := newFontLoader(&renderEnv{engine: e}, nil)
			loader.addFonts([]*FontFile{file})
			paths[i] = loader.getEngine(16, nil, nil, "").getSVG("Hello, World", glyphStyle{measureStyle: measureStyle{fontSize: 16}}, nil).path
		})
	}
	group.Wait()
	for _, path := range paths {
		if path == "" || path != paths[0] {
			t.Error("the paths differ")
		}
	}
}

func FuzzParseFont(f *testing.F) {
	// Large seeds make the fuzzer very slow.
	f.Add(fontTestData(f, "Inter-HelloWorld.ttf"))
	f.Fuzz(func(t *testing.T, data []byte) {
		if bytes.HasPrefix(data, []byte("wOF2")) {
			return
		}
		font, err := parseFontFile(nil, data, 1<<20)
		if err != nil {
			if strings.HasPrefix(err.Error(), "internal error") {
				t.Fatal(err)
			}
			return
		}
		for r := rune(0); r < 0x3000; r += 7 {
			font.cmap.lookup(r)
		}
		for glyph := range min(font.numGlyphs, 300) {
			func() {
				defer func() {
					if r := recover(); r != nil {
						if _, ok := r.(*jsError); !ok {
							panic(r)
						}
					}
				}()
				o := font.outline(glyph)
				data := appendGlyphPath(nil, o, 0, 0, 1, 0)
				segments := fontFlattenOutline(o, 0, 0, 1, 0.25)
				if len(data) < 1000 {
					fontBandBoxes(segments, &skipInkBand{0, 1})
				}
			}()
		}
	})
}

func FuzzLineBreaks(f *testing.F) {
	f.Add("Hello, 世界! \U0001F468\u200d\U0001F469 a\r\nb")
	f.Fuzz(func(t *testing.T, s string) {
		previous := 0
		for _, b := range lineBreaks(s) {
			if b.position <= previous || b.position > len(s) {
				t.Fatalf("%q: %v", s, b)
			}
			previous = b.position
		}
		if previous != len(s) {
			t.Fatalf("%q ends at %d", s, previous)
		}
		getBidiClass(s)
		containsEmoji(s)
	})
}

func BenchmarkFontGetSVG(b *testing.B) {
	loader := newFontLoader(&renderEnv{engine: testEngine(b)}, []*FontFile{{Name: "Roboto", Data: fontTestData(b, "Roboto-Regular.ttf")}})
	e := loader.getEngine(16, "normal", obj("fontFamily", "Roboto"), "")
	b.ReportAllocs()
	for b.Loop() {
		e.getSVG("The quick brown fox jumps over the lazy dog", glyphStyle{measureStyle: measureStyle{fontSize: 16}}, nil)
	}
}
