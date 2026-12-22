// SPDX-License-Identifier: MPL-2.0

package engine

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
)

// The files testdata/tree_*.json have the results of the original modules.

func loadTree[T any](t testing.TB, name string) T {
	t.Helper()
	data, err := os.ReadFile("testdata/tree_" + name + ".json")
	if err != nil {
		t.Fatal(err)
	}
	var v T
	if err := json.Unmarshal(data, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

// treeInput decodes values: {"$e":type,"p":[[key,value]...]} is an element,
// {"$o":[[key,value]...]} an object, {"$u":1} undefined, and {"$b":base64} bytes.
type treeInput struct{ v any }

func (i *treeInput) UnmarshalJSON(data []byte) error {
	var raw any
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	i.v = treeValue(raw)
	return nil
}

func treeValue(raw any) any {
	entries := func(v any) *Obj {
		o := obj()
		for _, e := range v.([]any) {
			o.Set(e.([]any)[0].(string), treeValue(e.([]any)[1]))
		}
		return o
	}
	switch raw := raw.(type) {
	case nil:
		return jsNull
	case []any:
		list := make([]any, len(raw))
		for i := range raw {
			list[i] = treeValue(raw[i])
		}
		return list
	case map[string]any:
		if typ, ok := raw["$e"].(string); ok {
			if typ == "$fragment" {
				typ = fragmentType
			}
			return newElement(typ, entries(raw["p"]))
		}
		if v, ok := raw["$o"]; ok {
			return entries(v)
		}
		if v, ok := raw["$n"].(string); ok {
			return toNumber(v)
		}
		if v, ok := raw["$b"].(string); ok {
			data, _ := base64.StdEncoding.DecodeString(v)
			return data
		}
		return nil
	}
	return raw
}

// showTree writes a value like show() of the script that made the files.
func showTree(b *strings.Builder, v any) {
	quote := func(s string) {
		b.WriteString(`"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`)
	}
	object := func(o *Obj) {
		b.WriteString("{")
		if o != nil {
			for i, e := range o.entries {
				if i > 0 {
					b.WriteString(",")
				}
				quote(e.key)
				b.WriteString(":")
				showTree(b, e.val)
			}
		}
		b.WriteString("}")
	}
	switch v := v.(type) {
	case nil:
		b.WriteString("u")
	case nullType:
		b.WriteString("null")
	case string:
		quote(v)
	case float64, int, bool:
		b.WriteString(str(v))
	case []byte:
		b.WriteString("bytes")
	case []any:
		b.WriteString("[")
		for i, item := range v {
			if i > 0 {
				b.WriteString(",")
			}
			showTree(b, item)
		}
		b.WriteString("]")
	case []*Element:
		list := make([]any, len(v))
		for i := range v {
			list[i] = v[i]
		}
		showTree(b, list)
	case *Obj:
		object(v)
	case *Element:
		typ := v.Type
		if typ == fragmentType {
			typ = "$fragment"
		}
		b.WriteString("<" + typ + " ")
		object(v.Props)
		b.WriteString(">")
	default:
		b.WriteString("?" + reflect.TypeOf(v).String())
	}
}

func shown(v any) string {
	var b strings.Builder
	showTree(&b, v)
	return b.String()
}

// diffText shows where two texts start to differ.
func diffText(got, want string) string {
	i := 0
	for i < len(got) && i < len(want) && got[i] == want[i] {
		i++
	}
	from := max(0, i-80)
	return "got  …" + got[from:min(len(got), i+160)] + "\nwant …" + want[from:min(len(want), i+160)]
}

func TestStyleSheets(t *testing.T) {
	type run struct {
		R, H, E string
		Errors  []string
		Q       bool
	}
	parsed := map[string]string{}
	for _, c := range loadTree[[]struct {
		C string
		J json.RawMessage
	}](t, "css") {
		parsed[c.C] = string(c.J)
	}
	replaceCSS := func(base any, css string) any {
		root := base.(*Element)
		root.Props.Get("children").([]any)[0].(*Element).Props.Set("children", css)
		return root
	}
	base, err := os.ReadFile("testdata/tree_stylesheet_base.json")
	if err != nil {
		t.Fatal(err)
	}
	for i, c := range loadTree[[]struct {
		E    treeInput
		CSS  *string
		W, H *float64
		Runs []run
	}](t, "stylesheet") {
		tree := c.E.v
		if c.CSS != nil {
			var in treeInput
			if err := json.Unmarshal(base, &in); err != nil {
				t.Fatal(err)
			}
			tree = replaceCSS(in.v, *c.CSS)
		}
		before := shown(tree)
		for j := range 2 {
			want := c.Runs[min(j, len(c.Runs)-1)]
			containers := &containerQueries{}
			if j == 1 {
				containers.sizes = map[int]containerSize{0: {150, 60}, 1: {90, 80}}
			}
			var messages []string
			var got string
			err := tryCatch(func() {
				got = shown(applyStyleSheetsWith(&renderEnv{}, func(css string) string {
					j, ok := parsed[css]
					if !ok {
						t.Errorf("%d: the stylesheet %q isn't known", i, css)
						return "[]"
					}
					return j
				}, tree, viewport{c.W, c.H}, styleValidation{
					getError: func(name string, value any) error {
						if strings.Contains(str(value), "bad") {
							return errors.New(`Invalid ` + name + `: "` + str(value) + `"`)
						}
						return nil
					},
					onError: func(err error) { messages = append(messages, err.Error()) },
				}, containers))
			})
			css := ""
			if c.CSS != nil {
				css = *c.CSS
			}
			switch {
			case want.E != "":
				// Upstream fails with a TypeError.
				t.Logf("%d: upstream fails with %q, we return %v for %.200s", i, want.E, err, css)
				continue
			case err != nil:
				t.Errorf("%d.%d: %v for %.300s", i, j, err, css)
				continue
			case want.H != "":
				hash := sha256.Sum256([]byte(got))
				if hex.EncodeToString(hash[:]) != want.H {
					t.Errorf("%d.%d: the result differs for %.300s:\n%.3000s", i, j, css, got)
				}
			case got != want.R:
				t.Errorf("%d.%d: %.300s\n%s", i, j, css, diffText(got, want.R))
			}
			if strings.Join(messages, "\n") != strings.Join(want.Errors, "\n") {
				t.Errorf("%d.%d: got errors %q, want %q", i, j, messages, want.Errors)
			}
			if containers.queried != want.Q {
				t.Errorf("%d.%d: queried = %v", i, j, containers.queried)
			}
		}
		if shown(tree) != before {
			t.Errorf("%d: the tree was modified", i)
		}
	}
}

func TestStyleSheetParser(t *testing.T) {
	engine, err := acquireLayoutEngine(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer engine.release()
	for _, c := range loadTree[[]struct {
		C string
		J any
	}](t, "css") {
		var got any
		if err := json.Unmarshal([]byte(engine.parseCSS(c.C)), &got); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, c.J) {
			t.Errorf("%q: got %v, want %v", c.C, got, c.J)
		}
	}
}

func TestMediaAndSupports(t *testing.T) {
	for _, c := range loadTree[[]struct {
		M    string
		W, H *float64
		R    bool
	}](t, "media") {
		if got := matchesMedia(c.M, viewport{c.W, c.H}); got != c.R {
			t.Errorf("matchesMedia(%q) = %v", c.M, got)
		}
	}
	for _, c := range loadTree[[]struct {
		M    string
		R, S bool
	}](t, "supports") {
		if got := matchesSupports(c.M, nil); got != c.R {
			t.Errorf("matchesSupports(%q) = %v", c.M, got)
		}
		if got := matchesSupports(c.M, map[string]bool{"a:b": false, "c:d": true}); got != c.S {
			t.Errorf("matchesSupports(%q, …) = %v", c.M, got)
		}
	}
}

// Selectors that take exponential time when they're matched naively.
func TestSelectorComplexity(t *testing.T) {
	node := func(typ string, children ...any) *Element { return newElement(typ, obj("children", children)) }
	deep := node("i")
	for range 200 {
		deep = node("div", deep)
	}
	wide := node("div")
	siblings := make([]any, 400)
	for i := range siblings {
		siblings[i] = node("div")
	}
	wide.Props.Set("children", siblings)

	repeat := strings.Repeat
	engine, err := acquireLayoutEngine(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer engine.release()
	for name, css := range map[string]string{
		"descendants": "x " + repeat("div ", 100) + "{color:red}",
		"siblings":    "x~" + repeat("div~", 100) + "div{color:red}",
		"nesting":     repeat("div{& &{", 60) + "color:red" + repeat("}}", 60),
		"is":          repeat(":is(div ", 30) + "x" + repeat(") div", 30) + "{color:red}",
		"has":         "div:has(div:has(div:has(div x) div) div){color:red}",
		"nth":         repeat("div:nth-child(2n of div:nth-child(3n of div)){color:red}", 20),
		"universal":   repeat("*{a:b}", 2000),
	} {
		t.Run(name, func(t *testing.T) {
			env := &renderEnv{}
			root := newElement("main", obj("children", []any{newElement("style", obj("children", css)), deep, wide}))
			if err := tryCatch(func() {
				applyStyleSheetsWith(env, engine.parseCSS, root, viewport{}, styleValidation{}, nil)
			}); err != nil {
				t.Error(err)
			}
		})
	}
	// A context that's done ends matching.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var got error
	func() {
		defer func() { got = recoverError(recover()) }()
		applyStyleSheetsWith(&renderEnv{ctx: ctx}, engine.parseCSS,
			newElement("main", obj("children", []any{newElement("style", obj("children", "div div{a:b}")), wide})), viewport{}, styleValidation{}, nil)
	}()
	if !errors.Is(got, context.Canceled) {
		t.Errorf("got %v", got)
	}
}

func TestStyleSheetNesting(t *testing.T) {
	open, end := `{"s":[[[["&"]]]],"b":[`, `]}`
	json := "[" + strings.Repeat(open, 3000) + strings.Repeat(end, 3000) + "]"
	root := newElement("main", obj("children", newElement("style", obj("children", "x"))))
	if err := tryCatch(func() {
		applyStyleSheetsWith(&renderEnv{}, func(string) string { return json }, root, viewport{}, styleValidation{}, nil)
	}); err == nil {
		t.Error("no error")
	}
	if err := tryCatch(func() { matchesMedia(strings.Repeat("(", 5000)+"width"+strings.Repeat(")", 5000), viewport{}) }); err == nil {
		t.Error("no error")
	}
}

type fakeTextEngine struct{ style *svgTextStyle }

func (e fakeTextEngine) xHeight() float64       { return e.style.fontSize * .5 }
func (e fakeTextEngine) ascent(string) float64  { return e.style.fontSize * .9 }
func (e fakeTextEngine) descent(string) float64 { return e.style.fontSize * .2 }
func (e fakeTextEngine) measure(s string, style measureStyle) float64 {
	n := float64(utf8.RuneCountInString(s))
	return float64(n*style.fontSize*.5) + float64(style.letterSpacing*n)
}

func (e fakeTextEngine) getSVG(s string, style glyphStyle, _ *skipInkBand) glyphPaths {
	path := "M" + numStr(style.left) + " " + numStr(style.top) + "h" + numStr(float64(utf8.RuneCountInString(s))*style.fontSize)
	if e.style.fontStyle == "italic" {
		path += "i"
	}
	paths := glyphPaths{path: path}
	if e.style.fontWeight >= 700 {
		paths.boldPath = path + "b"
	}
	return paths
}

func TestSVGNodeToImage(t *testing.T) {
	for i, c := range loadTree[[]struct {
		E    treeInput
		C, T bool
		R    *string
	}](t, "svg") {
		env := &renderEnv{convertColors: c.C}
		z := &svgSerializer{env: env, convertColors: c.C}
		var text *svgTextStyle
		if c.T {
			z.getEngine = func(style *svgTextStyle) svgTextEngine { return fakeTextEngine{style} }
			text = &svgTextStyle{fontFamily: []string{"f"}, fontSize: 16, fontWeight: 400, fontStyle: "normal", textAnchor: "start", dominantBaseline: "auto", fill: "black"}
		}
		var got string
		err := tryCatch(func() {
			preProcessNode(env, c.E.v, nil)
			got = z.image(c.E.v.(*Element), "red", obj("--none", "initial", "--o", "orange"), text)
		})
		switch {
		case c.R == nil:
			if err == nil {
				t.Errorf("%d: no error, but %s", i, got)
			}
		case err != nil:
			t.Errorf("%d: %v", i, err)
		case got != *c.R:
			t.Errorf("%d: %s\n%s", i, shown(c.E.v), diffText(got, *c.R))
		}
	}
	for i, c := range loadTree[[]struct {
		E treeInput
		R *string
	}](t, "filter") {
		var got string
		err := tryCatch(func() { got = serializeSVGFilter(c.E.v.(*Element), "idx", "blue", true) })
		if (err != nil) != (c.R == nil) || err == nil && got != *c.R {
			t.Errorf("filter %d: got %s, %v", i, got, err)
		}
	}
}

func TestResolveImageData(t *testing.T) {
	for i, c := range loadTree[[]struct {
		S *string
		B *string
		R []string
		E string
	}](t, "image") {
		var src any
		if c.S != nil {
			src = *c.S
		} else {
			data, _ := base64.StdEncoding.DecodeString(*c.B)
			src = data
		}
		env := &renderEnv{}
		var got resolvedImage
		err := tryCatch(func() { got = resolveImageData(env, src) })
		if c.E != "" {
			if err == nil {
				t.Errorf("%d: %.200v: got %.200s, want error %s", i, src, got.src, c.E)
			} else if strings.HasPrefix(c.E, "Failed") || strings.HasPrefix(c.E, "Image") || strings.HasPrefix(c.E, "Invalid WebP") || strings.HasPrefix(c.E, "Unsupported") {
				if err.Error() != c.E {
					t.Errorf("%d: got error %q, want %q", i, err, c.E)
				}
			}
			continue
		}
		if err != nil {
			t.Errorf("%d: %.200v: %v, want %.200v", i, src, err, c.R)
			continue
		}
		want := c.R[0]
		if want == "$same" {
			want = src.(string)
		}
		size := func(v *float64) string {
			if v == nil {
				return "undefined"
			}
			return numStr(*v)
		}
		if got.src != want {
			t.Errorf("%d: %s", i, diffText(got.src, want))
		}
		if size(got.width) != c.R[1] || size(got.height) != c.R[2] {
			t.Errorf("%d: got size %s, %s, want %v", i, size(got.width), size(got.height), c.R[1:])
		}
	}
	for _, c := range loadTree[[]struct {
		S string
		R bool
	}](t, "intrinsic") {
		if got := hasIntrinsicSize(c.S); got != c.R {
			t.Errorf("hasIntrinsicSize(%.200q) = %v", c.S, got)
		}
	}
}

func TestFormControls(t *testing.T) {
	for i, c := range loadTree[[]struct {
		K    string
		P, S treeInput
		F, L bool
		R    string
	}](t, "form") {
		props, style := c.P.v.(*Obj), c.S.v.(*Obj)
		var got string
		if c.K == "input" {
			got = shown(getInputContentWith(props, style, func() *float64 { return ptr(.45) }))
		} else {
			var measure func(labels []string) []float64
			if c.F {
				measure = func(labels []string) []float64 {
					fontSize := style.NumOr("fontSize", 0)
					var widths []float64
					for _, label := range labels {
						widths = append(widths, fakeTextEngine{}.measure(label, measureStyle{fontSize: fontSize, letterSpacing: style.NumOr("letterSpacing", 0)}))
					}
					return widths
				}
			}
			got = shown(getSelectContentWith(props, style, measure))
			if isListBox(props) != c.L {
				t.Errorf("%d: isListBox = %v", i, !c.L)
			}
		}
		if got != c.R {
			t.Errorf("%d: %s %s\n%s", i, c.K, shown(props), diffText(got, c.R))
		}
	}
	huge := getSelectContentWith(obj("size", 1e9), obj(), nil)
	if n := len(huge.([]any)[0].(*Element).Props.Get("children").([]any)); n != formMaxRows {
		t.Errorf("got %d rows", n)
	}
}

func TestListMarkers(t *testing.T) {
	for _, c := range loadTree[[]struct {
		S treeInput
		R string
	}](t, "marker") {
		markers := getListMarker(c.S.v.(*Obj), 14, 15)
		if got := shown(markers); got != c.R {
			t.Errorf("%s\n%s", shown(c.S.v), diffText(got, c.R))
		}
	}
	for _, c := range loadTree[[]struct {
		N string
		R [][3]any
	}](t, "counter") {
		for _, r := range c.R {
			if got := formatCounter(r[0].(float64), c.N); got != r[1] {
				t.Errorf("formatCounter(%v, %s) = %q, want %q", r[0], c.N, got, r[1])
			}
			if got := getMarkerText(r[0].(float64), c.N); got != r[2] {
				t.Errorf("getMarkerText(%v, %s) = %q, want %q", r[0], c.N, got, r[2])
			}
		}
	}
	for _, c := range loadTree[[]struct {
		C treeInput
		N string
		R float64
	}](t, "reversed") {
		if got := getReversedStart(c.C.v.([]any), c.N); got != c.R {
			t.Errorf("getReversedStart(%s, %s) = %v, want %v", shown(c.C.v), c.N, got, c.R)
		}
	}
	for _, c := range loadTree[[]struct {
		C treeInput
		F bool
		R [3]any
	}](t, "target") {
		got := findMarkerTarget(normalizeChildren(c.C.v), c.F)
		if float64(got.index) != c.R[0] || got.nested != c.R[1] || got.wrap != c.R[2] {
			t.Errorf("findMarkerTarget(%s, %v) = %+v, want %v", shown(c.C.v), c.F, got, c.R)
		}
	}
}

func TestCounters(t *testing.T) {
	c := newCounters()
	check := func(want string, name string) {
		t.Helper()
		if got := getCounterText(c, name, ".", "decimal"); got != want {
			t.Errorf("got %s, want %s", got, want)
		}
	}
	check("0", "a")
	c.increment("a", 2, "p")
	c.reset("a", 5, "p-1", false)
	check("2.5", "a")
	c.reset("a", 7, "p-1", true)
	check("2.7", "a")
	if !c.isReversed("a") || getCounterText(c, "a", jsNull, "upper-roman") != "VII" {
		t.Error("wrong innermost counter")
	}
	c.closeScope("p-1")
	c.set("a", 9, "x")
	check("9", "a")
	c.closeScope("p")
	check("0", "a")
	applyCounters(c, obj("counterReset", []counterChange{{name: "list-item", reversed: true}}), "", []any{newElement("li", obj()), newElement("li", obj())})
	if got := c.value("list-item"); got != 3 && got != 2 {
		t.Errorf("got %v", got)
	}
	start := c.value("list-item")
	applyCounters(c, obj("__listItem", true), "id", nil)
	if got := c.value("list-item"); got != start-1 {
		t.Errorf("got %v", got)
	}
}

func TestLanguage(t *testing.T) {
	for _, c := range loadTree[[]struct {
		R [3][]string
		S []string
	}](t, "language") {
		for _, s := range c.S {
			for i, locale := range []string{"", "zh-HK", "en"} {
				if got := detectLanguageCode(s, locale); !reflect.DeepEqual(got, c.R[i]) {
					t.Errorf("detectLanguageCode(%+q, %q) = %v, want %v", s, locale, got, c.R[i])
				}
			}
		}
	}
	for _, c := range loadTree[[]struct {
		L, R string
		V    bool
	}](t, "locale") {
		if got := normalizeLocale(c.L); got != c.R || isValidLocale(c.L) != c.V {
			t.Errorf("normalizeLocale(%q) = %q, want %q", c.L, got, c.R)
		}
	}
}

func TestElementReferences(t *testing.T) {
	for _, c := range loadTree[[]struct{ S, R, G, U, X, Y string }](t, "reference") {
		id := getElementReference(c.S)
		if id != c.R {
			t.Errorf("getElementReference(%q) = %q, want %q", c.S, id, c.R)
		}
		if id == "" {
			continue
		}
		use := buildElementUse(id, .5, 1./3)
		if got := getElementGroupId(id); got != c.G || use != c.U {
			t.Errorf("got %s and %s", got, use)
		}
		if got := resolveElementReferences("<g>"+use+"</g>"+use, &elementReferences{positions: map[string][2]float64{id: {10, -7}}}); got != c.X {
			t.Errorf("got %s, want %s", got, c.X)
		}
		if got := resolveElementReferences(use, &elementReferences{}); got != c.Y {
			t.Errorf("got %s, want %s", got, c.Y)
		}
	}
}

func TestStickyOffset(t *testing.T) {
	type sides struct{ Left, Right, Top, Bottom float64 }
	type positioned struct {
		Node struct {
			Layout struct {
				Width, Height   float64
				Border, Padding sides
			}
		}
		Offset struct{ Left, Top float64 }
	}
	toEdges := func(s sides) edges { return edges{s.Left, s.Right, s.Top, s.Bottom} }
	convert := func(p positioned) *positionedBox {
		node := newLayoutNode(LayoutStyle{})
		l := p.Node.Layout
		node.layout = computedLayout{width: l.Width, height: l.Height, border: toEdges(l.Border), padding: toEdges(l.Padding)}
		return &positionedBox{node, &offset{p.Offset.Left, p.Offset.Top}}
	}
	for i, c := range loadTree[[]struct {
		B struct {
			Left, Top, Width, Height float64
			Margin                   sides
		}
		S    treeInput
		P, V positioned
		R    [2]float64
	}](t, "sticky") {
		b := c.B
		dx, dy := getStickyOffset(box{b.Left, b.Top, b.Width, b.Height}, toEdges(b.Margin), c.S.v.(*Obj), convert(c.P), convert(c.V))
		if dx != c.R[0] || dy != c.R[1] {
			t.Errorf("%d: got %v, %v, want %v", i, dx, dy, c.R)
		}
	}
	calc := obj("top", &calcLength{calc: func(basis float64) float64 { return basis / 2 }})
	port := &positionedBox{newLayoutNode(LayoutStyle{}), &offset{}}
	port.node.layout = computedLayout{width: 100, height: 100}
	if _, dy := getStickyOffset(box{0, 10, 10, 10}, edges{}, calc, port, port); dy != 40 {
		t.Errorf("got %v", dy)
	}
}

func TestFixedPosition(t *testing.T) {
	root, parent := newLayoutNode(LayoutStyle{}), newLayoutNode(LayoutStyle{})
	root.insertChild(parent)
	block := &fixedContainingBlock{node: root, offset: &offset{3, 4}}
	var elements []*fixedElement
	if insertFixedNode(newLayoutNode(LayoutStyle{}), root, block, &elements) != nil || insertFixedNode(newLayoutNode(LayoutStyle{}), parent, nil, &elements) != nil {
		t.Error("inserted")
	}
	node := newLayoutNode(LayoutStyle{left: 5.0, alignSelf: "center"})
	e := insertFixedNode(node, parent, block, &elements)
	if node.parent != root || e.staticX || !e.staticY || e.placeholder.parent != parent || e.placeholder.style.alignSelf != "center" || len(elements) != 1 {
		t.Fatalf("got %+v", e)
	}
	node.layout = computedLayout{left: 5, top: 6, width: 10, height: 20, margin: edges{1, 2, 3, 4}}
	if !sizeStaticPositionPlaceholders(elements) {
		t.Error("not resized")
	}
	if s := e.placeholder.style; s.width != 10.0 || s.height != 20.0 || s.marginLeft != 1.0 || s.marginBottom != 4.0 {
		t.Errorf("got %+v", s)
	}
	e.placeholder.layout.top = 7
	if left, top := getFixedElementPosition(e, 100, 200); left != 8 || top != 207 {
		t.Errorf("got %v, %v", left, top)
	}
}

func TestVerticalSizes(t *testing.T) {
	node, inner := newLayoutNode(LayoutStyle{boxSizing: "border-box"}), newLayoutNode(LayoutStyle{})
	node.layout = computedLayout{height: 50, padding: edges{1, 2, 3, 4}, border: edges{1, 1, 1, 1}}
	inner.layout = computedLayout{width: 30, height: 20}
	v := &verticalWriting{elements: map[string]*verticalElement{"a": {node: node, inner: inner, autoWidth: true}, "b": {node: node}}}
	sizes := getVerticalSizes(v)
	if len(sizes) != 1 || *sizes["a"].width != 25 || sizes["a"].height != nil || *sizes["a"].inlineSize != 41 {
		t.Errorf("got %+v", sizes["a"])
	}
	if getVerticalSizes(&verticalWriting{}) != nil {
		t.Error("got sizes")
	}
}

func FuzzMedia(f *testing.F) {
	f.Add("screen and (min-width: 100px), not (width)")
	f.Add("(10px<width<=(300px))")
	f.Fuzz(func(t *testing.T, text string) {
		if err := tryCatch(func() {
			matchesMedia(text, viewport{ptr(100.), ptr(50.)})
			matchesSupports(text, nil)
			parseContainerPrelude(text)
			replaceContainerUnits(text, func(amount float64, unit string) string { return strconv.Itoa(int(amount)) })
		}); err != nil && err.Error() != "The rules of a stylesheet are nested too deeply." {
			t.Fatal(err)
		}
	})
}

func FuzzStyleSheetJSON(f *testing.F) {
	f.Add(`[{"s":[[[["t","p"],[":","nth-child",2,1,null]]," ",[["&"]]]],"b":[["color","red",0],{"l":["a"],"b":[["content",["x",["attr","y",null]],1]]}]}]`)
	f.Fuzz(func(t *testing.T, css string) {
		root := newElement("p", obj("children", []any{newElement("style", obj("children", "x")), newElement("p", obj("style", obj("a", 1.0)))}))
		if err := tryCatch(func() {
			applyStyleSheetsWith(&renderEnv{}, func(string) string { return css }, root, viewport{}, styleValidation{}, nil)
		}); err != nil && strings.HasPrefix(err.Error(), "internal") {
			t.Fatal(err)
		}
	})
}

func FuzzImageBytes(f *testing.F) {
	f.Add([]byte("GIF89a\x05\x01\x07\x00\x80\x00\x00abcdef\x2c\x00\x00\x00\x00\x01\x00\x01\x00\x00\x02\x01a\x00;"))
	f.Add([]byte("\xff\xd8\xff\xe0\x00\x04\x01\x02\xff\xc0\x00\x0b\x08\x00\x1e\x01\x04\x03\x00"))
	f.Add([]byte("RIFF\x16\x00\x00\x00WEBPVP8X\x0a\x00\x00\x00\x00\x00\x00\x00\x09\x01\x00\x08\x00\x00"))
	f.Add([]byte("\x89PNG\r\n\x1a\n\x00\x00\x00\x0dIHDR\x00\x00\x00\x01\x00\x00\x00\x01"))
	f.Fuzz(func(t *testing.T, data []byte) {
		for _, src := range []any{data, "data:image/png;base64," + base64.StdEncoding.EncodeToString(data), "data:" + string(bytes.ToValidUTF8(data, nil))} {
			if err := tryCatch(func() { resolveImageData(&renderEnv{}, src) }); err != nil && strings.HasPrefix(err.Error(), "internal") {
				t.Fatal(err)
			}
		}
	})
}
