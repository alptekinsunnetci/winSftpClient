// Copyright (c) 2026 <Alptekin Sünnetci - https://alptekin.sunnetci.net>

package remote

import (
	"context"
	"testing"

	"github.com/alptekinsunnetci/winSftpClient/internal/testutil"
	"golang.org/x/crypto/ssh"
)

// sshConfig is the configuration for logging in to an SFTP test server.
func sshConfig(ts *testutil.SFTPServer) Config {
	host, port := ts.HostPort()
	return Config{Host: host, Port: port, User: testutil.User, AuthType: AuthPassword, Password: testutil.Password}
}

// dialInsecure connects to an SFTP test server without checking its key.
func dialInsecure(t *testing.T, ts *testutil.SFTPServer) *SSHConn {
	t.Helper()
	c, err := DialSSH(context.Background(), sshConfig(ts), DialOptions{HostKeyCallback: ssh.InsecureIgnoreHostKey()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

// ftpConfig is the configuration for logging in to an FTP test server.
func ftpConfig(d *testutil.FTPServer, proto string) Config {
	host, port := d.HostPort()
	return Config{Protocol: proto, Host: host, Port: port, User: testutil.User, Password: testutil.Password}
}

// openFTP connects to an FTP test server.
func openFTP(t *testing.T, cfg Config, decide CertDecider) FS {
	t.Helper()
	rfs, err := Open(context.Background(), cfg, DialOptions{CertDecider: decide})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { rfs.Close() })
	return rfs
}
