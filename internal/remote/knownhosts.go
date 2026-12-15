// Copyright (c) 2026 <Alptekin Sünnetci - https://alptekin.sunnetci.net>

package remote

import (
	"bufio"
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/alptekinsunnetci/winSftpClient/internal/appinfo"
	"github.com/alptekinsunnetci/winSftpClient/internal/i18n"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

// Host names in known_hosts and known_certs are stored hashed, as OpenSSH
// does with HashKnownHosts: "|1|salt|HMAC-SHA1(salt, host)". A copy of the
// files then does not tell which servers this user connects to, while a
// known host can still be recognised. Entries written in plain text by
// version 1.0 are converted the first time a file is used.

// hashedMigrated records the files whose plain entries were already hashed.
var hashedMigrated sync.Map

// knownHostsPath returns the known_hosts file in the settings folder,
// creating it if needed. The caller holds knownHostsMu.
func knownHostsPath() (string, error) {
	dir, err := appinfo.DataDir()
	if err != nil {
		return "", err
	}
	p := filepath.Join(dir, "known_hosts")
	if _, err := os.Stat(p); errors.Is(err, os.ErrNotExist) {
		if err := os.WriteFile(p, nil, 0o600); err != nil {
			return "", err
		}
	}
	if _, done := hashedMigrated.LoadOrStore(p, true); !done {
		if err := hashKnownHostsFile(p); err != nil {
			return "", err
		}
	}
	return p, nil
}

// hashHost returns the hashed form of a host field ("host" or "[host]:port").
func hashHost(host string) string {
	return knownhosts.HashHostname(host)
}

// matchHost reports whether a known_hosts host entry (plain or hashed)
// names host.
func matchHost(entry, host string) bool {
	if !strings.HasPrefix(entry, "|") {
		return entry == host
	}
	parts := strings.Split(entry, "|")
	if len(parts) != 4 || parts[1] != "1" {
		return false
	}
	salt, err1 := base64.StdEncoding.DecodeString(parts[2])
	want, err2 := base64.StdEncoding.DecodeString(parts[3])
	if err1 != nil || err2 != nil {
		return false
	}
	mac := hmac.New(sha1.New, salt)
	mac.Write([]byte(host))
	return hmac.Equal(mac.Sum(nil), want)
}

// hashKnownHostsFile rewrites plain host names in a known_hosts file in
// hashed form. Patterns (*, ?, !) and marker lines are left alone.
func hashKnownHostsFile(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var out strings.Builder
	changed := false
	for _, line := range strings.SplitAfter(string(data), "\n") {
		body := strings.TrimRight(line, "\r\n")
		trimmed := strings.TrimSpace(body)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, "@") || strings.HasPrefix(trimmed, "|") {
			out.WriteString(line)
			continue
		}
		hosts, rest, ok := strings.Cut(trimmed, " ")
		if !ok || strings.ContainsAny(hosts, "*?!") {
			out.WriteString(line)
			continue
		}
		for _, h := range strings.Split(hosts, ",") {
			if h == "" {
				continue
			}
			if !strings.HasPrefix(h, "|") {
				h = hashHost(h)
			}
			out.WriteString(h + " " + strings.TrimSpace(rest) + "\n")
		}
		changed = true
	}
	if !changed {
		return nil
	}
	return writeFileAtomic(path, []byte(out.String()))
}

