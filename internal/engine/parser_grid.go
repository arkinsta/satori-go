// SPDX-License-Identifier: MPL-2.0
// Derived from Satori's src/parser/grid.ts.

package engine

import (
	"math"
	"regexp"
	"slices"
	"strings"
)

// resolveLengthFunc resolves a length to px, or returns nil if it isn't one.
type resolveLengthFunc func(value string) *float64

type gridToken struct {
	typ   string // names, value or function
	names []string
	value string // or the name of the function
	args  string
}

func gridInvalid(property string, value any) {
	throw("%s", `Invalid value for CSS property "`+property+`": "`+str(value)+`".`)
}

// gridTokenize splits a value into line names (`[a b]`), functions and other
// values.
func gridTokenize(value, property string) []gridToken {
	var tokens []gridToken
	for i := 0; i < len(value); {
		if n := shapesSpaceLen(value, i); n > 0 {
			i += n
			continue
		}
		if value[i] == '[' {
			end := strings.IndexByte(value[i:], ']')
			if end == -1 {
				gridInvalid(property, value)
			}
			tokens = append(tokens, gridToken{typ: "names", names: shapesFields(value[i+1 : i+end])})
			i += end + 1
			continue
		}
		j := i
		for j < len(value) && value[j] != '[' && value[j] != '(' && value[j] != ')' && shapesSpaceLen(value, j) == 0 {
			j++
		}
		if j < len(value) && value[j] == '(' {
			depth := 0
			end := j
			for ; end < len(value); end++ {
				if value[end] == '(' {
					depth++
				} else if value[end] == ')' {
					if depth--; depth == 0 {
						break
					}
				}
			}
			if end == len(value) {
				gridInvalid(property, value)
			}
			tokens = append(tokens, gridToken{typ: "function", value: strings.ToLower(value[i:j]), args: value[j+1 : end]})
			i = end + 1
			continue
		}
		if j == i {
			gridInvalid(property, value)
		}
		tokens = append(tokens, gridToken{typ: "value", value: value[i:j]})
		i = j
	}
	return tokens
}

// gridArguments splits function arguments by top-level commas.
func gridArguments(args string) []string {
	var result []string
	depth, start := 0, 0
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case '(':
			depth++
		case ')':
			depth--
		case ',':
			if depth == 0 {
				result = append(result, jsTrim(args[start:i]))
				start = i + 1
			}
		}
	}
	return append(result, jsTrim(args[start:]))
}

var (
	gridFlexPattern       = regexp.MustCompile(`^\+?(?:\d+(?:\.\d*)?|\.\d+)fr$`)
	gridPercentagePattern = regexp.MustCompile(`^\+?(?:\d+(?:\.\d*)?|\.\d+)%$`)
	gridCountPattern      = regexp.MustCompile(`^\d+$`)
	gridIntegerPattern    = regexp.MustCompile(`^[+-]?\d+$`)
	gridIdentPattern      = regexp.MustCompile(`^-?[_a-zA-Z][\w-]*$`)
	gridStringPattern     = regexp.MustCompile(`"([^"]*)"|'([^']*)'`)
	gridEmptyCellPattern  = regexp.MustCompile(`^\.+$`)
)

// gridBreadth returns nil for undefined.
func gridBreadth(value string, resolveLength resolveLengthFunc) any {
	normalized := strings.ToLower(jsTrim(value))
	switch normalized {
	case "auto", "min-content", "max-content":
		return normalized
	}
	if gridFlexPattern.MatchString(normalized) {
		return numStr(parseFloat(normalized)) + "fr"
	}
	if gridPercentagePattern.MatchString(normalized) {
		return numStr(parseFloat(normalized)) + "%"
	}
	// Math functions with percentages are resolved in the layout, with the size
	// of the grid container.
	if expression := parseMath(normalized, resolveLength); expression != nil {
		if expression.typ != "length" {
			return nil
		}
		if expression.percentage {
			return &calcLength{expression.evaluate}
		}
		if length := expression.evaluate(0); length >= 0 {
			return length
		}
		return nil
	}
	if length := resolveLength(normalized); length != nil && *length >= 0 {
		return *length
	}
	return nil
}

func gridIsFlex(breadth any) bool {
	s, ok := breadth.(string)
	return ok && strings.HasSuffix(s, "fr")
}

