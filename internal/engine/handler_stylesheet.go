// SPDX-License-Identifier: MPL-2.0
// Derived from Satori's src/handler/stylesheet.ts.

package engine

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"regexp"
	"slices"
	"strings"
)

// Applies the stylesheets of <style> elements. They're parsed by the layout
// engine (see wasm/layout/src/css.rs), then the declarations of the rules that
// match each element are merged with its inline style in cascade order, so that
// the rest of Satori handles them like inline styles.

const (
	// treeMaxDepth is how deep trees of elements may be nested.
	treeMaxDepth = 1000
	// cssMaxNesting is how deep rules and conditions may be nested.
	cssMaxNesting = 200
	// These bound the work and memory of a stylesheet: the compound selectors
	// that are tested, the rules that match elements, the declarations that are
	// merged, and those that are left in the styles of all elements. They're far beyond real stylesheets.
	cssMaxMatchSteps   = 100_000_000
	cssMaxMatches      = 5_000_000
	cssMaxDeclarations = 5_000_000
	cssMaxStyles       = 1_000_000
	// cssMemoThreshold is after how many steps for one element the results of
	// matching are remembered, which keeps backtracking polynomial.
	cssMemoThreshold = 4096
	cssMemoMaxSize   = 1 << 20
)

// treeSpaceClass has the characters of JavaScript's \s, for character classes.
const treeSpaceClass = `\s\v\x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}\x{feff}`

func treeIsSpace(r rune) bool { return strings.ContainsRune(jsSpaces, r) }

// treeFields is s.split(/\s+/).filter(Boolean).
func treeFields(s string) []string { return strings.FieldsFunc(s, treeIsSpace) }

// viewport is the size of the image. A missing size is nil.
type viewport struct{ width, height *float64 }

// containerSize is the size of the content box of a query container.
type containerSize struct{ width, height float64 }

// containerQueries depend on the size of containers, which is known after
// layout. Without sizes, they don't match, and queried is set when they could,
// so that the tree is laid out again with the sizes of its containers.
type containerQueries struct {
	// sizes are the sizes of containers, by their containerProp.
	sizes   map[int]containerSize
	queried bool
}

// containerProp is the prop of query containers, their index in tree order. It's
// an int.
const containerProp = "__satoriContainer"

// styleValidation is how the declarations of stylesheets are validated.
type styleValidation struct {
	// getError is the error of a declaration, if its value is invalid.
	getError func(name string, value any) error
	// onError reports the errors of declarations that are dropped.
	onError func(error)
}

type cssDeclaration struct {
	name string
	// value is a string, or the list of parts of `content`.
	value     any
	important bool
}

// cssSelector has compound selectors (cssCompound) in parts, and the combinators
// between them.
type cssSelector struct {
	compounds []cssCompound
	// combinators[i] is between compounds[i] and compounds[i+1].
	combinators []byte
	specificity int
	// pseudo is the pseudo-element it selects, e.g. "before".
	pseudo string
}

type cssCompound []*cssSimple

type cssSimple struct {
	kind                  string
	name                  string
	operator, value, flag string
	a, b                  float64
	// list has the selectors of `:is()` etc., or the ones of the parent rule for `&`.
	list    []*cssSelector
	hasList bool
	langs   []string
}

type cssRule struct {
	selectors    []*cssSelector
	declarations []*cssDeclaration
	order        int
	// layer is the full name of its layer, "" for none.
	layer      string
	rank       int
	containers []*containerCondition
}

type registeredProperty struct {
	inherits bool
	initial  *string
}

type cssInitialValue struct{ name, value string }

// initialValues are the initial values of registered custom properties.
type initialValues struct{ all, notInherited []cssInitialValue }

// containerCondition is the condition of a `@container` rule, for the container
// with a name.
type containerCondition struct {
	name, query string
	block       bool
}

// cssElement is an element of the tree, for matching selectors.
type cssElement struct {
	typ      string
	path     string
	props    *Obj
	parent   *cssElement
	siblings *cssSiblings
	index    int
	// typeIndex is its index among the siblings with the same type.
	typeIndex int
	children  cssSiblings
	text      bool
	classes   []string
	lang      any
	svg       bool
	container *queryContainer

	matched, before, after, placeholder []matchedRule
	hasPseudos                          bool
	// custom are the custom properties it declares, see cascade.
	custom map[string]bool
	// style is its style from the stylesheets, see cascade.
	style *Obj
}

type cssSiblings struct {
	list  []*cssElement
	types map[string]int
}

type queryContainer struct {
	index int
	typ   string // inline-size or size
	names []string
}

type matchedRule struct {
	rule        *cssRule
	specificity int
}

// Specificities are compared as numbers.
const (
	specificityID    = 1 << 20
	specificityClass = 1 << 10
	specificityType  = 1
)

func treeSet(items ...string) map[string]bool {
	set := make(map[string]bool, len(items))
	for _, item := range items {
		set[item] = true
	}
	return set
}

var cssLogicalPseudoClasses = treeSet("is", "where", "not", "has")

var cssPseudoClasses = treeSet(
	"root", "scope", "empty", "first-child", "last-child", "only-child",
	"first-of-type", "last-of-type", "only-of-type", "link", "any-link",
	"-webkit-any-link", "defined",
	// These never match, since there are no shadow trees.
	"host",
	// These match by the attributes of form controls, see matchesFormState.
	"checked", "default", "disabled", "enabled", "required", "optional",
	"read-write", "read-only", "placeholder-shown",
	// These never match, since elements aren't interactive.
	"hover", "active", "focus", "focus-visible", "focus-within", "visited",
	"target", "target-within", "indeterminate", "valid", "invalid",
	"user-valid", "user-invalid", "in-range", "out-of-range", "autofill",
	"-webkit-autofill", "playing", "paused", "fullscreen", "modal",
	"popover-open", "open", "closed",
)

// Functional pseudo-classes of shadow trees and custom elements, which never
// match. Browsers accept them, so rules with them aren't dropped.
var cssNeverMatchingFunctions = treeSet("host", "host-context", "state")

func cssTooComplex() { abort(errors.New("the stylesheets are too complex")) }

func cssTooNested() { throw("The rules of a stylesheet are nested too deeply.") }

func treeCheckDepth(depth int) {
	if depth > treeMaxDepth {
		throw("Elements are nested too deeply.")
	}
}

// applyStyleSheets applies the stylesheets in the tree, which has no components.
// Without stylesheets, the tree is returned as is. The tree isn't modified.
func applyStyleSheets(env *renderEnv, root any, vp viewport, validation styleValidation, containers *containerQueries) any {
	return applyStyleSheetsWith(env, func(css string) string { return env.engine.parseCSS(css) }, root, vp, validation, containers)
}

// StyleSheet is a parsed stylesheet that renders share, so it's never modified.
type StyleSheet struct{ items []any }

// ParseStyleSheet parses a stylesheet for Options.StyleSheet.
func ParseStyleSheet(ctx context.Context, css string) (sheet *StyleSheet, err error) {
	defer boundary(&err)
	engine, err := acquireLayoutEngine(ctx)
	if err != nil {
		return nil, err
	}
	defer engine.release()
	return &StyleSheet{parseCSSJSON(engine.parseCSS(css))}, nil
}

func applyStyleSheetsWith(env *renderEnv, parseCSS func(css string) string, root any, vp viewport, validation styleValidation, containers *containerQueries) any {
	var sheets []string
	collectStyleSheets(root, &sheets, vp, 0)
	if len(sheets) == 0 && env.styleSheet == nil {
		return root
	}

	parsed := make([][]any, 0, len(sheets)+1)
	if env.styleSheet != nil {
		parsed = append(parsed, env.styleSheet.items)
	}
	for _, css := range sheets {
		env.tick()
		parsed = append(parsed, parseCSSJSON(parseCSS(css)))
	}
	state := &cssCompileState{viewport: vp, layers: map[string]int{}, properties: &Obj{}}
	// Feature queries aren't errors, so they're not reported.
	if validation.getError != nil {
		state.supported = checkSupportsDeclarations(env, parsed, validation.getError)
	}
	for _, items := range parsed {
		state.compileRules(items, nil, "", nil, 0)
	}
	rules := state.rules
	rankLayers(rules, state.layers)
	initial := getInitialValues(state.properties)
	if len(rules) == 0 && initial == nil {
		return root
	}

	var roots cssSiblings
	buildCSSElements(root, nil, &roots, nil, 0)
	// Rules are matched first, so that only the declarations that apply are
	// validated.
	var nodes []*cssElement
	var sizes map[int]containerSize
	if containers != nil {
		sizes = containers.sizes
	}
	m := &cssMatcher{env: env, sizes: sizes, conditions: map[conditionKey]bool{}, has: map[hasKey]bool{}}
	context := &rebuildContext{env: env, parseCSS: parseCSS, initial: initial, contents: map[string][]any{}}
	containerCount := 0
	var visit func(node *cssElement)
	visit = func(node *cssElement) {
		node.matched = m.matchRules(node, rules, "")
		// Containers are known before their descendants are matched, and before
		// their own pseudo-elements, which can query them.
		if (state.containerRules || state.containerUnits) && !node.svg {
			node.container = getQueryContainer(env, node, containerCount)
			if node.container != nil {
				containerCount++
			}
		}
		if !node.svg && !noGeneratedContent[node.typ] {
			node.hasPseudos = true
			node.before = m.matchRules(node, rules, "before")
			node.after = m.matchRules(node, rules, "after")
		}
		if node.typ == "input" && !node.svg {
			node.placeholder = m.matchRules(node, rules, "placeholder")
		}
		nodes = append(nodes, node)
		for _, child := range node.children.list {
			visit(child)
		}
	}
	for _, node := range roots.list {
		visit(node)
	}
	if containers != nil {
		containers.queried = containerCount > 0
	}
	if validation.getError != nil {
		context.invalid = findInvalidDeclarations(env, nodes, validation)
	}
	if state.containerUnits {
		context.units = &containerUnits{sizes: sizes, viewport: vp}
	}

	children := context.rebuild(root, roots.list)
	if e, ok := root.(*Element); ok && e != nil && e.Type == fragmentType {
		clone := *e
		clone.Props = e.Props.Clone()
		clone.Props.Set("children", children)
		return &clone
	}
	if len(children) > 0 {
		return children[0]
	}
	return root
}