func writeFileAtomic(path string, data []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// HostKeyInfo is shown to the user when a server key is not yet trusted.
type HostKeyInfo struct {
	Host        string
	KeyType     string
	Fingerprint string
	// Changed is true when a different key was stored for this host before:
	// either the server was reinstalled or someone is intercepting the connection.
	Changed bool
}

// HostKeyDecider asks the user whether to trust a key. It runs on a
// background goroutine and may block.
type HostKeyDecider func(info HostKeyInfo) bool

var ErrHostKeyRejected = i18n.E("sunucu anahtarı kullanıcı tarafından reddedildi")

// knownHostsMu serialises access to the known_hosts file across sessions.
var knownHostsMu sync.Mutex

// NewHostKeyCallback verifies server keys against our own known_hosts file
// (trust on first use, with an explicit prompt on unknown or changed keys).
func NewHostKeyCallback(decide HostKeyDecider) ssh.HostKeyCallback {
	return func(hostname string, remote net.Addr, key ssh.PublicKey) error {
		knownHostsMu.Lock()
		defer knownHostsMu.Unlock()

		path, err := knownHostsPath()
		if err != nil {
			return err
		}
		check, err := knownhosts.New(path)
		if err != nil {
			return fmt.Errorf(i18n.T("known_hosts okunamadı: %w"), err)
		}
		err = check(hostname, remote, key)
		if err == nil {
			return nil
		}
		var keyErr *knownhosts.KeyError
		if !errors.As(err, &keyErr) {
			return err // revoked key or parse problem: never prompt
		}

		info := HostKeyInfo{
			Host:        hostname,
			KeyType:     key.Type(),
			Fingerprint: ssh.FingerprintSHA256(key),
			Changed:     len(keyErr.Want) > 0,
		}
		if decide == nil || !decide(info) {
			return ErrHostKeyRejected
		}
		if info.Changed {
			if err := removeKnownHost(path, hostname); err != nil {
				return err
			}
		}
		return appendKnownHost(path, hostname, key)
	}
}

// KnownHostKeyAlgorithms returns the host key algorithms already stored for
// addr, so the server is asked for a key type we can actually verify. Without
// this a server that also has, say, an ECDSA key would look like a key change.
func KnownHostKeyAlgorithms(addr string) []string {
	knownHostsMu.Lock()
	defer knownHostsMu.Unlock()

	path, err := knownHostsPath()
	if err != nil {
		return nil
	}
	check, err := knownhosts.New(path)
	if err != nil {
		return nil
	}
	var keyErr *knownhosts.KeyError
	if err := check(addr, &net.TCPAddr{IP: net.IPv4zero}, probeKey{}); !errors.As(err, &keyErr) {
		return nil
	}
	var algos []string
	seen := map[string]bool{}
	add := func(a string) {
		if !seen[a] {
			seen[a] = true
			algos = append(algos, a)
		}
	}
	for _, k := range keyErr.Want {
		switch t := k.Key.Type(); t {
		case ssh.KeyAlgoRSA:
			add(ssh.KeyAlgoRSASHA512)
			add(ssh.KeyAlgoRSASHA256)
			add(ssh.KeyAlgoRSA)
		default:
			add(t)
		}
	}
	return algos
}

// probeKey is a key type no server uses; checking it lists every stored key.
type probeKey struct{}

func (probeKey) Type() string                                 { return "winsftpclient-probe" }
func (probeKey) Marshal() []byte                              { return []byte("winsftpclient-probe") }
func (probeKey) Verify(data []byte, sig *ssh.Signature) error { return errors.New("probe") }

func appendKnownHost(path, hostname string, key ssh.PublicKey) error {
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = fmt.Fprintln(f, knownhosts.Line([]string{hashHost(knownhosts.Normalize(hostname))}, key))
	return err
}

// knownCertsPath holds FTPS certificates the user chose to trust, one
// "host:port SHA256-fingerprint" line each (the host part hashed like
// known_hosts entries).
func knownCertsPath() (string, error) {
	dir, err := appinfo.DataDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "known_certs"), nil
}

type certEntry struct {
	host        string // hashed, or plain in files of version 1.0
	fingerprint string
}

func readKnownCerts() ([]certEntry, error) {
	p, err := knownCertsPath()
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []certEntry
	for _, line := range strings.Split(string(data), "\n") {
		f := strings.Fields(line)
		if len(f) >= 2 && !strings.HasPrefix(f[0], "#") {
			host := f[0]
			if !strings.HasPrefix(host, "|") {
				host = strings.ToLower(host)
			}
			out = append(out, certEntry{host, strings.ToUpper(f[1])})
		}
	}
	return out, nil
}

func writeKnownCerts(entries []certEntry) error {
	var b strings.Builder
	for _, e := range entries {
		host := e.host
		if !strings.HasPrefix(host, "|") {
			host = hashHost(host)
		}
		b.WriteString(host + " " + e.fingerprint + "\n")
	}
	p, err := knownCertsPath()
	if err != nil {
		return err
	}
	return writeFileAtomic(p, []byte(b.String()))
}

// migrateKnownCerts hashes plain entries once per file. The caller holds knownHostsMu.
func migrateKnownCerts(entries []certEntry) {
	p, err := knownCertsPath()
	if err != nil {
		return
	}
	if _, done := hashedMigrated.LoadOrStore(p, true); done {
		return
	}
	for _, e := range entries {
		if !strings.HasPrefix(e.host, "|") {
			writeKnownCerts(entries)
			return
		}
	}
}

func lookupKnownCert(addr string) string {
	knownHostsMu.Lock()
	defer knownHostsMu.Unlock()
	entries, err := readKnownCerts()
	if err != nil {
		return ""
	}
	migrateKnownCerts(entries)
	addr = strings.ToLower(addr)
	for _, e := range entries {
		if matchHost(e.host, addr) {
			return e.fingerprint
		}
	}
	return ""
}

func saveKnownCert(addr, fingerprint string) error {
	knownHostsMu.Lock()
	defer knownHostsMu.Unlock()
	entries, err := readKnownCerts()
	if err != nil {
		return err
	}
	addr = strings.ToLower(addr)
	kept := entries[:0]
	for _, e := range entries {
		if !matchHost(e.host, addr) {
			kept = append(kept, e)
		}
	}
	return writeKnownCerts(append(kept, certEntry{hashHost(addr), fingerprint}))
}

func removeKnownHost(path, hostname string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	target := knownhosts.Normalize(hostname)
	var out strings.Builder
	sc := bufio.NewScanner(strings.NewReader(string(data)))
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		line := sc.Text()
		fields := strings.Fields(line)
		if len(fields) > 0 && !strings.HasPrefix(fields[0], "@") && !strings.HasPrefix(fields[0], "#") {
			drop := false
			for _, h := range strings.Split(fields[0], ",") {
				if matchHost(h, target) {
					drop = true
					break
				}
			}
			if drop {
				continue
			}
		}
		out.WriteString(line)
		out.WriteString("\n")
	}
	if err := sc.Err(); err != nil {
		return err
	}
	return writeFileAtomic(path, []byte(out.String()))
}