func gridTrackSizeOf(token gridToken, resolveLength resolveLengthFunc) (size gridTrackSize, ok bool) {
	switch token.typ {
	case "value":
		breadth := gridBreadth(token.value, resolveLength)
		if breadth == nil {
			return size, false
		}
		// A flex fraction is `minmax(auto, <flex>)`.
		if gridIsFlex(breadth) {
			return gridTrackSize{"auto", breadth}, true
		}
		return gridTrackSize{breadth, breadth}, true
	case "names":
		return size, false
	}
	if mathFunction.MatchString(token.value + "(") {
		breadth := gridBreadth(token.value+"("+token.args+")", resolveLength)
		return gridTrackSize{breadth, breadth}, breadth != nil
	}

	args := gridArguments(token.args)
	if token.value == "minmax" && len(args) == 2 {
		low := gridBreadth(args[0], resolveLength)
		high := gridBreadth(args[1], resolveLength)
		return gridTrackSize{low, high}, low != nil && high != nil && !gridIsFlex(low)
	}
	if token.value == "fit-content" && len(args) == 1 {
		limit := gridBreadth(args[0], resolveLength)
		_, isNumber := limit.(float64)
		if s, _ := limit.(string); isNumber || strings.HasSuffix(s, "%") {
			return gridTrackSize{"auto", &fitContent{limit}}, true
		}
	}
	return size, false
}

// gridTracks parses tracks and the names of the lines between them.
func gridTracks(tokens []gridToken, resolveLength resolveLengthFunc, parseRepeat func(args string) *gridRepeat, property string, value any) (tracks []any, lineNames [][]string) {
	var names []string
	hasNames := false
	for _, token := range tokens {
		if token.typ == "names" {
			names = append(names, token.names...)
			hasNames = hasNames || len(token.names) > 0
			continue
		}
		lineNames = append(lineNames, names)
		names = nil
		if token.typ == "function" && token.value == "repeat" {
			if parseRepeat == nil {
				gridInvalid(property, value)
			}
			tracks = append(tracks, parseRepeat(token.args))
			continue
		}
		size, ok := gridTrackSizeOf(token, resolveLength)
		if !ok {
			gridInvalid(property, value)
		}
		tracks = append(tracks, size)
	}
	lineNames = append(lineNames, names)
	if len(tracks) == 0 {
		gridInvalid(property, value)
	}
	if !hasNames {
		lineNames = nil
	}
	return tracks, lineNames
}

// gridString returns the value as a string, for values that aren't undefined
// or numbers.
func gridString(value any, property string) string {
	s, ok := value.(string)
	if !ok {
		gridInvalid(property, value)
	}
	return s
}

// parseGridTrackList parses `grid-template-columns` and `grid-template-rows`:
// `none`, or tracks with line names.
func parseGridTrackList(value any, resolveLength resolveLengthFunc, property string) *gridTrackList {
	if value == nil {
		return nil
	}
	if n, ok := value.(float64); ok {
		if n < 0 {
			gridInvalid(property, value)
		}
		return &gridTrackList{tracks: []any{gridTrackSize{n, n}}}
	}
	normalized := jsTrim(gridString(value, property))
	if normalized == "none" {
		return nil
	}

	autoRepeats := 0
	parseRepeat := func(args string) *gridRepeat {
		parts := gridArguments(args)
		normalizedCount := strings.ToLower(parts[0])
		var count any
		if normalizedCount == "auto-fill" || normalizedCount == "auto-fit" {
			count = normalizedCount
			if autoRepeats++; autoRepeats > 1 {
				gridInvalid(property, value)
			}
		} else if n := toNumber(normalizedCount); gridCountPattern.MatchString(normalizedCount) && n > 0 {
			count = n
		} else {
			gridInvalid(property, value)
		}
		tokens := gridTokenize(strings.Join(parts[1:], ","), property)
		tracks, lineNames := gridTracks(tokens, resolveLength, nil, property, value)
		repeat := &gridRepeat{count: count, lineNames: lineNames}
		for _, track := range tracks {
			repeat.tracks = append(repeat.tracks, track.(gridTrackSize))
		}
		return repeat
	}

	tracks, lineNames := gridTracks(gridTokenize(normalized, property), resolveLength, parseRepeat, property, value)
	return &gridTrackList{tracks, lineNames}
}