func parseCSSJSON(text string) []any {
	var items []any
	if err := json.Unmarshal([]byte(text), &items); err != nil {
		throw("Failed to parse a stylesheet: %s", err.Error())
	}
	return items
}

func cssJSONList(v any) []any {
	list, _ := v.([]any)
	return list
}

func cssJSONString(v any) string {
	s, _ := v.(string)
	return s
}

func cssJSONAt(list []any, i int) any {
	if i < len(list) {
		return list[i]
	}
	return nil
}

func cssJSONStrings(v any) []string {
	list := cssJSONList(v)
	out := make([]string, len(list))
	for i := range list {
		out[i] = cssJSONString(list[i])
	}
	return out
}

// collectStyleSheets collects the text of <style> elements in tree order.
// Stylesheets inside <svg> are drawn with it.
func collectStyleSheets(node any, sheets *[]string, vp viewport, depth int) {
	treeCheckDepth(depth)
	for _, child := range normalizeChildren(node) {
		e, ok := child.(*Element)
		if !ok || e == nil {
			continue
		}
		if e.Type == "style" {
			media := e.Props.Get("media")
			if isNullish(media) || matchesMedia(str(media), vp) {
				var text strings.Builder
				for _, c := range normalizeChildren(e.Props.Get("children")) {
					if s, ok := c.(string); ok {
						text.WriteString(s)
					}
				}
				*sheets = append(*sheets, text.String())
			}
		} else if e.Type != "svg" {
			collectStyleSheets(e.Props.Get("children"), sheets, vp, depth+1)
		}
	}
}

type cssCompileState struct {
	rules           []*cssRule
	order           int
	anonymousLayers int
	// layers are the layers in the order they're declared, by name.
	layers   map[string]int
	viewport viewport
	// supported is whether the declarations of @supports are supported.
	supported map[string]bool
	// containerRules is whether there are rules in @container.
	containerRules bool
	// containerUnits is whether declarations have container units, e.g. `cqw`.
	containerUnits bool
	// properties are the custom properties registered with @property.
	properties *Obj
}

// compileRules compiles parsed rules into a flat list. In style rules,
// declarations after nested rules come after them, with the same selectors.
func (state *cssCompileState) compileRules(items []any, parent []*cssSelector, layer string, containers []*containerCondition, depth int) {
	if depth > cssMaxNesting {
		cssTooNested()
	}
	var declarations []*cssDeclaration
	flush := func() {
		if len(declarations) > 0 && parent != nil {
			state.rules = append(state.rules, &cssRule{
				selectors:    parent,
				declarations: declarations,
				order:        state.order,
				layer:        layer,
				containers:   containers,
			})
			state.order++
		}
		declarations = nil
	}

	for _, raw := range items {
		if list, ok := raw.([]any); ok {
			d := &cssDeclaration{name: cssJSONString(cssJSONAt(list, 0)), value: cssJSONAt(list, 1), important: truthy(cssJSONAt(list, 2))}
			declarations = append(declarations, d)
			if s, ok := d.value.(string); ok && containerUnitRegexp.MatchString(s) {
				state.containerUnits = true
			}
			continue
		}
		item, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		flush()
		body := cssJSONList(item["b"])
		if s, ok := item["s"].([]any); ok {
			// Like in browsers, a selector list with an invalid selector is
			// invalid.
			selectors := make([]*cssSelector, 0, len(s))
			for _, selector := range s {
				compiled := compileSelector(cssJSONList(selector), parent)
				if compiled == nil {
					break
				}
				selectors = append(selectors, compiled)
			}
			if len(selectors) == len(s) {
				state.compileRules(body, selectors, layer, containers, depth+1)
			}
		} else if query, ok := item["m"].(string); ok {
			if matchesMedia(query, state.viewport) {
				state.compileRules(body, parent, layer, containers, depth+1)
			}
		} else if condition, ok := item["u"].(string); ok {
			if matchesSupports(condition, state.supported) {
				state.compileRules(body, parent, layer, containers, depth+1)
			}
		} else if prelude, ok := item["c"].(string); ok {
			state.containerRules = true
			state.compileRules(body, parent, layer,
				append(slices.Clone(containers), parseContainerPrelude(prelude)), depth+1)
		} else if name, ok := item["p"].(string); ok {
			registerProperty(name, body, state.properties)
		} else if names, ok := item["l"].([]any); ok {
			prefix := ""
			if layer != "" {
				prefix = layer + "."
			}
			if _, ok := item["b"]; !ok {
				for _, name := range names {
					state.declareLayer(prefix + cssJSONString(name))
				}
				continue
			}
			var name string
			if len(names) > 0 {
				name = cssJSONString(names[0])
			} else {
				name = "\x00" + numStr(float64(state.anonymousLayers))
				state.anonymousLayers++
			}
			nested := prefix + name
			state.declareLayer(nested)
			state.compileRules(body, parent, nested, containers, depth+1)
		}
	}
	flush()
}

// registerProperty registers a custom property of @property, if its descriptors
// are valid. Like in browsers, the last valid rule for a property wins.
func registerProperty(name string, descriptors []any, properties *Obj) {
	values := map[string]string{}
	for _, raw := range descriptors {
		if item, ok := raw.([]any); ok {
			values[strings.ToLower(cssJSONString(cssJSONAt(item, 0)))] = jsTrim(str(cssJSONAt(item, 1)))
		}
	}
	syntax, hasSyntax := values["syntax"]
	inherits := strings.ToLower(values["inherits"])
	if !hasSyntax || inherits != "true" && inherits != "false" {
		return
	}
	p := &registeredProperty{inherits: inherits == "true"}
	if initial, ok := values["initial-value"]; ok {
		p.initial = &initial
	} else if !isUniversalSyntax(syntax) {
		// Only the universal syntax `"*"` doesn't need an initial value.
		return
	}
	properties.Set(name, p)
}

func isUniversalSyntax(syntax string) bool {
	n := len(syntax)
	return n >= 3 && (syntax[0] == '"' || syntax[0] == '\'') && syntax[n-1] == syntax[0] &&
		jsTrim(syntax[1:n-1]) == "*"
}

// getInitialValues returns the initial values of registered custom properties,
// if any.
func getInitialValues(properties *Obj) *initialValues {
	v := &initialValues{}
	for _, entry := range properties.entries {
		p := entry.val.(*registeredProperty)
		if p.initial != nil {
			v.all = append(v.all, cssInitialValue{entry.key, *p.initial})
		}
		// Without an initial value, a property that isn't inherited has the
		// guaranteed-invalid value, `initial`, unless it's declared.
		if !p.inherits {
			value := "initial"
			if p.initial != nil {
				value = *p.initial
			}
			v.notInherited = append(v.notInherited, cssInitialValue{entry.key, value})
		}
	}
	if len(v.all) == 0 && len(v.notInherited) == 0 {
		return nil
	}
	return v
}

// layerPrefixes calls f with the full names of a layer and its parents, from the
// outermost one.
func layerPrefixes(layer string, f func(name string)) {
	for i := 0; i < len(layer); i++ {
		if layer[i] == '.' {
			f(layer[:i])
		}
	}
	if layer != "" {
		f(layer)
	}
}

func (state *cssCompileState) declareLayer(layer string) {
	layerPrefixes(layer, func(name string) {
		if _, ok := state.layers[name]; !ok {
			state.layers[name] = len(state.layers)
		}
	})
}

