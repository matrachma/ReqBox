package executor

import (
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"strings"
)

// ProxyFromEnv resolves the proxy URL for req from HTTP_PROXY / HTTPS_PROXY /
// NO_PROXY (and lowercase variants) on each call so runtime or test env changes
// take effect immediately, unlike net/http.ProxyFromEnvironment's once-cached config.
func ProxyFromEnv(req *http.Request) (*url.URL, error) {
	if req == nil || req.URL == nil {
		return nil, nil
	}
	var raw string
	switch strings.ToLower(req.URL.Scheme) {
	case "https":
		raw = getEnvAny("HTTPS_PROXY", "https_proxy")
	case "http":
		raw = getEnvAny("HTTP_PROXY", "http_proxy")
	}
	if raw == "" {
		return nil, nil
	}
	proxyURL, err := parseEnvProxy(raw)
	if err != nil || proxyURL == nil {
		return nil, err
	}
	if !shouldProxyEnv(req.URL, getEnvAny("NO_PROXY", "no_proxy")) {
		return nil, nil
	}
	return proxyURL, nil
}

func getEnvAny(names ...string) string {
	for _, n := range names {
		if v := os.Getenv(n); v != "" {
			return v
		}
	}
	return ""
}

func parseEnvProxy(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		if u2, err2 := url.Parse("http://" + raw); err2 == nil {
			return u2, nil
		}
	}
	if err != nil {
		return nil, fmt.Errorf("invalid proxy address %q: %w", raw, err)
	}
	return u, nil
}

func shouldProxyEnv(u *url.URL, noProxy string) bool {
	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	if host == "" {
		return true
	}
	if host == "localhost" {
		return false
	}
	var ip net.IP
	if nip, err := netip.ParseAddr(host); err == nil {
		ip = net.IP(nip.AsSlice())
		if ip.IsLoopback() {
			return false
		}
	}
	port := u.Port()
	if port == "" {
		switch strings.ToLower(u.Scheme) {
		case "http":
			port = "80"
		case "https":
			port = "443"
		}
	}
	for _, entry := range strings.Split(noProxy, ",") {
		p := strings.ToLower(strings.TrimSpace(entry))
		if p == "" {
			continue
		}
		if p == "*" {
			return false
		}
		if _, pnet, err := net.ParseCIDR(p); err == nil {
			if ip != nil && pnet.Contains(ip) {
				return false
			}
			continue
		}
		phost, pport := splitNoProxyHostPort(p)
		if phost == "" {
			continue
		}
		if pip := net.ParseIP(phost); pip != nil {
			if ip != nil && pip.Equal(ip) && (pport == "" || pport == port) {
				return false
			}
			continue
		}
		if ip != nil {
			continue
		}
		if strings.HasPrefix(phost, "*.") {
			phost = phost[1:]
		}
		matchHost := false
		if phost[0] != '.' {
			matchHost = true
			phost = "." + phost
		}
		if (strings.HasSuffix(host, phost) || (matchHost && host == phost[1:])) && (pport == "" || pport == port) {
			return false
		}
	}
	return true
}

func splitNoProxyHostPort(p string) (host, port string) {
	if h, prt, err := net.SplitHostPort(p); err == nil {
		if strings.HasPrefix(h, "[") && strings.HasSuffix(h, "]") {
			h = h[1 : len(h)-1]
		}
		return h, prt
	}
	return p, ""
}
