# OwnShop AI on Android (as built, 2026-11-29)

One APK, distributed through our own F-Droid repo (fdroid.deemwar.com), not Google Play. The whole shop runs on
the phone: owner pages, the AI model, WhatsApp (wacli), Telegram, web chat.

## Shape

| Part | What | Changes |
|---|---|---|
| Shell (`android/`, Kotlin, no libraries) | one Activity (WebView), a foreground service in its own process `:shop` with the "Shop open" notification, boot receiver, model download, engine updater | rarely |
| Engine `libownshop.so` | this repo built with `-buildmode=c-shared` for android/arm64 (`engine_android.go`, JNI glue `engine_android.c`) | every release, without reinstalling |
| Helpers `libllama-server.so`, `libwacli.so` | the static linux/arm64 builds from `task linux-arm64`, renamed so they ship as native libraries | with the APK |
| Model `qwen35-0.8b-q4km.gguf` | downloaded on first run into `filesDir/models`, resumable (HTTP Range), sha256 checked | rarely |

Build: `task android` (or `VERSION=... sh scripts/android-build.sh`; `GRADLE_TASK=assembleRelease` for a release build).
Makes `dist/android/ownshop-<version>.apk` and `dist/android/libownshop-<version>.so` (a "+" in the version is "-" in
file names, so download URLs carry no "+"). Needs Go, the NDK, JDK 17 or 21 (AGP 9.4 does not run on newer JDKs), Gradle
(the wrapper is in `android/`) and `bundled/linux-arm64/`.

### Go engine contract
- `Engine.start(dataDir, helperDir, modelsDir)` returns `"ok <url>"` or `"error <message>"`. It never exits the process:
  `openShop`/`Serve`/`Stop` in `shop.go` return errors (the desktop `startShop` still exits on them, as before).
- `Engine.stop()` stops channels, llama-server, the relay, the page, and closes the database.
- The owner page listens on `127.0.0.1:<random port>`; every request needs the per-run token (`?t=` once, then an
  HttpOnly SameSite=Strict cookie, or the `X-Ownshop-Token` header). Other apps on the phone can reach loopback but
  not the token. Loopback + token was simpler than a unix socket and needs no WebView interception, so POST forms,
  uploads (the WebView file chooser is wired) and redirects work as in a browser.
- The public web chat port is **off** on Android unless the setting `android_website` is `on` (no owner UI for it yet).
- Helpers are run from `nativeLibraryDir` (`OWNSHOP_HELPER_DIR`, files named `lib<name>.so`), nothing is unpacked.
  The APK uses `extractNativeLibs=true` / legacy packaging so the files exist on disk.

