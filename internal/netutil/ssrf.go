package netutil

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// ErrUnsafeURL is returned when an outbound URL fails validation or SSRF checks.
var ErrUnsafeURL = errors.New("unsafe external url")

// AllowLocalOutboundURLs reports whether JUMAI_ALLOW_LOCAL_URLS=true is configured.
func AllowLocalOutboundURLs() bool {
	return strings.EqualFold(strings.TrimSpace(os.Getenv("JUMAI_ALLOW_LOCAL_URLS")), "true")
}

// IsForbiddenOutboundIP reports whether ip is loopback, unspecified, link-local, or 0.0.0.0/8.
func IsForbiddenOutboundIP(ip net.IP) bool {
	if ip == nil {
		return false
	}
	if ip.IsLoopback() || ip.IsUnspecified() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() {
		return true
	}
	if v4 := ip.To4(); v4 != nil && v4[0] == 0 {
		return true
	}
	return false
}

// IsLocalOrPrivateHost reports whether rawURL points at a localhost, .local, loopback, private, or link-local host.
func IsLocalOrPrivateHost(rawURL string) bool {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if host == "" || host == "localhost" || strings.HasSuffix(host, ".local") {
		return true
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return false
	}
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast()
}

// ValidateSafeExternalURL verifies http(s) scheme and blocks loopback, Docker host-gateway,
// and link-local/cloud-metadata SSRF targets unless JUMAI_ALLOW_LOCAL_URLS=true.
func ValidateSafeExternalURL(raw string) (string, error) {
	clean := strings.TrimSpace(raw)
	if clean == "" {
		return "", nil
	}
	u, err := url.Parse(clean)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || strings.TrimSpace(u.Host) == "" {
		return "", fmt.Errorf("%w: 地址格式无效，需为以 http:// 或 https:// 开头的完整 URL", ErrUnsafeURL)
	}
	if AllowLocalOutboundURLs() {
		return clean, nil
	}
	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	if host == "localhost" ||
		strings.HasSuffix(host, ".localhost") ||
		host == "host.docker.internal" ||
		host == "gateway.docker.internal" ||
		host == "metadata.google.internal" {
		return "", fmt.Errorf("%w: 安全策略禁止访问本机环回或宿主机内部地址 (%s)", ErrUnsafeURL, host)
	}
	if ip := net.ParseIP(host); ip != nil && IsForbiddenOutboundIP(ip) {
		return "", fmt.Errorf("%w: 安全策略禁止访问环回或链路本地元数据地址 (%s)", ErrUnsafeURL, host)
	}
	return clean, nil
}

// NewSafeExternalHTTPClient builds an HTTP client whose DialContext and CheckRedirect block
// loopback/link-local SSRF and DNS rebinding.
func NewSafeExternalHTTPClient(timeout time.Duration, customRT http.RoundTripper) *http.Client {
	if timeout <= 0 {
		timeout = 8 * time.Second
	}
	checkRedirect := func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return fmt.Errorf("%w: 重定向次数过多", ErrUnsafeURL)
		}
		if _, err := ValidateSafeExternalURL(req.URL.String()); err != nil {
			return err
		}
		return nil
	}
	if customRT != nil {
		return &http.Client{
			Timeout:       timeout,
			Transport:     customRT,
			CheckRedirect: checkRedirect,
		}
	}
	dialer := &net.Dialer{
		Timeout:   5 * time.Second,
		KeepAlive: 30 * time.Second,
	}
	return &http.Client{
		Timeout:       timeout,
		CheckRedirect: checkRedirect,
		Transport: &http.Transport{
			Proxy: http.ProxyFromEnvironment,
			DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
				if AllowLocalOutboundURLs() {
					return dialer.DialContext(ctx, network, addr)
				}
				host, port, err := net.SplitHostPort(addr)
				if err != nil {
					return nil, err
				}
				ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
				if err != nil {
					return nil, err
				}
				for _, ipAddr := range ips {
					if IsForbiddenOutboundIP(ipAddr.IP) {
						return nil, fmt.Errorf("%w: 目标域名解析到了受保护的内部地址 (%s)", ErrUnsafeURL, ipAddr.IP.String())
					}
				}
				if len(ips) == 0 {
					return nil, fmt.Errorf("无法解析目标主机 %s", host)
				}
				return dialer.DialContext(ctx, network, net.JoinHostPort(ips[0].IP.String(), port))
			},
			TLSHandshakeTimeout:   6 * time.Second,
			ResponseHeaderTimeout: timeout,
		},
	}
}
