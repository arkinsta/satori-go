// SPDX-License-Identifier: MPL-2.0
// Derived from Satori's src/handler/variables.ts.

package engine

import "strings"

// This file handles CSS custom properties (CSS variables): extracting them from
// styles, and resolving var() and env() with fallbacks and circular references.

// cssVariables has the values of custom properties, which are strings.
type cssVariables = *Obj

const (
	// maxVariableExpansion bounds the bytes that repeated references to variables
	// add to a value, so that nested ones can't grow it exponentially.
	maxVariableExpansion = 64 << 10
	// maxVariableNesting bounds chains of variables that refer to others.
	maxVariableNesting = 200
)

// extractCustomProperties separates custom properties (--*) from the others.
func extractCustomProperties(style *Obj) (variables cssVariables, remaining *Obj) {
	variables, remaining = &Obj{}, &Obj{}
	if style != nil {
		for _, e := range style.entries {
			if strings.HasPrefix(e.key, "--") {
				variables.Set(e.key, str(e.val))
			} else {
				remaining.Set(e.key, e.val)
			}
		}
	}
	return variables, remaining
}

// mergeVariables merges inherited variables with current ones, which override
// them, except for the CSS-wide keywords that keep the inherited value.
// `initial` is the guaranteed-invalid value instead.
func mergeVariables(inherited, current cssVariables) cssVariables {
	merged := inherited.Clone()
	if current != nil {
		for _, e := range current.entries {
			value, _ := e.val.(string)
			switch strings.ToLower(jsTrim(value)) {
			case "inherit", "unset", "revert", "revert-layer":
				continue
			}
			merged.Set(e.key, value)
		}
	}
	return merged
}

// environmentVariable returns the environment variables of `env()`, as in
// browsers on desktops, where no area is unsafe and there's no virtual keyboard.
// Others, e.g. the title bar areas of installed apps, use their fallbacks.
func environmentVariable(name string) any {
	switch name {
	case "keyboard-inset-width", "keyboard-inset-height",
		"safe-area-inset-top", "safe-area-max-inset-top", "keyboard-inset-top",
		"safe-area-inset-right", "safe-area-max-inset-right", "keyboard-inset-right",
		"safe-area-inset-bottom", "safe-area-max-inset-bottom", "keyboard-inset-bottom",
		"safe-area-inset-left", "safe-area-max-inset-left", "keyboard-inset-left":
		return "0px"
	}
	return nil
}

type variableResolver struct {
	variables cssVariables
	visiting  map[string]bool // the variables being resolved
	used      map[string]bool // the variables used so far
	expansion int
	depth     int
}

// resolveVariables resolves var() and env() in a value, also nested ones.
//
// It returns nil if the value is invalid at computed-value time, like in
// browsers: a variable without a value (or with the guaranteed-invalid value
// `initial`, or in a cycle) is used without a fallback. The declaration then
// behaves as `unset`.
func resolveVariables(value any, variables cssVariables) any {
	s, ok := value.(string)
	if !ok || !hasVariables(s) {
		return value
	}
	r := &variableResolver{variables: variables, visiting: map[string]bool{}, used: map[string]bool{}}
	return r.resolve(s)
}

func hasVariables(s string) bool { return strings.Contains(s, "var(") || strings.Contains(s, "env(") }

func (r *variableResolver) charge(size int) {
	r.expansion += size
	if r.expansion > maxVariableExpansion {
		throw("The value of CSS variables is too long.")
	}
}

func (r *variableResolver) resolve(value string) any {
	if !hasVariables(value) {
		return value
	}
	r.depth++
	defer func() { r.depth-- }()
	if r.depth > maxVariableNesting {
		throw("CSS variables are nested too deeply.")
	}

	parsed := parseValue(value)
	invalid := false
	walkValue(parsed, func(node *cssNode, index int, siblings []*cssNode) bool {
		if invalid || node.typ != "function" {
			return true
		}
		name := strings.ToLower(node.value)
		if name != "var" && name != "env" {
			return true
		}

		// The name of the variable, and an optional fallback.
		varName, fallback, hasFallback, ok := extractVarArgs(node)
		if !ok {
			invalid = true
			return false
		}

		var resolved any
		if name == "env" {
			resolved = environmentVariable(varName)
		} else if !r.visiting[varName] { // otherwise, it's a circular reference
			variable, ok := r.variables.Get(varName).(string)
			if ok && strings.ToLower(jsTrim(variable)) != "initial" {
				repeated := r.used[varName]
				if repeated {
					// Bounds the work even if the values are empty.
					r.charge(len(variable) + 16)
				}
				r.used[varName] = true
				r.visiting[varName] = true
				resolved = r.resolve(variable)
				delete(r.visiting, varName)
				if repeated {
					if s, ok := resolved.(string); ok {
						r.charge(len(s))
					}
				}
			}
		}
		// Without a valid value, the fallback is used, which may be empty and
		// contain var() too.
		if resolved == nil && hasFallback {
			resolved = r.resolve(fallback)
		}
		if resolved == nil {
			invalid = true
			return false
		}

		// Like in browsers, which substitute tokens, the value stays apart from
		// what's next to it, e.g. in `var(--width)10px` from minifiers, which leave
		// out spaces after functions.
		joins := func(i int) string {
			if i >= 0 && i < len(siblings) {
				switch siblings[i].typ {
				case "word", "string", "function":
					return " "
				}
			}
			return ""
		}
		// The function is replaced by a word.
		node.value = joins(index-1) + str(resolved) + joins(index+1)
		node.typ = "word"
		node.nodes = nil
		return false
	})
	if invalid {
		return nil
	}
	return stringifyValue(parsed...)
}

// extractVarArgs returns the name and the fallback of `var(--name)` and
// `var(--name, fallback)`.
func extractVarArgs(node *cssNode) (name, fallback string, hasFallback, ok bool) {
	comma := -1
	for i, child := range node.nodes {
		if child.typ == "word" && !ok {
			name, ok = jsTrim(child.value), true
		} else if child.typ == "div" && child.value == "," {
			comma = i
			break
		}
	}
	if !ok {
		return "", "", false, false
	}
	// The fallback may be empty, as in `var(--name,)`.
	if comma >= 0 {
		return name, jsTrim(stringifyValue(node.nodes[comma+1:]...)), true, true
	}
	return name, "", false, true
}

// resolveStyleVariables returns a style with var() references resolved.
// Properties that are invalid at computed-value time are left out.
func resolveStyleVariables(style *Obj, variables cssVariables) *Obj {
	resolved := &Obj{}
	if style != nil {
		for _, e := range style.entries {
			if value := resolveVariables(e.val, variables); value != nil {
				resolved.Set(e.key, value)
			}
		}
	}
	return resolved
}
