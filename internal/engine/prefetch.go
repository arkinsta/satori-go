// SPDX-License-Identifier: MPL-2.0

package engine

import (
	"context"
	"strings"
)

// download is a remote image that's loading, or loaded when done is closed.
type download struct {
	done        chan struct{}
	data        []byte
	contentType string
	err         error
}

// Images that load at the same time.
const maxDownloads = 6

// prefetch starts to load the remote images of <img> elements together, since
// the layout needs them one after another. The returned function stops it, and
// waits for the end.
func (e *renderEnv) prefetch(tree any) (stop func()) {
	if e.fetch == nil {
		return func() {}
	}
	limit := e.limits.MaxImages
	var urls []string
	e.downloads = map[string]*download{}
	var visit func(node any)
	visit = func(node any) {
		switch n := node.(type) {
		case []any:
			for _, child := range n {
				visit(child)
			}
		case *Element:
			if n == nil {
				return
			}
			src, _ := n.Props.Get("src").(string)
			if n.Type == "img" && strings.HasPrefix(src, "http") && e.downloads[src] == nil && (limit <= 0 || len(urls) < limit) {
				e.downloads[src] = &download{done: make(chan struct{})}
				urls = append(urls, src)
			}
			visit(n.Props.Get("children"))
		}
	}
	visit(tree)
	if len(urls) < 2 {
		e.downloads = nil
		return func() {}
	}

	ctx, cancel := context.WithCancel(e.ctx)
	queue := make(chan string, len(urls))
	for _, url := range urls {
		queue <- url
	}
	close(queue)
	workers := min(len(urls), maxDownloads)
	finished := make(chan struct{}, workers)
	downloads, fetch := e.downloads, e.fetch
	for range workers {
		go func() {
			defer func() { finished <- struct{}{} }()
			for url := range queue {
				d := downloads[url]
				func() {
					defer close(d.done)
					defer boundary(&d.err)
					if d.err = context.Cause(ctx); d.err == nil {
						d.data, d.contentType, d.err = fetch(ctx, url)
					}
				}()
			}
		}()
	}
	return func() {
		cancel()
		for range workers {
			<-finished
		}
	}
}

// load returns a remote image, which may be loading already.
func (e *renderEnv) load(ctx context.Context, url string) (data []byte, contentType string, err error) {
	d := e.downloads[url]
	if d == nil {
		return e.fetch(ctx, url)
	}
	<-d.done // Fetching ends with the context.
	return d.data, d.contentType, d.err
}
