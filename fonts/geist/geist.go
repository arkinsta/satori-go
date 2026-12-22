// SPDX-License-Identifier: MPL-2.0

// Package geist embeds the Geist typeface, in regular, medium and bold, as a default
// font. It's licensed under the SIL Open Font License 1.1, see OFL.txt.
package geist

import (
	_ "embed"

	"github.com/arkinsta/satori-go"
)

//go:embed Geist-Regular.ttf
var regular []byte

//go:embed Geist-Medium.otf
var medium []byte

//go:embed Geist-Bold.ttf
var bold []byte

// Fonts returns the fonts, named "Geist".
func Fonts() []satori.Font {
	return []satori.Font{
		{Name: "Geist", Data: regular, Weight: 400, Style: "normal"},
		{Name: "Geist", Data: bold, Weight: 700, Style: "normal"},
		{Name: "Geist", Data: medium, Weight: 500, Style: "normal"},
	}
}
