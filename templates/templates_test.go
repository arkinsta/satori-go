// SPDX-License-Identifier: MPL-2.0

package templates

import (
	"bytes"
	"context"
	"flag"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/arkinsta/satori-go"
	"github.com/arkinsta/satori-go/fonts/geist"
	"github.com/arkinsta/satori-go/fonts/geistmono"
)

var update = flag.Bool("update", false, "rewrite the images")

const logo = "data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 40 40'%3E%3Cpath fill='%23e4572e' d='M0 40L20 0l20 40H26l-6-14-6 14z'/%3E%3C/svg%3E"

func read(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// TestCards compares cards with their images, and fails for any warning.
func TestCards(t *testing.T) {
	fonts := append(append(geist.Fonts(), geistmono.Fonts()...),
		satori.Font{Name: "Arabic", Data: read(t, "../internal/engine/testdata/fonts/NotoSansArabic-Regular.ttf")},
		satori.Font{Name: "Hebrew", Data: read(t, "../internal/engine/testdata/fonts/NotoSansHebrew-Regular.ttf")})
	r, err := satori.New(satori.Config{Fonts: fonts, Strict: true})
	if err != nil {
		t.Fatal(err)
	}
	shot := read(t, "../examples/output/pricing.png")
	face := "data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 40 40'%3E%3Cpath fill='%23f4b183' d='M0 0h40v40H0z'/%3E%3Ccircle cx='20' cy='16' r='7' fill='%237a3b12'/%3E%3Cpath fill='%237a3b12' d='M5 40a15 15 0 0 1 30 0z'/%3E%3C/svg%3E"
	emma, james, maya := read(t, "testdata/avatars/emma.jpg"), read(t, "testdata/avatars/james.jpg"), read(t, "testdata/avatars/maya.jpg")
	long := "Why every team that adopts a monorepo eventually rewrites its build system, and what we learned from doing it three separate times in five years"
	for name, card := range map[string]*satori.Node{
		"article": Article(Content{
			Title: "How we cut image rendering to 12 ms", Text: "Moving Open Graph cards out of a headless browser, and what broke on the way.",
			Label: "Performance", Author: "Maya Ellis", Avatar: maya, Date: "14 March", Site: "Northwind", Logo: logo,
		}),
		"launch": Launch(Content{Title: "Tidepool", Text: "Shared notebooks for teams that think in public.", Site: "Northwind", Logo: logo}),
		"showcase": Showcase(Content{
			Title: "Pricing pages that explain themselves", Text: "Drag, drop, publish.", Image: shot, Site: "Northwind", Logo: logo, Theme: Dark,
		}),
		"event": Event(Content{Title: "Harbour Conf", Date: "8–9 October 2027", Place: "Pier 48, Bristol", Action: "Get a ticket", Site: "Northwind"}),
		"statement": Statement(Content{
			Title: "We shipped *four times* as often, and slept *twice* as well.", Author: "James Whitfield", Role: "Head of Platform", Avatar: james, Site: "Northwind", Theme: Dark,
		}),

		"ticket": Ticket(Content{
			Title: "See you at Harbour Conf", Text: "Two days of talks about fast, small software.", Label: "Speaker", Author: "Emma Clarke", Role: "Northwind",
			Date: "8–9 October 2027", Place: "Pier 48, Bristol", Avatar: emma, Site: "Northwind",
		}),
		"book":     Book(Content{Title: "The Quiet Machine", Text: "How small teams keep large systems boring.", Label: "New edition", Author: "Emma Clarke", Date: "2027", Site: "Northwind Press"}),
		"browser":  Browser(Content{Title: "Your plans, on one page", Text: "Build a pricing page in an afternoon.", Image: shot, Site: "northwind.example"}),
		"phone":    Phone(Content{Title: "Your day, in your pocket", Text: "Plans, notes and reminders that keep up.", Action: "Get the app", Site: "Northwind", Logo: logo}),
		"tiles":    Tiles(Content{Title: "Northwind Design System", Text: "One set of parts for every product."}),
		"poster":   Poster(Content{Title: "Offline", Text: "A festival for people who close their laptops.", Date: "June 2027", Site: "Northwind"}),
		"photo":    Photo(Content{Title: "Slow mornings in the hills", Text: "A travel journal.", Site: "Northwind"}),
		"inset":    Inset(Content{Title: "Money that moves like you do", Text: "Send, save and split without fees.", Site: "Northwind"}),
		"prompt":   Prompt(Content{Title: "What will you make today?", Text: "A booking page for my bakery", Site: "Northwind", Logo: logo}),
		"contour":  Contour(Content{Title: "Topograph", Text: "Maps for the web, drawn on the fly."}),
		"confetti": Confetti(Content{Title: "Playroom", Text: "Small games for big families."}),
		"pixels":   Pixels(Content{Title: "Your media, rendered at the edge", Text: "Images and video for developers.", Site: "Northwind", Logo: logo}),
		"corners":  Corners(Content{Title: "Building the tools", Text: "that build the tools"}),
		"stack":    Stack(Content{Title: "Five years of good questions", Text: "The collected essays, now in print.", Label: "Issue 20", Site: "Northwind Quarterly"}),
		"chart": Chart(Content{
			Title: "+38%", Text: "since the new checkout", Label: "Weekly orders", Site: "Northwind",
			Values: []float64{12, 14, 13, 17, 16, 19, 22, 21, 24, 23, 27, 26, 30, 29, 33, 36, 35, 41},
		}),
		"code": Code(Content{
			Title: "Images from Go, without a browser", Label: "satori-go", Site: "Northwind",
			Text:  "// A card in three lines.\nr, err := satori.New(config)\n\ncard := templates.Article(\n\ttemplates.Content{Title: title},\n)\n\npng, err := r.PNG(ctx, card, size)",
			Theme: Theme{CodeFont: "Geist Mono"},
		}),
		"frame":   Frame(Content{Title: "Field Day", Text: "One day, one stage, no slides.", Label: "Third edition", Date: "12 May 2027", Place: "Leeds, UK", Site: "Northwind"}),
		"beam":    Beam(Content{Title: "Prism", Text: "The graphics library for people who like colors.", Site: "Northwind"}),
		"profile": Profile(Content{Title: "Emma Clarke", Role: "Design engineer", Text: "Makes tools for people who make things.", Avatar: emma, Site: "emmaclarke.example"}),

		"certificate": Certificate(Content{
			Title: "Emma Clarke", Text: "completed Design Foundations, a twelve-week course", Label: "Certificate of completion",
			Author: "James Whitfield", Role: "Course director", Date: "8 October 2027", Site: "Northwind Academy", Logo: logo,
		}),
		"receipt": Receipt(Content{
			Title: "Thanks for your order", Text: "Flat white | £3.40\nAlmond croissant | £3.90\nHouse beans, 250 g | £11.50", Label: "Order 2048", Price: "£18.80",
			Date: "8 October", Place: "12 Harbour Street, Bristol", Site: "Northwind Coffee",
		}),
		"product": Product(Content{
			Title: "Pebble speaker", Text: "Small, round and louder than it looks.", Label: "New", Price: "£49", Action: "Shop now", Site: "Northwind",
		}),
		"certificate-long": Certificate(Content{
			Title: "Bartholomew Featherstonehaugh-Cholmondeley", Text: long, Label: "Certificate of outstanding achievement in distributed rendering",
			Author: "Bartholomew Featherstonehaugh-Cholmondeley", Role: "Principal engineer for distributed rendering", Date: "8 October 2027", Site: "Northwind", Theme: Light,
		}),
		"receipt-long": Receipt(Content{
			Title: long, Text: strings.Repeat("Single origin espresso beans from a small farm | £1,204,880.00\n", 9), Label: "Order 20481204880", Price: "£1,204,880.00",
			Date: "Wednesday, 8 October 2027", Place: long, Site: "Northwind", Logo: logo, Theme: Dark,
		}),
		"receipt-short":  Receipt(Content{Title: "Paid", Price: "£5"}),
		"receipt-hebrew": Receipt(Content{Title: "תודה רבה", Text: "קפה | 12 ₪\nעוגה | 24 ₪", Price: "36 ₪", Theme: Solid("#facc15")}),
		"product-long": Product(Content{
			Title: "The very comfortable reading chair for people who own too many books", Text: long, Label: "Back in stock", Price: "£1,299.00", Action: "Order yours today", Image: shot, Site: "Northwind", Logo: logo, Theme: Dark,
		}),
		"product-hebrew": Product(Content{Title: "רמקול קטן", Text: "קטן ועגול", Price: "199 ₪", Action: "קנייה", Theme: Solid("#4338ca")}),

		"photo-image":  Photo(Content{Title: "Pricing that explains itself", Text: "With a picture.", Image: shot, Site: "Northwind"}),
		"book-long":    Book(Content{Title: long, Text: long, Label: "Report", Author: "Bartholomew Featherstonehaugh-Cholmondeley", Date: "2027", Site: "Northwind", Theme: Dark}),
		"phone-hebrew": Phone(Content{Title: "עיצוב כרטיסים", Text: "בלי דפדפן", Action: "בלי", Image: shot, Logo: logo}),
		"poster-long":  Poster(Content{Title: "Festival of Very Small Things", Text: "A weekend.", Theme: Solid("#1d3fe0")}),
		"ticket-long": Ticket(Content{
			Title: "International Symposium on Distributed Rendering", Text: long, Label: "Keynote speaker and organizer", Author: "Bartholomew Featherstonehaugh-Cholmondeley", Role: "Northwind International",
			Date: "8–9 October 2027", Place: "Queen Elizabeth Conference Centre, Hall 3, London", Site: "Northwind", Theme: Light,
		}),
		"chart-long":       Chart(Content{Title: "1,204,880", Text: "requests served without a browser this year", Label: "Images", Values: []float64{4, 2, 5}, Theme: Light}),
		"pixels-long":      Pixels(Content{Title: long, Text: long, Site: "Northwind", Theme: Light}),
		"profile-initials": Profile(Content{Title: "Emma Clarke", Role: "Design engineer", Site: "emmaclarke.example"}),
		"profile-long":     Profile(Content{Title: "Bartholomew Featherstonehaugh-Cholmondeley", Role: "Principal engineer for distributed rendering", Text: long, Avatar: face, Site: "Northwind"}),
		"tiles-long":       Tiles(Content{Title: long, Text: long, Logo: logo, Theme: Dark}),
		"confetti-logo":    Confetti(Content{Title: "International Symposium on Rendering", Text: long, Logo: logo}),
		"article-long": Article(Content{
			Title: long, Text: long, Label: "Engineering", Author: "Bartholomew Featherstonehaugh-Cholmondeley", Date: "14 March 2027",
			Avatar: shot, Site: "Northwind", Logo: logo, Theme: Dark,
		}),
		"article-short":  Article(Content{Title: "Hi"}),
		"article-arabic": Article(Content{Title: "إطلاق المكتبة الجديدة", Text: "صور سريعة من دون متصفح", Site: "نورث", Logo: logo, Author: "إيما كلارك"}),
		"launch-dark":    Launch(Content{Title: "The observability platform for people who hate dashboards", Text: "Ask a question, get an answer.", Theme: Dark}),
		"launch-word":    Launch(Content{Title: "Pneumonoultramicroscopicsilicovolcanoconiosis", Theme: Theme{Background: "#fff", Accent: "#2563eb"}}),
		"showcase-empty": Showcase(Content{Title: "No picture here, only shapes", Site: "Northwind", Logo: logo}),
		"showcase-hebrew": Showcase(Content{
			Title: "עיצוב כרטיסים", Text: "בלי דפדפן", Image: shot, Theme: Solid("#facc15"),
		}),
		"event-long": Event(Content{
			Title: "International Symposium on Distributed Rendering", Text: "Three days of talks", Date: "8–9 October 2027",
			Place: "Queen Elizabeth Conference Centre, Hall 3, London", Action: "Get a ticket", Site: "Northwind", Logo: logo,
		}),
		"event-solid":      Event(Content{Title: "Meetup", Date: "Tonight", Theme: Solid("#0f766e")}),
		"statement-number": Statement(Content{Title: "99.98%", Theme: Solid("#fde047")}),
		"statement-long": Statement(Content{
			Title:  "A long quote that keeps going, because *some people* have a lot to say about their tools, and they say it in *whole paragraphs* rather than in the short sentence that a designer had in mind when the card was made for them, which is fine too, and it just needs to fit.",
			Author: "Someone", Avatar: shot, Theme: Solid("#4338ca"),
		}),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, result, err := r.RenderPNG(context.Background(), card, satori.Options{Width: Width, Height: Height})
			if err != nil {
				t.Fatal(err)
			}
			for _, w := range result.Warnings {
				t.Errorf("warning: %+v", w)
			}
			file := filepath.Join("testdata", name+".png")
			if *update {
				if err := os.WriteFile(file, got, 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}
			a, _ := png.Decode(bytes.NewReader(got))
			b, err := png.Decode(bytes.NewReader(read(t, file)))
			if err != nil {
				t.Fatal(err)
			}
			different := 0
			for y := range Height {
				for x := range Width {
					r1, g1, b1, _ := a.At(x, y).RGBA()
					r2, g2, b2, _ := b.At(x, y).RGBA()
					for _, d := range []int{int(r1) - int(r2), int(g1) - int(g2), int(b1) - int(b2)} {
						if d > 0x300 || d < -0x300 {
							different++
							break
						}
					}
				}
			}
			if different > 0 {
				t.Errorf("%d pixels differ from %s", different, file)
			}
		})
	}
}

