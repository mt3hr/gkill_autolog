package com.mt3hr.gkill_autolog.collect

// 編集前に読む: .claude/skills/autolog-android/SKILL.md（この領域で必ず守る条件の定義元）

import android.content.ComponentName
import android.content.Context
import android.content.pm.PackageManager
import android.media.session.MediaController
import android.media.session.MediaSessionManager
import android.media.session.PlaybackState
import android.util.Log
import com.mt3hr.gkill_autolog.Config
import com.mt3hr.gkill_autolog.model.Event
import com.mt3hr.gkill_autolog.model.EventType
import com.mt3hr.gkill_autolog.store.EventStore
import org.json.JSONObject

/**
 * 動画・音楽の再生を MediaSession から記録する。
 *
 * 対象は YouTube と YouTube Music に限らず、MediaSession を持つアプリすべて。
 * 自アプリだけ除外する。
 *
 * 記録するのは実際に再生された秒数だけで、一時停止している間は数えない。
 * 区間そのものも一時停止をまたがない。止まったまま PAUSE_SPLIT_MS を超えたら
 * そこで区間を閉じ、再開してからを新しい区間として数え直す。
 * 停止中のセッションからは区間を始めない。
 *
 * **検索URLや推測したURLは作らない**（要件 §8.2）。
 * ただし YouTube 系はメタデータの中に動画IDそのものが入っていることがあるので、
 * [extractVideoId] で確認できたときだけ正規URLを組み立てる。
 * 確認できた動画IDから正規URLを作るのは推測ではない。
 * 他のアプリでは URL を作らない。アートURIがたまたま同じ形をしていても、
 * それが YouTube の動画IDである保証がないため。
 *
 * 動画IDを確認できなかった再生も生ログには残す。
 * タイトルとアーティストは MediaSession から観測できた事実なので、
 * normalize が TimeIs にする（要件 §8.2）。
 *
 * 30秒未満を除外する判定は normalize が行う。
 */
