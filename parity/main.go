// SPDX-License-Identifier: MPL-2.0

// Command parity compares satori-go with the real Satori, on fixtures that
// parity/capture recorded from it. See README.md in this folder.
package main

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/arkinsta/satori-go/internal/engine"
	"github.com/arkinsta/satori-go/internal/raster"
)

type fixtureFont struct {
	Name, Style, Lang, File string
	Weight                  any
}

type fixture struct {
	Name    string
	Lenient bool
	Fonts   []fixtureFont
	Element json.RawMessage
	Options json.RawMessage
	Assets  map[string]json.RawMessage
	Remote  map[string]struct {
		Status     int
		Type, Data string
	}
	SVG, Error string
}

// outcome is how close a fixture is.
type outcome struct {
	Name     string  `json:"name"`
	Group    string  `json:"group"`
	Status   string  `json:"status"` // identical, numeric, pixels, error, crash
	Mismatch float64 `json:"mismatch"`
	MaxDiff  int     `json:"maxDiff"`
	Detail   string  `json:"detail,omitempty"`
}

var (
	corpus  = flag.String("corpus", "parity/corpus.jsonl.gz", "fixtures: a .jsonl.gz file, or a folder with cases/*.json")
	fontDir = flag.String("fonts", "parity/fonts", "folder with the fonts of the fixtures")
	filter  = flag.String("run", "", "only fixtures whose name matches this regular expression")
	out     = flag.String("out", "", "write SVGs and side-by-side images of differences to this folder")
	report  = flag.String("json", "", "write the results as JSON to this file")
	verbose = flag.Int("v", 25, "how many of the worst fixtures to list")
	pack    = flag.String("pack", "", "write the fixtures to this .jsonl.gz file instead of comparing")
	skip    = flag.String("skip", "", "leave out fixtures whose name or fonts match this regular expression")
	minimum = flag.Float64("min", 0, "fail when less than this share of fixtures has no visible difference, from 0 to 1")
)

func main() {
	flag.Parse()
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "parity:", err)
		os.Exit(1)
	}
}

func load() ([]fixture, error) {
	var lines [][]byte
	if info, err := os.Stat(*corpus); err == nil && info.IsDir() {
		files, err := filepath.Glob(filepath.Join(*corpus, "cases", "*.json"))
		if err != nil {
			return nil, err
		}
		for _, f := range files {
			data, err := os.ReadFile(f)
			if err != nil {
				return nil, err
			}
			lines = append(lines, data)
		}
	} else {
		f, err := os.Open(*corpus)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		z, err := gzip.NewReader(f)
		if err != nil {
			return nil, err
		}
		r := bufio.NewReader(z)
		for {
			line, err := r.ReadBytes('\n')
			if len(bytes.TrimSpace(line)) > 0 {
				lines = append(lines, line)
			}
			if errors.Is(err, io.EOF) {
				break
			} else if err != nil {
				return nil, err
			}
		}
	}
	var match, omit *regexp.Regexp
	if *skip != "" {
		var err error
		if omit, err = regexp.Compile(*skip); err != nil {
			return nil, err
		}
	}
	if *filter != "" {
		var err error
		if match, err = regexp.Compile(*filter); err != nil {
			return nil, err
		}
	}
	var fixtures []fixture
	for _, line := range lines {
		var f fixture
		if err := json.Unmarshal(line, &f); err != nil {
			return nil, err
		}
		if omit != nil && (omit.MatchString(f.Name) || slices.ContainsFunc(f.Fonts, func(font fixtureFont) bool { return omit.MatchString(font.Name) })) {
			continue
		}
		if match == nil || match.MatchString(f.Name) {
			fixtures = append(fixtures, f)
		}
	}
	sort.Slice(fixtures, func(i, j int) bool { return fixtures[i].Name < fixtures[j].Name })
	return fixtures, nil
}

