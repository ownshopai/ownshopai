package main

import (
	"context"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	llmkit "github.com/muthuishere/toolnexus/golang"
)

type countBrain struct{ runs int }

func (c *countBrain) Run(context.Context, string, *llmkit.Toolkit) (llmkit.RunResult, error) {
	c.runs++
	return llmkit.RunResult{}, nil
}

// While a sign-in is in the browser the model is stopped; a customer message starts it again.
func TestPauseModelForSignin(t *testing.T) {
	s, _ := OpenStore(t.TempDir() + "/t.db")
	stopped := 0
	p := newPauseBrain(s, &countBrain{}, func() { stopped++ })
	pauseModelForSignin()
	if !p.paused || stopped != 1 {
		t.Fatalf("paused %v stopped %d", p.paused, stopped)
	}
	pauseModelForSignin() // twice is once
	if stopped != 1 {
		t.Fatal("stopped twice")
	}
	p.Run(context.Background(), "hi", nil) // no llama-server here: starts a noBrain, but no longer paused
	if p.paused {
		t.Fatal("a customer message did not start the model again")
	}
	p.Stop()
}

// A sign-in that went out and never came back is shown with a way to retry; the callback returns to the
// screen the sign-in started from (onboarding stays in onboarding).
func TestSigninPendingAndReturn(t *testing.T) {
	s, _ := OpenStore(t.TempDir() + "/t.db")
	fl := &fakeLinks{}
	app := &App{S: s, Hub: NewHub(nil), Link: &WebLink{S: s, Port: 2008}, Links: fl, Dir: t.TempDir()}
	StartLinkLogin(s, fl, "http://127.0.0.1:2007/website/linked")
	s.Set(setLinkStateAt, strconv.FormatInt(time.Now().Add(-3*time.Minute).Unix(), 10))
	req := httptest.NewRequest("GET", "/webshop", nil)
	req.Host = "127.0.0.1:2007"
	rr := httptest.NewRecorder()
	app.Routes().ServeHTTP(rr, req)
	st := app.linkState()
	if st["signin_pending"] == nil {
		t.Fatalf("no pending sign-in in %v", st)
	}
	d := map[string]any{}
	app.websiteData(d)
	if d["SigninPending"] == nil {
		t.Fatal("setup card has no pending note")
	}
	rec := httptest.NewRecorder()
	androidBack(rec, "/setup/4", nil)
	if !strings.Contains(rec.Body.String(), "ownshopai://open?path=%2Fsetup%2F4") {
		t.Fatalf("not back to onboarding: %s", rec.Body.String())
	}
}
