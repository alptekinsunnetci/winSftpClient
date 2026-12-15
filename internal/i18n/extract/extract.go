// Copyright (c) 2026 <Alptekin Sünnetci - https://alptekin.sunnetci.net>

// Package extract finds the translatable messages in the program's source:
// the constant first arguments of i18n.T, Tf, N and E (and of the T/Tf
// helpers some packages define). The catalog test and tools/i18n use it.
package extract

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// Message is one translatable string and where it is used first.
type Message struct {
	Text string
	Pos  string // file:line:column
	// Code is the source line, as context for translators.
	Code string
}

var markers = map[string]bool{"T": true, "Tf": true, "N": true, "E": true}

// Files lists the non-test Go files of the program under root (the module
// directory): internal and cmd, without testutil and the catalogs.
func Files(root string) ([]string, error) {
	var files []string
	for _, dir := range []string{"internal", "cmd"} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() && (d.Name() == "testutil" || d.Name() == "extract") {
				return filepath.SkipDir
			}
			if !d.IsDir() && strings.HasSuffix(p, ".go") && !strings.HasSuffix(p, "_test.go") && !strings.HasPrefix(d.Name(), "catalog_") {
				files = append(files, p)
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return files, nil
}

// constString evaluates a string literal or a + concatenation of them.
func constString(e ast.Expr) (string, bool) {
	switch e := e.(type) {
	case *ast.BasicLit:
		if e.Kind != token.STRING {
			return "", false
		}
		s, err := strconv.Unquote(e.Value)
		return s, err == nil
	case *ast.BinaryExpr:
		if e.Op != token.ADD {
			return "", false
		}
		a, ok1 := constString(e.X)
		b, ok2 := constString(e.Y)
		return a + b, ok1 && ok2
	case *ast.ParenExpr:
		return constString(e.X)
	}
	return "", false
}

func markerName(call *ast.CallExpr) string {
	switch f := call.Fun.(type) {
	case *ast.Ident:
		if markers[f.Name] {
			return f.Name
		}
	case *ast.SelectorExpr:
		if x, ok := f.X.(*ast.Ident); ok && x.Name == "i18n" && markers[f.Sel.Name] {
			return f.Sel.Name
		}
	}
	return ""
}

// Result is what Scan found.
type Result struct {
	// Messages in source order; the same text may appear more than once.
	Messages []Message
	// Unmarked are string literals that look like Turkish UI text but are
	// not inside a marker call.
	Unmarked []Message
	// Problems are marker calls whose argument is not a constant (other
	// than T, which may translate a value marked elsewhere).
	Problems []string
}

// Scan parses files and collects the messages.
func Scan(files []string) (Result, error) {
	var res Result
	fset := token.NewFileSet()
	for _, path := range files {
		src, err := readFile(path)
		if err != nil {
			return res, err
		}
		lines := strings.Split(src, "\n")
		code := func(pos token.Position) string {
			if pos.Line-1 < len(lines) {
				return strings.TrimSpace(lines[pos.Line-1])
			}
			return ""
		}
		f, err := parser.ParseFile(fset, path, src, parser.ParseComments)
		if err != nil {
			return res, err
		}
		inMarker := map[ast.Node]bool{}
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || markerName(call) == "" || len(call.Args) == 0 {
				return true
			}
			s, ok := constString(call.Args[0])
			if !ok {
				if markerName(call) != "T" {
					res.Problems = append(res.Problems, fset.Position(call.Pos()).String()+": "+markerName(call)+" needs a constant string")
				}
				return true
			}
			pos := fset.Position(call.Pos())
			res.Messages = append(res.Messages, Message{Text: s, Pos: pos.String(), Code: code(pos)})
			ast.Inspect(call.Args[0], func(m ast.Node) bool {
				inMarker[m] = true
				return true
			})
			return true
		})
		ast.Inspect(f, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.ImportSpec, *ast.Field:
				return false // import paths, struct tags
			case *ast.BasicLit:
				if n.Kind != token.STRING || inMarker[n] {
					return true
				}
				s, err := strconv.Unquote(n.Value)
				if err == nil && looksTurkish(s) {
					pos := fset.Position(n.Pos())
					res.Unmarked = append(res.Unmarked, Message{Text: s, Pos: pos.String(), Code: code(pos)})
				}
			}
			return true
		})
	}
	return res, nil
}

// Keys returns the distinct message texts with their first use.
func (r Result) Keys() []Message {
	seen := map[string]bool{}
	var out []Message
	for _, m := range r.Messages {
		if !seen[m.Text] {
			seen[m.Text] = true
			out = append(out, m)
		}
	}
	return out
}

var turkishLetters = regexp.MustCompile(`[çğıöşüÇĞİÖŞÜ]`)

// notUIExact lists literals that are never translated: the languages' own
// names in the language menu.
var notUIExact = map[string]bool{"Türkçe": true}

// notUIContains lists Turkish-looking literals that are not UI text.
var notUIContains = []string{
	"Alptekin Sünnetci", // author name in the copyright line
}

func looksTurkish(s string) bool {
	if !turkishLetters.MatchString(s) || notUIExact[s] {
		return false
	}
	for _, x := range notUIContains {
		if strings.Contains(s, x) {
			return false
		}
	}
	return true
}

var verbRE = regexp.MustCompile(`%[-+# 0]*(\d+|\*)?(\.(\d+|\*))?[a-zA-Z]`)

// Verbs returns the fmt verbs of s in order ("%%" excluded).
func Verbs(s string) []string {
	return verbRE.FindAllString(strings.ReplaceAll(s, "%%", ""), -1)
}
