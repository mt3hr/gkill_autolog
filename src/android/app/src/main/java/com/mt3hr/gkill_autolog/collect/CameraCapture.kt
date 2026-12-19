package com.mt3hr.gkill_autolog.collect

// 編集前に読む: .claude/skills/autolog-android/SKILL.md（この領域で必ず守る条件の定義元）

import android.annotation.SuppressLint
import android.content.Context
import android.content.pm.PackageManager
import android.graphics.ImageFormat
import android.hardware.camera2.CameraCaptureSession
import android.hardware.camera2.CameraCharacteristics
import android.hardware.camera2.CameraDevice
import android.hardware.camera2.CameraManager
import android.hardware.camera2.CameraMetadata
import android.hardware.camera2.CaptureFailure
import android.hardware.camera2.CaptureRequest
import android.hardware.camera2.CaptureResult
import android.hardware.camera2.TotalCaptureResult
import android.hardware.display.DisplayManager
import android.media.ImageReader
import android.os.Handler
import android.os.HandlerThread
import android.os.Looper
import android.util.Log
import android.util.Size
import android.view.Display
import android.view.Surface
import android.widget.Toast
import androidx.annotation.StringRes
import androidx.core.content.ContextCompat
import com.mt3hr.gkill_autolog.AutologService
import com.mt3hr.gkill_autolog.Config
import com.mt3hr.gkill_autolog.R
import com.mt3hr.gkill_autolog.SharedStorage
import java.io.File
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale
import java.util.concurrent.ArrayBlockingQueue
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicReference
import kotlin.math.abs

/**
 * アプリでただ1つの、カメラを扱うクラス。
 *
 * ロック解除のたびに背面と前面で1枚ずつ撮る。撮った写真は共有ストレージへ
 * 置くだけで、生ログには入れない。そこから先へ転送するのは同期スクリプト
 * (gkill_server dvnf) の役目で、TPULR / TPULF にまとめられる。
 *
 * **プレビュー用のウィンドウを作らない。** 出力は [ImageReader] だけにしてある。
 * 画面を占有しないので、ロック解除の直後でも操作を邪魔しない
 * （Tasker の Take Photo でこれをやると、撮影中は画面が操作を受け付けなくなる）。
 *
 * **カメラは2台同時に開かない。** 同時に開けるかは端末によって違い、
 * 開けない端末では後から開いたほうが失敗する。背面を撮って閉じてから前面を開く。
 *
 * **常駐サービスの ioExecutor は使わない。** あちらは単一スレッドで、
 * スクリーンショット・Chrome 履歴・GPX・生ログの書き出しがすべてここで動いている。
 * 1回の撮影で数秒使うので、そこを塞ぐと収集が丸ごと止まる（[AudioRecorder] と同じ理由）。
 *
 * **カメラを使えるのは、常駐サービスがカメラ種別でフォアグラウンドになっているときだけ。**
 * マイクと同じで、バックグラウンドからは宣言できない（[AutologService]）。
 * 使用中にできていない間は撮らない。撮れなかった時刻の写真をでっち上げないため。
 */
object CameraCapture {

    /**
     * どちらのカメラか。保存先が分かれる。
     *
     * [labelRes] は利用者に見せる名前（失敗の理由の先頭に付ける）。ログには [name] を使う。
     */
    enum class Facing(@param:StringRes val labelRes: Int) {
        /** 背面。保存先は [SharedStorage.tpulRearDir]。 */
        REAR(R.string.photo_facing_rear),

        /** 前面。保存先は [SharedStorage.tpulFrontDir]。 */
        FRONT(R.string.photo_facing_front),
    }

    /** 誰が撮らせたか。外部からの操作だけは設定で断れるようにしてある。 */
    enum class Source {
        /** ロック解除を観測した常駐。 */
        UNLOCK,

        /** 外部アプリ（Tasker など）からのブロードキャスト。 */
        EXTERNAL,
    }

    /** 操作の結果。[com.mt3hr.gkill_autolog.PhotoReceiver] が `am broadcast` へ返すのに使う。 */
    class Reply(val accepted: Boolean, val message: String)

    /** 最後に写真を保存先へ出せた時刻。設定画面の状態表示に出す。 */
    @Volatile
    var lastCapturedAt: Long = 0
        private set

