package main

import (
	"bytes"
	"debug/elf"
	"encoding/binary"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
)

// fakeELF is a minimal little-endian ELF64 file of type typ: a header and,
// when interp is set, a single PT_INTERP program header.
func fakeELF(t *testing.T, typ elf.Type, interp bool) []byte {
	t.Helper()
	h := elf.Header64{
		Type:      uint16(typ),
		Machine:   uint16(elf.EM_X86_64),
		Version:   uint32(elf.EV_CURRENT),
		Ehsize:    64,
		Phentsize: 56,
		Shentsize: 64,
	}
	copy(h.Ident[:], "\x7fELF")
	h.Ident[elf.EI_CLASS] = byte(elf.ELFCLASS64)
	h.Ident[elf.EI_DATA] = byte(elf.ELFDATA2LSB)
	h.Ident[elf.EI_VERSION] = byte(elf.EV_CURRENT)
	if interp {
		h.Phoff, h.Phnum = 64, 1
	}
	var buf bytes.Buffer
	if err := binary.Write(&buf, binary.LittleEndian, &h); err != nil {
		t.Fatal(err)
	}
	if interp {
		p := elf.Prog64{Type: uint32(elf.PT_INTERP), Off: 120, Filesz: 4, Memsz: 4}
		if err := binary.Write(&buf, binary.LittleEndian, &p); err != nil {
			t.Fatal(err)
		}
		buf.WriteString("/ld\x00")
	}
	buf.Write(make([]byte, 64)) // some body
	return buf.Bytes()
}

func writeFile(t *testing.T, path string, data []byte, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
}

func TestFindBinaries(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("relies on exec bits")
	}
	dir := t.TempDir()
	exe := fakeELF(t, elf.ET_EXEC, false)
	pie := fakeELF(t, elf.ET_DYN, true)
	lib := fakeELF(t, elf.ET_DYN, false)
	obj := fakeELF(t, elf.ET_REL, false)
	script := append([]byte("#!/bin/sh\necho hi\n"), bytes.Repeat([]byte("#"), 100)...)

	writeFile(t, filepath.Join(dir, "app"), exe, 0o755)
	writeFile(t, filepath.Join(dir, "bin", "pie"), pie, 0o755)
	writeFile(t, filepath.Join(dir, "bin", "noexec"), exe, 0o644)
	writeFile(t, filepath.Join(dir, "run.sh"), script, 0o755)
	writeFile(t, filepath.Join(dir, "libfoo.so.1"), pie, 0o755)
	writeFile(t, filepath.Join(dir, "plain-lib"), lib, 0o755)
	writeFile(t, filepath.Join(dir, "x.o"), obj, 0o755)
	writeFile(t, filepath.Join(dir, "tiny"), []byte("\x7fELF"), 0o755)
	writeFile(t, filepath.Join(dir, ".git", "hooks", "bin"), exe, 0o755)
	writeFile(t, filepath.Join(dir, "node_modules", "x", "bin"), exe, 0o755)
	writeFile(t, filepath.Join(dir, "vendor", "bin"), exe, 0o755)
	writeFile(t, filepath.Join(dir, "a", "b", "c", "d", "e", "f", "deep"), exe, 0o755)
	writeFile(t, filepath.Join(dir, "a", "b", "c", "d", "e", "f", "g", "toodeep"), exe, 0o755)
	// A symlink to a binary is not listed twice, and a looping one is harmless.
	if err := os.Symlink(filepath.Join(dir, "app"), filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(dir, filepath.Join(dir, "loop")); err != nil {
		t.Fatal(err)
	}

	got, err := findBinaries(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		filepath.Join(dir, "a", "b", "c", "d", "e", "f", "deep"),
		filepath.Join(dir, "app"),
		filepath.Join(dir, "bin", "pie"),
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("findBinaries =\n %q\nwant\n %q", got, want)
	}
}

func TestFindBinariesRelativeDirGivesAbsolute(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("relies on exec bits")
	}
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "app"), fakeELF(t, elf.ET_EXEC, false), 0o755)
	wd, _ := os.Getwd()
	t.Cleanup(func() { os.Chdir(wd) })
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	got, err := findBinaries(".")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || !filepath.IsAbs(got[0]) || filepath.Base(got[0]) != "app" {
		t.Errorf("got %q, want one absolute path to app", got)
	}
}

func TestFindBinariesRealExecutable(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("linux only")
	}
	self, err := os.Executable()
	if err != nil {
		t.Skip(err)
	}
	data, err := os.ReadFile(self)
	if err != nil {
		t.Skip(err)
	}
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "self"), data, 0o755)
	got, err := findBinaries(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Errorf("the test binary itself wasn't found: %q", got)
	}
}

func TestFindBinariesErrors(t *testing.T) {
	if _, err := findBinaries(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Error("want an error for a missing folder")
	}
	f := filepath.Join(t.TempDir(), "file")
	writeFile(t, f, []byte("x"), 0o644)
	if _, err := findBinaries(f); err == nil {
		t.Error("want an error for a file")
	}
}

func TestBinariesSize(t *testing.T) {
	for n, want := range map[int64]string{0: "0 B", 1023: "1023 B", 2048: "2.0 KB", 5 << 20: "5.0 MB", 3 << 30: "3.0 GB"} {
		if got := binariesSize(n); got != want {
			t.Errorf("binariesSize(%d) = %q, want %q", n, got, want)
		}
	}
}
