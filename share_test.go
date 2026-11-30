package main

import (
	"net/http/httptest"
	"strings"
	"testing"
)

// The shop link (QR, Share, Download QR) is on Home and the Web shop screen as soon as a link exists, also
// while it is offline; "Share this app" (install QR) is on Settings and the Web shop screen.
func TestShareLinkAndApp(t *testing.T) {
	s, err := OpenStore(t.TempDir() + "/t.db")
	if err != nil {
		t.Fatal(err)
	}
	s.Set(setLinkHost, "myshop.ownshopai.store")
	s.Set(setLinkName, "myshop")
	app := &App{S: s, Hub: NewHub(nil), Link: &WebLink{S: s, Port: 2008}, Links: &fakeLinks{}, Dir: t.TempDir()}
	get := func(p string) string {
		rr := httptest.NewRecorder()
		req := httptest.NewRequest("GET", p, nil)
		req.Host = "127.0.0.1:2007"
		app.Routes().ServeHTTP(rr, req)
		if rr.Code != 200 {
			t.Fatalf("%s: %d", p, rr.Code)
		}
		return rr.Body.String()
	}
	home := get("/orders")
	for _, want := range []string{"home-link", "https://myshop.ownshopai.store", "/channels/website/qr.png", "ownShare(", "put it online"} {
		if !strings.Contains(home, want) {
			t.Errorf("home: no %q", want)
		}
	}
	for _, p := range []string{"/settings", "/webshop"} {
		if b := get(p); !strings.Contains(b, "Share this app") || !strings.Contains(b, "/share-app/qr.png") || !strings.Contains(b, appInstallURL) {
			t.Errorf("%s: no Share this app", p)
		}
	}
	if b := get("/share-app/qr.png"); !strings.HasPrefix(b, "\x89PNG") {
		t.Error("app QR is not a PNG")
	}
	if b := get("/channels/website/qr.png"); !strings.HasPrefix(b, "\x89PNG") {
		t.Error("an offline link has no QR")
	}
}
