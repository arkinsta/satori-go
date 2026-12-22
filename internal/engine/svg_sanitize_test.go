// SPDX-License-Identifier: MPL-2.0

package engine

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"io"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

const (
	testSVGOpen = `<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink" viewBox="0 0 1 1">`
	testPNG     = "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg=="
)

func sanitizeText(t testing.TB, svg string) (safe string, changed bool, err error) {
	t.Helper()
	var data []byte
	if thrown := tryCatch(func() { data, changed, err = sanitizeSVG(&renderEnv{}, []byte(svg), 0) }); thrown != nil {
		t.Fatalf("%.300q: %v", svg, thrown)
	}
	return string(data), changed, err
}

func TestSanitizeKeepsHarmless(t *testing.T) {
	inner := base64.StdEncoding.EncodeToString([]byte(testSVGOpen + `</svg>`))
	for _, svg := range []string{
		testSVGOpen + `</svg>`,
		"\ufeff<?xml version=\"1.0\" encoding=\"UTF-8\" standalone=\"no\"?>\n<!-- c -->\n" + testSVGOpen + "</svg>\n<!-- d -->",
		`<?xml version="1.0" encoding="iso-8859-1"?><svg/>`,
		`<svg><path d='M0 0 L1 1'/><text x="1">a &amp; b &#x41; <![CDATA[<script>]]></text></svg>`,
		testSVGOpen + `<defs><linearGradient id="a"/><path id="b"/></defs><use xlink:href="#b"/><use href="#b"/><rect fill="url(#a)" filter='url("#c")' style="clip-path:url( '#d' );fill:URL(#a)"/></svg>`,
		testSVGOpen + `<style type="text/css"><![CDATA[@font-face{font-family:x;src:url(data:font/woff2;base64,AAAA) format("woff2"),local("y")} .a>b{fill:url(#a);content:"url(http://x)" /* @import url(x) */} @media (width>1px){a{b:c}}]]></style></svg>`,
		testSVGOpen + `<image href="` + testPNG + `"/><image xlink:href="data:image/svg+xml;base64,` + inner + `"/></svg>`,
		`<svg xmlns="http://www.w3.org/2000/svg" xmlns:i="http://www.inkscape.org/namespaces/inkscape"><i:grid type="xygrid" i:path="C:\a(b)"/><metadata><r:RDF xmlns:r="http://www.w3.org/1999/02/22-rdf-syntax-ns#"><r:a r:about=""/></r:RDF></metadata></svg>`,
		testSVGOpen + `<circle r="1"><animate attributeName="r" values="1;2" dur="1s"/><animateTransform attributeName="transform" type="rotate" from="0" to="360"/></circle></svg>`,
		testSVGOpen + `<g transform="rotate(45) translate(1,2)" aria-label="a \ (b) @c"/><a href="#x"><title>t</title></a></svg>`,
		testSVGOpen + `<style>a{background:image-set("#a" 1x, url(#b) type("image/png"))}</style></svg>`,
	} {
		safe, changed, err := sanitizeText(t, svg)
		if err != nil || changed || safe != svg {
			t.Errorf("%s\nbecame %s, %v", svg, safe, err)
		}
	}
}

// forbidden is in none of the results. Text and comments are left out before.
var forbidden = regexp.MustCompile(`(?i)<\w*:?(script|foreignobject|iframe|object|embed|handler|html|div|audio)|\son\w+\s*=|javascript|evil|@import|<!DOCTYPE|<!ENTITY|xml-stylesheet|expression`)

