// SPDX-License-Identifier: MPL-2.0
// Derived from the npm package postcss-value-parser 4.2.0 (MIT, (c) Bogdan Chadkin).

package engine

import (
	"strings"
	"unicode/utf8"
)

// valuesSpace is JavaScript's \s as a character class.
const valuesSpace = `[\t\n\v\f\r \x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}\x{feff}]`

// valuesFold is a pattern that matches a word in any ASCII case. Unlike in
// JavaScript, (?i) in Go also matches the Kelvin sign and the long s.
func valuesFold(word string) string {
	var b strings.Builder
	for i := 0; i < len(word); i++ {
		c := word[i]
		if c >= 'a' && c <= 'z' {
			b.WriteByte('[')
			b.WriteByte(c)
			b.WriteByte(c - 'a' + 'A')
			b.WriteByte(']')
		} else {
			b.WriteByte(c)
		}
	}
	return b.String()
}

// valuesEqualFold is whether s is a lowercase ASCII word in any ASCII case.
func valuesEqualFold(s, word string) bool {
	if len(s) != len(word) {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		if c != word[i] {
			return false
		}
	}
	return true
}

// valuesLower is s.toLowerCase().
func valuesLower(s string) string {
	if strings.Contains(s, "\u0130") {
		s = strings.ReplaceAll(s, "\u0130", "i\u0307")
	}
	return strings.ToLower(s)
}

// valuesSpaceAt returns the length of the whitespace character at i, or 0.
func valuesSpaceAt(s string, i int) int {
	if i >= len(s) {
		return 0
	}
	if s[i] < utf8.RuneSelf {
		if isJSSpace(s[i]) {
			return 1
		}
		return 0
	}
	r, size := utf8.DecodeRuneInString(s[i:])
	if size > 1 && strings.ContainsRune(jsSpaces, r) {
		return size
	}
	return 0
}

// valuesIsWord is whether c is matched by \w.
func valuesIsWord(c byte) bool {
	return c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

type cssNode struct {
	typ                         string // word, string, div, space, comment, function, unicode-range
	value                       string
	before, after               string
	quote                       string
	unclosed                    bool
	sourceIndex, sourceEndIndex int
	nodes                       []*cssNode
}

// valueParserMaxDepth limits nested functions, because their nodes are walked
// recursively.
const valueParserMaxDepth = 200

// valueParserEnd is the code after the end of the input, which isn't in any
// range, like NaN.
const valueParserEnd = 1 << 20

func valueParserIsUnicodeRange(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i] | 0x20
		if !(c >= 'a' && c <= 'f' || s[i] >= '0' && s[i] <= '9' || s[i] == '?' || s[i] == '-') {
			return false
		}
	}
	return s != ""
}

