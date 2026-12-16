// Copyright (c) 2026 <Alptekin Sünnetci - https://alptekin.sunnetci.net>

// Command netio.winSftpClient is a desktop SFTP/FTP/FTPS client for Windows.
//
// Run without arguments it opens the desktop UI. Run with the original flags
// (-u -p -s -l -r [-debug]) it behaves as the command line uploader of
// version 1.0, so existing scripts keep working. The UI also starts it as
// the console window of an SSH terminal (package termwin).
package main

import (
	"os"

	"github.com/alptekinsunnetci/winSftpClient/internal/cli"
	"github.com/alptekinsunnetci/winSftpClient/internal/termwin"
	"github.com/alptekinsunnetci/winSftpClient/internal/ui"
)

func main() {
	if termwin.IsInvocation(os.Args[1:]) {
		os.Exit(termwin.RunRelay())
	}
	if cli.IsInvocation(os.Args[1:]) {
		os.Exit(cli.Run(os.Args[1:]))
	}
	os.Exit(ui.Run())
}