func TestSanitizeRemoves(t *testing.T) {
	in := func(content string) string { return testSVGOpen + content + `<path id="keep"/></svg>` }
	data := func(svg string) string {
		return "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString([]byte(svg))
	}
	nested := `<svg onload="evil()"/>`
	for range svgMaxNestedImages + 1 {
		nested = `<svg xmlns:xlink="x"><image xlink:href="` + data(nested) + `"/></svg>`
	}
	for _, svg := range []string{
		in(`<script>evil()</script>`),
		in(`<script href="https://evil"/>`),
		in(`<SCRIPT>evil()</SCRIPT><sCrIpT/>`),
		in(`<s:script xmlns:s="http://www.w3.org/2000/svg">evil()</s:script>`),
		in(`<x:script xmlns:x="other">evil()</x:script>`),
		in(`<g><g><script><![CDATA[evil()]]></script></g></g>`),
		in(`<script><g><script>evil()</script></g>evil()</script>`),
		in(`<foreignObject><div xmlns="http://www.w3.org/1999/xhtml">evil</div></foreignObject>`),
		in(`<h:div xmlns:h="http://www.w3.org/1999/xhtml"><h:img src="//evil"/></h:div>`),
		in(`<h:p xmlns:h="HTTP://www.w3.org/1999/xhtml ">evil</h:p>`),
		in(`<h:p xmlns:h="http://www.w3&#46;org/1999/xhtml">evil</h:p>`),
		in(`<img src="//evil"/><evil/>`),
		in(`<iframe src="//evil"/><object data="//evil"/><embed src="//evil"/><audio src="//evil"/>`),
		in(`<handler type="application/ecmascript">evil()</handler>`),
		`<svg xmlns="http://www.w3.org/2000/svg" onload="evil()"><path id="keep"/></svg>`,
		`<svg onLoad='evil()'><path id="keep"/></svg>`,
		`<svg xmlns:e="http://www.w3.org/2001/xml-events" e:onload="evil()"><path id="keep"/></svg>`,
		`<svg ONLOAD
="evil()"><path id="keep"/></svg>`,
		in(`<path onclick="evil()" fill="red"/>`),
		in(`<a href="javascript:evil()"><path/></a>`),
		in(`<a xlink:href="JaVaScRiPt:evil()"/>`),
		in(`<a href="&#106;avascript:evil()"/>`),
		in(`<a href="&#x6A;avascript&#58;evil()"/>`),
		in(`<a href="java&#10;script:evil()"/><a href="java&#9;script:evil()"/>`),
		in(`<a href=" &#x20;javascript:evil()"/><a href="&#xa0;javascript:evil()"/>`),
		in(`<a href="https://evil"/><a href="//evil"/><a href="evil"/><a href="\\evil"/>`),
		in(`<a foo:href="javascript:evil()"/>`),
		in(`<a href="data:text/html,evil"/><a href="` + testPNG + `#evil"/>`),
		in(`<use href="https://evil#a"/><use xlink:href="evil.svg#a"/><use href="data:image/svg+xml,evil#a"/>`),
		in(`<image href="https://evil"/><image xlink:href="//evil"/><image href="file:///evil"/>`),
		in(`<image href="data:text/html,evil"/><image href="data:image/png,evil"/><image href="data:image/x-evil;base64,AAAA"/>`),
		in(`<image href="data:image/png;base64,` + base64.StdEncoding.EncodeToString([]byte(`<svg onload="evil()"/>`)) + `"/>`),
		in(`<image href="` + data(`<svg onload="evil()"/>`) + `"/>`),
		in(`<image href="DATA:Image/SVG+XML ; base64,` + data(`<svg onload="evil()"/>`)[26:] + `"/>`),
		in(`<image href="data:image/svg+xml,` + url.PathEscape(`<svg onload="evil()"/>`) + `"/>`),
		in(`<image href="data:image/svg+xml,` + url.PathEscape(`<svg onload="evil()"/>#x`) + `"/>`),
		in(`<image href="data:image/svg+xml;charset=utf-7,evil"/>`),
		in(`<feImage href="https://evil"/><image href="` + data(nested) + `"/>`),
		in(`<path fill="url(https://evil)"/><path fill="url( 'https://evil' )"/><path fill="URL(//evil)"/>`),
		in(`<path fill="u\72l(https://evil)"/><path fill="\75\72\6c(https://evil)"/><path fill="\000075 rl(https://evil)"/>`),
		in(`<path fill="u&#x5c;72l(https://evil)"/><path fill="url(ht\74ps://evil)"/><path fill="url(\23 a, evil)"/>`),
		in(`<path filter="blur(1px) url(evil.svg#a)"/><path style="fill:red;mask:url(//evil)"/><path mask="url(#a) url(evil"/>`),
		in(`<path style="background:image-set('https://evil' 1x)"/><path style="background:-webkit-image-set( url(//evil) 1x)"/>`),
		in(`<path style="--a:'https://bad';background:image-set(var(--a) 1x)"/>`),
		in(`<path style="background:/**/url(/**/https://evil)"/><path style="background:src('//evil')"/>`),
		in(`<path style="width:expression(evil())"/>`),
		in(`<path style="fill:'&#10;url(//evil)"/><path style="fill:'\'url(#a)';mask:url(//evil)"/>`),
		in(`<path style="fill:url(#a&#10;b url(//evil))"/><path style="x:url('&#10;');mask:url(//evil)"/>`),
		in(`<style>@import url(https://evil);.a{fill:red}</style>`),
		in(`<style>@import "https://evil"; @IMPORT 'evil' screen;</style>`),
		in(`<style>@\69mport "https://evil";@im\port "evil";</style>`),
		in(`<style>@im<!-- x -->port "https://evil";</style>`),
		in(`<style>@im<![CDATA[port "https://evil";]]></style>`),
		in(`<style>&#64;import "https://evil"</style>`),
		in(`<style>u@import evil;rl(x)</style>`),
		in(`<style>@media all{@import "evil"}.a{fill:url(#a)}</style>`),
		in(`<style>/* */@import/**/"evil"/* ; */;a{}</style>`),
		in(`<style>.a{fill:url(https://evil)}</style><style>.a{fill:u\72 l(//evil)}</style>`),
		in(`<style>.a{fill:url(#a)}<g>x</g><script>evil()</script></style>`),
		in(`<style>@font-face{src:url(https://evil) format("woff")}</style>`),
		in(`<style>.a{content:"\";fill:url(//evil)}</style>`),
		in(`<style>.a{content:"\\";fill:url(//evil)}</style>`),
		in(`<s:style xmlns:s="http://www.w3.org/2000/svg">@import "evil"</s:style>`),
		in(`<set attributeName="href" to="javascript:evil()"/>`),
		in(`<animate attributeName="xlink:href" values="#a;javascript:evil()"/>`),
		in(`<a><animate attributeName=" hreF " to="//evil"/></a><set attributeName="onclick" to="evil()"/>`),
		in(`<animate attributeName="fill" values="red;url(//evil)"/><animate attributeName="fill" values="';url(//evil)"/>`),
		in(`<animate attributeName="&#104;ref" to="//evil"/>`),
		in(`<g xml:base="https://evil/"><use href="#a"/></g>`),
		`<?xml version="1.0"?><?xml-stylesheet href="//evil"?><svg><path id="keep"/></svg>`,
		in(`<?evil x?>`),
		`<!DOCTYPE svg PUBLIC "-//W3C//DTD SVG 1.1//EN" "http://evil/svg11.dtd"><svg><path id="keep"/></svg>`,
		`<!DOCTYPE svg [<!ENTITY ns "http://www.w3.org/2000/svg"><!ENTITY x "javascript:evil()"><!ENTITY o "a">]><svg xmlns="&ns;"><a href="&x;"/><text>&o;&amp;</text><path id="keep"/></svg>`,
		`<!DOCTYPE svg [<!ENTITY h "http://www.w3.org/1999/xhtml">]><svg xmlns:h="&h;"><h:p>evil</h:p><path id="keep"/></svg>`,
	} {
		safe, changed, err := sanitizeText(t, svg)
		if err != nil {
			t.Errorf("%s: %v", svg, err)
			continue
		}
		if !changed {
			t.Errorf("%s wasn't changed", svg)
		}
		if m := forbidden.FindString(decodeImages(t, safe)); m != "" {
			t.Errorf("%s\nbecame %s, which has %q", svg, safe, m)
		}
		if !strings.Contains(safe, `id="keep"`) {
			t.Errorf("%s\nbecame %s", svg, safe)
		}
	}
}

