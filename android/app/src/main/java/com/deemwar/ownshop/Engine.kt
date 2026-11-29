package com.deemwar.ownshop

// The Go engine's JNI functions (engine_android.go / engine_android.c in the repo root). The library is
// loaded by ShopService with System.load from the chosen file before any of these are called.
object Engine {
    // returns "ok <owner page url>" or "error <message>"
    @JvmStatic external fun start(dataDir: String, helperDir: String, modelsDir: String): String
    @JvmStatic external fun stop()
    @JvmStatic external fun version(): String
}
