package com.mt3hr.gkill_autolog

// 編集前に読む: .claude/skills/autolog-android/SKILL.md（この領域で必ず守る条件の定義元）

import android.content.Intent
import android.os.Bundle
import android.view.View
import android.widget.Button
import android.widget.TextView
import android.widget.Toast
import com.mt3hr.gkill_autolog.collect.AudioCollector
import com.mt3hr.gkill_autolog.collect.CameraCapture
import com.mt3hr.gkill_autolog.export.JsonlExporter
import com.mt3hr.gkill_autolog.store.GpsPointStore
import com.mt3hr.gkill_autolog.sync.GkillSync
import com.mt3hr.gkill_autolog.sync.SyncSettings
import java.io.File
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale

/**
 * ホーム。
 *
 * よく使う操作（録音・収集の開始と停止・今すぐ書き込む）と、いま動いているかだけを出す。
 * 細かい設定は [RecordSettingsActivity] と [GkillSettingsActivity]、許可は [PermissionsActivity] にある。
 */
class MainActivity : AutologActivity() {

    private val recordButton by lazy { findViewById<Button>(R.id.record_toggle) }
    private val collectionButton by lazy { findViewById<Button>(R.id.collection_toggle) }
    private val importButton by lazy { findViewById<Button>(R.id.import_now) }
    private val importStatus by lazy { findViewById<TextView>(R.id.import_status) }
    private val detailsButton by lazy { findViewById<Button>(R.id.details_toggle) }
    private val detailsView by lazy { findViewById<TextView>(R.id.details) }

    /** 書き出している最中か。終わるまで、状態の表示で上書きしない。 */
    private var exporting = false

    /**
     * 手動録音の状態が変わったときに表示を直す。
     *
     * Tasker・通知・区切りの失敗など、この画面の外からも変わるので、
     * 押したときに直すだけでは足りない。
     */
    private val recordingListener: () -> Unit = {
        updateRecordButton()
        updateStatus()
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        setContentView(R.layout.activity_main)
        applyWindowInsets(findViewById(R.id.root_scroll))

        recordButton.setOnClickListener { toggleRecording() }
        collectionButton.setOnClickListener {
            if (AutologService.isRunning(this)) AutologService.stop(this) else AutologService.start(this)
            updateStatus()
            updateStatusSoon()
        }
        importButton.setOnClickListener {
            if (SyncSettings(this).enabled) syncNow() else exportNow()
        }
        detailsButton.setOnClickListener {
            showDetails(detailsView.visibility != View.VISIBLE)
        }

        open(R.id.open_record_settings, RecordSettingsActivity::class.java)
        open(R.id.open_gkill_settings, GkillSettingsActivity::class.java)
        open(R.id.open_permissions, PermissionsActivity::class.java)
        open(R.id.fix_permissions, PermissionsActivity::class.java)
    }

    private fun open(buttonId: Int, activity: Class<*>) {
        findViewById<Button>(buttonId).setOnClickListener { startActivity(Intent(this, activity)) }
    }

    override fun onStart() {
        super.onStart()
        ManualRecording.addListener(recordingListener)
        updateRecordButton()
    }

    override fun onStop() {
        ManualRecording.removeListener(recordingListener)
        super.onStop()
    }

    override fun onResume() {
        super.onResume()
        updateStatus()
        updateStatusSoon()
    }

    override fun onPause() {
        detailsView.removeCallbacks(delayedUpdate)
        super.onPause()
    }

    private val delayedUpdate = Runnable { updateStatus() }

    /**
     * 少し後にもう一度表示を直す。
     *
     * 常駐の開始も、マイクとカメラの使い始め直しも、頼んでから少し遅れて終わる。
     * すぐに作った表示だけだと、動き始めたのに「休止中」のまま残る。
     */
    private fun updateStatusSoon() {
        detailsView.removeCallbacks(delayedUpdate)
        detailsView.postDelayed(delayedUpdate, STATUS_REFRESH_MS)
    }

