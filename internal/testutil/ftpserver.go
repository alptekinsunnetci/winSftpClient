// Copyright (c) 2026 <Alptekin Sünnetci - https://alptekin.sunnetci.net>

package testutil

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"math/big"
	"net"
	"testing"
	"time"

	ftpserver "github.com/fclairamb/ftpserverlib"
	"github.com/spf13/afero"
)

// FTPServer is an in-process FTP/FTPS server serving a directory.
type FTPServer struct {
	Root string
	Addr string

	srv    *ftpserver.FtpServer
	tlsCfg *tls.Config
	mode   ftpserver.TLSRequirement
	reuse  ftpserver.TLSSessionReuse
}

// GetSettings implements ftpserver.MainDriver.
func (d *FTPServer) GetSettings() (*ftpserver.Settings, error) {
	return &ftpserver.Settings{
		ListenAddr:      "127.0.0.1:0",
		TLSRequired:     d.mode,
		TLSSessionReuse: d.reuse,
		IdleTimeout:     60,
	}, nil
}

// ClientConnected implements ftpserver.MainDriver.
func (d *FTPServer) ClientConnected(cc ftpserver.ClientContext) (string, error) {
	return "netio.winSftpClient test", nil
}

// ClientDisconnected implements ftpserver.MainDriver.
func (d *FTPServer) ClientDisconnected(cc ftpserver.ClientContext) {}

// AuthUser implements ftpserver.MainDriver.
func (d *FTPServer) AuthUser(cc ftpserver.ClientContext, user, pass string) (ftpserver.ClientDriver, error) {
	if user == User && pass == Password {
		return afero.NewBasePathFs(afero.NewOsFs(), d.Root), nil
	}
	return nil, errors.New("wrong user name or password")
}

// GetTLSConfig implements ftpserver.MainDriver.
func (d *FTPServer) GetTLSConfig() (*tls.Config, error) {
	if d.tlsCfg == nil {
		return nil, errors.New("no TLS")
	}
	return d.tlsCfg, nil
}

// StartFTPServer serves root until the test ends. With a certificate it
// offers TLS (explicit or implicit by mode); explicit TLS then requires TLS
// session reuse on data connections, as strict servers do.
func StartFTPServer(t *testing.T, root string, mode ftpserver.TLSRequirement, cert *tls.Certificate) *FTPServer {
	t.Helper()
	d := &FTPServer{Root: root, mode: mode}
	if cert != nil {
		d.tlsCfg = &tls.Config{Certificates: []tls.Certificate{*cert}}
		if mode != ftpserver.ImplicitEncryption {
			d.reuse = ftpserver.TLSSessionReuseRequired
		}
	}
	d.srv = ftpserver.NewFtpServer(d)
	if err := d.srv.Listen(); err != nil {
		t.Fatal(err)
	}
	d.Addr = d.srv.Addr()
	go d.srv.Serve()
	t.Cleanup(func() { d.srv.Stop() })
	return d
}

// HostPort splits Addr.
func (d *FTPServer) HostPort() (string, int) {
	return splitAddr(d.Addr)
}

// SelfSignedCert makes a certificate for 127.0.0.1 that no CA signed.
func SelfSignedCert(t *testing.T) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(time.Now().UnixNano()),
		Subject:      pkix.Name{CommonName: "netio.winSftpClient test"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}
