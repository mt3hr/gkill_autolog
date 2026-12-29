package com.mt3hr.gkill_autolog.sync

// 編集前に読む: .claude/skills/autolog-android/SKILL.md（この領域で必ず守る条件の定義元）

import android.content.Context
import android.os.PowerManager
import android.util.Log
import com.mt3hr.gkill_autolog.Config
import com.mt3hr.gkill_autolog.R
import com.mt3hr.gkill_autolog.SharedStorage
import com.mt3hr.gkill_autolog.export.GpxWriter
import com.mt3hr.gkill_autolog.export.JsonlExporter
import com.mt3hr.gkill_autolog.store.GpsPointStore
import org.json.JSONArray
import org.json.JSONObject
import java.io.File
import java.net.InetAddress
import java.net.UnknownHostException
import java.util.TimeZone
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean

/**
 * 記録を gkill へ書き込む。プロセスで1つ。
 *
 * 整理・重複の除外・書き込み履歴は、APK に同梱した Go の autolog（`autolog sync`）が行う。
 * PC や Termux と同じプログラムなので、決まりを Kotlin に書き直さずに済む。
 * ここは渡すものを用意して実行し、結果を読むだけ。
 *
 * **常駐サービスの ioExecutor には載せない。** 大きな音声を送ると何分もかかり、
 * 撮影・書き出し・GPX が全部止まる。専用のスレッドで行い、同時には1つだけ動かす。
 *
 * **秘密は環境変数で渡す。** 引数はほかから見えることがあり、ログにも残りやすい。
 */
object GkillSync {

    private const val TAG = "AutologSync"

    /** APK に同梱した autolog。src/tools/build_apk.mjs が入れる。 */
    private const val BINARY_NAME = "libautolog.so"

    private const val MINUTE_MS = 60_000L

    /** 新しいファイルを送り始めてよい時間と、それでも終わらないときに打ち切る時間（分）。 */
    private class Limits(val softMinutes: Long, val hardMinutes: Long)

    private val SERVICE_LIMITS = Limits(softMinutes = 20, hardMinutes = 40)

    /** WorkManager は10分で処理を止めるので、その前に自分で終える。 */
    private val WORKER_LIMITS = Limits(softMinutes = 4, hardMinutes = 9)

    private val CHECK_LIMITS = Limits(softMinutes = 1, hardMinutes = 2)

    private val executor = Executors.newSingleThreadExecutor { task ->
        Thread(task, "AutologSync").apply { isDaemon = true }
    }

    private val running = AtomicBoolean(false)

    /** 書き込んでいる最中か。 */
    val isRunning: Boolean get() = running.get()

    /**
     * この端末で使えるか。同梱しているのは 64bit ARM 用だけ。
     *
     * 実行できるのは nativeLibraryDir の中だけ。targetSdk 29 以降、アプリのデータ領域に
     * 置いたファイルは実行できない（W^X）。
     */
    fun isSupported(context: Context): Boolean = binary(context).canExecute()

    private fun binary(context: Context) = File(context.applicationInfo.nativeLibraryDir, BINARY_NAME)

    /** AUTOLOG_HOME。raw.db と ledger.db を置く。共有ストレージには SQLite を置けない（ロックが働かない）。 */
    private fun homeDir(context: Context) = File(context.filesDir, "autolog/home")

    /** AUTOLOG_SHARED_DIR。アプリ専用領域なので、Termux の autolog と取り合いにならない。 */
    private fun handoverDir(context: Context) = File(context.filesDir, "autolog/shared")

    /** 書き込みがオンの間、生ログの JSONL を渡す場所。 */
    fun eventsDir(context: Context) = File(handoverDir(context), "events")

    /** 時期が来ていれば書き込みを始める。待たずに戻る。常駐サービスのループから呼ぶ。 */
    fun syncIfDue(context: Context, now: Long) {
        val app = context.applicationContext
        if (!acquireIfDue(app, now)) return
        executor.execute { runAcquired(app, SERVICE_LIMITS) }
    }

    /** 時期が来ていれば書き込み、終わるまで待つ。WorkManager から呼ぶ。 */
    fun syncIfDueAndWait(context: Context) {
        val app = context.applicationContext
        if (!acquireIfDue(app, System.currentTimeMillis())) return
        runAcquired(app, WORKER_LIMITS)
    }

    /** 今すぐ書き込む。既に動いていれば始めずに false を返す。[onDone] は別のスレッドで呼ばれる。 */
    fun syncNow(context: Context, onDone: (SyncSettings.Outcome) -> Unit): Boolean {
        val app = context.applicationContext
        if (!running.compareAndSet(false, true)) return false
        executor.execute { onDone(runAcquired(app, SERVICE_LIMITS)) }
        return true
    }

