package main

import (
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
)

// Check the numeric destination at socket creation, after DNS. Keep outbound
// clients separate and never use environment proxies or redirects.
var special = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"), netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("192.88.99.0/24"), netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"), netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"), netip.MustParsePrefix("2001::/23"),
	netip.MustParsePrefix("2001:db8::/32"), netip.MustParsePrefix("2002::/16"),
	netip.MustParsePrefix("3fff::/20"),
}
var globalV6 = netip.MustParsePrefix("2000::/3")

func public(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.Zone() != "" || (ip.Is6() && !globalV6.Contains(ip)) {
		return false
	}
	for _, p := range special {
		if p.Contains(ip) {
			return false
		}
	}
	return true
}

func dialGuard(_, addr string, _ syscall.RawConn) error {
	a, err := netip.ParseAddrPort(addr)
	if err != nil || !public(a.Addr()) {
		return errors.New("destination blocked")
	}
	return nil
}

func transportFor(s source) (*http.Transport, string, error) {
	u, err := url.Parse(s.URL)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.ForceQuery || u.RawQuery != "" || strings.Contains(s.URL, "#") || (u.Port() != "" && u.Port() != "443") {
		return nil, "", errors.New("use a public HTTPS endpoint on port 443 without userinfo, query or fragment")
	}
	if ip, e := netip.ParseAddr(u.Hostname()); e == nil && !public(ip) {
		return nil, "", errors.New("destination blocked")
	}
	token := ""
	if s.TokenEnv != "" {
		if !envName.MatchString(s.TokenEnv) || s.TokenEnv == "LATCHWAY_TOKEN" {
			return nil, "", errors.New("invalid or reserved tokenEnv")
		}
		token = os.Getenv(s.TokenEnv)
		if token == "" || strings.ContainsAny(token, " \t\r\n") {
			return nil, "", errors.New("missing or invalid upstream token")
		}
	}
	dialer := net.Dialer{Timeout: 5 * time.Second, Control: dialGuard}
	return &http.Transport{DialContext: dialer.DialContext, ForceAttemptHTTP2: true,
		TLSHandshakeTimeout: 5 * time.Second, ResponseHeaderTimeout: 15 * time.Second,
		MaxResponseHeaderBytes: 32 << 10, IdleConnTimeout: 60 * time.Second, MaxConnsPerHost: 4}, token, nil
}

type outbound struct {
	base   http.RoundTripper
	token  string
	status atomic.Int32
}

func (o *outbound) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Del("Authorization")
	if o.token != "" {
		r.Header.Set("Authorization", "Bearer "+o.token)
	}
	resp, err := o.base.RoundTrip(r)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 300 {
		o.status.Store(int32(resp.StatusCode))
	}
	if resp.ContentLength > maxResponse {
		resp.Body.Close()
		o.status.Store(413)
		return nil, errors.New("upstream response too large")
	}
	resp.Body = &boundedBody{resp.Body, maxResponse, &o.status}
	return resp, nil
}

type boundedBody struct {
	io.ReadCloser
	left   int
	status *atomic.Int32
}

func (b *boundedBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p[:min(len(p), b.left+1)])
	if n > b.left {
		b.status.Store(413)
		return 0, errors.New("upstream response too large")
	}
	b.left -= n
	return n, err
}
