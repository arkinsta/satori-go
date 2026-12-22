// SPDX-License-Identifier: MPL-2.0
// Derived from Satori's src/builder/transform.ts.

package engine

import (
	"math"
	"strings"
)

// Every element draws its shapes on its own plane: z = 0, in the absolute
// layout coordinates computed by the layout engine. A 4x4 matrix
// (transformState.world) maps that plane to the space the shapes are drawn in.
// Without perspective, the mapping is affine and becomes an SVG `matrix()`. With
// perspective it isn't, and the element is either drawn with a projection (see
// projectPlane), or approximated by an affine mapping.
//
// https://drafts.csswg.org/css-transforms-2/#3d-rendering-contexts

// mat4 is a 4x4 matrix in column-major order, like the arguments of
// `matrix3d()`. It always has 16 items and is never modified.
type mat4 []float64

type transformState struct {
	// world maps the element's plane to the space its shapes are drawn in.
	world mat4
	// base and local are the element's 3D transform since the last flattening,
	// and the mapping of the plane it was flattened onto: world = base · local.
	// Elements in the same 3D rendering context share base, and local gives their
	// depth.
	base, local mat4
	// preserve3d is whether children keep their 3D position.
	preserve3d bool
	// perspective is the `perspective` property, applied to children, or nil.
	perspective mat4
	// projection is set if the element's mapping isn't affine and it's drawn with
	// a projection instead: its shapes and flat descendants are then drawn on its
	// own plane (world is the identity) and the result is projected with it.
	projection mat4
	// behindViewer is whether the element is entirely behind the viewer, so it
	// isn't drawn.
	behindViewer bool
}

// transformList is the value of the "transform" style. It's compared by
// identity to tell whether an element inherits it.
type transformList struct {
	functions []transformFunction
	parent    *transformList
	state     *transformState
}

type transformStateArgs struct {
	functions           []transformFunction
	box                 box
	origin              *transformOrigin
	parent              *transformState
	preserve3d          bool
	perspectiveDistance *float64
	perspectiveOrigin   *transformOrigin
	canProject          bool
}

var (
	mat4Identity = mat4{
		1, 0, 0, 0,
		0, 1, 0, 0,
		0, 0, 1, 0,
		0, 0, 0, 1,
	}
	// mat4Flatten drops the z coordinate, flattening 3D content onto the
	// z = 0 plane.
	mat4Flatten = mat4{
		1, 0, 0, 0,
		0, 1, 0, 0,
		0, 0, 0, 0,
		0, 0, 0, 1,
	}
	rootTransformState = &transformState{
		world: mat4Identity,
		base:  mat4Identity,
		local: mat4Identity,
	}
)

// mat4Multiply is a · b, i.e. b is applied first.
func mat4Multiply(a, b mat4) mat4 {
	result := make(mat4, 16)
	for column := 0; column < 4; column++ {
		for row := 0; row < 4; row++ {
			result[column*4+row] = float64(a[row]*b[column*4]) +
				float64(a[4+row]*b[column*4+1]) +
				float64(a[8+row]*b[column*4+2]) +
				float64(a[12+row]*b[column*4+3])
		}
	}
	return result
}

func mat4Translate(x, y, z float64) mat4 {
	return mat4{
		1, 0, 0, 0,
		0, 1, 0, 0,
		0, 0, 1, 0,
		x, y, z, 1,
	}
}

func mat4Scale(x, y, z float64) mat4 {
	return mat4{
		x, 0, 0, 0,
		0, y, 0, 0,
		0, 0, z, 0,
		0, 0, 0, 1,
	}
}

func mat4Rotate(x, y, z, degrees float64) mat4 {
	length := paintHypot(x, y, z)
	// A zero vector means no rotation.
	if length == 0 || length != length {
		return mat4Identity
	}
	x /= length
	y /= length
	z /= length

	radians := (degrees * math.Pi) / 180
	c := paintCos(radians)
	s := paintSin(radians)
	t := 1 - c
	xs, ys, zs := float64(x*s), float64(y*s), float64(z*s)
	xy, xz, yz := float64(t*x*y), float64(t*x*z), float64(t*y*z)
	return mat4{
		float64(t*x*x) + c, xy + zs, xz - ys, 0,
		xy - zs, float64(t*y*y) + c, yz + xs, 0,
		xz + ys, yz - xs, float64(t*z*z) + c, 0,
		0, 0, 0, 1,
	}
}

func mat4Skew(xDegrees, yDegrees float64) mat4 {
	x := paintTan((xDegrees * math.Pi) / 180)
	y := paintTan((yDegrees * math.Pi) / 180)
	return mat4{
		1, y, 0, 0,
		x, 1, 0, 0,
		0, 0, 1, 0,
		0, 0, 0, 1,
	}
}

func mat4Perspective(distance float64) mat4 {
	// `perspective(none)` is resolved to Infinity, which gives the identity.
	// Distances below 1px are clamped to 1px, like browsers do.
	d := -1 / max(distance, 1)
	return mat4{
		1, 0, 0, 0,
		0, 1, 0, 0,
		0, 0, 1, d,
		0, 0, 0, 1,
	}
}