    /**
     * ログインできるかを確かめ、送り先に選べる rep を取る。**何も書き込まない。**
     * 数秒かかるので、呼び出し側が自分のスレッドで呼ぶ。
     */
    fun check(context: Context): SyncResult {
        val app = context.applicationContext
        return execute(app, SyncSettings(app), listOf("sync", "check"), CHECK_LIMITS)
    }

    private fun acquireIfDue(context: Context, now: Long): Boolean {
        val settings = SyncSettings(context)
        if (!settings.enabled || !isSupported(context)) return false
        val lastErrorKind = settings.lastOutcome?.errorKind.orEmpty()
        if (!SyncSettings.isDue(now, settings.lastAttemptAt, settings.intervalMinutes, lastErrorKind)) {
            return false
        }
        return running.compareAndSet(false, true)
    }

    /** [running] を取ったあとの本体。どう終わっても結果を保存して [running] を戻す。 */
    private fun runAcquired(context: Context, limits: Limits): SyncSettings.Outcome {
        val settings = SyncSettings(context)
        try {
            settings.lastAttemptAt = System.currentTimeMillis()
            val result = try {
                withWakeLock(context, limits) { sync(context, settings, limits) }
            } catch (e: Exception) {
                Log.e(TAG, "書き込みの途中でエラーが起きた", e)
                SyncResult.failure(SyncResult.ERROR_OTHER, e.message ?: e.javaClass.simpleName)
            }
            Log.i(
                TAG,
                "書き込みを終えた: ok=${result.ok} written=${result.written} " +
                    "files=${result.filesSent} error_kind=${result.errorKind}",
            )
            val outcome = SyncSettings.Outcome(
                at = System.currentTimeMillis(),
                ok = result.ok,
                written = result.written,
                files = result.filesSent,
                message = describeFailure(context, result),
                errorKind = result.errorKind,
            )
            settings.saveOutcome(outcome)
            return outcome
        } finally {
            running.set(false)
        }
    }

    private fun sync(context: Context, settings: SyncSettings, limits: Limits): SyncResult {
        if (!isSupported(context)) {
            return SyncResult.failure(
                SyncResult.ERROR_CONFIG, context.getString(R.string.gkill_unsupported_device),
            )
        }

        // 書き出してから渡す。順序を逆にすると、直近の記録が次回に回る。
        // どちらも失敗したら端末に残って次回やり直されるので、残りの処理は続ける。
        runCatching { JsonlExporter(context).export() }
            .onFailure { Log.w(TAG, "生ログを書き出せなかった: ${it.message}") }
        if (settings.repOf(SyncKind.GPS).isNotEmpty()) {
            runCatching { GpsPointStore(context).use { GpxWriter(it).writeAll() } }
                .onFailure { Log.w(TAG, "GPX を書けなかった: ${it.message}") }
        }
        copyDenyLists(homeDir(context))

        val uploads = JSONArray()
        for (kind in SyncKind.entries) {
            val rep = settings.repOf(kind)
            if (rep.isEmpty()) continue
            uploads.put(
                JSONObject().put("kind", kind.key).put("dir", kind.dir().path).put("rep", rep)
            )
        }
        val args = listOf(
            "sync", "--time-limit", "${limits.softMinutes}m", "--uploads", uploads.toString(),
        )
        return execute(context, settings, args, limits)
    }

