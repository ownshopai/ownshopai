package com.deemwar.ownshop

import android.content.Context
import org.json.JSONObject
import java.io.File
import java.io.FileInputStream
import java.net.HttpURLConnection
import java.net.URL
import java.security.MessageDigest

// Where everything lives (all under the app's private filesDir):
//   shop/                      the shop's data (database, products.xlsx, orders.csv, wacli stores, log)
//   models/<model>.gguf        the model, downloaded on first run
//   engine/current/            a downloaded engine: libownshop.so + version
//   engine/previous/           the engine before the last update (rollback target)
//   engine/attempt             written before an engine starts, removed once it answered: if it is still there
//                              on the next start, that engine crashed while starting
//   state.json                 what the shop process is doing, read by the activity
object Paths {
    fun shop(c: Context) = File(c.filesDir, "shop")
    fun models(c: Context) = File(c.filesDir, "models")
    fun model(c: Context) = File(models(c), MODEL_FILE)
    fun engineDir(c: Context) = File(c.filesDir, "engine")
    fun current(c: Context) = File(engineDir(c), "current")
    fun previous(c: Context) = File(engineDir(c), "previous")
    fun attempt(c: Context) = File(engineDir(c), "attempt")
    fun state(c: Context) = File(c.filesDir, "state.json")

    const val MODEL_FILE = "qwen35-0.8b-q4km.gguf"
}

// Defaults when the update manifest has no android-arm64-model entry.
object Defaults {
    const val MANIFEST_URL = "https://downloads.deemwar.com/ownshopai/update.json"
    const val MODEL_URL = "https://downloads.deemwar.com/ownshopai/models/qwen35-0.8b-q4km.gguf"
    const val MODEL_SHA256 = "bd258782e35f7f458f8aced1adc053e6e92e89bc735ba3be89d38a06121dc517"
    const val MODEL_KEY = "android-arm64-model"
    const val ENGINE_KEY = "android-arm64-engine"
}

object State {
    fun write(c: Context, vararg kv: Pair<String, Any?>) {
        val o = JSONObject()
        for ((k, v) in kv) o.put(k, v ?: JSONObject.NULL)
        o.put("at", System.currentTimeMillis())
        val f = Paths.state(c)
        val tmp = File(f.path + ".tmp")
        tmp.writeText(o.toString())
        tmp.renameTo(f)
    }

    fun read(c: Context): JSONObject = try {
        JSONObject(Paths.state(c).readText())
    } catch (e: Exception) {
        JSONObject()
    }
}

// Versions look like 2026.11.29.0532+9e90408: the numbers before "+" compare; "dev" is oldest.
fun compareVersions(a: String, b: String): Int {
    fun parts(v: String) = v.substringBefore('+').split('.').map { it.toLongOrNull() ?: -1L }
    val x = parts(a)
    val y = parts(b)
    for (i in 0 until maxOf(x.size, y.size)) {
        val d = (x.getOrElse(i) { 0L }).compareTo(y.getOrElse(i) { 0L })
        if (d != 0) return d
    }
    return 0
}

fun sha256(f: File): String {
    val md = MessageDigest.getInstance("SHA-256")
    FileInputStream(f).use { inp ->
        val buf = ByteArray(1 shl 16)
        while (true) {
            val n = inp.read(buf)
            if (n < 0) break
            md.update(buf, 0, n)
        }
    }
    return md.digest().joinToString("") { "%02x".format(it) }
}

object Net {
    // Only https, or http to this phone itself (tests through adb reverse).
    fun checkUrl(u: String) {
        val url = URL(u)
        require(url.protocol == "https" || (url.protocol == "http" && url.host == "127.0.0.1")) { "not an https address: $u" }
    }

    fun getText(u: String, max: Int = 1 shl 20): String {
        checkUrl(u)
        val con = URL(u).openConnection() as HttpURLConnection
        con.connectTimeout = 15000
        con.readTimeout = 30000
        try {
            if (con.responseCode != 200) throw Exception("HTTP ${con.responseCode} from $u")
            val b = con.inputStream.use { it.readNBytes(max) }
            return String(b)
        } finally {
            con.disconnect()
        }
    }

    // download fetches u into dest, resuming dest.part when the server allows it, and only renames it to dest
    // when its sha256 matches. A wrong file is deleted and the error says so.
    fun download(u: String, sha: String, dest: File, progress: (Long, Long) -> Unit) {
        checkUrl(u)
        dest.parentFile?.mkdirs()
        val part = File(dest.path + ".part")
        var have = if (part.exists()) part.length() else 0L
        val con = URL(u).openConnection() as HttpURLConnection
        con.connectTimeout = 15000
        con.readTimeout = 60000
        if (have > 0) con.setRequestProperty("Range", "bytes=$have-")
        try {
            val code = con.responseCode
            val append = code == 206
            if (code != 200 && code != 206) throw Exception("HTTP $code from $u")
            if (!append) have = 0
            val total = have + con.contentLengthLong.coerceAtLeast(0)
            java.io.FileOutputStream(part, append).use { out ->
                con.inputStream.use { inp ->
                    val buf = ByteArray(1 shl 16)
                    var done = have
                    var last = 0L
                    while (true) {
                        val n = inp.read(buf)
                        if (n < 0) break
                        out.write(buf, 0, n)
                        done += n
                        if (done - last > (1 shl 20)) {
                            progress(done, total); last = done
                        }
                    }
                    progress(done, total)
                }
            }
        } finally {
            con.disconnect()
        }
        val got = sha256(part)
        if (!got.equals(sha, ignoreCase = true)) {
            part.delete()
            throw Exception("the downloaded file is damaged (sha256 $got, expected $sha); it was deleted")
        }
        dest.delete()
        if (!part.renameTo(dest)) throw Exception("could not move the download into place")
    }

    data class Entry(val url: String, val sha256: String, val version: String)

    // manifestEntry reads one file entry of the update manifest. Its version is the entry's own
    // "version" when it has one, else the manifest's.
    fun manifestEntry(manifestUrl: String, key: String): Entry? {
        val m = JSONObject(getText(manifestUrl))
        val f = m.optJSONObject("files")?.optJSONObject(key) ?: return null
        val sha = f.getString("sha256")
        require(sha.length == 64) { "bad sha256 for $key" }
        return Entry(f.getString("url"), sha, f.optString("version", m.optString("version")))
    }
}
