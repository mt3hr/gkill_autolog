package com.mt3hr.gkill_autolog

// 編集前に読む: .claude/skills/autolog-android/SKILL.md（この領域で必ず守る条件の定義元）

import android.os.Bundle
import android.util.Size
import android.view.View
import android.widget.ArrayAdapter
import android.widget.Button
import android.widget.CheckBox
import android.widget.EditText
import android.widget.Spinner
import android.widget.Toast
import androidx.activity.addCallback
import androidx.appcompat.app.AlertDialog
import com.mt3hr.gkill_autolog.collect.CameraCapture

/**
 * 記録の設定の画面。何を、どのくらいの間隔で記録するかを決める。
 *
 * 「保存」を押すまで反映しない。保存せずに戻ろうとしたら確かめる。
 */
class RecordSettingsActivity : AutologActivity() {

    private val deviceInput by lazy { findViewById<EditText>(R.id.device) }
    private val appUsageCheckBox by lazy { findViewById<CheckBox>(R.id.collect_app_usage) }
    private val notificationCheckBox by lazy { findViewById<CheckBox>(R.id.collect_notification) }
    private val mediaPlayCheckBox by lazy { findViewById<CheckBox>(R.id.collect_media_play) }
    private val wifiCheckBox by lazy { findViewById<CheckBox>(R.id.collect_wifi) }
    private val bluetoothCheckBox by lazy { findViewById<CheckBox>(R.id.collect_bluetooth) }
    private val powerCheckBox by lazy { findViewById<CheckBox>(R.id.collect_power) }
    private val appUsageIntervalInput by lazy { findViewById<EditText>(R.id.app_usage_interval) }
    private val mediaPlayIntervalInput by lazy { findViewById<EditText>(R.id.media_play_interval) }
    private val chromeHistoryIntervalInput by lazy { findViewById<EditText>(R.id.chrome_history_interval) }
    private val exportIntervalInput by lazy { findViewById<EditText>(R.id.export_interval) }
    private val chromeCheckBox by lazy { findViewById<CheckBox>(R.id.read_chrome_history) }
    private val screenshotCheckBox by lazy { findViewById<CheckBox>(R.id.capture_screenshots) }
    private val screenshotIntervalInput by lazy { findViewById<EditText>(R.id.screenshot_interval) }
    private val captureOnUnlockCheckBox by lazy { findViewById<CheckBox>(R.id.capture_on_unlock) }
    private val locationCheckBox by lazy { findViewById<CheckBox>(R.id.record_location) }
    private val locationIntervalInput by lazy { findViewById<EditText>(R.id.location_interval) }
    private val locationAccuracyInput by lazy { findViewById<EditText>(R.id.location_accuracy) }
    private val highAccuracyCheckBox by lazy { findViewById<CheckBox>(R.id.high_accuracy_mode) }
    private val audioCheckBox by lazy { findViewById<CheckBox>(R.id.record_audio) }
    private val audioIntervalInput by lazy { findViewById<EditText>(R.id.audio_interval) }
    private val audioDurationInput by lazy { findViewById<EditText>(R.id.audio_duration) }
    private val audioScreenOffCheckBox by lazy { findViewById<CheckBox>(R.id.record_audio_while_screen_off) }
    private val externalRecordingCheckBox by lazy { findViewById<CheckBox>(R.id.accept_external_recording_control) }
    private val unlockPhotoCheckBox by lazy { findViewById<CheckBox>(R.id.capture_unlock_photo) }
    private val unlockPhotoRearCheckBox by lazy { findViewById<CheckBox>(R.id.unlock_photo_rear) }
    private val unlockPhotoFrontCheckBox by lazy { findViewById<CheckBox>(R.id.unlock_photo_front) }
    private val unlockPhotoRearSpinner by lazy { findViewById<Spinner>(R.id.unlock_photo_rear_size) }
    private val unlockPhotoFrontSpinner by lazy { findViewById<Spinner>(R.id.unlock_photo_front_size) }
    private val unlockPhotoMinIntervalInput by lazy { findViewById<EditText>(R.id.unlock_photo_min_interval) }
    private val externalPhotoCheckBox by lazy { findViewById<CheckBox>(R.id.accept_external_photo_control) }

    private var rearSizes: List<Size> = emptyList()
    private var frontSizes: List<Size> = emptyList()

    /** 最後に保存したときの入力。保存していない変更があるかを、これと比べて決める。 */
    private lateinit var savedInputs: List<Any>

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        setContentView(R.layout.activity_record_settings)
        applyWindowInsets(findViewById(R.id.record_settings_root))

        load()
        savedInputs = inputs()

