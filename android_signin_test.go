package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The system browser comes back from the Google sign-in without the page cookie: the gate lets only that path through.
func TestTokenGateLetsSignInReturnThrough(t *testing.T) {
	h := tokenGate("tok", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok")) }))
	for p, want := range map[string]int{"/website/linked?code=x&state=y": 200, "/settings": 403} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", p, nil))
		if rec.Code != want {
			t.Fatalf("%s: %d, want %d", p, rec.Code, want)
		}
	}
}

func TestAndroidBackPage(t *testing.T) {
	rec := httptest.NewRecorder()
	androidBack(rec, "/webshop", nil)
	if b := rec.Body.String(); !strings.Contains(b, "ownshopai://open?path=%2Fwebshop") || !strings.Contains(b, "Signed in") {
		t.Fatal(b)
	}
	rec = httptest.NewRecorder()
	androidBack(rec, "/webshop", errors.New("<x>"))
	if b := rec.Body.String(); strings.Contains(b, "<x>") || !strings.Contains(b, "Not signed in") {
		t.Fatal(b)
	}
}
