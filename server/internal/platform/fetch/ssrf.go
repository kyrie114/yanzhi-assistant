package fetch

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"yanzhi/server/internal/apperr"
)

const maxRedirects = 3

var (
	cgnatPrefix     = netip.MustParsePrefix("100.64.0.0/10")
	benchmarkPrefix = netip.MustParsePrefix("198.18.0.0/15")
	thisNetPrefix   = netip.MustParsePrefix("0.0.0.0/8")
	reservedV4      = netip.MustParsePrefix("240.0.0.0/4")
)

// Checker validates external HTTP(S) URLs against SSRF targets before submission or fetch.
type Checker struct {
	LookupIP func(ctx context.Context, host string) ([]netip.Addr, error)
}

// DefaultChecker is the shared SSRF validator using the system DNS resolver.
var DefaultChecker = &Checker{}

// Check validates rawURL using DefaultChecker and returns 422 UNSAFE_URL on rejection.
func Check(ctx context.Context, rawURL string) error {
	return DefaultChecker.Check(ctx, rawURL)
}

// CheckSubmission validates rawURL at import submission time, rejecting private/local targets
// with 422 UNSAFE_URL while allowing unresolvable public hostnames (e.g. .invalid or offline hosts)
// to proceed to the fetch stage where dial/timeout produces a fetch failure.
func CheckSubmission(ctx context.Context, rawURL string) error {
	return DefaultChecker.CheckSubmission(ctx, rawURL)
}

// CheckSubmission performs SSRF validation suitable for URL submission.
func (c *Checker) CheckSubmission(ctx context.Context, rawURL string) error {
	return c.check(ctx, rawURL, false)
}

// Check verifies rawURL has a safe http/https target without credentials or private/local IPs.
func (c *Checker) Check(ctx context.Context, rawURL string) error {
	return c.check(ctx, rawURL, true)
}

func (c *Checker) check(ctx context.Context, rawURL string, requireDNS bool) error {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return unsafeErr()
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return unsafeErr()
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return unsafeErr()
	}
	if u.User != nil {
		return unsafeErr()
	}
	host := strings.TrimSpace(u.Hostname())
	if host == "" || isBlockedHostname(host) {
		return unsafeErr()
	}
	if addr, err := netip.ParseAddr(host); err == nil {
		if isBlockedAddr(addr) {
			return unsafeErr()
		}
		return nil
	}
	lookup := c.LookupIP
	if lookup == nil {
		lookup = func(ctx context.Context, h string) ([]netip.Addr, error) {
			dctx, cancel := context.WithTimeout(ctx, 3*time.Second)
			defer cancel()
			return net.DefaultResolver.LookupNetIP(dctx, "ip", h)
		}
	}
	addrs, err := lookup(ctx, host)
	if err != nil || len(addrs) == 0 {
		if requireDNS {
			return unsafeErr()
		}
		return nil
	}
	for _, addr := range addrs {
		if isBlockedAddr(addr) {
			return unsafeErr()
		}
	}
	return nil
}

// SafeHTTPClient returns an HTTP client that rejects unsafe URLs across up to 3 redirects and stores no cookies.
func SafeHTTPClient(timeout time.Duration, checker *Checker) *http.Client {
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	if checker == nil {
		checker = DefaultChecker
	}
	return &http.Client{
		Timeout: timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > maxRedirects {
				return errors.New("too many redirects")
			}
			return checker.Check(req.Context(), req.URL.String())
		},
	}
}

func unsafeErr() error {
	return apperr.New("UNSAFE_URL", "这个地址不能抓取")
}

func isBlockedHostname(host string) bool {
	lower := strings.ToLower(strings.TrimSuffix(host, "."))
	if lower == "localhost" {
		return true
	}
	return strings.HasSuffix(lower, ".localhost") ||
		strings.HasSuffix(lower, ".local") ||
		strings.HasSuffix(lower, ".internal")
}

func isBlockedAddr(addr netip.Addr) bool {
	addr = addr.Unmap()
	if !addr.IsValid() ||
		addr.IsLoopback() ||
		addr.IsPrivate() ||
		addr.IsLinkLocalUnicast() ||
		addr.IsLinkLocalMulticast() ||
		addr.IsMulticast() ||
		addr.IsUnspecified() ||
		addr.IsInterfaceLocalMulticast() {
		return true
	}
	if addr.Is4() {
		return cgnatPrefix.Contains(addr) ||
			benchmarkPrefix.Contains(addr) ||
			thisNetPrefix.Contains(addr) ||
			reservedV4.Contains(addr)
	}
	return false
}