// parseGridAutoTracks parses `grid-auto-columns` and `grid-auto-rows`: track
// sizes.
func parseGridAutoTracks(value any, resolveLength resolveLengthFunc, property string) []gridTrackSize {
	if value == nil {
		return nil
	}
	if n, ok := value.(float64); ok {
		if n < 0 {
			gridInvalid(property, value)
		}
		return []gridTrackSize{{n, n}}
	}
	sizes := []gridTrackSize{}
	for _, token := range gridTokenize(gridString(value, property), property) {
		size, ok := gridTrackSizeOf(token, resolveLength)
		if !ok {
			gridInvalid(property, value)
		}
		sizes = append(sizes, size)
	}
	return sizes
}

// parseGridAutoFlow parses `grid-auto-flow`: `row` or `column`, and `dense`.
func parseGridAutoFlow(value any) string {
	if value == nil {
		return ""
	}
	axis, dense := "", false
	for _, word := range shapesWords(strings.ToLower(gridString(value, "gridAutoFlow"))) {
		switch {
		case (word == "row" || word == "column") && axis == "":
			axis = word
		case word == "dense" && !dense:
			dense = true
		default:
			gridInvalid("gridAutoFlow", value)
		}
	}
	if axis == "" {
		axis = "row"
	}
	if dense {
		return axis + " dense"
	}
	return axis
}

func gridIsCustomIdent(word string) bool {
	return gridIdentPattern.MatchString(word) && word != "auto" && word != "span"
}

// parseGridLine parses `grid-row-start`, `grid-row-end`, `grid-column-start`
// and `grid-column-end`: `auto`, `<integer> && <custom-ident>?` or
// `span && [<integer> || <custom-ident>]`.
func parseGridLine(value any, property string) *gridLine {
	if value == nil {
		return nil
	}
	if n, ok := value.(float64); ok {
		if n != math.Trunc(n) || !isFinite(n) || n == 0 {
			gridInvalid(property, value)
		}
		return &gridLine{number: n}
	}
	words := shapesWords(gridString(value, property))
	if len(words) == 1 && words[0] == "auto" {
		return nil
	}

	span, hasInteger := false, false
	integer := 0.0
	name := ""
	for _, word := range words {
		switch {
		case word == "span" && !span:
			span = true
		case !hasInteger && gridIntegerPattern.MatchString(word):
			integer = parseInt(word)
			hasInteger = true
		case name == "" && gridIsCustomIdent(word):
			name = word
		default:
			gridInvalid(property, value)
		}
	}
	if span {
		if !hasInteger && name == "" || hasInteger && integer <= 0 {
			gridInvalid(property, value)
		}
		if !hasInteger {
			integer = 1
		}
		return &gridLine{span: true, number: integer, name: name}
	}
	if integer == 0 && (hasInteger || name == "") {
		gridInvalid(property, value)
	}
	return &gridLine{number: integer, name: name}
}

// expandGridPlacement expands `grid-row`, `grid-column` and `grid-area` into
// lines. Omitted end lines are the start line if it's a name, and `auto`
// otherwise.
func expandGridPlacement(property string, value any) *Obj {
	var parts []any
	if n, ok := value.(float64); ok {
		parts = []any{n}
	} else {
		for part := range strings.SplitSeq(gridString(value, property), "/") {
			part = jsTrim(part)
			if part == "" {
				gridInvalid(property, value)
			}
			parts = append(parts, part)
		}
	}
	maxParts := 2
	if property == "gridArea" {
		maxParts = 4
	}
	if len(parts) > maxParts {
		gridInvalid(property, value)
	}
	at := func(i int, start any) any {
		if i < len(parts) {
			return parts[i]
		}
		if name, ok := start.(string); ok && gridIsCustomIdent(name) {
			return name
		}
		return "auto"
	}

	if property == "gridArea" {
		rowStart := parts[0]
		columnStart := at(1, rowStart)
		return obj(
			"gridRowStart", rowStart,
			"gridColumnStart", columnStart,
			"gridRowEnd", at(2, rowStart),
			"gridColumnEnd", at(3, columnStart),
		)
	}
	return obj(property+"Start", parts[0], property+"End", at(1, parts[0]))
}