        showOnlyWhenChecked(R.id.app_usage_options, appUsageCheckBox)
        showOnlyWhenChecked(R.id.media_play_options, mediaPlayCheckBox)
        showOnlyWhenChecked(R.id.chrome_history_options, chromeCheckBox)
        showOnlyWhenChecked(R.id.screenshot_options, screenshotCheckBox)
        showOnlyWhenChecked(R.id.location_options, locationCheckBox)
        showOnlyWhenChecked(R.id.audio_options, audioCheckBox)
        showOnlyWhenChecked(R.id.external_recording_note, externalRecordingCheckBox)
        showOnlyWhenChecked(R.id.unlock_photo_options, unlockPhotoCheckBox)
        showOnlyWhenChecked(R.id.external_photo_note, externalPhotoCheckBox)
        // 使うカメラと大きさは、ロック解除時の撮影と外部からの撮影で共通。
        showOnlyWhenChecked(R.id.camera_options, unlockPhotoCheckBox, externalPhotoCheckBox)

        findViewById<Button>(R.id.save).setOnClickListener { save() }
        onBackPressedDispatcher.addCallback(this) { leave() }
    }

    /** アプリバーの戻るボタンでも、保存していない変更を確かめる。 */
    override fun onSupportNavigateUp(): Boolean {
        leave()
        return true
    }

    private fun leave() {
        if (inputs() == savedInputs) {
            finish()
            return
        }
        AlertDialog.Builder(this)
            .setMessage(R.string.unsaved_message)
            .setPositiveButton(R.string.action_save) { _, _ ->
                save()
                finish()
            }
            .setNegativeButton(R.string.action_discard) { _, _ -> finish() }
            .show()
    }

    /**
     * [checkBoxes] のどれかがオンのときだけ [viewId] を出す。
     *
     * 隠しても入力は残り、保存もされる。オフにしてからオンに戻しても、前の値のまま使える。
     */
    private fun showOnlyWhenChecked(viewId: Int, vararg checkBoxes: CheckBox) {
        val view = findViewById<View>(viewId)
        val update = {
            view.visibility = if (checkBoxes.any { it.isChecked }) View.VISIBLE else View.GONE
        }
        for (checkBox in checkBoxes) {
            // 1つのチェックボックスが複数の項目を出し入れするので、前に登録した分も呼ぶ。
            val previous = listeners[checkBox]
            val combined = { previous?.invoke(); update() }
            listeners[checkBox] = combined
            checkBox.setOnCheckedChangeListener { _, _ -> combined() }
        }
        update()
    }

    private val listeners = mutableMapOf<CheckBox, () -> Unit>()

    /** いま画面に入っている値。並びは比べるときに揃っていればよい。 */
    private fun inputs(): List<Any> = listOf<View>(
        deviceInput,
        appUsageCheckBox,
        notificationCheckBox,
        mediaPlayCheckBox,
        wifiCheckBox,
        bluetoothCheckBox,
        powerCheckBox,
        appUsageIntervalInput,
        mediaPlayIntervalInput,
        chromeHistoryIntervalInput,
        exportIntervalInput,
        chromeCheckBox,
        screenshotCheckBox,
        screenshotIntervalInput,
        captureOnUnlockCheckBox,
        locationCheckBox,
        locationIntervalInput,
        locationAccuracyInput,
        highAccuracyCheckBox,
        audioCheckBox,
        audioIntervalInput,
        audioDurationInput,
        audioScreenOffCheckBox,
        externalRecordingCheckBox,
        unlockPhotoCheckBox,
        unlockPhotoRearCheckBox,
        unlockPhotoFrontCheckBox,
        unlockPhotoRearSpinner,
        unlockPhotoFrontSpinner,
        unlockPhotoMinIntervalInput,
        externalPhotoCheckBox,
    ).map { view ->
        when (view) {
            is CheckBox -> view.isChecked
            is EditText -> view.text.toString()
            is Spinner -> view.selectedItemPosition
            else -> error("未対応の部品: $view")
        }
    }

    private fun load() {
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
        rearSizes = fillSizeSpinner(
            unlockPhotoRearSpinner, CameraCapture.Facing.REAR, config.unlockPhotoRearSize,
        )
        frontSizes = fillSizeSpinner(
            unlockPhotoFrontSpinner, CameraCapture.Facing.FRONT, config.unlockPhotoFrontSize,
        )
    }

    private fun save() {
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
        // マイクやカメラつきの常駐を始められるのは、このアプリの画面が前に出ている間だけなので、
        // 音声・撮影・外部からの操作をオンにしたときは、この経路で始める。
        AutologService.reloadSettings(this)
        savedInputs = inputs()
        Toast.makeText(this, R.string.sync_settings_saved, Toast.LENGTH_SHORT).show()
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
}
