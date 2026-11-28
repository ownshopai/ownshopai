package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Updates. The version is baked in at build time (-ldflags "-X main.version=..."; see Taskfile.yml).
// The app reads one small JSON file, the update manifest, from the same download host as the installers:
//
//	{"version":"2026.11.28.1015+74ef87a","notes":"...","files":{"windows-amd64":{"url":"...","sha256":"..."},...}}
//
// "Update now" downloads the installer for this computer, checks its sha256, and runs it. On Windows the
// setup program (cmd/ownshop-setup) replaces the program and starts it again; the shop's data is never touched.
// The Settings page card and "ownshop update" use the same code (Updater).

// version is set at build time; "dev" for a plain go build.
var version = "dev"

// theUpdater serves the Settings card and the owner port.
var theUpdater = &Updater{}

const (
	defaultManifestURL = "https://downloads.deemwar.com/ownshopai/update.json"
	maxManifestBytes   = 1 << 20
)

// Manifest is the update manifest the release task writes (scripts/update-manifest.sh).
type Manifest struct {
	Version string          `json:"version"`
	Notes   string          `json:"notes"`
	Files   map[string]File `json:"files"`
}

// File is one installer in the manifest.
type File struct {
	URL    string `json:"url"`
	SHA256 string `json:"sha256"`
}

// platformKey names this computer's installer in the manifest: windows-amd64, windows-arm64, macos-arm64.
func platformKey() string {
	os := runtime.GOOS
	if os == "darwin" {
		os = "macos"
	}
	return os + "-" + runtime.GOARCH
}

// ParseManifest reads and checks a manifest: a version, and for every file an https URL and a 64 digit sha256.
func ParseManifest(b []byte) (*Manifest, error) {
	var m Manifest
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, fmt.Errorf("the update information could not be read: %w", err)
	}
	m.Version = strings.TrimSpace(m.Version)
	if _, ok := parseVersion(m.Version); !ok {
		return nil, fmt.Errorf("the update information has no usable version (%q)", m.Version)
	}
	for k, f := range m.Files {
		u, err := url.Parse(f.URL)
		if err != nil || u.Scheme != "https" || u.Host == "" {
			return nil, fmt.Errorf("the update file for %s has no https address", k)
		}
		if h, err := hex.DecodeString(f.SHA256); err != nil || len(h) != sha256.Size {
			return nil, fmt.Errorf("the update file for %s has no valid sha256", k)
		}
		f.SHA256 = strings.ToLower(f.SHA256)
		m.Files[k] = f
	}
	return &m, nil
}

// parseVersion splits "v2026.11.28.1015+74ef87a" into its numbers; the part after "+" is a label only.
func parseVersion(v string) ([]int, bool) {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	if i := strings.IndexByte(v, '+'); i >= 0 {
		v = v[:i]
	}
	if v == "" {
		return nil, false
	}
	var n []int
	for _, p := range strings.Split(v, ".") {
		x, err := strconv.Atoi(p)
		if err != nil || x < 0 {
			return nil, false
		}
		n = append(n, x)
	}
	return n, true
}

// newerVersion reports whether candidate is newer than current. A developer build ("dev" or anything that is
// not a version number) is never updated over, and an unreadable candidate is never newer.
func newerVersion(current, candidate string) bool {
	c, ok1 := parseVersion(current)
	n, ok2 := parseVersion(candidate)
	if !ok1 || !ok2 {
		return false
	}
	for i := 0; i < len(c) || i < len(n); i++ {
		var a, b int
		if i < len(c) {
			a = c[i]
		}
		if i < len(n) {
			b = n[i]
		}
		if b != a {
			return b > a
		}
	}
	return false
}

// Check is the answer to "is there an update".
type Check struct {
	Current, Latest, Notes string
	Newer                  bool
	File                   File // the installer for this computer (when Newer)
}

// Updater checks, downloads and installs.
type Updater struct {
	ManifestURL string       // "" means OWNSHOP_UPDATE_URL, else defaultManifestURL
	Client      *http.Client // nil means a client with no overall timeout
	Platform    string       // "" means this computer
	Version     string       // "" means the built-in version
	TempDir     string       // "" means the system temp folder
	// Launch runs the downloaded installer; tests replace it.
	Launch func(path string) error

	mu sync.Mutex
	st UpdateState
}

// UpdateState is what the Settings card shows. State: idle, checking, downloading, installing, done, error.
type UpdateState struct {
	State   string
	Check   *Check
	Done    int64 // bytes downloaded
	Total   int64
	Err     string
	Note    string // a plain sentence about what happens next
	Checked time.Time
	Manual  bool // the installer was opened for the owner to finish (macOS)
}

func (u *Updater) current() string {
	if u.Version != "" {
		return u.Version
	}
	return version
}

func (u *Updater) platform() string {
	if u.Platform != "" {
		return u.Platform
	}
	return platformKey()
}

func (u *Updater) manifestURL() string {
	if u.ManifestURL != "" {
		return u.ManifestURL
	}
	if v := os.Getenv("OWNSHOP_UPDATE_URL"); v != "" {
		return v
	}
	return defaultManifestURL
}

