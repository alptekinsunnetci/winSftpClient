// Copyright (c) 2026 <Alptekin Sünnetci - https://alptekin.sunnetci.net>

package remote

import (
	"bytes"
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/alptekinsunnetci/winSftpClient/internal/appinfo"
	"github.com/alptekinsunnetci/winSftpClient/internal/i18n"
	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

const (
	AuthPassword = "password"
	AuthKey      = "key"
)

// Config describes how to reach and authenticate against a server.
type Config struct {
	Protocol   string // ProtoSFTP (default), ProtoFTP, ProtoFTPS, ProtoFTPSImplicit, ProtoSSH
	Host       string
	Port       int
	User       string
	AuthType   string // AuthPassword or AuthKey (SFTP and SSH only)
	Password   string
	KeyPath    string
	Passphrase string
}

func (c Config) Addr() string {
	port := c.Port
	if port <= 0 {
		port = DefaultPort(c.Protocol)
	}
	return net.JoinHostPort(c.Host, strconv.Itoa(port))
}

// ErrPassphraseRequired is returned by DialSSH when the private key is encrypted
// and no passphrase was supplied.
var ErrPassphraseRequired = i18n.E("özel anahtar parola korumalı, anahtar parolası gerekli")

// DialOptions carries the interactive hooks a connection may need.
type DialOptions struct {
	// HostKeyCallback verifies the server key. Required.
	HostKeyCallback ssh.HostKeyCallback
	// HostKeyAlgorithms, when non-empty, restricts the key types the server may offer.
	HostKeyAlgorithms []string
	// KeyboardInteractive answers server prompts that are not a plain password
	// prompt (e.g. one-time codes). May be nil.
	KeyboardInteractive ssh.KeyboardInteractiveChallenge
	// CertDecider is asked about FTPS certificates the system does not trust.
	// Nil rejects them.
	CertDecider CertDecider
}

// SSHConn is a live SSH connection, with an SFTP subsystem on top unless it
// was opened by DialShell.
type SSHConn struct {
	SSH  *ssh.Client
	SFTP *sftp.Client // nil for DialShell

	done      chan struct{}
	closeOnce sync.Once
}

// Done is closed once the underlying connection is gone, for any reason.
func (c *SSHConn) Done() <-chan struct{} { return c.done }

// Close tears the connection down without waiting on the server: the SSH
// transport goes first, so the SFTP layer cannot block waiting for a channel
// close that a dead network or a misbehaving server never delivers.
func (c *SSHConn) Close() error {
	var err error
	c.closeOnce.Do(func() {
		err = c.SSH.Close()
		if c.SFTP != nil {
			c.SFTP.Close()
		}
	})
	return err
}

// DialSSH connects, authenticates and opens the SFTP subsystem. Cancelling ctx
// aborts the attempt at any point, including while a host key prompt is open.
func DialSSH(ctx context.Context, cfg Config, opts DialOptions) (*SSHConn, error) {
	client, err := dialClient(ctx, cfg, opts)
	if err != nil {
		return nil, err
	}
	sftpClient, err := sftp.NewClient(client,
		sftp.UseConcurrentWrites(true),
		sftp.UseConcurrentReads(true),
		sftp.MaxConcurrentRequestsPerFile(64),
	)
	if err != nil {
		client.Close()
		return nil, fmt.Errorf(i18n.T("SFTP alt sistemi başlatılamadı: %w"), err)
	}
	return newSSHConn(client, sftpClient), nil
}

// DialShell connects and authenticates like DialSSH but does not start SFTP:
// the connection is only used for terminals, so servers without the SFTP
// subsystem work too.
func DialShell(ctx context.Context, cfg Config, opts DialOptions) (*SSHConn, error) {
	client, err := dialClient(ctx, cfg, opts)
	if err != nil {
		return nil, err
	}
	return newSSHConn(client, nil), nil
}

func newSSHConn(client *ssh.Client, sftpClient *sftp.Client) *SSHConn {
	c := &SSHConn{SSH: client, SFTP: sftpClient, done: make(chan struct{})}
	go func() {
		client.Wait()
		c.Close()
		close(c.done)
	}()
	go c.keepAlive()
	return c
}

// dialClient connects and authenticates.
func dialClient(ctx context.Context, cfg Config, opts DialOptions) (*ssh.Client, error) {
	auth, err := authMethods(cfg, opts.KeyboardInteractive)
	if err != nil {
		return nil, err
	}

	sshCfg := &ssh.ClientConfig{
		User:              cfg.User,
		Auth:              auth,
		HostKeyCallback:   opts.HostKeyCallback,
		HostKeyAlgorithms: opts.HostKeyAlgorithms,
		Timeout:           20 * time.Second,
		ClientVersion:     "SSH-2.0-netio.winSftpClient_" + appinfo.Version,
	}

	addr := cfg.Addr()
	d := net.Dialer{Timeout: 20 * time.Second, KeepAlive: 30 * time.Second}
	netConn, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, err
	}

	// The handshake has no deadline of its own because the host key callback
	// may wait for the user; tie it to ctx instead.
	stop := context.AfterFunc(ctx, func() { netConn.Close() })
	sc, chans, reqs, err := ssh.NewClientConn(netConn, addr, sshCfg)
	stopped := stop()
	if err != nil {
		netConn.Close()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, err
	}
	if !stopped {
		sc.Close()
		return nil, ctx.Err()
	}
	return ssh.NewClient(sc, chans, reqs), nil
}