func parseValue(input string) []*cssNode {
	value := input
	codeAt := func(i int) int {
		if i >= 0 && i < len(value) {
			return int(value[i])
		}
		return valueParserEnd
	}
	// slice is value.slice(), with indices that aren't negative.
	slice := func(start, end int) string {
		end = min(end, len(value))
		if start >= end {
			return ""
		}
		return value[start:end]
	}

	root := &cssNode{}
	stack := []*cssNode{root}
	// current has the nodes that are added to. parent is nil until the first
	// function, and then the root when it's outside of functions.
	current := root
	var parent *cssNode
	inFunction := func() bool { return parent != nil && parent.typ == "function" }
	inCalc := func() bool { return inFunction() && parent.value == "calc" }
	push := func(n *cssNode) { current.nodes = append(current.nodes, n) }

	pos, end := 0, len(value)
	code := codeAt(0)
	balanced := 0
	name, before, after := "", "", ""

	for pos < end {
		switch {
		case code <= 32: // Whitespace.
			next := pos
			for {
				next++
				code = codeAt(next)
				if code > 32 {
					break
				}
			}
			token := slice(pos, next)
			var prev *cssNode
			if len(current.nodes) > 0 {
				prev = current.nodes[len(current.nodes)-1]
			}
			if code == ')' && balanced > 0 {
				after = token
			} else if prev != nil && prev.typ == "div" {
				prev.after = token
				prev.sourceEndIndex += len(token)
			} else if code == ',' || code == ':' ||
				code == '/' && codeAt(next+1) != '*' && (parent == nil || inFunction() && parent.value != "calc") {
				before = token
			} else {
				push(&cssNode{typ: "space", sourceIndex: pos, sourceEndIndex: next, value: token})
			}
			pos = next

		case code == '\'' || code == '"': // Quotes.
			quote := string(rune(code))
			token := &cssNode{typ: "string", sourceIndex: pos, quote: quote}
			next := pos
			for {
				i := strings.Index(slice(next+1, len(value)), quote)
				if i < 0 {
					value += quote
					next = len(value) - 1
					token.unclosed = true
					break
				}
				next += 1 + i
				if !valueParserIsEscaped(value, next) {
					break
				}
			}
			token.value = slice(pos+1, next)
			token.sourceEndIndex = next + 1
			if token.unclosed {
				token.sourceEndIndex = next
			}
			push(token)
			pos = next + 1
			code = codeAt(pos)

		case code == '/' && codeAt(pos+1) == '*': // Comments.
			token := &cssNode{typ: "comment", sourceIndex: pos}
			next := strings.Index(value[pos:], "*/")
			if next < 0 {
				token.unclosed = true
				next = len(value)
				token.sourceEndIndex = next
			} else {
				next += pos
				token.sourceEndIndex = next + 2
			}
			token.value = slice(pos+2, next)
			push(token)
			pos = next + 2
			code = codeAt(pos)

		case (code == '/' || code == '*') && inCalc(): // Operations in calc().
			push(&cssNode{typ: "word", sourceIndex: pos - len(before), sourceEndIndex: pos + 1, value: value[pos : pos+1]})
			pos++
			code = codeAt(pos)

		case code == '/' || code == ',' || code == ':': // Dividers.
			push(&cssNode{typ: "div", sourceIndex: pos - len(before), sourceEndIndex: pos + 1, value: value[pos : pos+1], before: before})
			before = ""
			pos++
			code = codeAt(pos)

		case code == '(': // Open parentheses.
			next := pos
			for {
				next++
				code = codeAt(next)
				if code > 32 {
					break
				}
			}
			open := pos
			token := &cssNode{typ: "function", sourceIndex: pos - len(name), value: name, before: slice(open+1, next)}
			pos = next
			if name == "url" && code != '\'' && code != '"' {
				next--
				for {
					i := strings.Index(slice(next+1, len(value)), ")")
					if i < 0 {
						value += ")"
						next = len(value) - 1
						token.unclosed = true
						break
					}
					next += 1 + i
					if !valueParserIsEscaped(value, next) {
						break
					}
				}
				// Whitespace before the closing one.
				space := next
				for {
					space--
					if codeAt(space) > 32 {
						break
					}
				}
				if open < space {
					if pos != space+1 {
						token.nodes = []*cssNode{{typ: "word", sourceIndex: pos, sourceEndIndex: space + 1, value: slice(pos, space+1)}}
					}
					if token.unclosed && space+1 != next {
						token.nodes = append(token.nodes, &cssNode{typ: "space", sourceIndex: space + 1, sourceEndIndex: next, value: slice(space+1, next)})
					} else {
						token.after = slice(space+1, next)
					}
				}
				pos = next + 1
				token.sourceEndIndex = pos
				if token.unclosed {
					token.sourceEndIndex = next
				}
				code = codeAt(pos)
				push(token)
			} else {
				balanced++
				if balanced > valueParserMaxDepth {
					throw("Functions are nested too deeply in a CSS value.")
				}
				token.sourceEndIndex = pos + 1
				push(token)
				stack = append(stack, token)
				current, parent = token, token
			}
			name = ""

		case code == ')' && balanced > 0: // Close parentheses.
			pos++
			code = codeAt(pos)
			parent.after = after
			after = ""
			balanced--
			stack[len(stack)-1].sourceEndIndex = pos
			stack = stack[:len(stack)-1]
			parent = stack[balanced]
			current = parent

		default: // Words.
			next := pos
			for {
				if code == '\\' {
					next++
				}
				next++
				code = codeAt(next)
				if next >= end || code <= 32 || code == '\'' || code == '"' || code == ',' || code == ':' ||
					code == '/' || code == '(' || code == '*' && inCalc() || code == ')' && balanced > 0 {
					break
				}
			}
			token := slice(pos, next)
			if code == '(' {
				name = token
			} else {
				typ := "word"
				if len(token) > 2 && (token[0] == 'u' || token[0] == 'U') && token[1] == '+' && valueParserIsUnicodeRange(token[2:]) {
					typ = "unicode-range"
				}
				push(&cssNode{typ: typ, sourceIndex: pos, sourceEndIndex: next, value: token})
			}
			pos = next
		}
	}

	for _, node := range stack[1:] {
		node.unclosed = true
		node.sourceEndIndex = len(value)
	}
	return root.nodes
}

