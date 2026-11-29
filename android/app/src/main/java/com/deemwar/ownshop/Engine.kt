package com.deemwar.ownshop

import android.os.PowerManager

// The Go engine's JNI functions (engine_android.go / engine_android.c in the repo root). The library is
// loaded by ShopService with System.load from the chosen file before any of these are called.
object Engine {
    // returns "ok <owner page url>" or "error <message>"
    @JvmStatic external fun start(dataDir: String, helperDir: String, modelsDir: String): String
    @JvmStatic external fun stop()
    @JvmStatic external fun version(): String

    // set by ShopService: held only while the engine is making a reply
    @Volatile var wakeLock: PowerManager.WakeLock? = null

    // called by the engine (any thread) when a customer message starts (true) and when all have ended (false)
    @JvmStatic fun onBusy(on: Boolean) {
        val w = wakeLock ?: return
        synchronized(w) {
            if (on && !w.isHeld) w.acquire(10 * 60 * 1000L) // a cap, in case the end is never reported
            if (!on && w.isHeld) w.release()
        }
    }
}