// rankLayers ranks the layers of rules. Layers are ordered by when they're first
// declared, the rules of a layer come after its sublayers, and rules without a
// layer come last.
func rankLayers(rules []*cssRule, layers map[string]int) {
	type layerKey struct {
		name string
		key  []int
	}
	var keys []layerKey
	seen := map[string]bool{}
	for _, rule := range rules {
		if seen[rule.layer] {
			continue
		}
		seen[rule.layer] = true
		var key []int
		layerPrefixes(rule.layer, func(name string) { key = append(key, layers[name]) })
		keys = append(keys, layerKey{rule.layer, append(key, math.MaxInt)})
	}
	slices.SortStableFunc(keys, func(a, b layerKey) int { return slices.Compare(a.key, b.key) })
	ranks := make(map[string]int, len(keys))
	for i, k := range keys {
		ranks[k.name] = i
	}
	for _, rule := range rules {
		rule.rank = ranks[rule.layer]
	}
}

func hasNesting(value any) bool {
	list, ok := value.([]any)
	if !ok {
		return false
	}
	if len(list) == 1 && list[0] == any("&") {
		return true
	}
	return slices.ContainsFunc(list, hasNesting)
}

// prefixSelector puts an anchor before a relative selector, which can start with
// a combinator.
func prefixSelector(raw []any, anchor string) []any {
	parts := []any{[]any{[]any{anchor}}}
	if _, ok := cssJSONAt(raw, 0).(string); !ok {
		parts = append(parts, " ")
	}
	return append(parts, raw...)
}

// compileSelector compiles a selector. In nested rules, selectors without `&`
// are relative to the parent rule, and `&` matches what the parent rule matches,
// like `:is()`. It returns nil if the selector is invalid.
func compileSelector(raw []any, parent []*cssSelector) *cssSelector {
	if parent != nil && !hasNesting(raw) {
		raw = prefixSelector(raw, "&")
	}
	return compileSelectorParts(raw, parent, true)
}

// compileSelectorParts compiles the parts of a selector. A pseudo-element can
// only end the selector of a rule, and the rest matches its originating element.
func compileSelectorParts(raw []any, parent []*cssSelector, allowPseudo bool) *cssSelector {
	s := &cssSelector{}
	for i, part := range raw {
		if combinator, ok := part.(string); ok {
			// Compounds and combinators alternate.
			if combinator == "" || len(s.combinators) != len(s.compounds)-1 {
				return nil
			}
			s.combinators = append(s.combinators, combinator[0])
			continue
		}
		if len(s.compounds) != len(s.combinators) {
			return nil
		}
		simples := cssJSONList(part)
		compound := make(cssCompound, 0, len(simples))
		for j, simple := range simples {
			simple := cssJSONList(simple)
			if cssJSONAt(simple, 0) == any("::") {
				if !allowPseudo || i != len(raw)-1 || j != len(simples)-1 {
					return nil
				}
				s.pseudo = cssJSONString(cssJSONAt(simple, 1))
				s.specificity += specificityType
				continue
			}
			compiled := compileSimple(simple, parent)
			if compiled == nil {
				return nil
			}
			compound = append(compound, compiled)
			s.specificity += simpleSpecificity(compiled)
		}
		s.compounds = append(s.compounds, compound)
	}
	if len(s.compounds) == 0 || len(s.compounds) != len(s.combinators)+1 {
		return nil
	}
	return s
}

func compileSelectorList(raw any, parent []*cssSelector, forgiving, relative bool) (list []*cssSelector, ok bool) {
	items, ok := raw.([]any)
	if !ok {
		return nil, false
	}
	for _, item := range items {
		selector := cssJSONList(item)
		if relative {
			// Relative selectors of `:has()` are anchored at its element.
			selector = prefixSelector(selector, "@")
		}
		if compiled := compileSelectorParts(selector, parent, false); compiled != nil {
			list = append(list, compiled)
		} else if !forgiving {
			return nil, false
		}
	}
	return list, true
}

func compileSimple(simple []any, parent []*cssSelector) *cssSimple {
	s := &cssSimple{kind: cssJSONString(cssJSONAt(simple, 0)), name: cssJSONString(cssJSONAt(simple, 1))}
	switch s.kind {
	case "t":
		s.name = strings.ToLower(s.name)
	case "[":
		s.name = strings.ToLower(s.name)
		s.operator = cssJSONString(cssJSONAt(simple, 2))
		s.value = cssJSONString(cssJSONAt(simple, 3))
		s.flag = cssJSONString(cssJSONAt(simple, 4))
	case "&":
		s.list, s.hasList = parent, parent != nil
	case ":":
		if cssLogicalPseudoClasses[s.name] {
			// Upstream throws a TypeError without arguments, e.g. for `a:is {}`.
			var ok bool
			s.list, ok = compileSelectorList(cssJSONAt(simple, 2), parent, s.name == "is" || s.name == "where", s.name == "has")
			if !ok {
				return nil
			}
			return s
		}
		if strings.HasPrefix(s.name, "nth-") {
			s.a, s.b = math.NaN(), math.NaN()
			if a, ok := cssJSONAt(simple, 2).(float64); ok {
				s.a = a
			}
			if b, ok := cssJSONAt(simple, 3).(float64); ok {
				s.b = b
			}
			if of := cssJSONAt(simple, 4); of != nil {
				if s.list, s.hasList = compileSelectorList(of, parent, false, false); !s.hasList {
					return nil
				}
			}
			return s
		}
		if s.name == "lang" {
			if len(simple) < 3 {
				return nil
			}
			s.langs = cssJSONStrings(simple[2])
			return s
		}
		// Other functional pseudo-classes aren't supported.
		if cssNeverMatchingFunctions[s.name] || len(simple) == 2 && cssPseudoClasses[s.name] {
			return s
		}
		return nil
	}
	return s
}

func maxSpecificity(selectors []*cssSelector) int {
	highest := 0
	for _, selector := range selectors {
		highest = max(highest, selector.specificity)
	}
	return highest
}

func simpleSpecificity(simple *cssSimple) int {
	switch simple.kind {
	case "#":
		return specificityID
	case ".", "[":
		return specificityClass
	case "t":
		return specificityType
	case "&":
		// `&` without a parent rule is `:scope`.
		if simple.hasList {
			return maxSpecificity(simple.list)
		}
		return specificityClass
	case ":":
		switch simple.name {
		case "where":
			return 0
		case "is", "not", "has":
			return maxSpecificity(simple.list)
		}
		if strings.HasPrefix(simple.name, "nth-") {
			return specificityClass + maxSpecificity(simple.list)
		}
		return specificityClass
	}
	return 0
}

func buildCSSElements(children any, parent *cssElement, siblings *cssSiblings, lang any, depth int) {
	treeCheckDepth(depth)
	for _, child := range normalizeChildren(children) {
		e, ok := child.(*Element)
		if !ok || e == nil {
			if parent != nil {
				parent.text = true
			}
			continue
		}
		className := e.Props.Get("className")
		if isNullish(className) {
			className = e.Props.Get("class")
		}
		node := &cssElement{
			typ:      strings.ToLower(e.Type),
			path:     e.Path,
			props:    e.Props,
			parent:   parent,
			siblings: siblings,
			index:    len(siblings.list),
			lang:     e.Props.Get("lang"),
			svg:      parent != nil && (parent.svg || parent.typ == "svg"),
		}
		if s, ok := className.(string); ok {
			node.classes = treeFields(s)
		}
		if isNullish(node.lang) {
			node.lang = lang
		}
		if siblings.types == nil {
			siblings.types = map[string]int{}
		}
		node.typeIndex = siblings.types[node.typ]
		siblings.types[node.typ]++
		siblings.list = append(siblings.list, node)
		buildCSSElements(e.Props.Get("children"), node, &node.children, node.lang, depth+1)
	}
}

type containerUnits struct {
	sizes    map[int]containerSize
	viewport viewport
}

// rebuildContext is what the styles of the rebuilt tree depend on.
type rebuildContext struct {
	env *renderEnv
	// parseCSS is for `content` with `var()`, see generateContent.
	parseCSS func(css string) string
	invalid  map[*cssDeclaration]bool
	initial  *initialValues
	// units is for container units, see resolveContainerUnits.
	units *containerUnits
	// contents are the parsed values of resolved `content`.
	contents map[string][]any
	// declarations are merged, and styles are left.
	declarations, styles int
}

// rebuild rebuilds the children with the styles of the stylesheets, and the
// ::before and ::after pseudo-elements.
func (c *rebuildContext) rebuild(children any, nodes []*cssElement) []any {
	index := 0
	normalized := normalizeChildren(children)
	result := make([]any, 0, len(normalized))
	for _, child := range normalized {
		e, ok := child.(*Element)
		if !ok || e == nil {
			result = append(result, child)
			continue
		}
		c.env.tick()
		node := nodes[index]
		index++
		clone := *e
		props := e.Props.Clone()
		clone.Props = props
		if style := c.cascade(node, "", node.matched); style != nil {
			props.Set("style", style)
		}
		if len(node.placeholder) > 0 {
			var placeholder any
			if style := c.cascade(node, "placeholder", node.placeholder); style != nil {
				placeholder = style
			}
			props.Set(placeholderProp, placeholder)
		}
		if node.container != nil {
			props.Set(containerProp, node.container.index)
		}
		var content []any
		hasContent := false
		if children := props.Get("children"); children != nil {
			content = c.rebuild(children, node.children.list)
			hasContent = true
		}
		if node.hasPseudos {
			before := c.generateContent(node, "before", node.before)
			after := c.generateContent(node, "after", node.after)
			if before != nil || after != nil {
				all := make([]any, 0, len(content)+2)
				if before != nil {
					all = append(all, before)
				}
				for _, item := range content {
					if item != any("") {
						all = append(all, item)
					}
				}
				if after != nil {
					all = append(all, after)
				}
				content, hasContent = all, true
			}
		}
		if hasContent {
			props.Set("children", content)
		}
		result = append(result, &clone)
	}
	return result
}

