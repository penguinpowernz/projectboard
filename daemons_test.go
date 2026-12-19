package main

import (
	"io"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestDaemonSplitArgs(t *testing.T) {
	cases := []struct {
		in   string
		want []string
	}{
		{"", nil},
		{"   ", nil},
		{"-p 8080", []string{"-p", "8080"}},
		{"  a\t b\n c  ", []string{"a", "b", "c"}},
		{`--name "hello world"`, []string{"--name", "hello world"}},
		{`'single $HOME \n' x`, []string{`single $HOME \n`, "x"}},
		{`"a \"q\" \\ \$x \n"`, []string{`a "q" \ $x \n`}},
		{`a\ b c`, []string{"a b", "c"}},
		{`--x="y z"w`, []string{"--x=y zw"}},
		{`"" ''`, []string{"", ""}},
		{`$HOME *.go ~`, []string{"$HOME", "*.go", "~"}},
		{`a;b|c`, []string{"a;b|c"}},
	}
	for _, c := range cases {
		got, err := splitArgs(c.in)
		if err != nil {
			t.Errorf("splitArgs(%q): %v", c.in, err)
			continue
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("splitArgs(%q) = %q, want %q", c.in, got, c.want)
		}
		// joinArgs must read back to the same words.
		back, err := splitArgs(joinArgs(got))
		if err != nil || !reflect.DeepEqual(back, got) && len(got) > 0 {
			t.Errorf("joinArgs(%q) = %q, reads back %q (%v)", got, joinArgs(got), back, err)
		}
	}
	for _, bad := range []string{`"open`, `'open`, `trailing\`} {
		if _, err := splitArgs(bad); err == nil {
			t.Errorf("splitArgs(%q): want an error", bad)
		}
	}
}

func TestDaemonParseProcStat(t *testing.T) {
	line := "12345 (my (odd) prog) S 1 12345 12345 0 -1 4194560 1000 0 0 0 250 75 0 0 20 0 3 0 100 1000000 500 18446744073709551615\n"
	st, err := parseProcStat(line)
	if err != nil {
		t.Fatal(err)
	}
	want := procStat{ppid: 1, pgrp: 12345, utime: 250, stime: 75}
	if st != want {
		t.Errorf("got %+v, want %+v", st, want)
	}
	if _, err := parseProcStat("1 (x) S 1 2"); err == nil {
		t.Error("short line: want an error")
	}
	if _, err := parseProcStat("garbage"); err == nil {
		t.Error("no ')': want an error")
	}
}

func TestDaemonParseVmRSS(t *testing.T) {
	status := "Name:\tsleep\nVmPeak:\t   8000 kB\nVmRSS:\t    1536 kB\nThreads:\t1\n"
	if got := parseVmRSS(status); got != 1536*1024 {
		t.Errorf("got %d", got)
	}
	if got := parseVmRSS("Name:\tzombie\nState:\tZ\n"); got != 0 {
		t.Errorf("zombie: got %d", got)
	}
}

func TestDaemonParseProcNet(t *testing.T) {
	tcp := `  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode
   0: 00000000:1F90 00000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 11111 1 0000000000000000 100 0 0 10 0
   1: 0100007F:2382 00000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 22222 1 0000000000000000 100 0 0 10 0
   2: 0100007F:1F90 0100007F:D431 01 00000000:00000000 00:00000000 00000000  1000        0 33333 1 0000000000000000 20 4 30 10 -1
`
	got := parseProcNet(tcp, false)
	want := map[uint64]procSocket{11111: {port: 8080}, 22222: {port: 9090}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("tcp: got %v, want %v", got, want)
	}

	tcp6 := `  sl  local_address                         remote_address                        st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode
   0: 00000000000000000000000000000000:1F90 00000000000000000000000000000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 44444 1 0000000000000000 100 0 0 10 0
`
	if got := parseProcNet(tcp6, false); !reflect.DeepEqual(got, map[uint64]procSocket{44444: {port: 8080}}) {
		t.Errorf("tcp6: got %v", got)
	}

	udp := `   sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode ref pointer drops
  100: 00000000:0035 00000000:0000 07 00000000:00000000 00:00000000 00000000  1000        0 55555 2 0000000000000000 0
  101: 0100007F:C000 0100007F:0035 01 00000000:00000000 00:00000000 00000000  1000        0 66666 2 0000000000000000 0
`
	if got := parseProcNet(udp, true); !reflect.DeepEqual(got, map[uint64]procSocket{55555: {port: 53, udp: true}}) {
		t.Errorf("udp: got %v", got)
	}

	ports := formatPorts(map[procSocket]bool{{port: 9090}: true, {port: 53, udp: true}: true, {port: 8080}: true, {port: 8080, udp: true}: true})
	if want := []string{":53/udp", ":8080", ":8080/udp", ":9090"}; !reflect.DeepEqual(ports, want) {
		t.Errorf("formatPorts = %v, want %v", ports, want)
	}
}

func TestDaemonSocketLink(t *testing.T) {
	if n, ok := parseSocketLink("socket:[12345]"); !ok || n != 12345 {
		t.Errorf("got %d %v", n, ok)
	}
	for _, s := range []string{"pipe:[1]", "/dev/null", "socket:[x]", "socket:[1"} {
		if _, ok := parseSocketLink(s); ok {
			t.Errorf("%q: want not a socket", s)
		}
	}
}

func TestDaemonCPUAndBytes(t *testing.T) {
	if got := cpuPercent(100, 2*time.Second); got != 50 {
		t.Errorf("cpuPercent = %v, want 50", got)
	}
	if got := cpuPercent(5, 0); got != 0 {
		t.Errorf("zero wall: %v", got)
	}
	for n, want := range map[uint64]string{0: "0 B", 1023: "1023 B", 1536: "1.5 KiB", 5 << 20: "5.0 MiB", 3 << 30: "3.0 GiB"} {
		if got := humanBytes(n); got != want {
			t.Errorf("humanBytes(%d) = %q, want %q", n, got, want)
		}
	}
}

func TestDaemonLineRing(t *testing.T) {
	r := newLineRing(3)
	io.WriteString(r, "one\ntwo\r\nthr")
	io.WriteString(r, "ee\nfour\nfive")
	if got, want := r.lines(), []string{"three", "four", "five"}; !reflect.DeepEqual(got[len(got)-3:], want) || len(got) != 4 {
		t.Errorf("lines = %q", got)
	}
}

// daemonTestDir makes a component folder holding a copy of sleep.
func daemonTestDir(t *testing.T) (dir, sleep string) {
	t.Helper()
	src, err := os.ReadFile("/bin/sleep")
	if err != nil {
		t.Skip("no /bin/sleep")
	}
	dir = t.TempDir()
	sleep = filepath.Join(dir, "bin", "sleepd")
	os.MkdirAll(filepath.Dir(sleep), 0o755)
	if err := os.WriteFile(sleep, src, 0o755); err != nil {
		t.Fatal(err)
	}
	return dir, sleep
}

func TestDaemonValidateBinary(t *testing.T) {
	dir, sleep := daemonTestDir(t)
	if _, err := validateDaemonBinary(dir, sleep); err != nil {
		t.Errorf("binary in folder: %v", err)
	}

	outside := filepath.Join(t.TempDir(), "outside")
	os.WriteFile(outside, []byte("#!/bin/sh\n"), 0o755)
	if _, err := validateDaemonBinary(dir, outside); err == nil {
		t.Error("binary outside the folder: want an error")
	}
	if _, err := validateDaemonBinary(dir, filepath.Join(dir, "..", filepath.Base(filepath.Dir(outside)), "outside")); err == nil {
		t.Error("dot-dot path: want an error")
	}
	link := filepath.Join(dir, "escape")
	if err := os.Symlink(outside, link); err == nil {
		if _, err := validateDaemonBinary(dir, link); err == nil {
			t.Error("symlink out of the folder: want an error")
		}
	}
	plain := filepath.Join(dir, "data.txt")
	os.WriteFile(plain, []byte("x"), 0o644)
	if _, err := validateDaemonBinary(dir, plain); err == nil {
		t.Error("non-executable: want an error")
	}
	if _, err := validateDaemonBinary(dir, filepath.Join(dir, "bin")); err == nil {
		t.Error("directory: want an error")
	}
	if _, err := validateDaemonBinary(dir, "bin/sleepd"); err == nil {
		t.Error("relative path: want an error")
	}
	sudo := filepath.Join(dir, "sudo")
	os.WriteFile(sudo, []byte("#!/bin/sh\n"), 0o755)
	if _, err := validateDaemonBinary(dir, sudo); err == nil {
		t.Error("sudo: want an error")
	}
	sudoLink := filepath.Join(dir, "innocent")
	if err := os.Symlink(sudo, sudoLink); err == nil {
		if _, err := validateDaemonBinary(dir, sudoLink); err == nil {
			t.Error("link to sudo: want an error")
		}
	}
	suid := filepath.Join(dir, "suid")
	os.WriteFile(suid, []byte("#!/bin/sh\n"), 0o755)
	if os.Chmod(suid, 0o755|os.ModeSetuid) == nil {
		if fi, _ := os.Stat(suid); fi.Mode()&os.ModeSetuid != 0 {
			if _, err := validateDaemonBinary(dir, suid); err == nil {
				t.Error("setuid: want an error")
			}
		}
	}
}

func daemonWaitFor(t *testing.T, what string, d time.Duration, ok func() bool) {
	t.Helper()
	end := time.Now().Add(d)
	for !ok() {
		if time.Now().After(end) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestDaemonStartStop(t *testing.T) {
	dir, sleep := daemonTestDir(t)
	m := newDaemonManager()
	spec := &DaemonSpec{ID: "d1", Binary: sleep, Args: []string{"30"}}
	if err := m.start("c1", dir, spec); err != nil {
		t.Fatal(err)
	}
	st, ok := m.status("d1")
	if !ok || !st.Running || st.PID == 0 {
		t.Fatalf("after start: %+v %v", st, ok)
	}
	if n := m.running([]*DaemonSpec{spec}); n != 1 {
		t.Errorf("running = %d", n)
	}
	// Its own process group, working in the component folder.
	if pgid, err := syscall.Getpgid(st.PID); err != nil || pgid != st.PID {
		t.Errorf("pgid = %d (%v), want %d", pgid, err, st.PID)
	}
	if cwd, err := os.Readlink("/proc/" + strconv.Itoa(st.PID) + "/cwd"); err == nil {
		real, _ := filepath.EvalSymlinks(dir)
		if cwd != real {
			t.Errorf("cwd = %q, want %q", cwd, real)
		}
	}
	if err := m.start("c1", dir, spec); err == nil {
		t.Error("starting twice: want an error")
	}

	// Stats from /proc while running.
	if rss := readRSS(st.PID); rss == 0 {
		t.Error("no RSS read")
	}
	if g := procGroups()[st.PID]; len(g) == 0 {
		t.Error("process group not found")
	}

	// The poller fills in the stats.
	daemonWaitFor(t, "polled stats", 5*time.Second, func() bool { st, _ := m.status("d1"); return st.RSS > 0 })

	done := m.stop("d1")
	if done == nil {
		t.Fatal("stop: nil channel")
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("not reaped after stop")
	}
	st, _ = m.status("d1")
	if st.Running || !st.Stopped || !strings.Contains(st.Exit, "terminated") {
		t.Errorf("after stop: %+v", st)
	}

	// Play again, then stop everything as the app does on quit.
	if err := m.start("c1", dir, spec); err != nil {
		t.Fatal(err)
	}
	m.stopAll()
	if st, _ := m.status("d1"); st.Running {
		t.Error("still running after stopAll")
	}

	// A natural exit is recorded.
	spec2 := &DaemonSpec{ID: "d2", Binary: sleep, Args: []string{"0"}}
	if err := m.start("c1", dir, spec2); err != nil {
		t.Fatal(err)
	}
	daemonWaitFor(t, "exit", 5*time.Second, func() bool { st, _ := m.status("d2"); return st.Exited })
	if st, _ := m.status("d2"); st.Exit != "exit 0" || st.Stopped {
		t.Errorf("natural exit: %+v", st)
	}
	m.forget("d2")
	if _, ok := m.status("d2"); ok {
		t.Error("forget kept the status")
	}

	// A binary outside the folder isn't run.
	if err := m.start("c1", t.TempDir(), spec); err == nil {
		t.Error("binary outside folder: want an error")
	}
}

// A daemon that ignores SIGTERM is killed after daemonStopWait.
func TestDaemonStopKillsStubborn(t *testing.T) {
	if _, err := os.Stat("/bin/sh"); err != nil {
		t.Skip("no /bin/sh")
	}
	old := daemonStopWait
	daemonStopWait = 300 * time.Millisecond
	defer func() { daemonStopWait = old }()

	dir := t.TempDir()
	script := filepath.Join(dir, "stubborn")
	os.WriteFile(script, []byte("#!/bin/sh\ntrap '' TERM\necho ready\nwhile :; do sleep 1; done\n"), 0o755)
	m := newDaemonManager()
	spec := &DaemonSpec{ID: "s", Binary: script}
	if err := m.start("c", dir, spec); err != nil {
		t.Fatal(err)
	}
	daemonWaitFor(t, "output", 5*time.Second, func() bool { return strings.Contains(m.logText("s"), "ready") })
	st, _ := m.status("s")
	select {
	case <-m.stop("s"):
	case <-time.After(5 * time.Second):
		t.Fatal("not killed")
	}
	if st2, _ := m.status("s"); !strings.Contains(st2.Exit, "killed") {
		t.Errorf("exit = %q, want killed", st2.Exit)
	}
	// The whole group went, the sleep child included.
	daemonWaitFor(t, "group gone", 3*time.Second, func() bool { return len(procGroups()[st.PID]) == 0 })
}

// The listening ports of a process are found through its fds.
func TestDaemonPortsOfSelf(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skip(err)
	}
	defer ln.Close()
	port := ln.Addr().(*net.TCPAddr).Port
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Skip(err)
	}
	defer pc.Close()
	uport := pc.LocalAddr().(*net.UDPAddr).Port

	ports := portsOf([]int{os.Getpid()}, listeningSockets())
	joined := " " + strings.Join(ports, " ") + " "
	if !strings.Contains(joined, " :"+strconv.Itoa(port)+" ") {
		t.Errorf("tcp port %d not in %v", port, ports)
	}
	if !strings.Contains(joined, " :"+strconv.Itoa(uport)+"/udp ") {
		t.Errorf("udp port %d not in %v", uport, ports)
	}
}

func TestDaemonCommandArgv(t *testing.T) {
	if !noNewPrivsSupported {
		t.Skip("no_new_privs is Linux only")
	}
	spec := &DaemonSpec{ID: "d", Binary: "/comp/link", Args: []string{"-a", "b"}}
	cmd := daemonCommand("/self", "/comp", "/comp/real", spec)
	want := []string{"/self", daemonExecArg, "/comp/link", "/comp/real", "-a", "b"}
	if !reflect.DeepEqual(cmd.Args, want) || cmd.Path != "/self" || cmd.Dir != "/comp" {
		t.Errorf("argv = %q path %q dir %q, want %q", cmd.Args, cmd.Path, cmd.Dir, want)
	}
}

func TestDaemonNoNewPrivs(t *testing.T) {
	if !noNewPrivsSupported {
		t.Skip("no_new_privs is Linux only")
	}
	dir := t.TempDir()
	script := filepath.Join(dir, "nnp.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\ngrep NoNewPrivs /proc/self/status\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	m := newDaemonManager()
	spec := &DaemonSpec{ID: "nnp", Binary: script}
	if err := m.start("c1", dir, spec); err != nil {
		t.Fatal(err)
	}
	daemonWaitFor(t, "exit", 5*time.Second, func() bool { st, _ := m.status("nnp"); return st.Exited })
	if st, _ := m.status("nnp"); st.Exit != "exit 0" {
		t.Errorf("exit = %q", st.Exit)
	}
	if log := m.logText("nnp"); !strings.Contains(log, "NoNewPrivs:\t1") {
		t.Errorf("log = %q, want NoNewPrivs 1", log)
	}
}