// TestUntrusted puts hostile text in every field.
func TestUntrusted(t *testing.T) {
	r, err := satori.New(satori.Config{Fonts: geist.Fonts()})
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"", "*", "**", "***", "\"><script>alert(1)</script>", "red; background: url(https://example.com)", strings.Repeat("x", 3000), strings.Repeat("a b\n", 800), "\x00\xff\u202e"} {
		var content Content
		v := reflect.ValueOf(&content).Elem()
		for i := range v.NumField() {
			if v.Field(i).Kind() == reflect.String {
				v.Field(i).SetString(s)
			}
		}
		content.Values = []float64{math.NaN(), math.Inf(1), math.Inf(-1), -5, 0, 1e308, 3}
		for _, template := range All() {
			result, err := r.SVG(context.Background(), template.Draw(content), satori.Options{Width: Width, Height: Height, TextElements: true})
			if err != nil {
				t.Errorf("%s, %.30q: %v", template.Name, s, err)
				continue
			}
			if strings.Contains(result.SVG, "<script") || strings.Contains(result.SVG, `"url(https`) {
				t.Errorf("%s, %.30q: not escaped", template.Name, s)
			}
		}
	}
}

// TestList checks that a template uses the fields that it lists, and no others.
func TestList(t *testing.T) {
	r, err := satori.New(satori.Config{Fonts: geist.Fonts()})
	if err != nil {
		t.Fatal(err)
	}
	draw := func(d Template, c Content) string {
		result, err := r.SVG(context.Background(), d.Draw(c), satori.Options{Width: Width, Height: Height})
		if err != nil {
			t.Fatal(d.Name, err)
		}
		return result.SVG
	}
	if n := len(All()); n != 27 {
		t.Errorf("%d templates", n)
	}
	for _, d := range All() {
		plain := Content{Title: "Title"}
		before := draw(d, plain)
		for i := range reflect.TypeFor[Content]().NumField() {
			name := reflect.TypeFor[Content]().Field(i).Name
			if name == "Title" || name == "Theme" {
				continue
			}
			c := plain
			switch f := reflect.ValueOf(&c).Elem().Field(i); f.Kind() {
			case reflect.String:
				f.SetString("Some words")
			case reflect.Slice:
				f.Set(reflect.ValueOf([]float64{1, 2}))
			default:
				f.Set(reflect.ValueOf(logo))
			}
			if listed, used := slices.Contains(d.Fields, name), draw(d, c) != before; listed != used {
				t.Errorf("%s: %s is listed: %v, used: %v", d.Name, name, listed, used)
			}
		}
	}
}