// Elements without ::before and ::after, e.g. replaced elements.
var noGeneratedContent = treeSet("img", "svg", "canvas", "video", "audio",
	"iframe", "object", "embed", "input", "textarea", "select", "br", "wbr")

var cssQuotes = map[string]string{
	"open-quote":     "\u201c",
	"close-quote":    "\u201d",
	"no-open-quote":  "",
	"no-close-quote": "",
}

var stylesheetVarRegexp = regexp.MustCompile(`(?i)var\(`)

// generateContent returns the ::before or ::after pseudo-element of an element,
// unless its `content` is `none` or `normal`. It's a child that selectors don't
// match. Counters in its content are resolved in layout, at its position in the
// tree.
func (c *rebuildContext) generateContent(node *cssElement, pseudo string, matched []matchedRule) *Element {
	style := c.cascade(node, pseudo, matched)
	content := style.Get("content")
	if s, ok := content.(string); ok && stylesheetVarRegexp.MatchString(s) {
		content = c.resolveContent(s, node, style)
	}
	parts, ok := content.([]any)
	if !ok || parts == nil {
		return nil
	}
	style.Delete("content")
	path := node.path + "::" + pseudo
	children := make([]any, 0, len(parts))
	for _, raw := range parts {
		if s, ok := raw.(string); ok {
			c.env.charge(len(s), path)
			children = append(children, s)
			continue
		}
		part := cssJSONList(raw)
		var child any = ""
		switch arg := cssJSONString(cssJSONAt(part, 1)); cssJSONAt(part, 0) {
		case "attr":
			if value, ok := getCSSAttribute(node, strings.ToLower(arg)); ok {
				child = value
			} else {
				child = cssJSONString(cssJSONAt(part, 2))
			}
		case "quote":
			child = cssQuotes[arg]
		case "url":
			img := newElement("img", obj("src", arg, "__naturalSize", true))
			img.Path = path
			child = img
		case "counter":
			var separator any = jsNull
			if s, ok := cssJSONAt(part, 2).(string); ok {
				separator = s
			}
			counter := newElement("::counter", obj(
				"name", arg,
				"separator", separator,
				"counterStyle", cssJSONString(cssJSONAt(part, 3)),
			))
			counter.Path = path
			child = counter
		}
		s, _ := child.(string)
		c.env.charge(len(s), path)
		children = append(children, child)
	}
	e := newElement("::"+pseudo, obj("style", style, "children", children))
	e.Path = path
	return e
}

// resolveContent parses `content` with `var()`, after resolving it with the
// custom properties of the pseudo-element and the ones it inherits. Registered
// properties that aren't inherited have their initial values on elements that
// declare them, see initialValuesFor, so the nearest one is used.
func (c *rebuildContext) resolveContent(value string, node *cssElement, style *Obj) any {
	variables := &Obj{}
	add := func(source *Obj) {
		if source == nil {
			return
		}
		for _, entry := range source.entries {
			if strings.HasPrefix(entry.key, "--") && !variables.Has(entry.key) {
				variables.Set(entry.key, str(entry.val))
			}
		}
	}
	add(style)
	for ancestor := node; ancestor != nil; ancestor = ancestor.parent {
		c.env.tick()
		add(ancestor.style)
	}
	resolved, ok := resolveVariables(value, variables).(string)
	if !ok || stylesheetVarRegexp.MatchString(resolved) {
		return nil
	}
	cached, ok := c.contents[resolved]
	if !ok {
		// Parsed like a declaration of a stylesheet. `none` and `normal` are
		// keywords, without content.
		_ = tryCatch(func() {
			rules := parseCSSJSON(c.parseCSS("a{content:" + resolved + "}"))
			rule, _ := cssJSONAt(rules, 0).(map[string]any)
			declaration := cssJSONList(cssJSONAt(cssJSONList(rule["b"]), 0))
			cached = cssJSONList(cssJSONAt(declaration, 1))
		})
		c.contents[resolved] = cached
	}
	if cached == nil {
		return nil
	}
	return cached
}

// stylesheetPropertyName converts a property name to the camel case of inline styles.
func stylesheetPropertyName(name string) string {
	if strings.HasPrefix(name, "--") {
		return name
	}
	// `-webkit-line-clamp` is `WebkitLineClamp`, but `-ms-` is `ms`.
	vendor := strings.HasPrefix(name, "-") && !strings.HasPrefix(name, "-ms-")
	name = strings.TrimPrefix(name, "-")
	if vendor && name != "" {
		name = strings.ToUpper(name[:1]) + name[1:]
	}
	if !strings.Contains(name, "-") {
		return name
	}
	camel := make([]byte, 0, len(name))
	for i := 0; i < len(name); i++ {
		if name[i] == '-' && i+1 < len(name) && name[i+1] >= 'a' && name[i+1] <= 'z' {
			i++
			camel = append(camel, name[i]-'a'+'A')
		} else {
			camel = append(camel, name[i])
		}
	}
	return string(camel)
}

type conditionKey struct {
	condition *containerCondition
	container int
}

type matchKey struct {
	selector *cssSelector
	index    int
	// some is for matchesSome.
	some         bool
	node, anchor *cssElement
}

type hasKey struct {
	simple *cssSimple
	node   *cssElement
}

// cssMatcher matches selectors. The time of naive matching can be exponential,
// for nested rules with several `&`, or combinators that backtrack, so results
// are remembered once an element took long.
type cssMatcher struct {
	env        *renderEnv
	sizes      map[int]containerSize
	conditions map[conditionKey]bool
	steps      int
	// elementSteps are the steps for the current element.
	elementSteps int
	memo         map[matchKey]bool
	// has are the results of `:has()`, which looks at many elements.
	has     map[hasKey]bool
	matched int
}

func (m *cssMatcher) step() {
	m.steps++
	m.elementSteps++
	if m.steps > cssMaxMatchSteps {
		cssTooComplex()
	}
	if m.memo == nil && m.elementSteps > cssMemoThreshold {
		m.memo = map[matchKey]bool{}
	}
	m.env.tick()
}

// matchRules returns the rules that match an element, or its pseudo-element. The
// containers of its ancestors are known, and its own one for its
// pseudo-elements.
func (m *cssMatcher) matchRules(node *cssElement, rules []*cssRule, pseudo string) []matchedRule {
	start := node.parent
	if pseudo != "" {
		start = node
	}
	m.elementSteps = 0
	var matched []matchedRule
rules:
	for _, rule := range rules {
		m.env.tick()
		for _, condition := range rule.containers {
			if !m.matchesContainer(condition, start) {
				continue rules
			}
		}
		specificity := -1
		for _, selector := range rule.selectors {
			if selector.pseudo == pseudo && selector.specificity > specificity && m.matches(selector, node, nil) {
				specificity = selector.specificity
			}
		}
		if specificity >= 0 {
			matched = append(matched, matchedRule{rule, specificity})
			if m.matched++; m.matched > cssMaxMatches {
				cssTooComplex()
			}
		}
	}
	return matched
}

var (
	stylesheetWideKeywordRegexp = regexp.MustCompile(`(?i)^(?:inherit|initial|unset|revert|revert-layer)$`)
	stylesheetVarOrEnvRegexp    = regexp.MustCompile(`(?i)var\(|env\(`)
)

// findInvalidDeclarations returns the declarations of matching rules with invalid
// or unsupported values, which are dropped like in browsers, so that earlier
// declarations apply instead, and their errors are reported once each, in source
// order. Like in browsers, values with `var()` or `env()` are valid until
// they're computed.
func findInvalidDeclarations(env *renderEnv, nodes []*cssElement, validation styleValidation) map[*cssDeclaration]bool {
	type group struct {
		name, value  string
		declarations []*cssDeclaration
	}
	var groups []*group
	byKey := map[string]*group{}
	seen := map[*cssRule]bool{}
	for _, node := range nodes {
		for _, matched := range [...][]matchedRule{node.matched, node.before, node.after, node.placeholder} {
			for _, m := range matched {
				env.tick()
				if seen[m.rule] {
					continue
				}
				seen[m.rule] = true
				for _, d := range m.rule.declarations {
					value, ok := d.value.(string)
					if !ok || strings.HasPrefix(d.name, "--") || stylesheetWideKeywordRegexp.MatchString(value) || stylesheetVarOrEnvRegexp.MatchString(value) {
						continue
					}
					key := d.name + ":" + value
					g := byKey[key]
					if g == nil {
						g = &group{name: d.name, value: value}
						byKey[key] = g
						groups = append(groups, g)
					}
					g.declarations = append(g.declarations, d)
				}
			}
		}
	}
	invalid := map[*cssDeclaration]bool{}
	for _, g := range groups {
		env.tick()
		// Container units are resolved in the cascade, so they're checked as
		// lengths.
		checked := g.value
		if containerUnitRegexp.MatchString(checked) {
			checked = replaceContainerUnits(checked, func(float64, string) string { return "0px" })
		}
		err := validation.getError(stylesheetPropertyName(g.name), checked)
		if err == nil {
			continue
		}
		if checked != g.value {
			err = &jsError{strings.ReplaceAll(err.Error(), checked, g.value)}
		}
		for _, d := range g.declarations {
			invalid[d] = true
		}
		if validation.onError != nil {
			validation.onError(err)
		}
	}
	return invalid
}

