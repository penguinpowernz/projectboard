package main

import (
	"bytes"
	"debug/elf"
	"debug/macho"
	"debug/pe"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// Limits on a binaries search, so a huge folder can't hang it.
const (
	binariesMaxDepth    = 6                // folders below the top
	binariesMaxEntries  = 50000            // files and folders looked at
	binariesMaxTime     = 4 * time.Second  // wall time
	binariesReloadEvery = 30 * time.Second // how stale the section may get
	binariesMaxRows     = 60               // rows listed; the rest are counted
)

// binariesSkipDirs are folders never searched: dependencies, caches and
// build scratch that are big and hold no binaries of the component's own.
// Hidden folders (".git", ".cache", …) are skipped as well.
var binariesSkipDirs = map[string]bool{
	"node_modules":     true,
	"vendor":           true,
	"__pycache__":      true,
	"venv":             true,
	"site-packages":    true,
	"bower_components": true,
	"incremental":      true, // cargo
	"deps":             true, // cargo's target/*/deps: hashed test binaries
}

var soName = regexp.MustCompile(`\.so(\.[0-9]+)*$`)

// findBinaries lists the compiled executables (ELF, Mach-O or PE programs,
// not scripts or shared libraries) under dir, as absolute paths in order.
// Hidden and dependency folders are skipped, symlinks are not followed, and
// the search stops early (returning what it found) past binariesMaxDepth,
// binariesMaxEntries or binariesMaxTime.
func findBinaries(dir string) ([]string, error) {
	out, _, err := findBinariesLimited(dir)
	return out, err
}

// findBinariesLimited is findBinaries that also says whether a limit cut
// the search short.
func findBinariesLimited(dir string) (bins []string, truncated bool, err error) {
	root, err := filepath.Abs(dir)
	if err != nil {
		return nil, false, err
	}
	st, err := os.Stat(root)
	if err != nil {
		return nil, false, err
	}
	if !st.IsDir() {
		return nil, false, fmt.Errorf("%s is not a folder", tildePath(root))
	}
	deadline := time.Now().Add(binariesMaxTime)
	entries := 0
	errStop := errors.New("stop")

	walkErr := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			// An unreadable folder or file is passed over, not fatal.
			if d != nil && d.IsDir() && path != root {
				return fs.SkipDir
			}
			if path == root {
				return err
			}
			return nil
		}
		entries++
		if entries > binariesMaxEntries || (entries%256 == 0 && time.Now().After(deadline)) {
			truncated = true
			return errStop
		}
		if d.IsDir() {
			if path == root {
				return nil
			}
			name := d.Name()
			if strings.HasPrefix(name, ".") || binariesSkipDirs[name] {
				return fs.SkipDir
			}
			rel, _ := filepath.Rel(root, path)
			if strings.Count(rel, string(filepath.Separator))+1 > binariesMaxDepth {
				return fs.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() { // symlinks, sockets, devices…
			return nil
		}
		if soName.MatchString(d.Name()) {
			return nil
		}
		info, err := d.Info()
		if err != nil || info.Size() < 64 {
			return nil
		}
		if runtime.GOOS != "windows" && info.Mode().Perm()&0o111 == 0 {
			return nil
		}
		if isBinaryExecutable(path) {
			bins = append(bins, path)
		}
		return nil
	})
	if walkErr != nil && walkErr != errStop {
		return nil, false, walkErr
	}
	sort.Strings(bins)
	return bins, truncated, nil
}

// isBinaryExecutable reports whether the file at path is a compiled program:
// an ELF executable (ET_EXEC, or a PIE: ET_DYN with an interpreter), a
// Mach-O executable, or a PE image that isn't a DLL.
func isBinaryExecutable(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	var magic [4]byte
	if _, err := io.ReadFull(f, magic[:]); err != nil {
		return false
	}
	switch {
	case bytes.Equal(magic[:], []byte("\x7fELF")):
		ef, err := elf.NewFile(f)
		if err != nil {
			return false
		}
		switch ef.Type {
		case elf.ET_EXEC:
			return true
		case elf.ET_DYN:
			for _, p := range ef.Progs {
				if p.Type == elf.PT_INTERP {
					return true
				}
			}
		}
		return false
	case isMachOMagic(magic):
		if mf, err := macho.NewFile(f); err == nil {
			return mf.Type == macho.TypeExec
		}
		if ff, err := macho.NewFatFile(f); err == nil {
			for _, a := range ff.Arches {
				if a.Type == macho.TypeExec {
					return true
				}
			}
		}
		return false
	case magic[0] == 'M' && magic[1] == 'Z':
		pf, err := pe.NewFile(f)
		if err != nil {
			return false
		}
		return pf.Characteristics&pe.IMAGE_FILE_DLL == 0 &&
			pf.Characteristics&pe.IMAGE_FILE_EXECUTABLE_IMAGE != 0
	}
	return false
}

func isMachOMagic(m [4]byte) bool {
	switch string(m[:]) {
	case "\xfe\xed\xfa\xce", "\xce\xfa\xed\xfe", // 32-bit
		"\xfe\xed\xfa\xcf", "\xcf\xfa\xed\xfe", // 64-bit
		"\xca\xfe\xba\xbe": // fat (also a Java class; NewFatFile tells them apart)
		return true
	}
	return false
}

// binaryFile is one found binary, with its size for the row.
type binaryFile struct {
	Path string // absolute
	Rel  string // relative to the component folder
	Size int64
}

