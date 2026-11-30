package main

import (
	"context"

	"crypto/subtle"
	"errors"
	"fmt"
	llmkit "github.com/muthuishere/toolnexus/golang"
	"log"
	"net"
	"net/http"
	"path/filepath"
	"sync"
	"time"
)

// ShopOptions says how to run one shop. The desktop program and the Android engine (engine_android.go)
// both use openShop; only the desktop exits the program on errors.
type ShopOptions struct {
	Dir, DBPath string
	Listener    net.Listener // the owner page listener (loopback)
	// Token, when set, is needed on every owner page request except /health: as ?t=<token> once (it is
	// then kept in a cookie), the ownshop_token cookie, or the X-Ownshop-Token header. The Android app
	// uses it because any app on the phone can reach 127.0.0.1.
	Token string
	// Website starts the public web chat listener (a TCP port other devices can reach). The Android app
	// leaves it off unless the owner turns it on.
	Website bool
	// ModelInBackground starts the model after the owner page is up (Android: a restart must not keep the page
	// down while the model loads). Messages that arrive meanwhile wait for it.
	ModelInBackground bool
}

// busyHook, when set (the Android engine), is told when a customer message starts (+1) and ends (-1), so the
// app can keep the CPU awake only while a reply is being made.
var busyHook func(delta int)

// lateBrain is a model that is still starting: Run waits until it is there.
type lateBrain struct {
	ready chan struct{}
	b     Brain
}

func (l *lateBrain) Run(ctx context.Context, prompt string, tk *llmkit.Toolkit) (llmkit.RunResult, error) {
	select {
	case <-l.ready:
		return l.b.Run(ctx, prompt, tk)
	case <-ctx.Done():
		return llmkit.RunResult{}, ctx.Err()
	}
}

// Shop is a running shop: model, channels, products file, orders file, owner page.
type Shop struct {
	app  *App
	ln   net.Listener
	srv  *http.Server
	stop func()
	once sync.Once
}

// openShop starts everything except the owner page server (Serve). Errors are returned, never fatal.
func openShop(o ShopOptions) (*Shop, error) {
	if o.Listener == nil {
		return nil, errors.New("no listener")
	}
	if abs, err := filepath.Abs(o.Dir); err == nil {
		wacliHome = filepath.Join(abs, "wacli")
	}
	s, err := OpenStore(o.DBPath)
	if err != nil {
		return nil, fmt.Errorf("database: %w", err)
	}
	var m Brain
	var stopModel func()
	if o.ModelInBackground {
		lb := &lateBrain{ready: make(chan struct{})}
		var mu sync.Mutex
		stopped, stop := false, func() {}
		go func() {
			b, st := startModel(s)
			mu.Lock()
			lb.b, stop = b, st
			if stopped { // Stop came while the model was starting
				st()
			}
			mu.Unlock()
			close(lb.ready)
		}()
		m = lb
		stopModel = func() {
			mu.Lock()
			defer mu.Unlock()
			stopped = true
			stop()
		}
	} else {
		m, stopModel = startModel(s)
	}
	if onAndroid() { // the model is stopped while a Google sign-in is out in the browser (signin_mem.go)
		pb := newPauseBrain(s, m, stopModel)
		m, stopModel = pb, pb.Stop
	}
	hub := NewHub(nil)
	g := NewGuard(hub, s)
	g.Typing = hub.Typing
	bot := &Bot{S: s, M: m, Send: g, Debug: func(m string) { log.Println(m) }, Dir: o.Dir}
	go bot.Warm(context.Background())
	hub.OnMessage = func(in Inbound) {
		if h := busyHook; h != nil {
			h(1)
			defer h(-1)
		}
		receive(s, bot, in)
	}
	sf := NewShopFile(s, filepath.Join(o.Dir, "products.xlsx"))
	if err := sf.Load(); err != nil && sf.Status().Exists {
		log.Printf("products file: %v", err)
	}
	ordersCSV := filepath.Join(o.Dir, "orders.csv")
	s.AfterOrder = func() {
		sf.WriteStock()
		if err := WriteOrdersCSV(s, ordersCSV); err != nil {
			log.Printf("orders file: %v", err)
		}
	}
	WriteOrdersCSV(s, ordersCSV)
	ctx, cancel := context.WithCancel(context.Background())
	go sf.Watch(ctx, 2*time.Second)
	startChannels(s, hub)
	app := &App{S: s, Bot: bot, Hub: hub, File: sf, Dir: o.Dir, Links: newLinkService()}
	stopLink := func() {}
	if o.Website {
		stopLink = app.startWebsite(tcpPort(o.Listener))
	}
	go linkHeartbeat(ctx, s, app.Links)
	stopUptime := startUptime(ctx, o.Dir)
	sh := &Shop{app: app, ln: o.Listener, srv: &http.Server{Handler: tokenGate(o.Token, app.Routes())}}
	// stop the channels, the model (llama-server child), the relay, the page, then close the database
	sh.stop = func() {
		stopUptime()
		cancel()
		hub.Close()
		stopModel()
		stopLink()
		sh.srv.Close()
		s.DB.Close()
	}
	return sh, nil
}

// Serve answers the owner page until Stop; it returns nil after Stop.
func (sh *Shop) Serve() error {
	err := sh.srv.Serve(sh.ln)
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

// Stop ends the shop; safe to call more than once.
func (sh *Shop) Stop() { sh.once.Do(sh.stop) }

// Port is the owner page's TCP port (0 for a non-TCP listener).
func (sh *Shop) Port() int { return tcpPort(sh.ln) }

func tcpPort(ln net.Listener) int {
	if a, ok := ln.Addr().(*net.TCPAddr); ok {
		return a.Port
	}
	return 0
}

const tokenCookie = "ownshop_token"

// tokenGate lets a request through only with the per-run token (see ShopOptions.Token). "" lets all through.
func tokenGate(token string, h http.Handler) http.Handler {
	if token == "" {
		return h
	}
	ok := func(v string) bool { return v != "" && subtle.ConstantTimeCompare([]byte(v), []byte(token)) == 1 }
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// /website/linked is where the system browser comes back from the Google sign-in (Android): it has no
		// page cookie, and the sign-in's one-use state (with the PKCE verifier kept here) already guards it.
		if r.URL.Path == "/health" || r.URL.Path == "/website/linked" {
			h.ServeHTTP(w, r)
			return
		}
		if t := r.URL.Query().Get("t"); t != "" {
			if !ok(t) {
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
			http.SetCookie(w, &http.Cookie{Name: tokenCookie, Value: token, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
			q := r.URL.Query()
			q.Del("t")
			u := *r.URL
			u.RawQuery = q.Encode()
			http.Redirect(w, r, u.RequestURI(), http.StatusSeeOther)
			return
		}
		if c, err := r.Cookie(tokenCookie); (err == nil && ok(c.Value)) || ok(r.Header.Get("X-Ownshop-Token")) {
			h.ServeHTTP(w, r)
			return
		}
		http.Error(w, "forbidden", http.StatusForbidden)
	})
}
