// SPDX-License-Identifier: MPL-2.0
// Derived from Satori's src/builder/clip-path.ts.

package engine

import (
	"regexp"
	"strings"
)

func genClipPathId(id string) string { return "satori_cp-" + id }
func genClipPath(id string) string   { return "url(#" + genClipPathId(id) + ")" }

func buildClipPath(a overflowArgs, style, inheritedStyle *Obj) string {
	clipPath := style.Str("clipPath")
	if clipPath == "none" {
		return ""
	}
	parser := createShapeParser(a.box.width, a.box.height, style, inheritedStyle)
	var shape *Obj
	for _, parse := range []func(string) *Obj{
		parser.parseCircle,
		parser.parseEllipse,
		parser.parsePath,
		parser.parsePolygon,
		parser.parseInset,
		parser.parseShape,
	} {
		if shape = parse(clipPath); shape != nil {
			break
		}
	}
	if shape == nil {
		return ""
	}
	attrs := shape.Clone()
	attrs.Delete("type")
	// The shape is in the coordinates of the element, which are
	// transformed with it. The transform is on the shape, as renderers
	// like librsvg would also apply one of the clip path to the clip
	// paths of the ancestors.
	transform := "translate(" + numStr(a.box.left) + ", " + numStr(a.box.top) + ")"
	if a.matrix != "" {
		transform = a.matrix + " " + transform
	}
	attrs.Set("transform", transform)
	return xmlString("clipPath", obj("id", genClipPathId(a.id), "clip-path", a.currentClipPath),
		xmlString(shape.Str("type"), attrs, ""))
}

// Elements that only define what other elements reference, and draw nothing.
var clipDefinitions = map[string]bool{
	"defs":           true,
	"clipPath":       true,
	"mask":           true,
	"filter":         true,
	"linearGradient": true,
	"radialGradient": true,
	"pattern":        true,
	"marker":         true,
	"symbol":         true,
}

// clipMaxWrappers is the most groups nestClipChains wraps elements in.
const clipMaxWrappers = 20000

var (
	clipIDAttr        = regexp.MustCompile(`\sid="([^"]+)"`)
	clipPathAttr      = regexp.MustCompile(`\sclip-path="url\(#([^)"]+)\)"`)
	clipTransformAttr = regexp.MustCompile(`\stransform="`)
)

func clipAttr(re *regexp.Regexp, attrs string) string {
	if m := re.FindStringSubmatch(attrs); m != nil {
		return m[1]
	}
	return ""
}

func clipIsNameChar(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_'
}

type clipTag struct {
	start, end  int
	closing     bool
	name, attrs string
	selfClosing bool
}

// clipNextTag finds the next tag at or after i, like the regular expression
// /<(\/?)([A-Za-z][\w:.-]*)((?:[^>"']|"[^"]*"|'[^']*')*?)(\/?)>/g.
func clipNextTag(svg string, i int) (tag clipTag, ok bool) {
	for {
		j := strings.IndexByte(svg[i:], '<')
		if j < 0 {
			return tag, false
		}
		start := i + j
		i = start + 1
		p := i
		closing := p < len(svg) && svg[p] == '/'
		if closing {
			p++
		}
		nameStart := p
		if p >= len(svg) || !clipIsNameChar(svg[p]) || svg[p] <= '9' || svg[p] == '_' {
			continue
		}
		for p < len(svg) && (clipIsNameChar(svg[p]) || svg[p] == ':' || svg[p] == '.' || svg[p] == '-') {
			p++
		}
		name := svg[nameStart:p]
		attrStart := p
		for p < len(svg) {
			switch c := svg[p]; {
			case c == '>':
				return clipTag{start, p + 1, closing, name, svg[attrStart:p], false}, true
			case c == '/' && p+1 < len(svg) && svg[p+1] == '>':
				return clipTag{start, p + 2, closing, name, svg[attrStart:p], true}, true
			case c == '"' || c == '\'':
				end := strings.IndexByte(svg[p+1:], c)
				if end < 0 {
					p = len(svg)
				} else {
					p += end + 2
				}
			default:
				p++
			}
		}
	}
}