### Updates without reinstalling
The shell reads `https://downloads.deemwar.com/ownshopai/update.json`. Entry `android-arm64-engine` (`url`, `sha256`,
`version`; without its own version the manifest's is used) is written by `scripts/update-manifest.sh` when
`dist/android/libownshop-<version>.so` exists (checked: the desktop `ParseManifest` accepts the result). Optional entry `android-arm64-model` overrides the model URL/sha.
1. Newer than the running engine (and not a version that already failed here): ask the owner ("Update now").
2. Download to `engine/download/`, verify sha256 (a mismatch is deleted and reported).
3. Stop the `:shop` process, move `engine/current` to `engine/previous`, put the new one in `engine/current`, start.
4. The service `System.load`s the chosen engine (the downloaded one only when newer than the APK's own).
   If loading or `start` fails, or two starts in a row died before answering (marker file `engine/attempt`; starting
   waits up to 90 s for the model, so one kill by a reboot or the low-memory killer is not counted against the engine),
   it rolls back (`current` to `bad`, `previous` to `current`, else the APK's engine) and restarts itself.

A loaded library cannot be unloaded, which is why the shop has its own process: every swap is a fresh process.

## Always on
The owner marks the app Unrestricted; the shop then runs all the time.
- Foreground service type `specialUse` with the "Shop open" notification, `START_STICKY`, in its own `:shop` process,
  started by the activity. Closing or swiping the app away leaves it running.
- `BootReceiver`: `BOOT_COMPLETED`, `LOCKED_BOOT_COMPLETED` (only delivered to direct-boot-aware apps, so in practice
  the normal boot event starts it) and `MY_PACKAGE_REPLACED` start the service. All three may start a foreground
  service from the background.
- Battery: a one-time prompt (`REQUEST_IGNORE_BATTERY_OPTIMIZATIONS`) when the shop first opens, plus an "Always on
  (Android)" card in Settings, shown only inside the app through a JS bridge (`OwnShopApp`). The card shows the
  current state and has buttons to ask for the exemption and to open the app's battery page.
- Wake lock: the engine tells the app when a customer message starts and ends (`busyHook` -> JNI `Engine.onBusy`),
  and a partial wake lock `ownshop:reply` is held only for that time (10 min cap). Engine updates hold `ownshop:update`.
- Watchdog: an inexact 15-minute alarm (`WatchdogReceiver`) checks `/health` and starts the service when it doesn't
  answer. A crash of the shop process is restarted by the system (`START_STICKY`).
- The engine binds 127.0.0.1:2007 when that port is free (otherwise any port) and starts the model in the background
  (`ModelInBackground`), so after any restart the page answers within about a second while the model loads.

Emulator results (time until `/health` answered again):

| Event | Result |
|---|---|
| App swiped away from recents | the shop process was untouched and kept answering |
| `adb shell am kill` | no effect: a foreground service is not killable this way, still answering |
| Crash (SIGSEGV to the shop process) | 1.6 s |
| Second crash right after (SIGKILL) | 4.3 s |
| Reboot | 8.7 s after boot completed (about 29 s after the reboot command), app not opened |
| APK reinstall over a running app (`MY_PACKAGE_REPLACED`) | about 1 s |
| Engine auto-update | page down for 0.6 s at most (polled every 200 ms) |
| Chat reply | `ownshop:reply` acquired when the message arrived, released 1.5 s later after the reply |

Not verified: the watchdog actually firing (it is registered: `dumpsys alarm` lists it every 900 s; firing needs 15+
minutes with the service down and not restarted by the system). The Settings card HTML is served
(checked on `/settings`), but the card was not opened visually in the app. After a **force
stop** (Settings > Force stop, or `am force-stop`) Android delivers no broadcasts and cancels alarms until the app is
opened again, so neither boot nor the watchdog start it. That is Android's rule; tell the owner never to force stop the app.

## Verified on the emulator (Android 15 / API 35, arm64, google_apis)
- Engine loads from the APK; the WebView shows the owner pages (setup wizard) through the token URL.
- In the WebView: wizard "Next" (POST form, 303 redirect, token cookie) and a products.xlsx upload through the system
  file chooser ("Read 15 products and 4 questions") both work.
- llama-server runs from `nativeLibraryDir` (exec allowed): ~1.2 GB resident with the 0.8B Q4 model, warm-up 6-8 s.
- Model first-run download, then a chat reply: web chat "do you have honey" -> model call `search_product(query=honey)`,
  answer in ~2.4 s (emulator on an M-series Mac; a phone will be slower).
- Resume: process killed mid download, next start sent `Range: bytes=125014528-` (= the .part size) and finished; sha ok.
- Engine update from a URL: test1 (APK) -> test2 (downloaded) running, **`System.load` from `filesDir` works on API 35**.
- Bad sha256: refused, nothing installed, still on test1.
- Rollback: a broken engine (not an ELF) -> `UnsatisfiedLinkError` -> back on test2 in ~6 s; a crash while starting
  (marker left behind, tested with the one-strike rule before it became two) -> back on the APK's engine; a loadable
  engine whose `start` returns an error (data folder made unusable) -> rolled back, then the APK's engine reported
  the same error as "could not start"; the failed version is not offered again. One llama-server process after all of it.
- `go test ./...` green; desktop `ownshop serve`: /health answers, SIGTERM exits 0 after stopping everything.

Not verified: wacli linking WhatsApp on Android (needs a real number), Telegram, 24 h stay-alive, battery, Android 10/14, a real phone.

## Sizes (this build)
| | |
|---|---|
| APK | 25.9 MB release (28.7-37.8 MB debug builds) |
| Installed native libs | 66 MB (engine 21 MB, llama-server 19 MB, wacli 26 MB) |
| Engine update download | 21 MB (`libownshop.so`, stripped; compresses to ~9 MB if the host gzips) |
| Model, first run | 533 MB (508 MiB) |
| First run total download | ~562 MB; on disk ~600 MB plus the shop's data |

## Findings
- `System.load` of a downloaded `.so` from the app's own `filesDir` is allowed at targetSdk 35 (the linker namespace
  permits `/data/user/0/<pkg>`). Only exec of downloaded files is forbidden, which this design avoids. The Termux-style
  targetSdk 28 fallback was not needed.
- Sticky restart after the service kills itself is delayed by the system (30 s, logged "Scheduling restart of crashed
  service ... in 30000ms"). The updater restarts it at once when the app is open; at boot the 30 s wait applies.
- The shop log file showed NUL bytes after the emulator was killed hard (no fsync); harmless, worth a look later.
- A failed start is blamed on the engine even when the cause is the phone (full disk, broken data folder): that
  version is then skipped until a newer one. Acceptable for now; a "try this version again" button is a follow-up.
- Downloads from the owner pages (example products.xlsx, orders.csv) do nothing yet: the WebView has no
  DownloadListener. Follow-up: fetch with the token cookie and save to Downloads.
- Model quality, not Android: "buy 2 jars of the manuka one" added 1. Same model as desktop.
- The Settings > Updates card (desktop updater) has no `android-arm64` entry, so it finds nothing on Android; the
  shell owns updates there. Hiding the card on Android is a small follow-up.

## WhatsApp linking on Android (fixed 2026-11-29)
"Link again" did nothing on the phone. Cause: wacli is a static Linux program and looks for TLS CA roots in Linux
folders, which Android lacks, so `wacli auth` failed in about a second with "x509: certificate signed by unknown
authority" before any QR code. The page then showed only "link did not finish; try again", and nothing was logged.
Fix: the engine sets `SSL_CERT_DIR=/apex/com.android.conscrypt/cacerts:/system/etc/security/cacerts` (inherited by
wacli and llama-server). On the emulator the QR code now appears in about 2 s.
- Every link attempt is logged in ownshop.log: the button pressed, the wacli command (no secrets), each wacli event,
  non-event stderr lines, the exit code and the reason shown to the owner. The real reason now stays on the page.
- Engine log lines are mirrored to logcat: `adb logcat -s OwnShop`.
- Settings > Diagnostics: the last 200 log lines (folder names replaced with <data>/<home>), Copy, Reload, and on
  Android "Share logs" (share sheet).
- Link with phone number: Settings > the WhatsApp number > type the number > "Link with phone number". It runs
  `wacli auth --phone`, and the 8-character code (for example 7JVL-69CF on the emulator) shows on the page with where
  to type it on the phone. A new link (either way) stops the one that is running.

Phone test: Settings > Connect WhatsApp (or Link again): a QR code within a few seconds; or type the phone's number
and "Link with phone number": a code; on the phone, WhatsApp > Linked devices > Link a device > Link with phone number
instead, type it; the status becomes "linked", then "connected". If anything fails, Settings > Diagnostics > Share logs.

## Before release (owner actions, nothing was uploaded)
1. Upload the model to `https://downloads.deemwar.com/ownshopai/models/qwen35-0.8b-q4km.gguf` (sha256
   `bd258782e35f7f458f8aced1adc053e6e92e89bc735ba3be89d38a06121dc517`, the default baked into the shell), or add an `android-arm64-model` entry.
2. Per release: upload `dist/android/libownshop-<version>.so` to `ownshopai/android/`, then `update.json` last.
3. A signing key of its own for `com.deemwar.ownshop` (release builds use the debug key until one is configured),
   then publish to fdroid.deemwar.com with a publish script like the existing apps'. Bump `versionCode` per APK.

## Test list for the owner's phone (Motorola Edge 60 Fusion, Android 15) and Android 10 / 14 devices
Install the APK (`adb install` or the F-Droid repo), then:
1. First open: notification permission asked; "Downloading the AI model" with MB progress; turn wifi off halfway,
   on again (or swipe the app away and open it): the download continues, not from zero.
2. After the download: the setup wizard shows; finish it with the example products; battery exemption dialog appears once (allow it).
3. Notification "Shop open" stays; Settings > Apps > OwnShop AI shows it running.
4. Web chat test (Users > add test customer, open `/webchat` in the app): "hi", "do you have honey", "add 2 raw honey",
   "slot 1", "yes". Note the reply times (target under 5 s on the Edge 60 Fusion).
5. WhatsApp: Settings > Chat channels > link a number by QR (scan from a second phone). Send a message from a third
   phone; the reply comes back. This is the first real test of wacli on Android.
6. Telegram: add a bot token; message the bot.
7. Screen off 1 h, then message on WhatsApp: reply arrives (Doze). Then 24 h: still replying; note battery % used.
8. Reboot the phone without opening the app: within a minute the notification is back and WhatsApp replies.
9. Update: publish a newer engine; open the app: "Update ready" -> Update now -> shop back within ~10 s on the new version
   (Settings shows it). Data (products, orders, WhatsApp link) unchanged.
10. Low memory: open the camera and a few big apps; check llama-server survives or the shop recovers (reply still comes).
11. Android 10 (API 29, minSdk): steps 1-5 and 9 (`System.load` from filesDir and exec from nativeLibraryDir on the oldest
    supported version). Android 14: steps 1-3, 7 and 8 (foreground service type `specialUse` rules started there).
12. OEM killers (Motorola is mild; Xiaomi/Samsung are not): if replies stop with the screen off, note the phone and setting.
13. Always on (Motorola: first set Settings > Battery > App battery usage > OwnShop AI > Unrestricted; the app's
    Settings > "Always on (Android)" card must then say On). After each of these, open `http://127.0.0.1:2007/health`
    in the phone's browser (or send a WhatsApp message) and check it answers within 1 minute:
    a. close the app and swipe it away from recents;
    b. `adb shell am kill com.deemwar.ownshop`;
    c. crash: `adb shell run-as com.deemwar.ownshop kill -11 $(adb shell pidof com.deemwar.ownshop:shop)`;
    d. reboot the phone, do not open the app;
    e. install a newer APK over it, do not open the app;
    f. an engine update: the page is gone for a few seconds at most.
    Also leave the screen off overnight with no chats, then send one: it must answer (watchdog and Doze).

## Go / no-go
**Go** for the one-APK design: every piece the plan depended on works on Android 15 (engine as a loaded library,
loopback+token owner pages in a WebView, helpers exec'd from the native library folder, model download, engine swap
with sha check and rollback). The open risks are on real hardware, not in the design: wacli on Android, staying alive
for 24 h with the screen off, and reply speed on a mid-range phone. Run the test list above before publishing.

## Updates screen and publishing (no adb)

- **Updates** is its own item in the app's menu (`/updates`; Settings > Updates links to it). It shows the app and engine versions, when the app last checked, the notes, **Update now** for a newer engine and **Download new app** when the APK itself is newer, plus the result of the last update (or its rollback). The page talks to the app through `window.OwnShopApp` (`updateInfo`, `checkUpdates`, `updateNow`, `downloadApp`). The app keeps what it found in `files/updates.json`.
- **When it checks:** when the app opens (it asks "Update ready"), when the owner presses Check, and every 6 hours from the watchdog alarm, which posts a notification when something new is found. Tapping the notification opens Updates.
- **Manifest:** `android-arm64-engine` holds {url, sha256, version, notes}. `android-app` holds {url, sha256, version, code, notes}, where `code` is the APK's versionCode. The build sets it to the minutes since 2026-01-01 UTC, so each build is newer (two builds in the same minute get the same code).
- **Publish:** `NOTES="..." sec run CLOUDFLARE_ALLPURPOSE_TOKEN,CLOUDFLARE_ACCOUNT_ID -- scripts/android-publish.sh <version-with-dash>`. It uploads the .so and the APK (also as `ownshop.apk`), backs up update.json under `previous/`, and sets both entries. Give every build a version later than the last one published (`VERSION=2026.11.29.1500+<sha> scripts/android-build.sh`), or phones will not see it as newer.
- **Tested on the emulator against downloads.deemwar.com:** the check found the published engine and app; Update now installed the engine in a few seconds; the page came back on Updates with "Updated to …". The update prompt on app open worked as well. **Not tested:** installing the downloaded APK through the browser, and the 6-hour notification.

## Screen edges and the shop link sign-in

- **Insets:** at targetSdk 35 the app draws under the status bar, the notch and the navigation bar. The main view takes the system bar, cutout and keyboard insets as padding and uses dark bar icons.
- **Sign in with Google (shop link):** on Android it did nothing, because `openBrowser` is a no-op there and Google refuses sign-in inside a WebView. Now the sign-in route redirects, and the WebView hands that external page to the system browser. The browser comes back to `127.0.0.1:2007/website/linked`, which needs no page cookie because the one-use state and the PKCE verifier guard it. A small page then reopens the app with `ownshopai://open?path=/settings…#website`. The Website channel is now on by default on Android (`android_website` = "off" turns it off): its listener is loopback-only and the link goes out through the relay. The link-service up check waits 6 s (it was 2 s, too short for a phone's first TLS connection) and caches a "down" result for only 5 s.
- **Link card in the app:** Share link (Android share sheet) and Download QR code (saved to Downloads).
- **Tested on the emulator:** pages clear the status bar; the button opens Chrome on links.ownshopai.store/login; the back link opens the app on Settings with the message; the return page handles a bad state. **Not tested:** a completed Google sign-in (needs a Google account on the device), Share and Download.

## Customer sign-up on the shop link, and phone-only pages

- **On the public link:** customers sign up with a name and a phone number or email (no password; the browser is the identity, as before). They then see **Products** (`/products`, with photos), **My orders** (`/orders`, only their own) and the **Chat** (`/chat`; `/` stays the chat for links already shared). A browser that has not signed up is sent to `/chat?next=…` and returns after signing up. The owner sees these customers under Users, marked web, not verified.
- **Inside the Android app:** no Open folder / Copy folder path, no orders.csv line, and no "edit the file on your computer" text. Products says to upload a new .xlsx.
- **Before this publish:** api_e2e.py passed 11/11 against a darwin build of this branch.
