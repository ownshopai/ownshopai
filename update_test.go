package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestNewerVersion(t *testing.T) {
	cases := []struct {
		cur, cand string
		want      bool
	}{
		{"2026.11.28.1015+abc", "2026.11.28.1100+def", true},
		{"2026.11.28.1015+abc", "2026.11.28.1015+zzz", false}, // same number, other label
		{"2026.11.28.1015", "2026.11.27.2359", false},
		{"v1.2.3", "1.10.0", true}, // numeric, not text, compare
		{"1.2", "1.2.1", true},
		{"1.2.0", "1.2", false},
		{"dev", "2026.11.28.1", false}, // developer build is never updated over
		{"1.0.0", "garbage", false},
	}
	for _, c := range cases {
		if got := newerVersion(c.cur, c.cand); got != c.want {
			t.Errorf("newerVersion(%q,%q)=%v want %v", c.cur, c.cand, got, c.want)
		}
	}
}

const goodSum = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"

func TestParseManifest(t *testing.T) {
	m, err := ParseManifest([]byte(`{"version":"2026.11.28.1","notes":"Faster replies","files":{"windows-amd64":{"url":"https://downloads.deemwar.com/x.exe","sha256":"` + strings.ToUpper(goodSum) + `"}}}`))
	if err != nil {
		t.Fatal(err)
	}
	if m.Version != "2026.11.28.1" || m.Notes != "Faster replies" || m.Files["windows-amd64"].SHA256 != goodSum {
		t.Fatalf("%+v", m)
	}
	for name, bad := range map[string]string{
		"not json":   `nope`,
		"no version": `{"files":{}}`,
		"http url":   `{"version":"1.0","files":{"a":{"url":"http://x/y","sha256":"` + goodSum + `"}}}`,
		"short sum":  `{"version":"1.0","files":{"a":{"url":"https://x/y","sha256":"abcd"}}}`,
	} {
		if _, err := ParseManifest([]byte(bad)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// server serves a manifest for version ver whose windows-amd64 file is body (with sum, or sum of body when "").
func updateServer(t *testing.T, ver string, body []byte, sum string) *httptest.Server {
	if sum == "" {
		h := sha256.Sum256(body)
		sum = hex.EncodeToString(h[:])
	}
	var srv *httptest.Server
	srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/update.json":
			fmt.Fprintf(w, `{"version":%q,"notes":"n","files":{"windows-amd64":{"url":"%s/setup.exe","sha256":%q}}}`, ver, srv.URL, sum)
		case "/setup.exe":
			w.Write(body)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func testUpdater(srv *httptest.Server, cur string, launched *string) *Updater {
	return &Updater{ManifestURL: srv.URL + "/update.json", Client: srv.Client(), Platform: "windows-amd64", Version: cur, TempDir: "",
		Launch: func(p string) error { *launched = p; return nil }}
}

func TestCheckAndInstall(t *testing.T) {
	body := []byte(strings.Repeat("installer", 1000))
	srv := updateServer(t, "2026.12.01.1", body, "")
	var launched string
	u := testUpdater(srv, "2026.11.28.1", &launched)
	c, err := u.Check(context.Background())
	if err != nil || !c.Newer || c.Latest != "2026.12.01.1" {
		t.Fatalf("%+v %v", c, err)
	}
	if _, err := u.Install(context.Background(), c, nil); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(launched)
	if err != nil || string(got) != string(body) || !strings.HasSuffix(launched, "ownshop-setup.exe") {
		t.Fatalf("launched %q: %v", launched, err)
	}
	os.RemoveAll(launched[:len(launched)-len("ownshop-setup.exe")])
}

func TestNoUpdateWhenSameVersion(t *testing.T) {
	srv := updateServer(t, "2026.11.28.1", []byte("x"), "")
	var launched string
	u := testUpdater(srv, "2026.11.28.1+local", &launched)
	c, err := u.Check(context.Background())
	if err != nil || c.Newer {
		t.Fatalf("%+v %v", c, err)
	}
	if _, err := u.Install(context.Background(), c, nil); err == nil || launched != "" {
		t.Fatalf("installed with nothing newer: %v %q", err, launched)
	}
}

func TestShaMismatchRefused(t *testing.T) {
	srv := updateServer(t, "2026.12.01.1", []byte("tampered"), goodSum)
	var launched string
	tmp := t.TempDir()
	u := testUpdater(srv, "2026.11.28.1", &launched)
	u.TempDir = tmp
	c, err := u.Check(context.Background())
	if err != nil || !c.Newer {
		t.Fatalf("%+v %v", c, err)
	}
	_, err = u.Install(context.Background(), c, nil)
	if err == nil || !strings.Contains(err.Error(), "safety check") {
		t.Fatalf("want sha refusal, got %v", err)
	}
	if launched != "" {
		t.Fatal("a file that failed the check was run")
	}
	if es, _ := os.ReadDir(tmp); len(es) != 0 {
		t.Fatalf("bad download left behind: %v", es)
	}
}

func TestNewerButNotForThisComputer(t *testing.T) {
	srv := updateServer(t, "2026.12.01.1", []byte("x"), "")
	var launched string
	u := testUpdater(srv, "2026.11.28.1", &launched)
	u.Platform = "windows-arm64"
	if _, err := u.Check(context.Background()); err == nil || !strings.Contains(err.Error(), "not yet for this computer") {
		t.Fatalf("%v", err)
	}
}

func TestUpdateCardAndRoutes(t *testing.T) {
	body := []byte("zz")
	srv := updateServer(t, "2026.12.01.1", body, "")
	var launched string
	u := testUpdater(srv, "2026.11.28.1", &launched)
	u.StartCheck()
	for i := 0; i < 200 && u.busy(); i++ {
		time.Sleep(10 * time.Millisecond)
	}
	v := u.view()
	if !v.Newer || v.Latest != "2026.12.01.1" || v.Version != "2026.11.28.1" {
		t.Fatalf("%+v", v)
	}
	if !u.StartInstall() {
		t.Fatal("install did not start")
	}
	for i := 0; i < 200 && u.snapshot().State == "downloading"; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	if s := u.snapshot(); s.State != "installing" || launched == "" {
		t.Fatalf("%+v %q", s, launched)
	}
	os.RemoveAll(launched[:len(launched)-len("ownshop-setup.exe")])
}

func TestSettingsShowsUpdatesCard(t *testing.T) {
	_, h := startOverApp(t)
	old := version
	version = "2026.11.28.1+t"
	defer func() { version = old }()
	req := httptest.NewRequest("GET", "/settings", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	body := rec.Body.String()
	if rec.Code != 200 || !strings.Contains(body, "Updates") || !strings.Contains(body, "2026.11.28.1") || !strings.Contains(body, "Check for updates") {
		t.Fatalf("%d %s", rec.Code, body)
	}
}

func TestAndroidUpdatesPage(t *testing.T) {
	_, h := startOverApp(t)
	get := func(p string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", p, nil))
		return rec
	}
	if rec := get("/updates"); rec.Code != http.StatusSeeOther {
		t.Fatalf("desktop: %d", rec.Code)
	}
	t.Setenv("OWNSHOP_EMBEDDED", "1")
	rec := get("/updates")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "OwnShopApp.updateInfo") || !strings.Contains(rec.Body.String(), `href="/updates"`) {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	if s := get("/settings").Body.String(); strings.Contains(s, "/update/check") || !strings.Contains(s, "/updates") {
		t.Fatal("settings on Android should link to /updates, not the desktop updater")
	}
	for _, p := range []string{"/orders", "/products"} {
		if s := get(p).Body.String(); !strings.Contains(s, "<h1>") || strings.Contains(s, "Open folder") || strings.Contains(s, "OwnShop folder") {
			t.Fatalf("%s on Android shows desktop folder hints", p)
		}
	}
}
