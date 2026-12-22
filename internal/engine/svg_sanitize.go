// SPDX-License-Identifier: MPL-2.0

package engine

import (
	"bytes"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"unicode/utf8"
)

// SVG images are untrusted, and so are inline <svg> elements, while the output may
// be shown in browsers. So scripts, event handlers, foreign content, and references
// to anything outside of the image are removed from them. Upstream has nothing like
// this.

const (
	// svgMaxNestedImages is how deep SVGs in data URIs of SVGs may be nested.
	svgMaxNestedImages = 3
	// svgMaxDepth is how deep the elements of an SVG may be nested. The
	// rasterizer runs out of stack a bit above 300.
	svgMaxDepth = 250
	svgNS       = "http://www.w3.org/2000/svg"
)

// svgDeniedElements can run or embed something, or are for HTML. The names are in
// lower case.
var svgDeniedElements = treeSet(
	"script", "foreignobject", "iframe", "object", "embed", "frame", "frameset",
	"applet", "portal", "fencedframe", "handler", "listener", "link", "meta", "base",
	"audio", "video", "canvas", "html", "head", "body",
)

// svgElements are the elements of SVG that are kept in embedded documents.
var svgElements = treeSet(
	"a", "altglyph", "altglyphdef", "altglyphitem", "animate", "animatecolor",
	"animatemotion", "animatetransform", "circle", "clippath", "color-profile",
	"cursor", "defs", "desc", "discard", "ellipse", "feblend", "fecolormatrix",
	"fecomponenttransfer", "fecomposite", "feconvolvematrix", "fediffuselighting",
	"fedisplacementmap", "fedistantlight", "fedropshadow", "feflood", "fefunca",
	"fefuncb", "fefuncg", "fefuncr", "fegaussianblur", "feimage", "femerge",
	"femergenode", "femorphology", "feoffset", "fepointlight", "fespecularlighting",
	"fespotlight", "fetile", "feturbulence", "filter", "flowdiv", "flowline",
	"flowpara", "flowregion", "flowregionexclude", "flowroot", "flowspan", "font",
	"font-face", "font-face-format", "font-face-name", "font-face-src",
	"font-face-uri", "g", "glyph", "glyphref", "hatch", "hatchpath", "hkern",
	"image", "line", "lineargradient", "marker", "mask", "mesh", "meshgradient",
	"meshpatch", "meshrow", "metadata", "missing-glyph", "mpath", "path", "pattern",
	"polygon", "polyline", "radialgradient", "rect", "set", "solidcolor", "stop",
	"style", "svg", "switch", "symbol", "text", "textpath", "title", "tref", "tspan",
	"use", "view", "vkern",
)

var svgAnimationElements = treeSet("animate", "set", "animatecolor", "animatemotion", "animatetransform")

// svgURLAttributes refer to something external in HTML, or change what references
// are relative to. SVG doesn't need any of them.
var svgURLAttributes = treeSet(
	"src", "srcset", "srcdoc", "action", "formaction", "poster", "background",
	"ping", "base", "codebase", "classid", "archive", "longdesc", "manifest",
	"profile",
)

// svgLocalName is the name of an element or attribute in lower case, without its
// prefix.
func svgLocalName(name string) string {
	return strings.ToLower(name[strings.LastIndexByte(name, ':')+1:])
}

// svgAnimatesUnsafe is whether an animation element with an attributeName changes
// something that's checked otherwise.
func svgAnimatesUnsafe(element, attributeName string) bool {
	if !svgAnimationElements[element] {
		return false
	}
	name := svgLocalName(jsTrim(attributeName))
	return name == "href" || name == "style" || strings.HasPrefix(name, "on") || svgURLAttributes[name]
}

// safeSVGAttribute returns the value that an attribute may have, or false if it
// must be removed. element is a local name in lower case.
func safeSVGAttribute(env *renderEnv, element, name, value string, depth int) (safe string, ok bool) {
	local := svgLocalName(name)
	switch {
	case strings.HasPrefix(local, "on"), svgURLAttributes[local]:
		return "", false
	case local == "href":
		if element == "image" || element == "feimage" {
			safe, verdict := safeURL(env, value, false, depth)
			return safe, verdict != urlUnsafe
		}
		return value, svgIsFragment(value)
	case svgAnimationElements[element] && (local == "values" || local == "from" || local == "to" || local == "by"):
		// Every value is parsed on its own.
		for value := range strings.SplitSeq(value, ";") {
			if _, changed := safeCSS(env, value, depth); changed {
				return "", false
			}
		}
	}
	safe, _ = safeCSS(env, value, depth)
	return safe, true
}

