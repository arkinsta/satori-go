// SPDX-License-Identifier: MPL-2.0

// Package geistmono embeds the Geist Mono typeface, in regular, for code. It's
// licensed under the SIL Open Font License 1.1, see OFL.txt.
package geistmono

import (
	_ "embed"

	"github.com/arkinsta/satori-go"
)

//go:embed GeistMono-Regular.ttf
var regular []byte

// Fonts returns the font, named "Geist Mono".
func Fonts() []satori.Font {
	return []satori.Font{{Name: "Geist Mono", Data: regular, Weight: 400, Style: "normal"}}
}
