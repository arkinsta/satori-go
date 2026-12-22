// SPDX-License-Identifier: MPL-2.0

// Package fetch loads remote images without letting their URLs, which may come
// from an attacker, reach anything but public servers.
package fetch

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"syscall"
	"time"
)

// Policy is what may be fetched. The zero value only allows public https URLs of
// any host.
type Policy struct {
	// AllowHosts are the hosts that may be fetched from: "example.com", or
	// "*.example.com" for its subdomains. All public hosts are allowed without
	// it.
	AllowHosts []string
	// AllowHTTP also allows plain http.
	AllowHTTP bool
	// AllowPrivateNetworks allows loopback, private and link-local addresses.
	// Only for tests and trusted input.
	AllowPrivateNetworks bool
	Timeout              time.Duration
	MaxBytes             int64
	MaxRedirects         int
}

// ErrBlocked is returned for URLs that the policy doesn't allow.
var ErrBlocked = errors.New("blocked URL")

// Error is a failed fetch.
type Error struct {
	URL string
	Err error
}

func (e *Error) Error() string { return fmt.Sprintf("fetch %s: %v", e.URL, e.Err) }
func (e *Error) Unwrap() error { return e.Err }

// Client fetches with a policy. It's safe for concurrent use.
type Client struct {
	policy Policy
	http   *http.Client
}

// New makes a client. Its connections are its own: it uses no proxy and no
// cookies.
func New(p Policy) *Client {
	if p.Timeout <= 0 {
		p.Timeout = 5 * time.Second
	}
	if p.MaxBytes <= 0 {
		p.MaxBytes = 10 << 20
	}
	if p.MaxRedirects < 0 {
		p.MaxRedirects = 0
	} else if p.MaxRedirects == 0 {
		p.MaxRedirects = 3
	}
	c := &Client{policy: p}
	dialer := &net.Dialer{
		Timeout: p.Timeout,
		// Runs for each address after DNS resolution, right before connecting to
		// it, so a name that resolves differently the second time is checked too.
		Control: func(_, address string, _ syscall.RawConn) error {
			return c.checkAddress(address)
		},
	}
	c.http = &http.Client{
		Transport: &http.Transport{
			Proxy:                  nil,
			DialContext:            dialer.DialContext,
			MaxResponseHeaderBytes: 64 << 10,
			MaxIdleConnsPerHost:    4,
			MaxConnsPerHost:        16,
			IdleConnTimeout:        30 * time.Second,
			ForceAttemptHTTP2:      true,
		},
		CheckRedirect: func(r *http.Request, via []*http.Request) error {
			if len(via) > c.policy.MaxRedirects {
				return errors.New("too many redirects")
			}
			// The Referer header would tell the target about the page before it.
			r.Header.Del("Referer")
			return c.checkURL(r.URL)
		},
	}
	return c
}

func (c *Client) checkURL(u *url.URL) error {
	switch {
	case u.Scheme == "https", u.Scheme == "http" && c.policy.AllowHTTP:
	default:
		return fmt.Errorf("%w: the scheme %q isn't allowed", ErrBlocked, u.Scheme)
	}
	if u.User != nil {
		return fmt.Errorf("%w: credentials aren't allowed", ErrBlocked)
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if host == "" {
		return fmt.Errorf("%w: no host", ErrBlocked)
	}
	if port := u.Port(); port != "" && port != "443" && port != "80" && !c.policy.AllowPrivateNetworks {
		return fmt.Errorf("%w: the port %s isn't allowed", ErrBlocked, port)
	}
	if ip, err := netip.ParseAddr(host); err == nil && !c.policy.AllowPrivateNetworks && !isPublic(ip) {
		return fmt.Errorf("%w: %s isn't a public address", ErrBlocked, ip)
	}
	if len(c.policy.AllowHosts) == 0 {
		return nil
	}
	for _, allowed := range c.policy.AllowHosts {
		allowed = strings.ToLower(strings.TrimSuffix(allowed, "."))
		if suffix, ok := strings.CutPrefix(allowed, "*."); ok {
			if strings.HasSuffix(host, "."+suffix) && suffix != "" {
				return nil
			}
		} else if host == allowed {
			return nil
		}
	}
	return fmt.Errorf("%w: the host %q isn't allowed", ErrBlocked, host)
}

func (c *Client) checkAddress(address string) error {
	if c.policy.AllowPrivateNetworks {
		return nil
	}
	ap, err := netip.ParseAddrPort(address)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrBlocked, err)
	}
	if !isPublic(ap.Addr()) {
		return fmt.Errorf("%w: %s isn't a public address", ErrBlocked, ap.Addr())
	}
	return nil
}