// decodeImages adds the images in data URIs, and checks that the SVG is
// well-formed.
func decodeImages(t *testing.T, svg string) string {
	d := xml.NewDecoder(strings.NewReader(svg))
	for {
		if _, err := d.Token(); err == io.EOF {
			break
		} else if err != nil {
			t.Errorf("%s: %v", svg, err)
			break
		}
	}
	for _, m := range regexp.MustCompile(`data:image/svg\+xml;base64,([\w+/=]*)`).FindAllStringSubmatch(svg, -1) {
		data, _ := base64.StdEncoding.DecodeString(m[1])
		svg += decodeImages(t, string(data))
	}
	return svg
}

func TestSanitizeRejects(t *testing.T) {
	deep := strings.Repeat("<g>", 2000) + strings.Repeat("</g>", 2000)
	bomb := `<!DOCTYPE svg [<!ENTITY a "0123456789"><!ENTITY b "&a;&a;&a;&a;"><!ENTITY c "&b;&b;&b;">]><svg><text>&c;</text></svg>`
	for _, svg := range []string{
		"", "x", "<svg>", "<svg></g>", "<svg/><svg/>", "<svg/>x", "x<svg/>", "<html/>", "<div><svg/></div>", "<SVG/>",
		`<svg xmlns="http://www.w3.org/1999/xhtml"/>`, `<svg a=b/>`, `<svg a="<"/>`, "<svg>&nbsp;</svg>", "<svg>\x01</svg>",
		"<svg>\xff</svg>", "<svg \x00/>", "<svg>" + deep + "</svg>", bomb, "<svg><!-- -- --></svg>",
		"<svg><script></svg>", "<svg></script><script></svg>", `<svg><!DOCTYPE x></svg>`, "\xff\xfe<\x00s\x00v\x00g\x00/\x00>\x00",
		`<svg xmlns="http://www.w3.org/2000/svg"><a:b:c/></svg>`,
		`<!DOCTYPE svg [<!ENTITY x SYSTEM "file:///etc/passwd">]><svg><text>&x;</text></svg>`,
		`<!DOCTYPE svg [<!ENTITY x "<script/>">]><svg>&x;</svg>`,
	} {
		if safe, _, err := sanitizeText(t, svg); err == nil {
			t.Errorf("%.200q became %.200q", svg, safe)
		}
	}
}

