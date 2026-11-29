package com.deemwar.ownshop

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import org.json.JSONObject
import java.io.File

// What the Updates screen shows, kept in filesDir/updates.json: when the manifest was last read, the newer
// engine and the newer app (APK) it offers, the notes, and the result of the last update (or its rollback).
// Checked when the app opens and every 6 hours (from the watchdog alarm).
object Updates {
    const val APP_KEY = "android-app"
    private const val EVERY = 6 * 60 * 60 * 1000L

    private fun file(c: Context) = File(c.filesDir, "updates.json")

    @Synchronized
    fun read(c: Context): JSONObject = try { JSONObject(file(c).readText()) } catch (e: Exception) { JSONObject() }

    @Synchronized
    fun put(c: Context, vararg kv: Pair<String, Any?>) {
        val o = read(c)
        for ((k, v) in kv) if (v == null) o.remove(k) else o.put(k, v)
        val tmp = File(file(c).path + ".tmp")
        tmp.writeText(o.toString())
        tmp.renameTo(file(c))
    }

    fun appCode(c: Context): Long = c.packageManager.getPackageInfo(c.packageName, 0).longVersionCode
    fun appName(c: Context): String = c.packageManager.getPackageInfo(c.packageName, 0).versionName ?: "?"

    // check reads the manifest and records what is newer. It returns the engine entry to install, if any.
    fun check(c: Context): Net.Entry? {
        put(c, "checking" to true)
        try {
            val m = JSONObject(Net.getText(Prefs.manifestUrl(c)))
            val files = m.optJSONObject("files") ?: JSONObject()
            val e = Updater.available(c)
            val eng = files.optJSONObject(Defaults.ENGINE_KEY)
            val app = files.optJSONObject(APP_KEY)
            val appNewer = app != null && app.optLong("code") > appCode(c)
            put(c, "checked" to System.currentTimeMillis(), "error" to null, "checking" to null,
                "engine" to e?.let { JSONObject().put("version", it.version).put("notes", eng?.optString("notes").orEmpty().ifEmpty { m.optString("notes") }) },
                "app" to if (appNewer) JSONObject().put("version", app!!.optString("version")).put("url", app.optString("url")).put("notes", app.optString("notes")) else null)
            return e
        } catch (x: Exception) {
            put(c, "checked" to System.currentTimeMillis(), "error" to (x.message ?: x.toString()), "checking" to null)
            return null
        }
    }

    // backgroundCheck runs from the watchdog: at most every 6 hours, and tells the owner when something is new.
    fun backgroundCheck(c: Context) {
        if (System.currentTimeMillis() - read(c).optLong("checked") < EVERY) return
        val before = read(c)
        check(c)
        val now = read(c)
        val eng = now.optJSONObject("engine")?.optString("version")
        val app = now.optJSONObject("app")?.optString("version")
        val news = (eng != null && eng != before.optJSONObject("engine")?.optString("version")) ||
            (app != null && app != before.optJSONObject("app")?.optString("version"))
        if (news) notifyOwner(c, "An update is ready: " + (eng ?: app))
    }

    private fun notifyOwner(c: Context, text: String) {
        val nm = c.getSystemService(NotificationManager::class.java)
        nm.createNotificationChannel(NotificationChannel("updates", "Updates", NotificationManager.IMPORTANCE_DEFAULT))
        val open = PendingIntent.getActivity(c, 2, Intent(c, MainActivity::class.java).putExtra("open", "/updates"), PendingIntent.FLAG_IMMUTABLE)
        nm.notify(2, Notification.Builder(c, "updates").setSmallIcon(R.drawable.ic_stat).setContentTitle("OwnShop AI")
            .setContentText(text).setContentIntent(open).setAutoCancel(true).build())
    }

    // info is the JSON the Updates page reads through the app bridge.
    fun info(c: Context, busy: String?): String {
        val o = read(c)
        o.put("app_version", appName(c)).put("app_code", appCode(c)).put("engine_version", Engines.installedVersion(c))
        o.put("bundled_engine", BuildConfig.ENGINE_VERSION)
        if (busy != null) o.put("busy", busy)
        return o.toString()
    }
}