func isUnsafeNamespace(uri string) bool {
	uri = strings.ToLower(jsTrim(uri))
	return strings.Contains(uri, "w3.org/1999/xhtml") || strings.Contains(uri, "w3.org/1998/math")
}

type urlVerdict int

const (
	urlSafe urlVerdict = iota
	urlUnsafe
	// urlRewritten is for a data URI with an SVG that had something unsafe.
	urlRewritten
)

// svgCleanURL removes what URL parsers ignore.
func svgCleanURL(url string) string {
	url = strings.TrimFunc(url, func(r rune) bool { return r <= ' ' })
	if strings.ContainsAny(url, "\t\r\n") {
		url = strings.NewReplacer("\t", "", "\r", "", "\n", "").Replace(url)
	}
	return url
}

func svgIsFragment(url string) bool {
	url = svgCleanURL(url)
	return url == "" || url[0] == '#'
}

// safeURL checks a URL that an SVG refers to. Only fragments and images in data
// URIs are safe, and fonts in CSS.
func safeURL(env *renderEnv, url string, css bool, depth int) (string, urlVerdict) {
	if svgIsFragment(url) {
		return url, urlSafe
	}
	d, ok := parseDataURL(svgCleanURL(url))
	if !ok {
		return "", urlUnsafe
	}
	switch d.mime {
	case "image/png", "image/jpeg", "image/jpg", "image/gif", "image/webp", "image/apng":
		typ := detectContentType(d.data)
		if !isRasterType(typ) {
			return "", urlUnsafe
		}
		if err := tryCatch(func() { getRasterSize(env, typ, d.data) }); err != nil {
			return "", urlUnsafe
		}
		return url, urlSafe
	case imageSVG:
		if depth >= svgMaxNestedImages {
			return "", urlUnsafe
		}
		safe, changed, err := sanitizeSVG(env, d.data, depth+1)
		if err != nil {
			// Browsers end the data at a fragment.
			data, _, found := bytes.Cut(d.data, []byte("#"))
			if !found {
				return "", urlUnsafe
			}
			if safe, _, err = sanitizeSVG(env, data, depth+1); err != nil {
				return "", urlUnsafe
			}
			changed = true
		}
		if changed || !d.plain {
			return svgDataURI(safe), urlRewritten
		}
		return url, urlSafe
	}
	if css && (strings.HasPrefix(d.mime, "font/") || strings.HasPrefix(d.mime, "application/font") ||
		strings.HasPrefix(d.mime, "application/x-font") || d.mime == "application/vnd.ms-fontobject") {
		return url, urlSafe
	}
	return "", urlUnsafe
}

func svgDataURI(data []byte) string {
	return "data:" + imageSVG + ";base64," + base64.StdEncoding.EncodeToString(data)
}

type dataURL struct {
	mime string
	data []byte
	// plain is whether the parameters don't change how the data is read.
	plain bool
}

// parseDataURL parses a data URI like browsers do.
func parseDataURL(url string) (d dataURL, ok bool) {
	if len(url) < 5 || !strings.EqualFold(url[:5], "data:") {
		return d, false
	}
	header, body, ok := strings.Cut(url[5:], ",")
	if !ok {
		return d, false
	}
	parts := strings.Split(header, ";")
	d.mime = strings.ToLower(jsTrim(parts[0]))
	d.plain = true
	isBase64 := false
	for i, part := range parts[1:] {
		part = strings.ToLower(jsTrim(part))
		if part == "base64" && i == len(parts)-2 {
			isBase64 = true
		} else if part != "" && !svgPlainParameters[part] {
			d.plain = false
		}
	}
	d.data = svgPercentDecode(body)
	if isBase64 {
		if d.data, ok = decodeBase64(string(d.data)); !ok {
			return d, false
		}
	}
	return d, true
}