    /**
     * 手動録音を始めるか止める。画面の一番上のボタン。
     *
     * マイクは常駐サービスが使っているものを使う。まだ使用中にできていなければ、画面が前に出ている
     * いまのうちに常駐サービスに使用中にさせてから始める（[AutologService.startRecording]）。
     */
    private fun toggleRecording() {
        if (ManualRecording.isActive) {
            ManualRecording.stop(this, ManualRecording.Source.APP)
            return
        }
        if (!AppPermission.MICROPHONE.isGranted(this)) {
            requestPermissions(
                AppPermission.MICROPHONE.runtimePermissions().toTypedArray(), REQUEST_MICROPHONE,
            )
            toast(getString(R.string.record_need_microphone))
            return
        }
        if (AutologService.isMicrophoneForegroundActive()) {
            ManualRecording.start(this, ManualRecording.Source.APP)
            return
        }
        if (!AutologService.isRunning(this)) {
            // 利用者が止めた収集を、録音のついでに始めない。
            toast(getString(R.string.record_need_collection))
            return
        }
        AutologService.startRecording(this)
    }

    private fun updateRecordButton() {
        recordButton.text = if (ManualRecording.isActive) {
            getString(R.string.action_record_stop, clock(ManualRecording.startedAt))
        } else {
            getString(R.string.action_record_start)
        }
    }

    private fun clock(at: Long): String = SimpleDateFormat("HH:mm:ss", Locale.US).format(Date(at))

    /** 溜まっている生ログをその場で書き出す（Termux で取り込むとき）。 */
    private fun exportNow() {
        exporting = true
        importButton.isEnabled = false
        importStatus.setText(R.string.exporting)

        Thread {
            val result = runCatching { JsonlExporter(this).export() }
            runOnUiThread {
                exporting = false
                toast(
                    result.fold(
                        onSuccess = { count ->
                            if (count > 0) resources.getQuantityString(R.plurals.export_done, count, count)
                            else getString(R.string.export_nothing)
                        },
                        onFailure = { getString(R.string.export_failed) },
                    )
                )
                if (!isDestroyed) updateStatus()
            }
        }.start()
    }

    /** 溜まっている記録をその場で gkill へ書き込む（アプリから書き込むとき）。 */
    private fun syncNow() {
        GkillSync.syncNow(this) {
            runOnUiThread { if (!isDestroyed) updateStatus() }
        }
        updateStatus()
    }

    private fun toast(message: String) = Toast.makeText(this, message, Toast.LENGTH_LONG).show()

    private fun updateStatus() {
        val running = AutologService.isRunning(this)
        findViewById<TextView>(R.id.collection_state)
            .setText(if (running) R.string.home_collecting else R.string.home_stopped)
        findViewById<TextView>(R.id.collection_summary).text = collectionSummary()
        collectionButton.setText(if (running) R.string.action_stop else R.string.action_start)

        val missing = AppPermission.missing(this, config)
        findViewById<View>(R.id.missing_permissions_card).visibility =
            if (missing.isEmpty()) View.GONE else View.VISIBLE
        // 案内の中に同じボタンがあるので、両方は出さない。
        findViewById<View>(R.id.open_permissions).visibility =
            if (missing.isEmpty()) View.VISIBLE else View.GONE
        findViewById<TextView>(R.id.missing_permissions).text = getString(
            R.string.home_missing_permissions,
            missing.joinToString("") { "\n• " + getString(it.labelRes) },
        )

        if (!exporting) {
            val writesFromApp = SyncSettings(this).enabled
            importStatus.text = if (writesFromApp) {
                GkillSettingsActivity.describeStatus(this)
            } else {
                getString(R.string.status_import_by_termux)
            }
            importButton.setText(
                if (writesFromApp) R.string.action_sync_now else R.string.action_export_now
            )
            importButton.isEnabled = !(writesFromApp && GkillSync.isRunning)
        }

        if (detailsView.visibility == View.VISIBLE) updateDetails()
    }

    /** 何を記録しているか。音声と写真は、設定がオンでも止まっていることがあるので必ず出す。 */
    private fun collectionSummary(): String = buildList<Pair<Int?, String>> {
        add(R.string.status_label_collect_types to enabledCollectTypes())
        if (config.recordAudio || config.acceptExternalRecordingControl) {
            add(R.string.status_label_audio to audioStatus())
        }
        if (config.captureUnlockPhoto || config.acceptExternalPhotoControl) {
            add(R.string.status_label_photo to photoStatus())
        }
        manualRecordingStatus()?.let { add(R.string.status_label_manual_recording to it) }
        // 異常終了の記録があれば気づけるようにする。中身は詳しい状況に出す。
        if (crashLog().exists()) add(null to getString(R.string.status_crash_log, crashLog().toString()))
    }.joinToString("\n") { (label, value) ->
        if (label == null) value else "${getString(label)}: $value"
    }

