package netutil

import (
	"crypto/tls"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// NormalizeProxyURL validates and normalizes an optional HTTP/HTTPS/SOCKS5 proxy URL.
func NormalizeProxyURL(raw string) (*url.URL, string, error) {
	clean := strings.TrimSpace(raw)
	if clean == "" {
		return nil, "", nil
	}
	if !strings.Contains(clean, "://") {
		clean = "http://" + clean
	}
	pu, err := url.Parse(clean)
	if err != nil || pu.Host == "" {
		return nil, clean, fmt.Errorf("代理地址格式无效 (%s)，支持 http / https / socks5 代理格式", raw)
	}
	switch strings.ToLower(pu.Scheme) {
	case "http", "https", "socks5", "socks5h":
		return pu, clean, nil
	default:
		return nil, clean, fmt.Errorf("不支持的代理协议 %q，请使用 http、https 或 socks5", pu.Scheme)
	}
}

// ProxyClientOptions configures an outbound HTTP client with optional proxy, TLS skip-verify, and test transport override.
type ProxyClientOptions struct {
	Timeout         time.Duration
	ProxyURL        string
	SkipTLSVerify   bool
	CustomTransport http.RoundTripper
}

// BuildProxyHTTPClient constructs an *http.Client honoring proxy settings, optional TLS skip-verify, and custom RoundTripper overrides.
func BuildProxyHTTPClient(opts ProxyClientOptions) *http.Client {
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	if opts.CustomTransport != nil {
		return &http.Client{
			Timeout:   timeout,
			Transport: opts.CustomTransport,
		}
	}

	transport := http.DefaultTransport.(*http.Transport).Clone()
	if proxyRaw := strings.TrimSpace(opts.ProxyURL); proxyRaw != "" {
		if pu, _, err := NormalizeProxyURL(proxyRaw); err == nil && pu != nil {
			transport.Proxy = http.ProxyURL(pu)
		}
	} else {
		transport.Proxy = http.ProxyFromEnvironment
	}
	if opts.SkipTLSVerify {
		transport.TLSClientConfig = &tls.Config{
			InsecureSkipVerify: true, //nolint:gosec // user-configurable SSL verification toggle for NAS self-signed certs
		}
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: transport,
	}
}
