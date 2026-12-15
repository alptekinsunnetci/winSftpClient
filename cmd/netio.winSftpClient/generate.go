// Copyright (c) 2026 <Alptekin Sünnetci - https://alptekin.sunnetci.net>

package main

// The Windows resources (manifest, icon, version info) live in
// resource_windows_amd64.syso, which is committed so a plain "go build" gives
// a complete program. Run "go generate ./cmd/netio.winSftpClient" after
// changing build/app.ico, build/netio.winSftpClient.manifest or
// versioninfo.json. The icon group gets resource ID 2 (the manifest takes 1);
// the UI loads the window icon by that ID.
//
//go:generate go run github.com/josephspurrier/goversioninfo/cmd/goversioninfo@v1.4.1 -64 -o resource_windows_amd64.syso versioninfo.json