func packFixtures(fixtures []fixture) error {
	f, err := os.Create(*pack)
	if err != nil {
		return err
	}
	defer f.Close()
	z, _ := gzip.NewWriterLevel(f, gzip.BestCompression)
	e := json.NewEncoder(z)
	e.SetEscapeHTML(false)
	for _, x := range fixtures {
		if err := e.Encode(x); err != nil {
			return err
		}
	}
	return z.Close()
}

func run() error {
	fixtures, err := load()
	if err != nil {
		return err
	}
	if *pack != "" {
		return packFixtures(fixtures)
	}
	start := time.Now()
	outcomes := make([]outcome, len(fixtures))
	var wg sync.WaitGroup
	slots := make(chan struct{}, max(1, runtime.GOMAXPROCS(0)/2))
	for i, f := range fixtures {
		wg.Add(1)
		slots <- struct{}{}
		go func() {
			defer wg.Done()
			outcomes[i] = compare(f)
			<-slots
		}()
	}
	wg.Wait()
	printReport(outcomes)
	fmt.Printf("\n%d fixtures in %.1fs\n", len(fixtures), time.Since(start).Seconds())
	if *report != "" {
		data, _ := json.MarshalIndent(outcomes, "", " ")
		if err := os.WriteFile(*report, data, 0o644); err != nil {
			return err
		}
	}
	good := 0
	for _, o := range outcomes {
		if o.ok() {
			good++
		}
	}
	if share := float64(good) / float64(max(1, len(outcomes))); share < *minimum {
		return fmt.Errorf("%.2f%% of the fixtures have no visible difference, expected %.2f%%", share*100, *minimum*100)
	}
	return nil
}

// ok is whether there's no difference that can be seen.
func (o outcome) ok() bool {
	return o.Status == "identical" || o.Status == "numeric" || o.Status == "pixels" && o.Mismatch <= 0.0005
}

func printReport(outcomes []outcome) {
	type sum struct{ n, identical, numeric, tiny, small, large, failed int }
	groups := map[string]*sum{}
	total := &sum{}
	for _, o := range outcomes {
		g := groups[o.Group]
		if g == nil {
			g = &sum{}
			groups[o.Group] = g
		}
		for _, s := range []*sum{g, total} {
			s.n++
			switch {
			case o.Status == "identical":
				s.identical++
			case o.Status == "numeric":
				s.numeric++
			case o.Status != "pixels":
				s.failed++
			case o.Mismatch <= 0.0005:
				s.tiny++
			case o.Mismatch <= 0.01:
				s.small++
			default:
				s.large++
			}
		}
	}
	names := make([]string, 0, len(groups))
	for name := range groups {
		names = append(names, name)
	}
	sort.Strings(names)
	row := func(name string, s *sum) {
		fmt.Printf("%-26s %5d %9d %8d %7d %5d %5d %6d\n", name, s.n, s.identical, s.numeric, s.tiny, s.small, s.large, s.failed)
	}
	fmt.Printf("%-26s %5s %9s %8s %7s %5s %5s %6s\n", "group", "n", "identical", "rounding", "≤0.05%", "≤1%", ">1%", "failed")
	for _, name := range names {
		if s := groups[name]; s.identical+s.numeric < s.n {
			row(name, s)
		}
	}
	row("TOTAL", total)
	worst := append([]outcome{}, outcomes...)
	sort.SliceStable(worst, func(i, j int) bool { return worst[i].Mismatch > worst[j].Mismatch })
	for i, o := range worst {
		if i >= *verbose || o.ok() {
			break
		}
		fmt.Printf("%8.3f%%  %-7s %s\n%s", o.Mismatch*100, o.Status, o.Name, indent(o.Detail))
	}
}

func indent(s string) string {
	if s == "" {
		return ""
	}
	return "           " + strings.ReplaceAll(strings.TrimSpace(s), "\n", "\n           ") + "\n"
}

var (
	fontsMu   sync.Mutex
	fontCache = map[fixtureFont]*engine.FontFile{}
)

