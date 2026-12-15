// Copyright (c) 2026 <Alptekin Sünnetci - https://alptekin.sunnetci.net>

package ui

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"github.com/alptekinsunnetci/winSftpClient/internal/humanize"
	"github.com/alptekinsunnetci/winSftpClient/internal/transfer"
	"github.com/lxn/walk"
	"github.com/lxn/win"
	"golang.org/x/sys/windows"
)

type entryKind int

const (
	kindNormal entryKind = iota
	kindParent           // ".."
	kindDrive            // a drive in the "Bu bilgisayar" view
)

type fileEntry struct {
	Name    string
	Label   string // display text for drives
	Size    int64
	ModTime time.Time
	Mode    os.FileMode
	IsDir   bool
	IsLink  bool
	Kind    entryKind
}

// fileModel backs both the local and the remote file list.
type fileModel struct {
	walk.TableModelBase
	walk.SorterBase
	remote    bool
	showPerms bool // the server reports permissions (SFTP)
	items     []fileEntry
	sortCol   int
	sortOrder walk.SortOrder
	icons     *iconCache
}

func newFileModel(remote bool, icons *iconCache) *fileModel {
	return &fileModel{remote: remote, icons: icons}
}

func (m *fileModel) RowCount() int { return len(m.items) }

func (m *fileModel) Value(row, col int) interface{} {
	if row < 0 || row >= len(m.items) {
		return ""
	}
	e := &m.items[row]
	switch col {
	case 0:
		if e.Label != "" {
			return e.Label
		}
		return e.Name
	case 1:
		if e.IsDir || e.Kind != kindNormal {
			return ""
		}
		return humanize.Size(e.Size)
	case 2:
		if e.Kind != kindNormal {
			return ""
		}
		return humanize.Time(e.ModTime)
	case 3:
		if e.Kind != kindNormal || (m.remote && !m.showPerms) {
			return ""
		}
		return e.Mode.String()
	}
	return ""
}

func (m *fileModel) Image(row int) interface{} {
	if row < 0 || row >= len(m.items) {
		return nil
	}
	if ic := m.icons.forEntry(&m.items[row]); ic != nil {
		return ic
	}
	return nil
}

func (m *fileModel) Sort(col int, order walk.SortOrder) error {
	m.sortCol, m.sortOrder = col, order
	m.sortItems()
	return m.SorterBase.Sort(col, order)
}

func (m *fileModel) sortItems() {
	sort.SliceStable(m.items, func(i, j int) bool {
		a, b := &m.items[i], &m.items[j]
		// ".." stays on top and folders come before files, whatever the order.
		if (a.Kind == kindParent) != (b.Kind == kindParent) {
			return a.Kind == kindParent
		}
		if a.IsDir != b.IsDir {
			return a.IsDir
		}
		c := 0
		switch m.sortCol {
		case 1:
			c = cmpInt64(a.Size, b.Size)
		case 2:
			c = cmpInt64(a.ModTime.UnixNano(), b.ModTime.UnixNano())
		case 3:
			c = strings.Compare(a.Mode.String(), b.Mode.String())
		}
		if c == 0 {
			c = strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
		}
		if m.sortOrder == walk.SortDescending {
			c = -c
		}
		return c < 0
	})
}