    private fun crashLog() = File(SharedStorage.root, AutologApp.CRASH_LOG_NAME)

    private fun showDetails(show: Boolean) {
        detailsView.visibility = if (show) View.VISIBLE else View.GONE
        detailsButton.setText(if (show) R.string.action_hide_details else R.string.action_show_details)
        if (show) updateDetails()
    }

    private fun updateDetails() {
        // ここで例外が出ると画面ごと終了する。表示のためだけの処理なので、
        // 失敗しても画面は開いたままにする。
        detailsView.text = runCatching { buildStatusText() }
            .getOrElse { getString(R.string.status_unavailable, it.message.toString()) }
    }

    /**
     * 詳しい状況を組み立てる。
     *
     * 桁を揃えた等幅の診断表示。項目名（status_label_*）と値を分けて strings.xml に持ち、
     * 桁揃えはここで項目名の表示幅から計算する（[alignedRows]）。言語ごとに項目名の長さが
     * 違うので、空白を文言に埋め込むと他の言語で崩れる。
     */
    private fun buildStatusText(): String {
        val pending = JsonlExporter(this).pendingCount()
        // 開きっぱなしにすると onResume のたびに接続が増える。
        val gpsPoints = GpsPointStore(this).use { it.count() }
        return buildString {
            val counts = listOf(
                getString(R.string.status_label_pending) to
                    getString(R.string.status_value_pending, pending),
                getString(R.string.status_label_gps_points) to
                    getString(R.string.status_value_gps_points, gpsPoints),
            )
            alignedRows(counts).forEach { appendLine(it) }
            appendLine()

            // 保存先は config.env で変えられる。どこへ書いているかを見えるようにする
            // （同期スクリプトの glob と揃っているかは、ここを見て確かめる）。
            // GPX は形式の名前なので訳さない。
            // アプリから gkill へ書き込むときは、生ログは外から見えない場所で渡すので出さない。
            val writesFromApp = SyncSettings(this@MainActivity).enabled
            val dirs = listOfNotNull(
                (getString(R.string.status_label_export_dir) to SharedStorage.eventsDir.toString())
                    .takeUnless { writesFromApp },
                "GPX" to SharedStorage.gpsLogDir.toString(),
                getString(R.string.status_label_audio_dir) to SharedStorage.audioDir.toString(),
                getString(R.string.status_label_photo_rear_dir) to SharedStorage.tpulRearDir.toString(),
                getString(R.string.status_label_photo_front_dir) to SharedStorage.tpulFrontDir.toString(),
            )
            append(alignedRows(dirs).joinToString("\n"))

            if (crashLog().exists()) {
                appendLine()
                appendLine()
                append(crashLog().readText().trim().takeLast(CRASH_EXCERPT_CHARS))
            }
        }
    }

    /**
     * 「項目名: 値」の行を、値の先頭がそろうように並べる。
     *
     * 項目名の後ろのコロンを含めた表示幅を数え、いちばん長いものより1桁右に値を置く。
     * 全角（漢字・かな・ハングル・全角記号）は等幅表示で2桁ぶんとして数える。
     * 日本語では、strings.xml へ移す前に手動で揃えていた桁と同じになる。
     */
    private fun alignedRows(rows: List<Pair<String, String>>): List<String> {
        val width = rows.maxOfOrNull { displayWidth(it.first) + 1 } ?: 0
        return rows.map { (label, value) ->
            val head = "$label:"
            head + " ".repeat(width - displayWidth(head) + 1) + value
        }
    }

    /** 等幅表示での桁数。全角を2、それ以外を1として数える。 */
    private fun displayWidth(text: String): Int {
        var width = 0
        var index = 0
        while (index < text.length) {
            val codePoint = text.codePointAt(index)
            width += if (isWide(codePoint)) 2 else 1
            index += Character.charCount(codePoint)
        }
        return width
    }

    private fun isWide(codePoint: Int): Boolean =
        codePoint in 0x1100..0x115F || // ハングルの字母（頭子音）
            codePoint in 0x2E80..0xA4CF || // CJK 部首・かな・CJK 統合漢字・注音など
            codePoint in 0xAC00..0xD7A3 || // ハングルの音節
            codePoint in 0xF900..0xFAFF || // CJK 互換漢字
            codePoint in 0xFE30..0xFE4F || // CJK 互換形
            codePoint in 0xFF00..0xFF60 || // 全角英数・記号
            codePoint in 0xFFE0..0xFFE6 // 全角の通貨記号など

