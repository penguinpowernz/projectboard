package main

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"fyne.io/fyne/v2"
)

// Daemons: binaries from a component's folder run as children of the app,
// each started straight with exec (no shell, never sudo), in its own
// process group so a stop reaches anything it forked. What enforces "no way
// of gaining privileges" is no_new_privs, set by the __daemon-exec step
// (daemonexec.go) just before the binary runs; the name deny list and the
// setuid check below only give friendlier early errors. The specs are saved in the component's context (model.go);
// whether they are running lives only here, in one manager shared by the
// drawer's and the page's sections.

// DaemonSpec is a daemon set up for a component: a binary inside the
// component's folder and the arguments it is started with.
type DaemonSpec struct {
	ID     string   `json:"id"`
	Binary string   `json:"binary"` // absolute path
	Args   []string `json:"args,omitempty"`
}

// daemonStopWait is how long a stopped daemon gets after SIGTERM before its
// process group is sent SIGKILL.
var daemonStopWait = 3 * time.Second

// daemonPollEvery is how often the stats of running daemons are read.
const daemonPollEvery = 2 * time.Second

// daemonLogLines is how many lines of a daemon's output are kept.
const daemonLogLines = 200

// clockTicks is USER_HZ, the unit of the CPU times in /proc/<pid>/stat
// (100 on every Linux the app runs on).
const clockTicks = 100

// deniedBinaries are names that would run something with more privileges.
var deniedBinaries = map[string]bool{
	"sudo": true, "su": true, "doas": true, "pkexec": true, "runuser": true,
	"sudoedit": true, "setpriv": true, "capsh": true,
}

// daemonStatus is a copy of what is known about a daemon's process.
type daemonStatus struct {
	Running bool
	PID     int
	Started time.Time
	Exited  bool   // it ran and has ended
	Stopped bool   // it ended because it was stopped from here
	Exit    string // how it ended, e.g. "exit 1", "signal: killed"
	Err     string // why it couldn't be started

	RSS   uint64   // bytes, summed over its process group
	CPU   float64  // percent of one core, over the last poll
	Ports []string // listening ports, e.g. ":8080", ":53/udp"
}

// daemonProc is a started daemon.
type daemonProc struct {
	compID string
	cmd    *exec.Cmd
	done   chan struct{} // closed once it has been reaped
	log    *lineRing
	st     daemonStatus

	lastTicks uint64
	lastAt    time.Time
}

// daemonManager keeps the daemons the app has started, by spec ID.
type daemonManager struct {
	mu        sync.Mutex
	procs     map[string]*daemonProc
	listeners []func()
	polling   bool
}

// daemons is the app's one manager.
var daemons = newDaemonManager()

func newDaemonManager() *daemonManager {
	return &daemonManager{procs: map[string]*daemonProc{}}
}

// stopAllDaemons stops every running daemon, waiting for them (SIGKILL
// after daemonStopWait). Called when the app quits.
func stopAllDaemons() { daemons.stopAll() }

// subscribe adds f, called on the UI thread whenever a daemon starts,
// ends or has new stats.
func (m *daemonManager) subscribe(f func()) {
	m.mu.Lock()
	m.listeners = append(m.listeners, f)
	m.mu.Unlock()
}

// notify tells the listeners, on the UI thread.
func (m *daemonManager) notify() {
	m.mu.Lock()
	ls := append([]func(){}, m.listeners...)
	m.mu.Unlock()
	if len(ls) == 0 {
		return
	}
	fyne.Do(func() {
		for _, f := range ls {
			f()
		}
	})
}

// status returns what is known of the daemon with spec ID id; ok is false
// if it was never started.
func (m *daemonManager) status(id string) (st daemonStatus, ok bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p := m.procs[id]
	if p == nil {
		return daemonStatus{}, false
	}
	st = p.st
	st.Ports = append([]string(nil), p.st.Ports...)
	return st, true
}

// logText returns the last lines the daemon wrote.
func (m *daemonManager) logText(id string) string {
	m.mu.Lock()
	p := m.procs[id]
	m.mu.Unlock()
	if p == nil {
		return ""
	}
	return strings.Join(p.log.lines(), "\n")
}

