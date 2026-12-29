package com.mt3hr.gkill_autolog.sync

// 編集前に読む: .claude/skills/autolog-android/SKILL.md（この領域で必ず守る条件の定義元）

import android.content.Context
import com.mt3hr.gkill_autolog.R
import com.mt3hr.gkill_autolog.SharedStorage
import org.json.JSONArray
import java.io.File
import java.security.MessageDigest

/**
 * gkill へ送るファイルの種類。
 *
 * [key] は `autolog sync --uploads` の kind と、保存先の設定のキーに使う。**変えないこと。**
 */
enum class SyncKind(val key: String, val labelRes: Int, val repType: String) {
    SCREENSHOT("screenshot", R.string.label_rep_screenshot, SyncRep.TYPE_DIRECTORY),
    AUDIO("audio", R.string.label_rep_audio, SyncRep.TYPE_DIRECTORY),
    PHOTO_REAR("photo_rear", R.string.label_rep_photo_rear, SyncRep.TYPE_DIRECTORY),
    PHOTO_FRONT("photo_front", R.string.label_rep_photo_front, SyncRep.TYPE_DIRECTORY),
    GPS("gps", R.string.label_rep_gps, SyncRep.TYPE_GPS_LOG);

    /** 送るファイルがあるディレクトリ。 */
    fun dir(): File = when (this) {
        SCREENSHOT -> SharedStorage.screenshotsDir
        AUDIO -> SharedStorage.audioDir
        PHOTO_REAR -> SharedStorage.tpulRearDir
        PHOTO_FRONT -> SharedStorage.tpulFrontDir
        GPS -> SharedStorage.gpsLogDir
    }
}

/**
 * gkill への書き込みの設定。
 *
 * 収集の設定（[com.mt3hr.gkill_autolog.Config]）とは別のファイルに持つ。
 * パスワードは SHA-256 にしてから [SecretCipher] で暗号化して保存し、平文では残さない。
 */
class SyncSettings(context: Context) {

