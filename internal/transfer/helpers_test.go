// Copyright (c) 2026 <Alptekin Sünnetci - https://alptekin.sunnetci.net>

package transfer

import (
	"context"
	"testing"

	"github.com/alptekinsunnetci/winSftpClient/internal/remote"
	"github.com/alptekinsunnetci/winSftpClient/internal/testutil"
	"golang.org/x/crypto/ssh"
)

// sshConfig is the configuration for logging in to an SFTP test server.
func sshConfig(ts *testutil.SFTPServer) remote.Config {
	host, port := ts.HostPort()
	return remote.Config{Host: host, Port: port, User: testutil.User, AuthType: remote.AuthPassword, Password: testutil.Password}
}

// dialInsecure connects to an SFTP test server without checking its key.
func dialInsecure(t *testing.T, ts *testutil.SFTPServer) *remote.SSHConn {
	t.Helper()
	c, err := remote.DialSSH(context.Background(), sshConfig(ts), remote.DialOptions{HostKeyCallback: ssh.InsecureIgnoreHostKey()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

// ftpConfig is the configuration for logging in to an FTP test server.
func ftpConfig(d *testutil.FTPServer, proto string) remote.Config {
	host, port := d.HostPort()
	return remote.Config{Protocol: proto, Host: host, Port: port, User: testutil.User, Password: testutil.Password}
}

// openFTP connects to an FTP test server.
func openFTP(t *testing.T, cfg remote.Config, decide remote.CertDecider) remote.FS {
	t.Helper()
	rfs, err := remote.Open(context.Background(), cfg, remote.DialOptions{CertDecider: decide})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { rfs.Close() })
	return rfs
}