func loadFont(ctx context.Context, f fixtureFont) (*engine.FontFile, error) {
	fontsMu.Lock()
	defer fontsMu.Unlock()
	if file := fontCache[f]; file != nil {
		return file, nil
	}
	data, err := os.ReadFile(filepath.Join(*fontDir, f.File))
	if err != nil {
		return nil, err
	}
	weight := 0
	switch w := f.Weight.(type) {
	case float64:
		weight = int(w)
	case string:
		fmt.Sscan(w, &weight)
	}
	file := &engine.FontFile{Name: f.Name, Data: data, Weight: weight, Style: f.Style, Lang: f.Lang}
	if err := engine.ParseFont(ctx, file, 0); err != nil {
		return nil, err
	}
	fontCache[f] = file
	return file, nil
}

func render(ctx context.Context, f fixture) (*engine.Result, error) {
	var o engine.Options
	parsed, err := engine.ParseJSON([]byte(`{"type":"x","props":{"options":`+string(f.Options)+`}}`), engine.Limits{})
	if err != nil {
		return nil, err
	}
	options, _ := parsed.(*engine.Element).Props.Get("options").(*engine.Obj)
	number := func(key string) *float64 {
		if n, ok := options.Num(key); ok {
			return &n
		}
		return nil
	}
	flag := func(key string, fallback bool) bool {
		if b, ok := options.Get(key).(bool); ok {
			return b
		}
		return fallback
	}
	o.Width, o.Height = number("width"), number("height")
	o.EmbedFont = flag("embedFont", true)
	o.Debug = flag("debug", false)
	o.KeepColors = !flag("convertColors", true)
	o.Strict = !f.Lenient
	o.PointScaleFactor = 1
	if n := number("pointScaleFactor"); n != nil {
		o.PointScaleFactor = *n
	}
	if images, ok := options.Get("graphemeImages").(*engine.Obj); ok {
		o.GraphemeImages = map[string]string{}
		for _, key := range images.Keys() {
			o.GraphemeImages[key] = images.Str(key)
		}
	}
	o.TailwindConfig, _ = options.Get("tailwindConfig").(*engine.Obj)
	if l, ok := options.Get("legacyCompatibility").(*engine.Obj); ok {
		zero := func(key string) bool { n, ok := l.Num(key); return ok && n == 0 }
		o.Legacy = engine.LegacyOptions{
			Display: l.Str("display"), BoxSizing: l.Str("boxSizing"), Position: l.Str("position"),
			BorderStyle: l.Str("borderStyle"), FlexShrinkZero: zero("flexShrink"), MinSizeZero: zero("minSize"),
			AlignContent: l.Str("alignContent"), SVGSize: l.Str("svgSize"), SVGAspectRatio: l.Str("svgAspectRatio"),
		}
	}
	for _, font := range f.Fonts {
		file, err := loadFont(ctx, font)
		if err != nil {
			return nil, err
		}
		o.Fonts = append(o.Fonts, file)
	}
	if len(f.Assets) > 0 {
		o.LoadAdditionalAsset = func(ctx context.Context, code, segment string) (engine.Asset, error) {
			var asset engine.Asset
			raw, ok := f.Assets[code+"|"+segment]
			if !ok {
				return asset, fmt.Errorf("the asset %q wasn't recorded", code+"|"+segment)
			}
			if json.Unmarshal(raw, &asset.Image) == nil {
				return asset, nil
			}
			var fonts []fixtureFont
			if err := json.Unmarshal(raw, &fonts); err != nil {
				return asset, err
			}
			for _, font := range fonts {
				file, err := loadFont(ctx, font)
				if err != nil {
					return asset, err
				}
				asset.Fonts = append(asset.Fonts, file)
			}
			return asset, nil
		}
	}
	o.Fetch = func(ctx context.Context, url string) ([]byte, string, error) {
		r, ok := f.Remote[url]
		if !ok {
			return nil, "", fmt.Errorf("%s wasn't recorded", url)
		}
		if r.Status != 0 && r.Status != 200 {
			return nil, "", fmt.Errorf("the server responded with status %d", r.Status)
		}
		data, err := base64.StdEncoding.DecodeString(r.Data)
		return data, r.Type, err
	}
	tree, err := engine.ParseJSON(f.Element, engine.Limits{})
	if err != nil {
		return nil, err
	}
	if tree, err = engine.Prepare(context.Background(), revive(tree), engine.Limits{MaxDepth: 1000}); err != nil {
		return nil, err
	}
	return engine.Render(ctx, tree, o)
}