var svgPlainParameters = treeSet("utf8", "utf-8", "charset=utf8", "charset=utf-8", "charset=us-ascii", `charset="utf-8"`)

// svgPercentDecode decodes percent-encoded bytes, and keeps invalid ones as they
// are.
func svgPercentDecode(s string) []byte {
	b := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == '%' && i+2 < len(s) {
			if hi, lo := svgHexDigit(s[i+1]), svgHexDigit(s[i+2]); hi >= 0 && lo >= 0 {
				b = append(b, byte(hi<<4|lo))
				i += 2
				continue
			}
		}
		b = append(b, s[i])
	}
	return b
}

func svgHexDigit(c byte) int {
	switch {
	case c >= '0' && c <= '9':
		return int(c - '0')
	case c|0x20 >= 'a' && c|0x20 <= 'f':
		return int(c|0x20-'a') + 10
	}
	return -1
}

// svgPlainEncodings have the characters of ASCII as in UTF-8.
var svgPlainEncodings = treeSet("utf-8", "utf8", "us-ascii", "ascii", "iso-8859-1", "latin1", "windows-1252")

var (
	svgEncodingRegexp = regexp.MustCompile(`^(?:\x{feff})?<\?xml[^>]*?\sencoding\s*=\s*["']([^"'>]*)["']`)
	svgEntityRegexp   = regexp.MustCompile(`<!ENTITY\s+([A-Za-z_][\w.-]*)\s+(?:"([^"<&%]{0,100})"|'([^'<&%]{0,100})')\s*>`)
)

var errMalformedSVG = errors.New("malformed SVG")

func svgMalformed(format string, args ...any) error {
	return fmt.Errorf("%w: %s", errMalformedSVG, fmt.Sprintf(format, args...))
}

// sanitizeSVG removes what's unsafe from an SVG document, and returns a harmless
// one unchanged. It fails if the document isn't well-formed, as then it's unknown
// what others make of it.
func sanitizeSVG(env *renderEnv, data []byte, depth int) (safe []byte, changed bool, err error) {
	checkSVGSize(env, len(data))
	safe, changed, err = rewriteSVG(env, data, depth)
	if err != nil || !changed {
		return safe, changed, err
	}
	checkSVGSize(env, len(safe))
	// The result must be a fixed point.
	if _, again, err := rewriteSVG(env, safe, depth); err != nil {
		return nil, false, err
	} else if again {
		return nil, false, svgMalformed("it can't be sanitized")
	}
	return safe, true, nil
}

func checkSVGSize(env *renderEnv, size int) {
	if limit := env.limits.MaxSVGBytes; limit > 0 && size > limit {
		abort(&LimitError{Limit: "MaxSVGBytes", Max: int64(limit)})
	}
}

// svgNamespace is a namespace declaration in scope.
type svgNamespace struct {
	outer       *svgNamespace
	prefix, uri string
	// count is how many are in scope.
	count int
}

func (n *svgNamespace) declare(prefix, uri string) *svgNamespace {
	inner := &svgNamespace{outer: n, prefix: prefix, uri: uri, count: 1}
	if n != nil {
		inner.count += n.count
	}
	return inner
}

func (n *svgNamespace) lookup(prefix string) string {
	for ; n != nil; n = n.outer {
		if n.prefix == prefix {
			return n.uri
		}
	}
	return ""
}

type svgFrame struct {
	name       string
	namespaces *svgNamespace
}

type svgEdit struct {
	start, end int
	text       string
}

type svgRewriter struct {
	env   *renderEnv
	data  []byte
	depth int
	stack []svgFrame
	edits []svgEdit
	// entities are the ones of the document type, which is removed.
	entities map[string]string
	// removedAt is the length of the stack in a removed element, or 0, and
	// removedFrom is where it starts.
	removedAt, removedFrom int
	// styleAt is the length of the stack in a <style>, or 0.
	styleAt, styleFrom, styleEdits int
	style                          strings.Builder
	// grown is how much text the edits added.
	grown int
}

func svgRawName(name xml.Name) string {
	if name.Space != "" {
		return name.Space + ":" + name.Local
	}
	return name.Local
}

