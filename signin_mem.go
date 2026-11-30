package main

import (
	"context"
	"log"
	"strconv"
	"sync"
	"time"

	llmkit "github.com/muthuishere/toolnexus/golang"
)

// Signing in with Google happens in the phone's browser. On a 3-4 GB phone the browser and the local model
// (llama-server, about 1.2 GB) do not fit together: Android killed the browser's page and the app while the
// owner was signing in, and the sign-in never came back (Redmi 23076RN4BI, 2026-11-30). So while a sign-in is
// out in the browser the model is stopped, and started again when the sign-in comes back, is given up, or after
// signinPauseMax. A customer message meanwhile starts it again at once.

const signinPauseMax = 10 * time.Minute

// pauseBrain is the model with Pause and Resume.
type pauseBrain struct {
	mu     sync.Mutex
	s      *Store
	b      Brain
	stop   func()
	paused bool
	timer  *time.Timer
}

var signinModel struct {
	sync.Mutex
	p *pauseBrain
}

func newPauseBrain(s *Store, b Brain, stop func()) *pauseBrain {
	p := &pauseBrain{s: s, b: b, stop: stop}
	signinModel.Lock()
	signinModel.p = p
	signinModel.Unlock()
	return p
}

func (p *pauseBrain) Run(ctx context.Context, prompt string, tk *llmkit.Toolkit) (llmkit.RunResult, error) {
	p.mu.Lock()
	if p.paused {
		p.startLocked("a customer message")
	}
	b := p.b
	p.mu.Unlock()
	return b.Run(ctx, prompt, tk)
}

func (p *pauseBrain) startLocked(why string) {
	log.Printf("model: starting again (%s)", why)
	p.b, p.stop = startModel(p.s)
	p.paused = false
	if p.timer != nil {
		p.timer.Stop()
	}
}

// Stop stops the model for good (the shop is stopping).
func (p *pauseBrain) Stop() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.timer != nil {
		p.timer.Stop()
	}
	p.stop()
	p.stop = func() {}
	p.paused = false
}

func (p *pauseBrain) Pause(why string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.paused {
		return
	}
	log.Printf("model: stopped while %s (frees memory for the browser)", why)
	p.stop()
	p.stop = func() {}
	p.paused = true
	p.timer = time.AfterFunc(signinPauseMax, func() { p.Resume("the sign-in did not come back in " + signinPauseMax.String()) })
}

func (p *pauseBrain) Resume(why string) {
	go func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.paused {
			p.startLocked(why)
		}
	}()
}

func pauseModelForSignin() {
	signinModel.Lock()
	p := signinModel.p
	signinModel.Unlock()
	if p != nil {
		p.Pause("signing in with Google in the browser")
	}
}

func resumeModelAfterSignin(why string) {
	signinModel.Lock()
	p := signinModel.p
	signinModel.Unlock()
	if p != nil {
		p.Resume(why)
	}
}

// signinPending is how long ago a sign-in went out to the browser without coming back (0: none).
func signinPending(s *Store) time.Duration {
	if s.Get(setLinkState) == "" {
		return 0
	}
	at, err := strconv.ParseInt(s.Get(setLinkStateAt), 10, 64)
	if err != nil || at == 0 {
		return 0
	}
	return time.Since(time.Unix(at, 0))
}