    /** 直近の失敗の理由。空なら失敗していない。設定画面の状態表示に出す。 */
    @Volatile
    var lastFailure: String = ""
        private set

    /**
     * 撮影中かどうか。
     *
     * ロック解除を続けると撮影の命令が積み上がる。前が終わる前に次を積むと、
     * 解除をやめたあとも撮り続けることになるので、重なった回は捨てる。
     */
    private val capturing = AtomicBoolean(false)

    /** 撮影中か。設定画面の状態表示に出す。 */
    val isCapturing: Boolean
        get() = capturing.get()

    /**
     * いま撮っている回を始めた時刻。
     *
     * 状態表示に出す。カメラを閉じるところで端末が固まると、ここが
     * ずっと「撮影中」に見える。エラーも出ずに撮らなくなるより、そう見えるほうがよい。
     */
    @Volatile
    var capturingSince: Long = 0
        private set

    private val handlerLock = Any()

    /** 撮影スレッド。開く・撮る・閉じる・書き出すを順に行う。 */
    @Volatile
    private var handler: Handler? = null

    /**
     * コールバックを受けるスレッド。**撮影スレッドと分ける。**
     *
     * 撮影スレッドはカメラの応答を待って止まる。同じスレッドへコールバックを
     * 配ると、待っている間はその応答を処理できず、待ちが永遠に明けない。
     */
    @Volatile
    private var callbackHandler: Handler? = null

    private val mainHandler by lazy { Handler(Looper.getMainLooper()) }

    /**
     * 撮る。**メインスレッドから呼ぶ。** 実際の撮影は撮影スレッドで行う。
     *
     * 断る理由があればここで断る（[Reply]）。外部からの操作のときだけ、
     * 結果をトーストで見せる。ロック解除のたびにトーストを出すと邪魔になる。
     */
    fun capture(context: Context, source: Source): Reply {
        val app = context.applicationContext
        val config = Config(app)

        if (source == Source.EXTERNAL && !config.acceptExternalPhotoControl) {
            return refuse(app, R.string.photo_refused_external, source)
        }

        val targets = buildList {
            if (config.unlockPhotoRear) add(Facing.REAR)
            if (config.unlockPhotoFront) add(Facing.FRONT)
        }
        if (targets.isEmpty()) return refuse(app, R.string.photo_no_target, source)

        if (ContextCompat.checkSelfPermission(app, android.Manifest.permission.CAMERA) !=
            PackageManager.PERMISSION_GRANTED
        ) {
            return refuse(app, R.string.photo_no_permission, source)
        }
        if (!AutologService.isCameraForegroundActive()) {
            // 再起動のあと、まだアプリが一度も前に出ていない。ここからは使い始められない。
            return refuse(app, R.string.photo_no_camera, source)
        }
        if (config.device.isBlank()) return refuse(app, R.string.photo_no_device, source)
        if (!SharedStorage.canWrite()) return refuse(app, R.string.photo_no_storage, source)

        if (!capturing.compareAndSet(false, true)) {
            return refuse(app, R.string.photo_busy, source)
        }
        val device = config.device
        val requestedAt = System.currentTimeMillis()
        capturingSince = requestedAt
        val posted = handler().post {
            try {
                captureAll(app, device, targets, requestedAt)
            } catch (e: Exception) {
                // 撮影スレッドで投げると、そのスレッドごと終わって以後どの撮影も始まらない。
                fail(app.getString(R.string.photo_fail_crashed, e.message.toString()))
            } finally {
                capturing.set(false)
            }
        }
        if (!posted) {
            capturing.set(false)
            return refuse(app, R.string.photo_busy, source)
        }
        return accept(app, R.string.photo_taking, source)
    }

    /**
     * そのカメラで撮れる大きさ。大きい順。設定画面のプルダウンに並べる。
     *
     * **とりえる値は端末ごとに、さらに背面と前面でも違う。** だから決め打ちの
     * 一覧を持たず、カメラへ問い合わせる。カメラの許可は要らない。
     */
    fun availableSizes(context: Context, facing: Facing): List<Size> = runCatching {
        val manager = context.applicationContext
            .getSystemService(Context.CAMERA_SERVICE) as? CameraManager
            ?: return emptyList()
        val cameraId = cameraIdFor(manager, facing) ?: return emptyList()
        val map = manager.getCameraCharacteristics(cameraId)
            .get(CameraCharacteristics.SCALER_STREAM_CONFIGURATION_MAP) ?: return emptyList()
        map.getOutputSizes(ImageFormat.JPEG)?.toList().orEmpty()
            .sortedByDescending { it.width.toLong() * it.height }
    }.getOrElse {
        Log.w(TAG, "${facing.name} カメラの撮れる大きさを調べられなかった", it)
        emptyList()
    }

