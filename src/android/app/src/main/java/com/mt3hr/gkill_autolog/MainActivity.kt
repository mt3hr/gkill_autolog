package com.mt3hr.gkill_autolog

import android.app.AppOpsManager
import android.content.Context
import android.content.Intent
import android.net.Uri
import android.os.Build
import android.os.Bundle
import android.os.PowerManager
import android.provider.Settings
import android.util.Size
import android.view.View
import android.widget.ArrayAdapter
import android.widget.Button
import android.widget.CheckBox
import android.widget.EditText
import android.widget.Spinner
import android.widget.TextView
import androidx.appcompat.app.AppCompatActivity
import androidx.core.app.ActivityCompat
import androidx.core.view.ViewCompat
import androidx.core.view.WindowInsetsCompat
import com.mt3hr.gkill_autolog.collect.AudioCollector
import com.mt3hr.gkill_autolog.collect.CameraCapture
import com.mt3hr.gkill_autolog.export.JsonlExporter
import com.mt3hr.gkill_autolog.store.GpsPointStore
import com.mt3hr.gkill_autolog.sync.SyncSettings
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale

/**
 * 設定と権限付与の画面。
 *
 * 必要な権限は Android の仕組み上、利用者が設定画面で許可するしかないものが多い。
 * ここではその設定画面を開くボタンと、現在の状態表示だけを用意する。
 */
class MainActivity : AppCompatActivity() {

    private lateinit var config: Config
    private lateinit var statusView: TextView
    private lateinit var recordButton: Button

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

        config = Config(this)
        config.syncDeviceFromSharedConfig()
        statusView = findViewById(R.id.status)
        recordButton = findViewById(R.id.record_toggle)

        applyWindowInsets()

        recordButton.setOnClickListener { toggleRecording() }

        val deviceInput = findViewById<EditText>(R.id.device)
        val appUsageCheckBox = findViewById<CheckBox>(R.id.collect_app_usage)
        val notificationCheckBox = findViewById<CheckBox>(R.id.collect_notification)
        val mediaPlayCheckBox = findViewById<CheckBox>(R.id.collect_media_play)
        val wifiCheckBox = findViewById<CheckBox>(R.id.collect_wifi)
        val bluetoothCheckBox = findViewById<CheckBox>(R.id.collect_bluetooth)
        val powerCheckBox = findViewById<CheckBox>(R.id.collect_power)
        val appUsageIntervalInput = findViewById<EditText>(R.id.app_usage_interval)
        val mediaPlayIntervalInput = findViewById<EditText>(R.id.media_play_interval)
        val chromeHistoryIntervalInput = findViewById<EditText>(R.id.chrome_history_interval)
        val exportIntervalInput = findViewById<EditText>(R.id.export_interval)
        val chromeCheckBox = findViewById<CheckBox>(R.id.read_chrome_history)
        val screenshotCheckBox = findViewById<CheckBox>(R.id.capture_screenshots)
        val screenshotIntervalInput = findViewById<EditText>(R.id.screenshot_interval)
        val captureOnUnlockCheckBox = findViewById<CheckBox>(R.id.capture_on_unlock)
        val locationCheckBox = findViewById<CheckBox>(R.id.record_location)
        val locationIntervalInput = findViewById<EditText>(R.id.location_interval)
        val locationAccuracyInput = findViewById<EditText>(R.id.location_accuracy)
        val highAccuracyCheckBox = findViewById<CheckBox>(R.id.high_accuracy_mode)
        val audioCheckBox = findViewById<CheckBox>(R.id.record_audio)
        val audioIntervalInput = findViewById<EditText>(R.id.audio_interval)
        val audioDurationInput = findViewById<EditText>(R.id.audio_duration)
        val audioScreenOffCheckBox = findViewById<CheckBox>(R.id.record_audio_while_screen_off)
        val externalRecordingCheckBox = findViewById<CheckBox>(R.id.accept_external_recording_control)
        val unlockPhotoCheckBox = findViewById<CheckBox>(R.id.capture_unlock_photo)
        val unlockPhotoRearCheckBox = findViewById<CheckBox>(R.id.unlock_photo_rear)
        val unlockPhotoFrontCheckBox = findViewById<CheckBox>(R.id.unlock_photo_front)
        val unlockPhotoRearSpinner = findViewById<Spinner>(R.id.unlock_photo_rear_size)
        val unlockPhotoFrontSpinner = findViewById<Spinner>(R.id.unlock_photo_front_size)
        val unlockPhotoMinIntervalInput = findViewById<EditText>(R.id.unlock_photo_min_interval)
        val externalPhotoCheckBox = findViewById<CheckBox>(R.id.accept_external_photo_control)