type cascadeMatch struct {
	declaration *cssDeclaration
	matchedRule
}

// cascade returns the style of an element, or of its pseudo-element, with the
// matching declarations, in cascade order: normal declarations by layer,
// specificity and order, then the inline style, then important declarations,
// where earlier layers win. Then the `initial` values of registered properties
// it needs, see initialValuesFor. It returns nil if there's nothing to apply.
func (c *rebuildContext) cascade(node *cssElement, pseudo string, matched []matchedRule) *Obj {
	var normal, important []cascadeMatch
	for _, m := range matched {
		for _, d := range m.rule.declarations {
			// `content` only applies to pseudo-elements.
			if pseudo == "" && d.name == "content" || c.invalid[d] {
				continue
			}
			if c.declarations++; c.declarations > cssMaxDeclarations {
				cssTooComplex()
			}
			c.env.tick()
			if d.important {
				important = append(important, cascadeMatch{d, m})
			} else {
				normal = append(normal, cascadeMatch{d, m})
			}
		}
	}
	inline, _ := node.props.Get("style").(*Obj)
	start := node.parent
	if pseudo != "" {
		start = node
	}
	values := initialValuesFor(start, c.initial)
	if len(normal) == 0 && len(important) == 0 && len(values) == 0 {
		if pseudo == "" {
			c.setStyle(node, inline)
		}
		return nil
	}

	// Sorting is stable, so declarations of a rule stay in order.
	compareRules := func(a, b cascadeMatch) int {
		if d := a.specificity - b.specificity; d != 0 {
			return d
		}
		return a.rule.order - b.rule.order
	}
	slices.SortStableFunc(normal, func(a, b cascadeMatch) int {
		if d := a.rule.rank - b.rule.rank; d != 0 {
			return d
		}
		return compareRules(a, b)
	})
	slices.SortStableFunc(important, func(a, b cascadeMatch) int {
		if d := b.rule.rank - a.rule.rank; d != 0 {
			return d
		}
		return compareRules(a, b)
	})

	entries := make([]objEntry, 0, len(normal)+len(important)+inline.Len())
	for _, m := range normal {
		entries = append(entries, objEntry{stylesheetPropertyName(m.declaration.name), m.declaration.value})
	}
	if pseudo == "" && inline != nil {
		entries = append(entries, inline.entries...)
	}
	for _, m := range important {
		entries = append(entries, objEntry{stylesheetPropertyName(m.declaration.name), m.declaration.value})
	}
	style := cascadeEntries(entries)
	if c.styles += style.Len() + len(values); c.styles > cssMaxStyles {
		cssTooComplex()
	}
	if pseudo == "" {
		c.setStyle(node, style)
	}
	for _, v := range values {
		if !style.Has(v.name) {
			style.Set(v.name, v.value)
		}
	}
	if c.units != nil {
		resolveContainerUnits(style, start, c.units)
	}
	return style
}

func (c *rebuildContext) setStyle(node *cssElement, style *Obj) {
	node.style = style
	// Only initialValuesFor needs them.
	if c.initial != nil {
		node.custom = getCustomProperties(style)
	}
}

// cascadeEntries makes an object of properties where later ones override earlier
// ones in order, including shorthands and their longhands, so overridden ones are
// moved to the end.
func cascadeEntries(entries []objEntry) *Obj {
	seen := make(map[string]bool, len(entries))
	kept := make([]objEntry, 0, len(entries)+4)
	for i := len(entries) - 1; i >= 0; i-- {
		if !seen[entries[i].key] {
			seen[entries[i].key] = true
			kept = append(kept, entries[i])
		}
	}
	slices.Reverse(kept)
	return &Obj{entries: kept}
}

// containerUnitRegexp is a quick check for container units, see
// replaceContainerUnits.
var containerUnitRegexp = regexp.MustCompile(`(?i)\d(?:cqw|cqh|cqi|cqb|cqmin|cqmax)\b`)

var containerUnitNames = treeSet("cqw", "cqh", "cqi", "cqb", "cqmin", "cqmax")

// replaceContainerUnits replaces the container units in a value, e.g. `1.5cqw`,
// with the result of replace. Like a CSS tokenizer, it skips strings and
// identifiers, and it reads each character once.
func replaceContainerUnits(value string, replace func(amount float64, unit string) string) string {
	at := func(i int) byte {
		if i < len(value) {
			return value[i]
		}
		return 0
	}
	isDigit := func(c byte) bool { return c >= '0' && c <= '9' }
	isNameStart := func(c byte) bool {
		return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '_' || c >= 0x80
	}
	isName := func(c byte) bool { return isNameStart(c) || isDigit(c) || c == '-' }

	var result strings.Builder
	for i := 0; i < len(value); {
		c := value[i]
		end := i + 1
		if c == '"' || c == '\'' {
			for end < len(value) && value[end] != c {
				if value[end] == '\\' {
					end++
				}
				end++
			}
			end = min(end+1, len(value))
		} else if isNameStart(c) || c == '-' && (isNameStart(at(i+1)) || at(i+1) == '-') {
			for isName(at(end)) {
				end++
			}
		} else {
			// A number, with a sign, a fraction and an exponent, then its unit.
			j := i
			if c == '+' || c == '-' {
				j++
			}
			if isDigit(at(j)) || at(j) == '.' && isDigit(at(j+1)) {
				for isDigit(at(j)) {
					j++
				}
				if at(j) == '.' && isDigit(at(j+1)) {
					j++
					for isDigit(at(j)) {
						j++
					}
				}
				sign := 0
				if at(j+1) == '+' || at(j+1) == '-' {
					sign = 1
				}
				if (at(j) == 'e' || at(j) == 'E') && isDigit(at(j+1+sign)) {
					j += 1 + sign
					for isDigit(at(j)) {
						j++
					}
				}
				end = j
				for isName(at(end)) {
					end++
				}
				unit := strings.ToLower(value[j:end])
				if containerUnitNames[unit] {
					result.WriteString(replace(parseFloat(value[i:j]), unit))
					i = end
					continue
				}
			}
		}
		result.WriteString(value[i:end])
		i = end
	}
	return result.String()
}

// resolveContainerUnits resolves container units to px, with the size of the
// nearest query container that start is in or is, whose type allows the axis.
// Without one, or before the layout, they're of the viewport, like in browsers.
// Custom properties are resolved where they're used, so they're kept.
func resolveContainerUnits(style *Obj, start *cssElement, units *containerUnits) {
	size := func(block bool) float64 {
		for node := start; node != nil; node = node.parent {
			container := node.container
			if container == nil || block && container.typ != "size" {
				continue
			}
			if s, ok := units.sizes[container.index]; ok {
				if block {
					return s.height
				}
				return s.width
			}
			break
		}
		length := units.viewport.width
		if block {
			length = units.viewport.height
		}
		if length == nil {
			return 0
		}
		return *length
	}
	var inline, block float64
	known := false
	for i := range style.entries {
		entry := &style.entries[i]
		value, ok := entry.val.(string)
		if !ok || strings.HasPrefix(entry.key, "--") || !containerUnitRegexp.MatchString(value) {
			continue
		}
		if !known {
			inline, block, known = size(false), size(true), true
		}
		entry.val = replaceContainerUnits(value, func(amount float64, unit string) string {
			base := inline
			switch unit {
			case "cqh", "cqb":
				base = block
			case "cqmin":
				base = math.Min(inline, block)
			case "cqmax":
				base = math.Max(inline, block)
			}
			return numStr(amount*base/100) + "px"
		})
	}
}

func getCustomProperties(style *Obj) map[string]bool {
	if style == nil {
		return nil
	}
	var names map[string]bool
	for _, entry := range style.entries {
		if strings.HasPrefix(entry.key, "--") {
			if names == nil {
				names = map[string]bool{}
			}
			names[entry.key] = true
		}
	}
	return names
}

// initialValuesFor returns the initial values of registered custom properties
// that an element needs, the child of parent. Custom properties are inherited in
// the layout, so the root needs all of them. Other elements only need the ones
// that aren't inherited, if their parent declares another value, like in
// browsers.
func initialValuesFor(parent *cssElement, initial *initialValues) []cssInitialValue {
	if initial == nil {
		return nil
	}
	if parent == nil {
		return initial.all
	}
	if parent.custom == nil {
		return nil
	}
	var values []cssInitialValue
	for _, v := range initial.notInherited {
		if parent.custom[v.name] {
			values = append(values, v)
		}
	}
	return values
}

