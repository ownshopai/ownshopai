package com.deemwar.ownshop

import android.Manifest
import android.app.Activity
import android.app.AlertDialog
import android.content.Intent
import android.content.pm.PackageManager
import android.net.Uri
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.os.PowerManager
import android.provider.Settings
import android.view.Gravity
import android.webkit.ValueCallback
import android.webkit.WebChromeClient
import android.webkit.WebResourceRequest
import android.webkit.WebView
import android.webkit.WebViewClient
import android.widget.FrameLayout
import android.widget.TextView
import android.widget.Toast
import java.io.File

// One screen: a status line until the shop answers, then the owner pages in a WebView. The pages come
// from the engine on 127.0.0.1 with a per-run token, so forms, uploads and redirects work as in a browser.
class MainActivity : Activity() {
    private lateinit var status: TextView
    private lateinit var web: WebView
    private var loadedUrl: String? = null
    private val ui = Handler(Looper.getMainLooper())
    private var fileCb: ValueCallback<Array<Uri>>? = null
    @Volatile private var updating = false
    @Volatile private var busyMsg: String? = null
    private var openPath: String? = null // a page to open instead of the start page (a notification, after an update)

    override fun onCreate(b: Bundle?) {
        super.onCreate(b)
        val root = FrameLayout(this)
        web = WebView(this)
        web.settings.javaScriptEnabled = true
        web.settings.domStorageEnabled = true
        web.settings.allowFileAccess = false
        // the Settings page's "Always on" card (only our own pages on 127.0.0.1 load in this WebView)
        web.addJavascriptInterface(AppBridge(), "OwnShopApp")
        web.webViewClient = object : WebViewClient() {
            override fun shouldOverrideUrlLoading(v: WebView, r: WebResourceRequest): Boolean {
                if (r.url.host == "127.0.0.1") return false
                startActivity(Intent(Intent.ACTION_VIEW, r.url)) // other sites open in the browser
                return true
            }
            override fun onPageFinished(v: WebView, url: String) {
                if (openPath != null && Uri.parse(url).path == openPath) openPath = null
            }
        }
        web.webChromeClient = object : WebChromeClient() {
            override fun onShowFileChooser(v: WebView, cb: ValueCallback<Array<Uri>>, p: FileChooserParams): Boolean {
                fileCb?.onReceiveValue(null)
                fileCb = cb
                return try {
                    startActivityForResult(p.createIntent(), PICK); true
                } catch (e: Exception) {
                    fileCb = null; false
                }
            }
        }
        web.visibility = android.view.View.GONE
        status = TextView(this)
        status.gravity = Gravity.CENTER
        status.textSize = 18f
        status.setPadding(48, 48, 48, 48)
        status.text = "Starting your shop…"
        root.addView(web)
        root.addView(status)
        root.setBackgroundColor(android.graphics.Color.WHITE)
        // targetSdk 35 draws under the status bar, the notch and the navigation bar: keep the pages inside them
        root.setOnApplyWindowInsetsListener { v, insets ->
            val b = insets.getInsets(android.view.WindowInsets.Type.systemBars() or android.view.WindowInsets.Type.displayCutout() or android.view.WindowInsets.Type.ime())
            v.setPadding(b.left, b.top, b.right, b.bottom)
            android.view.WindowInsets.CONSUMED
        }
        setContentView(root)
        window.insetsController?.setSystemBarsAppearance(
            android.view.WindowInsetsController.APPEARANCE_LIGHT_STATUS_BARS or android.view.WindowInsetsController.APPEARANCE_LIGHT_NAVIGATION_BARS,
            android.view.WindowInsetsController.APPEARANCE_LIGHT_STATUS_BARS or android.view.WindowInsetsController.APPEARANCE_LIGHT_NAVIGATION_BARS)
        if (checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED) {
            requestPermissions(arrayOf(Manifest.permission.POST_NOTIFICATIONS), 1)
        }
        handleIntent(intent) // first: a test manifest must be in place before the shop reads it
        ShopService.start(this)
        poll()
    }

