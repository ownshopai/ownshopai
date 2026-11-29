package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestTokenGate(t *testing.T) {
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok")) })
	h := tokenGate("s3cret", inner)
	do := func(path string, mod func(*http.Request)) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", path, nil)
		if mod != nil {
			mod(r)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	if w := do("/", nil); w.Code != 403 {
		t.Fatalf("no token: %d", w.Code)
	}
	if w := do("/health", nil); w.Code != 200 {
		t.Fatalf("health: %d", w.Code)
	}
	if w := do("/?t=wrong", nil); w.Code != 403 {
		t.Fatalf("wrong token: %d", w.Code)
	}
	w := do("/orders?t=s3cret&x=1", nil)
	if w.Code != 303 || w.Header().Get("Location") != "/orders?x=1" {
		t.Fatalf("token in url: %d %q", w.Code, w.Header().Get("Location"))
	}
	c := w.Result().Cookies()
	if len(c) != 1 || c[0].Value != "s3cret" || !c[0].HttpOnly {
		t.Fatalf("cookie: %+v", c)
	}
	if w := do("/orders", func(r *http.Request) { r.AddCookie(c[0]) }); w.Code != 200 {
		t.Fatalf("cookie: %d", w.Code)
	}
	if w := do("/x", func(r *http.Request) { r.Header.Set("X-Ownshop-Token", "s3cret") }); w.Code != 200 {
		t.Fatalf("header: %d", w.Code)
	}
	if w := do("/x", func(r *http.Request) { r.Header.Set("X-Ownshop-Token", "nope") }); w.Code != 403 {
		t.Fatalf("bad header: %d", w.Code)
	}
	if tokenGate("", inner) == nil {
		t.Fatal("nil handler")
	}
}