// running counts the running daemons among specs.
func (m *daemonManager) running(specs []*DaemonSpec) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, s := range specs {
		if p := m.procs[s.ID]; p != nil && p.st.Running {
			n++
		}
	}
	return n
}

// start runs spec from the component folder dir (its working directory).
// It refuses a binary outside dir, one that is not an executable file, and
// anything that would gain privileges.
func (m *daemonManager) start(compID, dir string, spec *DaemonSpec) error {
	bin, err := validateDaemonBinary(dir, spec.Binary)
	if err != nil {
		return err
	}
	m.mu.Lock()
	if p := m.procs[spec.ID]; p != nil && p.st.Running {
		m.mu.Unlock()
		return fmt.Errorf("%s is already running", filepath.Base(spec.Binary))
	}
	m.mu.Unlock()

	ring := newLineRing(daemonLogLines)
	self, _ := os.Executable()
	cmd := daemonCommand(self, dir, bin, spec)
	cmd.Stdout, cmd.Stderr = ring, ring
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true, Pdeathsig: syscall.SIGTERM}
	cmd.WaitDelay = time.Second // don't hang on output pipes a grandchild holds
	p := &daemonProc{compID: compID, cmd: cmd, done: make(chan struct{}), log: ring}
	if err := cmd.Start(); err != nil {
		m.mu.Lock()
		p.st = daemonStatus{Err: err.Error()}
		close(p.done)
		m.procs[spec.ID] = p
		m.mu.Unlock()
		m.notify()
		return err
	}
	m.mu.Lock()
	p.st = daemonStatus{Running: true, PID: cmd.Process.Pid, Started: time.Now()}
	m.procs[spec.ID] = p
	poll := !m.polling
	m.polling = true
	m.mu.Unlock()

	go func() {
		err := cmd.Wait()
		m.mu.Lock()
		p.st.Running, p.st.Exited = false, true
		p.st.RSS, p.st.CPU, p.st.Ports = 0, 0, nil
		p.st.Exit = exitText(err)
		m.mu.Unlock()
		close(p.done)
		m.notify()
	}()
	if poll {
		go m.poll()
	}
	m.notify()
	return nil
}

// exitText describes how a process ended.
func exitText(err error) string {
	var ee *exec.ExitError
	switch {
	case err == nil:
		return "exit 0"
	case errors.As(err, &ee):
		if ws, ok := ee.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
			return "signal: " + ws.Signal().String()
		}
		return fmt.Sprintf("exit %d", ee.ExitCode())
	default:
		return err.Error()
	}
}

// stop ends the daemon with spec ID id: SIGTERM to its process group, then
// SIGKILL if it is still there after daemonStopWait. It returns at once;
// the returned channel is closed once the daemon has been reaped (nil if it
// wasn't running).
func (m *daemonManager) stop(id string) <-chan struct{} {
	m.mu.Lock()
	p := m.procs[id]
	if p == nil || !p.st.Running {
		m.mu.Unlock()
		return nil
	}
	p.st.Stopped = true
	pid := p.st.PID
	m.mu.Unlock()

	wait := daemonStopWait
	syscall.Kill(-pid, syscall.SIGTERM)
	go func() {
		select {
		case <-p.done:
		case <-time.After(wait):
			syscall.Kill(-pid, syscall.SIGKILL)
		}
	}()
	return p.done
}

// forget stops the daemon (if running) and drops what is known of it.
func (m *daemonManager) forget(id string) {
	m.stop(id)
	m.mu.Lock()
	delete(m.procs, id)
	m.mu.Unlock()
	m.notify()
}

// stopComponent stops every daemon of the component compID.
func (m *daemonManager) stopComponent(compID string) {
	m.mu.Lock()
	var ids []string
	for id, p := range m.procs {
		if p.compID == compID && p.st.Running {
			ids = append(ids, id)
		}
	}
	m.mu.Unlock()
	for _, id := range ids {
		m.stop(id)
	}
}

// stopAll stops every daemon and waits until they are gone.
func (m *daemonManager) stopAll() {
	m.mu.Lock()
	var ids []string
	for id, p := range m.procs {
		if p.st.Running {
			ids = append(ids, id)
		}
	}
	m.mu.Unlock()
	var dones []<-chan struct{}
	for _, id := range ids {
		if d := m.stop(id); d != nil {
			dones = append(dones, d)
		}
	}
	limit := time.After(daemonStopWait + 2*time.Second)
	for _, d := range dones {
		select {
		case <-d:
		case <-limit:
			return
		}
	}
}