// TestWholeWords checks that ordinary words don't break, and that long titles
// are cut off instead of getting lost.
func TestWholeWords(t *testing.T) {
	r, err := satori.New(satori.Config{Fonts: geist.Fonts()})
	if err != nil {
		t.Fatal(err)
	}
	draw := func(d Template, title string) string {
		result, err := r.SVG(context.Background(), d.Draw(Content{Title: title}), satori.Options{Width: Width, Height: Height, TextElements: true})
		if err != nil {
			t.Fatal(d.Name, err)
		}
		return result.SVG
	}
	for _, d := range All() {
		for _, title := range []string{
			"Christopher Lee", "Introducing Tidepool", "Announcing our Series B", "Understanding distributed systems", "Alexandra Montgomery",
			"Performance improvements", "The state of infrastructure", "Accessibility matters", "Hello, world", "Internationalization guide",
		} {
			svg := draw(d, title)
			for _, word := range strings.Fields(title) {
				if !strings.Contains(svg, ">"+strings.Trim(word, ",")+"<") {
					t.Errorf("%s: %q breaks in %q", d.Name, word, title)
				}
			}
		}
	}
	long := strings.Repeat("We changed how the whole team works. ", 14)
	for _, title := range []string{long, "*Really.* " + long, long + "*Really.*"} {
		svg := draw(Template{Draw: Statement}, title)
		if n := strings.Count(svg, "<text"); n < 50 || !strings.Contains(svg, "…") {
			t.Errorf("%.20q: %d words, ellipsis: %v", title, n, strings.Contains(svg, "…"))
		}
	}
}

