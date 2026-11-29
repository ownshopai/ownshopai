package com.deemwar.ownshop

import android.content.Context
import java.io.File

// Which engine to load, and the file moves of an update and a rollback. The engine inside the APK
// (nativeLibraryDir/libownshop.so) is always there as the last fallback.
object Engines {
    data class Choice(val file: File, val version: String, val downloaded: Boolean)

    fun bundled(c: Context) = Choice(File(c.applicationInfo.nativeLibraryDir, "libownshop.so"), BuildConfig.ENGINE_VERSION, false)

    private fun at(dir: File): Choice? {
        val so = File(dir, "libownshop.so")
        val v = File(dir, "version")
        if (!so.isFile || !v.isFile) return null
        return Choice(so, v.readText().trim(), true)
    }

    // choose is the downloaded engine when it is newer than the one in the APK, else the APK's.
    fun choose(c: Context): Choice {
        val b = bundled(c)
        val d = at(Paths.current(c)) ?: return b
        return if (compareVersions(d.version, b.version) > 0) d else b
    }

    fun installedVersion(c: Context) = choose(c).version

    // install makes a verified download the current engine and keeps the old one as previous. The shop
    // process must not be running.
    fun install(c: Context, so: File, version: String) {
        val cur = Paths.current(c)
        val prev = Paths.previous(c)
        prev.deleteRecursively()
        if (cur.exists() && !cur.renameTo(prev)) throw Exception("could not keep the previous engine")
        cur.mkdirs()
        if (!so.renameTo(File(cur, "libownshop.so"))) throw Exception("could not move the new engine into place")
        File(cur, "version").writeText(version)
    }

    // rollback drops the current downloaded engine (it did not start) and goes back to the previous one,
    // or to the APK's engine when there is none. It returns the version now chosen.
    fun rollback(c: Context): String {
        val cur = Paths.current(c)
        val prev = Paths.previous(c)
        val bad = File(Paths.engineDir(c), "bad")
        bad.deleteRecursively()
        cur.renameTo(bad)
        if (prev.exists()) prev.renameTo(cur)
        return installedVersion(c)
    }
}
