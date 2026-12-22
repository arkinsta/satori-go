// SPDX-License-Identifier: MPL-2.0

package engine

import (
	"strings"
	"unicode/utf8"
)

// safeCSS removes what loads or runs something external from CSS: @import, and
// url() and similar functions with anything but fragments and images or fonts in
// data URIs. It tokenizes like CSS Syntax 3, so escapes like `u\72l(` are seen as
// what they are. Text without any of these is returned unchanged.
func safeCSS(env *renderEnv, css string, depth int) (safe string, changed bool) {
	if !strings.ContainsAny(css, `(\@`) {
		return css, false
	}
	safe, changed = scanCSS(env, css, depth)
	if changed {
		// The result must be a fixed point.
		if _, again := scanCSS(env, safe, depth); again {
			return "", true
		}
	}
	return safe, changed
}

type cssScanner struct {
	env   *renderEnv
	s     string
	i     int
	depth int
	out   strings.Builder
	// copied is up to where s is in out.
	copied  int
	changed bool
	// imageEnd is where the last function of cssImageFunctions ends, whose
	// arguments are safe.
	imageEnd int
}

func scanCSS(env *renderEnv, css string, depth int) (string, bool) {
	c := &cssScanner{env: env, s: css, depth: depth}
	for c.i < len(c.s) {
		env.tick()
		c.token()
	}
	if !c.changed {
		return css, false
	}
	c.out.WriteString(c.s[c.copied:])
	return c.out.String(), true
}

// replace replaces what's from start to the current position.
func (c *cssScanner) replace(start int, with string) {
	c.out.WriteString(c.s[c.copied:start])
	c.out.WriteString(with)
	c.copied = c.i
	c.changed = true
}

func (c *cssScanner) at(i int) byte {
	if i < len(c.s) {
		return c.s[i]
	}
	return 0
}

func cssIsNewline(b byte) bool { return b == '\n' || b == '\r' || b == '\f' }
func cssIsSpace(b byte) bool   { return b == ' ' || b == '\t' || cssIsNewline(b) }
func cssIsDigit(b byte) bool   { return b >= '0' && b <= '9' }
func cssIsNameStart(b byte) bool {
	return treeIsLetter(b) || b == '_' || b >= 0x80 || b == 0
}

// startsEscape is whether there's a valid escape at i.
func (c *cssScanner) startsEscape(i int) bool {
	return i < len(c.s) && c.s[i] == '\\' && !(i+1 < len(c.s) && cssIsNewline(c.s[i+1]))
}

func (c *cssScanner) startsName(i int) bool {
	return i < len(c.s) && cssIsNameStart(c.s[i]) || c.startsEscape(i)
}

func (c *cssScanner) startsIdent(i int) bool {
	if c.at(i) == '-' {
		return c.at(i+1) == '-' || c.startsName(i+1)
	}
	return c.startsName(i)
}

func (c *cssScanner) startsNumber(i int) bool {
	if b := c.at(i); b == '+' || b == '-' {
		i++
	}
	return cssIsDigit(c.at(i)) || c.at(i) == '.' && cssIsDigit(c.at(i+1))
}

// escape reads the escape at the current position.
func (c *cssScanner) escape() rune {
	c.i++
	if c.i >= len(c.s) {
		return utf8.RuneError
	}
	value, digits := rune(0), 0
	for ; digits < 6 && c.i < len(c.s); digits++ {
		b := c.s[c.i]
		switch {
		case cssIsDigit(b):
			value = value<<4 | rune(b-'0')
		case b|0x20 >= 'a' && b|0x20 <= 'f':
			value = value<<4 | rune(b|0x20-'a'+10)
		default:
			b = 0
		}
		if b == 0 {
			break
		}
		c.i++
	}
	if digits == 0 {
		r, size := utf8.DecodeRuneInString(c.s[c.i:])
		c.i += size
		return r
	}
	if c.at(c.i) == '\r' && c.at(c.i+1) == '\n' {
		c.i += 2
	} else if c.i < len(c.s) && cssIsSpace(c.s[c.i]) {
		c.i++
	}
	if value == 0 || !utf8.ValidRune(value) {
		return utf8.RuneError
	}
	return value
}

