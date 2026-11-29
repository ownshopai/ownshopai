package com.deemwar.ownshop

import android.app.AlarmManager
import android.app.PendingIntent
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.os.SystemClock
import android.util.Log
import java.net.HttpURLConnection
import java.net.URL

// Every ~15 minutes (inexact, so it costs nothing extra): is the owner page answering? If not, start the shop.
// A crash of the shop process is restarted by the system at once (START_STICKY); this catches the rest (the
// system gave up restarting, the process was killed while the phone slept, the engine hangs).
object Watchdog {
    fun schedule(c: Context) {
        val am = c.getSystemService(AlarmManager::class.java)
        am.setInexactRepeating(AlarmManager.ELAPSED_REALTIME_WAKEUP, SystemClock.elapsedRealtime() + AlarmManager.INTERVAL_FIFTEEN_MINUTES,
            AlarmManager.INTERVAL_FIFTEEN_MINUTES, pending(c))
    }

    private fun pending(c: Context) = PendingIntent.getBroadcast(c, 0, Intent(c, WatchdogReceiver::class.java), PendingIntent.FLAG_IMMUTABLE)

    fun healthy(c: Context): Boolean {
        val url = State.read(c).optString("url")
        val port = Regex(":(\\d+)/").find(url)?.groupValues?.get(1) ?: return false
        return try {
            val con = URL("http://127.0.0.1:$port/health").openConnection() as HttpURLConnection
            con.connectTimeout = 3000
            con.readTimeout = 3000
            val ok = con.responseCode == 200 && con.inputStream.use { String(it.readNBytes(16)) } == "ownshop"
            con.disconnect()
            ok
        } catch (e: Exception) {
            false
        }
    }

    // startShop starts the service; from the background this is allowed when the app is exempt from battery
    // optimisation ("Unrestricted"), after boot and after an APK update.
    fun startShop(c: Context) {
        try {
            ShopService.start(c)
        } catch (e: Exception) {
            Log.w("ownshop", "watchdog could not start the shop: $e")
        }
    }
}

class WatchdogReceiver : BroadcastReceiver() {
    override fun onReceive(c: Context, i: Intent) {
        val done = goAsync()
        Thread {
            try {
                val st = State.read(c).optString("phase")
                if (st != "model" && st != "starting" && !Watchdog.healthy(c)) {
                    Log.w("ownshop", "watchdog: the shop did not answer ($st); starting it")
                    Watchdog.startShop(c)
                }
                try { Updates.backgroundCheck(c) } catch (e: Exception) { Log.w("ownshop", "update check: $e") }
            } finally {
                done.finish()
            }
        }.start()
    }
}
