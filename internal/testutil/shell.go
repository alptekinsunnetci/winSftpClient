// Copyright (c) 2026 <Alptekin Sünnetci - https://alptekin.sunnetci.net>

package testutil

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/spf13/afero"
	"golang.org/x/crypto/ssh"
)

// Shell configures the simulated shell that the test servers (and the demo
// server) run for SSH "shell" and "exec" requests. It is not a real shell:
// it knows a handful of commands (see help) that work on FS, and nothing
// it does can reach outside FS.
type Shell struct {
	FS   afero.Fs
	User string
	Host string
	Home string // start folder in FS, shown as "~"
	// Banner is printed when the shell starts ("" for none). Lines end in "\n".
	Banner string
}

// ServeSession handles the requests of one accepted "session" channel:
// "pty-req", "window-change", "env", "shell", "exec" and, when sftp is not
// nil, the "sftp" subsystem. It returns when the channel is done.
func (sh *Shell) ServeSession(ch ssh.Channel, reqs <-chan *ssh.Request, sftp func(ssh.Channel)) {
	defer ch.Close()
	s := &shellRun{cfg: sh, ch: ch, cwd: sh.home(), cols: 80, rows: 24}
	started := false
	finished := make(chan struct{})
	for req := range reqs {
		ok := false
		switch req.Type {
		case "pty-req":
			var p struct {
				Term             string
				Cols, Rows, W, H uint32
				Modes            string
			}
			if ssh.Unmarshal(req.Payload, &p) == nil {
				s.setSize(int(p.Cols), int(p.Rows))
				ok = true
			}
		case "window-change":
			var p struct{ Cols, Rows, W, H uint32 }
			if ssh.Unmarshal(req.Payload, &p) == nil {
				s.setSize(int(p.Cols), int(p.Rows))
				ok = true
			}
		case "env":
			ok = true
		case "shell":
			if !started {
				started, ok = true, true
				go func() { defer close(finished); s.interactive() }()
			}
		case "exec":
			var p struct{ Command string }
			if !started && ssh.Unmarshal(req.Payload, &p) == nil {
				started, ok = true, true
				go func() {
					defer close(finished)
					code, _ := s.run(p.Command)
					s.exit(code)
				}()
			}
		case "subsystem":
			var p struct{ Name string }
			if !started && sftp != nil && ssh.Unmarshal(req.Payload, &p) == nil && p.Name == "sftp" {
				started, ok = true, true
				go func() { defer close(finished); sftp(ch); ch.Close() }()
			}
		}
		if req.WantReply {
			req.Reply(ok, nil)
		}
	}
	if started {
		ch.Close() // the client is gone: stop the shell
		<-finished
	}
}

func (sh *Shell) home() string {
	if sh.Home == "" {
		return "/"
	}
	return path.Clean("/" + sh.Home)
}

// shellRun is one running shell.
type shellRun struct {
	cfg *Shell
	ch  ssh.Channel
	cwd string

	mu         sync.Mutex
	cols, rows int
}

func (s *shellRun) setSize(cols, rows int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if cols > 0 {
		s.cols = cols
	}
	if rows > 0 {
		s.rows = rows
	}
}

func (s *shellRun) size() (int, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cols, s.rows
}

// out writes text, turning "\n" into "\r\n" as a terminal driver does.
func (s *shellRun) out(text string) {
	s.ch.Write([]byte(strings.ReplaceAll(text, "\n", "\r\n")))
}

func (s *shellRun) exit(code int) {
	s.ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{uint32(code)}))
	s.ch.Close()
}

func (s *shellRun) prompt() string {
	return fmt.Sprintf("\x1b[1;32m%s@%s\x1b[0m:\x1b[1;34m%s\x1b[0m$ ", s.cfg.User, s.cfg.Host, s.display(s.cwd))
}

// display shows p with the home folder as "~".
func (s *shellRun) display(p string) string {
	home := s.cfg.home()
	switch {
	case p == home:
		return "~"
	case home != "/" && strings.HasPrefix(p, home+"/"):
		return "~" + p[len(home):]
	}
	return p
}

