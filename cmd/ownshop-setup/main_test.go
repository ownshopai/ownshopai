package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestKeepOldAndRestore(t *testing.T) {
	dir := t.TempDir()
	write := func(p, s string) {
		os.MkdirAll(filepath.Dir(filepath.Join(dir, p)), 0o755)
		if err := os.WriteFile(filepath.Join(dir, p), []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	read := func(p string) string { b, _ := os.ReadFile(filepath.Join(dir, p)); return string(b) }
	write("ownshop.exe", "v1")
	write("models/m.gguf", "model")
	write("old/ownshop.exe", "v0") // an older one is replaced

	restore := keepOld(dir)
	if _, err := os.Stat(filepath.Join(dir, "ownshop.exe")); err == nil {
		t.Fatal("old program still in place")
	}
	if read("old/ownshop.exe") != "v1" || read("models/m.gguf") != "model" {
		t.Fatalf("old=%q", read("old/ownshop.exe"))
	}
	restore() // install failed: put it back
	if read("ownshop.exe") != "v1" {
		t.Fatalf("restore: %q", read("ownshop.exe"))
	}
}

func TestKeepOldFirstInstall(t *testing.T) {
	dir := t.TempDir()
	keepOld(dir)() // nothing installed yet: nothing to keep, nothing created
	if es, _ := os.ReadDir(dir); len(es) != 0 {
		t.Fatalf("%v", es)
	}
}
