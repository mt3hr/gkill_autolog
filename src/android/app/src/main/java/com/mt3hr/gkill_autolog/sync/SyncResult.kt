package com.mt3hr.gkill_autolog.sync

import org.json.JSONArray
import org.json.JSONObject

/** ファイルの送り先に選べる gkill の rep。 */
data class SyncRep(val type: String, val name: String, val useToWrite: Boolean) {
    companion object {
        const val TYPE_DIRECTORY = "directory"
        const val TYPE_GPS_LOG = "gpslog"

        fun listToJson(reps: List<SyncRep>): String = JSONArray().apply {
            reps.forEach {
                put(
                    JSONObject().put("type", it.type).put("name", it.name)
                        .put("use_to_write", it.useToWrite)
                )
            }
        }.toString()

        fun listFromJson(array: JSONArray?): List<SyncRep> =
            (0 until (array?.length() ?: 0)).mapNotNull { array!!.optJSONObject(it) }.map {
                SyncRep(it.optString("type"), it.optString("name"), it.optBoolean("use_to_write"))
            }
    }
}

/** ファイルの種類1つの結果。位置情報の [sent] は日数。 */
data class SyncUpload(
    val kind: String,
    val sent: Int,
    val failed: Int,
    val remaining: Int,
    val error: String,
)

/**
 * 同梱の `autolog sync` の結果。
 *
 * 標準出力の JSON 1行を読む（出す側は src/autolog/cmd/autolog/cmd_sync.go の syncResult）。
 * 失敗の種類は [errorKind] で見分ける。[error] は言語で変わる文言なので、表示だけに使う。
 */
data class SyncResult(
    val ok: Boolean,
    val written: Int = 0,
    val uploads: List<SyncUpload> = emptyList(),
    val reps: List<SyncRep> = emptyList(),
    val errorKind: String = "",
    val error: String = "",
    val certSha256: String = "",
) {
    /** 送れたファイルの数。 */
    val filesSent: Int get() = uploads.sumOf { it.sent }

    companion object {
        const val ERROR_CONFIG = "config"
        const val ERROR_CONNECT = "connect"
        const val ERROR_CERT = "cert"
        const val ERROR_OTHER = "other"

        fun failure(kind: String, message: String) =
            SyncResult(ok = false, errorKind = kind, error = message)

        /** 標準出力を読む。結果の行が無ければ null（途中で終了した）。 */
        fun parse(output: String): SyncResult? {
            val line = output.lineSequence().map { it.trim() }.lastOrNull { it.startsWith("{") }
                ?: return null
            val json = runCatching { JSONObject(line) }.getOrNull() ?: return null
            if (!json.has("ok")) return null

            val uploads = json.optJSONArray("uploads")
            return SyncResult(
                ok = json.optBoolean("ok"),
                written = json.optInt("written"),
                uploads = (0 until (uploads?.length() ?: 0))
                    .mapNotNull { uploads!!.optJSONObject(it) }
                    .map {
                        SyncUpload(
                            kind = it.optString("kind"),
                            sent = it.optInt("sent"),
                            failed = it.optInt("failed"),
                            remaining = it.optInt("remaining"),
                            error = it.optString("error"),
                        )
                    },
                reps = SyncRep.listFromJson(json.optJSONArray("reps")),
                errorKind = json.optString("error_kind"),
                error = json.optString("error"),
                certSha256 = json.optString("cert_sha256"),
            )
        }
    }
}
