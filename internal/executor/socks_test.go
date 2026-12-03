package executor

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// fakeSOCKS5 is a minimal SOCKS5 server that requires user/pass auth when
// user is set, records the requested target and relays to it.
type fakeSOCKS5 struct {
	ln         net.Listener
	user, pass string
	mu         sync.Mutex
	targets    []string // "ip:<addr>" or "domain:<name>" per CONNECT
}

func newFakeSOCKS5(t *testing.T, user, pass string) *fakeSOCKS5 {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeSOCKS5{ln: ln, user: user, pass: pass}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go f.serve(c)
		}
	}()
	return f
}

func (f *fakeSOCKS5) serve(c net.Conn) {
	defer c.Close()
	buf := make([]byte, 262)
	if _, err := io.ReadFull(c, buf[:2]); err != nil {
		return
	}
	methods := make([]byte, buf[1])
	io.ReadFull(c, methods)
	want := byte(0x00)
	if f.user != "" {
		want = 0x02
	}
	if !strings.ContainsRune(string(methods), rune(want)) {
		c.Write([]byte{5, 0xFF})
		return
	}
	c.Write([]byte{5, want})
	if want == 0x02 {
		io.ReadFull(c, buf[:2])
		u := make([]byte, buf[1])
		io.ReadFull(c, u)
		io.ReadFull(c, buf[:1])
		p := make([]byte, buf[0])
		io.ReadFull(c, p)
		if string(u) != f.user || string(p) != f.pass {
			c.Write([]byte{1, 1})
			return
		}
		c.Write([]byte{1, 0})
	}
	io.ReadFull(c, buf[:4])
	var host, rec string
	switch buf[3] {
	case 1:
		io.ReadFull(c, buf[:4])
		host = net.IP(buf[:4]).String()
		rec = "ip:" + host
	case 3:
		io.ReadFull(c, buf[:1])
		name := make([]byte, buf[0])
		io.ReadFull(c, name)
		host = string(name)
		rec = "domain:" + host
	default:
		return
	}
	io.ReadFull(c, buf[:2])
	port := int(buf[0])<<8 | int(buf[1])
	f.mu.Lock()
	f.targets = append(f.targets, rec)
	f.mu.Unlock()
	up, err := net.Dial("tcp", net.JoinHostPort(host, strconv.Itoa(port)))
	if err != nil {
		c.Write([]byte{5, 5, 0, 1, 0, 0, 0, 0, 0, 0})
		return
	}
	defer up.Close()
	c.Write([]byte{5, 0, 0, 1, 127, 0, 0, 1, 0, 0})
	go io.Copy(up, c)
	io.Copy(c, up)
}

func (f *fakeSOCKS5) seen() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.targets...)
}

func TestSOCKS5Proxy(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "hello via "+r.Host)
	}))
	defer target.Close()
	_, port, _ := net.SplitHostPort(strings.TrimPrefix(target.URL, "http://"))
	targetURL := "http://localhost:" + port + "/x"

	exec := func(proxy string) (*Response, error) {
		u, _ := url.Parse(proxy)
		reg := NewRegistry()
		reg.Register(NewHTTPExecutor(nil))
		return reg.Execute(context.Background(), &Request{Spec: newSpec("GET", targetURL), Proxy: Proxy{Mode: ProxyFixed, URL: u}})
	}

	t.Run("socks5 resolves locally", func(t *testing.T) {
		f := newFakeSOCKS5(t, "", "")
		resp, err := exec("socks5://" + f.ln.Addr().String())
		if err != nil || resp.Status != 200 || !strings.Contains(resp.Body, "hello") {
			t.Fatalf("resp=%+v err=%v", resp, err)
		}
		if got := f.seen(); len(got) != 1 || !strings.HasPrefix(got[0], "ip:") {
			t.Fatalf("socks5 should send an IP, proxy saw %v", got)
		}
	})

	t.Run("socks5h resolves at the proxy, with auth", func(t *testing.T) {
		f := newFakeSOCKS5(t, "ann", "s3cret")
		resp, err := exec("socks5h://ann:s3cret@" + f.ln.Addr().String())
		if err != nil || resp.Status != 200 {
			t.Fatalf("resp=%+v err=%v", resp, err)
		}
		if got := f.seen(); len(got) != 1 || got[0] != "domain:localhost" {
			t.Fatalf("socks5h should send the hostname, proxy saw %v", got)
		}
	})

	t.Run("bad credentials are a clear error", func(t *testing.T) {
		f := newFakeSOCKS5(t, "ann", "s3cret")
		_, err := exec("socks5h://ann:wrong@" + f.ln.Addr().String())
		if err == nil || !strings.Contains(err.Error(), "rejected the username/password") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("unreachable proxy", func(t *testing.T) {
		_, err := exec("socks5://127.0.0.1:1")
		if err == nil || !strings.Contains(err.Error(), "proxy error") {
			t.Fatalf("err = %v", err)
		}
	})
}
