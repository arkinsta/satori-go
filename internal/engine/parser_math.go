// SPDX-License-Identifier: MPL-2.0
// Derived from Satori's src/parser/math.ts.

package engine

import (
	"math"
	"regexp"
	"strings"
)

// mathValue is a parsed math function: calc(), the comparison functions min(),
// max() and clamp(), the stepped value functions round(), mod() and rem(), and
// the sign functions abs() and sign().
// https://drafts.csswg.org/css-values-4/#math
type mathValue struct {
	// evaluate evaluates the expression, with percentages of basis.
	evaluate func(basis float64) float64
	// percentage is whether the result depends on basis.
	percentage bool
	// typ is length for lengths and percentages, or number.
	typ string
}

// mathFunction is MATH_FUNCTION.
var mathFunction = regexp.MustCompile(`^(` + valuesFold("calc|min|max|clamp|round|mod|rem|abs|sign") + `)\(`)

// mathToken has the kind value, function, keyword, or an operator.
type mathToken struct {
	kind  string
	value float64
	text  string // The unit or the name.
}

func mathIsLetter(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }

func mathTokenize(input string) []mathToken {
	var tokens []mathToken
	noNameBefore := 0
	for i := 0; i < len(input); {
		if size := valuesSpaceAt(input, i); size > 0 {
			i += size
			continue
		}
		// A sign is part of a number at the start of an operand.
		operandStart := true
		if len(tokens) > 0 {
			previous := tokens[len(tokens)-1].kind
			operandStart = previous != "value" && previous != ")"
		}
		if operandStart || input[i] != '+' && input[i] != '-' {
			if n := numberPrefix(input[i:]); n > 0 {
				end := i + n
				unit := end
				if end < len(input) && input[end] == '%' {
					end++
				} else {
					for end < len(input) && mathIsLetter(input[end]) {
						end++
					}
				}
				tokens = append(tokens, mathToken{"value", parseFloat(input[i : i+n]), strings.ToLower(input[unit:end])})
				i = end
				continue
			}
		}
		if i >= noNameBefore {
			end := i
			for end < len(input) && (mathIsLetter(input[end]) || input[end] == '-') {
				end++
			}
			if end > i && end < len(input) && input[end] == '(' {
				tokens = append(tokens, mathToken{kind: "function", text: strings.ToLower(input[i:end])})
				i = end + 1
				continue
			}
			noNameBefore = end
		}
		// The rounding strategy of round().
		if keyword := mathKeyword(input[i:]); keyword != "" {
			tokens = append(tokens, mathToken{kind: "keyword", text: keyword})
			i += len(keyword)
			continue
		}
		if strings.IndexByte("(),+-*/", input[i]) < 0 {
			throw("Invalid character in \"%s\".", input)
		}
		tokens = append(tokens, mathToken{kind: input[i : i+1]})
		i++
	}
	return tokens
}

func mathKeyword(s string) string {
	for _, keyword := range [...]string{"nearest", "up", "down", "to-zero"} {
		n := len(keyword)
		if len(s) >= n && valuesEqualFold(s[:n], keyword) && (len(s) == n || !valuesIsWord(s[n]) && s[n] != '-') {
			return keyword
		}
	}
	return ""
}

// mathMaxDepth limits nested functions and parentheses.
const mathMaxDepth = 200

type mathParser struct {
	tokens        []mathToken
	index, depth  int
	resolveLength func(length string) *float64
}

func (p *mathParser) peek() string {
	if p.index < len(p.tokens) {
		return p.tokens[p.index].kind
	}
	return ""
}

func (p *mathParser) expect(kind string) {
	if p.peek() != kind {
		throw("Expected %s.", kind)
	}
	p.index++
}

// mathOperand is an operand of a sum or product, with the operator before it.
type mathOperand struct {
	operator byte
	evaluate func(basis float64) float64
}

func (p *mathParser) sum() *mathValue {
	node := p.product()
	operands := []mathOperand{{0, node.evaluate}}
	for p.peek() == "+" || p.peek() == "-" {
		operator := p.peek()[0]
		p.index++
		right := p.product()
		if right.typ != node.typ {
			throw("Mismatched types.")
		}
		node.percentage = node.percentage || right.percentage
		operands = append(operands, mathOperand{operator, right.evaluate})
	}
	if len(operands) > 1 {
		node.evaluate = func(basis float64) float64 {
			result := operands[0].evaluate(basis)
			for _, operand := range operands[1:] {
				if operand.operator == '+' {
					result += operand.evaluate(basis)
				} else {
					result -= operand.evaluate(basis)
				}
			}
			return result
		}
	}
	return node
}

func (p *mathParser) product() *mathValue {
	node := p.value()
	operands := []mathOperand{{0, node.evaluate}}
	for p.peek() == "*" || p.peek() == "/" {
		operator := p.peek()[0]
		p.index++
		right := p.value()
		if operator == '*' {
			if node.typ == "length" && right.typ == "length" {
				throw("Lengths cannot be multiplied.")
			}
			if node.typ != "length" {
				node.typ = right.typ
			}
		} else if right.typ != "number" {
			throw("Values can only be divided by numbers.")
		}
		node.percentage = node.percentage || right.percentage
		operands = append(operands, mathOperand{operator, right.evaluate})
	}
	if len(operands) > 1 {
		node.evaluate = func(basis float64) float64 {
			result := operands[0].evaluate(basis)
			for _, operand := range operands[1:] {
				if operand.operator == '*' {
					result = float64(result * operand.evaluate(basis))
				} else {
					result /= operand.evaluate(basis)
				}
			}
			return result
		}
	}
	return node
}

