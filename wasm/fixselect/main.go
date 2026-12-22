// SPDX-License-Identifier: MPL-2.0

// Command fixselect rewrites the text format of a WebAssembly module, as
// printed by Binaryen, without `select` instructions on floats and vectors:
//
//	wasm-dis in.wasm | go run ./fixselect | wasm-as - -o out.wasm
//
// The amd64 compiler of wazero 1.12.0 miscompiles them: it doesn't tell its
// register allocator that the conditional move reads its destination
// (xmmCMov in internal/engine/wazevo/backend/isa/amd64/instr.go), so a value
// that's reloaded from the stack can overwrite the other one. Layouts then had
// boxes without a width. Integers are compiled correctly, so floats are selected
// as integers.
package main

import (
	"bufio"
	"fmt"
	"io"
	"log"
	"os"
	"strings"
)

type node struct {
	atom string
	list []*node
}

func (n *node) head() string {
	if len(n.list) > 0 {
		return n.list[0].atom
	}
	return ""
}

func main() {
	log.SetFlags(0)
	data, err := io.ReadAll(os.Stdin)
	if err != nil {
		log.Fatal(err)
	}
	p := &parser{s: string(data)}
	module := p.next()
	if module == nil || module.head() != "module" {
		log.Fatal("fixselect: the input isn't a module")
	}
	f := &fixer{types: map[string]string{}, funcs: map[string]string{}, globals: map[string]string{}}
	f.declarations(module)
	for _, n := range module.list {
		if n.head() == "func" {
			f.function(n)
		}
	}
	w := bufio.NewWriter(os.Stdout)
	write(w, module)
	if err := w.Flush(); err != nil {
		log.Fatal(err)
	}
	fmt.Fprintf(os.Stderr, "fixselect: rewrote %d instructions\n", f.count)
}

type parser struct {
	s string
	i int
}

func (p *parser) next() *node {
	for p.i < len(p.s) {
		switch c := p.s[p.i]; {
		case c == ' ' || c == '\n' || c == '\t' || c == '\r':
			p.i++
		case strings.HasPrefix(p.s[p.i:], ";;"):
			for p.i < len(p.s) && p.s[p.i] != '\n' {
				p.i++
			}
		case c == '(':
			p.i++
			n := &node{list: []*node{}}
			for {
				child := p.next()
				if child == nil {
					return n
				}
				n.list = append(n.list, child)
			}
		case c == ')':
			p.i++
			return nil
		case c == '"':
			start := p.i
			for p.i++; p.s[p.i] != '"'; p.i++ {
				if p.s[p.i] == '\\' {
					p.i++
				}
			}
			p.i++
			return &node{atom: p.s[start:p.i]}
		default:
			start := p.i
			for p.i < len(p.s) && !strings.ContainsRune(" \n\t\r()", rune(p.s[p.i])) {
				p.i++
			}
			return &node{atom: p.s[start:p.i]}
		}
	}
	return nil
}

func write(w *bufio.Writer, n *node) {
	if n.list == nil {
		w.WriteString(n.atom)
		return
	}
	w.WriteByte('(')
	for i, child := range n.list {
		if i > 0 {
			w.WriteByte(' ')
		}
		write(w, child)
	}
	w.WriteString(")\n")
}

type fixer struct {
	types, funcs, globals map[string]string // the type of their single result
	locals                map[string]string
	count                 int
}

func result(n *node) string {
	for _, c := range n.list {
		if c.head() == "result" && len(c.list) == 2 {
			return c.list[1].atom
		}
	}
	return ""
}

func (f *fixer) declarations(module *node) {
	for _, n := range module.list {
		switch n.head() {
		case "type":
			f.types[n.list[1].atom] = result(n.list[2])
		case "func":
			f.funcs[n.list[1].atom] = result(n)
		case "import":
			if d := n.list[len(n.list)-1]; d.head() == "func" {
				f.funcs[d.list[1].atom] = result(d)
			}
		case "global":
			t := n.list[2]
			if t.head() == "mut" {
				t = t.list[1]
			}
			f.globals[n.list[1].atom] = t.atom
		}
	}
}

func (f *fixer) function(n *node) {
	f.locals = map[string]string{}
	for _, c := range n.list {
		if h := c.head(); (h == "param" || h == "local") && len(c.list) == 3 {
			f.locals[c.list[1].atom] = c.list[2].atom
		}
	}
	f.fix(n)
}

func atom(s string) *node              { return &node{atom: s} }
func call(op string, n ...*node) *node { return &node{list: append([]*node{atom(op)}, n...)} }

func (f *fixer) fix(n *node) {
	for _, c := range n.list {
		f.fix(c)
	}
	if n.head() != "select" {
		return
	}
	if len(n.list) != 4 {
		log.Fatal("fixselect: unexpected select with a type")
	}
	a, b, condition := n.list[1], n.list[2], n.list[3]
	t := f.typeOf(a)
	if t == "" {
		t = f.typeOf(b)
	}
	switch t {
	case "i32", "i64":
		return
	case "f32", "f64":
		i := "i" + t[1:]
		to, from := i+".reinterpret_"+t, t+".reinterpret_"+i
		*n = *call(from, call("select", call(to, a), call(to, b), condition))
	case "v128":
		mask := call("i32x4.splat", call("i32.sub", call("i32.const", atom("0")), call("i32.ne", condition, call("i32.const", atom("0")))))
		*n = *call("v128.bitselect", a, b, mask)
	default:
		log.Fatalf("fixselect: unknown type %q of %s", t, a.head())
	}
	f.count++
}

func (f *fixer) typeOf(n *node) string {
	op := n.head()
	switch op {
	case "local.get", "local.tee":
		return f.locals[n.list[1].atom]
	case "global.get":
		return f.globals[n.list[1].atom]
	case "call":
		return f.funcs[n.list[1].atom]
	case "call_indirect":
		for _, c := range n.list {
			if c.head() == "type" {
				return f.types[c.list[1].atom]
			}
		}
		return ""
	case "block", "loop", "if":
		return result(n)
	case "select":
		if t := f.typeOf(n.list[1]); t != "" {
			return t
		}
		return f.typeOf(n.list[2])
	case "memory.size", "memory.grow":
		return "i32"
	}
	prefix, name, ok := strings.Cut(op, ".")
	if !ok {
		return "" // unreachable, br and so on
	}
	switch prefix {
	case "i32", "i64":
		if prefix == "i64" && isTest(name) {
			return "i32"
		}
		return prefix
	case "f32", "f64":
		if isTest(name) {
			return "i32"
		}
		return prefix
	case "v128":
		if name == "any_true" {
			return "i32"
		}
		return prefix
	case "i8x16", "i16x8", "i32x4", "i64x2", "f32x4", "f64x2":
		if name == "all_true" || name == "bitmask" {
			return "i32"
		}
		if strings.HasPrefix(name, "extract_lane") {
			switch lane := strings.SplitN(prefix, "x", 2)[0]; lane {
			case "i8", "i16":
				return "i32"
			default:
				return lane
			}
		}
		return "v128"
	}
	return ""
}

func isTest(name string) bool {
	name, _, _ = strings.Cut(name, "_")
	switch name {
	case "eqz", "eq", "ne", "lt", "gt", "le", "ge":
		return true
	}
	return false
}
