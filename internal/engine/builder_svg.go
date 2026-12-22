// SPDX-License-Identifier: MPL-2.0
// Derived from Satori's src/builder/svg.ts.

package engine

import "strings"

// svgDocument is the default export of builder/svg.ts.
func svgDocument(width, height float64, content string) string {
	attrs := obj(
		"width", width,
		"height", height,
		"viewBox", "0 0 "+numStr(width)+" "+numStr(height),
		"xmlns", "http://www.w3.org/2000/svg",
	)
	if strings.Contains(content, `in="BackgroundImage"`) {
		attrs.Set("enable-background", "new")
	}
	return xmlString("svg", attrs, content)
}