func (p *mathParser) list() []*mathValue {
	nodes := []*mathValue{p.sum()}
	for p.peek() == "," {
		p.index++
		nodes = append(nodes, p.sum())
	}
	p.expect(")")
	for _, node := range nodes {
		if node.typ != nodes[0].typ {
			throw("Mismatched types.")
		}
	}
	return nodes
}

func (p *mathParser) value() *mathValue {
	p.depth++
	defer func() { p.depth-- }()
	if p.depth > mathMaxDepth {
		throw("Nested too deeply.")
	}
	if p.index >= len(p.tokens) {
		throw("Unexpected end.")
	}
	token := p.tokens[p.index]
	p.index++
	switch token.kind {
	case "value":
		number := token.value
		switch token.text {
		case "":
			return &mathValue{typ: "number", evaluate: func(float64) float64 { return number }}
		case "%":
			return &mathValue{typ: "length", percentage: true, evaluate: func(basis float64) float64 {
				return basis * number / 100
			}}
		}
		px := p.resolveLength(numStr(number) + token.text)
		if px == nil {
			throw("Invalid length.")
		}
		length := *px
		return &mathValue{typ: "length", evaluate: func(float64) float64 { return length }}
	case "(":
		node := p.sum()
		p.expect(")")
		return node
	case "function":
		return p.function(token.text)
	}
	throw("Unexpected token.")
	return nil
}

func (p *mathParser) function(name string) *mathValue {
	switch name {
	case "calc":
		node := p.sum()
		p.expect(")")
		return node
	case "round", "min", "max", "mod", "rem", "abs", "sign", "clamp":
	default:
		throw("Unexpected token.")
	}

	strategy := "nearest"
	if name == "round" && p.peek() == "keyword" {
		strategy = p.tokens[p.index].text
		p.index++
		p.expect(",")
	}
	nodes := p.list()
	a := nodes[0]
	result := &mathValue{typ: a.typ}
	for _, node := range nodes {
		result.percentage = result.percentage || node.percentage
	}
	expect := func(n int) {
		if len(nodes) != n {
			throw("Expected %d values.", n)
		}
	}
	switch name {
	case "min", "max":
		result.evaluate = func(basis float64) float64 {
			value := a.evaluate(basis)
			for _, node := range nodes[1:] {
				if name == "min" {
					value = min(value, node.evaluate(basis))
				} else {
					value = max(value, node.evaluate(basis))
				}
			}
			return value
		}
	case "round":
		if len(nodes) > 2 {
			throw("Expected 1 or 2 values.")
		}
		// The step can only be omitted for numbers, and is then 1.
		if len(nodes) == 1 && a.typ != "number" {
			throw("Expected a step.")
		}
		result.evaluate = func(basis float64) float64 {
			step := 1.0
			if len(nodes) == 2 {
				step = nodes[1].evaluate(basis)
			}
			return mathRound(strategy, a.evaluate(basis), step)
		}
	case "mod", "rem":
		expect(2)
		// mod() has the sign of the divisor, and rem() of the dividend.
		truncate := math.Trunc
		if name == "mod" {
			truncate = math.Floor
		}
		result.evaluate = func(basis float64) float64 {
			dividend, divisor := a.evaluate(basis), nodes[1].evaluate(basis)
			return dividend - float64(divisor*truncate(dividend/divisor))
		}
	case "abs":
		expect(1)
		result.evaluate = func(basis float64) float64 { return math.Abs(a.evaluate(basis)) }
	case "sign":
		expect(1)
		result.typ = "number"
		result.evaluate = func(basis float64) float64 {
			value := a.evaluate(basis)
			if value > 0 {
				return 1
			} else if value < 0 {
				return -1
			}
			return value
		}
	case "clamp":
		expect(3)
		result.evaluate = func(basis float64) float64 {
			return max(a.evaluate(basis), min(nodes[1].evaluate(basis), nodes[2].evaluate(basis)))
		}
	}
	return result
}

// parseMath returns nil if the value isn't a valid math function. Lengths are
// resolved to px with resolveLength, which returns nil if they're invalid.
func parseMath(input string, resolveLength func(length string) *float64) *mathValue {
	input = jsTrim(input)
	if !mathFunction.MatchString(input) {
		return nil
	}
	var result *mathValue
	err := tryCatch(func() {
		p := &mathParser{tokens: mathTokenize(input), resolveLength: resolveLength}
		node := p.value()
		if p.index == len(p.tokens) {
			result = node
		}
	})
	if err != nil {
		return nil
	}
	return result
}

// mathRound rounds a value to a multiple of step with a rounding strategy.
// nearest rounds halfway values up, towards positive infinity.
// https://drafts.csswg.org/css-values-4/#round-func
func mathRound(strategy string, value, step float64) float64 {
	if step == 0 || step != step || !isFinite(value) {
		return math.NaN()
	}
	step = math.Abs(step)
	lower := float64(math.Floor(value/step) * step)
	upper := lower + step
	switch strategy {
	case "up":
		if value == lower {
			return lower
		}
		return upper
	case "down":
		return lower
	case "to-zero":
		if value < 0 && value != lower {
			return upper
		}
		return lower
	}
	if value-lower < upper-value {
		return lower
	}
	return upper
}