func TestSanitizeEncodings(t *testing.T) {
	safe, changed, err := sanitizeText(t, "<?xml version=\"1.0\" encoding=\"ISO-8859-1\"?><svg><text>\xe9</text></svg>")
	if err != nil || !changed || safe != "<svg><text>é</text></svg>" {
		t.Errorf("got %q, %v, %v", safe, changed, err)
	}
	// The script would only be visible in another encoding.
	safe, changed, err = sanitizeText(t, `<?xml version="1.0" encoding="UTF-7"?><svg><text>+ADw-script+AD4-</text></svg>`)
	if err != nil || !changed || strings.Contains(safe, "encoding") {
		t.Errorf("got %q, %v, %v", safe, changed, err)
	}
	pad := strings.Repeat(" ", 2000)
	if safe, _, err = sanitizeText(t, `<?xml version="1.0" `+pad+` encoding="UTF-7"?><svg/>`); err == nil {
		t.Errorf("got %q", safe)
	}
}

func TestSafeCSS(t *testing.T) {
	for css, want := range map[string]string{
		`fill:url(#a)`:                  `fill:url(#a)`,
		`fill:url(http://x)`:            `fill: none `,
		`a:"(";b:url( "x" )`:            `a:"(";b: none `,
		`a:url("#a" foo)`:               `a:url("#a" foo)`,
		`@import "a";b:c`:               ` b:c`,
		`@import url(a;b);c:d`:          ` c:d`,
		`10url(x)`:                      `10url(x)`,
		`#url(x)`:                       `#url(x)`,
		`a:image-set("#a" type("b/c"))`: `a:image-set("#a" type("b/c"))`,
		`rotate(1) \`:                   `rotate(1) \`,
		"a:'(\n);b:url(x)":              "a:\"\"\n);b: none ",
		`a:"(;b:url(x)`:                 `a:""`,
	} {
		if got, _ := safeCSS(&renderEnv{}, css, 0); got != want {
			t.Errorf("%s became %q, want %q", css, got, want)
		}
	}
}

