// Copyright (c) 2026 <Alptekin Sünnetci - https://alptekin.sunnetci.net>

package extract

import "os"

func readFile(path string) (string, error) {
	b, err := os.ReadFile(path)
	return string(b), err
}