// TestContrast checks that all texts are readable in many themes.
func TestContrast(t *testing.T) {
	themes := []Theme{{}, Light, Dark}
	for _, color := range []string{
		"#ffffff", "white", "rgb(255, 255, 255)", "#fff8", "#fde047", "#f97316", "#8a8a8a", "#22a35a", "#4338ca", "navy", "oklch(0.7 0.15 200)", "black",
	} {
		themes = append(themes, Solid(color), Theme{Accent: color})
	}
	c := Content{Title: "Title", Text: "Text", Label: "Label", Author: "Author", Role: "Role", Date: "Date", Place: "Place", Action: "Action", Price: "£9", Site: "Site"}
	for _, theme := range themes {
		c.Theme = theme
		for _, d := range All() {
			// The colors behind the text are the background, or one of an element
			// around it.
			var visit func(node any, color, behind string)
			visit = func(node any, color, behind string) {
				switch v := node.(type) {
				case string:
					if ratio := contrast(color, behind); ratio < 4.5 {
						t.Errorf("%s with %+v: %q is %s on %s, %.2f", d.Name, theme, v, color, behind, ratio)
					}
				case []any:
					for _, child := range v {
						visit(child, color, behind)
					}
				case *satori.Node:
					if v == nil {
						return
					}
					s, _ := v.Props["style"].(style)
					if value, ok := s["color"].(string); ok {
						color = value
					}
					if value, ok := s["backgroundColor"].(string); ok {
						behind = value
					}
					visit(v.Children, color, behind)
				}
			}
			visit(d.Draw(c), "", "")
		}
	}
}