func cmpInt64(a, b int64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

func (m *fileModel) setItems(items []fileEntry) {
	m.items = items
	m.sortItems()
	m.PublishRowsReset()
}

func (m *fileModel) indexOf(name string) int {
	for i := range m.items {
		if m.items[i].Kind == kindNormal && m.items[i].Name == name {
			return i
		}
	}
	return -1
}

func (m *fileModel) has(name string) (fileEntry, bool) {
	if i := m.indexOf(name); i >= 0 {
		return m.items[i], true
	}
	return fileEntry{}, false
}

func (m *fileModel) counts() (dirs, files int, size int64) {
	for _, e := range m.items {
		if e.Kind != kindNormal {
			continue
		}
		if e.IsDir {
			dirs++
		} else {
			files++
			size += e.Size
		}
	}
	return
}

// selectedEntries returns the real entries (no "..", no drives) selected in tv.
func selectedEntries(tv *walk.TableView, m *fileModel) []fileEntry {
	var out []fileEntry
	for _, i := range tv.SelectedIndexes() {
		if i >= 0 && i < len(m.items) && m.items[i].Kind == kindNormal {
			out = append(out, m.items[i])
		}
	}
	return out
}

// iconCache hands out shell icons per extension so remote files get the same
// icons Explorer would show, without the file having to exist locally.
type iconCache struct {
	byKey map[string]*walk.Icon
}

func newIconCache() *iconCache { return &iconCache{byKey: map[string]*walk.Icon{}} }

func (c *iconCache) get(key, path string, attrs uint32, useAttrs bool) *walk.Icon {
	if ic, ok := c.byKey[key]; ok {
		return ic
	}
	var shfi win.SHFILEINFO
	flags := uint32(win.SHGFI_ICON | win.SHGFI_SMALLICON)
	if useAttrs {
		flags |= win.SHGFI_USEFILEATTRIBUTES
	}
	var ic *walk.Icon
	p, _ := syscall.UTF16PtrFromString(path)
	if win.SHGetFileInfo(p, attrs, &shfi, uint32(unsafe.Sizeof(shfi)), flags) != 0 && shfi.HIcon != 0 {
		ic, _ = walk.NewIconFromHICONForDPI(shfi.HIcon, 96)
	}
	c.byKey[key] = ic
	return ic
}

func (c *iconCache) folder() *walk.Icon {
	return c.get("<dir>", "folder", windows.FILE_ATTRIBUTE_DIRECTORY, true)
}

func (c *iconCache) forEntry(e *fileEntry) *walk.Icon {
	switch {
	case e.Kind == kindDrive:
		return c.get("drive:"+e.Name, e.Name, 0, false)
	case e.Kind == kindParent, e.IsDir:
		return c.folder()
	}
	ext := strings.ToLower(filepath.Ext(e.Name))
	return c.get("ext:"+ext, "file"+ext, windows.FILE_ATTRIBUTE_NORMAL, true)
}

// transferModel lists the jobs of one session.
type transferModel struct {
	walk.TableModelBase
	jobs      []*transfer.Job
	connected func() bool
}

const (
	xferColDir = iota
	xferColName
	xferColTarget
	xferColSize
	xferColProgress
	xferColSpeed
	xferColStatus
)

func (m *transferModel) RowCount() int { return len(m.jobs) }

func (m *transferModel) Value(row, col int) interface{} {
	if row < 0 || row >= len(m.jobs) {
		return ""
	}
	j := m.jobs[row]
	state, err := j.State()
	switch col {
	case xferColDir:
		if j.Dir == transfer.Upload {
			return "↑ " + T("Yükleme")
		}
		return "↓ " + T("İndirme")
	case xferColName:
		return j.Name
	case xferColTarget:
		if j.Dir == transfer.Upload {
			return j.Remote
		}
		return j.Local
	case xferColSize:
		total := j.Total.Load()
		if total == 0 && state == transfer.JobQueued {
			return ""
		}
		if state == transfer.JobDone {
			return humanize.Size(total)
		}
		return humanize.Size(j.Done.Load()) + " / " + humanize.Size(total)
	case xferColProgress:
		return fmt.Sprintf("%d%%", jobPercent(j, state))
	case xferColSpeed:
		switch state {
		case transfer.JobRunning:
			s := humanize.Speed(j.Speed())
			if j.Speed() > 0 {
				if left := j.Total.Load() - j.Done.Load(); left > 0 {
					s += "  (" + humanize.Duration(time.Duration(float64(left)/j.Speed()*float64(time.Second))) + ")"
				}
			}
			return s
		case transfer.JobDone:
			started, finished := j.Times()
			if d := finished.Sub(started).Seconds(); d > 0 {
				return humanize.Speed(float64(j.Done.Load()) / d)
			}
		}
		return ""
	case xferColStatus:
		switch state {
		case transfer.JobQueued:
			if m.connected != nil && !m.connected() {
				return T("Sırada (bağlantı bekleniyor)")
			}
			return T("Sırada")
		case transfer.JobRunning:
			s := Tf("Aktarılıyor %d/%d", j.FilesDone.Load(), j.Files.Load())
			if cur := j.Current(); cur != "" {
				s += " — " + path.Base(cur) // remote paths always use "/"
			}
			return s
		case transfer.JobDone:
			started, finished := j.Times()
			return Tf("Tamamlandı (%s)", humanize.Duration(finished.Sub(started)))
		case transfer.JobFailed:
			if err != nil {
				return Tf("Hata: %s", err.Error())
			}
			return T("Hata")
		case transfer.JobCanceled:
			return T("İptal edildi")
		}
	}
	return ""
}

func jobPercent(j *transfer.Job, state transfer.JobState) int {
	if state == transfer.JobDone {
		return 100
	}
	total := j.Total.Load()
	if total <= 0 {
		return 0
	}
	p := int(j.Done.Load() * 100 / total)
	if p > 100 {
		p = 100
	}
	return p
}

func (m *transferModel) add(j *transfer.Job) {
	m.jobs = append(m.jobs, j)
	m.PublishRowsInserted(len(m.jobs)-1, len(m.jobs)-1)
}

func (m *transferModel) indexOf(j *transfer.Job) int {
	for i, x := range m.jobs {
		if x == j {
			return i
		}
	}
	return -1
}

func (m *transferModel) jobChanged(j *transfer.Job) {
	if i := m.indexOf(j); i >= 0 {
		m.PublishRowChanged(i)
	}
}

// removeFinished drops completed/canceled jobs (failed ones too if all is set).
func (m *transferModel) removeFinished(includeFailed bool) {
	keep := m.jobs[:0]
	for _, j := range m.jobs {
		s, _ := j.State()
		if s == transfer.JobDone || s == transfer.JobCanceled || (includeFailed && s == transfer.JobFailed) {
			continue
		}
		keep = append(keep, j)
	}
	for i := len(keep); i < len(m.jobs); i++ {
		m.jobs[i] = nil
	}
	m.jobs = keep
	m.PublishRowsReset()
}

// tick refreshes speed estimates and repaints active rows.
func (m *transferModel) tick(now time.Time) (active int, speed float64) {
	for i, j := range m.jobs {
		state, _ := j.State()
		switch state {
		case transfer.JobQueued:
			active++
		case transfer.JobRunning:
			active++
			speed += j.SampleSpeed(now)
			m.PublishRowChanged(i)
		}
	}
	return active, speed
}

func (m *transferModel) activeCount() int {
	n := 0
	for _, j := range m.jobs {
		if j.Active() {
			n++
		}
	}
	return n
}

// progressPainter draws a progress bar inside the "İlerleme" cell.
type progressPainter struct {
	model    *transferModel
	tv       **walk.TableView
	border   *walk.CosmeticPen
	barBrush *walk.SolidColorBrush
	errBrush *walk.SolidColorBrush
	track    *walk.SolidColorBrush
}

func newProgressPainter(model *transferModel, tv **walk.TableView) *progressPainter {
	p := &progressPainter{model: model, tv: tv}
	p.border, _ = walk.NewCosmeticPen(walk.PenSolid, walk.RGB(188, 188, 188))
	p.barBrush, _ = walk.NewSolidColorBrush(walk.RGB(6, 176, 37))
	p.errBrush, _ = walk.NewSolidColorBrush(walk.RGB(218, 38, 38))
	p.track, _ = walk.NewSolidColorBrush(walk.RGB(230, 230, 230))
	return p
}

func (p *progressPainter) StyleCell(style *walk.CellStyle) {
	row := style.Row()
	if row < 0 || row >= len(p.model.jobs) || p.border == nil || p.barBrush == nil {
		return
	}
	j := p.model.jobs[row]
	state, _ := j.State()
	pct := jobPercent(j, state)

	canvas := style.Canvas()
	if canvas == nil {
		return
	}
	b := style.BoundsPixels()
	if bg, err := walk.NewSolidColorBrush(style.BackgroundColor); err == nil {
		canvas.FillRectanglePixels(bg, b)
		bg.Dispose()
	}

	dpi := canvas.DPI()
	pad := 3 * dpi / 96
	bar := walk.Rectangle{X: b.X + pad, Y: b.Y + pad, Width: b.Width - 2*pad, Height: b.Height - 2*pad}
	if bar.Width <= 2 || bar.Height <= 2 {
		return
	}
	canvas.FillRectanglePixels(p.track, bar)
	brush := p.barBrush
	if state == transfer.JobFailed || state == transfer.JobCanceled {
		brush = p.errBrush
	}
	if w := bar.Width * pct / 100; w > 0 {
		canvas.FillRectanglePixels(brush, walk.Rectangle{X: bar.X, Y: bar.Y, Width: w, Height: bar.Height})
	}
	canvas.DrawRectanglePixels(p.border, bar)

	var font *walk.Font
	if tv := *p.tv; tv != nil {
		font = tv.Font()
	}
	if font != nil {
		canvas.DrawTextPixels(fmt.Sprintf("%d%%", pct), font, walk.RGB(20, 20, 20), bar,
			walk.TextCenter|walk.TextVCenter|walk.TextSingleLine)
	}
}
