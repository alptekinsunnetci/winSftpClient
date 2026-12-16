# netio.winSftpClient

**English** · [Türkçe](README.tr.md) · [Deutsch](README.de.md) · [Русский](README.ru.md) · [Azərbaycanca](README.az.md)

A native Windows client for **SFTP, FTP and FTPS**, with an **SSH terminal**. It opens several servers at once in tabs and has a transfer queue, a built-in editor for remote text files and automatic folder sync.

![Main window](docs/images/main-en.png)

Version **1.1** · Windows 10/11, Windows Server 2016 or later · one `.exe`, with no .NET, WebView2 or other runtime to install

## Features

- **Protocols**

  | Protocol | Default port | Notes |
  | --- | --- | --- |
  | SFTP | 22 | Over SSH. Password or OpenSSH private key (with or without a passphrase). |
  | FTP | 21 | Not encrypted: the password and files cross the network in clear text. |
  | FTPS, explicit (AUTH TLS) | 21 | Starts in plain text, then switches to TLS. |
  | FTPS, implicit | 990 | TLS from the start. |
  | SSH (terminal) | 22 | A shell only, in a console window; no file transfer. Password or OpenSSH private key. |

- **Several sessions at once.** Each connection opens in its own tab, with its own transfer queue, sync rules and log. The same server can be open in more than one tab.
- **Two-pane file manager.** This computer is on the left and the server on the right. You can rename, delete, create folders and copy paths. On SFTP you can also `chmod`.
- **Transfer queue.** Upload and download files and folders, with progress, speed and time left. Jobs can be cancelled or retried. You can skip files that already exist with the same size, which is handy for resuming a folder transfer. Modification times are kept. Files dragged from Explorer are uploaded.
- **Remote file editor.** Edit any text file on the server and save it back: `.php`, `.asp`, `.aspx`, `.py`, `.go`, `.txt`, `.json`, `.xml`, `.config` and others. Encodings and line endings are kept. See [Remote editor](#remote-editor).
- **Automatic folder sync.** Changes in a folder on this computer are sent to a folder on the server as they happen. See [Automatic folder sync](#automatic-folder-sync).
- **SSH terminal.** Open a shell on the server in a console window: as a connection of its own, or with the **Terminal** button of an SFTP connection, which reuses its login. See [SSH terminal](#ssh-terminal).
- **Automatic reconnect.** If a connection drops, the app retries after 2 s, doubling the wait up to 1 min. It does not retry after a wrong password or a rejected key.
- **Server verification.** SSH host keys and untrusted FTPS certificates are confirmed on first use. If they change later, you get a warning and the default answer is "No".
- **Protected settings.** Passwords are encrypted with DPAPI. An optional master password encrypts the whole connection list. Host names in the trust files are hashed. See [Security](#security).
- **Five languages.** Türkçe, English, Deutsch, Русский and Azərbaycanca, under *Settings > Language*. The first start follows your Windows language.
- **Command line mode** for scripts, compatible with version 1.0.

## Screenshots

| Remote editor (UTF-8 file with Turkish text) | Automatic folder sync |
| --- | --- |
| ![Editor](docs/images/editor.png) | ![Sync](docs/images/sync.png) |
| **Connection settings** | **Master password prompt** |
| ![Connection](docs/images/connection.png) | ![Unlock](docs/images/unlock.png) |

**SSH terminal**: the tab of an SSH connection and one of its terminal windows

![SSH terminal](docs/images/terminal.png)

Main window in other languages: [Türkçe](docs/images/main-tr.png) · [Deutsch](docs/images/main-de.png) · [Русский](docs/images/main-ru.png) · [Azərbaycanca](docs/images/main-az.png)

## Getting started

1. [Build](#building) the program, or download `netio.winSftpClient.exe` from a release.
2. Start it and click **New connection...**. Choose the protocol, then enter the server, user and password (or key).
3. Double-click a saved connection to open it in a new tab.
4. Select files on either side and press **Upload** or **Download** (or Enter). Press **F4** to edit a file on the server.

| Key | Action |
| --- | --- |
| Enter / double-click | Open a folder, or transfer a file to the other side |
| Backspace | Parent folder |
| F2 | Rename |
| F4 | Edit the selected remote file |
| F5 | Refresh |
| F7 | New folder |
| Del | Delete (in the transfer list: cancel) |
| Ctrl+N | New connection |
| Ctrl+W | Close tab |
| Ctrl+T | Open a terminal on the active connection |

## Remote editor

Select a file in the server pane and press **F4**, click **Edit**, or right-click and choose **Edit**. The file opens in its own window. You can edit several files at once.

- **Encoding is detected and kept.** Supported: UTF-8 (with or without BOM), UTF-16 LE/BE, Windows-1254 and ISO-8859-9 (Turkish), Windows-1252, ISO-8859-1 and ISO-8859-15 (Western), Windows-1251, KOI8-R and CP866 (Cyrillic), Windows-1250 and Windows-1257. Files that are not valid UTF-8 are read with your Windows code page (for example Windows-1254 on a Turkish system). The file is saved in the same encoding, so `ç ğ ı İ ö ş ü` and every other character stay as they were.
- **Line endings are kept.** CRLF, LF and old Mac CR are all handled. Files with mixed line endings are reported in the status bar.
- **Encoding menu.** *Reopen with encoding* decodes the file again if it was guessed wrong. *Encoding for saving* converts the file, for example from Windows-1254 to UTF-8. *Line endings* converts between CRLF and LF.
- **Safeguards.**
  - If a character does not exist in the chosen code page (`ə` in Windows-1254, say), saving stops and shows the line and column.
  - If the file changed on the server after you opened it, you are asked before it is overwritten.
  - If a file cannot be decoded and re-encoded byte for byte, the status bar warns you.
  - Binary files and files over 10 MB are not opened.
- **Saving in place.** The file is written in place, so its permissions and owner on the server stay the same. If saving fails, your text stays in the window and you can try again.
- **Shortcuts.** Ctrl+S save · Ctrl+F find/replace · F3 find next · Ctrl+G go to line · Ctrl+R reload from server · Ctrl+Z undo.

## Automatic folder sync

In a connection tab, open **Automatic sync** and click **Add rule**.

- **Local folder**: the folder to watch.
- **Remote folder**: where changes go. It is created if missing.
- **Full mirror** (optional): items deleted or renamed locally are deleted or renamed on the server too.
- **Excludes**: name patterns separated by `;`, for example `*.tmp; .git; node_modules`. When a folder matches, everything inside it is skipped. Office and browser temporary files are skipped by default.
- **Start automatically**: the rule starts when the connection opens.

When a rule starts, it first compares the two folders and sends what is missing or different on the server. Then it watches the local folder. A change is sent about a second after the file is written. A file that keeps changing is sent at least every 10 seconds.

- Sync is **one way**, from this computer to the server.
- Without full mirror, nothing is ever deleted on the server.
- If the connection drops, changes are collected. After reconnecting, the folders are compared again, so nothing is missed.
- Files locked by another program are sent once they are released.
- If the local folder looks empty while the remote one is not, nothing is deleted. This protects the server when, say, a network drive is disconnected. Full mirror cannot target `/` or the home folder.

## SSH terminal

- **Two ways to open one.** A connection of the type *SSH — terminal (command line)* opens a shell as soon as it connects; it has no file panes. On an SFTP connection, the **Terminal** button (or *Connection > Open terminal*, Ctrl+T) opens a shell over the same SSH connection, with no second login. A connection can have several terminals.
- **A console window of its own.** Each terminal is a Windows console window in virtual terminal (VT) mode. Colors, UTF-8 text, Ctrl+C, the arrow keys and full-screen programs such as `nano`, `vim` and `htop` work, and the server learns the new size whenever the window is resized. Copy and paste work as in any console window.
- **When the shell ends**, the window says why: `exit`, its exit code or a dropped connection. Press Enter for a new shell, or Esc to close the window. After a dropped connection the app reconnects and opens a new shell in the same window.
- **Closing.** Closing a terminal window ends its shell. Closing the tab closes its terminal windows too, after asking. The tab of an SSH connection lists its terminals; double-click one to bring its window to the front.

## Security

Settings live in `%APPDATA%\netio.winSftpClient` (*Settings > Open settings folder*). Settings of earlier versions (`%APPDATA%\winSftpClient`) are copied over on first start.

| What | How it is protected |
| --- | --- |
| The folder | Its permissions allow only your Windows account and SYSTEM. |
| Saved passwords and key passphrases | Encrypted with Windows **DPAPI**, tied to your Windows account on this computer. A copied file is useless anywhere else. Passwords are only saved if you tick the box; otherwise you are asked each time and nothing is written. |
| Connection list (`sessions.json`) with servers, users and folders | Readable JSON by default. With a **master password** (*Settings > Set master password*), the whole file is encrypted with **AES-256-GCM** under a key derived from the password with **Argon2id**. The app asks for the password at every start. |
| Trusted SSH keys and FTPS certificates (`known_hosts`, `known_certs`) | Host names are stored **hashed**, as OpenSSH does with `HashKnownHosts`. |

*Settings > Delete saved passwords* removes every stored password in one step. *Help > Security and privacy* summarizes the current state.

Terminal windows talk to the app through anonymous pipes; they open no network port and no named pipe.

Remaining risks: malware running under your own Windows account can decrypt what you can, or record your keystrokes. Plain FTP sends the password unencrypted, so prefer SFTP or FTPS. A forgotten master password cannot be recovered. The app can set the encrypted file aside and start with an empty list.

## Command line

When started with flags, the program works as the command line uploader of version 1.0 (SFTP only), so existing scripts keep working.

```bat
netio.winSftpClient-cli.exe -u deploy -s example.com:22 -l "C:\site" -r /var/www/site
```

| Flag | Meaning |
| --- | --- |
| `-u` | User name |
| `-p` | Password. Better left out: it is then read from the `NETIO_SFTP_PASSWORD` environment variable, or asked for without echo, so it does not show up in the process list or shell history. |
| `-s` | Server, `host:port` |
| `-l` | Local file or folder to upload |
| `-r` | Remote folder |
| `-hostkey` | Expected host key fingerprint, `SHA256:...` |
| `-debug` | Detailed output |
| `-version` | Print the version and exit |

**Changed in 1.1:** version 1.0 accepted any host key. Now the key is checked against the same `known_hosts` file the desktop app uses. A new server is trusted on first use, and a changed key stops the upload. To accept a reinstalled server, check its fingerprint and pass it with `-hostkey`.

Use `netio.winSftpClient-cli.exe` in scripts: its output and exit code (`0` success, `1` error) behave normally. The desktop `.exe` accepts the same flags, but `cmd` does not wait for it.

## Building

Requires Go 1.26 or newer.

```bat
build.bat
```

This creates `bin\netio.winSftpClient.exe` (desktop app) and `bin\netio.winSftpClient-cli.exe` (console build of the same program, for scripts). A plain `go build ./cmd/netio.winSftpClient` also works, because the Windows resources (manifest, icon, version info) are committed as a `.syso` file. After changing `build/app.ico`, the manifest or `versioninfo.json`, run `go generate ./cmd/netio.winSftpClient`.

Tests start real SSH/SFTP and FTP/FTPS servers in-process:

```bat
go test ./...
```

### Project layout

```text
cmd/netio.winSftpClient/   entry point, Windows resources (manifest, icon, version)
internal/ui/               desktop UI (lxn/walk, native Win32)
internal/remote/           SFTP / FTP / FTPS file systems, SSH shell, host key and certificate checks
internal/transfer/         transfer jobs and queue
internal/termwin/          SSH terminal window (a console in VT mode, linked to the app by pipes)
internal/syncer/           automatic folder sync (ReadDirectoryChangesW)
internal/textenc/          encoding and line ending handling for the editor
internal/config/           saved connections, DPAPI, master password, settings
internal/i18n/             translations (catalog_*.go) and the message extractor
internal/cli/              command line mode
internal/appinfo/          name, version, settings folder
build/                     icon and manifest
tools/                     icon generator, translation helper
```

### Translations

The Turkish text in the source code is the message key, gettext style. To list messages that have no German translation yet:

```bat
go run ./tools/i18n missing de
```

Add the translations to `internal/i18n/catalog_de.go`. `go test ./internal/i18n` fails on missing or unused entries, on mismatched `%` verbs, and on Turkish UI text that is not marked for translation.

## Limitations

- PuTTY `.ppk` keys are not read directly. Convert them in PuTTYgen with *Conversions > Export OpenSSH key*.
- On FTP and FTPS, permissions cannot be changed and are not listed.
- FTP uses passive mode only. Data connections go to the address you connected to, not the one the server announces, which avoids NAT problems.
- Deleting local files removes them permanently, not to the Recycle Bin. Every delete asks first.

## License

netio.winSftpClient is licensed under the [Apache License 2.0 with the Commons Clause](LICENSE).

- You may use, copy and change it free of charge, including inside a company.
- The right to sell it is not included. Selling the software itself, or a paid product or service whose value comes entirely or substantially from it (paid hosting or support included), needs separate permission from the author. Contact: <https://alptekin.sunnetci.net>

The license text is binding; this summary is only for convenience. Third-party libraries used by the program keep their own licenses.

---

© 2026 Alptekin Sünnetci · <https://alptekin.sunnetci.net>