        deviceInput.setText(config.device)
        appUsageCheckBox.isChecked = config.collectAppUsage
        notificationCheckBox.isChecked = config.collectNotifications
        mediaPlayCheckBox.isChecked = config.collectMediaPlay
        wifiCheckBox.isChecked = config.collectWifi
        bluetoothCheckBox.isChecked = config.collectBluetooth
        powerCheckBox.isChecked = config.collectPower
        appUsageIntervalInput.setText(config.appUsageIntervalSeconds.toString())
        mediaPlayIntervalInput.setText(config.mediaPlayIntervalSeconds.toString())
        chromeHistoryIntervalInput.setText(config.chromeHistoryIntervalSeconds.toString())
        exportIntervalInput.setText(config.exportIntervalMinutes.toString())
        chromeCheckBox.isChecked = config.readChromeHistory
        screenshotCheckBox.isChecked = config.captureScreenshots
        screenshotIntervalInput.setText(config.screenshotIntervalMinutes.toString())
        captureOnUnlockCheckBox.isChecked = config.captureOnUnlock
        locationCheckBox.isChecked = config.recordLocation
        locationIntervalInput.setText(config.locationIntervalSeconds.toString())
        locationAccuracyInput.setText(config.locationAccuracyMeters.toString())
        highAccuracyCheckBox.isChecked = config.highAccuracyMode
        audioCheckBox.isChecked = config.recordAudio
        audioIntervalInput.setText(config.audioIntervalMinutes.toString())
        audioDurationInput.setText(config.audioDurationMinutes.toString())
        audioScreenOffCheckBox.isChecked = config.recordAudioWhileScreenOff
        externalRecordingCheckBox.isChecked = config.acceptExternalRecordingControl
        unlockPhotoCheckBox.isChecked = config.captureUnlockPhoto
        unlockPhotoRearCheckBox.isChecked = config.unlockPhotoRear
        unlockPhotoFrontCheckBox.isChecked = config.unlockPhotoFront
        unlockPhotoMinIntervalInput.setText(config.unlockPhotoMinIntervalMinutes.toString())
        externalPhotoCheckBox.isChecked = config.acceptExternalPhotoControl

        // 画質の一覧はカメラへ問い合わせて作る。選べる値が端末ごとに違うため、
        // 決め打ちの一覧は持てない。並びを保存にも使うので保持しておく。
        val rearSizes = fillSizeSpinner(
            unlockPhotoRearSpinner, CameraCapture.Facing.REAR, config.unlockPhotoRearSize,
        )
        val frontSizes = fillSizeSpinner(
            unlockPhotoFrontSpinner, CameraCapture.Facing.FRONT, config.unlockPhotoFrontSize,
        )