func TestInlineSVGIsSanitized(t *testing.T) {
	svg := newElement("svg", obj("onload", "evil()", "onClick", 1.0, "fill", "url(//evil)", "viewBox", "0 0 1 1", "xmlns:h", "http://www.w3.org/1999/xhtml", "children", []any{
		newElement("script", obj("children", "evil()")),
		newElement("foreignObject", obj("children", newElement("div", obj("children", "evil")))),
		newElement("h:iframe", obj("src", "//evil")),
		newElement("a", obj("href", "javascript:evil()", "xlinkHref", "\tjava\nscript:evil()", "children", newElement("path", obj("onmouseover", "evil()", "d", "M0 0")))),
		newElement("a", obj("href", []any{"javascript:evil()"}, "xlink:href", "//evil", "xmlns", "http://www.w3.org/1999/xhtml")),
		newElement("use", obj("href", "#ok", "xlinkHref", "evil.svg#a", "xml:base", "//evil", "xmlBase", "//evil")),
		newElement("feImage", obj("href", "https://evil")),
		newElement("set", obj("attributeName", "href", "to", "//evil")),
		newElement("animate", obj("attributeName", "xlink:href", "values", "evil")),
		newElement("rect", obj("mask", `u\72l(//evil)`, "style", obj("fill", "red;mask:url(//evil)", "clipPath", "url(#ok)", "fill:url(//evil);x", "y"))),
		newElement("style", obj("children", []any{`@imp`, newElement("x", obj("children", `ort "//evil";`)), `.ok{fill:u\72l(//evil)}`})),
		newElement("text", obj("onclick", "evil()", "fontWeight", "bold", "fill", "url(//evil)", "children", []any{"t", newElement("tspan", obj("onclick", "evil()", "children", "u"))})),
		newElement("image", obj("href", "data:image/svg+xml,"+url.PathEscape(`<svg viewBox="0 0 1 1"><script>evil()</script></svg>`))),
	}))
	var warnings []Warning
	env := &renderEnv{convertColors: false, warn: func(w Warning) { warnings = append(warnings, w) }}
	z := &svgSerializer{env: env, getEngine: func(style *svgTextStyle) svgTextEngine { return fakeTextEngine{style} }}
	src := z.image(svg, "black", nil, &svgTextStyle{fontSize: 10})
	got, err := url.PathUnescape(strings.TrimPrefix(src, "data:image/svg+xml;utf8,"))
	if err != nil {
		t.Fatal(err)
	}
	if m := forbidden.FindString(decodeImages(t, got)); m != "" {
		t.Errorf("%s has %q", got, m)
	}
	for _, want := range []string{`href="#ok"`, "url(#ok)", ".ok{", `<path d="M0 0"/>`} {
		if !strings.Contains(got, want) {
			t.Errorf("%s doesn't have %q", got, want)
		}
	}
	if len(warnings) == 0 {
		t.Error("no warnings")
	}

	filter := serializeSVGFilter(newElement("filter", obj("onload", "evil()", "children", []any{
		newElement("feImage", obj("href", "https://evil")), newElement("script", obj("children", "evil()")), newElement("feFlood", obj()),
	})), "a", "red", false)
	if filter != `<filter id="a"><feImage/><feFlood/></filter>` {
		t.Errorf("got %s", filter)
	}
}

func catchLimit(t *testing.T, name string, f func()) {
	t.Helper()
	defer func() {
		var limit *LimitError
		if err := recoverError(recover()); !errors.As(err, &limit) || limit.Limit != name {
			t.Errorf("got %v, want an error of %s", err, name)
		}
	}()
	f()
}