// matches matches selectors from right to left.
func (m *cssMatcher) matches(selector *cssSelector, node, anchor *cssElement) bool {
	return m.matchesFrom(selector, len(selector.compounds)-1, node, anchor)
}

func (m *cssMatcher) matchesAny(selectors []*cssSelector, node *cssElement) bool {
	for _, selector := range selectors {
		if m.matches(selector, node, nil) {
			return true
		}
	}
	return false
}

// remember stores a result of matching.
func (m *cssMatcher) remember(key matchKey, result bool) {
	if len(m.memo) >= cssMemoMaxSize {
		clear(m.memo)
	}
	m.memo[key] = result
}

func (m *cssMatcher) matchesFrom(selector *cssSelector, index int, node, anchor *cssElement) bool {
	m.step()
	key := matchKey{selector, index, false, node, anchor}
	if m.memo != nil {
		if result, ok := m.memo[key]; ok {
			return result
		}
	}
	result := m.matchesCompound(selector.compounds[index], node, anchor) &&
		(index == 0 || m.matchesCombinator(selector, index, node, anchor))
	if m.memo != nil {
		m.remember(key, result)
	}
	return result
}

func (m *cssMatcher) matchesCombinator(selector *cssSelector, index int, node, anchor *cssElement) bool {
	switch selector.combinators[index-1] {
	case '>':
		return node.parent != nil && m.matchesFrom(selector, index-1, node.parent, anchor)
	case '+':
		return node.index > 0 && m.matchesFrom(selector, index-1, node.siblings.list[node.index-1], anchor)
	case ' ':
		return m.matchesSome(selector, index-1, node, anchor, func(node *cssElement) *cssElement { return node.parent })
	case '~':
		return m.matchesSome(selector, index-1, node, anchor, func(node *cssElement) *cssElement {
			if node.index == 0 {
				return nil
			}
			return node.siblings.list[node.index-1]
		})
	}
	return false
}

// matchesSome matches one of the elements that next leads to from node.
func (m *cssMatcher) matchesSome(selector *cssSelector, index int, node, anchor *cssElement, next func(node *cssElement) *cssElement) bool {
	result := false
	first := next(node)
	last := first
	for ; last != nil && !result; last = next(last) {
		if m.memo != nil {
			// Whether one from there on matches.
			if known, ok := m.memo[matchKey{selector, index, true, last, anchor}]; ok {
				result = known
				break
			}
		}
		result = m.matchesFrom(selector, index, last, anchor)
	}
	if m.memo != nil {
		for other := first; other != last; other = next(other) {
			m.remember(matchKey{selector, index, true, other, anchor}, result)
		}
	}
	return result
}

func (m *cssMatcher) matchesCompound(compound cssCompound, node, anchor *cssElement) bool {
	for _, simple := range compound {
		switch simple.kind {
		case "t":
			if node.typ != simple.name {
				return false
			}
		case "#":
			if id := node.props.Get("id"); isNullish(id) || str(id) != simple.name {
				return false
			}
		case ".":
			if !slices.Contains(node.classes, simple.name) {
				return false
			}
		case "[":
			if !matchesAttribute(node, simple) {
				return false
			}
		case "&":
			if !simple.hasList {
				if node.parent != nil {
					return false
				}
				break
			}
			// It doesn't represent pseudo-elements of the parent rule.
			if !slices.ContainsFunc(simple.list, func(selector *cssSelector) bool {
				return selector.pseudo == "" && m.matches(selector, node, nil)
			}) {
				return false
			}
		case "@":
			if node != anchor {
				return false
			}
		case ":":
			if !m.matchesPseudoClass(simple, node) {
				return false
			}
		}
	}
	return true
}

// getCSSAttribute returns the value of an attribute from the props of an
// element. name is in lower case.
func getCSSAttribute(node *cssElement, name string) (string, bool) {
	props := node.props
	var value any
	switch name {
	case "class":
		if value = props.Get("className"); isNullish(value) {
			value = props.Get("class")
		}
	case "for":
		if value = props.Get("htmlFor"); isNullish(value) {
			value = props.Get("for")
		}
	default:
		if props == nil {
			return "", false
		}
		for _, entry := range props.entries {
			if entry.key != "children" && len(entry.key) == len(name) && strings.ToLower(entry.key) == name {
				value = entry.val
				break
			}
		}
	}
	switch v := value.(type) {
	case nil, nullType:
		return "", false
	case bool:
		return "", v
	case string:
		return v, true
	case float64, int:
		return str(v), true
	}
	return "", name == "style"
}

func matchesAttribute(node *cssElement, simple *cssSimple) bool {
	actual, ok := getCSSAttribute(node, simple.name)
	if !ok {
		return false
	}
	expected := simple.value
	if simple.flag == "i" {
		actual = strings.ToLower(actual)
		expected = strings.ToLower(expected)
	}
	switch simple.operator {
	case "":
		return true
	case "=":
		return actual == expected
	case "~=":
		return expected != "" && !strings.ContainsAny(expected, jsSpaces) && slices.Contains(treeFields(actual), expected)
	case "|=":
		return hasLangPrefix(actual, expected)
	case "^=":
		return expected != "" && strings.HasPrefix(actual, expected)
	case "$=":
		return expected != "" && strings.HasSuffix(actual, expected)
	case "*=":
		return expected != "" && strings.Contains(actual, expected)
	}
	return false
}

// hasLangPrefix is whether value is prefix, or starts with it and a `-`.
func hasLangPrefix(value, prefix string) bool {
	rest, ok := strings.CutPrefix(value, prefix)
	return ok && (rest == "" || rest[0] == '-')
}

// positionOf is the position of an element among its siblings that match one of
// the selectors.
func (m *cssMatcher) positionOf(node *cssElement, fromEnd bool, of []*cssSelector) int {
	siblings := node.siblings.list
	if fromEnd {
		siblings = siblings[node.index:]
	} else {
		siblings = siblings[:node.index+1]
	}
	count := 0
	for _, sibling := range siblings {
		m.step()
		if m.matchesAny(of, sibling) {
			count++
		}
	}
	return count
}

func matchesNth(a, b, index float64) bool {
	if a == 0 {
		return index == b
	}
	n := (index - b) / a
	return n >= 0 && n == math.Trunc(n) && isFinite(n)
}

func (m *cssMatcher) matchesPseudoClass(simple *cssSimple, node *cssElement) bool {
	typeCount := func() int { return node.siblings.types[node.typ] }
	switch name := simple.name; name {
	case "root", "scope":
		return node.parent == nil
	case "empty":
		return len(node.children.list) == 0 && !node.text
	case "first-child":
		return node.index == 0
	case "last-child":
		return node.index == len(node.siblings.list)-1
	case "only-child":
		return len(node.siblings.list) == 1
	case "first-of-type":
		return node.typeIndex == 0
	case "last-of-type":
		return node.typeIndex == typeCount()-1
	case "only-of-type":
		return typeCount() == 1
	case "nth-child", "nth-last-child":
		fromEnd := name == "nth-last-child"
		position := node.index + 1
		if simple.hasList {
			if !m.matchesAny(simple.list, node) {
				return false
			}
			position = m.positionOf(node, fromEnd, simple.list)
		} else if fromEnd {
			position = len(node.siblings.list) - node.index
		}
		return matchesNth(simple.a, simple.b, float64(position))
	case "nth-of-type":
		return matchesNth(simple.a, simple.b, float64(node.typeIndex+1))
	case "nth-last-of-type":
		return matchesNth(simple.a, simple.b, float64(typeCount()-node.typeIndex))
	case "not":
		return !m.matchesAny(simple.list, node)
	case "is", "where":
		return m.matchesAny(simple.list, node)
	case "has":
		key := hasKey{simple, node}
		result, ok := m.has[key]
		if !ok {
			result = slices.ContainsFunc(simple.list, func(selector *cssSelector) bool { return m.matchesHas(selector, node) })
			m.has[key] = result
		}
		return result
	case "link", "any-link", "-webkit-any-link":
		return (node.typ == "a" || node.typ == "area") && !isNullish(node.props.Get("href"))
	case "lang":
		return slices.ContainsFunc(simple.langs, func(r string) bool { return matchesLang(node.lang, r) })
	case "defined":
		return true
	case "checked", "default", "disabled", "enabled", "required", "optional", "read-write", "read-only", "placeholder-shown":
		return matchesFormState(name, node)
	}
	return false
}

// The elements that can be disabled.
var disableableElements = treeSet("button", "input", "select", "textarea", "optgroup", "option", "fieldset")

// The types of inputs that have text, which can be edited and required.
var cssTextInputTypes = treeSet("text", "search", "url", "tel", "email",
	"password", "number", "date", "month", "week", "time", "datetime-local")

// treeIsSet is whether a boolean attribute is set, e.g. `disabled=""` or
// `disabled`.
func treeIsSet(value any) bool { return !isNullish(value) && value != any(false) }