    /** いま記録する設定になっている種類。端末の利用は常に記録するので出さない。 */
    private fun enabledCollectTypes(): String {
        val enabled = buildList {
            if (config.collectAppUsage) add(getString(R.string.type_app_usage))
            if (config.collectNotifications) add(getString(R.string.type_notification))
            if (config.collectMediaPlay) add(getString(R.string.type_media_play))
            if (config.readChromeHistory) add(getString(R.string.type_chrome_history))
            if (config.collectWifi) add(getString(R.string.type_wifi))
            if (config.collectBluetooth) add(getString(R.string.type_bluetooth))
            if (config.collectPower) add(getString(R.string.type_power))
            if (config.captureScreenshots) add(getString(R.string.type_screenshot))
            if (config.recordLocation) add(getString(R.string.type_location))
            if (config.recordAudio) add(getString(R.string.type_audio))
            if (config.captureUnlockPhoto) add(getString(R.string.type_unlock_photo))
        }
        return if (enabled.isEmpty()) {
            getString(R.string.type_session_only)
        } else {
            enabled.joinToString(getString(R.string.collect_types_separator))
        }
    }

    /**
     * 音声が実際に録れているか。
     *
     * 再起動のあとはマイクを使い始められず、設定はオンなのに録れていない状態になる。
     * それを何も知らせずに続けないよう、使用中にできているかと直近の結果をここに出す。
     */
    private fun audioStatus(): String {
        if (!AutologService.isMicrophoneForegroundActive()) {
            return getString(R.string.status_paused)
        }
        if (!config.recordAudio) {
            // 定期録音はオフで、外部からの録音操作のためにマイクを使用中にしている。
            return getString(R.string.audio_status_standby)
        }
        val failure = AudioCollector.lastFailure
        if (failure.isNotEmpty()) return getString(R.string.audio_status_failure, failure)

        val at = AudioCollector.lastRecordedAt
        if (at == 0L) return getString(R.string.audio_status_not_yet)
        val stamp = SimpleDateFormat("MM-dd HH:mm", Locale.US).format(Date(at))
        return getString(R.string.audio_status_last, stamp)
    }

    /**
     * 写真が実際に撮れているか。
     *
     * 音声と同じで、再起動のあとはカメラを使い始められず、設定はオンなのに撮れていない
     * 状態になる。それを何も知らせずに続けないよう、使用中にできているかと直近の結果を出す。
     */
    private fun photoStatus(): String {
        if (!AutologService.isCameraForegroundActive()) {
            return getString(R.string.status_paused)
        }
        if (CameraCapture.isCapturing) {
            return getString(R.string.photo_status_capturing, clock(CameraCapture.capturingSince))
        }
        if (!config.captureUnlockPhoto) {
            // ロック解除時の撮影はオフで、外部からの撮影のためにカメラを使用中にしている。
            return getString(R.string.photo_status_standby)
        }
        val failure = CameraCapture.lastFailure
        if (failure.isNotEmpty()) return getString(R.string.photo_status_failure, failure)

        val at = CameraCapture.lastCapturedAt
        if (at == 0L) return getString(R.string.photo_status_not_yet)
        val stamp = SimpleDateFormat("MM-dd HH:mm", Locale.US).format(Date(at))
        return getString(R.string.photo_status_last, stamp)
    }

    /** 手動録音の状況。録っていなくて失敗も無ければ出さない。 */
    private fun manualRecordingStatus(): String? {
        if (ManualRecording.isActive) {
            return getString(R.string.manual_status_recording, clock(ManualRecording.startedAt))
        }
        val failure = ManualRecording.lastFailure
        if (failure.isNotEmpty()) return getString(R.string.manual_status_failure, failure)
        return null
    }

    companion object {
        private const val REQUEST_MICROPHONE = 1

        /** 常駐の状態が変わるのを待ってから、表示を直すまでの時間。 */
        private const val STATUS_REFRESH_MS = 1_500L

        /** 画面に出す、異常終了の記録の末尾の文字数。 */
        private const val CRASH_EXCERPT_CHARS = 1200
    }
}
