package main

import (
	"strings"
	"testing"
)

func TestPublicShopPagesAfterSignup(t *testing.T) {
	s, _, h, _ := pubShop(t)
	a := &browser{t: t, h: h, ip: "198.51.100.7"}
	b := &browser{t: t, h: h, ip: "198.51.100.8"}
	// the shop page is open to anyone; My orders needs signing up; an old chat link goes to /chat
	if rr, _ := a.do("GET", "/", nil); rr.Code != 200 || !strings.Contains(rr.Body.String(), "Sign up to order") {
		t.Fatalf("/ before signing up: %d", rr.Code)
	}
	if rr, _ := a.do("GET", "/orders", nil); rr.Code != 303 || rr.Header().Get("Location") != "/chat?next=%2Forders" {
		t.Fatalf("/orders before signing up: %d %s", rr.Code, rr.Header().Get("Location"))
	}
	if rr, _ := a.do("GET", "/?chat=1", nil); rr.Code != 303 || rr.Header().Get("Location") != "/chat" {
		t.Fatalf("/?chat=1: %d %s", rr.Code, rr.Header().Get("Location"))
	}
	if rr, _ := a.do("GET", "/chat", nil); rr.Code != 200 || !strings.Contains(rr.Body.String(), "Sign up") {
		t.Fatalf("/chat: %d", rr.Code)
	}
	a.do("POST", "/api/signin", map[string]string{"name": "Ana", "phone": "+15550003333"})
	b.do("POST", "/api/signin", map[string]string{"name": "Bo", "phone": "+15550004444"})
	// an order for Ana (customer key webpub:1)
	c, err := s.Customer("webpub:1", "Ana", "1")
	if err != nil {
		t.Fatal(err)
	}
	o, err := s.EnsureCart(c.ID)
	if err != nil {
		t.Fatal(err)
	}
	s.DB.Exec(`UPDATE orders SET status='awaiting', total=12.5 WHERE id=?`, o.ID)
	rr, _ := a.do("GET", "/products", nil)
	if rr.Code != 200 || !strings.Contains(rr.Body.String(), "Products") {
		t.Fatalf("products: %d %s", rr.Code, rr.Body.String())
	}
	rr, _ = a.do("GET", "/orders", nil)
	if body := rr.Body.String(); rr.Code != 200 || !strings.Contains(body, "12.50") {
		t.Fatalf("Ana's orders: %d %s", rr.Code, body)
	}
	if body := func() string { rr, _ := b.do("GET", "/orders", nil); return rr.Body.String() }(); strings.Contains(body, "12.50") || !strings.Contains(body, "No orders yet") {
		t.Fatal("another customer's order shown")
	}
	if rr, _ := a.do("GET", "/img/NOPE", nil); rr.Code != 404 {
		t.Fatalf("img: %d", rr.Code)
	}
}