        findViewById<Button>(R.id.save).setOnClickListener {
            config.device = deviceInput.text.toString()
            config.collectAppUsage = appUsageCheckBox.isChecked
            config.collectNotifications = notificationCheckBox.isChecked
            config.collectMediaPlay = mediaPlayCheckBox.isChecked
            config.collectWifi = wifiCheckBox.isChecked
            config.collectBluetooth = bluetoothCheckBox.isChecked
            config.collectPower = powerCheckBox.isChecked
            config.readChromeHistory = chromeCheckBox.isChecked
            config.captureScreenshots = screenshotCheckBox.isChecked
            config.captureOnUnlock = captureOnUnlockCheckBox.isChecked
            config.recordLocation = locationCheckBox.isChecked
            config.highAccuracyMode = highAccuracyCheckBox.isChecked
            config.recordAudio = audioCheckBox.isChecked
            config.recordAudioWhileScreenOff = audioScreenOffCheckBox.isChecked
            config.acceptExternalRecordingControl = externalRecordingCheckBox.isChecked
            config.captureUnlockPhoto = unlockPhotoCheckBox.isChecked
            config.unlockPhotoRear = unlockPhotoRearCheckBox.isChecked
            config.unlockPhotoFront = unlockPhotoFrontCheckBox.isChecked
            config.acceptExternalPhotoControl = externalPhotoCheckBox.isChecked

            // 使えるカメラが無いときは選びようがないので、保存済みの値をそのまま残す。
            selectedSize(unlockPhotoRearSpinner, rearSizes)?.let { config.unlockPhotoRearSize = it }
            selectedSize(unlockPhotoFrontSpinner, frontSizes)?.let {
                config.unlockPhotoFrontSize = it
            }

            // 空欄や範囲外はそのまま使わず、扱える値へ丸めて画面へ返す。
            val interval = Config.clampLocationInterval(
                locationIntervalInput.text.toString().toIntOrNull()
                    ?: Config.DEFAULT_LOCATION_INTERVAL_SECONDS
            )
            config.locationIntervalSeconds = interval
            locationIntervalInput.setText(interval.toString())

            val accuracy = Config.clampLocationAccuracy(
                locationAccuracyInput.text.toString().toIntOrNull()
                    ?: Config.DEFAULT_LOCATION_ACCURACY_METERS
            )
            config.locationAccuracyMeters = accuracy
            locationAccuracyInput.setText(accuracy.toString())

            val screenshotInterval = Config.clampScreenshotInterval(
                screenshotIntervalInput.text.toString().toIntOrNull()
                    ?: Config.DEFAULT_SCREENSHOT_INTERVAL_MINUTES
            )
            config.screenshotIntervalMinutes = screenshotInterval
            screenshotIntervalInput.setText(screenshotInterval.toString())

            // 録音は間隔を先に決める。長さは間隔より短くするので、
            // 丸めるのに確定した間隔が要る。
            val audioInterval = Config.clampAudioIntervalMinutes(
                audioIntervalInput.text.toString().toIntOrNull()
                    ?: Config.DEFAULT_AUDIO_INTERVAL_MINUTES
            )
            config.audioIntervalMinutes = audioInterval
            audioIntervalInput.setText(audioInterval.toString())

            val audioDuration = Config.clampAudioDurationMinutes(
                audioDurationInput.text.toString().toIntOrNull()
                    ?: Config.DEFAULT_AUDIO_DURATION_MINUTES,
                audioInterval,
            )
            config.audioDurationMinutes = audioDuration
            audioDurationInput.setText(audioDuration.toString())

            // 見に行く間隔。どれも同じ上下限（収集ループの周期〜1時間）で丸める。
            val appUsageInterval = Config.clampPollInterval(
                appUsageIntervalInput.text.toString().toIntOrNull()
                    ?: Config.DEFAULT_POLL_INTERVAL_SECONDS
            )
            config.appUsageIntervalSeconds = appUsageInterval
            appUsageIntervalInput.setText(appUsageInterval.toString())

            val mediaPlayInterval = Config.clampPollInterval(
                mediaPlayIntervalInput.text.toString().toIntOrNull()
                    ?: Config.DEFAULT_POLL_INTERVAL_SECONDS
            )
            config.mediaPlayIntervalSeconds = mediaPlayInterval
            mediaPlayIntervalInput.setText(mediaPlayInterval.toString())

            val chromeHistoryInterval = Config.clampPollInterval(
                chromeHistoryIntervalInput.text.toString().toIntOrNull()
                    ?: Config.DEFAULT_CHROME_HISTORY_INTERVAL_SECONDS
            )
            config.chromeHistoryIntervalSeconds = chromeHistoryInterval
            chromeHistoryIntervalInput.setText(chromeHistoryInterval.toString())

            val unlockPhotoMinInterval = Config.clampUnlockPhotoMinInterval(
                unlockPhotoMinIntervalInput.text.toString().toIntOrNull()
                    ?: Config.DEFAULT_UNLOCK_PHOTO_MIN_INTERVAL_MINUTES
            )
            config.unlockPhotoMinIntervalMinutes = unlockPhotoMinInterval
            unlockPhotoMinIntervalInput.setText(unlockPhotoMinInterval.toString())

            val exportInterval = Config.clampExportInterval(
                exportIntervalInput.text.toString().toIntOrNull()
                    ?: Config.DEFAULT_EXPORT_INTERVAL_MINUTES
            )
            config.exportIntervalMinutes = exportInterval
            exportIntervalInput.setText(exportInterval.toString())

            // 収集中なら、新しい設定で受け取りを始め直させる。
            // マイクやカメラつきの常駐を始められるのはここ（画面が前に出ている）だけなので、
            // 音声・撮影・外部からの操作をオンにしたときは、この経路が唯一の始まりどころになる。
            AutologService.reloadSettings(this)
            updateStatus()
        }