    /**
     * 使える大きさの中から希望に近いものを選ぶ。使えるものが無ければ null。
     *
     * 縦横が入れ替わっただけのものは同じ希望として扱う（端末は 1920x1280 のように
     * 横長で返すが、設定には 1280x1920 と書かれていることがある）。
     * 一致が無ければ画素数が最も近いものにする。**撮るのをやめない。**
     */
    fun pickSize(available: List<Size>, preferred: Size): Size? {
        if (available.isEmpty()) return null
        available.firstOrNull {
            (it.width == preferred.width && it.height == preferred.height) ||
                (it.width == preferred.height && it.height == preferred.width)
        }?.let { return it }
        val wanted = preferred.width.toLong() * preferred.height
        return available.minByOrNull { abs(it.width.toLong() * it.height - wanted) }
    }

    /** `<幅>x<高さ>` として読む。読めなければ null。 */
    fun parseSize(text: String): Size? {
        val parts = text.trim().lowercase(Locale.US).split("x")
        if (parts.size != 2) return null
        val width = parts[0].trim().toIntOrNull() ?: return null
        val height = parts[1].trim().toIntOrNull() ?: return null
        if (width <= 0 || height <= 0) return null
        return Size(width, height)
    }

    /** 設定に保存する形。[parseSize] と対になる。 */
    fun formatSize(size: Size): String = "${size.width}x${size.height}"

    /** デフォルトとして選ぶ大きさ。端末の一覧の中からこれに最も近いものを選ぶ。 */
    fun defaultSize(): Size = DEFAULT_SIZE

    /** 撮影スレッド。無ければ立ち上げる。待っているだけのスレッドは電池を使わない。 */
    private fun handler(): Handler {
        handler?.let { return it }
        synchronized(handlerLock) {
            handler?.let { return it }
            val created = Handler(HandlerThread(THREAD_NAME).apply { start() }.looper)
            handler = created
            return created
        }
    }

    private fun callbackHandler(): Handler {
        callbackHandler?.let { return it }
        synchronized(handlerLock) {
            callbackHandler?.let { return it }
            val created = Handler(HandlerThread(CALLBACK_THREAD_NAME).apply { start() }.looper)
            callbackHandler = created
            return created
        }
    }

    /**
     * 対象のカメラを順に撮る。**必ず撮影スレッドから呼ぶこと。**
     *
     * 1枚でも保存先へ出せたら、最短間隔の起点を進める。全部失敗したときは
     * 進めない（次の解除でやり直す）。
     */
    private fun captureAll(
        app: Context,
        device: String,
        targets: List<Facing>,
        requestedAt: Long,
    ) {
        var saved = 0
        val failures = mutableListOf<String>()
        for (facing in targets) {
            val failure = captureOne(app, device, facing)
            if (failure.isEmpty()) {
                saved++
            } else {
                failures.add("${app.getString(facing.labelRes)}: $failure")
            }
        }

        if (saved > 0) {
            lastCapturedAt = System.currentTimeMillis()
            Config(app).unlockPhotoLastCapturedAt = requestedAt
        }
        if (failures.isEmpty()) {
            lastFailure = ""
        } else {
            fail(failures.joinToString(" / "))
        }
    }