// poll reads the stats of the running daemons every daemonPollEvery, until
// none is running.
func (m *daemonManager) poll() {
	t := time.NewTicker(daemonPollEvery)
	defer t.Stop()
	for {
		m.mu.Lock()
		pids := map[string]int{}
		for id, p := range m.procs {
			if p.st.Running {
				pids[id] = p.st.PID
			}
		}
		if len(pids) == 0 {
			m.polling = false
			m.mu.Unlock()
			return
		}
		m.mu.Unlock()

		groups := procGroups()
		sockets := listeningSockets()
		now := time.Now()
		type sample struct {
			rss   uint64
			ticks uint64
			ports []string
		}
		got := map[string]sample{}
		for id, pid := range pids {
			members := groups[pid]
			if len(members) == 0 {
				members = []int{pid}
			}
			var s sample
			for _, q := range members {
				s.rss += readRSS(q)
				if st, err := readProcStat(q); err == nil {
					s.ticks += st.utime + st.stime
				}
			}
			s.ports = portsOf(members, sockets)
			got[id] = s
		}

		m.mu.Lock()
		for id, s := range got {
			p := m.procs[id]
			if p == nil || !p.st.Running {
				continue
			}
			p.st.RSS, p.st.Ports = s.rss, s.ports
			if !p.lastAt.IsZero() && s.ticks >= p.lastTicks {
				p.st.CPU = cpuPercent(s.ticks-p.lastTicks, now.Sub(p.lastAt))
			}
			p.lastTicks, p.lastAt = s.ticks, now
		}
		m.mu.Unlock()
		m.notify()
		<-t.C
	}
}

// cpuPercent is the share of one core used by ticks of CPU time over wall.
func cpuPercent(ticks uint64, wall time.Duration) float64 {
	if wall <= 0 {
		return 0
	}
	return float64(ticks) / clockTicks / wall.Seconds() * 100
}

// ---------------------------------------------------------------- checks

// validateDaemonBinary checks that bin is an executable file inside dir
// (following symlinks, so a link can't point out of it) that won't run
// with more privileges than the app has, and returns its resolved path.
func validateDaemonBinary(dir, bin string) (string, error) {
	if dir == "" || !filepath.IsAbs(bin) {
		return "", fmt.Errorf("binary path must be absolute")
	}
	if deniedBinaries[filepath.Base(bin)] {
		return "", fmt.Errorf("%s can't be run as a daemon (no privilege elevation)", filepath.Base(bin))
	}
	realDir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", err
	}
	realBin, err := filepath.EvalSymlinks(bin)
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(realDir, realBin)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", fmt.Errorf("%s is not inside the component folder", bin)
	}
	if deniedBinaries[filepath.Base(realBin)] {
		return "", fmt.Errorf("%s can't be run as a daemon (no privilege elevation)", filepath.Base(realBin))
	}
	fi, err := os.Stat(realBin)
	if err != nil {
		return "", err
	}
	switch {
	case !fi.Mode().IsRegular():
		return "", fmt.Errorf("%s is not a file", bin)
	case fi.Mode()&0o111 == 0:
		return "", fmt.Errorf("%s is not executable", bin)
	case fi.Mode()&(os.ModeSetuid|os.ModeSetgid) != 0:
		return "", fmt.Errorf("%s is setuid/setgid; daemons never run with raised privileges", bin)
	}
	return realBin, nil
}