    /** 同梱の autolog を実行して結果を読む。 */
    private fun execute(
        context: Context,
        settings: SyncSettings,
        args: List<String>,
        limits: Limits,
    ): SyncResult {
        val device = Config(context).device
        if (device.isBlank()) {
            return SyncResult.failure(SyncResult.ERROR_CONFIG, context.getString(R.string.sync_fail_no_device))
        }
        val password = settings.passwordSha256
        if (settings.userId.isEmpty() || password.isEmpty()) {
            return SyncResult.failure(SyncResult.ERROR_CONFIG, context.getString(R.string.sync_need_connection))
        }

        // Go のプログラムは Android で名前解決ができない（/etc/resolv.conf が無い）ので、ここで行う。
        val host = GkillServerUrl.hostOf(settings.serverUrl)
        val addresses = try {
            InetAddress.getAllByName(host).mapNotNull { it.hostAddress }
        } catch (_: UnknownHostException) {
            return SyncResult.failure(
                SyncResult.ERROR_CONNECT, context.getString(R.string.sync_fail_resolve, host),
            )
        }

        val home = homeDir(context).apply { mkdirs() }
        val handover = handoverDir(context).apply { mkdirs() }
        val builder = ProcessBuilder(listOf(binary(context).path) + args)
            .directory(home)
            // 経過の記録は毎回書き直す。混ぜて読むと、結果の JSON を取り出せないことがある。
            .redirectError(File(home, "sync.log"))
        builder.environment().apply {
            put("AUTOLOG_HOME", home.path)
            put("AUTOLOG_SHARED_DIR", handover.path)
            put("AUTOLOG_DEVICE", device)
            put("AUTOLOG_LANGUAGE", context.getString(R.string.language_code))
            // 端末利用の TimeIs のタイトル。Termux で使っていたときと同じ設定を引き継ぐ。
            SharedStorage.readSharedConfig()[KEY_USAGE_TITLE]?.let { put(KEY_USAGE_TITLE, it) }
            put("GKILL_AUTH", "password")
            put("GKILL_BASE_URL", settings.serverUrl)
            put("GKILL_USER", settings.userId)
            put("GKILL_PASSWORD_SHA256", password)
            put("GKILL_RESOLVED_ADDRS", addresses.joinToString(","))
            if (settings.allowSelfSigned) put("GKILL_CERT_SHA256", settings.pinnedCertSha256)
            // Go は Android でタイムゾーンを決められず UTC になる。
            put("TZ", TimeZone.getDefault().id)
            put("HOME", home.path)
            put("TMPDIR", context.cacheDir.path)
        }

        val process = builder.start()
        process.outputStream.close()
        var output = ""
        val reader = Thread({
            output = runCatching { process.inputStream.bufferedReader().readText() }.getOrDefault("")
        }, "AutologSyncOutput").apply { start() }

        if (!process.waitFor(limits.hardMinutes, TimeUnit.MINUTES)) {
            // 途中で止めても、書き込み履歴と送信の確認があるので次回に続きから入る。
            process.destroyForcibly()
            return SyncResult.failure(SyncResult.ERROR_OTHER, context.getString(R.string.sync_fail_timeout))
        }
        reader.join(READER_WAIT_MS)
        return SyncResult.parse(output) ?: SyncResult.failure(
            SyncResult.ERROR_OTHER, context.getString(R.string.sync_fail_crashed, process.exitValue()),
        )
    }

    /**
     * 利用者が共有フォルダに置いた除外リストを、autolog が読む場所へコピーする。
     *
     * autolog は AUTOLOG_HOME の除外リストを読むが、アプリ専用領域は利用者が編集できない。
     * 共有フォルダから消したときはこちらも消す（autolog がデフォルトの内容で作り直す）。
     */
    private fun copyDenyLists(home: File) {
        if (!SharedStorage.canWrite()) return
        home.mkdirs()
        for (name in DENY_LIST_NAMES) {
            val source = File(SharedStorage.root, name)
            val destination = File(home, name)
            runCatching {
                if (source.isFile) source.copyTo(destination, overwrite = true) else destination.delete()
            }.onFailure { Log.w(TAG, "除外リストをコピーできなかった: $name: ${it.message}") }
        }
    }

    /** 失敗の理由。一部だけ失敗したときは、どの種類がなぜ失敗したかを並べる。 */
    private fun describeFailure(context: Context, result: SyncResult): String {
        if (result.ok) return ""
        val details = result.uploads.filter { it.error.isNotEmpty() }.map { upload ->
            val label = SyncKind.entries.firstOrNull { it.key == upload.kind }
                ?.let { context.getString(it.labelRes) } ?: upload.kind
            "$label: ${upload.error}"
        }
        return (listOf(result.error) + details).filter { it.isNotEmpty() }.joinToString("\n")
    }

    /** 送っている間に端末が眠ると通信が途切れるので、終わるまで起こしておく。 */
    private fun <T> withWakeLock(context: Context, limits: Limits, block: () -> T): T {
        val manager = context.getSystemService(Context.POWER_SERVICE) as PowerManager
        val lock = manager.newWakeLock(PowerManager.PARTIAL_WAKE_LOCK, "gkill_autolog:sync")
        lock.acquire((limits.hardMinutes + 1) * MINUTE_MS)
        try {
            return block()
        } finally {
            if (lock.isHeld) lock.release()
        }
    }

    /** 終わったプロセスの出力を読み切るのを待つ時間。 */
    private const val READER_WAIT_MS = 5_000L

    private const val KEY_USAGE_TITLE = "AUTOLOG_USAGE_TITLE"

    /** autolog の除外リスト。名前は src/autolog/cmd/autolog/helpers.go と同じ。 */
    private val DENY_LIST_NAMES = listOf("url_denylist.txt", "notification_denylist.txt")
}
