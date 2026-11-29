package com.deemwar.ownshop

import android.app.ActivityManager
import android.content.Context
import java.io.File

// Engine updates without reinstalling the APK: read the manifest's android-arm64-engine entry, download
// the .so, check its sha256, stop the shop process, swap (keeping the previous engine), start it again
// and wait. If the new engine does not start, ShopService rolls it back by itself.
object Updater {
    data class Result(val ok: Boolean, val message: String)

    fun available(c: Context): Net.Entry? {
        val e = Net.manifestEntry(Prefs.manifestUrl(c), Defaults.ENGINE_KEY) ?: return null
        val failed = java.io.File(Paths.engineDir(c), "bad/version").takeIf { it.isFile }?.readText()?.trim()
        if (e.version == failed) return null // this version already failed to start here; wait for a newer one
        return if (compareVersions(e.version, Engines.installedVersion(c)) > 0) e else null
    }

    fun update(c: Context, e: Net.Entry, progress: (String) -> Unit): Result {
        val wl = c.getSystemService(android.os.PowerManager::class.java).newWakeLock(android.os.PowerManager.PARTIAL_WAKE_LOCK, "ownshop:update")
        wl.acquire(10 * 60 * 1000L)
        try {
            val r = run(c, e, progress)
            Updates.put(c, "result" to r.message, "result_ok" to r.ok, "result_at" to System.currentTimeMillis())
            if (r.ok) Updates.put(c, "engine" to null)
            return r
        } finally {
            if (wl.isHeld) wl.release()
        }
    }

    private fun run(c: Context, e: Net.Entry, progress: (String) -> Unit): Result {
        val tmp = File(Paths.engineDir(c), "download/libownshop.so")
        try {
            Net.download(e.url, e.sha256, tmp) { done, total -> progress("Downloading update… ${done shr 20}/${total shr 20} MB") }
        } catch (x: Exception) {
            return Result(false, "Update not installed: ${x.message}")
        }
        progress("Installing update…")
        ShopService.stop(c)
        waitShopGone(c)
        Engines.install(c, tmp, e.version)
        State.write(c, "phase" to "starting", "version" to e.version)
        ShopService.start(c)
        // wait for the new engine, or for the rollback and the previous engine running again
        val deadline = System.currentTimeMillis() + 120_000
        var rolledBack: String? = null
        while (System.currentTimeMillis() < deadline) {
            Thread.sleep(500)
            val s = State.read(c)
            when (s.optString("phase")) {
                "running" -> return if (s.optString("version") == e.version && rolledBack == null) {
                    Result(true, "Updated to ${e.version}")
                } else {
                    Result(false, "The update ${e.version} did not start (${rolledBack ?: "?"}); back on ${s.optString("version")}")
                }
                "rolledback" -> if (rolledBack == null) {
                    rolledBack = s.optString("error")
                    // the shop process ended itself; start it again now instead of waiting for the system's restart
                    Thread.sleep(1000)
                    ShopService.start(c)
                }
                "failed" -> return Result(false, "Your shop could not start: ${s.optString("error")}")
            }
        }
        return Result(false, "The shop did not answer after the update")
    }

    private fun waitShopGone(c: Context) {
        val am = c.getSystemService(ActivityManager::class.java)
        val name = c.packageName + ":shop"
        repeat(40) {
            if (am.runningAppProcesses?.none { it.processName == name } != false) return
            Thread.sleep(250)
        }
    }
}
