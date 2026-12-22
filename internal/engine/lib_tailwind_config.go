// SPDX-License-Identifier: MIT
// Derived from tailwindcss 3.1.8 (MIT License, Copyright (c) Tailwind Labs,
// Inc.): lib/util/resolveConfig.js and lib/util/getAllConfigs.js.

package engine

// twTheme is a theme: the default one with the `theme` of configurations.
// Configurations are data, so unlike in JavaScript, their values can't be
// functions, and their plugins are ignored.
type twTheme struct {
	themes   []*Obj // of the configurations, the first ones take precedence; nil is the default one
	sections map[string]*Obj
}

// maxTailwindNesting bounds the nesting of presets and of themes.
const maxTailwindNesting = 32

func newTwTheme(config *Obj) *twTheme {
	t := &twTheme{sections: map[string]*Obj{}}
	t.add(config, 0)
	return t
}

func (t *twTheme) add(config *Obj, depth int) {
	if depth > maxTailwindNesting || len(t.themes) > 1000 {
		throw("The Tailwind configuration has too many presets.")
	}
	if theme, ok := config.Get("theme").(*Obj); ok && theme != nil {
		t.themes = append(t.themes, theme)
	}
	presets, ok := config.Get("presets").([]any)
	if !ok {
		t.themes = append(t.themes, nil)
	}
	for i := len(presets) - 1; i >= 0; i-- {
		preset, _ := presets[i].(*Obj)
		t.add(preset, depth+1)
	}
}

// section returns a section of the theme, e.g. `spacing`, or nil.
func (t *twTheme) section(name string) *Obj {
	if section, ok := t.sections[name]; ok {
		return section
	}
	section := t.resolve(name)
	t.sections[name] = section
	return section
}

func (t *twTheme) resolve(name string) *Obj {
	var section *Obj
	for _, theme := range t.themes {
		if theme == nil {
			section = t.defaults(name)
			break
		}
		if theme.Has(name) {
			section, _ = theme.Get(name).(*Obj)
			break
		}
	}

	// The extensions of the first configurations are merged last.
	extended := false
	for i := len(t.themes) - 1; i >= 0; i-- {
		extend, _ := t.themes[i].Get("extend").(*Obj)
		if extension, ok := extend.Get(name).(*Obj); ok && extension != nil {
			if !extended {
				section = section.Clone()
				extended = true
			}
			twMerge(section, extension, 0)
		}
	}
	return section
}

// twMerge merges an extension into a section.
func twMerge(target, source *Obj, depth int) {
	if depth > maxTailwindNesting {
		throw("The Tailwind configuration is nested too deeply.")
	}
	for _, e := range source.entries {
		current, ok := target.Get(e.key).(*Obj)
		if value, ok2 := e.val.(*Obj); ok && ok2 && current != nil && value != nil {
			merged := current.Clone()
			twMerge(merged, value, depth+1)
			target.Set(e.key, merged)
		} else {
			target.Set(e.key, e.val)
		}
	}
}

// defaults returns a section of the default theme.
func (t *twTheme) defaults(name string) *Obj {
	section := &Obj{}
	switch name {
	case "colors":
		for _, color := range twColors {
			section.Set(color.key, color.value)
		}
		for _, color := range twShades {
			shades := &Obj{}
			for i, value := range color.values {
				shades.Set(twShadeNames[i], value)
			}
			section.Set(color.name, shades)
		}
		return section
	case "textColor", "backgroundColor":
		return t.section("colors")
	case "borderColor":
		colors := t.section("colors")
		section = colors.Clone()
		section.Set("DEFAULT", "currentColor")
		if gray, _ := colors.Get("gray").(*Obj); gray.Get("200") != nil {
			section.Set("DEFAULT", gray.Get("200"))
		}
		return section
	case "padding":
		return t.section("spacing")
	case "margin", "height", "width", "maxHeight", "inset":
		section = t.section("spacing").Clone()
	case "fontSize":
		for _, size := range twFontSizes {
			section.Set(size.name, []any{size.size, obj("lineHeight", size.lineHeight)})
		}
		return section
	}
	pairs, ok := twThemeValues[name]
	if !ok {
		return nil
	}
	for _, pair := range pairs {
		// Like in the default configuration, `auto` comes before the spacing.
		if pair.key != "auto" || !section.Has("auto") {
			section.Set(pair.key, pair.value)
		}
	}
	if name == "maxWidth" {
		if screens := t.section("screens"); screens != nil {
			for _, e := range screens.entries {
				if width, ok := e.val.(string); ok {
					section.Set("screen-"+e.key, width)
				}
			}
		}
	}
	return section
}
