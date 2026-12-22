// SPDX-License-Identifier: MPL-2.0

package engine

import (
	"errors"
	"fmt"
	"regexp"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// HTMLOptions are options of ParseHTML.
type HTMLOptions struct {
	// TailwindClasses applies the classes of class attributes as Tailwind
	// utilities, not only to match stylesheets.
	TailwindClasses bool
}

var htmlDocument = regexp.MustCompile(`(?i)^\s*(<!--.*?-->\s*)*(<!doctype|<html[\s>])`)

// Elements that draw nothing. <style> applies its stylesheet.
var htmlSkipped = map[atom.Atom]bool{
	atom.Script: true, atom.Noscript: true, atom.Template: true, atom.Link: true, atom.Meta: true,
	atom.Title: true, atom.Base: true, atom.Iframe: true, atom.Object: true, atom.Embed: true,
}

// ParseHTML parses a fragment or a document. Scripts and external resources are
// ignored.
func ParseHTML(source string, limits Limits, o HTMLOptions) (tree any, err error) {
	defer boundary(&err)
	p := &htmlParser{limits: limits, o: o}
	if htmlDocument.MatchString(source) {
		doc, err := html.Parse(strings.NewReader(source))
		if err != nil {
			return nil, fmt.Errorf("parse HTML: %w", err)
		}
		for n := doc.FirstChild; n != nil; n = n.NextSibling {
			if n.Type == html.ElementNode {
				return p.node(n, 0), nil
			}
		}
		return nil, errors.New("parse HTML: the document is empty")
	}
	nodes, err := html.ParseFragment(strings.NewReader(source), &html.Node{Type: html.ElementNode, Data: "body", DataAtom: atom.Body})
	if err != nil {
		return nil, fmt.Errorf("parse HTML: %w", err)
	}
	var children []any
	elements := 0
	for _, n := range nodes {
		child := p.node(n, 0)
		if child == nil {
			continue
		}
		if _, ok := child.(*Element); ok {
			elements++
		} else if s, ok := child.(string); ok && strings.Trim(s, " \t\r\n\f") == "" {
			continue
		}
		children = append(children, child)
	}
	switch {
	case len(children) == 0:
		return nil, errors.New("parse HTML: there's nothing to draw")
	case len(children) == 1 && elements == 1:
		return children[0], nil
	}
	return newElement("div", obj("style", obj("width", "100%", "height", "100%"), "children", children)), nil
}

type htmlParser struct {
	limits Limits
	o      HTMLOptions
	nodes  int
}

func (p *htmlParser) node(n *html.Node, depth int) any {
	if limit := p.limits.MaxDepth; limit > 0 && depth > limit {
		abort(&LimitError{Limit: "MaxDepth", Max: int64(limit)})
	}
	switch n.Type {
	case html.TextNode:
		return n.Data
	case html.ElementNode:
	default:
		return nil
	}
	if p.nodes++; p.limits.MaxNodes > 0 && p.nodes > p.limits.MaxNodes {
		abort(&LimitError{Limit: "MaxNodes", Max: int64(p.limits.MaxNodes)})
	}
	if n.Namespace == "" && htmlSkipped[n.DataAtom] {
		return nil
	}
	props := obj()
	if limit := p.limits.MaxPropsPerNode; limit > 0 && len(n.Attr) > limit {
		abort(&LimitError{Limit: "MaxPropsPerNode", Max: int64(limit)})
	}
	for _, a := range n.Attr {
		name := a.Key
		if a.Namespace != "" {
			name = a.Namespace + ":" + a.Key
		}
		switch {
		case name == "style":
			props.Set("style", ParseInlineStyle(a.Val))
			continue
		case name == "class":
			props.Set("className", a.Val)
			if p.o.TailwindClasses && n.Namespace == "" && !props.Has("tw") {
				props.Set("tw", a.Val)
			}
			continue
		case name == "xlink:href":
			name = "xlinkHref"
		case name == "children" || name == "dangerouslysetinnerhtml" || reservedProp(name) || strings.HasPrefix(name, "on"):
			continue
		}
		if tryCatch(func() { assertValidXMLName(name, "attribute") }) != nil {
			continue
		}
		props.Set(name, a.Val)
	}
	var children []any
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if child := p.node(c, depth+1); child != nil {
			children = append(children, child)
		}
	}
	switch len(children) {
	case 0:
	case 1:
		props.Set("children", children[0])
	default:
		props.Set("children", children)
	}
	return newElement(n.Data, props)
}