    /** 1台で1枚撮る。失敗した理由を返す（空なら成功）。 */
    @SuppressLint("MissingPermission")
    private fun captureOne(app: Context, device: String, facing: Facing): String {
        val manager = app.getSystemService(Context.CAMERA_SERVICE) as? CameraManager
            ?: return app.getString(R.string.photo_fail_no_manager)
        val dir = dirFor(facing)
        if (!SharedStorage.prepare(dir)) return app.getString(R.string.photo_fail_no_dir, dir.toString())

        var camera: CameraDevice? = null
        var session: CameraCaptureSession? = null
        var photoReader: ImageReader? = null
        var settleReader: ImageReader? = null
        try {
            val cameraId = cameraIdFor(manager, facing)
                ?: return app.getString(R.string.photo_fail_not_found)
            val characteristics = manager.getCameraCharacteristics(cameraId)
            val map = characteristics.get(CameraCharacteristics.SCALER_STREAM_CONFIGURATION_MAP)
                ?: return app.getString(R.string.photo_fail_sizes_unknown)
            val available = map.getOutputSizes(ImageFormat.JPEG)?.toList().orEmpty()
            val size = chooseSize(app, facing, available)
                ?: return app.getString(R.string.photo_fail_no_size)

            camera = openCamera(app, manager, cameraId)

            // 届いた写真（ByteArray）と、撮影そのものの失敗（文字列）の
            // どちらか先に来たほうを受ける。失敗を受けられないと、
            // 撮れなかったときに待ちの上限までエラーも出ずに止まることになる。
            val outcomes = ArrayBlockingQueue<Any>(2)
            photoReader = ImageReader.newInstance(size.width, size.height, ImageFormat.JPEG, 1)
            photoReader.setOnImageAvailableListener({ reader ->
                val image = reader.acquireLatestImage() ?: return@setOnImageAvailableListener
                try {
                    val buffer = image.planes[0].buffer
                    val bytes = ByteArray(buffer.remaining())
                    buffer.get(bytes)
                    outcomes.offer(bytes)
                } finally {
                    image.close()
                }
            }, callbackHandler())

            // 露出を落ち着かせるためだけの小さな出力。中身は読まずに捨てる。
            // **届いた画像を閉じ続けること。** 溜めると次が来なくなり、
            // 露出がいつまでも収束しない。
            settleReader = ImageReader.newInstance(
                SETTLE_SIZE.width, SETTLE_SIZE.height, ImageFormat.YUV_420_888, SETTLE_BUFFERS,
            )
            settleReader.setOnImageAvailableListener({ reader ->
                reader.acquireLatestImage()?.close()
            }, callbackHandler())

            session = createSession(app, camera, listOf(photoReader.surface, settleReader.surface))
            settleExposure(camera, session, settleReader.surface, characteristics)

            // 撮影時刻は要求を出した時点。IDF がこれを記録時刻にする。
            val capturedAt = System.currentTimeMillis()
            session.capture(
                stillRequest(app, camera, photoReader.surface, characteristics, facing),
                object : CameraCaptureSession.CaptureCallback() {
                    override fun onCaptureFailed(
                        session: CameraCaptureSession,
                        request: CaptureRequest,
                        failure: CaptureFailure,
                    ) {
                        outcomes.offer(app.getString(R.string.photo_fail_capture, failure.reason))
                    }
                },
                callbackHandler(),
            )

            return when (val outcome = outcomes.poll(IMAGE_WAIT_MS, TimeUnit.MILLISECONDS)) {
                null -> app.getString(R.string.photo_fail_timeout)
                is ByteArray -> save(app, outcome, dir, device, capturedAt)
                else -> outcome.toString()
            }
        } catch (e: Exception) {
            return e.message ?: e.javaClass.simpleName
        } finally {
            // 使用中のままにすると、次の撮影も、他のアプリのカメラも開けなくなる。
            runCatching { session?.close() }
            runCatching { camera?.close() }
            runCatching { photoReader?.close() }
            runCatching { settleReader?.close() }
        }
    }

    /** 設定で選ばれた大きさ。無ければデフォルトに近いものを代わりに使う。 */
    private fun chooseSize(app: Context, facing: Facing, available: List<Size>): Size? {
        val config = Config(app)
        val saved = parseSize(
            when (facing) {
                Facing.REAR -> config.unlockPhotoRearSize
                Facing.FRONT -> config.unlockPhotoFrontSize
            }
        )
        if (saved != null && available.any { it.width == saved.width && it.height == saved.height }) {
            return saved
        }
        val chosen = pickSize(available, saved ?: DEFAULT_SIZE) ?: return null
        if (saved != null) {
            // 端末の一覧から消えた（別の端末の設定が持ち込まれた、など）。
            // 撮るのをやめるのではなく、近いもので代わりに撮る。
            Log.w(TAG, "${facing.name}: 選ばれた大きさ $saved は使えないので $chosen にする")
        }
        return chosen
    }

