// SPDX-License-Identifier: MPL-2.0
// Derived from Satori's src/element-reference.ts.

package engine

import (
	"regexp"
	"strconv"
	"strings"
)

// `element(#id)` in `background-image` and `mask-image`, like CSS's `element()`
// (Images 4): an element of the image, drawn again as an image, e.g. a word
// repeated as a pattern, or a composition used as a mask.
//
// The element with the id is drawn where it is, in a group with an id, and the
// backgrounds draw it again with <use>. Where it is is only known once it's drawn,
// so resolveElementReferences moves the copies to their place in the end.

type elementReferences struct {
	// nodes are the nodes of the elements with an id, of the pass.
	nodes map[string]*LayoutNode
	// referenced are the ids that `element()` refers to.
	referenced map[string]bool
	// positions are where the referenced elements are drawn, by id.
	positions map[string][2]float64
}

var elementReferenceRegexp = regexp.MustCompile(`(?i)^element\([` + treeSpaceClass + `]*#([^` + treeSpaceClass + `)]+)[` + treeSpaceClass + `]*\)$`)

// getElementReference returns the id that an image refers to with `element(#id)`,
// or "".
func getElementReference(image string) string {
	image = jsTrim(image)
	// Images can be long data URIs.
	if len(image) < 8 || !strings.EqualFold(image[:8], "element(") {
		return ""
	}
	if m := elementReferenceRegexp.FindStringSubmatch(image); m != nil {
		return m[1]
	}
	return ""
}

// getElementGroupId returns the id of the group of a referenced element: the id
// with every character other than letters, digits and `-` escaped as `_<hex>_`, so
// distinct ids stay distinct and none can close the attribute.
func getElementGroupId(id string) string {
	var b strings.Builder
	b.WriteString("satori_el-")
	for _, r := range id {
		if r >= '0' && r <= '9' || r == '-' || r < 0x80 && treeIsLetter(byte(r)) {
			b.WriteRune(r)
		} else {
			b.WriteString("_" + strconv.FormatInt(int64(r), 16) + "_")
		}
	}
	return b.String()
}

const elementPlaceholder = "data-satori-element"

// buildElementUse returns a copy of the element in the coordinates of a tile,
// scaled from its size to the size of the image.
func buildElementUse(id string, scaleX, scaleY float64) string {
	// Only the escaped id is written, which has no quotes or brackets.
	group := getElementGroupId(id)
	return `<use href="#` + group + `" ` + elementPlaceholder + `="` + group +
		`" data-satori-scale="` + numStr(scaleX) + ` ` + numStr(scaleY) + `"/>`
}

var elementPlaceholderRegexp = regexp.MustCompile(elementPlaceholder + `="([^"]*)" data-satori-scale="([^"]*)"`)

// resolveElementReferences moves the copies of elements to the origin of their
// tiles.
func resolveElementReferences(svg string, references *elementReferences) string {
	if !strings.Contains(svg, elementPlaceholder) {
		return svg
	}
	positions := make(map[string][2]float64, len(references.positions))
	for id, position := range references.positions {
		positions[getElementGroupId(id)] = position
	}
	var b strings.Builder
	last := 0
	for _, m := range elementPlaceholderRegexp.FindAllStringSubmatchIndex(svg, -1) {
		p := positions[svg[m[2]:m[3]]]
		scaleX, scaleY, _ := strings.Cut(svg[m[4]:m[5]], " ")
		sx, sy := toNumber(scaleX), toNumber(scaleY)
		b.WriteString(svg[last:m[0]])
		b.WriteString(`transform="matrix(` + numStr(sx) + `,0,0,` + numStr(sy) + `,` + numStr(-p[0]*sx) + `,` + numStr(-p[1]*sy) + `)"`)
		last = m[1]
	}
	b.WriteString(svg[last:])
	return b.String()
}
