package main

import (
	"net/http"
	"strings"
)

// Offline delivery helpers for the public chat (browser outbox and the link service's offline queue).

// edgeCacheable marks the pages the link service may keep a copy of and show while the shop is offline:
// the shop page, the chat page, the app shell and the product photos, and only as rendered for a browser
// with no cookie, so nothing personal is ever kept. Pages carry the empty element <div id="ownshop-offline"></div>
// (html/template drops comments) where the link service puts its "shop is offline" banner.
func edgeCacheable(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && edgePath(r.URL.Path) {
			w.Header().Add("Vary", "Cookie")
			if _, err := r.Cookie(pubCookie); err != nil {
				w.Header().Set("X-Ownshop-Cache", "public")
			}
		}
		h.ServeHTTP(w, r)
	})
}

func edgePath(p string) bool {
	switch p {
	case "/", "/chat", "/products", "/style.css", "/sw.js", "/manifest.webmanifest", "/icon-192.png", "/icon-512.png":
		return true
	}
	return strings.HasPrefix(p, "/img/")
}

// outboxJS is the browser outbox, shared by the chat page and the service worker: messages wait in
// IndexedDB with their own id until the shop has taken them (200), or the link service has queued them for
// an offline shop (202). A retry is harmless: the shop takes each id once.
const outboxJS = `const OB = {
  db() { return new Promise((ok, bad) => { const r = indexedDB.open('ownshop-chat', 1); r.onupgradeneeded = () => r.result.createObjectStore('outbox', {keyPath: 'cid'}); r.onsuccess = () => ok(r.result); r.onerror = () => bad(r.error); }); },
  req(r) { return new Promise((ok, bad) => { r.onsuccess = () => ok(r.result); r.onerror = () => bad(r.error); }); },
  async run(mode, f) { const d = await OB.db(); try { return await OB.req(f(d.transaction('outbox', mode).objectStore('outbox'))); } finally { d.close(); } },
  async all() { return (await OB.run('readonly', s => s.getAll())).sort((a, b) => a.ts - b.ts); },
  put(m) { return OB.run('readwrite', s => s.put(m)); },
  del(cid) { return OB.run('readwrite', s => s.delete(cid)); },
  clear() { return OB.run('readwrite', s => s.clear()); },
  busy: null,
  flush() { if (!OB.busy) OB.busy = OB.send().finally(() => { OB.busy = null; }); return OB.busy; },
  async send() {
    for (const m of await OB.all()) {
      if (m.state !== 'queued') continue;
      let r;
      try { r = await fetch('/api/send', {method: 'POST', headers: {'Content-Type': 'application/json'}, body: JSON.stringify({text: m.text, cid: m.cid}), credentials: 'same-origin'}); }
      catch (e) { return 'offline'; }
      if (r.status === 202) { m.state = 'relay'; await OB.put(m); continue; }
      if (r.ok) { m.state = 'sent'; await OB.put(m); continue; }
      if (r.status === 401) return 'signin';
      if (r.status === 503 || r.status === 429 || r.status >= 500) return 'offline';
      let err = 'try again'; try { err = (await r.json()).error || err; } catch (_) {}
      m.state = 'failed'; m.error = err; await OB.put(m);
    }
    return 'done';
  }
};
`

// validCID: a browser message id, 8 to 64 of A-Z a-z 0-9 - _.
func validCID(s string) bool {
	if len(s) < 8 || len(s) > 64 {
		return false
	}
	for _, c := range s {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

func (s *Store) hasPubCID(user int64, cid string) bool {
	var n int
	s.DB.QueryRow(`SELECT COUNT(*) FROM pub_messages WHERE user_id=? AND cid=?`, user, cid).Scan(&n)
	return n > 0
}