func svgEscape(b *strings.Builder, s string) { _ = xml.EscapeText(b, []byte(s)) }

func rewriteSVG(env *renderEnv, data []byte, depth int) ([]byte, bool, error) {
	recoded := false
	dropDeclaration := false
	if m := svgEncodingRegexp.FindSubmatch(data[:min(len(data), 1024)]); m != nil {
		encoding := strings.ToLower(string(m[1]))
		switch {
		case encoding == "utf-8" || encoding == "utf8":
		case !svgPlainEncodings[encoding]:
			dropDeclaration = true
		case bytes.IndexFunc(data, func(r rune) bool { return r >= 0x80 }) >= 0:
			// Latin-1.
			var b bytes.Buffer
			for _, c := range data {
				b.WriteRune(rune(c))
			}
			data = b.Bytes()
			recoded, dropDeclaration = true, true
		}
	}
	if !utf8.Valid(data) {
		return nil, false, svgMalformed("invalid UTF-8")
	}

	r := &svgRewriter{env: env, data: data, depth: depth, entities: map[string]string{}}
	d := xml.NewDecoder(bytes.NewReader(data))
	d.Entity = r.entities
	d.CharsetReader = func(encoding string, input io.Reader) (io.Reader, error) {
		if !dropDeclaration && !svgPlainEncodings[strings.ToLower(encoding)] {
			return nil, svgMalformed("unsupported encoding %q", encoding)
		}
		return input, nil
	}
	hasRoot := false
	for {
		env.tick()
		start := int(d.InputOffset())
		token, err := d.RawToken()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, false, svgMalformed("%s", err.Error())
		}
		end := int(d.InputOffset())
		switch token := token.(type) {
		case xml.StartElement:
			if len(r.stack) == 0 && hasRoot {
				return nil, false, svgMalformed("it has several root elements")
			}
			hasRoot = true
			if err := r.startElement(token, start, end); err != nil {
				return nil, false, err
			}
		case xml.EndElement:
			if len(r.stack) == 0 || r.stack[len(r.stack)-1].name != svgRawName(token.Name) {
				return nil, false, svgMalformed("</%s> doesn't match", svgRawName(token.Name))
			}
			r.endElement(start, end)
		case xml.CharData:
			if len(r.stack) == 0 {
				text := string(token)
				if start == 0 {
					text = strings.TrimPrefix(text, "\ufeff")
				}
				if strings.Trim(text, " \t\r\n") != "" {
					return nil, false, svgMalformed("it has text outside of the root element")
				}
			} else if r.styleAt > 0 && r.removedAt == 0 {
				r.style.Write(token)
			}
			if len(r.entities) > 0 && bytes.IndexByte(data[start:end], '&') >= 0 {
				var b strings.Builder
				svgEscape(&b, string(token))
				r.edit(start, end, b.String())
			}
		case xml.ProcInst:
			isDeclaration := token.Target == "xml" && (start == 0 || start == 3 && bytes.HasPrefix(data, []byte("\ufeff")))
			if !isDeclaration || dropDeclaration {
				r.edit(start, end, "")
			}
		case xml.Directive:
			if len(r.stack) > 0 || hasRoot {
				return nil, false, svgMalformed("it has a misplaced directive")
			}
			for _, m := range svgEntityRegexp.FindAllSubmatch(token, 100) {
				if name := string(m[1]); r.entities[name] == "" {
					r.entities[name] = string(m[2]) + string(m[3])
				}
			}
			r.edit(start, end, "")
		}
		if limit := env.limits.MaxSVGBytes; limit > 0 {
			checkSVGSize(env, r.grown)
		} else if r.grown > 8*len(data)+1<<20 {
			return nil, false, svgMalformed("its entities are too large")
		}
	}
	if len(r.stack) > 0 || !hasRoot {
		return nil, false, svgMalformed("it's incomplete")
	}
	if len(r.edits) == 0 {
		return data, recoded, nil
	}
	var b bytes.Buffer
	last := 0
	for _, e := range r.edits {
		b.Write(data[last:e.start])
		b.WriteString(e.text)
		last = e.end
	}
	b.Write(data[last:])
	return b.Bytes(), true, nil
}

