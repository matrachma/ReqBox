package executor

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	socksVersion = 0x05

	socksAuthNone     = 0x00
	socksAuthPassword = 0x02
	socksAuthNoAccept = 0xFF

	socksUserPassVersion = 0x01

	socksCmdConnect = 0x01

	socksAtypIPv4   = 0x01
	socksAtypDomain = 0x03
	socksAtypIPv6   = 0x04
)

type socks5Dialer struct {
	proxyAddr string
	remoteDNS bool
	hasAuth   bool
	username  string
	password  string
	dialer    *net.Dialer
	resolver  *net.Resolver
}

func newSOCKS5Dialer(proxyURL *url.URL, remoteDNS bool, dialer *net.Dialer, resolver *net.Resolver) (*socks5Dialer, error) {
	if proxyURL == nil {
		return nil, errors.New("proxy URL is required")
	}
	host := proxyURL.Hostname()
	if host == "" {
		return nil, errors.New("SOCKS5 proxy URL is missing host")
	}
	port := proxyURL.Port()
	if port == "" {
		port = "1080"
	}
	if resolver == nil {
		resolver = net.DefaultResolver
	}
	d := &socks5Dialer{
		proxyAddr: net.JoinHostPort(host, port),
		remoteDNS: remoteDNS,
		dialer:    dialer,
		resolver:  resolver,
	}
	if proxyURL.User != nil {
		d.hasAuth = true
		d.username = proxyURL.User.Username()
		d.password, _ = proxyURL.User.Password()
		if len(d.username) > 255 || len(d.password) > 255 {
			return nil, errors.New("SOCKS5 username or password exceeds 255 bytes")
		}
	}
	return d, nil
}

func (d *socks5Dialer) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	switch network {
	case "tcp", "tcp4", "tcp6":
	default:
		return nil, fmt.Errorf("SOCKS5 does not support network %q", network)
	}

	host, portStr, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, fmt.Errorf("invalid target address %q: %w", addr, err)
	}
	portNum, err := strconv.Atoi(portStr)
	if err != nil || portNum < 1 || portNum > 65535 {
		return nil, fmt.Errorf("invalid target port %q", portStr)
	}

	atyp, dstAddr, err := d.resolveTarget(ctx, network, host)
	if err != nil {
		return nil, err
	}

	conn, err := d.dialer.DialContext(ctx, "tcp", d.proxyAddr)
	if err != nil {
		return nil, err
	}

	if err := d.handshake(ctx, conn, atyp, dstAddr, uint16(portNum), addr); err != nil {
		conn.Close()
		return nil, err
	}
	return conn, nil
}

func (d *socks5Dialer) resolveTarget(ctx context.Context, network, host string) (byte, []byte, error) {
	if ip, err := netip.ParseAddr(host); err == nil {
		return encodeIPAddr(ip)
	}
	if d.remoteDNS {
		if len(host) > 255 {
			return 0, nil, fmt.Errorf("target hostname %q exceeds 255 bytes", host)
		}
		buf := make([]byte, 1+len(host))
		buf[0] = byte(len(host))
		copy(buf[1:], host)
		return socksAtypDomain, buf, nil
	}

	ipNet := "ip"
	switch network {
	case "tcp4":
		ipNet = "ip4"
	case "tcp6":
		ipNet = "ip6"
	}
	ips, err := d.resolver.LookupNetIP(ctx, ipNet, host)
	if err != nil {
		return 0, nil, err
	}
	if len(ips) == 0 {
		return 0, nil, fmt.Errorf("DNS lookup failed for %s: no addresses found", host)
	}
	return encodeIPAddr(ips[0])
}

func encodeIPAddr(ip netip.Addr) (byte, []byte, error) {
	ip = ip.Unmap()
	if ip.Is4() {
		a4 := ip.As4()
		return socksAtypIPv4, a4[:], nil
	}
	a16 := ip.As16()
	return socksAtypIPv6, a16[:], nil
}

func (d *socks5Dialer) handshake(ctx context.Context, conn net.Conn, atyp byte, dstAddr []byte, port uint16, displayAddr string) error {
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
		defer func() { _ = conn.SetDeadline(time.Time{}) }()
	}
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()

	if err := d.negotiateAuth(conn); err != nil {
		return d.wrapContextErr(ctx, err)
	}
	if err := d.sendConnect(conn, atyp, dstAddr, port, displayAddr); err != nil {
		return d.wrapContextErr(ctx, err)
	}
	return nil
}

func (d *socks5Dialer) wrapContextErr(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}

