package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTailLog(t *testing.T) {
	d := t.TempDir()
	var b strings.Builder
	for i := 0; i < 250; i++ {
		b.WriteString("line " + filepath.Join(d, "wacli") + "\n")
	}
	b.WriteString("last\x00\n")
	p := filepath.Join(d, "ownshop.log")
	os.WriteFile(p, []byte(b.String()), 0o644)
	s := tailLog(p, 200, d)
	lines := strings.Split(s, "\n")
	if len(lines) != 200 || lines[199] != "last" {
		t.Fatalf("got %d lines, last %q", len(lines), lines[len(lines)-1])
	}
	if strings.Contains(s, d) || !strings.Contains(s, "<data>") {
		t.Fatalf("path not scrubbed: %q", lines[0])
	}
	if tailLog(filepath.Join(d, "none"), 10, d) != "(no log file yet)" {
		t.Fatal("missing file")
	}
}

func TestLogArgsHidesSecret(t *testing.T) {
	got := logArgs([]string{"/x/y/libwacli.so", "sync", "--webhook-secret", "abc", "--events"})
	if got != "libwacli.so sync --webhook-secret <secret> --events" {
		t.Fatal(got)
	}
}
