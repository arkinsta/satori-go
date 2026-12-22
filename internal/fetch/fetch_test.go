// SPDX-License-Identifier: MPL-2.0

package fetch

import (
	"compress/gzip"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/arkinsta/satori-go/internal/slow"
)

func TestIsPublic(t *testing.T) {
	for ip, want := range map[string]bool{
		"8.8.8.8": true, "1.1.1.1": true, "2606:4700:4700::1111": true, "172.32.0.1": true, "64:ff9b::808:808": true,
		"127.0.0.1": false, "127.9.9.9": false, "10.0.0.1": false, "172.16.0.1": false, "192.168.1.1": false,
		"169.254.169.254": false, "100.64.0.1": false, "168.63.129.16": false, "::ffff:0:169.254.169.254": false, "0.0.0.0": false, "0.1.2.3": false, "255.255.255.255": false, "224.0.0.1": false,
		"198.18.0.1": false, "192.0.0.192": false,
		"::1": false, "::": false, "fe80::1": false, "fd00:ec2::254": false, "::ffff:127.0.0.1": false, "::ffff:169.254.169.254": false,
		"::127.0.0.1": false, "64:ff9b::7f00:1": false, "64:ff9b::a9fe:a9fe": false, "2002:7f00:1::": false, "2002:a9fe:a9fe::": false,
		"ff02::1": false, "2001:db8::1": false, "fec0::1": false,
	} {
		if got := isPublic(netip.MustParseAddr(ip)); got != want {
			t.Errorf("isPublic(%s) = %v", ip, got)
		}
	}
}

func TestBlockedURLs(t *testing.T) {
	c := New(Policy{})
	for _, u := range []string{
		"http://example.com/a.png", "file:///etc/passwd", "ftp://example.com/", "gopher://example.com/", "//example.com/a", "/etc/passwd", "",
		"https://127.0.0.1/", "https://[::1]/", "https://169.254.169.254/latest/meta-data/", "https://user:pass@example.com/",
		"https://example.com:22/", "https://[::ffff:10.0.0.1]/", "https:///a", "https://localhost/", "https://2130706433/", "https://0x7f.1/", "https://127.1/",
	} {
		_, _, err := c.Fetch(context.Background(), u)
		if err == nil {
			t.Errorf("%q was fetched", u)
		}
	}
	// Names are blocked when they're connected to.
	if _, _, err := c.Fetch(context.Background(), "https://localhost/"); !errors.Is(err, ErrBlocked) {
		t.Errorf("localhost: %v", err)
	}
	c = New(Policy{AllowHosts: []string{"example.com", "*.cdn.example.net"}})
	for u, want := range map[string]bool{
		"https://example.com/": true, "https://EXAMPLE.com./": true, "https://a.example.com/": false, "https://evil-example.com/": false,
		"https://x.cdn.example.net/": true, "https://cdn.example.net/": false, "https://xcdn.example.net/": false, "https://example.com.evil.net/": false,
	} {
		r, _ := http.NewRequest("GET", u, nil)
		if got := c.checkURL(r.URL) == nil; got != want {
			t.Errorf("%s allowed = %v", u, got)
		}
	}
}

func TestServer(t *testing.T) {
	mux := http.NewServeMux()
	s := httptest.NewServer(mux)
	defer s.Close()
	mux.HandleFunc("/ok", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png; x=y")
		w.Write([]byte("data"))
	})
	mux.HandleFunc("/big", func(w http.ResponseWriter, r *http.Request) { w.Write(make([]byte, 5000)) })
	mux.HandleFunc("/bomb", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Encoding", "gzip")
		g := gzip.NewWriter(w)
		g.Write(make([]byte, 1<<20))
		g.Close()
	})
	mux.HandleFunc("/slow", func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() })
	mux.HandleFunc("/loop", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/loop", 302) })
	mux.HandleFunc("/file", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "file:///etc/passwd", 302) })
	mux.HandleFunc("/host", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "http://other.test/", 302) })
	c := New(Policy{AllowHTTP: true, AllowPrivateNetworks: true, AllowHosts: []string{"127.0.0.1"}, MaxBytes: 1000, Timeout: 300 * time.Millisecond * slow.Factor})
	data, typ, err := c.Fetch(context.Background(), s.URL+"/ok")
	if err != nil || string(data) != "data" || typ != "image/png" {
		t.Fatal(data, typ, err)
	}
	for path, want := range map[string]string{
		"/big": "larger than", "/bomb": "larger than", "/slow": "deadline", "/loop": "too many redirects",
		"/file": "scheme", "/host": "isn't allowed", "/missing": "status 404",
	} {
		_, _, err := c.Fetch(context.Background(), s.URL+path)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", path, err)
		}
	}
	// The same server is blocked by default, also behind a redirect.
	c = New(Policy{AllowHTTP: true})
	if _, _, err := c.Fetch(context.Background(), s.URL+"/ok"); !errors.Is(err, ErrBlocked) {
		t.Fatal(err)
	}
	if err := c.checkAddress("127.0.0.1:80"); !errors.Is(err, ErrBlocked) {
		t.Fatal(err)
	}
}
