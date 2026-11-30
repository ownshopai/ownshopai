package main

import (
	"context"
	"net/http"
	"time"

	qrcode "github.com/skip2/go-qrcode"
)

// Own screens for what used to be one long Settings page: Web shop (the free link, step by step),
// Channels (Web shop, Telegram, WhatsApp) and Payment.

// appInstallURL is what "Share this app" hands to another shop owner: the latest Android app.
const appInstallURL = "https://downloads.deemwar.com/ownshopai/android/ownshop.apk"

func (a *App) screenRoutes(m *http.ServeMux) {
	m.HandleFunc("GET /share-app/qr.png", func(w http.ResponseWriter, r *http.Request) {
		png, err := qrcode.Encode(appInstallURL, qrcode.Medium, 260)
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Write(png)
	})
	m.HandleFunc("GET /webshop", func(w http.ResponseWriter, r *http.Request) {
		d := map[string]any{"Msg": r.URL.Query().Get("msg"), "Ret": "webshop"}
		a.websiteData(d)
		delete(d, "Refresh") // the page follows the link live
		a.page(w, "webshop", d)
	})
	m.HandleFunc("GET /channels", func(w http.ResponseWriter, r *http.Request) {
		d := map[string]any{"Msg": r.URL.Query().Get("msg"), "Ret": "channels"}
		a.channelData(d)
		a.page(w, "channelspage", d)
	})
	m.HandleFunc("GET /shop", func(w http.ResponseWriter, r *http.Request) {
		d := map[string]any{"V": a.values(settingKeys...), "H": a.hoursForm(), "Msg": r.URL.Query().Get("msg"), "Ret": "shop"}
		a.page(w, "shopdetails", d)
	})
	m.HandleFunc("GET /payment", func(w http.ResponseWriter, r *http.Request) {
		d := map[string]any{"V": a.values("qr_path", "upi_id", "upi_name", "pay_note", "pay_link"), "Msg": r.URL.Query().Get("msg"),
			"Ret": "payment", "Pay": a.payForm(r.URL.Query().Get("pay"), false)}
		a.page(w, "paymentpage", d)
	})
}

// linkState is what the Web shop screen shows, as JSON (owner page only; no secrets).
func (a *App) linkState() map[string]any {
	v := a.Link.View()
	st := map[string]any{"signed_in": a.S.Get(setLinkAppKey) != "", "service_up": a.linkServiceUp(), "name": a.S.Get(setLinkName),
		"host": v.LinkHost, "state": v.State, "connected": v.Connected, "error": linkErrWords(v.Err)}
	if v.LinkHost != "" {
		st["url"] = "https://" + v.LinkHost
	}
	d := map[string]any{}
	a.websiteData(d)
	if off, _ := d["LinkOff"].(string); off != "" {
		st["off"] = off
	}
	if p, _ := d["SigninPending"].(string); p != "" {
		st["signin_pending"] = p
	}
	return st
}

func (a *App) linkJSONRoutes(m *http.ServeMux, need func(func(http.ResponseWriter, *http.Request)) http.HandlerFunc) {
	m.HandleFunc("GET /channels/website/state", need(func(w http.ResponseWriter, r *http.Request) {
		jsonOut(w, 200, a.linkState())
	}))
	// claim.json: the Web shop screen's "Get my link" (reserve the name, then connect); errors are the exact words.
	m.HandleFunc("POST /channels/website/claim.json", need(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()
		host, err := ClaimLink(ctx, a.S, a.Links, r.FormValue("name"))
		if err != nil {
			jsonOut(w, 200, map[string]any{"ok": false, "step": "reserve", "error": err.Error()})
			return
		}
		if err := a.Link.restart(); err != nil {
			jsonOut(w, 200, map[string]any{"ok": false, "step": "connect", "host": host, "error": err.Error()})
			return
		}
		jsonOut(w, 200, map[string]any{"ok": true, "host": host})
	}))
	m.HandleFunc("POST /channels/website/start.json", need(func(w http.ResponseWriter, r *http.Request) {
		if err := a.Link.Start(); err != nil {
			jsonOut(w, 200, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		jsonOut(w, 200, map[string]any{"ok": true})
	}))
}