        findViewById<Button>(R.id.start).setOnClickListener {
            AutologService.start(this)
            updateStatus()
        }

        findViewById<Button>(R.id.stop).setOnClickListener {
            AutologService.stop(this)
            updateStatus()
        }

        findViewById<Button>(R.id.export_now).setOnClickListener { exportNow() }
        findViewById<Button>(R.id.open_gkill_settings).setOnClickListener {
            startActivity(Intent(this, GkillSettingsActivity::class.java))
        }

        findViewById<Button>(R.id.permission_storage).setOnClickListener {
            requestManageExternalStorage()
        }
        findViewById<Button>(R.id.permission_usage).setOnClickListener {
            startSettings(Settings.ACTION_USAGE_ACCESS_SETTINGS)
        }
        findViewById<Button>(R.id.permission_notification).setOnClickListener {
            startSettings(Settings.ACTION_NOTIFICATION_LISTENER_SETTINGS)
        }
        findViewById<Button>(R.id.permission_accessibility).setOnClickListener {
            startSettings(Settings.ACTION_ACCESSIBILITY_SETTINGS)
        }
        findViewById<Button>(R.id.permission_location).setOnClickListener {
            requestLocationPermission()
        }
        findViewById<Button>(R.id.permission_background_location).setOnClickListener {
            requestBackgroundLocationPermission()
        }
        findViewById<Button>(R.id.permission_microphone).setOnClickListener {
            requestMicrophonePermission()
        }
        findViewById<Button>(R.id.permission_camera).setOnClickListener {
            requestCameraPermission()
        }
        findViewById<Button>(R.id.permission_battery).setOnClickListener {
            requestIgnoreBatteryOptimizations()
        }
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
        rearmMicrophoneAndCamera()
        updateStatus()
    }

    /**
     * マイクつき・カメラつきの常駐を始め直す。
     *
     * マイクとカメラを使う常駐は、アプリがバックグラウンドにいる間は開始できない。
     * 端末の再起動から始まった常駐はどちらも持てないので、音声と写真だけ記録されない。
     * この画面が見えているいまなら始められるので、必要なら始め直させる。
     *
     * これが再起動後に音声と撮影が戻る唯一の道になる。Tasker から手動録音や
     * 撮影を使うときは、Tasker が起動時にこの画面を一度開くことで、ここを通す。
     */
    private fun rearmMicrophoneAndCamera() {
        val needsMicrophone = (config.recordAudio || config.acceptExternalRecordingControl) &&
            hasMicrophonePermission()
        val needsCamera = (config.captureUnlockPhoto || config.acceptExternalPhotoControl) &&
            hasCameraPermission()
        if (!needsMicrophone && !needsCamera) return
        if (!AutologService.isRunning(this)) {
            // 再起動の直後に Tasker がこの画面を開くと、BootReceiver が常駐を
            // 始めるより先に来ることがある（BOOT_COMPLETED は受け手へ順に配られ、
            // どちらが先かは決まらない）。ここで何もしないと、マイクを使い始める機会が無くなり、
            // 後からバックグラウンドで始まった常駐はマイクを使えない。
            // 前に出ているいまなら使えるので、ここから始める。
            // 利用者が収集を止めていれば始めない（startIfEnabled）。
            AutologService.startIfEnabled(this)
            return
        }
        val missing = (needsMicrophone && !AutologService.isMicrophoneForegroundActive()) ||
            (needsCamera && !AutologService.isCameraForegroundActive())
        if (!missing) return
        AutologService.reloadSettings(this)
    }

    /**
     * 画質のプルダウンを、そのカメラで実際に撮れる大きさで埋める。
     *
     * **選べる値は端末ごとに、さらに背面と前面でも違う。** だから決め打ちの一覧を
     * 持たず、カメラへ問い合わせる（Tasker 側では、この一覧に無い値を入れると
     * エラーも出ずに反映されないという問題があった）。
     *
     * 初めて開いたときは、デフォルトの大きさに最も近いものを選んでおく。
     * そのカメラが無ければ使えないことを出して、選べないようにする。
     *
     * 返すのは並べた順の一覧。保存するときに選択位置から引くのに使う。
     */
    private fun fillSizeSpinner(
        spinner: Spinner,
        facing: CameraCapture.Facing,
        saved: String,
    ): List<Size> {
        val sizes = CameraCapture.availableSizes(this, facing)
        if (sizes.isEmpty()) {
            spinner.adapter = ArrayAdapter(
                this,
                android.R.layout.simple_spinner_dropdown_item,
                listOf(getString(R.string.photo_size_unavailable)),
            )
            spinner.isEnabled = false
            return sizes
        }

        spinner.adapter = ArrayAdapter(
            this,
            android.R.layout.simple_spinner_dropdown_item,
            sizes.map { sizeLabel(it) },
        )
        val parsed = CameraCapture.parseSize(saved)
        val exact = sizes.indexOfFirst { it == parsed }
        val index = if (exact >= 0) {
            exact
        } else {
            val nearest = CameraCapture.pickSize(sizes, parsed ?: CameraCapture.defaultSize())
            sizes.indexOf(nearest).coerceAtLeast(0)
        }
        spinner.setSelection(index)
        return sizes
    }

    /** プルダウンで選ばれている大きさ。選べるものが無ければ null。 */
    private fun selectedSize(spinner: Spinner, sizes: List<Size>): String? {
        if (sizes.isEmpty()) return null
        val index = spinner.selectedItemPosition
        if (index < 0 || index >= sizes.size) return null
        return CameraCapture.formatSize(sizes[index])
    }

    /** 例: 1920x1280（2.5 MP）。小数点は表示言語に合わせる（fr・de・es は 2,5）。 */
    private fun sizeLabel(size: Size): String {
        val megaPixels = size.width.toLong() * size.height / 1_000_000.0
        return getString(R.string.photo_size_label, size.width, size.height, megaPixels)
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
        if (!hasMicrophonePermission()) {
            requestMicrophonePermission()
            statusView.text = getString(R.string.record_need_microphone)
            return
        }
        if (AutologService.isMicrophoneForegroundActive()) {
            ManualRecording.start(this, ManualRecording.Source.APP)
            return
        }
        if (!AutologService.isRunning(this)) {
            // 利用者が止めた収集を、録音のついでに始めない。
            statusView.text = getString(R.string.record_need_collection)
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

    /**
     * 画面の上下がシステムバーに隠れないようにする。
     *
     * targetSdk 35 以降は画面の端まで描画するのがデフォルトになるため、
     * 余白を固定値にすると上部がステータスバーやアプリバーの下に潜る。
     * 実際の余白は端末とその時の表示状態で変わるので、
     * WindowInsets から受け取った値をそのまま padding にする。
     */
    private fun applyWindowInsets() {
        val scroll = findViewById<View>(R.id.root_scroll)
        ViewCompat.setOnApplyWindowInsetsListener(scroll) { view, windowInsets ->
            val insets = windowInsets.getInsets(
                WindowInsetsCompat.Type.systemBars() or WindowInsetsCompat.Type.displayCutout()
            )
            view.setPadding(insets.left, insets.top, insets.right, insets.bottom)
            windowInsets
        }
        ViewCompat.requestApplyInsets(scroll)
    }

    /** 溜まっている生ログをその場で書き出す。 */
    private fun exportNow() {
        val button = findViewById<Button>(R.id.export_now)
        button.isEnabled = false
        statusView.text = getString(R.string.exporting)

        Thread {
            val result = runCatching { JsonlExporter(this).export() }
            runOnUiThread {
                button.isEnabled = true
                statusView.text = result.fold(
                    onSuccess = { count ->
                        if (count > 0) resources.getQuantityString(R.plurals.export_done, count, count)
                        else getString(R.string.export_nothing)
                    },
                    onFailure = { getString(R.string.export_failed) },
                )
                // 少し見せてから通常の状態表示へ戻す。
                statusView.postDelayed({ updateStatus() }, STATUS_MESSAGE_MS)
            }
        }.start()
    }

    private fun updateStatus() {
        // ここで例外が出ると画面ごと終了する。表示のためだけの処理なので、
        // 失敗しても画面は開いたままにする。
        // 権限を変えて戻ってきた直後にも通る道なので、特に失敗させられない。
        statusView.text = runCatching { buildStatusText() }
            .getOrElse { getString(R.string.status_unavailable, it.message.toString()) }
    }

    /**
     * 状況表示を組み立てる。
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
            // 件数と権限は1つのまとまりとして桁を揃える（間に空行を挟んでも揃って見えるように）。
            val counts = listOf(
                getString(R.string.status_label_pending) to
                    getString(R.string.status_value_pending, pending),
                getString(R.string.status_label_gps_points) to
                    getString(R.string.status_value_gps_points, gpsPoints),
            )
            val permissions = listOf(
                getString(R.string.status_label_storage) to mark(SharedStorage.canWrite()),
                getString(R.string.status_label_usage) to mark(hasUsageStatsPermission()),
                getString(R.string.status_label_notification) to mark(hasNotificationAccess()),
                getString(R.string.status_label_location) to mark(hasLocationPermission()),
                getString(R.string.status_label_background_location) to
                    mark(hasBackgroundLocationPermission()),
                getString(R.string.status_label_microphone) to mark(hasMicrophonePermission()),
                getString(R.string.status_label_camera) to mark(hasCameraPermission()),
                getString(R.string.status_label_battery) to mark(isIgnoringBatteryOptimizations()),
            )
            val aligned = alignedRows(counts + permissions)
            aligned.take(counts.size).forEach { appendLine(it) }
            appendLine()
            aligned.drop(counts.size).forEach { appendLine(it) }
            appendLine()

            val collecting = buildList {
                add(getString(R.string.status_label_collect_types) to enabledCollectTypes())
                if (config.recordAudio || config.acceptExternalRecordingControl) {
                    add(getString(R.string.status_label_audio) to audioStatus())
                }
                if (config.captureUnlockPhoto || config.acceptExternalPhotoControl) {
                    add(getString(R.string.status_label_photo) to photoStatus())
                }
                manualRecordingStatus()?.let {
                    add(getString(R.string.status_label_manual_recording) to it)
                }
            }
            alignedRows(collecting).forEach { appendLine(it) }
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
            alignedRows(dirs).forEach { appendLine(it) }
            append(
                if (writesFromApp) {
                    GkillSettingsActivity.describeStatus(this@MainActivity)
                } else {
                    getString(R.string.status_import_by_termux)
                }
            )

            // 異常終了の記録があれば気づけるようにする。
            val crashLog = java.io.File(SharedStorage.root, AutologApp.CRASH_LOG_NAME)
            if (crashLog.exists()) {
                appendLine()
                appendLine()
                appendLine(getString(R.string.status_crash_log, crashLog.toString()))
                append(crashLog.readText().trim().takeLast(CRASH_EXCERPT_CHARS))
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

    /**
     * 位置情報を「常に許可」にしてもらう。
     *
     * 画面が消えている間も GPX を記録するのに要る。
     * 通常の許可ダイアログでは出せず、アプリの設定画面から選ぶしかない。
     */
    private fun requestBackgroundLocationPermission() {
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.Q) {
            statusView.text = getString(R.string.background_location_not_needed)
            return
        }
        try {
            startActivity(
                Intent(
                    Settings.ACTION_APPLICATION_DETAILS_SETTINGS,
                    Uri.parse("package:$packageName")
                )
            )
            statusView.text = getString(R.string.background_location_hint)
        } catch (_: Exception) {
            statusView.text = getString(R.string.error_open_settings)
        }
    }

    private fun hasBackgroundLocationPermission(): Boolean {
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.Q) return true
        return checkSelfPermission(android.Manifest.permission.ACCESS_BACKGROUND_LOCATION) ==
            android.content.pm.PackageManager.PERMISSION_GRANTED
    }

    private fun hasMicrophonePermission(): Boolean =
        checkSelfPermission(android.Manifest.permission.RECORD_AUDIO) ==
            android.content.pm.PackageManager.PERMISSION_GRANTED

    private fun hasCameraPermission(): Boolean =
        checkSelfPermission(android.Manifest.permission.CAMERA) ==
            android.content.pm.PackageManager.PERMISSION_GRANTED

    /**
     * カメラを許可してもらう。
     *
     * マイクと同じく、他のボタンにまとめない。ラベルと実際に出るダイアログを
     * 揃えておくため。
     */
    private fun requestCameraPermission() {
        ActivityCompat.requestPermissions(
            this,
            arrayOf(android.Manifest.permission.CAMERA),
            REQUEST_PERMISSIONS,
        )
    }

    /**
     * マイクを許可してもらう。
     *
     * 位置情報のボタンにまとめない。あのボタンは位置情報・Bluetooth・通知を
     * まとめて求めるもので、ラベルと出るダイアログを揃えてある。
     */
    private fun requestMicrophonePermission() {
        ActivityCompat.requestPermissions(
            this,
            arrayOf(android.Manifest.permission.RECORD_AUDIO),
            REQUEST_PERMISSIONS,
        )
    }

    /**
     * 全ファイルアクセスを求める。
     *
     * 生ログの受け渡し先 /sdcard/gkill_autolog は Termux の autolog も読む場所で、
     * アプリ専用領域では渡せない。targetSdk 30 以降、そこへ書くにはこの許可が要る。
     */
    private fun requestManageExternalStorage() {
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.R) {
            statusView.text = getString(R.string.storage_permission_not_needed)
            return
        }
        try {
            startActivity(
                Intent(
                    Settings.ACTION_MANAGE_APP_ALL_FILES_ACCESS_PERMISSION,
                    Uri.parse("package:$packageName")
                )
            )
        } catch (_: Exception) {
            startSettings(Settings.ACTION_MANAGE_ALL_FILES_ACCESS_PERMISSION)
        }
    }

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

    private fun mark(granted: Boolean): String =
        getString(if (granted) R.string.status_granted else R.string.status_not_granted)

    private fun startSettings(action: String) {
        try {
            startActivity(Intent(action))
        } catch (_: Exception) {
            statusView.text = getString(R.string.error_open_settings)
        }
    }

    /**
     * 使用状況へのアクセスは通常の権限ではなく AppOps で確認する。
     * 確認用の API はいずれも deprecated だが、これ以外に判定する手段が無い。
     */
    @Suppress("DEPRECATION")
    private fun hasUsageStatsPermission(): Boolean {
        val appOps = getSystemService(Context.APP_OPS_SERVICE) as? AppOpsManager ?: return false
        val mode = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
            appOps.unsafeCheckOpNoThrow(
                AppOpsManager.OPSTR_GET_USAGE_STATS, android.os.Process.myUid(), packageName
            )
        } else {
            appOps.checkOpNoThrow(
                AppOpsManager.OPSTR_GET_USAGE_STATS, android.os.Process.myUid(), packageName
            )
        }
        return mode == AppOpsManager.MODE_ALLOWED
    }

    private fun hasNotificationAccess(): Boolean {
        val enabled = Settings.Secure.getString(contentResolver, "enabled_notification_listeners")
        return enabled?.contains(packageName) == true
    }

    // LocationCollector の判定 (FINE または COARSE) と揃える。
    // FINE だけを見ると、COARSE のみ許可した端末で「未許可」と表示され続けるのに
    // 収集は動く、というちぐはぐな状態になる。
    private fun hasLocationPermission(): Boolean =
        checkSelfPermission(android.Manifest.permission.ACCESS_FINE_LOCATION) ==
            android.content.pm.PackageManager.PERMISSION_GRANTED ||
            checkSelfPermission(android.Manifest.permission.ACCESS_COARSE_LOCATION) ==
            android.content.pm.PackageManager.PERMISSION_GRANTED

    private fun requestLocationPermission() {
        ActivityCompat.requestPermissions(
            this,
            arrayOf(
                android.Manifest.permission.ACCESS_FINE_LOCATION,
                android.Manifest.permission.BLUETOOTH_CONNECT,
                android.Manifest.permission.POST_NOTIFICATIONS,
            ),
            REQUEST_PERMISSIONS
        )
    }

    private fun isIgnoringBatteryOptimizations(): Boolean {
        val powerManager = getSystemService(Context.POWER_SERVICE) as? PowerManager ?: return false
        return powerManager.isIgnoringBatteryOptimizations(packageName)
    }

    @Suppress("BatteryLife")
    private fun requestIgnoreBatteryOptimizations() {
        try {
            startActivity(
                Intent(
                    Settings.ACTION_REQUEST_IGNORE_BATTERY_OPTIMIZATIONS,
                    Uri.parse("package:$packageName")
                )
            )
        } catch (_: Exception) {
            startSettings(Settings.ACTION_IGNORE_BATTERY_OPTIMIZATION_SETTINGS)
        }
    }

    companion object {
        private const val REQUEST_PERMISSIONS = 1

        /** 書き出し結果を見せておく時間。 */
        private const val STATUS_MESSAGE_MS = 3000L

        /** 画面に出す、異常終了の記録の末尾の文字数。 */
        private const val CRASH_EXCERPT_CHARS = 1200
    }
}