    override fun onNewIntent(i: Intent) {
        super.onNewIntent(i)
        handleIntent(i)
    }

    // Debug builds take test hooks: --es manifest <url> (where updates are read), --ez update true (check
    // and install now, without asking).
    private fun handleIntent(i: Intent?) {
        i?.getStringExtra("open")?.takeIf { it.startsWith("/") }?.let { openPath = it; loadedUrl = null }
        if (i?.data?.scheme == "ownshopai") i.data?.getQueryParameter("path")?.takeIf { it.startsWith("/") && !it.startsWith("//") }?.let { openPath = it; loadedUrl = null }
        if (BuildConfig.DEBUG) {
            i?.getStringExtra("manifest")?.let { File(filesDir, "manifest-url").writeText(it) }
            if (i?.getBooleanExtra("update", false) == true) {
                checkUpdate(ask = false); return
            }
        }
        checkUpdate(ask = true)
    }

    private fun poll() {
        val s = State.read(this)
        when (s.optString("phase")) {
            "running" -> if (!updating) { // during an update the status line shows its progress
                val url = s.optString("url")
                if (url != loadedUrl) {
                    loadedUrl = url
                    val p = openPath // cleared once that page has loaded (a stale url from before a restart can fail first)
                    web.loadUrl(if (p != null) withPath(url, p) else url)
                    web.visibility = android.view.View.VISIBLE
                    status.visibility = android.view.View.GONE
                    askBattery()
                }
            }
            "model" -> {
                val done = s.optLong("done")
                val total = s.optLong("total")
                status.text = if (s.has("error")) "Could not download the AI model: ${s.optString("error")}\nTrying again…"
                else "Downloading the AI model (once)…\n${done shr 20} of ${total shr 20} MB"
                showStatus()
            }
            "failed" -> { status.text = "Your shop could not start:\n${s.optString("error")}"; showStatus() }
            "rolledback" -> { status.text = "The update did not start; going back…"; showStatus() }
            else -> if (loadedUrl == null) status.text = "Starting your shop…"
        }
        ui.postDelayed({ poll() }, 700)
    }

    // withPath puts a page (with its own ?query and #part) on the start url http://127.0.0.1:port/?t=token
    private fun withPath(url: String, p: String): String {
        val tok = url.substringAfter("?t=")
        val frag = p.substringAfter('#', "")
        val pq = p.substringBefore('#')
        val sep = if ('?' in pq) "&" else "?"
        return url.substringBefore("/?t=") + pq + sep + "t=" + tok + (if (frag.isNotEmpty()) "#$frag" else "")
    }

    private fun showStatus() {
        loadedUrl = null
        web.visibility = android.view.View.GONE
        status.visibility = android.view.View.VISIBLE
    }

    private fun checkUpdate(ask: Boolean) {
        if (updating) return
        Thread {
            val e = try { Updates.check(this) } catch (x: Exception) { null } ?: return@Thread
            ui.post {
                if (!ask) install(e)
                else AlertDialog.Builder(this)
                    .setTitle("Update ready")
                    .setMessage("OwnShop AI ${e.version} is ready. Your shop pauses for a few seconds while it updates.")
                    .setPositiveButton("Update now") { _, _ -> install(e) }
                    .setNegativeButton("Later", null)
                    .show()
            }
        }.start()
    }

    private fun install(e: Net.Entry) {
        if (updating) return
        updating = true
        openPath = "/updates" // the page reloads on the new engine: land on the result
        Thread {
            val r = Updater.update(this, e) { msg -> busyMsg = msg; ui.post { status.text = msg; showStatus() } }
            busyMsg = null
            updating = false
            ui.post { Toast.makeText(this, r.message, Toast.LENGTH_LONG).show() }
        }.start()
    }

    private fun askBattery() {
        val asked = File(filesDir, "asked-battery")
        if (unrestricted() || asked.exists()) return
        asked.writeText("1")
        requestUnrestricted()
    }

    private fun unrestricted() = getSystemService(PowerManager::class.java).isIgnoringBatteryOptimizations(packageName)

