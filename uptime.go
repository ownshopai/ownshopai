package main

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Uptime record: the engine appends a line to uptime.log when it starts, once a minute while it runs,
// and when it stops normally. At the next start the last line says how the previous run ended: a "stop"
// line is a normal stop; a "beat" line means the process was killed (phone restart, low memory, the app
// being updated or force-stopped), and the time since that beat is how long the shop was down.
//
//	<RFC3339> start <boot id> <version>
//	<RFC3339> beat
//	<RFC3339> stop

const uptimeFile = "uptime.log"

type UptimeView struct {
	Since      time.Time     `json:"since"`
	LastReason string        `json:"last_restart_reason"`
	LastDown   time.Duration `json:"-"`
	DownFrom   time.Time     `json:"down_from,omitempty"`
	BootID     string        `json:"boot_id"`
}

var uptime struct {
	mu sync.Mutex
	v  UptimeView
	ok bool
}

func bootID() string {
	b, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	if err != nil {
		return "-"
	}
	return strings.TrimSpace(string(b))
}

// readUptime returns the last start line and the last line of the file.
func readUptime(path string) (lastStart, last string, n int) {
	f, err := os.Open(path)
	if err != nil {
		return "", "", 0
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		l := strings.TrimSpace(sc.Text())
		if l == "" {
			continue
		}
		n++
		last = l
		if f := strings.Fields(l); len(f) >= 2 && f[1] == "start" {
			lastStart = l
		}
	}
	return
}

// whyRestarted reads the previous run's end from the log.
func whyRestarted(lastStart, last, boot, ver string, now time.Time) (reason string, from time.Time) {
	if last == "" {
		return "first start", time.Time{}
	}
	f := strings.Fields(last)
	t, _ := time.Parse(time.RFC3339, f[0])
	prevBoot, prevVer := "", ""
	if s := strings.Fields(lastStart); len(s) >= 4 {
		prevBoot, prevVer = s[2], s[3]
	}
	switch {
	case len(f) >= 2 && f[1] == "stop":
		reason = "stopped normally"
	case prevBoot != "" && prevBoot != "-" && boot != "-" && prevBoot != boot:
		reason = "the phone restarted"
	case prevVer != "" && prevVer != ver:
		reason = "updated from " + prevVer
	default:
		reason = "the app was stopped (the phone closed it to save memory or battery, or it was force-stopped)"
	}
	return reason, t
}

// startUptime records this start and writes a beat every minute until ctx ends; stop records a normal stop.
func startUptime(ctx context.Context, dir string) (stop func()) {
	path := filepath.Join(dir, uptimeFile)
	now := time.Now().UTC()
	lastStart, last, n := readUptime(path)
	boot := bootID()
	reason, from := whyRestarted(lastStart, last, boot, version, now)
	if n > 2000 { // keep it small: the last start line and what follows is all that is read
		os.WriteFile(path, []byte(lastStart+"\n"+last+"\n"), 0o600)
	}
	ver := strings.ReplaceAll(version, " ", "_")
	if ver == "" {
		ver = "-"
	}
	appendLine(path, fmt.Sprintf("%s start %s %s", now.Format(time.RFC3339), boot, ver))
	uptime.mu.Lock()
	uptime.v = UptimeView{Since: now, LastReason: reason, DownFrom: from, BootID: boot}
	if !from.IsZero() {
		uptime.v.LastDown = now.Sub(from)
	}
	uptime.ok = true
	uptime.mu.Unlock()
	done := make(chan struct{})
	go func() {
		t := time.NewTicker(time.Minute)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-done:
				return
			case <-t.C:
				appendLine(path, time.Now().UTC().Format(time.RFC3339)+" beat")
			}
		}
	}()
	var once sync.Once
	return func() {
		once.Do(func() {
			close(done)
			appendLine(path, time.Now().UTC().Format(time.RFC3339)+" stop")
		})
	}
}

func appendLine(path, l string) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	f.WriteString(l + "\n")
	f.Close()
}

func uptimeView() (UptimeView, bool) {
	uptime.mu.Lock()
	defer uptime.mu.Unlock()
	return uptime.v, uptime.ok
}

// roughDur: "3 days 4 hours", "2 hours 5 minutes", "7 minutes", "less than a minute".
func roughDur(d time.Duration) string {
	m := int(d.Minutes())
	pl := func(n int, w string) string {
		if n == 1 {
			return "1 " + w
		}
		return fmt.Sprintf("%d %ss", n, w)
	}
	switch {
	case m < 1:
		return "less than a minute"
	case m < 60:
		return pl(m, "minute")
	case m < 24*60:
		return strings.TrimSuffix(pl(m/60, "hour")+" "+pl(m%60, "minute"), " 0 minutes")
	default:
		return pl(m/(24*60), "day") + " " + pl(m%(24*60)/60, "hour")
	}
}

// uptimeText is the Diagnostics line: "Online for 3 hours 2 minutes. Last restart: the phone restarted (down 4 minutes)."
func uptimeText() string {
	v, ok := uptimeView()
	if !ok {
		return ""
	}
	s := "Online for " + roughDur(time.Since(v.Since)) + " (since " + v.Since.Local().Format("2 Jan 15:04") + "). Last restart: " + v.LastReason
	if v.LastDown > 0 && v.LastReason != "first start" {
		s += " (down about " + roughDur(v.LastDown) + ")"
	}
	return s + "."
}