// interactive reads keystrokes, edits the line and runs it on Return.
func (s *shellRun) interactive() {
	if s.cfg.Banner != "" {
		s.out(s.cfg.Banner)
	}
	s.out(s.prompt())
	var line []byte
	esc := 0 // 1: after ESC, 2: inside a CSI/SS3 sequence
	buf := make([]byte, 4096)
	for {
		n, err := s.ch.Read(buf)
		for _, b := range buf[:n] {
			switch {
			case esc == 1:
				esc = 0
				if b == '[' || b == 'O' {
					esc = 2
				}
				continue
			case esc == 2:
				if b >= 0x40 && b <= 0x7e {
					esc = 0
				}
				continue
			}
			switch b {
			case 0x1b:
				esc = 1
			case '\r', '\n':
				s.out("\n")
				cmd := string(line)
				line = line[:0]
				if code, quit := s.run(cmd); quit {
					s.exit(code)
					return
				}
				s.out(s.prompt())
			case 0x7f, 0x08: // Backspace: drop the last character
				if len(line) > 0 {
					_, size := utf8.DecodeLastRune(line)
					line = line[:len(line)-size]
					s.out("\b \b")
				}
			case 0x03: // Ctrl-C
				line = line[:0]
				s.out("^C\n" + s.prompt())
			case 0x04: // Ctrl-D on an empty line
				if len(line) == 0 {
					s.out("logout\n")
					s.exit(0)
					return
				}
			case 0x0c: // Ctrl-L
				s.out("\x1b[H\x1b[2J" + s.prompt() + string(line))
			case 0x15: // Ctrl-U
				line = line[:0]
				s.out("\r\x1b[K" + s.prompt())
			default:
				if b >= 0x20 {
					line = append(line, b)
					s.ch.Write([]byte{b})
				}
			}
		}
		if err != nil {
			return
		}
	}
}

// run runs a command line ("a; b && c"). quit is true for exit/logout.
func (s *shellRun) run(cmdline string) (code int, quit bool) {
	for _, part := range strings.Split(cmdline, ";") {
		for _, cmd := range strings.Split(part, "&&") {
			code, quit = s.command(strings.Fields(cmd))
			if quit {
				return code, true
			}
			if code != 0 {
				break
			}
		}
	}
	return code, false
}

const shellName = "demosh"

func (s *shellRun) command(args []string) (int, bool) {
	if len(args) == 0 {
		return 0, false
	}
	name, args := args[0], args[1:]
	switch name {
	case "exit", "logout":
		code := 0
		if len(args) > 0 {
			code, _ = strconv.Atoi(args[0])
		}
		return code, true
	case "help":
		s.out("Commands: cat, cd, clear, date, echo, exit, help, hostname, id, ls [-l] [-a],\n" +
			"pwd, seq, stty size, tput cols|lines, uname [-a], uptime, whoami\n")
	case "pwd":
		s.out(s.cwd + "\n")
	case "cd":
		target := s.cfg.home()
		if len(args) > 0 {
			target = s.resolve(args[0])
		}
		fi, err := s.cfg.FS.Stat(target)
		switch {
		case err != nil:
			s.out(fmt.Sprintf("%s: cd: %s: No such file or directory\n", shellName, args[0]))
			return 1, false
		case !fi.IsDir():
			s.out(fmt.Sprintf("%s: cd: %s: Not a directory\n", shellName, args[0]))
			return 1, false
		}
		s.cwd = target
	case "ls":
		return s.ls(args), false
	case "cat":
		for _, a := range args {
			f, err := s.cfg.FS.Open(s.resolve(a))
			if err != nil {
				s.out(fmt.Sprintf("cat: %s: No such file or directory\n", a))
				return 1, false
			}
			b, _ := io.ReadAll(io.LimitReader(f, 1<<20))
			f.Close()
			s.out(string(b))
		}
	case "echo":
		s.out(strings.Trim(strings.Join(args, " "), `"'`) + "\n")
	case "clear":
		s.out("\x1b[H\x1b[2J")
	case "whoami":
		s.out(s.cfg.User + "\n")
	case "hostname":
		s.out(s.cfg.Host + "\n")
	case "id":
		s.out(fmt.Sprintf("uid=1000(%[1]s) gid=1000(%[1]s) groups=1000(%[1]s)\n", s.cfg.User))
	case "uname":
		if len(args) > 0 && args[0] == "-a" {
			s.out("Linux " + s.cfg.Host + " 6.8.0 #1 SMP x86_64 GNU/Linux\n")
		} else {
			s.out("Linux\n")
		}
	case "date":
		s.out(time.Now().Format("Mon Jan _2 15:04:05 MST 2006") + "\n")
	case "uptime":
		s.out(time.Now().Format(" 15:04:05") + " up 12 days,  3:04,  1 user,  load average: 0.08, 0.05, 0.01\n")
	case "seq":
		n := 0
		if len(args) > 0 {
			n, _ = strconv.Atoi(args[0])
		}
		var b strings.Builder
		for i := 1; i <= n; i++ {
			b.WriteString(strconv.Itoa(i))
			b.WriteString("\n")
			if b.Len() > 32<<10 {
				s.out(b.String())
				b.Reset()
			}
		}
		s.out(b.String())
	case "stty":
		cols, rows := s.size()
		s.out(fmt.Sprintf("%d %d\n", rows, cols))
	case "tput":
		cols, rows := s.size()
		if len(args) > 0 && args[0] == "lines" {
			s.out(strconv.Itoa(rows) + "\n")
		} else {
			s.out(strconv.Itoa(cols) + "\n")
		}
	default:
		s.out(fmt.Sprintf("%s: %s: command not found\n", shellName, name))
		return 127, false
	}
	return 0, false
}

