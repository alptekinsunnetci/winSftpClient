// Copyright (c) 2026 <Alptekin Sünnetci - https://alptekin.sunnetci.net>

// Package testutil provides in-process SFTP and FTP/FTPS servers and file
// tree helpers for tests. It does not depend on the application's packages,
// so that any of them can use it in their tests.
package testutil

import (
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"net"
	"strconv"
	"testing"

	"github.com/pkg/sftp"
	"github.com/spf13/afero"
	"golang.org/x/crypto/ssh"
)

// Test credentials accepted by the servers.
const (
	User     = "test"
	Password = "secret"
)

// SFTPServer is an in-process SSH server with the sftp subsystem, serving
// a directory as its working directory, and a simulated shell (see Shell)
// on the same directory.
type SFTPServer struct {
	Addr   string
	Root   string
	Signer ssh.Signer
	// KeepChannelOpen mimics a server (or dead network) that never closes
	// the SFTP channel after the client hangs up.
	KeepChannelOpen bool

	ln net.Listener
}

// StartSFTPServer serves root on addr (a free port when empty) with the
// given host key (a new one when nil) until the test ends.
func StartSFTPServer(t *testing.T, root string, signer ssh.Signer, addr string) *SFTPServer {
	t.Helper()
	if signer == nil {
		_, priv, _ := ed25519.GenerateKey(rand.Reader)
		var err error
		if signer, err = ssh.NewSignerFromKey(priv); err != nil {
			t.Fatal(err)
		}
	}
	cfg := &ssh.ServerConfig{
		PasswordCallback: func(c ssh.ConnMetadata, pass []byte) (*ssh.Permissions, error) {
			if c.User() == User && string(pass) == Password {
				return nil, nil
			}
			return nil, errors.New("denied")
		},
	}
	cfg.AddHostKey(signer)
	if addr == "" {
		addr = "127.0.0.1:0"
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	ts := &SFTPServer{Addr: ln.Addr().String(), Root: root, ln: ln, Signer: signer}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			nc, err := ln.Accept()
			if err != nil {
				return
			}
			go ts.serve(nc, cfg)
		}
	}()
	return ts
}

// HostPort splits Addr.
func (ts *SFTPServer) HostPort() (string, int) {
	return splitAddr(ts.Addr)
}

// ShellHost is the host name the simulated shell of the test server shows.
const ShellHost = "testhost"

func (ts *SFTPServer) serve(nc net.Conn, cfg *ssh.ServerConfig) {
	defer nc.Close()
	_, chans, reqs, err := ssh.NewServerConn(nc, cfg)
	if err != nil {
		return
	}
	go ssh.DiscardRequests(reqs)
	shell := &Shell{FS: afero.NewBasePathFs(afero.NewOsFs(), ts.Root), User: User, Host: ShellHost, Home: "/"}
	for nch := range chans {
		if nch.ChannelType() != "session" {
			nch.Reject(ssh.UnknownChannelType, "")
			continue
		}
		ch, in, err := nch.Accept()
		if err != nil {
			return
		}
		go shell.ServeSession(ch, in, ts.serveSFTP)
	}
}

func (ts *SFTPServer) serveSFTP(ch ssh.Channel) {
	srv, err := sftp.NewServer(ch, sftp.WithServerWorkingDirectory(ts.Root))
	if err != nil {
		return
	}
	srv.Serve()
	if ts.KeepChannelOpen {
		select {} // never answer the close
	}
	srv.Close()
}

func splitAddr(addr string) (string, int) {
	host, port, _ := net.SplitHostPort(addr)
	p, _ := strconv.Atoi(port)
	return host, p
}

// Stop closes the listener; open sessions keep running.
func (ts *SFTPServer) Stop() { ts.ln.Close() }
