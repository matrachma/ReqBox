package executor

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"strconv"
	"time"
)

// socksError is a SOCKS5 proxy failure, reported verbatim to the user.
type socksError struct{ msg string }

func (e *socksError) Error() string { return "proxy error: SOCKS5 " + e.msg }

func socksErrorf(format string, args ...any) error {
	return &socksError{msg: fmt.Sprintf(format, args...)}
}

// socksDialer dials through a SOCKS5 proxy (RFC 1928, with RFC 1929
// username/password auth). With remoteDNS (socks5h) the target hostname is
// sent to the proxy; otherwise (socks5) it is resolved locally first.
//
// Go's transport treats socks5 like socks5h, so this small client exists to
// honour the local-DNS variant and to report handshake failures clearly.
type socksDialer struct {
	proxy     *url.URL
	dialer    *net.Dialer
	resolver  *net.Resolver
	remoteDNS bool
}

var socksReplies = map[byte]string{
	1: "general failure",
	2: "connection not allowed by ruleset",
	3: "network unreachable",
	4: "host unreachable",
	5: "connection refused by target",
	6: "TTL expired",
	7: "command not supported",
	8: "address type not supported",
}

func (d *socksDialer) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	proxyAddr := d.proxy.Host
	if d.proxy.Port() == "" {
		proxyAddr = net.JoinHostPort(d.proxy.Hostname(), "1080")
	}
	host, portStr, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	port, err := strconv.Atoi(portStr)
	if err != nil {
		return nil, fmt.Errorf("bad port in %q", addr)
	}
	if !d.remoteDNS && net.ParseIP(host) == nil {
		ips, err := d.resolver.LookupIPAddr(ctx, host)
		if err != nil {
			return nil, err
		}
		if len(ips) == 0 {
			return nil, &net.DNSError{Err: "no addresses", Name: host}
		}
		host = ips[0].IP.String()
		for _, ip := range ips {
			if ip.IP.To4() != nil {
				host = ip.IP.String()
				break
			}
		}
	}

	conn, err := d.dialer.DialContext(ctx, "tcp", proxyAddr)
	if err != nil {
		var opErr *net.OpError
		if errors.As(err, &opErr) {
			err = opErr.Err
		}
		return nil, socksErrorf("cannot connect to proxy %s: %v", proxyAddr, err)
	}
	if dl, ok := ctx.Deadline(); ok {
		conn.SetDeadline(dl)
	}
	if err := d.handshake(conn, host, port); err != nil {
		conn.Close()
		return nil, err
	}
	conn.SetDeadline(time.Time{})
	return conn, nil
}

func (d *socksDialer) handshake(conn net.Conn, host string, port int) error {
	user := d.proxy.User.Username()
	pass, _ := d.proxy.User.Password()
	hasAuth := d.proxy.User != nil && (user != "" || pass != "")

	methods := []byte{0x00}
	if hasAuth {
		methods = []byte{0x00, 0x02}
	}
	if _, err := conn.Write(append([]byte{0x05, byte(len(methods))}, methods...)); err != nil {
		return socksErrorf("handshake failed: %v", err)
	}
	var sel [2]byte
	if _, err := io.ReadFull(conn, sel[:]); err != nil {
		return socksErrorf("handshake failed: %v", readErr(err))
	}
	if sel[0] != 0x05 {
		return socksErrorf("handshake failed: not a SOCKS5 proxy")
	}
	switch sel[1] {
	case 0x00:
	case 0x02:
		if len(user) > 255 || len(pass) > 255 {
			return socksErrorf("username or password too long")
		}
		req := []byte{0x01, byte(len(user))}
		req = append(req, user...)
		req = append(req, byte(len(pass)))
		req = append(req, pass...)
		if _, err := conn.Write(req); err != nil {
			return socksErrorf("authentication failed: %v", err)
		}
		var st [2]byte
		if _, err := io.ReadFull(conn, st[:]); err != nil {
			return socksErrorf("authentication failed: %v", readErr(err))
		}
		if st[1] != 0x00 {
			return socksErrorf("proxy rejected the username/password")
		}
	case 0xFF:
		if hasAuth {
			return socksErrorf("proxy accepted none of the offered authentication methods")
		}
		return socksErrorf("proxy requires authentication (set a username and password)")
	default:
		return socksErrorf("proxy chose unsupported authentication method %d", sel[1])
	}

	req := []byte{0x05, 0x01, 0x00}
	if ip := net.ParseIP(host); ip != nil {
		if ip4 := ip.To4(); ip4 != nil {
			req = append(req, 0x01)
			req = append(req, ip4...)
		} else {
			req = append(req, 0x04)
			req = append(req, ip.To16()...)
		}
	} else {
		if len(host) > 255 {
			return socksErrorf("hostname too long")
		}
		req = append(req, 0x03, byte(len(host)))
		req = append(req, host...)
	}
	req = append(req, byte(port>>8), byte(port))
	if _, err := conn.Write(req); err != nil {
		return socksErrorf("connect request failed: %v", err)
	}
	var hdr [4]byte
	if _, err := io.ReadFull(conn, hdr[:]); err != nil {
		return socksErrorf("connect request failed: %v", readErr(err))
	}
	if hdr[1] != 0x00 {
		msg, ok := socksReplies[hdr[1]]
		if !ok {
			msg = fmt.Sprintf("error code %d", hdr[1])
		}
		return socksErrorf("proxy could not reach %s: %s", net.JoinHostPort(host, strconv.Itoa(port)), msg)
	}
	var skip int
	switch hdr[3] {
	case 0x01:
		skip = 4
	case 0x04:
		skip = 16
	case 0x03:
		var l [1]byte
		if _, err := io.ReadFull(conn, l[:]); err != nil {
			return socksErrorf("connect reply truncated: %v", readErr(err))
		}
		skip = int(l[0])
	default:
		return socksErrorf("connect reply has unknown address type %d", hdr[3])
	}
	if _, err := io.ReadFull(conn, make([]byte, skip+2)); err != nil {
		return socksErrorf("connect reply truncated: %v", readErr(err))
	}
	return nil
}

func readErr(err error) error {
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return errors.New("proxy closed the connection")
	}
	return err
}