    private fun requestUnrestricted() {
        try {
            startActivity(Intent(Settings.ACTION_REQUEST_IGNORE_BATTERY_OPTIMIZATIONS, Uri.parse("package:$packageName")))
        } catch (_: Exception) {
        }
    }

    // The app info page holds "App battery usage" (Unrestricted) on Motorola, Pixel and most phones.
    private fun openBatteryPage() {
        try {
            startActivity(Intent(Settings.ACTION_APPLICATION_DETAILS_SETTINGS, Uri.parse("package:$packageName")))
        } catch (_: Exception) {
            startActivity(Intent(Settings.ACTION_IGNORE_BATTERY_OPTIMIZATION_SETTINGS))
        }
    }

    inner class AppBridge {
        @android.webkit.JavascriptInterface fun unrestricted(): Boolean = this@MainActivity.unrestricted()
        @android.webkit.JavascriptInterface fun askUnrestricted() { ui.post { requestUnrestricted() } }
        @android.webkit.JavascriptInterface fun openBatterySettings() { ui.post { openBatteryPage() } }
        // the Updates page (/updates)
        @android.webkit.JavascriptInterface fun updateInfo(): String = Updates.info(this@MainActivity, busyMsg ?: if (updating) "Updating…" else null)
        @android.webkit.JavascriptInterface fun checkUpdates() {
            if (updating) return
            busyMsg = "Checking for updates…"
            Thread { try { Updates.check(this@MainActivity) } finally { busyMsg = null } }.start()
        }
        @android.webkit.JavascriptInterface fun updateNow() {
            Thread {
                val e = try { Updater.available(this@MainActivity) } catch (x: Exception) { Updates.put(this@MainActivity, "error" to x.message); null }
                if (e != null) ui.post { install(e) }
            }.start()
        }
        @android.webkit.JavascriptInterface fun downloadApp() {
            val u = Updates.read(this@MainActivity).optJSONObject("app")?.optString("url")?.takeIf { it.startsWith("https://") }
                ?: "https://downloads.deemwar.com/ownshopai/android/ownshop.apk"
            ui.post { startActivity(Intent(Intent.ACTION_VIEW, Uri.parse(u))) }
        }
        // the shop link's QR code (base64 PNG) saved to Downloads
        @android.webkit.JavascriptInterface fun saveImage(name: String, b64: String): Boolean = try {
            val v = android.content.ContentValues().apply {
                put(android.provider.MediaStore.Downloads.DISPLAY_NAME, name.replace(Regex("[^A-Za-z0-9._-]"), "_"))
                put(android.provider.MediaStore.Downloads.MIME_TYPE, "image/png")
            }
            val uri = contentResolver.insert(android.provider.MediaStore.Downloads.EXTERNAL_CONTENT_URI, v)!!
            contentResolver.openOutputStream(uri)!!.use { it.write(android.util.Base64.decode(b64, android.util.Base64.DEFAULT)) }
            ui.post { Toast.makeText(this@MainActivity, "Saved to Downloads", Toast.LENGTH_SHORT).show() }
            true
        } catch (e: Exception) { false }
        @android.webkit.JavascriptInterface fun shareText(subject: String, text: String) {
            ui.post {
                val send = Intent(Intent.ACTION_SEND).setType("text/plain")
                    .putExtra(Intent.EXTRA_SUBJECT, subject).putExtra(Intent.EXTRA_TEXT, text)
                startActivity(Intent.createChooser(send, "Share logs"))
            }
        }
    }

    @Deprecated("framework callback")
    override fun onActivityResult(req: Int, res: Int, data: Intent?) {
        super.onActivityResult(req, res, data)
        if (req == PICK) {
            fileCb?.onReceiveValue(WebChromeClient.FileChooserParams.parseResult(res, data))
            fileCb = null
        }
    }

    @Deprecated("framework callback")
    override fun onBackPressed() {
        if (web.visibility == android.view.View.VISIBLE && web.canGoBack()) web.goBack() else super.onBackPressed()
    }

    companion object { private const val PICK = 7 }
}