func (c *cssScanner) name() string {
	var b strings.Builder
	for c.i < len(c.s) {
		if ch := c.s[c.i]; cssIsNameStart(ch) || cssIsDigit(ch) || ch == '-' {
			b.WriteByte(ch)
			c.i++
		} else if c.startsEscape(c.i) {
			b.WriteRune(c.escape())
		} else {
			break
		}
	}
	return b.String()
}

// text reads the string at the current position. closed is false if its end is
// missing, which parsers that don't follow the standard could read differently.
func (c *cssScanner) text() (text string, closed bool) {
	quote := c.s[c.i]
	c.i++
	var b strings.Builder
	for c.i < len(c.s) {
		switch ch := c.s[c.i]; {
		case ch == quote:
			c.i++
			return b.String(), true
		case cssIsNewline(ch):
			return b.String(), false
		case ch == '\\':
			if c.i+1 >= len(c.s) {
				c.i++
			} else if c.startsEscape(c.i) {
				b.WriteRune(c.escape())
			} else if c.s[c.i+1] == '\r' && c.at(c.i+2) == '\n' {
				c.i += 3
			} else {
				c.i += 2
			}
		default:
			b.WriteByte(ch)
			c.i++
		}
	}
	return b.String(), false
}

func (c *cssScanner) skipSpace() {
	for c.i < len(c.s) && cssIsSpace(c.s[c.i]) {
		c.i++
	}
}

// unquotedURL reads the rest of a url token, including its parenthesis.
func (c *cssScanner) unquotedURL() (url string, ok bool) {
	var b strings.Builder
	ok = true
	for c.i < len(c.s) {
		switch ch := c.s[c.i]; {
		case ch == ')':
			c.i++
			return b.String(), ok
		case cssIsSpace(ch):
			c.skipSpace()
			if c.i < len(c.s) && c.s[c.i] != ')' {
				ok = false
			}
		case ch == '\\':
			if c.startsEscape(c.i) {
				b.WriteRune(c.escape())
			} else {
				ok = false
				c.i++
			}
		default:
			if ch == '"' || ch == '\'' || ch == '(' || ch < 0x20 || ch == 0x7f {
				ok = false
			}
			b.WriteByte(ch)
			c.i++
		}
	}
	return b.String(), ok
}

// comment skips a comment, if there's one.
func (c *cssScanner) comment() bool {
	if c.at(c.i) != '/' || c.at(c.i+1) != '*' {
		return false
	}
	if end := strings.Index(c.s[c.i+2:], "*/"); end >= 0 {
		c.i += 2 + end + 2
	} else {
		c.i = len(c.s)
	}
	return true
}

// numberOrOther skips a number with its unit, or a single character.
func (c *cssScanner) numberOrOther() {
	if !c.startsNumber(c.i) {
		c.i++
		return
	}
	c.i++
	for cssIsDigit(c.at(c.i)) {
		c.i++
	}
	if c.at(c.i) == '.' && cssIsDigit(c.at(c.i+1)) {
		for c.i++; cssIsDigit(c.at(c.i)); c.i++ {
		}
	}
	if c.at(c.i)|0x20 == 'e' {
		j := c.i + 1
		if b := c.at(j); b == '+' || b == '-' {
			j++
		}
		if cssIsDigit(c.at(j)) {
			for c.i = j; cssIsDigit(c.at(c.i)); c.i++ {
			}
		}
	}
	if c.startsIdent(c.i) {
		c.name()
	}
}

// cssImageFunctions take URLs as strings.
var cssImageFunctions = treeSet("image-set", "-webkit-image-set", "image", "src", "cross-fade", "-webkit-cross-fade", "-moz-image-rect")

func (c *cssScanner) token() {
	start := c.i
	switch ch := c.s[c.i]; {
	case c.comment():
	case ch == '"' || ch == '\'':
		if _, closed := c.text(); !closed {
			c.replace(start, `""`)
		}
	case ch == '#' && (c.startsName(c.i+1) || cssIsDigit(c.at(c.i+1)) || c.at(c.i+1) == '-'):
		c.i++
		c.name()
	case ch == '@' && c.startsIdent(c.i+1):
		c.i++
		if strings.EqualFold(c.name(), "import") {
			c.skipStatement()
			c.replace(start, " ")
		}
	case !c.startsNumber(c.i) && c.startsIdent(c.i):
		name := strings.ToLower(c.name())
		if c.at(c.i) != '(' {
			return
		}
		c.i++
		c.function(start, name)
	default:
		c.numberOrOther()
	}
}