func (u *Updater) client() *http.Client {
	if u.Client != nil {
		return u.Client
	}
	return &http.Client{}
}

// Check reads the manifest and compares it with the running version.
func (u *Updater) Check(ctx context.Context) (*Check, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", u.manifestURL(), nil)
	if err != nil {
		return nil, err
	}
	res, err := u.client().Do(req)
	if err != nil {
		return nil, errors.New("could not reach the update server. Check that this computer is online and try again")
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("the update server answered %d. Try again later", res.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, maxManifestBytes))
	if err != nil {
		return nil, errors.New("the update information was cut off. Try again")
	}
	m, err := ParseManifest(b)
	if err != nil {
		return nil, err
	}
	c := &Check{Current: u.current(), Latest: m.Version, Notes: m.Notes}
	if newerVersion(c.Current, m.Version) {
		f, ok := m.Files[u.platform()]
		if !ok {
			return nil, fmt.Errorf("version %s is out, but not yet for this computer (%s)", m.Version, u.platform())
		}
		c.Newer, c.File = true, f
	}
	return c, nil
}

// Download fetches the installer into a new folder under TempDir and refuses it unless its sha256 matches.
// progress (optional) gets bytes done and total (-1 when unknown).
func (u *Updater) Download(ctx context.Context, f File, progress func(done, total int64)) (string, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", f.URL, nil)
	if err != nil {
		return "", err
	}
	res, err := u.client().Do(req)
	if err != nil {
		return "", errors.New("the download could not start. Check that this computer is online and try again")
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return "", fmt.Errorf("the download failed (the server answered %d). Try again later", res.StatusCode)
	}
	dir, err := os.MkdirTemp(u.TempDir, "ownshop-update-")
	if err != nil {
		return "", errors.New("could not make a temporary folder for the download")
	}
	path := filepath.Join(dir, installerName(u.platform(), f.URL))
	w, err := os.Create(path)
	if err != nil {
		os.RemoveAll(dir)
		return "", errors.New("could not save the download. Is the disk full?")
	}
	h := sha256.New()
	var done int64
	buf := make([]byte, 256<<10)
	last := time.Now()
	for {
		n, rerr := res.Body.Read(buf)
		if n > 0 {
			h.Write(buf[:n])
			if _, werr := w.Write(buf[:n]); werr != nil {
				w.Close()
				os.RemoveAll(dir)
				return "", errors.New("could not save the download. Is the disk full?")
			}
			done += int64(n)
			if progress != nil && time.Since(last) > 250*time.Millisecond {
				progress(done, res.ContentLength)
				last = time.Now()
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			w.Close()
			os.RemoveAll(dir)
			return "", errors.New("the download was interrupted. Try again")
		}
	}
	if err := w.Close(); err != nil {
		os.RemoveAll(dir)
		return "", errors.New("could not save the download. Is the disk full?")
	}
	if progress != nil {
		progress(done, res.ContentLength)
	}
	if got := hex.EncodeToString(h.Sum(nil)); !strings.EqualFold(got, f.SHA256) {
		os.RemoveAll(dir)
		return "", errors.New("the downloaded file did not pass the safety check, so it was not installed. Try again, and if it keeps failing, download OwnShop AI again from ownshopai.store")
	}
	return path, nil
}

// installerName keeps the file's extension; the Windows installer is always called ownshop-setup.exe.
func installerName(platform, rawURL string) string {
	if strings.HasPrefix(platform, "windows") {
		return "ownshop-setup.exe"
	}
	if strings.HasSuffix(rawURL, ".dmg") {
		return "ownshop.dmg"
	}
	return "ownshop-update"
}

// Install downloads the installer for this computer and runs it. On Windows the setup replaces this program
// and starts it again, so the caller should expect to be stopped. On macOS the disk image is opened and the
// owner drags the app over (manual is true).
func (u *Updater) Install(ctx context.Context, c *Check, progress func(done, total int64)) (manual bool, err error) {
	if c == nil || !c.Newer {
		return false, errors.New("there is no newer version to install")
	}
	path, err := u.Download(ctx, c.File, progress)
	if err != nil {
		return false, err
	}
	launch := u.Launch
	if launch == nil {
		launch = launchInstaller
	}
	if err := launch(path); err != nil {
		os.RemoveAll(filepath.Dir(path))
		return false, errors.New("the new version was downloaded but could not be started: " + err.Error())
	}
	return strings.HasPrefix(u.platform(), "macos"), nil
}

// launchInstaller starts the installer so that it outlives this program: the Windows setup stops OwnShop AI by
// name (not its process tree), replaces the files and starts it again.
func launchInstaller(path string) error {
	switch runtime.GOOS {
	case "windows":
		c := exec.Command(path, "/silent")
		hideConsole(c)
		if err := c.Start(); err != nil {
			return err
		}
		return c.Process.Release()
	case "darwin":
		return exec.Command("open", path).Run()
	}
	return errors.New("updates are not available on this system")
}

// ---- Settings page and the owner port ----

// snapshot returns a copy of the state for the page.
func (u *Updater) snapshot() UpdateState {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.st
}

func (u *Updater) busy() bool {
	s := u.snapshot().State
	return s == "checking" || s == "downloading" || s == "installing"
}

func (u *Updater) set(f func(s *UpdateState)) {
	u.mu.Lock()
	f(&u.st)
	u.mu.Unlock()
}

// StartCheck checks in the background; false when one is already running.
func (u *Updater) StartCheck() bool {
	u.mu.Lock()
	if u.st.State == "checking" || u.st.State == "downloading" || u.st.State == "installing" {
		u.mu.Unlock()
		return false
	}
	u.st = UpdateState{State: "checking"}
	u.mu.Unlock()
	go func() {
		c, err := u.Check(context.Background())
		u.set(func(s *UpdateState) {
			s.Checked = time.Now()
			if err != nil {
				s.State, s.Err = "error", err.Error()
				return
			}
			s.State, s.Check = "idle", c
		})
	}()
	return true
}

// StartInstall downloads and installs the update found by the last check, in the background.
func (u *Updater) StartInstall() bool {
	u.mu.Lock()
	c := u.st.Check
	if u.st.State == "checking" || u.st.State == "downloading" || u.st.State == "installing" || c == nil || !c.Newer {
		u.mu.Unlock()
		return false
	}
	u.st = UpdateState{State: "downloading", Check: c, Checked: u.st.Checked}
	u.mu.Unlock()
	go func() {
		manual, err := u.Install(context.Background(), c, func(done, total int64) {
			u.set(func(s *UpdateState) { s.Done, s.Total = done, total })
		})
		u.set(func(s *UpdateState) {
			if err != nil {
				s.State, s.Err = "error", err.Error()
				return
			}
			if manual {
				s.State, s.Manual = "done", true
				s.Note = "The new version was downloaded and opened. Drag OwnShop AI onto Applications, then open it again. (Updating by itself is not on the Mac yet.)"
				return
			}
			s.State = "installing"
			s.Note = "Installing the new version. OwnShop AI closes for a minute and opens again by itself. Your shop's data is kept. If this page does not come back, open OwnShop AI again."
		})
	}()
	return true
}

// UpdateView is what the Settings template reads.
type UpdateView struct {
	Version, State, Err, Note, Latest, Notes string
	Newer, Busy, Manual                      bool
	Percent                                  int // -1 when the size is not known
}

func (u *Updater) view() UpdateView {
	s := u.snapshot()
	v := UpdateView{Version: u.current(), State: s.State, Err: s.Err, Note: s.Note, Manual: s.Manual, Percent: -1,
		Busy: s.State == "checking" || s.State == "downloading" || s.State == "installing"}
	if s.Check != nil {
		v.Latest, v.Notes, v.Newer = s.Check.Latest, s.Check.Notes, s.Check.Newer
	}
	if s.Total > 0 {
		v.Percent = int(s.Done * 100 / s.Total)
	}
	return v
}

func (a *App) updateRoutes(m *http.ServeMux) {
	m.HandleFunc("POST /update/check", func(w http.ResponseWriter, r *http.Request) {
		theUpdater.StartCheck()
		http.Redirect(w, r, "/settings#updates", http.StatusSeeOther)
	})
	m.HandleFunc("POST /update/install", func(w http.ResponseWriter, r *http.Request) {
		theUpdater.StartInstall()
		http.Redirect(w, r, "/settings#updates", http.StatusSeeOther)
	})
}

// runUpdate is "ownshop update [--check]": the same code path as the Settings card.
func runUpdate(args []string, out io.Writer) error {
	check := false
	for _, a := range args {
		switch a {
		case "--check", "-check":
			check = true
		default:
			return fmt.Errorf("usage: ownshop update [--check]")
		}
	}
	u := &Updater{}
	fmt.Fprintf(out, "OwnShop AI version %s\n", u.current())
	c, err := u.Check(context.Background())
	if err != nil {
		return err
	}
	if !c.Newer {
		fmt.Fprintf(out, "You have the newest version (%s).\n", c.Latest)
		return nil
	}
	fmt.Fprintf(out, "New version %s is available.\n", c.Latest)
	if c.Notes != "" {
		fmt.Fprintf(out, "%s\n", c.Notes)
	}
	if check {
		fmt.Fprintln(out, "Run \"ownshop update\" to install it.")
		return nil
	}
	lastPct := -1
	manual, err := u.Install(context.Background(), c, func(done, total int64) {
		if total > 0 {
			if p := int(done * 100 / total); p != lastPct && p%10 == 0 {
				lastPct = p
				fmt.Fprintf(out, "downloading %d%%\n", p)
			}
		}
	})
	if err != nil {
		return err
	}
	if manual {
		fmt.Fprintf(out, "Downloaded and opened. Drag OwnShop AI onto Applications. Before: %s, after: %s\n", c.Current, c.Latest)
		return nil
	}
	fmt.Fprintf(out, "Installing. OwnShop AI restarts by itself. Before: %s, after: %s\n", c.Current, c.Latest)
	return nil
}