// splitArgs splits s into arguments like a shell would, without any
// expansion: words are split on whitespace, "double" and 'single' quotes
// group (a backslash escapes " \ $ ` inside double quotes, nothing inside
// single), and a backslash outside quotes escapes the next character.
func splitArgs(s string) ([]string, error) {
	var (
		args  []string
		cur   strings.Builder
		inArg bool
		quote rune // 0, '"' or '\''
		esc   bool
	)
	for _, r := range s {
		switch {
		case esc:
			if quote == '"' && !strings.ContainsRune("\"\\$`", r) {
				cur.WriteRune('\\')
			}
			cur.WriteRune(r)
			esc = false
		case quote == '\'':
			if r == '\'' {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
		case quote == '"':
			switch r {
			case '"':
				quote = 0
			case '\\':
				esc = true
			default:
				cur.WriteRune(r)
			}
		case r == '\\':
			esc, inArg = true, true
		case r == '"' || r == '\'':
			quote, inArg = r, true
		case r == ' ' || r == '\t' || r == '\n' || r == '\r':
			if inArg {
				args = append(args, cur.String())
				cur.Reset()
				inArg = false
			}
		default:
			cur.WriteRune(r)
			inArg = true
		}
	}
	switch {
	case esc:
		return nil, fmt.Errorf("trailing backslash")
	case quote != 0:
		return nil, fmt.Errorf("unterminated %c quote", quote)
	}
	if inArg {
		args = append(args, cur.String())
	}
	return args, nil
}

// joinArgs shows args as one line that splitArgs reads back.
func joinArgs(args []string) string {
	out := make([]string, len(args))
	for i, a := range args {
		if a != "" && !strings.ContainsAny(a, " \t\n\r\"'\\$`") {
			out[i] = a
			continue
		}
		out[i] = "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
	}
	return strings.Join(out, " ")
}

// ---------------------------------------------------------------- /proc

// procStat is the part of /proc/<pid>/stat the stats use.
type procStat struct {
	ppid, pgrp   int
	utime, stime uint64 // clock ticks
}

// parseProcStat reads the contents of /proc/<pid>/stat. The command name
// is in parentheses and may itself hold spaces and parentheses, so the
// fields are counted from the last ')'.
func parseProcStat(s string) (procStat, error) {
	i := strings.LastIndexByte(s, ')')
	if i < 0 {
		return procStat{}, fmt.Errorf("bad stat line")
	}
	f := strings.Fields(s[i+1:])
	// f[0] is field 3 (state); utime and stime are fields 14 and 15.
	if len(f) < 13 {
		return procStat{}, fmt.Errorf("short stat line")
	}
	var st procStat
	var err error
	if st.ppid, err = strconv.Atoi(f[1]); err != nil {
		return procStat{}, err
	}
	if st.pgrp, err = strconv.Atoi(f[2]); err != nil {
		return procStat{}, err
	}
	if st.utime, err = strconv.ParseUint(f[11], 10, 64); err != nil {
		return procStat{}, err
	}
	if st.stime, err = strconv.ParseUint(f[12], 10, 64); err != nil {
		return procStat{}, err
	}
	return st, nil
}

func readProcStat(pid int) (procStat, error) {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return procStat{}, err
	}
	return parseProcStat(string(b))
}

// parseVmRSS reads the resident set size, in bytes, from the contents of
// /proc/<pid>/status (0 if it has none, as for a zombie).
func parseVmRSS(s string) uint64 {
	sc := bufio.NewScanner(strings.NewReader(s))
	for sc.Scan() {
		line := sc.Text()
		if !strings.HasPrefix(line, "VmRSS:") {
			continue
		}
		f := strings.Fields(line[len("VmRSS:"):])
		if len(f) == 0 {
			return 0
		}
		n, err := strconv.ParseUint(f[0], 10, 64)
		if err != nil {
			return 0
		}
		if len(f) > 1 && strings.EqualFold(f[1], "kB") {
			n *= 1024
		}
		return n
	}
	return 0
}

func readRSS(pid int) uint64 {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/status")
	if err != nil {
		return 0
	}
	return parseVmRSS(string(b))
}

// procGroups maps each process group ID to the pids in it.
func procGroups() map[int][]int {
	ents, err := os.ReadDir("/proc")
	if err != nil {
		return nil
	}
	out := map[int][]int{}
	for _, e := range ents {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		st, err := readProcStat(pid)
		if err != nil {
			continue
		}
		out[st.pgrp] = append(out[st.pgrp], pid)
	}
	return out
}

// procSocket is a listening socket from /proc/net.
type procSocket struct {
	port int
	udp  bool
}