func TestImageLimits(t *testing.T) {
	png := func(width, height uint32) []byte {
		data := make([]byte, 40)
		copy(data, "\x89PNG\r\n\x1a\n\x00\x00\x00\x0dIHDR")
		binary.BigEndian.PutUint32(data[16:], width)
		binary.BigEndian.PutUint32(data[20:], height)
		return data
	}
	gif := []byte("GIF89a\x01\x00\x01\x00\x00\x00\x00\x2c\x00\x00\x00\x00\xff\xff\xff\xff\x00\x02\x00;")
	jpeg := []byte("\xff\xd8\xff\xe0\x00\x04\x01\x02\xff\xc0\x00\x0b\x08\x00\x01\x00\x01\x00\x00\x00\x00\xff\xff\xc0\x00\x0b\x08\xff\xff\xff\xff\x00\x00\x00\x00")
	webp := []byte("RIFF\x00\x00\x00\x00WEBPVP8X\x0a\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00VP8L\x05\x00\x00\x00\x2f\xff\xff\xff\xff\x00")
	binary.LittleEndian.PutUint32(webp[4:], uint32(len(webp)-8))
	limits := Limits{MaxImagePixels: 1000, MaxImageBytes: 500, MaxSVGBytes: 300, MaxImages: 2}
	fresh := func() *renderEnv { return &renderEnv{limits: limits} }

	// 65537 is read as 1 upstream.
	for _, data := range [][]byte{png(65537, 65537), png(1<<31, 1<<31), png(100, 100), gif, jpeg, webp} {
		catchLimit(t, "MaxImagePixels", func() { resolveImageData(fresh(), data) })
		svg := testSVGOpen + `<image href="data:image/png;base64,` + base64.StdEncoding.EncodeToString(data) + `"/></svg>`
		catchLimit(t, "MaxImagePixels", func() {
			resolveImageData(&renderEnv{limits: Limits{MaxImagePixels: 1000}}, "data:image/svg+xml,"+url.PathEscape(svg))
		})
	}
	big := strings.Repeat(" ", 600)
	catchLimit(t, "MaxImageBytes", func() { resolveImageData(fresh(), []byte(big)) })
	catchLimit(t, "MaxImageBytes", func() {
		resolveImageData(fresh(), "data:image/png;base64,"+base64.StdEncoding.EncodeToString([]byte(big)))
	})
	catchLimit(t, "MaxImageBytes", func() { resolveImageData(fresh(), "data:image/svg+xml,<svg>"+big+"</svg>") })
	catchLimit(t, "MaxSVGBytes", func() { resolveImageData(fresh(), "data:image/svg+xml,<svg>"+big[:350]+"</svg>") })
	catchLimit(t, "MaxSVGBytes", func() {
		svgNodeToImage(fresh(), newElement("svg", obj("children", newElement("path", obj("d", strings.Repeat("M", 400))))), "red", nil, nil)
	})
	catchLimit(t, "MaxImages", func() {
		preProcessNode(fresh(), []any{
			newElement("img", obj("src", png(1, 1))), newElement("img", obj("src", testPNG)), newElement("img", obj("src", testPNG)),
			newElement("img", obj("src", png(2, 2))),
		}, nil)
	})
	env := fresh()
	image := resolveImageData(env, testPNG)
	if again := resolveImageData(env, `"`+testPNG+`"`); again != image || len(env.images) != 1 {
		t.Error("it isn't cached")
	}
	catchLimit(t, "MaxImageBytes", func() {
		env := fresh()
		env.fetch = func(context.Context, string) ([]byte, string, error) { return []byte(big), "image/png", nil }
		resolveImageData(env, "https://a")
	})
}

func TestImageSources(t *testing.T) {
	for _, src := range []any{
		nil, "", jsNull, 0.0, true, obj(), "/etc/passwd", "file:///etc/passwd", "a.png", `"`, `''`, "javascript:evil()",
		"data:", "data:,", "data:text/html,<script>evil()</script>", "data:TEXT/HTML;base64,AAAA", "data:image/bmp;base64,Qk0=",
		"data:image/png;base64," + base64.StdEncoding.EncodeToString([]byte("<html/>")),
		"data:image/svg+xml,<html><svg viewBox='0 0 1 1'/></html>",
	} {
		var got resolvedImage
		if err := tryCatch(func() { got = resolveImageData(&renderEnv{}, src) }); err == nil {
			t.Errorf("%v became %v", src, got)
		}
	}
	unsafeSVG := `<svg viewBox="0 0 3 4" onload="evil()"/>`
	encoded := base64.StdEncoding.EncodeToString([]byte(unsafeSVG))
	// However it's declared, the SVG is sanitized.
	for _, src := range []any{
		[]byte(unsafeSVG), []byte("\ufeff\n" + unsafeSVG), []byte(`<?xml version="1.0"?>` + unsafeSVG),
		"data:image/svg+xml;base64," + encoded, "data:image/svg+xml;utf8," + unsafeSVG, "data:image/svg+xml," + unsafeSVG,
		"data:IMAGE/SVG+XML;base64," + encoded, "data:image/svg+xml ;a;base64," + encoded,
		"data:image/png;base64," + encoded, "data:image/png," + unsafeSVG, "data:image/x;base64," + encoded,
		"data:image/svg+xml;charset=utf-7;base64," + encoded, "data:;base64," + encoded, "data:image/svg+xml;a=b;c;d," + unsafeSVG,
	} {
		var got resolvedImage
		if err := tryCatch(func() { got = resolveImageData(&renderEnv{}, src) }); err != nil {
			t.Errorf("%s: %v", src, err)
			continue
		}
		data, ok := strings.CutPrefix(got.src, "data:image/svg+xml;base64,")
		svg, _ := base64.StdEncoding.DecodeString(data)
		if !ok || strings.Contains(string(svg), "evil") || !strings.Contains(string(svg), "viewBox") || *got.width != 3 {
			t.Errorf("%s became %s (%s)", src, got.src, svg)
		}
	}
	// The type is detected.
	png, _ := base64.StdEncoding.DecodeString(testPNG[22:])
	got := resolveImageData(&renderEnv{}, "data:image/gif;base64,"+testPNG[22:])
	if got.src != testPNG || *got.width != 1 {
		t.Errorf("got %v", got)
	}
	if got := resolveImageData(&renderEnv{}, "data:image/png,"+url.PathEscape(string(png))); !strings.HasPrefix(got.src, "data:image/png,") || got.width != nil {
		t.Errorf("got %v", got)
	}
}