// binariesModule is the "Binaries" section shown for a component: every
// compiled executable in its folder, each with a button that copies its
// full path. The search runs off the UI thread.
type binariesModule struct {
	u   *ui
	obj *fyne.Container

	dir       string
	loaded    time.Time
	gen       int
	bins      []binaryFile
	done      bool // a search of dir has answered
	truncated bool
	err       error

	onChanged func()
}

func newBinariesModule(u *ui) componentModule {
	m := &binariesModule{u: u, obj: container.NewVBox()}
	m.showNote("Loading…", false)
	return m
}

func (m *binariesModule) ID() string                { return "binaries" }
func (m *binariesModule) Object() fyne.CanvasObject { return m.obj }
func (m *binariesModule) SetOnChanged(f func())     { m.onChanged = f }

func (m *binariesModule) Title() string {
	if !m.done || m.err != nil {
		return "Binaries"
	}
	if m.truncated {
		return fmt.Sprintf("Binaries (%d+)", len(m.bins))
	}
	return fmt.Sprintf("Binaries (%d)", len(m.bins))
}

func (m *binariesModule) Load(c *Component, force bool) {
	dir := c.Path
	if !force && dir == m.dir && time.Since(m.loaded) < binariesReloadEvery {
		return
	}
	if dir != m.dir {
		m.bins, m.done, m.err, m.truncated = nil, false, nil, false
		m.showNote("Loading…", false)
		m.changed()
	}
	m.dir, m.loaded = dir, time.Now()
	m.gen++
	gen := m.gen
	if dir == "" {
		m.done, m.err = true, errors.New("no folder")
		m.render()
		m.changed()
		return
	}
	go func() {
		paths, truncated, err := findBinariesLimited(dir)
		bins := make([]binaryFile, 0, len(paths))
		for _, p := range paths {
			b := binaryFile{Path: p, Rel: p}
			if rel, err := filepath.Rel(dir, p); err == nil {
				b.Rel = rel
			}
			if st, err := os.Stat(p); err == nil {
				b.Size = st.Size()
			}
			bins = append(bins, b)
		}
		fyne.Do(func() {
			if gen != m.gen {
				return
			}
			m.bins, m.truncated, m.err, m.done = bins, truncated, err, true
			m.render()
			m.changed()
		})
	}()
}

func (m *binariesModule) changed() {
	if m.onChanged != nil {
		m.onChanged()
	}
}

func (m *binariesModule) reload() {
	if m.dir != "" {
		m.Load(&Component{Path: m.dir}, true)
	}
}

func (m *binariesModule) showNote(text string, isErr bool) {
	m.obj.Objects = []fyne.CanvasObject{m.note(text, isErr)}
	m.obj.Refresh()
}

func (m *binariesModule) note(text string, isErr bool) *widget.Label {
	l := widget.NewLabel(text)
	l.Wrapping = fyne.TextWrapWord
	l.Importance = widget.LowImportance
	if isErr {
		l.Importance = widget.DangerImportance
	}
	return l
}

func (m *binariesModule) render() {
	refresh := newIconButton("", theme.ViewRefreshIcon(), m.reload)
	refresh.Importance = widget.LowImportance

	var head fyne.CanvasObject
	switch {
	case m.err != nil:
		head = m.note("Couldn't search for binaries: "+m.err.Error(), true)
	case len(m.bins) == 0:
		head = m.note("No binaries found", false)
	default:
		s := fmt.Sprintf("%d binar%s", len(m.bins), map[bool]string{true: "y", false: "ies"}[len(m.bins) == 1])
		if m.truncated {
			s += " · search stopped early"
		}
		head = gitMeta(s)
	}
	if m.truncated && len(m.bins) == 0 && m.err == nil {
		head = m.note("No binaries found (search stopped early: folder too big)", false)
	}
	rows := []fyne.CanvasObject{container.NewBorder(nil, nil, nil, refresh, head)}

	for i, b := range m.bins {
		if i == binariesMaxRows {
			rows = append(rows, gitMeta(fmt.Sprintf("… and %d more", len(m.bins)-binariesMaxRows)))
			break
		}
		path := b.Path
		copyBtn := newIconButton("", theme.ContentCopyIcon(), func() {
			m.u.app.Clipboard().SetContent(path)
			m.u.toast.show("Copied " + tildePath(path))
		})
		copyBtn.Importance = widget.LowImportance
		name := widget.NewLabel(b.Rel)
		name.TextStyle = fyne.TextStyle{Monospace: true}
		name.Truncation = fyne.TextTruncateEllipsis
		size := widget.NewLabel(binariesSize(b.Size))
		size.Importance = widget.LowImportance
		row := container.NewBorder(nil, nil, nil, container.NewHBox(size, copyBtn), name)
		rows = append(rows, container.New(layout.NewCustomPaddedLayout(-6, -6, 0, 0), row))
	}
	m.obj.Objects = rows
	m.obj.Refresh()
}

// binariesSize is a file size for a row, e.g. "12.3 MB".
func binariesSize(n int64) string {
	const k = 1024
	switch {
	case n < k:
		return fmt.Sprintf("%d B", n)
	case n < k*k:
		return fmt.Sprintf("%.1f KB", float64(n)/k)
	case n < k*k*k:
		return fmt.Sprintf("%.1f MB", float64(n)/(k*k))
	}
	return fmt.Sprintf("%.1f GB", float64(n)/(k*k*k))
}