// parseProcNet reads the contents of /proc/net/{tcp,tcp6,udp,udp6} and
// returns the listening sockets by inode: TCP sockets in the LISTEN state
// (0A), and UDP sockets bound but not connected (07).
func parseProcNet(s string, udp bool) map[uint64]procSocket {
	want := "0A"
	if udp {
		want = "07"
	}
	out := map[uint64]procSocket{}
	sc := bufio.NewScanner(strings.NewReader(s))
	first := true
	for sc.Scan() {
		if first { // header
			first = false
			continue
		}
		f := strings.Fields(sc.Text())
		if len(f) < 10 || f[3] != want {
			continue
		}
		local := f[1]
		i := strings.LastIndexByte(local, ':')
		if i < 0 {
			continue
		}
		port, err := strconv.ParseUint(local[i+1:], 16, 16)
		if err != nil || port == 0 {
			continue
		}
		inode, err := strconv.ParseUint(f[9], 10, 64)
		if err != nil || inode == 0 {
			continue
		}
		out[inode] = procSocket{port: int(port), udp: udp}
	}
	return out
}

// listeningSockets reads every listening socket on the machine by inode.
func listeningSockets() map[uint64]procSocket {
	out := map[uint64]procSocket{}
	for _, f := range []struct {
		name string
		udp  bool
	}{{"tcp", false}, {"tcp6", false}, {"udp", true}, {"udp6", true}} {
		b, err := os.ReadFile("/proc/net/" + f.name)
		if err != nil {
			continue
		}
		for k, v := range parseProcNet(string(b), f.udp) {
			out[k] = v
		}
	}
	return out
}

// parseSocketLink returns the inode of an fd link like "socket:[12345]".
func parseSocketLink(link string) (uint64, bool) {
	if !strings.HasPrefix(link, "socket:[") || !strings.HasSuffix(link, "]") {
		return 0, false
	}
	n, err := strconv.ParseUint(link[len("socket:["):len(link)-1], 10, 64)
	return n, err == nil
}

// portsOf lists the ports the pids listen on, e.g. [":53/udp" ":8080"],
// sorted by number, each once.
func portsOf(pids []int, sockets map[uint64]procSocket) []string {
	seen := map[procSocket]bool{}
	for _, pid := range pids {
		fdDir := "/proc/" + strconv.Itoa(pid) + "/fd"
		ents, err := os.ReadDir(fdDir)
		if err != nil {
			continue
		}
		for _, e := range ents {
			link, err := os.Readlink(fdDir + "/" + e.Name())
			if err != nil {
				continue
			}
			if ino, ok := parseSocketLink(link); ok {
				if s, ok := sockets[ino]; ok {
					seen[s] = true
				}
			}
		}
	}
	return formatPorts(seen)
}

func formatPorts(set map[procSocket]bool) []string {
	list := make([]procSocket, 0, len(set))
	for s := range set {
		list = append(list, s)
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].port != list[j].port {
			return list[i].port < list[j].port
		}
		return !list[i].udp && list[j].udp
	})
	out := make([]string, len(list))
	for i, s := range list {
		out[i] = ":" + strconv.Itoa(s.port)
		if s.udp {
			out[i] += "/udp"
		}
	}
	return out
}

// humanBytes shows n bytes in binary units, e.g. "12.3 MiB".
func humanBytes(n uint64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := uint64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(n)/float64(div), "KMGTPE"[exp])
}

// ---------------------------------------------------------------- output

// lineRing keeps the last lines written to it. It is an io.Writer safe for
// the daemon's stdout and stderr copiers to share.
type lineRing struct {
	mu      sync.Mutex
	max     int
	buf     []string
	partial []byte
}

func newLineRing(max int) *lineRing { return &lineRing{max: max} }

func (r *lineRing) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	data := append(r.partial, p...)
	for {
		i := bytes.IndexByte(data, '\n')
		if i < 0 {
			break
		}
		r.push(string(data[:i]))
		data = data[i+1:]
	}
	if len(data) > 4096 { // a very long line without a newline
		r.push(string(data))
		data = nil
	}
	r.partial = append([]byte(nil), data...)
	return len(p), nil
}

func (r *lineRing) push(line string) {
	r.buf = append(r.buf, strings.TrimRight(line, "\r"))
	if len(r.buf) > r.max {
		r.buf = append(r.buf[:0:0], r.buf[len(r.buf)-r.max:]...)
	}
}

// lines returns the kept lines, plus any unfinished last one.
func (r *lineRing) lines() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := append([]string(nil), r.buf...)
	if len(r.partial) > 0 {
		out = append(out, string(r.partial))
	}
	return out
}
