package com.mt3hr.gkill_autolog.export

// 編集前に読む: .claude/skills/autolog-android/SKILL.md（この領域で必ず守る条件の定義元）

import android.content.Context
import android.util.Log
import com.mt3hr.gkill_autolog.Config
import com.mt3hr.gkill_autolog.SharedStorage
import com.mt3hr.gkill_autolog.store.EventStore
import com.mt3hr.gkill_autolog.sync.GkillSync
import com.mt3hr.gkill_autolog.sync.SyncSettings
import java.io.File
import java.util.concurrent.atomic.AtomicLong

/**
 * 溜まった生ログを JSONL として書き出す。
 *
 * 書き出し先は、アプリから gkill へ書き込む設定ならアプリ専用領域（[GkillSync.eventsDir]）、
 * そうでなければ共有ストレージ（Termux の autolog が読む）。**両方には書かない。**
 * 同じ記録を2つの autolog が取り込むと、書き込み履歴が別々なので gkill に2件できる。
 *
 * 以前は PC の受信サーバーへ HTTP で送っていたが、
 * 取り込みが端末内で完結するようになったので送信は要らなくなった。
 * 書き出した分だけを端末から消すのは送信していた頃と同じで、
 * 書き出せなければ端末に残って次回やり直される（要件 §17）。
 *
 * 書きかけを autolog に読まれないよう、いったん .jsonl.tmp へ書いてから
 * .jsonl へ rename する。autolog は .jsonl だけを読む。
 */
class JsonlExporter(context: Context) {

    private val appContext = context.applicationContext
    private val config = Config(context)
    private val store = EventStore(context.applicationContext)

    /**
     * 書き出しを試みる。書き出せた件数を返す。
     *
     * 常駐サービスと [ExportWorker] の両方から呼ばれるため、プロセス内で排他する。
     * take と delete の間に別のスレッドが同じ行を取ると、
     * 同じ内容の JSONL が二重に書き出される（実際に起きた）。
     * 取り込み側は event_id で除外するので実害は出ないが、無駄なので防ぐ。
     */
    fun export(): Int = synchronized(exportLock) {
        val privateDir = GkillSync.eventsDir(appContext)
        val usesApp = SyncSettings(appContext).enabled
        val eventsDir = if (usesApp) privateDir else SharedStorage.eventsDir
        val prepared = if (usesApp) {
            eventsDir.isDirectory || eventsDir.mkdirs()
        } else {
            SharedStorage.prepare(eventsDir)
        }
        if (!prepared) {
            Log.w(TAG, "書き出し先へ書けないため書き出さない。共有ストレージなら全ファイルアクセスの許可が要る")
            return 0
        }
        if (config.device.isBlank()) {
            // 端末名はファイル名と gkill の端末名になる。空のまま書き出すと後で直せない。
            Log.w(TAG, "端末名が決まっていないため書き出さない。アプリの設定で端末名を入れること")
            return 0
        }

        // 設定を切り替えたとき、前の書き出し先に残っている分を今の書き出し先へ移す。
        if (usesApp) {
            if (SharedStorage.canWrite()) moveLeftovers(SharedStorage.eventsDir, eventsDir)
        } else if (!GkillSync.isRunning) {
            // 取り込みの途中で移すと、同梱の autolog と Termux の autolog の両方が読む。
            moveLeftovers(privateDir, eventsDir)
        }

        var exported = 0
        while (true) {
            val stored = store.take(EventStore.EXPORT_BATCH_SIZE)
            if (stored.isEmpty()) break

            val lines = StringBuilder()
            for (item in stored) {
                // JSONObject.toString() は改行を出さないので1件1行になる。
                lines.append(item.event.toJson(config.device).toString()).append('\n')
            }

            if (!writeBatch(eventsDir, lines.toString())) {
                // 書けなかった分は残したまま次回に回す。
                break
            }
            store.delete(stored.map { it.rowId })
            exported += stored.size

            if (stored.size < EventStore.EXPORT_BATCH_SIZE) break
        }
        return exported
    }

    /** 書き出していない件数。 */
    fun pendingCount(): Int = store.pendingCount()

    /**
     * 前の書き出し先に残っている JSONL を今の書き出し先へ移す。
     *
     * アプリ専用領域と共有ストレージは別のマウントなので renameTo では移せない。中身を書いてから元を消す。
     * この端末の名前のファイルだけを移す（共有フォルダには、ほかの端末の生ログが置かれていることがある）。
     * 途中で止まって2か所に残っても、取り込み側が event_id で除外する。
     */
    private fun moveLeftovers(from: File, to: File) {
        val pattern = Regex(Regex.escape(config.device) + """-\d+-\d+\.jsonl""")
        for (file in from.listFiles().orEmpty()) {
            if (!pattern.matches(file.name)) continue
            val content = runCatching { file.readText() }.getOrNull() ?: continue
            if (content.isEmpty() || writeBatch(to, content)) file.delete()
        }
    }

    private fun writeBatch(eventsDir: File, content: String): Boolean {
        // 名前が既存ファイルと重なると rename が警告なしに上書きし、
        // 書き出し済み（＝端末からは削除済み）の生ログが失われる。
        // 時計の巻き戻りや同一ミリ秒でも重ならないよう、連番を足したうえで
        // 既存の名前を避ける。
        val stamp = System.currentTimeMillis()
        var temporary: File
        var destination: File
        do {
            val base = "${config.device}-$stamp-${sequence.incrementAndGet()}"
            temporary = File(eventsDir, "$base.jsonl.tmp")
            destination = File(eventsDir, "$base.jsonl")
        } while (destination.exists() || temporary.exists())

        return try {
            temporary.outputStream().use { out ->
                out.write(content.toByteArray(Charsets.UTF_8))
                // rename の前に確実に書き終える。
                out.fd.sync()
            }
            if (!temporary.renameTo(destination)) {
                Log.w(TAG, "書き出したファイルの名前を変えられなかった: ${temporary.name}")
                temporary.delete()
                return false
            }
            Log.i(TAG, "書き出した: ${destination.name}")
            true
        } catch (e: Exception) {
            Log.w(TAG, "書き出せなかった。次回やり直す: ${e.message}")
            temporary.delete()
            false
        }
    }

    companion object {
        private const val TAG = "AutologExporter"

        /**
         * 書き出しの排他。
         *
         * 呼び出し元ごとに JsonlExporter を作るので、インスタンスではなくここで持つ。
         */
        private val exportLock = Any()

        /** 同じミリ秒に複数バッチを書いても名前が重ならないための連番。 */
        private val sequence = AtomicLong(0)
    }
}
