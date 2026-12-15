// Copyright (c) 2026 <Alptekin Sünnetci - https://alptekin.sunnetci.net>

package testutil

import (
	"io"
	"net"
	"sync"
	"testing"
)

// TCPProxy forwards one address to another and can drop everything at once,
// like a server that crashed or a network that went away.
type TCPProxy struct {
	ln    net.Listener
	mu    sync.Mutex
	conns []net.Conn
}

// StartProxy forwards a free local port to target until Kill or the end of the test.
func StartProxy(t *testing.T, target string) *TCPProxy {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := &TCPProxy{ln: ln}
	t.Cleanup(p.Kill)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			s, err := net.Dial("tcp", target)
			if err != nil {
				c.Close()
				continue
			}
			p.mu.Lock()
			p.conns = append(p.conns, c, s)
			p.mu.Unlock()
			go func() { io.Copy(s, c); s.Close() }()
			go func() { io.Copy(c, s); c.Close() }()
		}
	}()
	return p
}

// Addr is the proxy's listening address.
func (p *TCPProxy) Addr() string { return p.ln.Addr().String() }

// Kill stops listening and drops every connection.
func (p *TCPProxy) Kill() {
	p.ln.Close()
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, c := range p.conns {
		c.Close()
	}
}
