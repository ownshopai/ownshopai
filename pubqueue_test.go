package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// A message retried with the same browser message id (outbox retry, relay replay) is taken once:
// one stored message, one reply, and the answer says duplicate.
func TestPubSendIdempotentOnCID(t *testing.T) {
	s, _, h, done := pubShop(t)
	a := &browser{t: t, h: h, ip: "198.51.100.9"}
	a.do("POST", "/api/signin", map[string]string{"name": "Ana", "phone": "+15550005555"})
	cid := "c-test-0001"
	rr, j := a.do("POST", "/api/send", map[string]string{"text": "do you have honey", "cid": cid})
	if rr.Code != 200 || j["duplicate"] != nil {
		t.Fatalf("first send: %d %v", rr.Code, j)
	}
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("no reply")
	}
	rr, j = a.do("POST", "/api/send", map[string]string{"text": "do you have honey", "cid": cid})
	if rr.Code != 200 || j["duplicate"] != true {
		t.Fatalf("retry: %d %v", rr.Code, j)
	}
	var n int
	s.DB.QueryRow(`SELECT COUNT(*) FROM pub_messages WHERE direction='in'`).Scan(&n)
	if n != 1 {
		t.Fatalf("%d customer messages stored, want 1", n)
	}
	select {
	case <-done:
		t.Fatal("the retry was answered again")
	case <-time.After(300 * time.Millisecond):
	}
	// the chat lists the id, so the page can match it with its outbox
	if _, j := a.do("GET", "/api/messages", nil); !strings.Contains(toJSON(j), cid) {
		t.Fatalf("messages without the cid: %v", j)
	}
	if rr, _ := a.do("POST", "/api/send", map[string]string{"text": "x", "cid": "bad id!"}); rr.Code != 400 {
		t.Fatalf("bad cid: %d", rr.Code)
	}
}

// Pages the link service may keep for offline use carry X-Ownshop-Cache only without a cookie, and the
// offline banner marker.
func TestEdgeCacheHeaderAndOfflineMarker(t *testing.T) {
	_, _, h, _ := pubShop(t)
	anon := &browser{t: t, h: h, ip: "198.51.100.10"}
	for _, p := range []string{"/", "/chat", "/sw.js", "/style.css"} {
		rr, _ := anon.do("GET", p, nil)
		if rr.Header().Get("X-Ownshop-Cache") != "public" {
			t.Fatalf("%s: no cache mark", p)
		}
		if (p == "/" || p == "/chat") && !strings.Contains(rr.Body.String(), `<div id="ownshop-offline"></div>`) {
			t.Fatalf("%s: no offline marker", p)
		}
	}
	anon.do("POST", "/api/signin", map[string]string{"name": "Bo", "phone": "+15550006666"})
	if rr, _ := anon.do("GET", "/", nil); rr.Header().Get("X-Ownshop-Cache") != "" {
		t.Fatal("a signed-in page is marked cacheable")
	}
	if rr, _ := anon.do("GET", "/api/me", nil); rr.Header().Get("X-Ownshop-Cache") != "" {
		t.Fatal("api marked cacheable")
	}
	if rr, _ := anon.do("GET", "/sw.js", nil); !strings.Contains(rr.Body.String(), "'sync'") || !strings.Contains(rr.Body.String(), "indexedDB") {
		t.Fatal("service worker without outbox sync")
	}
}

func toJSON(v any) string { b, _ := json.Marshal(v); return string(b) }

func TestWhyRestarted(t *testing.T) {
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	st := "2026-11-29T10:00:00Z start boot1 v1"
	cases := []struct{ last, boot, ver, want string }{
		{"", "boot1", "v1", "first start"},
		{"2026-11-29T11:00:00Z stop", "boot1", "v1", "stopped normally"},
		{"2026-11-29T11:00:00Z beat", "boot2", "v1", "the phone restarted"},
		{"2026-11-29T11:00:00Z beat", "boot1", "v2", "updated from v1"},
		{"2026-11-29T11:00:00Z beat", "boot1", "v1", "the app was stopped"},
	}
	for _, c := range cases {
		got, from := whyRestarted(st, c.last, c.boot, c.ver, now)
		if !strings.HasPrefix(got, c.want) {
			t.Fatalf("%q: %q", c.last, got)
		}
		if c.last != "" && now.Sub(from) != time.Hour {
			t.Fatalf("down from %v", from)
		}
	}
	if roughDur(125*time.Minute) != "2 hours 5 minutes" || roughDur(2*time.Hour) != "2 hours" {
		t.Fatal(roughDur(125*time.Minute), roughDur(2*time.Hour))
	}
}

func TestUptimeLog(t *testing.T) {
	dir := t.TempDir()
	stop := startUptime(t.Context(), dir)
	stop()
	startUptime(t.Context(), dir)
	if v, _ := uptimeView(); v.LastReason != "stopped normally" || !strings.Contains(uptimeText(), "Online for") {
		t.Fatalf("%+v %s", v, uptimeText())
	}
}