// Special-purpose ranges that netip's methods don't cover, from the IANA
// registries.
var specialRanges = parsePrefixes(
	"0.0.0.0/8", "100.64.0.0/10", "192.0.0.0/24", "192.0.2.0/24", "192.88.99.0/24", "198.18.0.0/15",
	"198.51.100.0/24", "203.0.113.0/24", "240.0.0.0/4",
	"168.63.129.16/32", // the host of Azure's virtual machines
	"::ffff:0:0:0/96", "64:ff9b:1::/48", "100::/64", "100:0:0:1::/64", "2001::/23", "2001:db8::/32", "3fff::/20", "5f00::/16", "fec0::/10",
)

func parsePrefixes(list ...string) []netip.Prefix {
	prefixes := make([]netip.Prefix, len(list))
	for i, s := range list {
		prefixes[i] = netip.MustParsePrefix(s)
	}
	return prefixes
}

// isPublic tells whether an address is on the internet, rather than on this
// machine, its network or a cloud's metadata service.
func isPublic(ip netip.Addr) bool {
	ip = ip.WithZone("").Unmap()
	if !ip.IsValid() || !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() ||
		ip.IsLinkLocalUnicast() || ip.IsMulticast() || ip.IsUnspecified() {
		return false
	}
	for _, p := range specialRanges {
		if p.Contains(ip) {
			return false
		}
	}
	if ip.Is6() {
		b := ip.As16()
		// Addresses that embed an IPv4 one: NAT64, 6to4 and IPv4-compatible.
		switch {
		case b[0] == 0 && b[1] == 0x64 && b[2] == 0xff && b[3] == 0x9b:
			return isPublic(netip.AddrFrom4([4]byte(b[12:16])))
		case b[0] == 0x20 && b[1] == 0x02:
			return isPublic(netip.AddrFrom4([4]byte(b[2:6])))
		case [12]byte(b[:12]) == [12]byte{}:
			return false
		}
	}
	return true
}

// Fetch loads a URL. The content type is without parameters, as the server says
// it: check the data instead of trusting it.
func (c *Client) Fetch(ctx context.Context, rawURL string) (data []byte, contentType string, err error) {
	shown := rawURL
	if len(shown) > 200 {
		shown = strings.ToValidUTF8(shown[:200], "") + "…"
	}
	fail := func(err error) ([]byte, string, error) {
		var u *url.Error
		if errors.As(err, &u) {
			err = u.Err
		}
		return nil, "", &Error{URL: shown, Err: err}
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return fail(errors.New("invalid URL"))
	}
	if err := c.checkURL(u); err != nil {
		return fail(err)
	}
	ctx, cancel := context.WithTimeout(ctx, c.policy.Timeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return fail(err)
	}
	request.Header.Set("Accept", "image/*")
	request.Header.Set("User-Agent", "satori-go")
	response, err := c.http.Do(request)
	if err != nil {
		return fail(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fail(fmt.Errorf("the server responded with status %d", response.StatusCode))
	}
	if response.ContentLength > c.policy.MaxBytes {
		return fail(fmt.Errorf("the response is larger than %d bytes", c.policy.MaxBytes))
	}
	// Also bounds what gzip expands to, which the transport decodes.
	data, err = io.ReadAll(io.LimitReader(response.Body, c.policy.MaxBytes+1))
	if err != nil {
		return fail(err)
	}
	if int64(len(data)) > c.policy.MaxBytes {
		return fail(fmt.Errorf("the response is larger than %d bytes", c.policy.MaxBytes))
	}
	contentType, _, _ = mime.ParseMediaType(response.Header.Get("Content-Type"))
	return data, contentType, nil
}
