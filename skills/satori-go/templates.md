# Templates of satori-go

Each template is a function in `github.com/arkinsta/satori-go/templates` that takes a `templates.Content` and returns a tree to render at `templates.Width` × `templates.Height`, 1200 × 630.

```go
package main

import (
	"context"
	"log"
	"os"

	"github.com/arkinsta/satori-go"
	"github.com/arkinsta/satori-go/fonts/geist"
	"github.com/arkinsta/satori-go/templates"
)

func main() {
	r, err := satori.New(satori.Config{Fonts: geist.Fonts()})
	if err != nil {
		log.Fatal(err)
	}
	theme := templates.Dark
	theme.Accent = "#ff7a59" // the color of the brand
	card := templates.Chart(templates.Content{
		Title:  "+38%",
		Text:   "since the new checkout",
		Label:  "Weekly orders",
		Values: []float64{12, 14, 13, 17, 19, 22, 30},
		Theme:  theme,
	})
	png, err := r.PNG(context.Background(), card, satori.Options{Width: templates.Width, Height: templates.Height})
	if err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile("card.png", png, 0o644); err != nil {
		log.Fatal(err)
	}
}
```

## Which one

Fields that a template doesn't list are ignored. Only `Title` is needed. There are [pictures of all](https://github.com/arkinsta/satori-go#templates).

| Template | For | Fields |
| --- | --- | --- |
| `Article` | posts, news, documentation | Title, Text, Label, Author, Date, Avatar, Site, Logo |
| `Launch` | products and releases, on a blend of colors | Title, Text, Site, Logo |
| `Showcase` | a picture that runs off the edge | Title, Text, Image, Site, Logo |
| `Event` | conferences and meetups, with the facts in columns | Title, Text, Date, Place, Action, Site, Logo |
| `Statement` | quotes, with *words* that stand out | Title, Author, Role, Avatar, Site, Logo |
| `Ticket` | a personal ticket or badge | Title, Text, Label, Author, Role, Date, Place, Avatar, Site, Logo |
| `Book` | books, papers, reports, with a cover | Title, Text, Label, Author, Date, Image, Site, Logo |
| `Browser` | a website or web app in a window | Title, Text, Image, Site |
| `Phone` | a mobile app on a phone | Title, Text, Action, Image, Site, Logo |
| `Tiles` | design systems and suites, amid tiles | Title, Text, Logo |
| `Poster` | one huge word | Title, Text, Date, Site, Logo |
| `Photo` | a title on a photo | Title, Text, Image, Site, Logo |
| `Inset` | a photo in a field of color | Title, Text, Image, Site, Logo |
| `Prompt` | assistants and search, with an input | Title, Text, Site, Logo |
| `Contour` | a name amid lines | Title, Text, Logo |
| `Confetti` | a name amid shapes | Title, Text, Logo |
| `Pixels` | a title above rising pixels | Title, Text, Site, Logo |
| `Corners` | two phrases in opposite corners | Title, Text, Logo |
| `Stack` | issues, collections, layers | Title, Text, Label, Image, Site, Logo |
| `Chart` | a number and its bars | Title, Text, Label, Values, Site, Logo |
| `Code` | libraries and tools, with a snippet | Title, Text, Label, Site, Logo |
| `Frame` | a title in a fine frame, with details at the corners | Title, Text, Label, Date, Place, Site, Logo |
| `Beam` | a title beside rays of light | Title, Text, Site, Logo |
| `Profile` | a person | Title, Text, Role, Avatar, Site, Logo |
| `Certificate` | courses and awards, with a seal | Title, Text, Label, Author, Role, Date, Site, Logo |
| `Receipt` | orders and payments, with the items | Title, Text, Label, Price, Date, Place, Site, Logo |
| `Product` | something for sale, with its price | Title, Text, Label, Price, Action, Image, Site, Logo |

To choose one by name, look for it in `templates.All()`, which has the name, description, fields and function of each.

## Fields

- `Title`: the main text. In `Statement`, `*words*` in asterisks stand out.
- `Text`: a sentence. In `Code` it's the snippet, of which nine lines are shown, in `Prompt` it's what's in the input, and in `Receipt` the items.
- `Label`: a word or two, such as a category.
- `Author`, `Role`, `Date`, `Place`, `Action`, `Site`: short texts. They're written as given, so format dates yourself.
- `Price`: with its currency, like `"£49"`. It's the sticker of `Product`, and the total of `Receipt`.
- `Logo`, `Avatar`, `Image`: a `[]byte`, a data URI, or a URL, which needs `Config.Remote`. Without an `Image`, templates that show one draw shapes. An image that can't be loaded or decoded fails the render, so check uploads of users first.
- `Values`: the bars of `Chart`. The last one stands out.

## Certificates and receipts

- `Certificate`: `Title` is the name of the person, `Label` is e.g. "Certificate of completion", `Text` is what they did, and `Author` and `Role` are who signs it.
- `Receipt`: `Text` has an item in each line, with its price after a `|`. Five lines fit; of more items, the first four and the number of others are shown. Add up `Price` yourself: it isn't checked.

```
templates.Receipt(templates.Content{
	Title: "Thanks for your order",
	Label: "Order 2048",
	Text:  "Flat white | £3.40\nAlmond croissant | £3.90",
	Price: "£7.30",
	Date:  "8 October",
	Site:  "Northwind Coffee",
})
```

They're pictures to share, not proof: don't use them as the official record of a payment or a qualification.

## Themes

Leave `Theme` empty for the colors that a template was designed with.

- `templates.Light` and `templates.Dark` are neutral. Copy one and set `Accent` to the color of the brand.
- `templates.Solid("#4338ca")` is a background in one color, with text that's readable on it. Any CSS color works.
- `Font` and `HeadingFont` are families of fonts in `Config.Fonts`.
- `CodeFont` is for `Code`: add `geistmono.Fonts()` to `Config.Fonts` and set it to `"Geist Mono"`.

## Rules

- Keep titles short. They get smaller to fit, and are cut off with an ellipsis at last.
- Use `Options.Scale` for more pixels, not a larger `Width` and `Height`.
- Titles are in regular weight on purpose. Don't make them bold to add emphasis; use a shorter title or a stronger accent color.
- Designs may change between versions before 1.0. Copy the function to keep one as it is.
