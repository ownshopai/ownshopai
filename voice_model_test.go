package main

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestDownloadVerified(t *testing.T) {
	body := []byte("model bytes")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(body) }))
	defer srv.Close()
	sum := sha256.Sum256(body)
	dir := t.TempDir()
	bad := filepath.Join(dir, "bad.bin")
	if err := downloadVerified(srv.URL, "00", bad); err == nil {
		t.Fatal("a wrong checksum must fail")
	}
	if _, err := os.Stat(bad); err == nil {
		t.Fatal("a damaged download must not be left as the model")
	}
	if _, err := os.Stat(bad + ".part"); err == nil {
		t.Fatal(".part left behind")
	}
	good := filepath.Join(dir, "m", "good.bin")
	if err := downloadVerified(srv.URL, hex.EncodeToString(sum[:]), good); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(good); string(b) != string(body) {
		t.Fatalf("got %q", b)
	}
}