func cssHasFlag(node *cssElement, names ...string) bool {
	return slices.ContainsFunc(names, func(name string) bool { return treeIsSet(node.props.Get(name)) })
}

// isDisabledElement is whether an element is disabled: by its attribute, or as an
// option of a disabled group, or in a disabled fieldset but not in its first
// legend.
func isDisabledElement(node *cssElement) bool {
	if !disableableElements[node.typ] {
		return false
	}
	if cssHasFlag(node, "disabled") {
		return true
	}
	if node.typ == "option" && node.parent != nil && node.parent.typ == "optgroup" {
		return cssHasFlag(node.parent, "disabled")
	}
	child := node
	for parent := node.parent; parent != nil; parent = parent.parent {
		if parent.typ == "fieldset" && cssHasFlag(parent, "disabled") {
			// The first legend.
			if child.typ != "legend" || child.typeIndex != 0 {
				return true
			}
		}
		child = parent
	}
	return false
}

// matchesFormState matches the pseudo-classes of the state of form controls,
// which only depends on their attributes since they aren't interactive.
func matchesFormState(name string, node *cssElement) bool {
	typ := "text"
	if t := node.props.Get("type"); !isNullish(t) {
		typ = strings.ToLower(str(t))
	}
	isInput := node.typ == "input"
	isText := node.typ == "textarea" || isInput && cssTextInputTypes[typ]
	switch name {
	case "checked", "default":
		isToggle := isInput && (typ == "checkbox" || typ == "radio")
		return isToggle && cssHasFlag(node, "checked", "defaultChecked") || node.typ == "option" && cssHasFlag(node, "selected")
	case "disabled":
		return isDisabledElement(node)
	case "enabled":
		return disableableElements[node.typ] && !isDisabledElement(node)
	case "required", "optional":
		canRequire := node.typ == "select" || node.typ == "textarea" || isInput && typ != "hidden" && typ != "button"
		return canRequire && cssHasFlag(node, "required") == (name == "required")
	case "read-write", "read-only":
		editable := isText && !cssHasFlag(node, "readOnly", "readonly") && !isDisabledElement(node)
		for _, prop := range [...]string{"contentEditable", "contenteditable"} {
			switch node.props.Get(prop) {
			case true, "", "true":
				editable = true
			}
		}
		return editable == (name == "read-write")
	case "placeholder-shown":
		if !isText {
			return false
		}
		placeholder := node.props.Get("placeholder")
		value := node.props.Get("value")
		if isNullish(value) {
			value = node.props.Get("defaultValue")
		}
		return !isNullish(placeholder) && str(placeholder) != "" && (isNullish(value) || str(value) == "")
	}
	return false
}

// matchesHas matches a relative selector of `:has()`, anchored at the element.
func (m *cssMatcher) matchesHas(selector *cssSelector, node *cssElement) bool {
	var visit func(candidate *cssElement) bool
	visit = func(candidate *cssElement) bool {
		return m.matches(selector, candidate, node) || slices.ContainsFunc(candidate.children.list, visit)
	}
	candidates := node.children.list
	if len(selector.combinators) > 0 {
		if c := selector.combinators[0]; c != ' ' && c != '>' {
			candidates = node.siblings.list[node.index+1:]
		}
	}
	return slices.ContainsFunc(candidates, visit)
}

func matchesLang(lang any, r string) bool {
	if isNullish(lang) {
		return false
	}
	return r == "*" || hasLangPrefix(strings.ToLower(str(lang)), strings.ToLower(r))
}

// cssSplitTopLevel splits text at a separator outside of parentheses.
func cssSplitTopLevel(text string, separator byte) []string {
	var parts []string
	depth, start := 0, 0
	for i := 0; i < len(text); i++ {
		switch c := text[i]; {
		case c == '(':
			depth++
		case c == ')':
			depth--
		case c == separator && depth == 0:
			parts = append(parts, text[start:i])
			start = i + 1
		}
	}
	return append(parts, text[start:])
}

// splitCondition splits a condition into the parenthesized groups or functions
// and the keywords between them. ok is false if it's invalid.
func splitCondition(text string) (groups, keywords []string, ok bool) {
	for i := 0; i < len(text); {
		if rest := strings.TrimLeft(text[i:], jsSpaces); len(rest) != len(text)-i {
			i = len(text) - len(rest)
			continue
		}
		end := i
		for end < len(text) && (treeIsLetter(text[end]) || text[end] == '-') {
			end++
		}
		if end < len(text) && text[end] == '(' {
			// A group, or a function like `selector()`.
			depth := 0
			for ; end < len(text); end++ {
				if text[end] == '(' {
					depth++
				} else if text[end] == ')' {
					if depth--; depth == 0 {
						break
					}
				}
			}
			if depth != 0 {
				return nil, nil, false
			}
			groups = append(groups, text[i:end+1])
			i = end + 1
		} else if end > i {
			keywords = append(keywords, strings.ToLower(text[i:end]))
			i = end
		} else {
			return nil, nil, false
		}
	}
	return groups, keywords, true
}

func treeIsLetter(c byte) bool { return c|0x20 >= 'a' && c|0x20 <= 'z' }

// matchesCondition evaluates a condition of @media or @supports, with `not`,
// `and` and `or`, where group evaluates groups in parentheses.
func matchesCondition(text string, depth int, group func(inner string, depth int) bool) bool {
	if depth > cssMaxNesting {
		cssTooNested()
	}
	groups, keywords, ok := splitCondition(jsTrim(text))
	if !ok || len(groups) == 0 {
		return false
	}
	value := func(g string) bool {
		if g[0] == '(' {
			g = jsTrim(g[1 : len(g)-1])
		}
		return group(g, depth+1)
	}
	if len(keywords) == 1 && keywords[0] == "not" && len(groups) == 1 {
		return !value(groups[0])
	}
	if len(keywords) != len(groups)-1 {
		return false
	}
	is := func(expected string) bool {
		return !slices.ContainsFunc(keywords, func(keyword string) bool { return keyword != expected })
	}
	if is("and") {
		return !slices.ContainsFunc(groups, func(g string) bool { return !value(g) })
	}
	return is("or") && slices.ContainsFunc(groups, value)
}

var mediaQueryRegexp = regexp.MustCompile(`^(?:(not|only)[` + treeSpaceClass + `]+)?([a-z-]+)(?:[` + treeSpaceClass + `]+and[` + treeSpaceClass + `]+((?s:.*)))?$`)

// matchesMedia evaluates a media query list, e.g. `screen and (width >= 600px)`.
func matchesMedia(text string, vp viewport) bool {
	if jsTrim(text) == "" {
		return true
	}
	features := func(name string) any { return mediaFeature(name, vp) }
	group := func(inner string, depth int) bool { return matchesMediaGroup(inner, features, depth) }
	for _, query := range cssSplitTopLevel(strings.ToLower(text), ',') {
		query = jsTrim(query)
		typed := mediaQueryRegexp.FindStringSubmatchIndex(query)
		result := false
		if typed != nil && !isMediaKeyword(query[typed[4]:typed[5]]) {
			mediaType := query[typed[4]:typed[5]]
			result = (mediaType == "all" || mediaType == "screen") &&
				(typed[6] < 0 || matchesCondition(query[typed[6]:typed[7]], 0, group))
			if typed[2] >= 0 && query[typed[2]:typed[3]] == "not" {
				result = !result
			}
		} else {
			result = matchesCondition(query, 0, group)
		}
		if result {
			return true
		}
	}
	return false
}

func isMediaKeyword(s string) bool { return s == "not" || s == "only" || s == "and" || s == "or" }

// mediaFeatures are the values of the features of media or container queries: a
// string, a float64 or nil.
type mediaFeatures func(name string) any

var startsWithNot = regexp.MustCompile(`(?i)^not\b`)

func matchesMediaGroup(inner string, features mediaFeatures, depth int) bool {
	if strings.HasPrefix(inner, "(") || startsWithNot.MatchString(inner) {
		return matchesCondition(inner, depth, func(g string, depth int) bool { return matchesMediaGroup(g, features, depth) })
	}
	return matchesMediaFeature(inner, features)
}

var (
	containerNameRegexp = regexp.MustCompile(`(?i)^-?[a-z_][a-z0-9_-]*`)
	blockFeatureRegexp  = regexp.MustCompile(`\b(?:height|block-size|aspect-ratio|orientation)\b`)
)

// parseContainerPrelude parses the name and condition of a @container rule. The
// name is optional, and so is the condition if there's a name.
func parseContainerPrelude(prelude string) *containerCondition {
	text := jsTrim(prelude)
	c := &containerCondition{}
	name := containerNameRegexp.FindString(text)
	rest := text[len(name):]
	if name != "" && !strings.HasPrefix(rest, "(") {
		switch strings.ToLower(name) {
		case "not", "and", "or", "none":
		default:
			c.name = name
			text = strings.TrimLeft(rest, jsSpaces)
		}
	}
	c.query = strings.ToLower(text)
	c.block = blockFeatureRegexp.MatchString(c.query)
	return c
}

