package com.mt3hr.gkill_autolog

import android.os.Build
import android.os.Environment
import java.io.File

/**
 * 撮影・録音・GPX の保存先と、Termux の autolog との受け渡しに使う場所。
 *
 * アプリと Termux は別のアプリなので、互いのアプリ専用領域は見えない。
 * 共有ストレージだけが接点になる。アプリから gkill へ書き込む設定のときは、
 * 生ログだけはここを通さない（[com.mt3hr.gkill_autolog.sync.GkillSync.eventsDir]）。
 *
 * ここに SQLite は置かない。共有ストレージは FUSE で、
 * 複数プロセスから開くとファイルロックが期待どおりに働かない。
 * 生ログは追記専用の JSONL として渡し、autolog が自分の raw.db へ取り込む。
 */
object SharedStorage {

    /** /sdcard/gkill_autolog */
    val root: File
        get() = File(Environment.getExternalStorageDirectory(), "gkill_autolog")

    /** 生ログの JSONL を置く場所。Termux の autolog import が読んで消す。 */
    val eventsDir: File
        get() = File(root, "events")

    /** スクリーンショットの保存先。gkill 側の同期スクリプトが AutoScreenshot へ転送する。 */
    val screenshotsDir: File
        get() = File(root, "screenshots")

    /**
     * 録った音声の保存先。gkill 側の同期スクリプトが AutoAudio へ転送する。
     *
     * スクリーンショットと同じく、日付で分けずフラットに置く。
     * dvnf move はディレクトリを渡すと移動先に入れ子で作ってしまう。
     */
    val audioDir: File
        get() = File(root, "audio")

    /**
     * GPX の保存先。gkill 側の同期スクリプトが GPSLogs へ転送する。
     *
     * 日別に YYYYMMDD.gpx を置く。この名前でないと gkill が日付で見つけられない
     * (gps_log_repository_gpx_dir_impl.go の findGPXFileByDate)。
     */
    val gpsLogDir: File
        get() = File(root, "gpslog")

    /**
     * ロック解除時に撮った写真の保存先（背面）。
     * gkill 側の同期スクリプトが TPULR へ転送する。
     *
     * スクリーンショットと同じく、日付で分けずフラットに置く。
     */
    val tpulRearDir: File
        get() = resolveDir(KEY_TPUL_REAR_DIR, "tpulr")

    /** ロック解除時に撮った写真の保存先（前面）。同期スクリプトが TPULF へ転送する。 */
    val tpulFrontDir: File
        get() = resolveDir(KEY_TPUL_FRONT_DIR, "tpulf")

    /** autolog の設定ファイル。アプリは書かない（gkill のパスワードを含むため）。 */
    val configFile: File
        get() = File(root, "config.env")

    /**
     * 保存先を config.env から決める。書かれていなければデフォルトの名前を使う。
     *
     * 保存先を決め打ちにしないのは、後から移すときにアプリを組み直さずに
     * 済ませるため。`/` で始まる値はそのまま使い、そうでなければ
     * 共有ルート（[root]）からの相対として解く。
     *
     * **ここで読む値は「アプリから見たパス」。** 同じ config.env にある
     * `AUTOLOG_SCREENSHOT_DIR` などは Termux の autolog から見たパス
     * (`$HOME/storage/shared/...`) で、アプリからは開けない。だから流用しない。
     */
    private fun resolveDir(key: String, defaultName: String): File {
        val configured = readSharedConfig()[key]?.takeIf { it.isNotBlank() }
            ?: return File(root, defaultName)
        return if (configured.startsWith("/")) File(configured) else File(root, configured)
    }

    /**
     * config.env を `KEY=VALUE` の対として読む。読めなければ空を返す。
     *
     * 形式は autolog の `loadConfigFile` と揃える（`#` で始まる行と空行は飛ばし、
     * 先頭の BOM は取り除く）。未対応のキーは互いに無視するので、
     * ここで読むキーを足しても取り込み側には影響しない。
     *
     * 呼ぶたびにファイルを読む。数行の小さなファイルなのでキャッシュはしないが、
     * 繰り返しの中からは呼ばないこと。
     */
    fun readSharedConfig(): Map<String, String> {
        val file = configFile
        if (!file.canRead()) return emptyMap()
        return runCatching {
            file.readLines().mapNotNull { raw ->
                val line = raw.removePrefix("\uFEFF").trim()
                if (line.isEmpty() || line.startsWith("#")) return@mapNotNull null
                val index = line.indexOf('=')
                if (index <= 0) return@mapNotNull null
                line.substring(0, index).trim() to line.substring(index + 1).trim()
            }.toMap()
        }.getOrDefault(emptyMap())
    }

    /** 背面の写真の保存先を指す config.env のキー。 */
    const val KEY_TPUL_REAR_DIR = "AUTOLOG_TPUL_REAR_DIR"

    /** 前面の写真の保存先を指す config.env のキー。 */
    const val KEY_TPUL_FRONT_DIR = "AUTOLOG_TPUL_FRONT_DIR"

    /**
     * 共有ストレージへ書けるかどうか。
     *
     * targetSdk 30 以降、他アプリと共有するディレクトリへ自由に書くには
     * 全ファイルアクセス (MANAGE_EXTERNAL_STORAGE) の許可が要る。
     */
    fun canWrite(): Boolean =
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R) {
            Environment.isExternalStorageManager()
        } else {
            Environment.getExternalStorageState() == Environment.MEDIA_MOUNTED
        }

    /** 書き出し先を用意する。許可が無ければ false。 */
    fun prepare(dir: File): Boolean {
        if (!canWrite()) return false
        return dir.exists() || dir.mkdirs()
    }
}