// keepAlive pings the server so idle sessions survive NAT/firewall timeouts and
// dead connections are noticed.
func (c *SSHConn) keepAlive() {
	t := time.NewTicker(30 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-c.done:
			return
		case <-t.C:
			res := make(chan error, 1)
			go func() {
				_, _, err := c.SSH.SendRequest("keepalive@openssh.com", true, nil)
				res <- err
			}()
			select {
			case err := <-res:
				if err != nil {
					c.Close()
					return
				}
			case <-time.After(20 * time.Second):
				c.Close()
				return
			case <-c.done:
				return
			}
		}
	}
}

func authMethods(cfg Config, kbi ssh.KeyboardInteractiveChallenge) ([]ssh.AuthMethod, error) {
	var methods []ssh.AuthMethod

	switch cfg.AuthType {
	case AuthKey:
		signer, err := loadSigner(cfg.KeyPath, cfg.Passphrase)
		if err != nil {
			return nil, err
		}
		methods = append(methods, ssh.PublicKeys(signer))
	default:
		methods = append(methods, ssh.Password(cfg.Password))
	}

	// Many servers only offer keyboard-interactive. Answer a lone hidden
	// password prompt with the configured password; anything else (2FA codes
	// etc.) goes to the interactive handler.
	password := cfg.Password
	usedPassword := false
	methods = append(methods, ssh.KeyboardInteractive(func(name, instruction string, questions []string, echos []bool) ([]string, error) {
		if len(questions) == 0 {
			return []string{}, nil
		}
		if cfg.AuthType != AuthKey && !usedPassword && password != "" && len(questions) == 1 && !echos[0] &&
			strings.Contains(strings.ToLower(questions[0]), "password") {
			usedPassword = true
			return []string{password}, nil
		}
		if kbi == nil {
			return nil, errors.New(i18n.T("sunucu etkileşimli doğrulama istiyor"))
		}
		return kbi(name, instruction, questions, echos)
	}))
	return methods, nil
}

func loadSigner(keyPath, passphrase string) (ssh.Signer, error) {
	if keyPath == "" {
		return nil, errors.New(i18n.T("özel anahtar dosyası seçilmedi"))
	}
	data, err := os.ReadFile(keyPath)
	if err != nil {
		return nil, fmt.Errorf(i18n.T("özel anahtar okunamadı: %w"), err)
	}
	if bytes.HasPrefix(bytes.TrimSpace(data), []byte("PuTTY-User-Key-File")) {
		return nil, errors.New(i18n.T("PuTTY (.ppk) anahtarları desteklenmiyor: PuTTYgen ile \"Conversions > Export OpenSSH key\" yapıp o dosyayı seçin"))
	}
	signer, err := ssh.ParsePrivateKey(data)
	var missing *ssh.PassphraseMissingError
	if errors.As(err, &missing) {
		if passphrase == "" {
			return nil, ErrPassphraseRequired
		}
		signer, err = ssh.ParsePrivateKeyWithPassphrase(data, []byte(passphrase))
		if errors.Is(err, x509.IncorrectPasswordError) {
			return nil, errors.New(i18n.T("anahtar parolası hatalı"))
		}
	}
	if err != nil {
		return nil, fmt.Errorf(i18n.T("özel anahtar çözümlenemedi: %w"), err)
	}
	return signer, nil
}