// getQueryContainer returns the query container of an element, if it's one: its
// `container-type`, and its `container-name` for named queries.
func getQueryContainer(env *renderEnv, node *cssElement, index int) *queryContainer {
	style := (&rebuildContext{env: env}).cascade(node, "", node.matched)
	if style == nil {
		return nil
	}
	var typ, names string
	// The shorthand and longhands override each other in cascade order.
	for _, entry := range style.entries {
		switch entry.key {
		case "container":
			parts := strings.SplitN(str(entry.val), "/", 3)
			names, typ = parts[0], "normal"
			if len(parts) > 1 {
				typ = parts[1]
			}
		case "containerType":
			typ = str(entry.val)
		case "containerName":
			names = str(entry.val)
		}
	}
	typ = strings.ToLower(jsTrim(typ))
	if typ != "inline-size" && typ != "size" {
		return nil
	}
	c := &queryContainer{index: index, typ: typ}
	for _, name := range treeFields(names) {
		if name != "none" {
			c.names = append(c.names, name)
		}
	}
	return c
}

// matchesContainer evaluates a container condition with the nearest container
// from start that has its name and the size it queries. Heights and ratios are
// only known for `size` containers.
func (m *cssMatcher) matchesContainer(condition *containerCondition, start *cssElement) bool {
	for node := start; node != nil; node = node.parent {
		container := node.container
		if container == nil ||
			condition.name != "" && !slices.Contains(container.names, condition.name) ||
			condition.block && container.typ != "size" {
			continue
		}
		size, ok := m.sizes[container.index]
		if !ok {
			return false
		}
		if condition.query == "" {
			return true
		}
		key := conditionKey{condition, container.index}
		result, ok := m.conditions[key]
		if !ok {
			features := func(name string) any { return containerFeature(name, size) }
			result = matchesCondition(condition.query, 0, func(inner string, depth int) bool {
				return matchesMediaGroup(inner, features, depth)
			})
			m.conditions[key] = result
		}
		return result
	}
	return false
}

func stylesheetOrientation(width, height float64) string {
	if height >= width {
		return "portrait"
	}
	return "landscape"
}

// containerFeature is the value of a size feature of a container.
func containerFeature(name string, size containerSize) any {
	switch name {
	case "width", "inline-size":
		return size.width
	case "height", "block-size":
		return size.height
	case "aspect-ratio":
		if truthy(size.height) {
			return size.width / size.height
		}
	case "orientation":
		return stylesheetOrientation(size.width, size.height)
	}
	return nil
}

// mediaFeature is the value of a media feature, for a static image.
func mediaFeature(name string, vp viewport) any {
	known := vp.width != nil && vp.height != nil && truthy(*vp.width) && truthy(*vp.height)
	switch name {
	case "width":
		if vp.width != nil {
			return *vp.width
		}
	case "height":
		if vp.height != nil {
			return *vp.height
		}
	case "aspect-ratio":
		if known {
			return *vp.width / *vp.height
		}
	case "orientation":
		if known {
			return stylesheetOrientation(*vp.width, *vp.height)
		}
	case "prefers-color-scheme":
		return "light"
	case "prefers-reduced-motion", "prefers-reduced-transparency", "prefers-contrast":
		return "no-preference"
	case "hover", "any-hover", "pointer", "any-pointer", "scripting", "update":
		return "none"
	case "color":
		return 8.0
	case "monochrome", "grid":
		return 0.0
	}
	return nil
}

var (
	mediaRatioRegexp  = regexp.MustCompile(`^([\d.]+)[` + treeSpaceClass + `]*/[` + treeSpaceClass + `]*([\d.]+)$`)
	mediaLengthRegexp = regexp.MustCompile(`^(-?[\d.]+)(px|em|rem)?$`)
	mediaRangeRegexp  = regexp.MustCompile(`[` + treeSpaceClass + `]*(<=|>=|<|>|=)[` + treeSpaceClass + `]*`)
	mediaNameRegexp   = regexp.MustCompile(`^[a-z-]+$`)
)

func parseMediaValue(text string) (float64, bool) {
	if ratio := mediaRatioRegexp.FindStringSubmatch(text); ratio != nil {
		return toNumber(ratio[1]) / toNumber(ratio[2]), true
	}
	length := mediaLengthRegexp.FindStringSubmatch(text)
	if length == nil {
		return 0, false
	}
	value := toNumber(length[1])
	if length[2] != "" && length[2] != "px" {
		value *= 16
	}
	return value, true
}

func compareMedia(name, operator, text string, features mediaFeatures) bool {
	switch actual := features(name).(type) {
	case string:
		return operator == "=" && actual == text
	case float64:
		expected, ok := parseMediaValue(text)
		if !ok {
			return false
		}
		switch operator {
		case "=":
			return actual == expected
		case "<":
			return actual < expected
		case "<=":
			return actual <= expected
		case ">":
			return actual > expected
		case ">=":
			return actual >= expected
		}
	}
	return false
}

var flippedOperators = map[string]string{"<": ">", "<=": ">=", ">": "<", ">=": "<=", "=": "="}

func matchesMediaFeature(text string, features mediaFeatures) bool {
	operators := mediaRangeRegexp.FindAllStringSubmatchIndex(text, 3)
	switch len(operators) {
	case 1:
		o := operators[0]
		left, operator, right := text[:o[0]], text[o[2]:o[3]], text[o[1]:]
		if mediaNameRegexp.MatchString(left) {
			return compareMedia(left, operator, right, features)
		}
		return compareMedia(right, flippedOperators[operator], left, features)
	case 2:
		l, h := operators[0], operators[1]
		name := text[l[1]:h[0]]
		return compareMedia(name, flippedOperators[text[l[2]:l[3]]], text[:l[0]], features) &&
			compareMedia(name, text[h[2]:h[3]], text[h[1]:], features)
	case 3:
		return false
	}

	name, value, ok := strings.Cut(text, ":")
	if !ok {
		// In a boolean context, features match unless they're 0 or none.
		switch features(text) {
		case nil, 0.0, "none", "no-preference":
			return false
		}
		return true
	}
	name = jsTrim(name)
	operator := "="
	if rest, ok := strings.CutPrefix(name, "min-"); ok {
		name, operator = rest, ">="
	} else if rest, ok := strings.CutPrefix(name, "max-"); ok {
		name, operator = rest, "<="
	}
	return compareMedia(name, operator, jsTrim(value), features)
}

var (
	selectorFunctionRegexp    = regexp.MustCompile(`(?i)^selector\(`)
	conditionFunctionRegexp   = regexp.MustCompile(`(?i)^[a-z-]+\(`)
	supportsDeclarationRegexp = regexp.MustCompile(`(?i)^[a-z-]+[` + treeSpaceClass + `]*:`)
)

// matchesSupports evaluates a condition of @supports. Declarations are supported
// if they're in supported, or valid if they aren't, and `selector()` is
// supported.
func matchesSupports(text string, supported map[string]bool) bool {
	var group func(inner string, depth int) bool
	group = func(inner string, depth int) bool {
		if selectorFunctionRegexp.MatchString(inner) {
			return true
		}
		if conditionFunctionRegexp.MatchString(inner) {
			return false
		}
		if strings.HasPrefix(inner, "(") || startsWithNot.MatchString(inner) {
			return matchesCondition(inner, depth, group)
		}
		if !strings.HasPrefix(inner, "--") && !supportsDeclarationRegexp.MatchString(inner) {
			return false
		}
		ok, known := supported[inner]
		return ok || !known
	}
	return matchesCondition(text, 0, group)
}

// checkSupportsDeclarations returns which declarations of @supports conditions
// are supported, as the declarations of stylesheets are validated.
func checkSupportsDeclarations(env *renderEnv, sheets [][]any, getError func(name string, value any) error) map[string]bool {
	supported := map[string]bool{}
	var collect func(text string, depth int)
	collect = func(text string, depth int) {
		if depth > cssMaxNesting {
			cssTooNested()
		}
		groups, _, _ := splitCondition(jsTrim(text))
		for _, group := range groups {
			if group[0] != '(' {
				continue
			}
			inner := jsTrim(group[1 : len(group)-1])
			if strings.HasPrefix(inner, "(") || startsWithNot.MatchString(inner) {
				collect(inner, depth+1)
			} else if supportsDeclarationRegexp.MatchString(inner) {
				if _, ok := supported[inner]; ok {
					continue
				}
				env.tick()
				name, value, _ := strings.Cut(inner, ":")
				supported[inner] = getError(stylesheetPropertyName(strings.ToLower(jsTrim(name))), jsTrim(value)) == nil
			}
		}
	}
	var visit func(items []any, depth int)
	visit = func(items []any, depth int) {
		if depth > cssMaxNesting {
			cssTooNested()
		}
		for _, raw := range items {
			item, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			if condition, ok := item["u"].(string); ok {
				collect(condition, 0)
			}
			visit(cssJSONList(item["b"]), depth+1)
		}
	}
	for _, sheet := range sheets {
		visit(sheet, 0)
	}
	return supported
}
