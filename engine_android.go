//go:build android && cgo

package main

// The Android engine: this package built with -buildmode=c-shared for android/arm64 is libownshop.so,
// which the Android app (android/) loads with System.load in its shop service process and drives
// through the JNI functions in engine_android.c. The app can swap this file for a newer one without
// reinstalling (the update replaces the engine, and with it the owner pages it serves).

/*
#cgo LDFLAGS: -llog
#include <stdlib.h>
extern void ownshop_busy(int on);
extern void ownshop_logcat(const char *line);
*/
import "C"

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"unsafe"
)

// logcat copies every engine log line to Android's log with tag OwnShop (adb logcat -s OwnShop).
type logcat struct{}

func (logcat) Write(p []byte) (int, error) {
	for _, line := range bytes.Split(bytes.TrimRight(p, "\n"), []byte("\n")) {
		cs := C.CString(string(line))
		C.ownshop_logcat(cs)
		C.free(unsafe.Pointer(cs))
	}
	return len(p), nil
}

var busy struct {
	sync.Mutex
	n int
}

func init() {
	busyHook = func(d int) {
		busy.Lock()
		defer busy.Unlock()
		was := busy.n > 0
		busy.n += d
		if now := busy.n > 0; now != was {
			on := 0
			if now {
				on = 1
			}
			C.ownshop_busy(C.int(on))
		}
	}
}

var engine struct {
	mu   sync.Mutex
	shop *Shop
	url  string
}

// engineStart runs the shop with every file in dataDir, helpers (llama-server, wacli) run as they are
// from helperDir (the app's native library folder) and the model looked up in modelsDir. It returns
// the owner page URL with the per-run token, or an error; it never exits the process.
func engineStart(dataDir, helperDir, modelsDir string) (string, error) {
	engine.mu.Lock()
	defer engine.mu.Unlock()
	if engine.shop != nil {
		return engine.url, nil
	}
	if dataDir == "" {
		return "", fmt.Errorf("no data folder")
	}
	os.Setenv("OWNSHOP_DATA_DIR", dataDir)
	os.Setenv("OWNSHOP_EMBEDDED", "1")
	if helperDir != "" {
		os.Setenv("OWNSHOP_HELPER_DIR", helperDir)
	}
	if modelsDir != "" {
		os.Setenv("OWNSHOP_MODELS", modelsDir)
	}
	if os.Getenv("HOME") == "" {
		os.Setenv("HOME", dataDir)
	}
	// The helpers are static Linux programs: they look for CA roots in Linux places, which Android does not
	// have, and then every TLS connection fails ("x509: certificate signed by unknown authority"; WhatsApp
	// linking did nothing). Point them, and this engine, at Android's own CA folders. Inherited by children.
	if os.Getenv("SSL_CERT_DIR") == "" {
		os.Setenv("SSL_CERT_DIR", "/apex/com.android.conscrypt/cacerts:/system/etc/security/cacerts")
	}
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return "", err
	}
	// Development only: a local link service (links-dev holds "api=<url>" and "ui=<url>" lines). The file is in
	// the app's private folder, which only a debuggable build lets adb write (run-as), so shops never have it.
	if b, err := os.ReadFile(filepath.Join(dataDir, "links-dev")); err == nil {
		for _, l := range strings.Split(string(b), "\n") {
			if v, ok := strings.CutPrefix(strings.TrimSpace(l), "api="); ok {
				os.Setenv("OWNSHOP_LINKS_API", v)
			} else if v, ok := strings.CutPrefix(strings.TrimSpace(l), "ui="); ok {
				os.Setenv("OWNSHOP_LINKS_UI", v)
			}
		}
	}
	if f, err := os.OpenFile(filepath.Join(dataDir, "ownshop.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600); err == nil {
		setLogOutput(io.MultiWriter(f, logcat{}))
	} else {
		setLogOutput(logcat{})
	}
	// the same port every start when it is free (the page and the app's checks stay on one address), else any
	ln, err := net.Listen("tcp", addrFor(defaultPort))
	if err != nil {
		if ln, err = net.Listen("tcp", "127.0.0.1:0"); err != nil {
			return "", fmt.Errorf("web: %w", err)
		}
	}
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		ln.Close()
		return "", err
	}
	token := hex.EncodeToString(b)
	dbPath := filepath.Join(dataDir, "ownshop.db")
	website := true
	if st, err := OpenStore(dbPath); err == nil {
		// the website channel (customer chat on the shop's free link): its listener is 127.0.0.1 only and the
		// link goes out through the relay, so it is on unless the owner set android_website to "off"
		website = st.Get("android_website") != "off"
		st.DB.Close()
	}
	sh, err := openShop(ShopOptions{Dir: dataDir, DBPath: dbPath, Listener: ln, Token: token, Website: website, ModelInBackground: true})
	if err != nil {
		ln.Close()
		return "", err
	}
	go func() {
		if err := sh.Serve(); err != nil {
			log.Printf("web: %v", err)
		}
	}()
	engine.shop = sh
	engine.url = fmt.Sprintf("http://127.0.0.1:%d/?t=%s", sh.Port(), token)
	log.Printf("OwnShop AI %s is running in the Android app on port %d", version, sh.Port())
	return engine.url, nil
}

func engineStop() {
	engine.mu.Lock()
	defer engine.mu.Unlock()
	if engine.shop != nil {
		engine.shop.Stop()
		engine.shop = nil
	}
}

// OwnshopStart returns "ok <url>" or "error <message>"; the caller frees it.
//
//export OwnshopStart
func OwnshopStart(dataDir, helperDir, modelsDir *C.char) *C.char {
	url, err := engineStart(C.GoString(dataDir), C.GoString(helperDir), C.GoString(modelsDir))
	if err != nil {
		return C.CString("error " + err.Error())
	}
	return C.CString("ok " + url)
}

//export OwnshopStop
func OwnshopStop() { engineStop() }

// OwnshopVersion returns the engine version; the caller frees it.
//
//export OwnshopVersion
func OwnshopVersion() *C.char { return C.CString(version) }
