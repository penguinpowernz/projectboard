package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// The git section of the context drawer and the component page (gitview.go)
// shows the state of the git repository a component's folder is in: its
// branch and upstream, the last commit, the changed files and the remotes.
// It is read here by running git in the folder.

// gitTimeout caps each git command, so a hung repository (e.g. on a stale
// network mount) can't leave the section loading forever.
const gitTimeout = 5 * time.Second

// gitFile is one changed file in the working tree or index.
type gitFile struct {
	Code string // two-letter porcelain status, e.g. "M.", ".M", "R.", "??", "UU"
	Path string
	From string // the old path of a rename or copy, "" otherwise
}

// gitRemote is one remote and the URL it fetches from.
type gitRemote struct {
	Name string
	URL  string
}

// gitInfo is what the git section shows about a folder.
type gitInfo struct {
	Repo bool   // the folder is in a git work tree
	Root string // top of the work tree

	Branch   string // "" when detached
	OID      string // HEAD's commit, "" before the first commit
	Upstream string // e.g. "origin/main", "" if none is set
	Ahead    int
	Behind   int

	Staged     []gitFile
	Unstaged   []gitFile
	Untracked  []gitFile
	Conflicted []gitFile

	Remotes []gitRemote
	Stashes int

	// The last commit, if there is one.
	Hash    string
	Subject string
	Author  string
	When    string // relative, e.g. "3 hours ago"
}

// Clean reports whether nothing in the work tree differs from HEAD.
func (g *gitInfo) Clean() bool {
	return len(g.Staged)+len(g.Unstaged)+len(g.Untracked)+len(g.Conflicted) == 0
}

// errNoGit is returned when git isn't installed.
var errNoGit = errors.New("git is not installed")

// runGit runs git in dir and returns its standard output. Optional locks
// are off so reading the status never fights a git command the user runs.
func runGit(dir string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), gitTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_OPTIONAL_LOCKS=0", "GIT_TERMINAL_PROMPT=0", "LC_ALL=C")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if errors.Is(err, exec.ErrNotFound) {
		return nil, errNoGit
	}
	if ctx.Err() == context.DeadlineExceeded {
		return nil, errors.New("git took too long to answer")
	}
	if err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return nil, errors.New(msg)
		}
		return nil, err
	}
	return out, nil
}

// readGitInfo reads the git state of dir. A folder outside any repository
// gives Repo false and no error.
func readGitInfo(dir string) (*gitInfo, error) {
	if dir == "" {
		return &gitInfo{}, nil
	}
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		return nil, errors.New("the folder doesn't exist")
	}
	if _, err := exec.LookPath("git"); err != nil {
		return nil, errNoGit
	}
	out, err := runGit(dir, "rev-parse", "--show-toplevel")
	if err != nil {
		// Not a repository (or inside .git): nothing to show.
		return &gitInfo{}, nil
	}
	g := &gitInfo{Repo: true, Root: filepath.Clean(strings.TrimSpace(string(out)))}

	out, err = runGit(dir, "status", "--porcelain=v2", "--branch", "-z", "--untracked-files=all")
	if err != nil {
		return nil, err
	}
	parseGitStatus(g, out)

	if out, err := runGit(dir, "remote", "-v"); err == nil {
		g.Remotes = parseGitRemotes(string(out))
	}
	if g.OID != "" {
		if out, err := runGit(dir, "log", "-1", "--format=%h%x1f%s%x1f%an%x1f%cr"); err == nil {
			f := strings.SplitN(strings.TrimRight(string(out), "\n"), "\x1f", 4)
			if len(f) == 4 {
				g.Hash, g.Subject, g.Author, g.When = f[0], f[1], f[2], f[3]
			}
		}
	}
	if out, err := runGit(dir, "stash", "list", "--format=%h"); err == nil {
		g.Stashes = len(strings.Fields(string(out)))
	}
	return g, nil
}

// parseGitStatus fills g from the output of
// git status --porcelain=v2 --branch -z.
func parseGitStatus(g *gitInfo, out []byte) {
	recs := strings.Split(string(out), "\x00")
	for i := 0; i < len(recs); i++ {
		r := recs[i]
		if r == "" {
			continue
		}
		switch r[0] {
		case '#':
			parseGitBranchHeader(g, r)
		case '1': // 1 XY sub mH mI mW hH hI path
			if f := strings.SplitN(r, " ", 9); len(f) == 9 {
				addGitChange(g, gitFile{Code: f[1], Path: f[8]})
			}
		case '2': // 2 XY sub mH mI mW hH hI Xscore path, then the old path
			if f := strings.SplitN(r, " ", 10); len(f) == 10 {
				file := gitFile{Code: f[1], Path: f[9]}
				if i+1 < len(recs) {
					i++
					file.From = recs[i]
				}
				addGitChange(g, file)
			}
		case 'u': // u XY sub m1 m2 m3 mW h1 h2 h3 path
			if f := strings.SplitN(r, " ", 11); len(f) == 11 {
				g.Conflicted = append(g.Conflicted, gitFile{Code: f[1], Path: f[10]})
			}
		case '?':
			if len(r) > 2 {
				g.Untracked = append(g.Untracked, gitFile{Code: "??", Path: r[2:]})
			}
		}
	}
}

// addGitChange files a changed entry as staged, unstaged or both, by its
// index (X) and work tree (Y) status letters.
func addGitChange(g *gitInfo, f gitFile) {
	if len(f.Code) != 2 {
		return
	}
	if f.Code[0] != '.' {
		g.Staged = append(g.Staged, f)
	}
	if f.Code[1] != '.' {
		g.Unstaged = append(g.Unstaged, f)
	}
}

// parseGitBranchHeader reads one "# branch.*" line of the status.
func parseGitBranchHeader(g *gitInfo, r string) {
	f := strings.Fields(r)
	if len(f) < 3 {
		return
	}
	switch f[1] {
	case "branch.oid":
		if f[2] != "(initial)" {
			g.OID = f[2]
		}
	case "branch.head":
		if f[2] != "(detached)" {
			g.Branch = f[2]
		}
	case "branch.upstream":
		g.Upstream = f[2]
	case "branch.ab":
		if len(f) >= 4 {
			g.Ahead, _ = strconv.Atoi(strings.TrimPrefix(f[2], "+"))
			g.Behind, _ = strconv.Atoi(strings.TrimPrefix(f[3], "-"))
		}
	}
}

// parseGitRemotes reads git remote -v, keeping each remote's fetch URL.
func parseGitRemotes(out string) []gitRemote {
	var rs []gitRemote
	seen := map[string]bool{}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) < 2 || seen[f[0]] {
			continue
		}
		if len(f) >= 3 && f[2] != "(fetch)" {
			continue
		}
		seen[f[0]] = true
		rs = append(rs, gitRemote{Name: f[0], URL: f[1]})
	}
	return rs
}

// shortOID is the first few characters of a commit id.
func shortOID(oid string) string {
	if len(oid) > 7 {
		return oid[:7]
	}
	return oid
}