func mat4ToMatrix(fn transformFunction, width, height float64) mat4 {
	arg := func(i int) any {
		if i < len(fn.args) {
			return fn.args[i]
		}
		return nil
	}
	// A number, or NaN.
	num := func(i int) float64 {
		if n, ok := arg(i).(float64); ok {
			return n
		}
		return math.NaN()
	}
	// Percentages are only allowed in X and Y translations.
	resolve := func(i int, size float64) float64 {
		switch v := arg(i).(type) {
		case float64:
			return v
		case string:
			return (parseFloat(v) / 100) * size
		case *calcLength:
			if v != nil && v.calc != nil {
				return v.calc(size)
			}
		}
		return 0
	}
	switch fn.name {
	case "matrix":
		return mat4{
			num(0), num(1), 0, 0,
			num(2), num(3), 0, 0,
			0, 0, 1, 0,
			num(4), num(5), 0, 1,
		}
	case "matrix3d":
		m := make(mat4, 16)
		for i := range m {
			m[i] = num(i)
		}
		return m
	case "translate":
		return mat4Translate(resolve(0, width), resolve(1, height), 0)
	case "translateX":
		return mat4Translate(resolve(0, width), 0, 0)
	case "translateY":
		return mat4Translate(0, resolve(0, height), 0)
	case "translateZ":
		return mat4Translate(0, 0, num(0))
	case "translate3d":
		return mat4Translate(resolve(0, width), resolve(1, height), num(2))
	case "scale":
		if arg(1) == nil {
			return mat4Scale(num(0), num(0), 1)
		}
		return mat4Scale(num(0), num(1), 1)
	case "scaleX":
		return mat4Scale(num(0), 1, 1)
	case "scaleY":
		return mat4Scale(1, num(0), 1)
	case "scaleZ":
		return mat4Scale(1, 1, num(0))
	case "scale3d":
		return mat4Scale(num(0), num(1), num(2))
	case "rotate", "rotateZ":
		return mat4Rotate(0, 0, 1, num(0))
	case "rotateX":
		return mat4Rotate(1, 0, 0, num(0))
	case "rotateY":
		return mat4Rotate(0, 1, 0, num(0))
	case "rotate3d":
		return mat4Rotate(num(0), num(1), num(2), num(3))
	case "skew":
		if arg(1) == nil {
			return mat4Skew(num(0), 0)
		}
		return mat4Skew(num(0), num(1))
	case "skewX":
		return mat4Skew(num(0), 0)
	case "skewY":
		return mat4Skew(0, num(0))
	case "perspective":
		return mat4Perspective(num(0))
	}
	throw("Invalid transform function: \"%s\".", fn.name)
	return nil
}

// mat4AroundOrigin wraps a matrix so it applies around an origin given
// relative to a box.
func mat4AroundOrigin(matrix mat4, b box, origin *transformOrigin) mat4 {
	if origin == nil {
		origin = &transformOrigin{}
	}
	resolve := func(absolute, relative *float64, size float64) float64 {
		if absolute != nil {
			return *absolute
		}
		return (paintDeref(relative, 50) * size) / 100
	}
	x := b.left + resolve(origin.xAbsolute, origin.xRelative, b.width)
	y := b.top + resolve(origin.yAbsolute, origin.yRelative, b.height)
	z := paintDeref(origin.zAbsolute, 0)
	return mat4Multiply(mat4Translate(x, y, z), mat4Multiply(matrix, mat4Translate(-x, -y, -z)))
}

// mat4W is the w coordinate of a point on an element's plane.
func mat4W(m mat4, x, y float64) float64 {
	return float64(m[3]*x) + float64(m[7]*y) + m[15]
}