    private fun cameraIdFor(manager: CameraManager, facing: Facing): String? {
        val wanted = when (facing) {
            Facing.REAR -> CameraCharacteristics.LENS_FACING_BACK
            Facing.FRONT -> CameraCharacteristics.LENS_FACING_FRONT
        }
        return manager.cameraIdList.firstOrNull { id ->
            manager.getCameraCharacteristics(id).get(CameraCharacteristics.LENS_FACING) == wanted
        }
    }

    private fun dirFor(facing: Facing): File = when (facing) {
        Facing.REAR -> SharedStorage.tpulRearDir
        Facing.FRONT -> SharedStorage.tpulFrontDir
    }

    @SuppressLint("MissingPermission")
    private fun openCamera(app: Context, manager: CameraManager, cameraId: String): CameraDevice {
        val opened = CountDownLatch(1)
        val holder = AtomicReference<CameraDevice?>(null)
        val error = AtomicReference("")
        manager.openCamera(
            cameraId,
            object : CameraDevice.StateCallback() {
                override fun onOpened(camera: CameraDevice) {
                    holder.set(camera)
                    opened.countDown()
                }

                override fun onDisconnected(camera: CameraDevice) {
                    camera.close()
                    error.set(app.getString(R.string.photo_fail_disconnected))
                    opened.countDown()
                }

                override fun onError(camera: CameraDevice, errorCode: Int) {
                    camera.close()
                    error.set(app.getString(R.string.photo_fail_open_error, errorCode))
                    opened.countDown()
                }
            },
            callbackHandler(),
        )
        if (!opened.await(OPEN_WAIT_MS, TimeUnit.MILLISECONDS)) {
            throw PhotoError(app.getString(R.string.photo_fail_open_timeout))
        }
        return holder.get()
            ?: throw PhotoError(error.get().ifEmpty { app.getString(R.string.photo_fail_open) })
    }

    @Suppress("DEPRECATION")
    private fun createSession(
        app: Context,
        camera: CameraDevice,
        surfaces: List<Surface>,
    ): CameraCaptureSession {
        val configured = CountDownLatch(1)
        val holder = AtomicReference<CameraCaptureSession?>(null)
        // SessionConfiguration を使う新しい書き方にはしない。minSdk 26 では
        // こちらしか無く、分けて書くほどの違いが無い。
        camera.createCaptureSession(
            surfaces,
            object : CameraCaptureSession.StateCallback() {
                override fun onConfigured(session: CameraCaptureSession) {
                    holder.set(session)
                    configured.countDown()
                }

                override fun onConfigureFailed(session: CameraCaptureSession) {
                    configured.countDown()
                }
            },
            callbackHandler(),
        )
        if (!configured.await(SESSION_WAIT_MS, TimeUnit.MILLISECONDS)) {
            throw PhotoError(app.getString(R.string.photo_fail_session_timeout))
        }
        return holder.get() ?: throw PhotoError(app.getString(R.string.photo_fail_session))
    }

    /**
     * 露出が落ち着くのを待つ。
     *
     * 開いた直後の1枚目は真っ暗か真っ白になる。小さな出力へ数枚撮って、
     * 自動露出が収束するまで待つ。収束を伝えてこない端末もあるので、
     * [SETTLE_MAX_MS] で打ち切って撮る（暗い1枚でも、撮れた事実のほうを残す）。
     */
    private fun settleExposure(
        camera: CameraDevice,
        session: CameraCaptureSession,
        settleSurface: Surface,
        characteristics: CameraCharacteristics,
    ) {
        val builder = camera.createCaptureRequest(CameraDevice.TEMPLATE_PREVIEW).apply {
            addTarget(settleSurface)
            set(CaptureRequest.CONTROL_MODE, CameraMetadata.CONTROL_MODE_AUTO)
            set(CaptureRequest.CONTROL_AE_MODE, CameraMetadata.CONTROL_AE_MODE_ON)
            if (supportsContinuousFocus(characteristics)) {
                set(
                    CaptureRequest.CONTROL_AF_MODE,
                    CameraMetadata.CONTROL_AF_MODE_CONTINUOUS_PICTURE,
                )
            }
        }

        val settled = CountDownLatch(1)
        session.setRepeatingRequest(
            builder.build(),
            object : CameraCaptureSession.CaptureCallback() {
                private var frames = 0

                override fun onCaptureCompleted(
                    session: CameraCaptureSession,
                    request: CaptureRequest,
                    result: TotalCaptureResult,
                ) {
                    frames++
                    val state = result.get(CaptureResult.CONTROL_AE_STATE)
                    val converged = state == null ||
                        state == CaptureResult.CONTROL_AE_STATE_CONVERGED ||
                        state == CaptureResult.CONTROL_AE_STATE_FLASH_REQUIRED
                    if (converged && frames >= SETTLE_MIN_FRAMES) settled.countDown()
                }
            },
            callbackHandler(),
        )

        if (!settled.await(SETTLE_MAX_MS, TimeUnit.MILLISECONDS)) {
            Log.i(TAG, "露出が落ち着く前に撮る（暗い写真になることがある）")
        }
        runCatching { session.stopRepeating() }
    }

