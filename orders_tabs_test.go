package main

import (
	"net/http/httptest"
	"strings"
	"testing"
)

// A product shop's Orders: Open / Done / Cancelled tabs and compact cards with the actions behind Manage.
func TestOrdersTabsForProductShop(t *testing.T) {
	_, h := startOverApp(t)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/orders?show=cancelled", nil))
	b := rec.Body.String()
	if rec.Code != 200 || !strings.Contains(b, `href="/orders?show=open"`) || !strings.Contains(b, `href="/orders?show=done"`) || !strings.Contains(b, "tab-active") {
		t.Fatalf("%d %s", rec.Code, b)
	}
}