// function handles the function whose name starts at start, after its
// parenthesis.
func (c *cssScanner) function(start int, name string) {
	inner := c.i
	switch {
	case name == "url":
		c.skipSpace()
		if b := c.at(c.i); b == '"' || b == '\'' {
			url, terminated := c.text()
			after := c.i
			c.skipSpace()
			closed := c.i >= len(c.s) || c.s[c.i] == ')'
			switch safe, verdict := safeURL(c.env, url, true, c.depth); {
			case !terminated || verdict == urlUnsafe || !closed && verdict == urlRewritten:
				c.i = inner
				c.skipBlock()
				c.replace(start, " none ")
			case verdict == urlRewritten:
				c.skipBlock()
				c.replace(start, ` url("`+safe+`") `)
			default:
				c.i = after
			}
			return
		}
		url, ok := c.unquotedURL()
		if !ok {
			c.replace(start, " none ")
			return
		}
		switch safe, verdict := safeURL(c.env, url, true, c.depth); verdict {
		case urlUnsafe:
			c.replace(start, " none ")
		case urlRewritten:
			c.replace(start, ` url("`+safe+`") `)
		}
	case cssImageFunctions[name]:
		if start < c.imageEnd {
			// Checked with the outer one.
			return
		}
		if !c.skipImageArguments() {
			c.replace(start, " none ")
			return
		}
		// Functions in it are checked next.
		c.imageEnd = c.i
		c.i = inner
	case name == "expression":
		c.skipBlock()
		c.replace(start, " none ")
	}
}

// skipNested skips a token, or all of a url token.
func (c *cssScanner) skipNested() (function string, text *string) {
	switch ch := c.s[c.i]; {
	case c.comment():
	case ch == '"' || ch == '\'':
		s, closed := c.text()
		if !closed {
			// Not a safe URL.
			s = "?"
		}
		return "", &s
	case !c.startsNumber(c.i) && c.startsIdent(c.i):
		name := strings.ToLower(c.name())
		if c.at(c.i) != '(' {
			return "", nil
		}
		c.i++
		if name == "url" {
			inner := c.i
			c.skipSpace()
			if b := c.at(c.i); b != '"' && b != '\'' {
				c.unquotedURL()
				return "", nil
			}
			c.i = inner
		}
		return name, nil
	case ch == '\\' && c.i+1 < len(c.s):
		c.i += 2
	default:
		c.numberOrOther()
	}
	return "", nil
}

// skipBlock skips up to the parenthesis that closes the current function.
func (c *cssScanner) skipBlock() {
	for depth := 1; c.i < len(c.s); {
		switch c.s[c.i] {
		case '(':
			depth++
			c.i++
		case ')':
			c.i++
			if depth--; depth == 0 {
				return
			}
		default:
			if name, _ := c.skipNested(); name != "" {
				depth++
			}
		}
	}
}

// skipImageArguments skips the rest of a function whose strings are URLs, and
// returns whether they're safe.
func (c *cssScanner) skipImageArguments() bool {
	safe := true
	functions := []string{""}
	for c.i < len(c.s) && len(functions) > 0 {
		switch c.s[c.i] {
		case '(':
			functions = append(functions, "")
			c.i++
		case ')':
			functions = functions[:len(functions)-1]
			c.i++
		default:
			name, text := c.skipNested()
			if name != "" {
				functions = append(functions, name)
				// These can be replaced by strings.
				if name == "var" || name == "attr" || name == "env" {
					safe = false
				}
			}
			if in := functions[len(functions)-1]; text != nil && in != "type" && in != "url" {
				if _, verdict := safeURL(c.env, *text, true, c.depth); verdict != urlSafe {
					safe = false
				}
			}
		}
	}
	return safe
}

// skipStatement skips the rest of an at-rule.
func (c *cssScanner) skipStatement() {
	for depth := 0; c.i < len(c.s); {
		switch c.s[c.i] {
		case ';':
			c.i++
			if depth == 0 {
				return
			}
		case '(', '[', '{':
			depth++
			c.i++
		case ')', ']', '}':
			if depth == 0 {
				return
			}
			ends := c.s[c.i] == '}' && depth == 1
			depth--
			c.i++
			if ends {
				return
			}
		default:
			if name, _ := c.skipNested(); name != "" {
				depth++
			}
		}
	}
}