// nestClipChains: the clip of an element inside clipping ancestors is chained to
// theirs with `clip-path` on its `<clipPath>`. librsvg ignores `clip-path` there
// (and on the shapes inside a `<clipPath>`), so in it descendants were only
// clipped by their own innermost clip and escaped every ancestor's. Where a
// chained clip is used, the element is also wrapped in groups clipped by each
// ancestor's clip: renderers that follow the chain intersect the same clips
// again, and librsvg gets the right result. Elements with their own `transform`
// keep the chain alone, since a wrapper would clip in their parent's
// coordinates.
func nestClipChains(svg string) string {
	const clipStart = "<clipPath"
	if !strings.Contains(svg, clipStart+" ") {
		return svg
	}
	parent := map[string]string{}
	for i := 0; ; {
		j := strings.Index(svg[i:], clipStart)
		if j < 0 {
			break
		}
		i += j + len(clipStart)
		if i < len(svg) && clipIsNameChar(svg[i]) {
			continue
		}
		end := strings.IndexByte(svg[i:], '>')
		if end < 0 {
			break
		}
		attrs := svg[i : i+end]
		i += end + 1
		if up := clipAttr(clipPathAttr, attrs); up != "" {
			if id := clipAttr(clipIDAttr, attrs); id != "" {
				parent[id] = up
			}
		}
	}
	if len(parent) == 0 {
		return svg
	}

	type clipChain struct {
		length           int
		key, open, close string
	}
	chains := map[string]*clipChain{}
	ancestors := func(id string) *clipChain {
		chain := chains[id]
		if chain == nil {
			var ids []string
			seen := map[string]bool{}
			for p := parent[id]; p != "" && !seen[p]; p = parent[p] {
				seen[p] = true
				ids = append(ids, p)
				if len(ids) > clipMaxWrappers {
					break
				}
			}
			chain = &clipChain{length: len(ids)}
			if chain.length <= clipMaxWrappers {
				chain.key = strings.Join(ids, " ")
				var open strings.Builder
				for i := len(ids) - 1; i >= 0; i-- {
					open.WriteString(`<g clip-path="url(#` + ids[i] + `)">`)
				}
				chain.open = open.String()
				chain.close = strings.Repeat("</g>", len(ids))
			}
			chains[id] = chain
		}
		return chain
	}

	// Shapes side by side under the same chain, like the rects and spans of an
	// element, share one set of wrappers, with the definitions between them,
	// which draw nothing, left inside as they are. Past a budget of wrappers,
	// elements keep the chain alone, which only librsvg doesn't follow.
	budget := clipMaxWrappers
	var out strings.Builder
	out.Grow(len(svg) + len(svg)/8)
	last := 0
	inClip := 0
	// Inside definitions kept in a shared wrapper, nothing is wrapped.
	kept := 0
	type closer struct {
		close string
		kept  bool
	}
	var closers []closer
	var shared *clipChain
	flush := func() {
		if shared != nil {
			out.WriteString(shared.close)
			shared = nil
		}
	}
	none := &clipChain{}
	for {
		tag, ok := clipNextTag(svg, last)
		if !ok {
			break
		}
		whole := svg[tag.start:tag.end]
		gap := svg[last:tag.start]
		if kept == 0 && jsTrim(gap) != "" {
			flush()
		}
		out.WriteString(gap)
		last = tag.end
		isClip := tag.name == "clipPath"
		if tag.closing {
			if isClip {
				inClip--
			}
			var c closer
			if n := len(closers); n > 0 {
				c = closers[n-1]
				closers = closers[:n-1]
			}
			if c.kept {
				kept--
			} else if kept == 0 {
				flush()
			}
			out.WriteString(whole)
			out.WriteString(c.close)
			continue
		}
		if kept > 0 || shared != nil && clipDefinitions[tag.name] {
			out.WriteString(whole)
			if !tag.selfClosing {
				if isClip {
					inClip++
				}
				kept++
				closers = append(closers, closer{"", true})
			}
			continue
		}
		chain := none
		if inClip == 0 && !isClip {
			if used := clipAttr(clipPathAttr, tag.attrs); used != "" && !clipTransformAttr.MatchString(tag.attrs) {
				chain = ancestors(used)
			}
		}
		if tag.selfClosing && chain.length > 0 && shared != nil && shared.key == chain.key {
			out.WriteString(whole)
			continue
		}
		flush()
		if chain.length > budget {
			chain = none
		}
		budget -= chain.length
		out.WriteString(chain.open)
		out.WriteString(whole)
		if tag.selfClosing {
			if chain.length > 0 {
				shared = chain
			}
		} else {
			if isClip {
				inClip++
			}
			closers = append(closers, closer{chain.close, false})
		}
	}
	flush()
	out.WriteString(svg[last:])
	return out.String()
}