// revive decodes the values that the recorder marked, as JSON doesn't have
// them.
func revive(v any) any {
	switch v := v.(type) {
	case []any:
		for i := range v {
			v[i] = revive(v[i])
		}
	case *engine.Element:
		revive(v.Props)
	case *engine.Obj:
		if v.Len() == 1 {
			if s := v.Str("$bytes"); s != "" {
				data, _ := base64.StdEncoding.DecodeString(s)
				return data
			}
			switch v.Str("$num") {
			case "Infinity":
				return math.Inf(1)
			case "-Infinity":
				return math.Inf(-1)
			case "NaN":
				return math.NaN()
			}
			if s := v.Str("$bigint"); s != "" {
				return s
			}
		}
		for _, key := range v.Keys() {
			v.Set(key, revive(v.Get(key)))
		}
	}
	return v
}

var numbers = regexp.MustCompile(`-?\d+(\.\d+)?(e[-+]?\d+)?`)

// rounded drops the digits that rounding errors change.
func rounded(svg string) string {
	return numbers.ReplaceAllStringFunc(svg, func(s string) string {
		var n float64
		if _, err := fmt.Sscan(s, &n); err != nil {
			return s
		}
		n = math.Round(n*50) / 50
		if n == 0 {
			n = 0
		}
		return fmt.Sprintf("%.2f", n)
	})
}

func compare(f fixture) (o outcome) {
	o.Name = f.Name
	o.Group, _, _ = strings.Cut(f.Name, " > ")
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	result, err := render(ctx, f)
	if err != nil {
		if f.Error != "" {
			o.Status = "identical"
			if !strings.Contains(err.Error(), strings.TrimSpace(f.Error)) {
				o.Status, o.Detail = "numeric", "other message"
			}
			return o
		}
		o.Status, o.Mismatch, o.Detail = "error", 1, err.Error()
		var internal *engine.InternalError
		if errors.As(err, &internal) {
			o.Status, o.Detail = "crash", err.Error()+"\n"+trace(internal.Stack)
		}
		return o
	}
	if f.Error != "" {
		o.Status, o.Mismatch, o.Detail = "error", 1, "expected the error: "+f.Error
		return o
	}
	if result.SVG == f.SVG {
		o.Status = "identical"
		return o
	}
	o.Detail = difference(f.SVG, result.SVG)
	if len(f.SVG) < 4<<20 && rounded(result.SVG) == rounded(f.SVG) {
		o.Status = "numeric"
		return o
	}
	o.Status = "pixels"
	want, err := rasterize(ctx, f.SVG)
	if err != nil {
		o.Detail = "upstream's SVG: " + err.Error()
		o.Status, o.Mismatch = "error", 1
		return o
	}
	got, err := rasterize(ctx, result.SVG)
	if err != nil {
		o.Detail = "our SVG: " + err.Error()
		o.Status, o.Mismatch = "error", 1
		return o
	}
	o.Mismatch, o.MaxDiff = pixelDifference(want, got)
	if *out != "" && o.Mismatch > 0 {
		save(f, result.SVG, want, got)
	}
	return o
}