func (d *socks5Dialer) negotiateAuth(conn net.Conn) error {
	var greeting []byte
	if d.hasAuth {
		greeting = []byte{socksVersion, 2, socksAuthNone, socksAuthPassword}
	} else {
		greeting = []byte{socksVersion, 1, socksAuthNone}
	}
	if _, err := conn.Write(greeting); err != nil {
		return fmt.Errorf("SOCKS5 greeting failed: %w", err)
	}

	var reply [2]byte
	if _, err := io.ReadFull(conn, reply[:]); err != nil {
		return fmt.Errorf("SOCKS5 greeting failed: %w", err)
	}
	if reply[0] != socksVersion {
		return fmt.Errorf("SOCKS5 handshake failed: unexpected version %d", reply[0])
	}

	switch reply[1] {
	case socksAuthNone:
		return nil
	case socksAuthPassword:
		if !d.hasAuth {
			return errors.New("SOCKS5 proxy requested username/password authentication")
		}
		return d.authenticatePassword(conn)
	case socksAuthNoAccept:
		return errors.New("SOCKS5 authentication failed: no acceptable authentication methods")
	default:
		return fmt.Errorf("SOCKS5 handshake failed: unsupported auth method 0x%02x", reply[1])
	}
}

func (d *socks5Dialer) authenticatePassword(conn net.Conn) error {
	msg := make([]byte, 0, 3+len(d.username)+len(d.password))
	msg = append(msg, socksUserPassVersion, byte(len(d.username)))
	msg = append(msg, d.username...)
	msg = append(msg, byte(len(d.password)))
	msg = append(msg, d.password...)
	if _, err := conn.Write(msg); err != nil {
		return fmt.Errorf("SOCKS5 authentication failed: %w", err)
	}

	var reply [2]byte
	if _, err := io.ReadFull(conn, reply[:]); err != nil {
		return fmt.Errorf("SOCKS5 authentication failed: %w", err)
	}
	if reply[0] != socksUserPassVersion {
		return fmt.Errorf("SOCKS5 authentication failed: unexpected subnegotiation version %d", reply[0])
	}
	if reply[1] != 0x00 {
		return errors.New("SOCKS5 authentication failed: invalid username or password")
	}
	return nil
}

func (d *socks5Dialer) sendConnect(conn net.Conn, atyp byte, dstAddr []byte, port uint16, displayAddr string) error {
	req := make([]byte, 0, 4+len(dstAddr)+2)
	req = append(req, socksVersion, socksCmdConnect, 0x00, atyp)
	req = append(req, dstAddr...)
	req = binary.BigEndian.AppendUint16(req, port)
	if _, err := conn.Write(req); err != nil {
		return fmt.Errorf("SOCKS5 connect request failed: %w", err)
	}

	var hdr [4]byte
	if _, err := io.ReadFull(conn, hdr[:]); err != nil {
		return fmt.Errorf("SOCKS5 connect failed: %w", err)
	}
	if hdr[0] != socksVersion {
		return fmt.Errorf("SOCKS5 connect failed: unexpected version %d", hdr[0])
	}
	if hdr[1] != 0x00 {
		return fmt.Errorf("SOCKS5 connect to %s failed: %s", displayAddr, socksReplyReason(hdr[1]))
	}

	if err := discardBoundAddr(conn, hdr[3]); err != nil {
		return fmt.Errorf("SOCKS5 connect failed: %w", err)
	}
	return nil
}

func discardBoundAddr(r io.Reader, atyp byte) error {
	var addrLen int
	switch atyp {
	case socksAtypIPv4:
		addrLen = 4
	case socksAtypIPv6:
		addrLen = 16
	case socksAtypDomain:
		var l [1]byte
		if _, err := io.ReadFull(r, l[:]); err != nil {
			return err
		}
		addrLen = int(l[0])
	default:
		return fmt.Errorf("invalid bound address type 0x%02x", atyp)
	}
	if _, err := io.CopyN(io.Discard, r, int64(addrLen+2)); err != nil {
		return err
	}
	return nil
}

func socksReplyReason(code byte) string {
	switch code {
	case 0x01:
		return "general SOCKS server failure"
	case 0x02:
		return "connection not allowed by ruleset"
	case 0x03:
		return "network unreachable"
	case 0x04:
		return "host unreachable"
	case 0x05:
		return "connection refused"
	case 0x06:
		return "TTL expired"
	case 0x07:
		return "command not supported"
	case 0x08:
		return "address type not supported"
	default:
		return fmt.Sprintf("reply code 0x%02x", code)
	}
}

func isSOCKS5Scheme(scheme string) bool {
	s := strings.ToLower(scheme)
	return s == "socks5" || s == "socks5h"
}