// parseGridTemplateAreas parses `grid-template-areas`: `none`, or a string for
// each row.
func parseGridTemplateAreas(value any) *gridTemplateAreas {
	if value == nil {
		return nil
	}
	text := gridString(value, "gridTemplateAreas")
	if jsTrim(text) == "none" {
		return nil
	}
	invalid := func() { gridInvalid("gridTemplateAreas", value) }
	var rows [][]string
	rest := gridStringPattern.ReplaceAllStringFunc(text, func(s string) string {
		rows = append(rows, shapesWords(s[1:len(s)-1]))
		return ""
	})
	if jsTrim(rest) != "" || len(rows) == 0 {
		invalid()
	}
	columnCount := len(rows[0])
	for _, row := range rows {
		if len(row) != columnCount || row[0] == "" {
			invalid()
		}
	}

	// The bounds of each named area, which must be filled rectangles.
	result := &gridTemplateAreas{rowCount: len(rows), columnCount: columnCount}
	indexes := map[string]int{}
	for r, row := range rows {
		for c, cell := range row {
			if gridEmptyCellPattern.MatchString(cell) {
				continue
			}
			i, ok := indexes[cell]
			if !ok {
				if !gridIsCustomIdent(cell) {
					invalid()
				}
				indexes[cell] = len(result.areas)
				result.areas = append(result.areas, gridTemplateArea{cell, r + 1, r + 2, c + 1, c + 2})
				continue
			}
			area := &result.areas[i]
			area.rowEnd = r + 2
			area.columnStart = min(area.columnStart, c+1)
			area.columnEnd = max(area.columnEnd, c+2)
		}
	}
	for _, area := range result.areas {
		for r := area.rowStart - 1; r < area.rowEnd-1; r++ {
			for c := area.columnStart - 1; c < area.columnEnd-1; c++ {
				if rows[r][c] != area.name {
					invalid()
				}
			}
		}
	}
	return result
}

type gridShorthandToken struct {
	typ   string // string, slash or value
	value string
}

// gridTokenizeShorthand splits a value into strings, slashes and other values
// with line names.
func gridTokenizeShorthand(value, property string) []gridShorthandToken {
	var tokens []gridShorthandToken
	for i := 0; i < len(value); {
		if n := shapesSpaceLen(value, i); n > 0 {
			i += n
			continue
		}
		char := value[i]
		if char == '"' || char == '\'' {
			end := strings.IndexByte(value[i+1:], char)
			if end == -1 {
				gridInvalid(property, value)
			}
			tokens = append(tokens, gridShorthandToken{"string", value[i+1 : i+1+end]})
			i += end + 2
			continue
		}
		if char == '/' {
			tokens = append(tokens, gridShorthandToken{typ: "slash"})
			i++
			continue
		}
		j, depth := i, 0
		for ; j < len(value); j++ {
			c := value[j]
			if c == '(' || c == '[' {
				depth++
			} else if c == ')' || c == ']' {
				depth--
			} else if depth == 0 && (c == '/' || c == '"' || c == '\'' || shapesSpaceLen(value, j) > 0) {
				break
			}
		}
		tokens = append(tokens, gridShorthandToken{"value", value[i:j]})
		i = j
	}
	return tokens
}

func gridJoin(tokens []gridShorthandToken) string {
	values := make([]string, len(tokens))
	for i, token := range tokens {
		values[i] = token.value
	}
	return strings.Join(values, " ")
}

func gridIsString(token gridShorthandToken) bool { return token.typ == "string" }

// gridSlash returns the index of the slash, or -1, and how many there are.
func gridSlash(tokens []gridShorthandToken) (index, count int) {
	index = -1
	for i, token := range tokens {
		if token.typ == "slash" {
			if count == 0 {
				index = i
			}
			count++
		}
	}
	return index, count
}