// trace keeps the frames of this module.
func trace(stack string) string {
	var frames []string
	for _, line := range strings.Split(stack, "\n") {
		if strings.Contains(line, "/internal/engine/") && !strings.Contains(line, "errors.go") {
			line = strings.TrimSpace(line)
			line, _, _ = strings.Cut(line, " +0x")
			frames = append(frames, filepath.Base(line))
		}
	}
	return strings.Join(frames[:min(4, len(frames))], " < ")
}

func difference(want, got string) string {
	i := 0
	for i < len(want) && i < len(got) && want[i] == got[i] {
		i++
	}
	cut := func(s string) string {
		return strings.ToValidUTF8(s[max(0, min(i, len(s))-50):min(len(s), i+90)], "?")
	}
	return "want " + strings.ReplaceAll(cut(want), "\n", "⏎") + "\ngot  " + strings.ReplaceAll(cut(got), "\n", "⏎")
}

var svgSize = regexp.MustCompile(`^<svg width="([\d.]+)" height="([\d.]+)"`)

func rasterize(ctx context.Context, svg string) (*image.NRGBA, error) {
	var w, h float64
	if m := svgSize.FindStringSubmatch(svg); m != nil {
		fmt.Sscan(m[1], &w)
		fmt.Sscan(m[2], &h)
	}
	return raster.Render(ctx, svg, raster.Options{
		Width: max(1, int(math.Ceil(w))), Height: max(1, int(math.Ceil(h))), Background: color.White, MaxMemory: 2 << 30,
	})
}

// pixelDifference returns the share of pixels that visibly differ, and the
// largest difference of a channel.
func pixelDifference(a, b *image.NRGBA) (float64, int) {
	if a.Rect != b.Rect {
		return 1, 255
	}
	count, most := 0, 0
	for i := 0; i < len(a.Pix); i += 4 {
		d := 0
		for c := range 4 {
			d = max(d, int(a.Pix[i+c])-int(b.Pix[i+c]), int(b.Pix[i+c])-int(a.Pix[i+c]))
		}
		most = max(most, d)
		if d > 12 {
			count++
		}
	}
	return float64(count) / float64(len(a.Pix)/4), most
}

var unsafeName = regexp.MustCompile(`[^a-zA-Z0-9]+`)

// save writes upstream's image, ours and their difference side by side.
func save(f fixture, svg string, want, got *image.NRGBA) {
	_ = os.MkdirAll(*out, 0o755)
	name := strings.Trim(unsafeName.ReplaceAllString(f.Name, "-"), "-")
	name = filepath.Join(*out, name[max(0, len(name)-120):])
	_ = os.WriteFile(name+".want.svg", []byte(f.SVG), 0o644)
	_ = os.WriteFile(name+".got.svg", []byte(svg), 0o644)
	width := max(want.Rect.Dx(), got.Rect.Dx()) + 10
	sheet := image.NewNRGBA(image.Rect(0, 0, width*3, max(want.Rect.Dy(), got.Rect.Dy())))
	draw.Draw(sheet, sheet.Rect, image.NewUniform(color.Gray{128}), image.Point{}, draw.Src)
	draw.Draw(sheet, want.Rect, want, image.Point{}, draw.Src)
	draw.Draw(sheet, got.Rect.Add(image.Pt(width, 0)), got, image.Point{}, draw.Src)
	if want.Rect == got.Rect {
		for i := 0; i < len(want.Pix); i += 4 {
			d := 0
			for c := range 3 {
				d = max(d, int(want.Pix[i+c])-int(got.Pix[i+c]), int(got.Pix[i+c])-int(want.Pix[i+c]))
			}
			x, y := i/4%want.Rect.Dx(), i/4/want.Rect.Dx()
			sheet.SetNRGBA(width*2+x, y, color.NRGBA{255, uint8(255 - min(255, d*4)), uint8(255 - min(255, d*4)), 255})
		}
	}
	var b bytes.Buffer
	if png.Encode(&b, sheet) == nil {
		_ = os.WriteFile(name+".png", b.Bytes(), 0o644)
	}
}
