// SPDX-License-Identifier: MPL-2.0
// Derived from Satori's src/experimental/perspective.ts.

package engine

import (
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// SVG only has affine transforms, which can't express perspective. An element
// with perspective is drawn on its own plane, then split into triangles. Each
// triangle shows the element through the affine transform that maps its three
// corners exactly, so the error is largest inside the triangles and shrinks
// as they get smaller. The element is rendered once and reused with `<use>`.

const (
	// perspectiveTolerance is the maximum distance in px between a point's exact
	// and approximate positions. Compared with Chrome, 0.25px looks the same and
	// doubles the triangles.
	perspectiveTolerance = 0.5
	// Up to 256 grid cells, i.e. 512 triangles.
	perspectiveMaxDivisions = 32
	perspectiveMaxCells     = 256
)

// projectedElement is an element to draw with perspective. matrix maps its plane
// to the space the result is drawn in.
type projectedElement struct {
	matrix    mat4
	node      *LayoutNode
	left, top float64
	style     *Obj
	id        string
}

type perspectiveTriangle [3][2]float64

// perspectiveAffine is the affine transform mapping the triangle p to q, as
// `[a, b, c, d, e, f]` like SVG `matrix()`.
func perspectiveAffine(p, q perspectiveTriangle) [6]float64 {
	x1 := p[1][0] - p[0][0]
	y1 := p[1][1] - p[0][1]
	x2 := p[2][0] - p[0][0]
	y2 := p[2][1] - p[0][1]
	det := float64(x1*y2) - float64(x2*y1)

	solve := func(axis int) (dx, dy, offset float64) {
		u0, u1, u2 := q[0][axis], q[1][axis], q[2][axis]
		dx = (float64((u1-u0)*y2) - float64((u2-u0)*y1)) / det
		dy = (float64((u2-u0)*x1) - float64((u1-u0)*x2)) / det
		return dx, dy, u0 - float64(dx*p[0][0]) - float64(dy*p[0][1])
	}
	a, c, e := solve(0)
	b, d, f := solve(1)
	return [6]float64{a, b, c, d, e, f}
}

// perspectiveTriangulate splits the plane area into a grid of triangles, given
// as corners on the plane. It stops when yield returns false.
func perspectiveTriangulate(area box, columns, rows int, yield func(t perspectiveTriangle) bool) {
	point := func(i, j int) [2]float64 {
		return [2]float64{
			area.left + (area.width*float64(i))/float64(columns),
			area.top + (area.height*float64(j))/float64(rows),
		}
	}
	for j := 0; j < rows; j++ {
		for i := 0; i < columns; i++ {
			a, b, c, d := point(i, j), point(i+1, j), point(i+1, j+1), point(i, j+1)
			if !yield(perspectiveTriangle{a, b, c}) || !yield(perspectiveTriangle{a, c, d}) {
				return
			}
		}
	}
}

func perspectiveTessellate(svg string, m mat4, bounds box, id string) string {
	project := func(p [2]float64) (point [2]float64, w float64) {
		x, y := p[0], p[1]
		w = float64(m[3]*x) + float64(m[7]*y) + m[15]
		return [2]float64{
			(float64(m[0]*x) + float64(m[4]*y) + m[12]) / w,
			(float64(m[1]*x) + float64(m[5]*y) + m[13]) / w,
		}, w
	}
	// visible is false if a corner is behind the viewer.
	projectTriangle := func(t perspectiveTriangle) (projected perspectiveTriangle, visible bool) {
		visible = true
		for i, p := range t {
			point, w := project(p)
			projected[i] = point
			visible = visible && w > 0
		}
		return projected, visible
	}

	// Triangle edges are drawn without anti-aliasing, so that neighbors cover
	// every pixel exactly once. Extend the area so the content's own edges are
	// inside the triangles and stay anti-aliased.
	area := box{bounds.left - 1, bounds.top - 1, bounds.width + 2, bounds.height + 2}

	// Whether the largest error of a grid, checked at the center and edge
	// midpoints of each triangle, is within the tolerance.
	isExact := func(columns, rows int) bool {
		exact := true
		perspectiveTriangulate(area, columns, rows, func(t perspectiveTriangle) bool {
			projected, visible := projectTriangle(t)
			if !visible {
				return true
			}
			transform := perspectiveAffine(t, projected)
			p0, p1, p2 := t[0], t[1], t[2]
			for _, sample := range [4][2]float64{
				{(p0[0] + p1[0] + p2[0]) / 3, (p0[1] + p1[1] + p2[1]) / 3},
				{(p0[0] + p1[0]) / 2, (p0[1] + p1[1]) / 2},
				{(p1[0] + p2[0]) / 2, (p1[1] + p2[1]) / 2},
				{(p0[0] + p2[0]) / 2, (p0[1] + p2[1]) / 2},
			} {
				point, _ := project(sample)
				x := float64(transform[0]*sample[0]) + float64(transform[2]*sample[1]) + transform[4]
				y := float64(transform[1]*sample[0]) + float64(transform[3]*sample[1]) + transform[5]
				// NaN isn't within the tolerance.
				if !(paintHypot(point[0]-x, point[1]-y) <= perspectiveTolerance) {
					exact = false
					return false
				}
			}
			return true
		})
		return exact
	}

	// Use the grid with the fewest cells that keeps the error within the
	// tolerance. Perspective often distorts more along one axis, e.g. along x
	// for `rotateY()`, so columns and rows are chosen separately.
	// If none is within the tolerance, spread the most cells evenly.
	gridColumns, gridRows := 16, 16
	cells := perspectiveMaxCells + 1
	for columns := 1; columns <= perspectiveMaxDivisions; columns++ {
		for rows := 1; rows <= perspectiveMaxDivisions && columns*rows < cells; rows++ {
			if isExact(columns, rows) {
				gridColumns, gridRows = columns, rows
				cells = columns * rows
				break
			}
		}
	}

	// Each triangle is drawn through a mask, not a clip path: renderers
	// antialias clip paths even with `crispEdges` (Chrome does), so two
	// triangles meeting exactly would each cover half of the pixels on their
	// shared edge, leaving a seam that the background shows through. The shape
	// in a mask is painted, where `crispEdges` is honored, so every pixel
	// belongs to exactly one triangle: no seams, and nothing is drawn twice.
	var masks, pieces strings.Builder
	index := -1
	perspectiveTriangulate(area, gridColumns, gridRows, func(t perspectiveTriangle) bool {
		index++
		p, visible := projectTriangle(t)
		// Parts behind the viewer aren't drawn.
		if !visible {
			return true
		}

		// Element IDs never contain `_`, so these can't collide with them.
		maskID := id + "_" + strconv.Itoa(index)
		x := math.Floor(min(p[0][0], p[1][0], p[2][0])) - 1
		y := math.Floor(min(p[0][1], p[1][1], p[2][1])) - 1
		corners := make([]string, len(p))
		for i, corner := range p {
			corners[i] = numStr(paintFixedNum(corner[0], 3)) + "," + numStr(paintFixedNum(corner[1], 3))
		}
		masks.WriteString(xmlString("mask", obj(
			"id", maskID,
			"maskUnits", "userSpaceOnUse",
			"x", x,
			"y", y,
			"width", math.Ceil(max(p[0][0], p[1][0], p[2][0]))+1-x,
			"height", math.Ceil(max(p[0][1], p[1][1], p[2][1]))+1-y,
		), xmlString("path", obj(
			"d", "M"+strings.Join(corners, "L")+"Z",
			"fill", "#fff",
			"shape-rendering", "crispEdges",
		), "")))
		pieces.WriteString(xmlString("g", obj("mask", "url(#"+maskID+")"), xmlString("use", obj(
			"href", "#"+id,
			"transform", mat4Format(perspectiveAffine(t, p)),
		), "")))
		return true
	})

	return xmlString("defs", obj(), xmlString("g", obj("id", id), svg)+masks.String()) + pieces.String()
}

// perspectiveBounds is the area an element and its descendants occupy before
// transforms, in absolute coordinates, as left, top, right and bottom.
func perspectiveBounds(node *LayoutNode, left, top float64) [4]float64 {
	bounds := [4]float64{left, top, left + node.layout.width, top + node.layout.height}
	for _, child := range node.children {
		inner := perspectiveBounds(child, left+child.layout.left, top+child.layout.top)
		bounds[0] = min(bounds[0], inner[0])
		bounds[1] = min(bounds[1], inner[1])
		bounds[2] = max(bounds[2], inner[2])
		bounds[3] = max(bounds[3], inner[3])
	}
	return bounds
}

var (
	perspectiveDefinitions = []string{"mask", "clipPath", "defs", "pattern", "filter", "linearGradient", "radialGradient"}
	perspectiveShape       = regexp.MustCompile(`<(?:rect|path|image|text|use|circle|ellipse|line|polygon|polyline)\b`)
)

// perspectiveDrawsShapes is whether there are shapes outside of definitions,
// which are skipped like by the original's
// /<(mask|clipPath|...)\b[\s\S]*?<\/\1>/g.
func perspectiveDrawsShapes(svg string) bool {
	var rest strings.Builder
	last := 0
	unclosed := map[string]bool{}
	for i := 0; ; {
		j := strings.IndexByte(svg[i:], '<')
		if j < 0 {
			break
		}
		start := i + j
		i = start + 1
		end := i
		for end < len(svg) && clipIsNameChar(svg[end]) {
			end++
		}
		name := svg[i:end]
		if !slices.Contains(perspectiveDefinitions, name) || unclosed[name] {
			continue
		}
		closing := "</" + name + ">"
		k := strings.Index(svg[end:], closing)
		if k < 0 {
			unclosed[name] = true
			continue
		}
		rest.WriteString(svg[last:start])
		last = end + k + len(closing)
		i = last
	}
	rest.WriteString(svg[last:])
	return perspectiveShape.MatchString(rest.String())
}

// projectPlane draws an element with perspective. svg is the element and its
// flat descendants, drawn on the element's plane. References to clip paths and
// masks inherited from ancestors are moved outside, because those are defined in
// the space the projected result is drawn in.
func projectPlane(svg string, e projectedElement) string {
	// Skip elements that draw nothing themselves, such as a `preserve-3d`
	// container: everything is inside definitions like masks and clip paths.
	if !perspectiveDrawsShapes(svg) {
		return svg
	}

	clipPath := paintURL(e.style.Get("_inheritedClipPathId"))
	mask := paintURL(e.style.Get("_inheritedMaskId"))
	if clipPath != nil {
		svg = strings.ReplaceAll(svg, `clip-path="`+str(clipPath)+`"`, "")
	}
	if mask != nil {
		svg = strings.ReplaceAll(svg, `mask="`+str(mask)+`"`, "")
	}

	// Include the area of shadows, which are drawn outside the box.
	shadow := 0.0
	shadows, _ := e.style.Get("boxShadow").([]*boxShadowValue)
	for _, s := range shadows {
		if s == nil || s.inset {
			continue
		}
		spread := toNumber(s.spreadRadius)
		if spread != spread {
			spread = 0
		}
		shadow = max(shadow, max(math.Abs(toNumber(s.offsetX)), math.Abs(toNumber(s.offsetY)))+
			float64(toNumber(s.blurRadius)*2)+max(spread, 0))
	}
	bounds := perspectiveBounds(e.node, e.left, e.top)
	projected := perspectiveTessellate(svg, e.matrix, box{
		left:   bounds[0] - shadow,
		top:    bounds[1] - shadow,
		width:  bounds[2] - bounds[0] + float64(shadow*2),
		height: bounds[3] - bounds[1] + float64(shadow*2),
	}, "satori_pp-"+e.id)

	if clipPath == nil && mask == nil {
		return projected
	}
	return xmlString("g", obj("clip-path", clipPath, "mask", mask), projected)
}