    private fun supportsContinuousFocus(characteristics: CameraCharacteristics): Boolean =
        characteristics.get(CameraCharacteristics.CONTROL_AF_AVAILABLE_MODES)
            ?.contains(CameraMetadata.CONTROL_AF_MODE_CONTINUOUS_PICTURE) == true

    /**
     * 1枚撮るための要求を組み立てる。
     *
     * **フラッシュは焚かない**（[CameraMetadata.CONTROL_AE_MODE_ON] を指定する）。
     * ロック解除のたびに光るのは、記録のためにしても邪魔が大きい。
     */
    private fun stillRequest(
        app: Context,
        camera: CameraDevice,
        photoSurface: Surface,
        characteristics: CameraCharacteristics,
        facing: Facing,
    ): CaptureRequest = camera.createCaptureRequest(CameraDevice.TEMPLATE_STILL_CAPTURE).apply {
        addTarget(photoSurface)
        set(CaptureRequest.CONTROL_AE_MODE, CameraMetadata.CONTROL_AE_MODE_ON)
        set(CaptureRequest.JPEG_QUALITY, JPEG_QUALITY)
        set(CaptureRequest.JPEG_ORIENTATION, jpegOrientation(app, characteristics, facing))
    }.build()

    /**
     * 写真の向き（Exif に入る角度）。
     *
     * センサーの向きは端末ごとに違う。画面の回転は「描画を自然な向きから
     * どれだけ回したか」で、端末を回した向きとは逆回りになるので直してから使う。
     * 前面カメラは左右が反転するので、端末の向きの符号を反転させる
     * （[CaptureRequest.JPEG_ORIENTATION] の説明にある式）。
     */
    private fun jpegOrientation(
        app: Context,
        characteristics: CameraCharacteristics,
        facing: Facing,
    ): Int {
        val sensor = characteristics.get(CameraCharacteristics.SENSOR_ORIENTATION) ?: 0
        val screen = when (displayRotation(app)) {
            Surface.ROTATION_90 -> 90
            Surface.ROTATION_180 -> 180
            Surface.ROTATION_270 -> 270
            else -> 0
        }
        var device = (360 - screen) % 360
        if (facing == Facing.FRONT) device = -device
        return (sensor + device + 360) % 360
    }

    /**
     * 画面の回転。
     *
     * `Context.getDisplay()` は使えない。常駐やレシーバが持つのは画面に
     * 結びついていない Context なので、その場で例外になる。
     */
    private fun displayRotation(app: Context): Int {
        val manager = app.getSystemService(Context.DISPLAY_SERVICE) as? DisplayManager
            ?: return Surface.ROTATION_0
        return manager.getDisplay(Display.DEFAULT_DISPLAY)?.rotation ?: Surface.ROTATION_0
    }

