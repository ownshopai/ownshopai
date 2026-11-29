package main

import (
	"bytes"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// diagLog serves the last 200 lines of ownshop.log for the Settings > Diagnostics card, with folder
// names replaced (they can hold the owner's user name).
func (a *App) diagLog(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	io.WriteString(w, tailLog(filepath.Join(a.Dir, "ownshop.log"), 200, a.Dir))
}

// tailLog is the last n lines of the file at p (reading at most its last 256 KB), with dataDir and the
// home folder replaced by <data> and <home>, and NUL bytes dropped.
func tailLog(p string, n int, dataDir string) string {
	f, err := os.Open(p)
	if err != nil {
		return "(no log file yet)"
	}
	defer f.Close()
	const max = 256 << 10
	if st, err := f.Stat(); err == nil && st.Size() > max {
		f.Seek(st.Size()-max, io.SeekStart)
	}
	b, _ := io.ReadAll(f)
	b = bytes.ReplaceAll(b, []byte{0}, nil)
	lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	s := strings.Join(lines, "\n")
	if abs, err := filepath.Abs(dataDir); err == nil && dataDir != "" {
		s = strings.ReplaceAll(s, abs, "<data>")
	}
	if h, err := os.UserHomeDir(); err == nil && len(h) > 1 {
		s = strings.ReplaceAll(s, h, "<home>")
	}
	return s
}