// TestReceiptItems checks how lines become items.
func TestReceiptItems(t *testing.T) {
	r, err := satori.New(satori.Config{Fonts: geist.Fonts()})
	if err != nil {
		t.Fatal(err)
	}
	for text, want := range map[string][]string{
		"Tea | 2":                 {">Tea<", ">2<"},
		"a|b | 2\r\n\n  Cake":     {">2<", ">Cake<"},
		"1a\n2a\n3a\n4a\n5a":      {">4a<", ">5a<"},
		"1a\n2a\n3a\n4a\n5a\n6a":  {">4a<", ">+<", ">2<"},
		"| 2\nNo price here |\n|": {">2<", ">price<"},
	} {
		result, err := r.SVG(context.Background(), Receipt(Content{Title: "Title", Text: text}), satori.Options{Width: Width, Height: Height, TextElements: true})
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range want {
			if !strings.Contains(result.SVG, s) {
				t.Errorf("%q lacks %s", text, s)
			}
		}
		if strings.Contains(result.SVG, ">6a<") {
			t.Errorf("%q shows too many items", text)
		}
	}
}

func TestEmphasis(t *testing.T) {
	for in, want := range map[string]string{
		"a": "a", "a *b* c": "a |b| c", "*a*": "|a|", "5 * 3": "5 * 3", "*a* 5 * 3": "|a| 5 * 3", "": "",
	} {
		if got := strings.Join(emphasis(in), "|"); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

func TestIsLight(t *testing.T) {
	for color, want := range map[string]bool{"#fff": true, "#facc15": true, "#000": false, "#1d3fe0": false, "#e4572e": true, "white": true, "rgb(255, 255, 255)": true, "#ffffffff": true, "hsl(0 0% 100%)": true, "oklch(0.2 0.1 260)": false, "navy": false, "#12": true, "": true} {
		if got := isLight(color); got != want {
			t.Errorf("%q: %v", color, got)
		}
	}
}
