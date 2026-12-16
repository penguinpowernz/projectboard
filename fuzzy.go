package main

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
)

// dirIndex is a background-built list of directories under $HOME, used by
// the path picker for fuzzy finding. Paths are stored relative to home.
type dirIndex struct {
	home string

	mu       sync.Mutex
	dirs     []string // relative to home, append-only during a scan
	scanning bool
	scanned  time.Time
	onChange []func()
}

const (
	indexMaxDirs  = 400000
	indexMaxDepth = 10
	indexRescan   = 2 * time.Minute
)

// Directory names never descended into: noise for picking a project folder.
var indexSkip = map[string]bool{
	"node_modules": true, "vendor": true, "__pycache__": true, "venv": true,
	"site-packages": true, "target": true, "snap": true, "Trash": true,
}

var homeIndex = newDirIndex()

func newDirIndex() *dirIndex {
	home, _ := os.UserHomeDir()
	return &dirIndex{home: home}
}

// Refresh starts a scan if none is running and the last one is stale.
func (x *dirIndex) Refresh() {
	x.mu.Lock()
	if x.home == "" || x.scanning || (!x.scanned.IsZero() && time.Since(x.scanned) < indexRescan) {
		x.mu.Unlock()
		return
	}
	x.scanning = true
	x.mu.Unlock()
	go x.scan()
}

// Subscribe registers fn to be called (from the scan goroutine) as the index
// grows and when it finishes. The returned func unsubscribes.
func (x *dirIndex) Subscribe(fn func()) func() {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.onChange = append(x.onChange, fn)
	i := len(x.onChange) - 1
	return func() {
		x.mu.Lock()
		defer x.mu.Unlock()
		if i < len(x.onChange) {
			x.onChange[i] = nil
		}
	}
}

func (x *dirIndex) notify() {
	x.mu.Lock()
	fns := append([]func(){}, x.onChange...)
	x.mu.Unlock()
	for _, f := range fns {
		if f != nil {
			f()
		}
	}
}

// Snapshot returns the current directory list and whether a scan is running.
func (x *dirIndex) Snapshot() ([]string, bool) {
	x.mu.Lock()
	defer x.mu.Unlock()
	return x.dirs, x.scanning
}

// scan walks $HOME breadth-first so shallow directories are found first.
func (x *dirIndex) scan() {
	var found []string
	queue := []string{""}
	depth := map[string]int{"": 0}
	lastNotify := time.Now()
	publish := func() {
		x.mu.Lock()
		x.dirs = found
		x.mu.Unlock()
	}
	for len(queue) > 0 && len(found) < indexMaxDirs {
		rel := queue[0]
		queue = queue[1:]
		ents, err := os.ReadDir(filepath.Join(x.home, rel))
		if err != nil {
			continue
		}
		for _, e := range ents {
			name := e.Name()
			if !e.IsDir() || strings.HasPrefix(name, ".") || indexSkip[name] {
				continue
			}
			child := name
			if rel != "" {
				child = rel + "/" + name
			}
			if name == "mod" && strings.HasSuffix(rel, "pkg") { // Go module cache
				continue
			}
			found = append(found, child)
			// Bare git repos are listed but not descended into.
			if d := depth[rel] + 1; d < indexMaxDepth && !strings.HasSuffix(name, ".git") {
				depth[child] = d
				queue = append(queue, child)
			}
		}
		delete(depth, rel)
		if time.Since(lastNotify) > 250*time.Millisecond {
			publish()
			x.notify()
			lastNotify = time.Now()
		}
	}
	x.mu.Lock()
	x.dirs = found
	x.scanning = false
	x.scanned = time.Now()
	x.mu.Unlock()
	x.notify()
}

// ------------------------------------------------------------- matching

type match struct {
	path  string // absolute
	score int
}

