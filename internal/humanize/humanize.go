// Copyright (c) 2026 <Alptekin Sünnetci - https://alptekin.sunnetci.net>

// Package humanize formats sizes, speeds, times and durations for display.
package humanize

import (
	"fmt"
	"time"

	"github.com/alptekinsunnetci/winSftpClient/internal/i18n"
)

func Size(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for v := n / unit; v >= unit; v /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "KMGTPE"[exp])
}

func Speed(bps float64) string {
	if bps <= 0 {
		return ""
	}
	return Size(int64(bps)) + "/s"
}

func Time(t time.Time) string {
	if t.IsZero() || t.Unix() <= 0 {
		return ""
	}
	// The layout itself is translated: day.month in most of our languages,
	// ISO year-month-day in English.
	return t.Local().Format(i18n.T("02.01.2006 15:04"))
}

func Duration(d time.Duration) string {
	if d < 0 {
		return ""
	}
	d = d.Round(time.Second)
	h := int(d.Hours())
	m := int(d.Minutes()) % 60
	s := int(d.Seconds()) % 60
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, m, s)
	}
	return fmt.Sprintf("%d:%02d", m, s)
}
