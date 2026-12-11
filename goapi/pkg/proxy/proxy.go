// Package proxy mirrors python/src/camoufox/ip.py: a small proxy
// dataclass plus a helper to resolve the visible egress IP and
// timezone through that proxy.
package proxy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/lang315/camoufox/goapi/internal/errs"
)

// Proxy describes an outbound HTTP/SOCKS proxy. Server is the only
// required field; Username/Password override credentials embedded in
// the URL.
type Proxy struct {
	Server   string
	Username string
	Password string
	Bypass   string // comma-separated hosts that should bypass the proxy
}

// URL builds a fully-qualified URL ("scheme://user:pass@host:port")
// suitable for net/url and net/http.
func (p Proxy) URL() (*url.URL, error) {
	if p.Server == "" {
		return nil, errs.Tag(errs.InvalidProxy, errors.New("proxy: empty server"))
	}
	raw := p.Server
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil, errs.Tag(errs.InvalidProxy, fmt.Errorf("proxy: parse %q: %w", p.Server, err))
	}
	if p.Username != "" {
		if p.Password != "" {
			u.User = url.UserPassword(p.Username, p.Password)
		} else {
			u.User = url.User(p.Username)
		}
	}
	return u, nil
}

// HTTPClient returns a *http.Client routed through the proxy.
// timeout caps the entire request including connect+TLS.
func (p Proxy) HTTPClient(timeout time.Duration) (*http.Client, error) {
	u, err := p.URL()
	if err != nil {
		return nil, err
	}
	tr := &http.Transport{
		Proxy:                 http.ProxyURL(u),
		DialContext:           (&net.Dialer{Timeout: timeout}).DialContext,
		TLSHandshakeTimeout:   timeout,
		ResponseHeaderTimeout: timeout,
	}
	return &http.Client{Transport: tr, Timeout: timeout}, nil
}

// GeoInfo is the subset of ip-api.com's JSON response we care about.
type GeoInfo struct {
	IP         string  `json:"query"`
	Timezone   string  `json:"timezone"`
	Country    string  `json:"country"`
	CountryISO string  `json:"countryCode"`
	Region     string  `json:"regionName"`
	City       string  `json:"city"`
	Latitude   float64 `json:"lat"`
	Longitude  float64 `json:"lon"`
	ISP        string  `json:"isp"`
	Status     string  `json:"status"`
	Message    string  `json:"message,omitempty"`
}

// ErrUnknownLocation is ip-api.com answering that it cannot place the address
// (a reserved range, an invalid query).
var ErrUnknownLocation = errs.Tag(errs.UnknownIPLocation, errors.New("proxy: ip-api error"))

const ipAPIFields = "?fields=status,message,country,countryCode,regionName,city,lat,lon,timezone,isp,query"

// Resolve queries ip-api.com through the proxy and returns the public
// IP plus geolocation/timezone. Pass a nil Proxy to use the direct
// internet path.
func Resolve(ctx context.Context, p *Proxy, timeout time.Duration) (*GeoInfo, error) {
	var client *http.Client
	if p == nil {
		client = &http.Client{Timeout: timeout}
	} else {
		c, err := p.HTTPClient(timeout)
		if err != nil {
			return nil, err
		}
		client = c
	}
	return lookup(ctx, client, "http://ip-api.com/json/"+ipAPIFields)
}

func lookup(ctx context.Context, client *http.Client, endpoint string) (*GeoInfo, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, errs.Tag(errs.InvalidIP, fmt.Errorf("proxy: resolve: %w", err))
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, errs.Tag(errs.InvalidIP, fmt.Errorf("proxy: resolve: status %d", resp.StatusCode))
	}
	var info GeoInfo
	if err := json.NewDecoder(resp.Body).Decode(&info); err != nil {
		return nil, errs.Tag(errs.InvalidIP, fmt.Errorf("proxy: decode: %w", err))
	}
	if info.Status != "success" {
		return nil, fmt.Errorf("%w: %s", ErrUnknownLocation, info.Message)
	}
	return &info, nil
}