class MediaCollector(
    private val context: Context,
    private val store: EventStore,
) {
    private val sessionManager: MediaSessionManager? =
        context.getSystemService(Context.MEDIA_SESSION_SERVICE) as? MediaSessionManager

    private val listenerComponent =
        ComponentName(context, NotificationCollectorService::class.java)

    /** 計測中の再生。パッケージ名ごとに1つ。 */
    private val playing = mutableMapOf<String, PlayState>()

    /**
     * 計測途中の再生の途中経過。
     *
     * 計測はメモリ上で行い、確定 (finish) まで EventStore へ書かないため、
     * プロセスが突然終了すると (クラッシュ・強制終了・システムによる kill)
     * そこまでの再生時間が丸ごと消えていた。画面を消して聴く音楽は
     * 1本が長く、失う量も大きい。tick のたびにここへ保存しておき、
     * 次の起動時に「保存した時点で終わった再生」として確定させる。
     */
    private val checkpoint =
        context.getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE)

    init {
        recoverFromCheckpoint()
    }

    private data class PlayState(
        val title: String,
        val artist: String,
        val service: String,
        /** 表示上のアプリ名。 */
        val appLabel: String,
        /** 確認できた動画ID。確認できなければ空。 */
        var videoId: String,
        val startedAt: Long,
        var playedMillis: Long,
        var lastTickAt: Long,
        /** 最後に再生を観測した時刻。区間の終わりはこれになる。 */
        var lastPlayingAt: Long,
        var wasPlaying: Boolean,
    )

    /** サービスから定期的に呼ぶ。 */
    fun collect(now: Long = System.currentTimeMillis()) {
        val manager = sessionManager ?: return

        if (!Config(context).collectMediaPlay) {
            // 記録しない設定に変えた瞬間、計測中のものが確定されずに残る。
            // 観測はそこで終わったので、開いたまま捨てずに確定させる。
            if (playing.isNotEmpty()) flush(now)
            return
        }

        val controllers = try {
            manager.getActiveSessions(listenerComponent)
        } catch (_: SecurityException) {
            // 通知へのアクセスが未許可。許可されるまで何もしない。
            return
        }

        val seen = mutableSetOf<String>()
        for (controller in controllers) {
            if (controller.packageName == context.packageName) continue
            seen.add(controller.packageName)
            update(controller, serviceOf(controller.packageName), now)
        }

        // 消えたセッションは再生終了とみなして確定させる。
        for (packageName in playing.keys.toList()) {
            if (packageName !in seen) {
                finish(packageName, now)
            }
        }

        saveCheckpoint()
    }

    /** 計測中のものをすべて確定させる。サービス停止時に呼ぶ。 */
    fun flush(now: Long = System.currentTimeMillis()) {
        for (packageName in playing.keys.toList()) {
            finish(packageName, now)
        }
        saveCheckpoint()
    }

    /**
     * 前回のプロセスが計測途中で終了していたら、保存した時点で終わった再生として確定させる。
     *
     * event_id を (開始時刻, パッケージ名) から決めるので、確定の途中でまた終了して
     * 二度実行されても、(端末, event_id) の重複排除で1件にまとめられる。
     */
    private fun recoverFromCheckpoint() {
        val raw = checkpoint.getString(CHECKPOINT_KEY, null) ?: return
        try {
            val snapshot = JSONObject(raw)
            for (packageName in snapshot.keys()) {
                val item = snapshot.getJSONObject(packageName)
                val playedMillis = item.optLong("played_millis")
                val title = item.optString("title")
                val startedAt = item.optLong("started_at")
                // 更新前のバージョンが書いた途中経過には last_playing_at が無い。
                // last_tick_at を代わりに使わないと endedAt <= startedAt でエラーも出ずに捨てられ、
                // 計測途中だった再生が失われる。
                val endedAt = item.optLong("last_playing_at", item.optLong("last_tick_at"))
                if (playedMillis <= 0 || title.isBlank() || endedAt <= startedAt) continue

                val service = item.optString("service")
                val payload = JSONObject()
                    .put("service", service)
                    .put("title", title)
                    .put("artist", item.optString("artist"))
                    .put("app_label", item.optString("app_label"))
                    .put("played_seconds", playedMillis / 1000.0)
                val videoId = item.optString("video_id")
                if (videoId.isNotEmpty()) {
                    payload.put("video_id", videoId)
                    payload.put("url", watchUrl(service, videoId))
                }

                store.put(
                    Event.interval(
                        EventType.MEDIA_PLAY, startedAt, endedAt, payload,
                        eventId = "media_play:recovered:$startedAt:$packageName",
                    )
                )
            }
        } catch (e: Exception) {
            Log.w(TAG, "計測途中だった再生の保存データを読めなかった", e)
        }
        checkpoint.edit().remove(CHECKPOINT_KEY).apply()
    }

    /** 計測中の再生を途中経過として保存する。何も計測していなければ保存したものを消す。 */
    private fun saveCheckpoint() {
        val snapshot = JSONObject()
        for ((packageName, state) in playing) {
            if (state.playedMillis <= 0) continue
            snapshot.put(
                packageName,
                JSONObject()
                    .put("title", state.title)
                    .put("artist", state.artist)
                    .put("service", state.service)
                    .put("app_label", state.appLabel)
                    .put("video_id", state.videoId)
                    .put("started_at", state.startedAt)
                    .put("played_millis", state.playedMillis)
                    .put("last_playing_at", state.lastPlayingAt)
            )
        }
        if (snapshot.length() == 0) {
            if (checkpoint.contains(CHECKPOINT_KEY)) {
                checkpoint.edit().remove(CHECKPOINT_KEY).apply()
            }
            return
        }
        checkpoint.edit().putString(CHECKPOINT_KEY, snapshot.toString()).apply()
    }

    private fun update(controller: MediaController, service: String, now: Long) {
        val metadata = controller.metadata
        val title = metadata?.getString(android.media.MediaMetadata.METADATA_KEY_TITLE).orEmpty()
        val artist = metadata?.getString(android.media.MediaMetadata.METADATA_KEY_ARTIST).orEmpty()
        val isPlaying = controller.playbackState?.state == PlaybackState.STATE_PLAYING

        val current = playing[controller.packageName]

        // 曲が変わったら前の再生を確定させる。
        if (current != null && current.title != title) {
            finish(controller.packageName, now)
        }

        // 停止中のセッションからは区間を始めない。MediaSession は一時停止しても
        // 数時間そのまま残るので、そこを起点にすると再生していない時間が
        // 丸ごと区間に入る。
        val existing = playing[controller.packageName]
        if (existing == null && !isPlaying) return
        val state = existing ?: PlayState(
            title = title,
            artist = artist,
            service = service,
            appLabel = appLabel(controller.packageName),
            videoId = "",
            startedAt = now,
            playedMillis = 0,
            lastTickAt = now,
            lastPlayingAt = now,
            wasPlaying = true,
        ).also { playing[controller.packageName] = it }

        // 動画IDは再生開始直後のメタデータにはまだ入っていないことがある。
        // 一度確認できたらそのまま持ち、以降は上書きしない。
        // YouTube 系以外では取り出さない。別のサービスのアートURIが同じ形をしていても
        // それが YouTube の動画IDだとは限らず、存在しないURLを作ってしまう。
        if (state.videoId.isEmpty() && isYouTubeService(state.service)) {
            state.videoId = extractVideoId(metadata).orEmpty()
        }

        // 再生中だった区間だけを積み上げる。一時停止中は数えない。
        if (state.wasPlaying) {
            state.playedMillis += now - state.lastTickAt
            state.lastPlayingAt = now
        }
        state.lastTickAt = now
        state.wasPlaying = isPlaying

        // 止まったまま結合の許容間隔を超えたら、そこで区間を閉じる。
        // 再開したぶんは新しい区間として数え直す。
        if (!isPlaying && now - state.lastPlayingAt > PAUSE_SPLIT_MS) {
            finish(controller.packageName, now)
        }
    }

    private fun finish(packageName: String, now: Long) {
        val state = playing.remove(packageName) ?: return
        if (state.wasPlaying) {
            state.playedMillis += now - state.lastTickAt
            state.lastPlayingAt = now
        }
        if (state.playedMillis <= 0 || state.title.isBlank()) return

        val payload = JSONObject()
            .put("service", state.service)
            .put("title", state.title)
            .put("artist", state.artist)
            .put("app_label", state.appLabel)
            .put("played_seconds", state.playedMillis / 1000.0)

        // 動画IDを確認できたときだけ URL を載せる。
        // 載っていれば normalize が TimeIs に加えて URLog も作る。
        if (state.videoId.isNotEmpty()) {
            payload.put("video_id", state.videoId)
            payload.put("url", watchUrl(state.service, state.videoId))
        }

        // 区間の終わりは最後に再生を観測した時刻。ここで now を使うと、
        // 一時停止していた時間がそのまま TimeIs の長さになる。
        store.put(Event.interval(EventType.MEDIA_PLAY, state.startedAt, state.lastPlayingAt, payload))
    }

    /** 再生元の種別。YouTube 系以外はすべて app。 */
    private fun serviceOf(packageName: String): String = when (packageName) {
        PACKAGE_YOUTUBE -> SERVICE_YOUTUBE
        PACKAGE_YOUTUBE_MUSIC -> SERVICE_YOUTUBE_MUSIC
        else -> SERVICE_APP
    }

    private fun isYouTubeService(service: String): Boolean =
        service == SERVICE_YOUTUBE || service == SERVICE_YOUTUBE_MUSIC

    /** 表示上のアプリ名。取得できなければパッケージ名をそのまま使う。 */
    private fun appLabel(packageName: String): String = try {
        val packageManager = context.packageManager
        val info = packageManager.getApplicationInfo(packageName, 0)
        packageManager.getApplicationLabel(info).toString()
    } catch (_: PackageManager.NameNotFoundException) {
        packageName
    }

    /** 確認できた動画IDから、そのサービスでの正規URLを組み立てる。 */
    private fun watchUrl(service: String, videoId: String): String {
        val host = if (service == SERVICE_YOUTUBE_MUSIC) "music.youtube.com" else "www.youtube.com"
        return "https://$host/watch?v=$videoId"
    }

    companion object {
        private const val TAG = "AutologMedia"

        /**
         * 再生が止まったまま区間を続ける上限。
         *
         * これを超えて止まっていたらそこで区間を閉じ、再開後を別の区間にする。
         * **normalize の WindowMergeWindow（1分）と同値にすること。**
         * 短くすると、切った区間を normalize が結合し直して一時停止が区間へ戻り、
         * 分割そのものが無意味になる。これより短い中断（バッファリング・広告・
         * 短い一時停止）はどのみち結合されるので、切らずに1本のままでよい。
         * Chrome 拡張の content_media.js も同じ値を持っている。
         */
        private const val PAUSE_SPLIT_MS = 60_000L

        // 定数名は各所の PREFS_NAME と揃える。ファイル名は保存済みデータとの互換のため変えない。
        private const val PREFS_NAME = "media_checkpoint"
        private const val CHECKPOINT_KEY = "playing"

        private const val PACKAGE_YOUTUBE = "com.google.android.youtube"
        private const val PACKAGE_YOUTUBE_MUSIC = "com.google.android.apps.youtube.music"

        private const val SERVICE_YOUTUBE = "youtube"
        private const val SERVICE_YOUTUBE_MUSIC = "youtube_music"
        private const val SERVICE_APP = "app"

        /**
         * サムネイルURIに埋まっている動画ID。
         *
         * `https://i.ytimg.com/vi/<動画ID>/hqdefault.jpg` と
         * `https://i.ytimg.com/vi_webp/<動画ID>/hqdefault.webp` の両方を受ける。
         * 動画IDは11文字の URL-safe base64。
         */
        private val THUMBNAIL_VIDEO_ID = Regex("/vi(?:_[a-z]+)?/([A-Za-z0-9_-]{11})/")

        /**
         * メタデータから動画IDを取り出す。確認できなければ null。
         *
         * MediaSession は URL を持たないが、サムネイルURIのパスには動画IDが入っている。
         * `i.ytimg.com/vi/<動画ID>/` の `<動画ID>` は動画IDそのものなので、
         * ここから正規URLを組み立てるのは推測ではない。
         *
         * **`METADATA_KEY_MEDIA_ID` は使わない。** 書式検査を通る11文字であっても
         * 動画IDとは限らず、プレイリスト内の項目IDなど別のものが入りうる。
         * 取り違えると存在しない動画の URL を作り、gkill がそれを取得しに行って
         * エラーページのタイトルを保存してしまう。
         * 誤った URL を残すくらいなら、URL 無しの TimeIs にしたほうがよい。
         *
         * YouTube Music のアルバムアートは googleusercontent.com のことが多く、
         * その場合は動画IDを含まないので取り出せない。それも TimeIs になる。
         */
        fun extractVideoId(metadata: android.media.MediaMetadata?): String? {
            if (metadata == null) return null

            val artUris = listOf(
                android.media.MediaMetadata.METADATA_KEY_DISPLAY_ICON_URI,
                android.media.MediaMetadata.METADATA_KEY_ART_URI,
                android.media.MediaMetadata.METADATA_KEY_ALBUM_ART_URI,
            )
            for (key in artUris) {
                val uri = metadata.getString(key) ?: continue
                val matched = THUMBNAIL_VIDEO_ID.find(uri) ?: continue
                return matched.groupValues[1]
            }
            return null
        }
    }
}
