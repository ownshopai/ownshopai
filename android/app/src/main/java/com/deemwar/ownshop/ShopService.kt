package com.deemwar.ownshop

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.Context
import android.content.Intent
import android.content.pm.ServiceInfo
import android.os.IBinder
import android.os.Process
import android.util.Log
import java.io.File

// The shop process (":shop"). It downloads the model on first run, loads the engine with System.load and
// starts it, and keeps a "Shop open" notification. A downloaded engine that fails to start (an error, or
// a crash while starting) is rolled back and the process restarts with the previous engine.
class ShopService : Service() {
    @Volatile private var started = false

    override fun onBind(intent: Intent?): IBinder? = null

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        startForeground(NOTE_ID, note("Starting your shop…"), ServiceInfo.FOREGROUND_SERVICE_TYPE_SPECIAL_USE)
        if (!started) {
            started = true
            Engine.wakeLock = getSystemService(android.os.PowerManager::class.java)
                .newWakeLock(android.os.PowerManager.PARTIAL_WAKE_LOCK, "ownshop:reply").apply { setReferenceCounted(false) }
            Watchdog.schedule(this)
            State.write(this, "phase" to "starting") // a state.json from a process that died is stale
            Thread({ run() }, "shop").start()
        }
        return START_STICKY
    }

    private fun run() {
        ensureModel()
        startEngine()
    }

    private fun ensureModel() {
        val model = Paths.model(this)
        if (model.isFile) return
        var url = Defaults.MODEL_URL
        var sha = Defaults.MODEL_SHA256
        try {
            Net.manifestEntry(Prefs.manifestUrl(this), Defaults.MODEL_KEY)?.let { url = it.url; sha = it.sha256 }
        } catch (e: Exception) {
            Log.w(TAG, "manifest: $e")
        }
        for (attempt in 1..3) {
            try {
                Net.download(url, sha, model) { done, total ->
                    val pct = if (total > 0) (done * 100 / total).toInt() else -1
                    State.write(this, "phase" to "model", "done" to done, "total" to total)
                    notify(note("Downloading the AI model… " + (if (pct >= 0) "$pct%" else "${done shr 20} MB")))
                }
                return
            } catch (e: Exception) {
                Log.w(TAG, "model download: $e")
                State.write(this, "phase" to "model", "error" to e.message)
                Thread.sleep(3000L * attempt)
            }
        }
        // the shop still opens; customers are handed to the owner until the model is there
    }

    private fun startEngine() {
        val choice = Engines.choose(this)
        val attempt = Paths.attempt(this)
        // attempt holds "<engine path> <n>": n starts of that engine ended before it answered. Starting waits for
        // the model (up to 90 s), so one kill in that time (reboot, low memory, force stop) is not proof of a bad
        // engine; two in a row are.
        val prev = if (attempt.isFile) attempt.readText().trim() else ""
        val n = if (prev.substringBeforeLast(' ') == choice.file.path) (prev.substringAfterLast(' ').toIntOrNull() ?: 0) else 0
        if (choice.downloaded && n >= 2) {
            attempt.delete()
            failed(choice, "the engine stopped while starting, twice")
            return
        }
        State.write(this, "phase" to "starting", "version" to choice.version)
        attempt.parentFile?.mkdirs()
        attempt.writeText(choice.file.path + " " + (n + 1))
        val res = try {
            System.load(choice.file.path)
            Engine.start(Paths.shop(this).path, applicationInfo.nativeLibraryDir, Paths.models(this).path)
        } catch (e: Throwable) {
            "error " + e
        }
        attempt.delete()
        if (res.startsWith("ok ")) {
            val url = res.removePrefix("ok ")
            State.write(this, "phase" to "running", "url" to url, "version" to choice.version, "downloaded" to choice.downloaded)
            notify(note("Shop open"))
            return
        }
        failed(choice, res.removePrefix("error "))
    }

    private fun failed(choice: Engines.Choice, why: String) {
        Log.e(TAG, "engine ${choice.version} did not start: $why")
        if (choice.downloaded) {
            val now = Engines.rollback(this)
            State.write(this, "phase" to "rolledback", "error" to why, "failed" to choice.version, "version" to now)
            notify(note("The update did not start; going back to $now"))
            // a loaded library cannot be unloaded: end this process; START_STICKY starts the service again
            Process.killProcess(Process.myPid())
            return
        }
        State.write(this, "phase" to "failed", "error" to why, "version" to choice.version)
        notify(note("Your shop could not start: $why"))
    }

    override fun onDestroy() {
        try {
            Engine.stop()
        } catch (_: Throwable) {
        }
        State.write(this, "phase" to "stopped")
        // the next start must be a fresh process (it may load a different engine)
        Process.killProcess(Process.myPid())
    }

    private fun notify(n: Notification) = getSystemService(NotificationManager::class.java).notify(NOTE_ID, n)

    private fun note(text: String): Notification {
        val nm = getSystemService(NotificationManager::class.java)
        nm.createNotificationChannel(NotificationChannel(CHANNEL, "Shop", NotificationManager.IMPORTANCE_LOW))
        val open = PendingIntent.getActivity(this, 0, Intent(this, MainActivity::class.java), PendingIntent.FLAG_IMMUTABLE)
        return Notification.Builder(this, CHANNEL)
            .setSmallIcon(R.drawable.ic_stat)
            .setContentTitle("OwnShop AI")
            .setContentText(text)
            .setContentIntent(open)
            .setOngoing(true)
            .build()
    }

    companion object {
        private const val TAG = "ownshop"
        private const val CHANNEL = "shop"
        private const val NOTE_ID = 1

        fun start(c: Context) = c.startForegroundService(Intent(c, ShopService::class.java))
        fun stop(c: Context) = c.stopService(Intent(c, ShopService::class.java))
    }
}

// Starts the shop after a reboot and after the APK is updated (both may start a foreground service from the background).
class BootReceiver : android.content.BroadcastReceiver() {
    override fun onReceive(c: Context, i: Intent) {
        when (i.action) {
            Intent.ACTION_BOOT_COMPLETED, Intent.ACTION_LOCKED_BOOT_COMPLETED, Intent.ACTION_MY_PACKAGE_REPLACED -> {
                Watchdog.schedule(c)
                Watchdog.startShop(c)
            }
        }
    }
}

// Prefs: the manifest URL (debug builds can point it at a test server; release builds always use the real one).
object Prefs {
    fun manifestUrl(c: Context): String {
        if (BuildConfig.DEBUG) {
            val f = File(c.filesDir, "manifest-url")
            if (f.isFile) return f.readText().trim()
        }
        return Defaults.MANIFEST_URL
    }
}