// resolveTransformState computes how an element is transformed, after layout.
func resolveTransformState(a transformStateArgs) *transformState {
	parent := a.parent
	if parent == nil {
		parent = rootTransformState
	}
	matrix := mat4Identity
	for _, fn := range a.functions {
		matrix = mat4Multiply(matrix, mat4ToMatrix(fn, a.box.width, a.box.height))
	}
	matrix = mat4AroundOrigin(matrix, a.box, a.origin)
	if parent.perspective != nil {
		matrix = mat4Multiply(parent.perspective, matrix)
	}

	// Children of a `preserve-3d` element stay in its 3D space. Otherwise, the
	// element is flattened onto its parent's plane.
	var base, local mat4
	if parent.preserve3d {
		base, local = parent.base, mat4Multiply(parent.local, matrix)
	} else {
		base, local = mat4Multiply(parent.world, mat4Flatten), matrix
	}
	world := mat4Multiply(base, local)

	// With perspective, the w coordinate varies across the element's plane, so
	// the mapping isn't affine.
	left, top, width, height := a.box.left, a.box.top, a.box.width, a.box.height
	center := mat4W(world, left+width/2, top+height/2)
	isAffine, behindViewer := true, true
	for _, w := range [4]float64{
		mat4W(world, left, top),
		mat4W(world, left+width, top),
		mat4W(world, left, top+height),
		mat4W(world, left+width, top+height),
	} {
		isAffine = isAffine && math.Abs(w-center) < 1e-6
		behindViewer = behindViewer && w <= 0
	}

	var projection mat4
	if !isAffine && a.canProject {
		projection = world
		world = mat4Identity
	} else if world[3] != 0 || world[7] != 0 || world[15] != 1 {
		// Approximate the mapping by the affine one that matches it best around
		// the element's center: its value and derivatives there. That's exact for
		// planes facing the viewer, such as `translateZ()` with perspective.
		cx := left + width/2
		cy := top + height/2
		x := (float64(world[0]*cx) + float64(world[4]*cy) + world[12]) / center
		y := (float64(world[1]*cx) + float64(world[5]*cy) + world[13]) / center
		dxdx := (world[0] - float64(x*world[3])) / center
		dxdy := (world[4] - float64(x*world[7])) / center
		dydx := (world[1] - float64(y*world[3])) / center
		dydy := (world[5] - float64(y*world[7])) / center
		world = append(mat4(nil), world...)
		world[0] = dxdx
		world[1] = dydx
		world[4] = dxdy
		world[5] = dydy
		world[12] = x - float64(dxdx*cx) - float64(dxdy*cy)
		world[13] = y - float64(dydx*cx) - float64(dydy*cy)
		world[3] = 0
		world[7] = 0
		world[15] = 1
	}

	state := &transformState{
		world:        world,
		base:         base,
		local:        local,
		preserve3d:   a.preserve3d,
		projection:   projection,
		behindViewer: behindViewer,
	}
	if a.perspectiveDistance != nil {
		state.perspective = mat4AroundOrigin(mat4Perspective(*a.perspectiveDistance), a.box, a.perspectiveOrigin)
	}
	return state
}

// getDepth is the depth of a point on an element's plane in its 3D rendering
// context. Larger values are closer to the viewer.
func getDepth(state *transformState, x, y float64) float64 {
	m := state.local
	return (float64(m[2]*x) + float64(m[6]*y) + m[14]) / mat4W(m, x, y)
}

func mat4Determinant3(m [9]float64) float64 {
	return float64(m[0]*(float64(m[4]*m[8])-float64(m[5]*m[7]))) -
		float64(m[1]*(float64(m[3]*m[8])-float64(m[5]*m[6]))) +
		float64(m[2]*(float64(m[3]*m[7])-float64(m[4]*m[6])))
}

func mat4Determinant4(m mat4) float64 {
	result := 0.0
	for column := 0; column < 4; column++ {
		// The minor without row 0 and this column.
		var minor [9]float64
		i := 0
		for c := 0; c < 4; c++ {
			if c != column {
				i += copy(minor[i:], m[c*4+1:c*4+4])
			}
		}
		result += float64(ternary(column%2 == 1, -1.0, 1.0) * m[column*4] * mat4Determinant3(minor))
	}
	return result
}

// isBackFacing is whether the back of the element faces the viewer, for
// `backface-visibility: hidden`. Per the spec, that's when the z-z component
// of the inverse of its accumulated 3D matrix is negative. That component is
// the cofactor of z-z divided by the determinant.
func isBackFacing(state *transformState) bool {
	m := state.local
	det := mat4Determinant4(m)
	if det == 0 || det != det {
		return false
	}
	cofactor := mat4Determinant3([9]float64{m[0], m[1], m[3], m[4], m[5], m[7], m[12], m[13], m[15]})
	return cofactor/det < 0
}

// mat4ToSVG converts an affine mapping to an SVG `matrix()`.
func mat4ToSVG(m mat4) string {
	divisor := m[15]
	// Keep 6 decimals: with only 2, `scale(1.005)` rendered as a plain shift and
	// `rotate(0.25deg)` as no rotation at all. 6 keep the error below 0.01px up
	// to 10,000px from the origin. Trailing zeros are dropped.
	return mat4Format([6]float64{m[0] / divisor, m[1] / divisor, m[4] / divisor, m[5] / divisor, m[12] / divisor, m[13] / divisor})
}

// mat4Format is an SVG `matrix()` with 6 decimals.
func mat4Format(values [6]float64) string {
	parts := make([]string, len(values))
	for i, v := range values {
		parts[i] = numStr(paintFixedNum(v, 6))
	}
	return "matrix(" + strings.Join(parts, ",") + ")"
}

// buildTransform is the default export of builder/transform.ts: the SVG
// transform for the shapes of an element, from the transform state attached to
// its (possibly inherited) transform list after layout.
func buildTransform(_ box, transforms *transformList, _ bool) string {
	state := rootTransformState
	if transforms != nil && transforms.state != nil {
		state = transforms.state
	}
	return mat4ToSVG(state.world)
}
