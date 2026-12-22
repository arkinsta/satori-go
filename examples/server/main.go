// SPDX-License-Identifier: MPL-2.0

// Command server draws cards over HTTP, with text from the query string:
//
//	go run ./examples/server
//	open "http://localhost:8080/og?title=Hello&author=Emma"
package main

import (
	"errors"
	"log"
	"net/http"
	"runtime"
	"time"

	"github.com/arkinsta/satori-go"
	"github.com/arkinsta/satori-go/fonts/geist"
)

func main() {
	r, err := satori.New(satori.Config{
		Fonts: geist.Fonts(),
		// Much less than the defaults, because the text comes from anyone.
		Limits: satori.Limits{MaxTextLength: 2000, MaxNodes: 50, MaxPixels: 1200 * 630, MaxRasterMemory: 128 << 20, Timeout: 3 * time.Second},
	})
	if err != nil {
		log.Fatal(err)
	}
	// The limits are for each render, so this bounds how many run at once.
	slots := make(chan struct{}, runtime.NumCPU())

	http.HandleFunc("GET /og", func(w http.ResponseWriter, req *http.Request) {
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		case <-req.Context().Done():
			return
		}
		// Text in elements needs no escaping.
		card := satori.El("div", satori.Props{
			"style": satori.CSS("box-sizing: border-box; display: flex; flex-direction: column; justify-content: space-between; width: 100%; height: 100%; padding: 72px; color: white; background: linear-gradient(135deg, #0f172a, #4338ca)"),
		},
			satori.El("div", satori.Props{
				"style": satori.CSS("display: block; font-size: 80px; font-weight: 500; line-height: 1.1; line-clamp: 4; overflow-wrap: anywhere"),
			}, req.URL.Query().Get("title")),
			satori.El("div", satori.Props{"style": satori.CSS("font-size: 32px; opacity: .8")}, req.URL.Query().Get("author")),
		)
		png, err := r.PNG(req.Context(), card, satori.Options{Width: 1200, Height: 630})
		var limit *satori.LimitError
		switch {
		case errors.As(err, &limit):
			http.Error(w, "the text is too long", http.StatusBadRequest)
			return
		case err != nil:
			log.Print(err)
			http.Error(w, "couldn't draw the image", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "public, max-age=86400")
		_, _ = w.Write(png)
	})
	log.Print("listening on http://localhost:8080/og?title=Hello")
	server := &http.Server{Addr: "localhost:8080", ReadHeaderTimeout: 5 * time.Second}
	log.Fatal(server.ListenAndServe())
}