// PublicIPv6 is this host's public IPv6 address, or "" when it has none it can
// reach the internet from, as python/src/camoufox/ip.py public_ipv6 finds it:
// both hosts have AAAA records only, so an answer proves the route.
func PublicIPv6(ctx context.Context, timeout time.Duration) string {
	client := &http.Client{Timeout: timeout}
	for _, endpoint := range []string{"https://api6.ipify.org", "https://v6.ident.me"} {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			continue
		}
		resp, err := client.Do(req)
		if err != nil {
			continue
		}
		body, err := io.ReadAll(io.LimitReader(resp.Body, 64))
		resp.Body.Close()
		if err != nil || resp.StatusCode != http.StatusOK {
			continue
		}
		if ip := net.ParseIP(strings.TrimSpace(string(body))); ip != nil && ip.To4() == nil {
			return ip.String()
		}
	}
	return ""
}

// SplitHostPort returns the host and port from a proxy URL ready to be
// passed to Browser.setBrowserProxy / setContextProxy.
func SplitHostPort(u *url.URL) (host string, port int, err error) {
	h, ps, err := net.SplitHostPort(u.Host)
	if err != nil {
		return "", 0, errs.Tag(errs.InvalidProxy, err)
	}
	var p int
	if _, err := fmt.Sscanf(ps, "%d", &p); err != nil {
		return "", 0, errs.Tag(errs.InvalidProxy, fmt.Errorf("proxy: bad port %q: %w", ps, err))
	}
	return h, p, nil
}

// Scheme returns the proxy type expected by the Juggler protocol:
// "http", "https", "socks", or "socks4".
func Scheme(u *url.URL) string {
	s := strings.ToLower(u.Scheme)
	switch s {
	case "socks5", "socks5h", "socks":
		return "socks"
	case "socks4", "socks4a":
		return "socks4"
	case "https":
		return "https"
	default:
		return "http"
	}
}

// ipHosts are python/src/camoufox/ip.py public_ip's hosts, in its order.
var ipHosts = []string{
	"https://api.ipify.org",
	"https://checkip.amazonaws.com",
	"https://ipinfo.io/ip",
	"https://icanhazip.com",
	"https://ifconfig.co/ip",
	"https://ipecho.net/plain",
}

// publicIPs keeps each answer by proxy URL ("" for none), as public_ip's lru_cache does.
var publicIPs sync.Map

// PublicIP is the address the internet sees this host at, through p when it is
// set, as ip.py public_ip finds it: the first host that answers with an IP.
// An answer is kept for the life of the process; a failure is not.
func PublicIP(ctx context.Context, p *Proxy, timeout time.Duration) (string, error) {
	key := ""
	client := &http.Client{Timeout: timeout}
	if p != nil {
		u, err := p.URL()
		if err != nil {
			return "", err
		}
		key = u.String()
		if client, err = p.HTTPClient(timeout); err != nil {
			return "", err
		}
	}
	if ip, ok := publicIPs.Load(key); ok {
		return ip.(string), nil
	}
	var last error
	for _, endpoint := range ipHosts {
		ip, err := fetchIP(ctx, client, endpoint)
		if err == nil {
			publicIPs.Store(key, ip)
			return ip, nil
		}
		last = err
	}
	return "", errs.Tag(errs.InvalidIP, fmt.Errorf("proxy: failed to get IP address: %w", last))
}

func fetchIP(ctx context.Context, client *http.Client, endpoint string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", err
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("%s: status %d", endpoint, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 64))
	if err != nil {
		return "", err
	}
	ip := strings.TrimSpace(string(body))
	if net.ParseIP(ip) == nil {
		return "", fmt.Errorf("%s: %q is not an IP address", endpoint, ip)
	}
	return ip, nil
}
