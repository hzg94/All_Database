package netutil

import (
	"errors"
	"net/http"
	"testing"
	"time"
)

func TestValidateSafeExternalURL(t *testing.T) {
	t.Setenv("JUMAI_ALLOW_LOCAL_URLS", "")

	if got, err := ValidateSafeExternalURL(""); err != nil || got != "" {
		t.Fatalf("empty URL: got (%q, %v)", got, err)
	}
	if got, err := ValidateSafeExternalURL("https://example.com/hook"); err != nil || got != "https://example.com/hook" {
		t.Fatalf("public URL failed: got (%q, %v)", got, err)
	}

	blocked := []string{
		"ftp://example.com/file",
		"http://localhost:8080/hook",
		"http://foo.localhost/hook",
		"http://127.0.0.1:9000/hook",
		"http://169.254.169.254/latest/meta-data/",
		"http://host.docker.internal:8080/",
		"http://metadata.google.internal/",
		"http://0.0.0.0:8080/",
	}
	for _, raw := range blocked {
		if _, err := ValidateSafeExternalURL(raw); !errors.Is(err, ErrUnsafeURL) {
			t.Errorf("expected ErrUnsafeURL for %q, got %v", raw, err)
		}
	}

	t.Setenv("JUMAI_ALLOW_LOCAL_URLS", "true")
	if _, err := ValidateSafeExternalURL("http://127.0.0.1:9000/hook"); err != nil {
		t.Fatalf("expected allow-local override to permit loopback, got %v", err)
	}
}

func TestIsLocalOrPrivateHost(t *testing.T) {
	cases := []struct {
		url  string
		want bool
	}{
		{"http://localhost:11434", true},
		{"http://ollama.local:11434", true},
		{"http://127.0.0.1:11434", true},
		{"http://192.168.1.50:8080", true},
		{"http://10.0.0.5:8080", true},
		{"https://api.openai.com/v1", false},
	}
	for _, tc := range cases {
		if got := IsLocalOrPrivateHost(tc.url); got != tc.want {
			t.Errorf("IsLocalOrPrivateHost(%q) = %v, want %v", tc.url, got, tc.want)
		}
	}
}

func TestNormalizeProxyURL(t *testing.T) {
	if u, s, err := NormalizeProxyURL(""); err != nil || u != nil || s != "" {
		t.Fatalf("empty proxy: (%v, %q, %v)", u, s, err)
	}
	if u, s, err := NormalizeProxyURL("127.0.0.1:7890"); err != nil || u == nil || s != "http://127.0.0.1:7890" {
		t.Fatalf("implicit http proxy failed: (%v, %q, %v)", u, s, err)
	}
	if u, _, err := NormalizeProxyURL("socks5h://127.0.0.1:1080"); err != nil || u == nil || u.Scheme != "socks5h" {
		t.Fatalf("socks5h proxy failed: (%v, %v)", u, err)
	}
	if _, _, err := NormalizeProxyURL("ftp://127.0.0.1:21"); err == nil {
		t.Fatalf("expected error for unsupported proxy scheme")
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestBuildProxyHTTPClient(t *testing.T) {
	rt := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 204, Body: http.NoBody}, nil
	})
	cli := BuildProxyHTTPClient(ProxyClientOptions{
		Timeout:         3 * time.Second,
		ProxyURL:        "http://127.0.0.1:7890",
		CustomTransport: rt,
	})
	if cli.Timeout != 3*time.Second {
		t.Fatalf("expected 3s timeout, got %v", cli.Timeout)
	}
	resp, err := cli.Get("https://example.com")
	if err != nil || resp.StatusCode != 204 {
		t.Fatalf("expected custom transport 204, got (%v, %v)", resp, err)
	}

	realCli := BuildProxyHTTPClient(ProxyClientOptions{
		ProxyURL:      "127.0.0.1:7890",
		SkipTLSVerify: true,
	})
	tr, ok := realCli.Transport.(*http.Transport)
	if !ok {
		t.Fatalf("expected *http.Transport")
	}
	if tr.TLSClientConfig == nil || !tr.TLSClientConfig.InsecureSkipVerify {
		t.Fatalf("expected InsecureSkipVerify=true")
	}
}
