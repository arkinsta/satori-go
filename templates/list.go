// SPDX-License-Identifier: MPL-2.0

package templates

import "github.com/arkinsta/satori-go"

// Template describes one of the templates.
type Template struct {
	Name, Description string
	// Fields are the names of the fields of Content that it uses, apart from
	// Theme.
	Fields []string
	Draw   func(Content) *satori.Node
}

// All lists the templates, e.g. to choose one by name.
func All() []Template {
	return []Template{
		{"article", "posts, news, documentation", []string{"Title", "Text", "Label", "Author", "Date", "Avatar", "Site", "Logo"}, Article},
		{"launch", "products and releases, on a blend of colors", []string{"Title", "Text", "Site", "Logo"}, Launch},
		{"showcase", "a picture that runs off the edge", []string{"Title", "Text", "Image", "Site", "Logo"}, Showcase},
		{"event", "conferences and meetups, with the facts in columns", []string{"Title", "Text", "Date", "Place", "Action", "Site", "Logo"}, Event},
		{"statement", "quotes, with *words* that stand out", []string{"Title", "Author", "Role", "Avatar", "Site", "Logo"}, Statement},
		{"ticket", "a personal ticket or badge", []string{"Title", "Text", "Label", "Author", "Role", "Date", "Place", "Avatar", "Site", "Logo"}, Ticket},
		{"book", "books, papers, reports, with a cover", []string{"Title", "Text", "Label", "Author", "Date", "Image", "Site", "Logo"}, Book},
		{"browser", "a website or web app in a window", []string{"Title", "Text", "Image", "Site"}, Browser},
		{"phone", "a mobile app on a phone", []string{"Title", "Text", "Action", "Image", "Site", "Logo"}, Phone},
		{"tiles", "design systems and suites, amid tiles", []string{"Title", "Text", "Logo"}, Tiles},
		{"poster", "one huge word", []string{"Title", "Text", "Date", "Site", "Logo"}, Poster},
		{"photo", "a title on a photo", []string{"Title", "Text", "Image", "Site", "Logo"}, Photo},
		{"inset", "a photo in a field of color", []string{"Title", "Text", "Image", "Site", "Logo"}, Inset},
		{"prompt", "assistants and search, with an input", []string{"Title", "Text", "Site", "Logo"}, Prompt},
		{"contour", "a name amid lines", []string{"Title", "Text", "Logo"}, Contour},
		{"confetti", "a name amid shapes", []string{"Title", "Text", "Logo"}, Confetti},
		{"pixels", "a title above rising pixels", []string{"Title", "Text", "Site", "Logo"}, Pixels},
		{"corners", "two phrases in opposite corners", []string{"Title", "Text", "Logo"}, Corners},
		{"stack", "issues, collections, layers", []string{"Title", "Text", "Label", "Image", "Site", "Logo"}, Stack},
		{"chart", "a number and its bars", []string{"Title", "Text", "Label", "Values", "Site", "Logo"}, Chart},
		{"code", "libraries and tools, with a snippet", []string{"Title", "Text", "Label", "Site", "Logo"}, Code},
		{"frame", "a title in a fine frame, with details at the corners", []string{"Title", "Text", "Label", "Date", "Place", "Site", "Logo"}, Frame},
		{"beam", "a title beside rays of light", []string{"Title", "Text", "Site", "Logo"}, Beam},
		{"profile", "a person", []string{"Title", "Text", "Role", "Avatar", "Site", "Logo"}, Profile},
		{"certificate", "courses and awards, with a seal", []string{"Title", "Text", "Label", "Author", "Role", "Date", "Site", "Logo"}, Certificate},
		{"receipt", "orders and payments, with the items", []string{"Title", "Text", "Label", "Price", "Date", "Place", "Site", "Logo"}, Receipt},
		{"product", "something for sale, with its price", []string{"Title", "Text", "Label", "Price", "Action", "Image", "Site", "Logo"}, Product},
	}
}
