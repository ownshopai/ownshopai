package main

import (
	"net/http"
	"net/url"
)

// Customer pages on the public link. "/" is the shop page: the shop's name, its products with photos and
// prices, and Sign up / Order buttons; anyone may browse it. Ordering (in the chat at /chat) and My orders
// need signing up (name + phone or email, website.go). An old shared chat link "/?chat=1" goes to /chat.
// A browser that has not signed up is sent to /chat?next=<page> and comes back after.

type pubProduct struct {
	Product
	Img, Out bool
}

// OrdersByCustomerPhone is every placed order (not a cart) of the customer with this phone key, newest first.
func (s *Store) OrdersByCustomerPhone(phone string) ([]*Order, error) {
	rows, err := s.DB.Query(`SELECT o.id FROM orders o JOIN customers c ON c.id=o.customer_id
	  WHERE c.phone=? AND o.status<>'cart' ORDER BY o.id DESC LIMIT 100`, phone)
	if err != nil {
		return nil, err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		rows.Scan(&id)
		ids = append(ids, id)
	}
	rows.Close()
	var out []*Order
	for _, id := range ids {
		o, err := s.Order(id)
		if err != nil {
			return nil, err
		}
		if o != nil {
			out = append(out, o)
		}
	}
	return out, nil
}

func (p *pubSite) shopRoutes(m *http.ServeMux) {
	g := p.guard
	m.HandleFunc("GET /chat", g(p.page))
	shop := func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" && r.URL.Query().Get("chat") != "" {
			http.Redirect(w, r, "/chat", http.StatusSeeOther)
			return
		}
		u, _ := p.user(r)
		ps, err := p.a.S.Products()
		if err != nil {
			http.Error(w, "could not read the products", 500)
			return
		}
		var out []pubProduct
		for _, x := range ps {
			out = append(out, pubProduct{x, ProductImage(ImagesDir(p.a.Dir), x.SKU) != "", !x.IsService() && x.Stock <= 0})
		}
		p.shopPage(w, "pubproducts", "Products", u, map[string]any{"Products": out})
	}
	m.HandleFunc("GET /{$}", g(shop))
	m.HandleFunc("GET /products", g(shop))
	m.HandleFunc("GET /orders", g(p.signedIn("/orders", func(w http.ResponseWriter, r *http.Request, u PubUser) {
		os, err := p.a.S.OrdersByCustomerPhone(u.Key())
		if err != nil {
			http.Error(w, "could not read your orders", 500)
			return
		}
		p.shopPage(w, "puborders", "My orders", u, map[string]any{"Orders": os})
	})))
	// product photos on the shop page, only for products that exist
	m.HandleFunc("GET /img/{sku}", g(func(w http.ResponseWriter, r *http.Request) {
		ps, _ := p.a.S.Products()
		for _, x := range ps {
			if x.SKU == r.PathValue("sku") {
				if f := ProductImage(ImagesDir(p.a.Dir), x.SKU); f != "" {
					w.Header().Set("Cache-Control", "private, max-age=3600")
					http.ServeFile(w, r, f)
					return
				}
			}
		}
		http.NotFound(w, r)
	}))
}

func (p *pubSite) signedIn(back string, h func(http.ResponseWriter, *http.Request, PubUser)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u, ok := p.user(r)
		if !ok {
			http.Redirect(w, r, "/chat?next="+url.QueryEscape(back), http.StatusSeeOther)
			return
		}
		h(w, r, u)
	}
}

func (p *pubSite) shopPage(w http.ResponseWriter, name, title string, u PubUser, d map[string]any) {
	w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; frame-ancestors 'none'")
	w.Header().Set("Cache-Control", "no-store")
	d["Title"], d["Me"], d["Theme"] = title, u, pubTheme
	p.a.page(w, name, d)
}