// expandGridTemplate expands `grid-template`: `none`, `<rows> / <columns>`, or
// rows with the strings of `grid-template-areas`, optionally followed by
// `/ <columns>`.
func expandGridTemplate(value, property string) *Obj {
	if property == "" {
		property = "gridTemplate"
	}
	expand := func(rows, columns, areas string) *Obj {
		return obj("gridTemplateRows", rows, "gridTemplateColumns", columns, "gridTemplateAreas", areas)
	}
	tokens := gridTokenizeShorthand(jsTrim(value), property)
	if len(tokens) == 1 && strings.ToLower(tokens[0].value) == "none" {
		return expand("none", "none", "none")
	}
	slash, slashes := gridSlash(tokens)
	if slashes > 1 {
		gridInvalid(property, value)
	}
	before := tokens
	var after []gridShorthandToken
	if slash != -1 {
		before, after = tokens[:slash], tokens[slash+1:]
	}
	if slices.ContainsFunc(after, gridIsString) {
		gridInvalid(property, value)
	}

	if !slices.ContainsFunc(before, gridIsString) {
		if slash == -1 || len(before) == 0 || len(after) == 0 {
			gridInvalid(property, value)
		}
		return expand(gridJoin(before), gridJoin(after), "none")
	}

	// `[<line-names>? <string> <track-size>? <line-names>?]+`
	var rows, areas []string
	i := 0
	isLineNames := func() bool {
		return i < len(before) && before[i].typ == "value" && strings.HasPrefix(before[i].value, "[")
	}
	for i < len(before) {
		if isLineNames() {
			rows = append(rows, before[i].value)
			i++
		}
		if i >= len(before) || before[i].typ != "string" {
			gridInvalid(property, value)
		}
		areas = append(areas, gridQuote(before[i].value))
		i++
		if i < len(before) && before[i].typ == "value" && !isLineNames() {
			rows = append(rows, before[i].value)
			i++
		} else {
			rows = append(rows, "auto")
		}
		if isLineNames() {
			rows = append(rows, before[i].value)
			i++
		}
	}
	columns := "none"
	if slash != -1 {
		if len(after) == 0 {
			gridInvalid(property, value)
		}
		columns = gridJoin(after)
	}
	return expand(strings.Join(rows, " "), columns, strings.Join(areas, " "))
}

// gridQuote is JSON.stringify(s).
func gridQuote(s string) string {
	const hex = "0123456789abcdef"
	var b strings.Builder
	b.WriteByte('"')
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == '"' || c == '\\':
			b.WriteByte('\\')
			b.WriteByte(c)
		case c >= ' ':
			b.WriteByte(c)
		case c == '\n':
			b.WriteString(`\n`)
		case c == '\r':
			b.WriteString(`\r`)
		case c == '\t':
			b.WriteString(`\t`)
		case c == '\b':
			b.WriteString(`\b`)
		case c == '\f':
			b.WriteString(`\f`)
		default:
			b.WriteString(`\u00`)
			b.WriteByte(hex[c>>4])
			b.WriteByte(hex[c&15])
		}
	}
	b.WriteByte('"')
	return b.String()
}

// expandGrid expands `grid`: a `grid-template`, or `auto-flow` with implicit
// tracks on one side of the slash and explicit tracks on the other.
func expandGrid(value string) *Obj {
	tokens := gridTokenizeShorthand(jsTrim(value), "grid")
	isAutoFlow := func(token gridShorthandToken) bool {
		return token.typ == "value" && strings.ToLower(token.value) == "auto-flow"
	}
	autoFlowIndex := slices.IndexFunc(tokens, isAutoFlow)
	if autoFlowIndex == -1 {
		result := expandGridTemplate(value, "grid")
		result.Set("gridAutoRows", "auto")
		result.Set("gridAutoColumns", "auto")
		result.Set("gridAutoFlow", "row")
		return result
	}
	slash, slashes := gridSlash(tokens)
	if slashes != 1 {
		gridInvalid("grid", value)
	}
	rowFlow := autoFlowIndex < slash
	side, other := tokens[slash+1:], tokens[:slash]
	if rowFlow {
		side, other = other, side
	}
	// `[auto-flow && dense?] <track-size>*`
	dense := false
	flowCount, start := 0, 0
	for start < len(side) && start < 2 {
		token := side[start]
		if isAutoFlow(token) {
			flowCount++
		} else if token.typ == "value" && strings.ToLower(token.value) == "dense" {
			dense = true
		} else {
			break
		}
		start++
	}
	sizes := side[start:]
	if flowCount != 1 || len(other) == 0 ||
		slices.ContainsFunc(side, gridIsString) ||
		slices.ContainsFunc(sizes, isAutoFlow) ||
		slices.ContainsFunc(other, gridIsString) ||
		slices.ContainsFunc(other, isAutoFlow) {
		gridInvalid("grid", value)
	}
	implicit := "auto"
	if len(sizes) > 0 {
		implicit = gridJoin(sizes)
	}
	rows, columns, flow, autoRows, autoColumns := gridJoin(other), "none", "column", "auto", implicit
	if rowFlow {
		rows, columns, flow, autoRows, autoColumns = "none", rows, "row", implicit, "auto"
	}
	if dense {
		flow += " dense"
	}
	return obj(
		"gridTemplateRows", rows,
		"gridTemplateColumns", columns,
		"gridTemplateAreas", "none",
		"gridAutoFlow", flow,
		"gridAutoRows", autoRows,
		"gridAutoColumns", autoColumns,
	)
}
