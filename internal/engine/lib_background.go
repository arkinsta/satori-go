// SPDX-License-Identifier: MPL-2.0
// Derived from the npm package css-background-parser 0.1.0 (MIT, (c) 2015 Gilmore Davidson).

package engine

import "strings"

// background is a layer. Set blendMode to "" when unset.
type background struct {
	color, image, attachment, clip, origin, position, size, repeat, blendMode string
}

func backgroundParseImages(value any) []string {
	if isNullish(value) {
		return nil
	}
	text := str(value)
	var images []string
	// buffer is the text up to the last token. Like in the original, the text
	// right before a comma isn't in it yet, so `a, b` is an empty image and `a b`,
	// but `url(a), url(b)` is split as expected.
	var buffer strings.Builder
	parens, start := 0, 0
	for i := 0; i < len(text); i++ {
		end := i + 1
		switch text[i] {
		case ',':
			if parens == 0 {
				images = append(images, jsTrim(buffer.String()))
				buffer.Reset()
				end = i
			}
		case '(':
			parens++
		case ')':
			parens--
		default:
			continue
		}
		buffer.WriteString(text[start:end])
		start = i + 1
	}
	if buffer.Len() > 0 || start < len(text) {
		images = append(images, jsTrim(buffer.String()+text[start:]))
	}
	return images
}

func backgroundParseList(value any) []string {
	text := ""
	if truthy(value) {
		text = str(value)
	}
	list := strings.Split(text, ",")
	for i := range list {
		list[i] = jsTrim(list[i])
	}
	return list
}

// parseElementStyle returns the backgrounds of parseElementStyle().
func parseElementStyle(style *Obj) []*background {
	images := backgroundParseImages(style.Get("backgroundImage"))
	if len(images) == 0 {
		return nil
	}
	attachment := backgroundParseList(style.Get("backgroundAttachment"))
	clip := backgroundParseList(style.Get("backgroundClip"))
	origin := backgroundParseList(style.Get("backgroundOrigin"))
	position := backgroundParseList(style.Get("backgroundPosition"))
	repeat := backgroundParseList(style.Get("backgroundRepeat"))
	size := backgroundParseList(style.Get("backgroundSize"))

	backgrounds := make([]*background, len(images))
	for i, image := range images {
		backgrounds[i] = &background{
			image:      image,
			attachment: attachment[i%len(attachment)],
			clip:       clip[i%len(clip)],
			origin:     origin[i%len(origin)],
			position:   position[i%len(position)],
			repeat:     repeat[i%len(repeat)],
			size:       size[i%len(size)],
		}
	}
	if color := style.Get("backgroundColor"); !isNullish(color) {
		backgrounds[len(backgrounds)-1].color = str(color)
	}
	return backgrounds
}