    /**
     * 保存先へ出す。失敗した理由を返す（空なら成功）。
     *
     * 書きかけを同期スクリプトに転送されないよう、一時名で書いてから rename する。
     * mtime は rename より先に合わせる（IDF が mtime を記録時刻にする）。
     */
    private fun save(
        app: Context,
        bytes: ByteArray,
        dir: File,
        device: String,
        capturedAt: Long,
    ): String {
        val (destination, temporary) = destinationFor(dir, device, capturedAt)
        return try {
            temporary.outputStream().use { out ->
                out.write(bytes)
                out.fd.sync()
            }
            if (!temporary.setLastModified(capturedAt)) {
                Log.w(TAG, "撮影時刻を mtime に反映できなかった: ${temporary.name}")
            }
            if (!temporary.renameTo(destination)) {
                temporary.delete()
                return app.getString(R.string.photo_fail_rename, temporary.name)
            }
            Log.i(TAG, "写真を保存した: ${destination.name} (${destination.length()} bytes)")
            ""
        } catch (e: Exception) {
            temporary.delete()
            app.getString(R.string.photo_fail_save, e.message.toString())
        }
    }

    /**
     * 保存先での名前（最終名と一時名）を決める。**既にある名前は避ける。**
     *
     * renameTo は行き先が既にあると**警告なしに上書きする。** 最短間隔が 0 なら
     * 同じ秒のうちに二度解除できるし、時計が巻き戻れば時刻も重なる。重なった先が
     * まだ転送されていない写真なら、それが消える（[AudioRecorder] と同じ防ぎ方）。
     *
     * 例: <端末名>_2026-08-23_12-00-00.jpg、重なったら <端末名>_2026-08-23_12-00-00-2.jpg
     */
    private fun destinationFor(dir: File, device: String, capturedAt: Long): Pair<File, File> {
        val stamp = SimpleDateFormat("yyyy-MM-dd_HH-mm-ss", Locale.US).format(Date(capturedAt))
        val base = "${device}_$stamp"
        var number = 1
        var destination: File
        var temporary: File
        do {
            val name = if (number == 1) "$base.jpg" else "$base-$number.jpg"
            destination = File(dir, name)
            temporary = File(dir, "$name.tmp")
            number++
        } while (destination.exists() || temporary.exists())
        return destination to temporary
    }

    private fun fail(message: String) {
        lastFailure = message
        Log.w(TAG, "写真を撮れなかった: $message")
    }

    private fun refuse(app: Context, messageRes: Int, source: Source): Reply {
        val message = app.getString(messageRes)
        Log.i(TAG, message)
        if (source == Source.EXTERNAL) toast(app, message)
        return Reply(false, message)
    }

    private fun accept(app: Context, messageRes: Int, source: Source): Reply {
        val message = app.getString(messageRes)
        if (source == Source.EXTERNAL) toast(app, message)
        return Reply(true, message)
    }

    /**
     * 結果をトーストで見せる。外部から操作したときは画面に何も出ないので、
     * 撮ったのか断られたのかを知る手段がこれしかない（[ManualRecording] と同じ）。
     */
    private fun toast(app: Context, message: String) {
        mainHandler.post { Toast.makeText(app, message, Toast.LENGTH_SHORT).show() }
    }

    /** 撮影の途中で諦める理由。[captureOne] が文言にして返す。 */
    private class PhotoError(message: String) : Exception(message)

    private const val TAG = "AutologCamera"
    private const val THREAD_NAME = "AutologCamera"
    private const val CALLBACK_THREAD_NAME = "AutologCameraCb"

    /**
     * 設定が無いときに選ぶ大きさ。
     *
     * 端末が同じ大きさを返すとは限らないので、これに最も近いものを選ぶ
     * （[pickSize]）。縦横が入れ替わった 1280x1920 も同じものとして扱う。
     */
    private val DEFAULT_SIZE = Size(1920, 1280)

    /** JPEG の品質。設定にはしない。選ぶのは大きさのほう。 */
    private const val JPEG_QUALITY: Byte = 95

    /** 露出を落ち着かせるための出力。中身は使わないので小さくする。 */
    private val SETTLE_SIZE = Size(640, 480)
    private const val SETTLE_BUFFERS = 2

    /** 露出が落ち着いたと見なすのに必要な枚数。 */
    private const val SETTLE_MIN_FRAMES = 4

    /** 露出を待つ上限。これを過ぎたら、暗くても撮る。 */
    private const val SETTLE_MAX_MS = 1_500L

    /** カメラが開くのを待つ上限。 */
    private const val OPEN_WAIT_MS = 5_000L

    /** 撮影の準備を待つ上限。 */
    private const val SESSION_WAIT_MS = 5_000L

    /** 撮った写真が届くのを待つ上限。 */
    private const val IMAGE_WAIT_MS = 5_000L
}
