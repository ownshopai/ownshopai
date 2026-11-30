package main

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"
)

// On Android the whisper model is not in the APK: the smaller 5-bit base model (same words as ggml-base.bin on
// our English and Tamil clips) is downloaded once, into the models folder, when voice notes are switched on or
// the first voice note arrives. Until it is in, a voice note is handed to the owner as before.
const (
	phoneWhisperModel = "models/ggml-base-q5_1.bin"
	phoneWhisperURL   = "https://downloads.deemwar.com/ownshopai/models/ggml-base-q5_1.bin"
	phoneWhisperSHA   = "422f1ae452ade6f30a004d7e5c6a43195e4433bc370bf23fac9cc591f01a8898"
	phoneWhisperSize  = 59707625
)

var voiceFetch struct {
	sync.Mutex
	running bool
	err     string
}

func whisperOnPhone() bool { return runtime.GOOS == "android" }

// voiceModelReady returns nil when the model is there; otherwise (Android) it starts the download once and says so.
func voiceModelReady(s *Store) error {
	if !whisperOnPhone() || s.Get("whisper_model") != "" {
		return nil
	}
	if _, err := os.Stat(whisperModel(s)); err == nil {
		return nil
	}
	voiceFetch.Lock()
	defer voiceFetch.Unlock()
	if !voiceFetch.running {
		voiceFetch.running = true
		go fetchVoiceModel(modelsDir())
	}
	msg := fmt.Sprintf("the voice model (%d MB, once) is downloading; voice notes are read once it is in", phoneWhisperSize>>20)
	if voiceFetch.err != "" {
		msg += " (last try: " + voiceFetch.err + ")"
	}
	return errors.New(msg)
}

// voiceNote is the line under the Voice notes switch: whether the model is there, downloading, or failed.
func voiceNote(s *Store) string {
	if !voiceOn(s) || !whisperOnPhone() {
		return ""
	}
	if _, err := os.Stat(whisperModel(s)); err == nil {
		return "Voice model ready."
	}
	voiceFetch.Lock()
	defer voiceFetch.Unlock()
	if voiceFetch.running {
		return "Downloading the voice model (57 MB)..."
	}
	if voiceFetch.err != "" {
		return "The voice model did not download (" + voiceFetch.err + "). Save again to retry."
	}
	return "The voice model downloads on the next voice note."
}

func modelsDir() string {
	if d := os.Getenv("OWNSHOP_MODELS"); d != "" {
		return d
	}
	return "models"
}

func fetchVoiceModel(dir string) {
	err := downloadVerified(phoneWhisperURL, phoneWhisperSHA, filepath.Join(dir, filepath.Base(phoneWhisperModel)))
	voiceFetch.Lock()
	voiceFetch.running = false
	voiceFetch.err = ""
	if err != nil {
		voiceFetch.err = err.Error()
		log.Printf("voice model: %v", err)
	} else {
		log.Printf("voice model: downloaded")
	}
	voiceFetch.Unlock()
}

// downloadVerified writes url to path only when its sha256 matches (through a .part file, so a cut download
// never looks like a model).
func downloadVerified(url, want, path string) error {
	t0 := time.Now()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	res, err := (&http.Client{Timeout: 30 * time.Minute}).Get(url)
	if err != nil {
		return fmt.Errorf("download: %v", err)
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return fmt.Errorf("download: the server answered %d", res.StatusCode)
	}
	part := path + ".part"
	f, err := os.Create(part)
	if err != nil {
		return err
	}
	h := sha256.New()
	_, err = io.Copy(io.MultiWriter(f, h), res.Body)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil && hex.EncodeToString(h.Sum(nil)) != want {
		err = errors.New("download: the file is damaged (checksum)")
	}
	if err != nil {
		os.Remove(part)
		return err
	}
	log.Printf("voice model: %s in %s", filepath.Base(path), time.Since(t0).Round(time.Second))
	return os.Rename(part, path)
}