func (s *shellRun) resolve(p string) string {
	switch {
	case p == "~":
		return s.cfg.home()
	case strings.HasPrefix(p, "~/"):
		return path.Join(s.cfg.home(), p[2:])
	case strings.HasPrefix(p, "/"):
		return path.Clean(p)
	}
	return path.Join(s.cwd, p)
}

func (s *shellRun) ls(args []string) int {
	long, all := false, false
	var targets []string
	for _, a := range args {
		if strings.HasPrefix(a, "-") {
			long = long || strings.Contains(a, "l")
			all = all || strings.Contains(a, "a")
			continue
		}
		targets = append(targets, a)
	}
	if len(targets) == 0 {
		targets = []string{"."}
	}
	code := 0
	for i, t := range targets {
		p := s.resolve(t)
		fi, err := s.cfg.FS.Stat(p)
		if err != nil {
			s.out(fmt.Sprintf("ls: cannot access '%s': No such file or directory\n", t))
			code = 2
			continue
		}
		if len(targets) > 1 {
			if i > 0 {
				s.out("\n")
			}
			s.out(t + ":\n")
		}
		infos := []os.FileInfo{fi}
		if fi.IsDir() {
			infos, err = afero.ReadDir(s.cfg.FS, p)
			if err != nil {
				s.out(fmt.Sprintf("ls: cannot open directory '%s': Permission denied\n", t))
				code = 2
				continue
			}
		}
		var shown []os.FileInfo
		for _, e := range infos {
			if all || !strings.HasPrefix(e.Name(), ".") {
				shown = append(shown, e)
			}
		}
		sort.Slice(shown, func(i, j int) bool { return shown[i].Name() < shown[j].Name() })
		if long {
			s.lsLong(shown)
		} else {
			s.lsShort(shown)
		}
	}
	return code
}

func colored(fi os.FileInfo) string {
	if fi.IsDir() {
		return "\x1b[1;34m" + fi.Name() + "\x1b[0m"
	}
	return fi.Name()
}

func (s *shellRun) lsLong(infos []os.FileInfo) {
	var total int64
	for _, fi := range infos {
		total += (fi.Size() + 4095) / 4096 * 4
	}
	var b bytes.Buffer
	fmt.Fprintf(&b, "total %d\n", total)
	width := 1
	for _, fi := range infos {
		width = max(width, len(strconv.FormatInt(fi.Size(), 10)))
	}
	for _, fi := range infos {
		mode := fi.Mode().Perm()
		perm := []byte("-rw-r--r--")
		if fi.IsDir() {
			perm = []byte("drwxr-xr-x")
		} else if mode&0o111 != 0 {
			perm = []byte("-rwxr-xr-x")
		}
		size := fi.Size()
		if fi.IsDir() {
			size = 4096
		}
		when := fi.ModTime().Format("Jan _2 15:04")
		if time.Since(fi.ModTime()) > 180*24*time.Hour {
			when = fi.ModTime().Format("Jan _2  2006")
		}
		fmt.Fprintf(&b, "%s 1 %s %s %*d %s %s\n", perm, s.cfg.User, s.cfg.User, width, size, when, colored(fi))
	}
	s.out(b.String())
}

// lsShort prints names in columns, as ls does on a terminal.
func (s *shellRun) lsShort(infos []os.FileInfo) {
	if len(infos) == 0 {
		return
	}
	cols, _ := s.size()
	width := 1
	for _, fi := range infos {
		width = max(width, utf8.RuneCountInString(fi.Name())+2)
	}
	perRow := max(cols/width, 1)
	rows := (len(infos) + perRow - 1) / perRow
	var b strings.Builder
	for r := 0; r < rows; r++ {
		for c := 0; c < perRow; c++ {
			i := c*rows + r
			if i >= len(infos) {
				break
			}
			fi := infos[i]
			b.WriteString(colored(fi))
			if c < perRow-1 && (c+1)*rows+r < len(infos) {
				b.WriteString(strings.Repeat(" ", width-utf8.RuneCountInString(fi.Name())))
			}
		}
		b.WriteString("\n")
	}
	s.out(b.String())
}
