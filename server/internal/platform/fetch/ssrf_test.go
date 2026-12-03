package fetch

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
	"time"

	"yanzhi/server/internal/apperr"
)

func TestCheckerRejectsUnsafeURLs(t *testing.T) {
	checker := &Checker{
		LookupIP: func(_ context.Context, host string) ([]netip.Addr, error) {
			switch host {
			case "public.example":
				return []netip.Addr{netip.MustParseAddr("93.184.216.34")}, nil
			case "rebind.example":
				return []netip.Addr{
					netip.MustParseAddr("93.184.216.34"),
					netip.MustParseAddr("10.0.0.1"),
				}, nil
			case "empty.example":
				return nil, nil
			default:
				return nil, errors.New("dns error")
			}
		},
	}

	valid := []string{
		"https://93.184.216.34/paper.pdf",
		"http://public.example/docs?q=1",
		"HTTPS://public.example/upper-scheme",
	}
	for _, raw := range valid {
		if err := checker.Check(context.Background(), raw); err != nil {
			t.Fatalf("expected valid URL %q, got err=%v", raw, err)
		}
	}

	invalid := []string{
		"",
		"file:///etc/passwd",
		"ftp://public.example/file",
		"javascript:alert(1)",
		"https://user:pass@public.example/path",
		"https://user@public.example/path",
		"http://localhost:8080/health",
		"https://sub.localhost/api",
		"http://nas.local/share",
		"http://metadata.internal/token",
		"http://127.0.0.1/admin",
		"http://[::1]/admin",
		"http://[::ffff:127.0.0.1]/admin",
		"http://10.1.2.3/",
		"http://172.16.0.5/",
		"http://192.168.1.1/",
		"http://169.254.169.254/latest/meta-data/",
		"http://100.64.0.1/",
		"http://198.18.0.1/",
		"http://0.0.0.0/",
		"https://rebind.example/doc",
		"https://empty.example/doc",
		"https://missing.example/doc",
	}
	for _, raw := range invalid {
		err := checker.Check(context.Background(), raw)
		ae := apperr.As(err)
		if ae == nil || ae.Code != "UNSAFE_URL" {
			t.Fatalf("expected UNSAFE_URL for %q, got %v", raw, err)
		}
	}
}

func TestSafeHTTPClientRedirectsAndHops(t *testing.T) {
	hops := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/loop":
			hops++
			http.Redirect(w, r, "/loop", http.StatusFound)
		case "/to-internal":
			http.Redirect(w, r, "http://127.0.0.1:1/secret", http.StatusFound)
		default:
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer srv.Close()

	// Allow initial test server host only via custom lookup mapping to public test IP while still checking redirect targets.
	checker := &Checker{
		LookupIP: func(_ context.Context, host string) ([]netip.Addr, error) {
			return nil, errors.New("unexpected lookup")
		},
	}
	client := SafeHTTPClient(2*time.Second, checker)

	// Direct localhost request fails redirect check when redirected to unsafe target.
	resp, err := client.Get(srv.URL + "/to-internal")
	if resp != nil {
		resp.Body.Close()
	}
	if err == nil || apperr.As(err) == nil || apperr.As(err).Code != "UNSAFE_URL" {
		t.Fatalf("expected redirect to loopback blocked with UNSAFE_URL, got err=%v", err)
	}

	// Exceeding 3 redirects fails even when redirect targets pass checker.
	allowAll := &Checker{
		LookupIP: func(_ context.Context, _ string) ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr("93.184.216.34")}, nil
		},
	}
	client2 := &http.Client{
		Timeout: 2 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > maxRedirects {
				return errors.New("too many redirects")
			}
			return allowAll.Check(req.Context(), "https://public.example")
		},
	}
	resp2, err2 := client2.Get(srv.URL + "/loop")
	if resp2 != nil {
		resp2.Body.Close()
	}
	if err2 == nil {
		t.Fatal("expected error after >3 redirects")
	}
}

func TestCheckSubmissionAllowsUnresolvablePublicHost(t *testing.T) {
	checker := &Checker{
		LookupIP: func(_ context.Context, host string) ([]netip.Addr, error) {
			if host == "rebind.example" {
				return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
			}
			return nil, errors.New("nxdomain")
		},
	}
	if err := checker.CheckSubmission(context.Background(), "https://example.invalid/paper"); err != nil {
		t.Fatalf("expected CheckSubmission to allow unresolvable public host, got %v", err)
	}
	for _, blocked := range []string{"http://127.0.0.1/a", "http://localhost/b", "https://rebind.example/c", "file:///etc/passwd"} {
		err := checker.CheckSubmission(context.Background(), blocked)
		ae := apperr.As(err)
		if ae == nil || ae.Code != "UNSAFE_URL" {
			t.Fatalf("expected UNSAFE_URL for %q, got %v", blocked, err)
		}
	}
}