func TestFetchImage(t *testing.T) {
	png, _ := base64.StdEncoding.DecodeString(testPNG[22:])
	type response struct {
		data, typ string
		err       error
	}
	responses := map[string]response{
		"https://png":     {data: string(png), typ: "text/html"},
		"https://aspng":   {data: string(png), typ: "image/svg+xml"},
		"https://svg":     {data: `<svg width="5" height="6" onload="evil()"/>`, typ: "image/svg+xml; charset=utf-8"},
		"https://badsvg":  {data: `<svg/>`, typ: "image/svg+xml"},
		"https://html":    {data: `<html/>`, typ: "text/html"},
		"https://error":   {err: errors.New("the server responded with 404")},
		"https://blocked": {err: &FatalError{Err: errors.New("blocked")}},
	}
	var warnings []string
	calls := 0
	env := &renderEnv{
		warn: func(w Warning) { warnings = append(warnings, w.Message) },
		fetch: func(_ context.Context, url string) ([]byte, string, error) {
			calls++
			r := responses[url]
			return []byte(r.data), r.typ, r.err
		},
	}
	for range 2 {
		if got := resolveImageData(env, "https://png"); got.src != testPNG || *got.width != 1 {
			t.Errorf("got %v", got)
		}
	}
	if calls != 1 {
		t.Errorf("%d calls", calls)
	}
	if got := resolveImageData(env, "https://aspng"); got.src != testPNG {
		t.Errorf("got %v", got)
	}
	if got := resolveImageData(env, "https://svg"); *got.width != 5 || *got.height != 6 || got.src != svgDataURI([]byte(`<svg width="5" height="6"/>`)) {
		t.Errorf("got %v", got)
	}
	warnings = nil
	for _, url := range []string{"https://badsvg", "https://html", "https://error"} {
		if got := resolveImageData(env, url); got != (resolvedImage{}) {
			t.Errorf("got %v", got)
		}
	}
	want := []string{
		`Can't load image https://badsvg: Failed to parse SVG image: Failed to parse SVG from https://badsvg: missing "viewBox"`,
		`Can't load image https://html: Unsupported image type: unknown. The server sent Content-Type "text/html", which is not an image format Satori can decode.`,
		`Can't load image https://error: the server responded with 404`,
	}
	if strings.Join(warnings, "\n") != strings.Join(want, "\n") {
		t.Errorf("got %q", warnings)
	}
	err := func() (err error) {
		defer boundary(&err)
		resolveImageData(env, "https://blocked")
		return nil
	}()
	if err == nil || err.Error() != "blocked" {
		t.Errorf("a fatal error doesn't end the render: %v", err)
	}
	if err := tryCatch(func() { resolveImageData(&renderEnv{}, "https://a") }); err == nil {
		t.Error("no error without fetch")
	}
}

// The SVGs of the tests of upstream aren't changed.
func TestSanitizeKeepsUpstreamImages(t *testing.T) {
	count := 0
	for _, c := range loadTree[[]struct {
		S *string
		R []string
	}](t, "image") {
		if c.S == nil || c.R == nil || !strings.HasPrefix(*c.S, "data:image/svg+xml") {
			continue
		}
		d, ok := parseDataURL(*c.S)
		if !ok {
			t.Fatal(*c.S)
		}
		if _, changed, err := sanitizeText(t, string(d.data)); err != nil || changed {
			t.Errorf("%s: %v, %v", d.data, changed, err)
		}
		count++
	}
	if count < 20 {
		t.Errorf("only %d images", count)
	}
}

