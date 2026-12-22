// SPDX-License-Identifier: MPL-2.0

package engine

import (
	"context"
	"testing"
)

func testEngine(t testing.TB) *layoutEngine {
	t.Helper()
	e, err := acquireLayoutEngine(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(e.release)
	return e
}

func TestComputeLayout(t *testing.T) {
	e := testEngine(t)
	root := newLayoutNode(LayoutStyle{display: "flex", width: 300.0, height: 100.0, paddingLeft: 10.0})
	a := newLayoutNode(LayoutStyle{display: "flex", flexGrow: ptr(1.0)})
	b := newLayoutNode(LayoutStyle{display: "flex", width: &calcLength{func(b float64) float64 { return b/2 - 5 }}})
	b.style.flexShrink = ptr(0.0)
	c := newLayoutNode(LayoutStyle{display: "flex"})
	c.measure = func(w, h float64, _ []floatExclusion, min bool) measureResult {
		// Nested layouts reenter the module.
		inner := newLayoutNode(LayoutStyle{display: "block", width: 20.0, height: 7.0})
		e.computeLayout(inner, nil, nil, 64)
		return measureResult{width: inner.layout.width, height: inner.layout.height}
	}
	for _, n := range []*LayoutNode{a, b, c} {
		root.insertChild(n)
	}
	e.computeLayout(root, nil, nil, 64)
	if root.layout.width != 300 {
		t.Fatalf("root %+v", root.layout)
	}
	if c.layout.width != 20 || b.layout.width != 140 || a.layout.width != 300-10-140-20 {
		t.Fatalf("a=%+v b=%+v c=%+v", a.layout, b.layout, c.layout)
	}
}

func TestMeasureErrorIsRethrown(t *testing.T) {
	e := testEngine(t)
	root := newLayoutNode(LayoutStyle{display: "block"})
	leaf := newLayoutNode(LayoutStyle{display: "block"})
	leaf.measure = func(float64, float64, []floatExclusion, bool) measureResult { throw("boom"); return measureResult{} }
	root.insertChild(leaf)
	if err := tryCatch(func() { e.computeLayout(root, nil, nil, 1) }); err == nil || err.Error() != "boom" {
		t.Fatal(err)
	}
	if e.broken {
		t.Fatal("the engine should survive an error in a callback")
	}
	if css := e.parseCSS("a{color:red}"); css == "" {
		t.Fatal("no css")
	}
	if e.decodeWOFF2([]byte("wOF2garbage")) != nil {
		t.Fatal("garbage decoded")
	}
}
