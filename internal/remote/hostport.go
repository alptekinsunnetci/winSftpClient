// Copyright (c) 2026 <Alptekin Sünnetci - https://alptekin.sunnetci.net>

package remote

import (
	"net"
	"strconv"
	"strings"
)

// SplitHostPort accepts "host", "host:port", "[v6]:port" or a bare IPv6
// address and defaults the port to 22.
func SplitHostPort(s string) (string, int) {
	s = strings.TrimSpace(s)
	if h, p, err := net.SplitHostPort(s); err == nil {
		if n, err := strconv.Atoi(p); err == nil && n > 0 && n < 65536 {
			return h, n
		}
		return h, 22
	}
	return strings.Trim(s, "[]"), 22
}