// valueParserIsEscaped is whether an odd number of backslashes is before i.
func valueParserIsEscaped(value string, i int) bool {
	escaped := false
	for i > 0 && value[i-1] == '\\' {
		i--
		escaped = !escaped
	}
	return escaped
}

// stringifyValue is stringify(nodes).
func stringifyValue(nodes ...*cssNode) string {
	if len(nodes) == 1 && (nodes[0].typ == "word" || nodes[0].typ == "space") {
		return nodes[0].value
	}
	var b strings.Builder
	for _, node := range nodes {
		valueParserWrite(&b, node)
	}
	return b.String()
}

func valueParserWrite(b *strings.Builder, node *cssNode) {
	switch node.typ {
	case "string":
		b.WriteString(node.quote)
		b.WriteString(node.value)
		if !node.unclosed {
			b.WriteString(node.quote)
		}
	case "comment":
		b.WriteString("/*")
		b.WriteString(node.value)
		if !node.unclosed {
			b.WriteString("*/")
		}
	case "div":
		b.WriteString(node.before)
		b.WriteString(node.value)
		b.WriteString(node.after)
	case "function":
		b.WriteString(node.value)
		b.WriteByte('(')
		b.WriteString(node.before)
		for _, child := range node.nodes {
			valueParserWrite(b, child)
		}
		b.WriteString(node.after)
		if !node.unclosed {
			b.WriteByte(')')
		}
	default:
		b.WriteString(node.value)
	}
}

// walkValue is walk(nodes, cb): cb returning false skips the node's children.
func walkValue(nodes []*cssNode, cb func(n *cssNode, index int, nodes []*cssNode) bool) {
	for i, node := range nodes {
		if cb(node, i, nodes) && node.typ == "function" {
			walkValue(node.nodes, cb)
		}
	}
}

// cssUnit is valueParser.unit(): ok is false when it returns false.
func cssUnit(value string) (number, unit string, ok bool) {
	at := func(i int) byte {
		if i < len(value) {
			return value[i]
		}
		return 0
	}
	digit := func(i int) bool { c := at(i); return c >= '0' && c <= '9' }

	start := 0
	if at(0) == '+' || at(0) == '-' {
		start = 1
	}
	if !digit(start) && !(at(start) == '.' && digit(start+1)) {
		return "", "", false
	}
	pos := start
	for digit(pos) {
		pos++
	}
	if at(pos) == '.' && digit(pos+1) {
		pos += 2
		for digit(pos) {
			pos++
		}
	}
	if at(pos) == 'e' || at(pos) == 'E' {
		exp := pos + 1
		if at(exp) == '+' || at(exp) == '-' {
			exp++
		}
		if digit(exp) {
			pos = exp + 1
			for digit(pos) {
				pos++
			}
		}
	}
	return value[:pos], value[pos:], true
}