// fuzzyScore scores how well pattern matches s as a subsequence, or returns
// ok=false. Matches at word boundaries, consecutive runs and matches inside
// the last path element score higher; long paths score slightly lower.
func fuzzyScore(pattern, s string, caseSensitive bool) (int, bool) {
	p := []rune(pattern)
	r := []rune(s)
	if !caseSensitive {
		for i := range r {
			r[i] = unicode.ToLower(r[i])
		}
	}
	if len(p) == 0 {
		return 0, true
	}

	// Forward pass: is it a subsequence at all, and where does it end?
	pi, end := 0, -1
	for i := 0; i < len(r) && pi < len(p); i++ {
		if r[i] == p[pi] {
			pi++
			if pi == len(p) {
				end = i
			}
		}
	}
	if pi < len(p) {
		return 0, false
	}
	// Prefer the latest possible match (closest to the basename): find the
	// last occurrence of the final rune, then walk backwards from there.
	for i := len(r) - 1; i > end; i-- {
		if r[i] == p[len(p)-1] {
			end = i
			break
		}
	}
	pos := make([]int, len(p))
	pi = len(p) - 1
	for i := end; i >= 0 && pi >= 0; i-- {
		if r[i] == p[pi] {
			pos[pi] = i
			pi--
		}
	}
	if pi >= 0 { // can't happen, but be safe
		return 0, false
	}

	baseStart := strings.LastIndex(s, "/") + 1
	baseStart = len([]rune(s[:baseStart]))

	score := 0
	for k, i := range pos {
		score += 16
		if i == 0 || isBoundary(r[i-1]) {
			score += 10
		}
		if k > 0 {
			if pos[k-1] == i-1 {
				score += 12
			} else {
				score -= min(i-pos[k-1]-1, 12)
			}
		}
		if i >= baseStart {
			score += 6
		}
	}
	base := string(r[baseStart:])
	switch {
	case base == pattern:
		score += 60
	case strings.HasPrefix(base, pattern):
		score += 30
	case strings.Contains(base, pattern):
		score += 15
	}
	score -= len(r) / 6
	score -= 2 * strings.Count(s, "/")
	return score, true
}

func isBoundary(c rune) bool {
	return c == '/' || c == '-' || c == '_' || c == '.' || c == ' '
}

// searchPaths returns up to limit directories matching query, best first.
// The query may be a fuzzy pattern (space-separated terms must all match)
// or a literal path starting with / or ~, which is completed directly.
func searchPaths(query string, limit int) []match {
	query = strings.TrimSpace(query)
	home := homeIndex.home
	seen := map[string]bool{}
	var out []match
	add := func(p string, score int) {
		if !seen[p] {
			seen[p] = true
			out = append(out, match{p, score})
		}
	}

	// Literal path: the path itself (if it exists), then its matching children.
	if strings.HasPrefix(query, "/") || strings.HasPrefix(query, "~") {
		exp := expandPath(query)
		if fi, err := os.Stat(exp); err == nil && fi.IsDir() {
			add(exp, 1<<30)
		}
		dir, prefix := exp, ""
		if !strings.HasSuffix(query, "/") {
			dir, prefix = filepath.Dir(exp), strings.ToLower(filepath.Base(exp))
		}
		if ents, err := os.ReadDir(dir); err == nil {
			for _, e := range ents {
				if !e.IsDir() {
					if e.Type()&os.ModeSymlink == 0 {
						continue
					}
					if fi, err := os.Stat(filepath.Join(dir, e.Name())); err != nil || !fi.IsDir() {
						continue
					}
				}
				name := strings.ToLower(e.Name())
				if prefix == "" && strings.HasPrefix(name, ".") {
					continue
				}
				switch {
				case strings.HasPrefix(name, prefix):
					add(filepath.Join(dir, e.Name()), 1<<29-len(name))
				case prefix != "" && strings.Contains(name, prefix):
					add(filepath.Join(dir, e.Name()), 1<<28-len(name))
				}
			}
		}
		sort.SliceStable(out, func(i, j int) bool { return out[i].score > out[j].score })
		if len(out) > limit {
			out = out[:limit]
		}
		// Also fuzzy-match the text relative to home, for "~/sr/pb" style input.
		if rel, ok := strings.CutPrefix(exp, home+"/"); ok && len(out) < limit {
			for _, m := range fuzzySearch(rel, limit-len(out)) {
				add(m.path, m.score)
			}
		}
		return out
	}

	if query == "" {
		return nil
	}
	return fuzzySearch(query, limit)
}

func fuzzySearch(query string, limit int) []match {
	terms := strings.Fields(query)
	caseSensitive := strings.ToLower(query) != query
	dirs, _ := homeIndex.Snapshot()
	home := homeIndex.home

	var res []match
	for _, d := range dirs {
		total := 0
		ok := true
		for _, t := range terms {
			s, m := fuzzyScore(t, d, caseSensitive)
			if !m {
				ok = false
				break
			}
			total += s
		}
		if ok {
			res = append(res, match{home + "/" + d, total})
		}
	}
	sort.SliceStable(res, func(i, j int) bool { return res[i].score > res[j].score })
	if len(res) > limit {
		res = res[:limit]
	}
	return res
}

// tildePath shows a path relative to home as ~/...
func tildePath(p string) string {
	home := homeIndex.home
	if home != "" && (p == home || strings.HasPrefix(p, home+"/")) {
		return "~" + p[len(home):]
	}
	return p
}
