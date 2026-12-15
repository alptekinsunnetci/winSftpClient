@echo off
rem Builds netio.winSftpClient.exe (desktop app) and netio.winSftpClient-cli.exe
rem (console build of the same program, for scripts) into the bin folder.
setlocal
cd /d "%~dp0"

if not exist build\app.ico (
  go run ./tools/mkicon build/app.ico || exit /b 1
)

rem Regenerates the Windows resources: manifest, icon and version info.
go generate ./cmd/netio.winSftpClient || exit /b 1

if not exist bin mkdir bin
go build -trimpath -ldflags "-s -w -H windowsgui" -o bin\netio.winSftpClient.exe ./cmd/netio.winSftpClient || exit /b 1
go build -trimpath -ldflags "-s -w" -o bin\netio.winSftpClient-cli.exe ./cmd/netio.winSftpClient || exit /b 1

echo.
echo Done: bin\netio.winSftpClient.exe (desktop) and bin\netio.winSftpClient-cli.exe (command line)
