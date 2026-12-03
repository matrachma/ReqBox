package executor

import (
	"bufio"
	"context"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// NewResolver returns the DNS resolver used for outbound requests.
//
// Statically linked Go binaries on Android have no /etc/resolv.conf, so the
// pure-Go resolver would fall back to 127.0.0.1:53 and fail. In that case we
// read Termux's $PREFIX/etc/resolv.conf, falling back to public resolvers.
// An explicit override ("host" or "host:port") always wins.
func NewResolver(override string) *net.Resolver {
	servers := []string{}
	if override != "" {
		for _, s := range strings.Split(override, ",") {
			if s = strings.TrimSpace(s); s != "" {
				servers = append(servers, withPort(s))
			}
		}
	} else {
		if _, err := os.Stat("/etc/resolv.conf"); err == nil {
			return net.DefaultResolver
		}
		prefix := os.Getenv("PREFIX")
		if prefix == "" {
			prefix = "/data/data/com.termux/files/usr"
		}
		servers = readNameservers(filepath.Join(prefix, "etc", "resolv.conf"))
		if len(servers) == 0 {
			servers = []string{"1.1.1.1:53", "8.8.8.8:53"}
		}
	}
	if len(servers) == 0 {
		return net.DefaultResolver
	}
	return &net.Resolver{
		PreferGo: true,
		Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
			d := net.Dialer{Timeout: 5 * time.Second}
			var lastErr error
			for _, s := range servers {
				c, err := d.DialContext(ctx, network, s)
				if err == nil {
					return c, nil
				}
				lastErr = err
			}
			return nil, lastErr
		},
	}
}

func withPort(s string) string {
	if _, _, err := net.SplitHostPort(s); err == nil {
		return s
	}
	return net.JoinHostPort(strings.Trim(s, "[]"), "53")
}

func readNameservers(path string) []string {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) >= 2 && fields[0] == "nameserver" {
			out = append(out, withPort(fields[1]))
		}
	}
	return out
}