    private val preferences =
        context.applicationContext.getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE)
    private val cipher = SecretCipher()

    /**
     * アプリから gkill へ書き込むか。**デフォルトはオフ。**
     *
     * オンにすると生ログの書き出し先が共有フォルダからアプリ専用領域へ変わる
     * （[com.mt3hr.gkill_autolog.export.JsonlExporter]）。デフォルトをオンにすると、
     * Termux の autolog で取り込んでいる端末で、更新したときから取り込みが止まる。
     */
    var enabled: Boolean
        get() = preferences.getBoolean(KEY_ENABLED, false)
        set(value) = preferences.edit().putBoolean(KEY_ENABLED, value).apply()

    /** 書き込む間隔（分）。 */
    var intervalMinutes: Int
        get() = preferences.getInt(KEY_INTERVAL, DEFAULT_INTERVAL_MINUTES)
        set(value) = preferences.edit().putInt(KEY_INTERVAL, clampInterval(value)).apply()

    var serverUrl: String
        get() = preferences.getString(KEY_SERVER_URL, null) ?: DEFAULT_SERVER_URL
        set(value) = preferences.edit().putString(KEY_SERVER_URL, value).apply()

    var userId: String
        get() = preferences.getString(KEY_USER_ID, null).orEmpty()
        set(value) = preferences.edit().putString(KEY_USER_ID, value).apply()

    /** 保存してあるパスワードの SHA-256。無いか、復号できなければ空。 */
    val passwordSha256: String
        get() = preferences.getString(KEY_PASSWORD, null)?.let { cipher.decrypt(it) }.orEmpty()

    /** パスワードの SHA-256 を保存する。暗号化できなければ保存せずに false を返す。 */
    fun savePasswordSha256(value: String): Boolean {
        val encrypted = cipher.encrypt(value) ?: return false
        preferences.edit().putString(KEY_PASSWORD, encrypted).apply()
        return true
    }

    /** 自己署名の証明書を、利用者が確認したものに限って許可するか。 */
    var allowSelfSigned: Boolean
        get() = preferences.getBoolean(KEY_ALLOW_SELF_SIGNED, false)
        set(value) = preferences.edit().putBoolean(KEY_ALLOW_SELF_SIGNED, value).apply()

    /** 今のサーバーについて、利用者が確認した証明書のフィンガープリント。秘密ではないので暗号化しない。 */
    var pinnedCertSha256: String
        get() = preferences.getString(pinKey(), null).orEmpty()
        set(value) = preferences.edit().putString(pinKey(), value).apply()

    private fun pinKey(): String = KEY_PINNED_CERT_PREFIX + GkillServerUrl.hostKeyOf(serverUrl)

    /** 種類ごとの送り先の rep。空なら送らない。 */
    fun repOf(kind: SyncKind): String = preferences.getString(KEY_REP_PREFIX + kind.key, null).orEmpty()

    fun setRepOf(kind: SyncKind, rep: String) =
        preferences.edit().putString(KEY_REP_PREFIX + kind.key, rep).apply()

    /** 最後の接続テストで取った、送り先に選べる rep の一覧。 */
    var availableReps: List<SyncRep>
        get() = preferences.getString(KEY_AVAILABLE_REPS, null)
            ?.let { runCatching { SyncRep.listFromJson(JSONArray(it)) }.getOrNull() }
            .orEmpty()
        set(value) = preferences.edit().putString(KEY_AVAILABLE_REPS, SyncRep.listToJson(value)).apply()

    /** 接続に要る項目がそろっているか。 */
    fun hasConnection(): Boolean =
        GkillServerUrl.isAllowed(serverUrl) && userId.isNotEmpty() && passwordSha256.isNotEmpty()

    /** 最後に書き込みを始めた時刻。次の書き込みの時期を決めるのに使う。プロセスが終わっても残す。 */
    var lastAttemptAt: Long
        get() = preferences.getLong(KEY_LAST_ATTEMPT_AT, 0L)
        set(value) = preferences.edit().putLong(KEY_LAST_ATTEMPT_AT, value).apply()

    /** 最後の書き込みの結果。まだ1度も書き込んでいなければ null。 */
    val lastOutcome: Outcome?
        get() {
            val at = preferences.getLong(KEY_LAST_FINISHED_AT, 0L)
            if (at == 0L) return null
            return Outcome(
                at = at,
                ok = preferences.getBoolean(KEY_LAST_OK, false),
                written = preferences.getInt(KEY_LAST_WRITTEN, 0),
                files = preferences.getInt(KEY_LAST_FILES, 0),
                message = preferences.getString(KEY_LAST_MESSAGE, null).orEmpty(),
                errorKind = preferences.getString(KEY_LAST_ERROR_KIND, null).orEmpty(),
            )
        }

    fun saveOutcome(outcome: Outcome) = preferences.edit()
        .putLong(KEY_LAST_FINISHED_AT, outcome.at)
        .putBoolean(KEY_LAST_OK, outcome.ok)
        .putInt(KEY_LAST_WRITTEN, outcome.written)
        .putInt(KEY_LAST_FILES, outcome.files)
        .putString(KEY_LAST_MESSAGE, outcome.message)
        .putString(KEY_LAST_ERROR_KIND, outcome.errorKind)
        .apply()

    /** 画面に出す、書き込み1回の結果。 */
    data class Outcome(
        val at: Long,
        val ok: Boolean,
        val written: Int,
        val files: Int,
        val message: String,
        val errorKind: String,
    )

    companion object {
        private const val PREFS_NAME = "gkill_autolog_sync"
        private const val KEY_ENABLED = "enabled"
        private const val KEY_INTERVAL = "interval_minutes"
        private const val KEY_SERVER_URL = "server_url"
        private const val KEY_USER_ID = "user_id"
        private const val KEY_PASSWORD = "password_sha256_encrypted"
        private const val KEY_ALLOW_SELF_SIGNED = "allow_self_signed_cert"
        private const val KEY_PINNED_CERT_PREFIX = "pinned_cert_sha256:"
        private const val KEY_REP_PREFIX = "rep:"
        private const val KEY_AVAILABLE_REPS = "available_reps"
        private const val KEY_LAST_ATTEMPT_AT = "last_attempt_at"
        private const val KEY_LAST_FINISHED_AT = "last_finished_at"
        private const val KEY_LAST_OK = "last_ok"
        private const val KEY_LAST_WRITTEN = "last_written"
        private const val KEY_LAST_FILES = "last_files"
        private const val KEY_LAST_MESSAGE = "last_message"
        private const val KEY_LAST_ERROR_KIND = "last_error_kind"

        const val DEFAULT_SERVER_URL = "http://localhost:9999"

        /**
         * 書き込む間隔のデフォルト値と上下限（分）。
         *
         * 1回ごとにログインする。gkill はログインを IP ごとに15分で10回までしか受け付けず、
         * 同じ IP のほかの端末やブラウザと分け合うので、下限を短くしすぎない。
         */
        const val DEFAULT_INTERVAL_MINUTES = 60
        const val MIN_INTERVAL_MINUTES = 5
        const val MAX_INTERVAL_MINUTES = 1440

        fun clampInterval(minutes: Int): Int =
            minutes.coerceIn(MIN_INTERVAL_MINUTES, MAX_INTERVAL_MINUTES)

        /** つながらなかったときに、間隔を待たずにやり直すまでの時間（分）。 */
        const val RETRY_MINUTES = 15

        /**
         * 書き込む時期が来ているか。
         *
         * 時計が巻き戻って前回の時刻が未来になったときは、来ているものとして扱う
         * （そうしないと、その時刻に追いつくまで書き込まれない）。
         * つながらなかっただけのとき（外出中など）は、間隔が長くても [RETRY_MINUTES] でやり直す。
         */
        fun isDue(now: Long, lastAttemptAt: Long, intervalMinutes: Int, lastErrorKind: String): Boolean {
            if (now < lastAttemptAt) return true
            val minutes = if (lastErrorKind == SyncResult.ERROR_CONNECT) {
                minOf(intervalMinutes, RETRY_MINUTES)
            } else {
                intervalMinutes
            }
            return now - lastAttemptAt >= minutes * 60_000L
        }

        /** gkill が受け取る形（SHA-256 の16進）にする。 */
        fun sha256(input: String): String =
            MessageDigest.getInstance("SHA-256").digest(input.toByteArray(Charsets.UTF_8))
                .joinToString("") { "%02x".format(it) }
    }
}