// Input whose time could be quadratic.
func TestSanitizeTime(t *testing.T) {
	repeat := strings.Repeat
	const n = 200_000
	start := time.Now()
	for _, css := range []string{
		repeat("image(", n), repeat("url(", n), repeat(`url("a`, n), repeat("(", n), repeat("@import", n), repeat("@import{", n),
		repeat("/*", n), repeat(`\\`, n), repeat("1e", n), repeat("expression(", n), repeat(`image("#a" `, n), repeat("var(--a,", n), repeat(`"`, n),
	} {
		safeCSS(&renderEnv{}, css, 0)
		sanitizeText(t, `<svg><style><![CDATA[`+css+`]]></style></svg>`)
	}
	attributes := ""
	for i := range 20_000 {
		attributes += " xmlns:a" + strconv.Itoa(i) + `="b"`
	}
	for _, svg := range []string{
		"<svg" + attributes + ">" + repeat("<b:g/>", n/2) + "</svg>",
		"<svg>" + repeat("<script/>", n) + "</svg>",
		"<svg>" + repeat("<!--", n), "<svg " + repeat("a='", n), "<svg>" + repeat("&#1", n), "<!DOCTYPE " + repeat("<!ENTITY a", n),
		"<svg><style>" + repeat("a<g/>", n) + "</style></svg>",
	} {
		sanitizeText(t, svg)
	}
	if d := time.Since(start); d > 20*time.Second {
		t.Errorf("it took %v", d)
	} else {
		t.Log(d)
	}
}

func BenchmarkSanitizeSVG(b *testing.B) {
	svg := []byte(testSVGOpen + strings.Repeat(`<g transform="rotate(45)"><path fill="url(#a)" d="M0 0L10 10H5V7z" style="stroke:red;stroke-width:3"/></g>`, 1000) + `</svg>`)
	b.SetBytes(int64(len(svg)))
	for b.Loop() {
		if _, _, err := sanitizeSVG(&renderEnv{}, svg, 0); err != nil {
			b.Fatal(err)
		}
	}
}

func FuzzSanitizeSVG(f *testing.F) {
	f.Add(testSVGOpen + `<style>@import "a";b{fill:url(//x)}</style><a href="//x" onclick="y"/><image href="` + testPNG + `"/></svg>`)
	f.Add(`<!DOCTYPE svg [<!ENTITY a "b">]><svg a="&a;">&a;<script/><!-- --><![CDATA[x]]></svg>`)
	if data, err := os.ReadFile("testdata/tree_svg.json"); err == nil {
		f.Add(string(data[:min(len(data), 2000)]))
	}
	f.Fuzz(func(t *testing.T, svg string) {
		safe, changed, err := sanitizeText(t, svg)
		if err != nil {
			return
		}
		if !changed && safe != svg {
			t.Fatalf("%q became %q", svg, safe)
		}
		d := xml.NewDecoder(strings.NewReader(safe))
		d.CharsetReader = func(_ string, r io.Reader) (io.Reader, error) { return r, nil }
		for {
			token, err := d.RawToken()
			if err != nil {
				if err != io.EOF {
					t.Fatalf("%q became %q: %v", svg, safe, err)
				}
				break
			}
			switch token := token.(type) {
			case xml.Directive:
				t.Fatalf("%q became %q", svg, safe)
			case xml.StartElement:
				if svgDeniedElements[strings.ToLower(token.Name.Local)] {
					t.Fatalf("%q became %q", svg, safe)
				}
				for _, a := range token.Attr {
					local := strings.ToLower(a.Name.Local)
					if a.Name.Space != "xmlns" && strings.HasPrefix(local, "on") || local == "href" && !svgIsFragment(a.Value) && !strings.HasPrefix(strings.ToLower(svgCleanURL(a.Value)), "data:image/") {
						t.Fatalf("%q became %q", svg, safe)
					}
				}
			}
		}
	})
}

func FuzzSafeCSS(f *testing.F) {
	f.Add(`a:url(#b);@import "x";c:u\72l("d") image-set("e" 1x)`)
	f.Fuzz(func(t *testing.T, css string) {
		safe, changed := safeCSS(&renderEnv{}, css, 0)
		if !changed && safe != css {
			t.Fatalf("%q became %q", css, safe)
		}
		if _, again := safeCSS(&renderEnv{}, safe, 0); again {
			t.Fatalf("%q became %q, which isn't safe", css, safe)
		}
	})
}