func (r *svgRewriter) edit(start, end int, text string) {
	if r.removedAt == 0 {
		r.edits = append(r.edits, svgEdit{start, end, text})
		r.grown += len(text)
	}
}

func (r *svgRewriter) startElement(e xml.StartElement, start, end int) error {
	name := svgRawName(e.Name)
	if strings.Count(name, ":") > 1 || strings.HasPrefix(name, ":") || strings.HasSuffix(name, ":") {
		return svgMalformed("invalid name %q", name)
	}
	var namespaces *svgNamespace
	if n := len(r.stack); n > 0 {
		namespaces = r.stack[n-1].namespaces
	}
	for _, attr := range e.Attr {
		if attr.Name.Space == "xmlns" {
			namespaces = namespaces.declare(attr.Name.Local, attr.Value)
		} else if attr.Name.Space == "" && attr.Name.Local == "xmlns" {
			namespaces = namespaces.declare("", attr.Value)
		}
	}
	if namespaces != nil && namespaces.count > 1000 {
		return svgMalformed("it has too many namespaces")
	}
	isRoot := len(r.stack) == 0
	r.stack = append(r.stack, svgFrame{name, namespaces})
	if len(r.stack) > svgMaxDepth {
		return svgMalformed("its elements are nested too deeply")
	}
	if r.removedAt > 0 {
		return nil
	}

	local := svgLocalName(name)
	uri := namespaces.lookup(e.Name.Space)
	isSVG := uri == svgNS || uri == ""
	if isRoot && (e.Name.Local != "svg" || !isSVG) {
		return svgMalformed("its root element is <%s>", name)
	}
	remove := svgDeniedElements[local] || isUnsafeNamespace(uri) || isSVG && !svgElements[local]
	if r.styleAt > 0 {
		// <style> has only text.
		remove = true
	}

	type attribute struct{ name, value string }
	attributes := make([]attribute, 0, len(e.Attr))
	changed := len(r.entities) > 0 && bytes.IndexByte(r.data[start:end], '&') >= 0
	for _, attr := range e.Attr {
		a := attribute{svgRawName(attr.Name), attr.Value}
		if attr.Name.Space == "xmlns" || attr.Name.Space == "" && attr.Name.Local == "xmlns" {
			attributes = append(attributes, a)
			continue
		}
		if strings.EqualFold(attr.Name.Local, "attributeName") && svgAnimatesUnsafe(local, a.value) {
			remove = true
		}
		if remove {
			break
		}
		safe, ok := safeSVGAttribute(r.env, local, a.name, a.value, r.depth)
		if !ok {
			changed = true
			continue
		}
		if safe != a.value {
			a.value = safe
			changed = true
		}
		attributes = append(attributes, a)
	}
	if remove {
		r.removedAt, r.removedFrom = len(r.stack), start
		return nil
	}
	if changed {
		var b strings.Builder
		b.WriteString("<" + name)
		for _, a := range attributes {
			b.WriteString(" " + a.name + `="`)
			svgEscape(&b, a.value)
			b.WriteString(`"`)
		}
		if r.data[end-2] == '/' {
			b.WriteString("/")
		}
		b.WriteString(">")
		r.edit(start, end, b.String())
	}
	if isSVG && local == "style" {
		r.styleAt, r.styleFrom, r.styleEdits = len(r.stack), end, len(r.edits)
		r.style.Reset()
	}
	return nil
}

func (r *svgRewriter) endElement(start, end int) {
	depth := len(r.stack)
	r.stack = r.stack[:depth-1]
	if r.removedAt > 0 {
		if r.removedAt == depth {
			r.removedAt = 0
			r.edit(r.removedFrom, end, "")
		}
		return
	}
	if r.styleAt == depth {
		r.styleAt = 0
		// Its text can be in several parts, with comments in between.
		css, changed := safeCSS(r.env, r.style.String(), r.depth)
		if changed || len(r.edits) > r.styleEdits {
			r.edits = r.edits[:r.styleEdits]
			var b strings.Builder
			svgEscape(&b, css)
			r.edit(r.styleFrom, start, b.String())
		}
	}
}
