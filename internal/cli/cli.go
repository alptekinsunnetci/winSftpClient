// Copyright (c) 2026 <Alptekin Sünnetci - https://alptekin.sunnetci.net>

package cli

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net"
	"os"
	"strconv"
	"strings"

	"github.com/alptekinsunnetci/winSftpClient/internal/appinfo"
	"github.com/alptekinsunnetci/winSftpClient/internal/i18n"
	"github.com/alptekinsunnetci/winSftpClient/internal/remote"
	"github.com/alptekinsunnetci/winSftpClient/internal/transfer"
	"golang.org/x/crypto/ssh"
	"golang.org/x/sys/windows"
	"golang.org/x/term"
)

// Usage is printed when required flags are missing.
const Usage = `Usage: netio.winSftpClient.exe -u <username> [-p <password>] -s <host:port> -l <localFolder> -r <remoteFolder> [-hostkey <SHA256:...>] [-debug]

  -p        Password. Better left out: it is then read from the
            NETIO_SFTP_PASSWORD environment variable or asked for without
            echo, so it does not show up in the process list or shell history.
  -hostkey  Expected server key fingerprint (SHA256:...). Without it the key
            is trusted on first use and must not change afterwards.
  -version  Print the version and exit.`

// PasswordEnv is the environment variable read when -p is not given.
const PasswordEnv = "NETIO_SFTP_PASSWORD"

// Run is the original command line uploader: it copies a local folder (or
// file) to the remote path and exits. Kept compatible with the old flags,
// messages and exit codes.
func Run(args []string) int {
	attachParentConsole()
	// The command line speaks English, including errors from the engine.
	i18n.Set("en")

	fs := flag.NewFlagSet(appinfo.Name, flag.ContinueOnError)
	username := fs.String("u", "", "Username")
	password := fs.String("p", "", "Password (or set "+PasswordEnv+")")
	server := fs.String("s", "", "Server address (host:port)")
	localPath := fs.String("l", "", "Local directory")
	remotePath := fs.String("r", "", "Remote directory")
	hostKey := fs.String("hostkey", "", "Expected host key fingerprint (SHA256:...)")
	debug := fs.Bool("debug", false, "Enable debug mode")
	version := fs.Bool("version", false, "Print the version")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *version {
		fmt.Println(appinfo.Name, appinfo.Version)
		return 0
	}

	if *username == "" || *server == "" || *localPath == "" || *remotePath == "" {
		fmt.Println(Usage)
		return 0
	}
	if *password == "" {
		*password = os.Getenv(PasswordEnv)
	}
	if *password == "" {
		*password = promptPassword(*username, *server)
	}
	if *password == "" {
		fmt.Println(Usage)
		return 0
	}

	if *debug {
		log.Printf("🔍 Establishing connection: %s@%s\n", *username, *server)
	}

	host, port := remote.SplitHostPort(*server)
	addr := net.JoinHostPort(host, strconv.Itoa(port))
	conn, err := remote.DialSSH(context.Background(), remote.Config{
		Host:     host,
		Port:     port,
		User:     *username,
		AuthType: remote.AuthPassword,
		Password: *password,
	}, remote.DialOptions{
		HostKeyCallback:   hostKeyCallback(*hostKey),
		HostKeyAlgorithms: remote.KnownHostKeyAlgorithms(addr),
	})
	if err != nil {
		log.Printf("❌ SSH connection error: %v", err)
		return 1
	}
	defer conn.Close()

	if *debug {
		log.Println("✅ Connection successful, starting file upload...")
	}

	job := transfer.NewJob(context.Background(), 1, transfer.Upload, *localPath, *remotePath)
	opt := transfer.Options{StopOnError: true}
	if *debug {
		opt.Log = func(format string, a ...any) { log.Printf(format, a...) }
	}
	if err := transfer.RunJob(remote.NewSFTPFS(conn), job, opt); err != nil {
		log.Printf("❌ Files could not be uploaded: %v", err)
		return 1
	}

	log.Println("✅ All files uploaded successfully.")
	return 0
}

// hostKeyCallback checks server keys against the same known_hosts file the
// desktop app uses. Version 1.0 accepted any key, which let anyone on the
// network path pose as the server. Now a new server is trusted on first use
// (like OpenSSH's StrictHostKeyChecking=accept-new) and a changed key is
// refused. With -hostkey the key must have exactly that fingerprint, known
// or not, and it replaces whatever was stored.
func hostKeyCallback(pinned string) ssh.HostKeyCallback {
	pinned = strings.TrimPrefix(strings.TrimSpace(pinned), "SHA256:")
	stored := remote.NewHostKeyCallback(func(info remote.HostKeyInfo) bool {
		if pinned != "" {
			return true // the fingerprint was checked below
		}
		if info.Changed {
			log.Printf("❌ The host key of %s has CHANGED (now %s %s). Someone may be intercepting the connection. "+
				"If the server was reinstalled, verify the fingerprint and run again with -hostkey %s.",
				info.Host, info.KeyType, info.Fingerprint, info.Fingerprint)
			return false
		}
		log.Printf("🔑 New host %s, trusting its %s key %s.", info.Host, info.KeyType, info.Fingerprint)
		return true
	})
	return func(hostname string, addr net.Addr, key ssh.PublicKey) error {
		if pinned != "" {
			got := ssh.FingerprintSHA256(key)
			if strings.TrimPrefix(got, "SHA256:") != pinned {
				log.Printf("❌ Host key of %s is %s, expected SHA256:%s.", hostname, got, pinned)
				return remote.ErrHostKeyRejected
			}
		}
		return stored(hostname, addr, key)
	}
}

// promptPassword asks for the password on the console without echo. It
// returns "" when there is no console (scripts, services).
func promptPassword(user, server string) string {
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		return ""
	}
	fmt.Fprintf(os.Stderr, "Password for %s@%s: ", user, server)
	pw, err := term.ReadPassword(fd)
	fmt.Fprintln(os.Stderr)
	if err != nil {
		return ""
	}
	return string(pw)
}

// attachParentConsole makes output visible when the GUI-subsystem exe is run
// from cmd/PowerShell. Already redirected handles (pipes, files) are kept.
func attachParentConsole() {
	outOK := validStdHandle(windows.STD_OUTPUT_HANDLE)
	errOK := validStdHandle(windows.STD_ERROR_HANDLE)
	if outOK && errOK {
		return
	}
	const attachParentProcess = ^uintptr(0) // ATTACH_PARENT_PROCESS
	attach := windows.NewLazySystemDLL("kernel32.dll").NewProc("AttachConsole")
	if r, _, _ := attach.Call(attachParentProcess); r == 0 {
		return
	}
	if !outOK {
		if f, err := os.OpenFile("CONOUT$", os.O_WRONLY, 0); err == nil {
			os.Stdout = f
		}
	}
	if !errOK {
		if f, err := os.OpenFile("CONOUT$", os.O_WRONLY, 0); err == nil {
			os.Stderr = f
		}
	}
	log.SetOutput(os.Stderr)
	fmt.Fprintln(os.Stdout)
}

func validStdHandle(which uint32) bool {
	h, err := windows.GetStdHandle(which)
	if err != nil || h == 0 || h == windows.InvalidHandle {
		return false
	}
	_, err = windows.GetFileType(h)
	return err == nil
}

// IsInvocation reports whether the arguments ask for the command line
// uploader (any flag) rather than the desktop UI.
func IsInvocation(args []string) bool {
	for _, a := range args {
		if strings.HasPrefix(a, "-") {
			return true
		}
	}
	return false
}
