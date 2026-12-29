package com.mt3hr.gkill_autolog

// 編集前に読む: .claude/skills/autolog-android/SKILL.md（この領域で必ず守る条件の定義元）

import android.app.ActivityManager
import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.Context
import android.content.Intent
import android.content.pm.ServiceInfo
import android.os.Build
import android.os.Handler
import android.os.IBinder
import android.os.Looper
import android.util.Log
import androidx.core.content.ContextCompat
import com.mt3hr.gkill_autolog.collect.AppUsageCollector
import com.mt3hr.gkill_autolog.collect.AudioCollector
import com.mt3hr.gkill_autolog.collect.CameraCapture
import com.mt3hr.gkill_autolog.collect.ChromeHistoryCollector
import com.mt3hr.gkill_autolog.collect.MediaCollector
import com.mt3hr.gkill_autolog.collect.ScreenshotCollector
import com.mt3hr.gkill_autolog.collect.LocationCollector
import com.mt3hr.gkill_autolog.collect.SystemEventCollector
import com.mt3hr.gkill_autolog.export.ExportWorker
import com.mt3hr.gkill_autolog.export.GpxWriter
import com.mt3hr.gkill_autolog.export.JsonlExporter
import com.mt3hr.gkill_autolog.model.Event
import com.mt3hr.gkill_autolog.model.EventType
import com.mt3hr.gkill_autolog.model.SessionAction
import com.mt3hr.gkill_autolog.store.EventStore
import com.mt3hr.gkill_autolog.store.GpsPointStore
import com.mt3hr.gkill_autolog.sync.GkillSync
import org.json.JSONObject
import java.util.concurrent.ExecutorService
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean

/**
 * 常駐して各収集を動かすフォアグラウンドサービス。
 *
 * 通知の収集だけは NotificationListenerService が独立して動くため、ここには含まれない。
 */
class AutologService : Service() {

    private val store: EventStore by lazy { EventStore(applicationContext) }

    /**
     * 位置情報の保存先。サービスで1つだけ開いて使い回す。
     *
     * 呼ぶたびに開くと、SQLite のハンドルが閉じられないまま増えていく。
     */
    private val gpsStore: GpsPointStore by lazy { GpsPointStore(applicationContext) }

    private val handler = Handler(Looper.getMainLooper())

    /**
     * 書き出しと撮影のスレッド。
     * 共有ストレージへの書き出しや su 越しの読み取りは長引くことがあるので、
     * メインスレッドのタイマーで動かしている収集を止めないよう、別のスレッドで行う。
     * (イベントの SQLite への追記は端末内で軽いためメインスレッドのまま行っている)
     */
    private val ioExecutor: ExecutorService = Executors.newSingleThreadExecutor()

    /** 直前に書き出した時刻。 */
    private var lastExportAt: Long = 0

    /** 直前に GPX を書いた時刻。 */
    private var lastGpxWriteAt: Long = 0

    /** 書き出し中かどうか。前の書き出しが終わる前に次を積まないようにする。 */
    private val exporting = AtomicBoolean(false)

    /** Chrome 履歴を読んでいる最中かどうか。su が遅くても積み上げないようにする。 */
    private val chromeCollecting = AtomicBoolean(false)

    /** 直前に Chrome 履歴を読んだ時刻。 */
    private var lastChromeCollectAt: Long = 0

    /** 直前にアプリ利用を読んだ時刻。 */
    private var lastAppUsageCollectAt: Long = 0

    /** 直前に再生を見に行った時刻。 */
    private var lastMediaCollectAt: Long = 0

    /**
     * 収集ループが動いているか。
     *
     * ACTION_RELOAD_SETTINGS の Intent は「動いているサービスの設定を入れ替える」
     * つもりのものだが、届く直前にサービスが終了していると、この Intent で
     * サービスが**新規に**生成される。そのとき設定の入れ替えだけで戻ると、
     * tick も ExportWorker も始まらない「何も収集しない常駐」ができてしまう。
     * 動いていない状態で受けたら、普通の開始として扱うためのフラグ。
     */
    private var collecting = false

    private lateinit var systemEvents: SystemEventCollector
    private lateinit var appUsage: AppUsageCollector
    private lateinit var media: MediaCollector
    private lateinit var chromeHistory: ChromeHistoryCollector
    private lateinit var screenshots: ScreenshotCollector
    private lateinit var location: LocationCollector
    private lateinit var audio: AudioCollector

    private val tick = object : Runnable {
        override fun run() {
            try {
                collectOnce()
            } catch (e: Exception) {
                // 1つの収集が失敗しても常駐は続ける。
                Log.e(TAG, "収集中にエラーが起きた", e)
            }
            handler.postDelayed(this, TICK_INTERVAL_MS)
        }
    }

    override fun onCreate() {
        super.onCreate()
        // 収集を始める前に端末名を確定させる。
        // 書き出す生ログにこの名前が入るので、後から直すのが面倒になる。
        Config(applicationContext).syncDeviceFromSharedConfig()

        // ロック解除は SystemEventCollector が受けている。撮影のために
        // 別のレシーバを足さず、観測した時点を教えてもらう。
        systemEvents = SystemEventCollector(applicationContext, store) { at -> onUserPresent(at) }
        appUsage = AppUsageCollector(applicationContext, store)
        media = MediaCollector(applicationContext, store)
        chromeHistory = ChromeHistoryCollector(applicationContext, store)
        screenshots = ScreenshotCollector(applicationContext, Config(applicationContext))
        location = LocationCollector(applicationContext, gpsStore)
        audio = AudioCollector(applicationContext, Config(applicationContext))
    }

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        val action = intent?.action

        // 既に収集しているところへ届いた action なしの開始は、何もせずに戻る。
        //
        // 再起動の直後は、画面（Tasker が起動時に開いたもの）からの開始と
        // BootReceiver からの開始が前後して届く。後から来たほうで collector_start を
        // 記録し直して各収集を始め直すと、取り込み側がそこを観測の切れ目とみなし、
        // 利用セッションが割れる。
        //
        // ここでは startForeground も呼び直さない。既にフォアグラウンドで動いているサービスへの
        // startForegroundService は、改めての startForeground を求めない
        // （ActiveServices が "Service already foreground; no new timeout" として扱う）。
        // 呼び直すと、背景から届いた開始ではマイクを宣言し直せず、
        // 画面から使い始めたばかりのマイクを解放してしまう。
        if (collecting && action != ACTION_RELOAD_SETTINGS && action != ACTION_START_RECORDING) {
            return START_STICKY
        }

        if (!startForegroundCompat(forRecording = action == ACTION_START_RECORDING)) {
            // 常駐を始められなければ収集はできない。異常終了させずに終える。
            stopSelf()
            return START_NOT_STICKY
        }

        // 設定が変わっただけのとき、画面から録音を始めただけのときは、
        // 収集開始として記録し直さない。
        // ただし収集ループがまだ動いていない (この Intent でサービスが新規に
        // 生成された) 場合は、普通の開始として扱う。設定の入れ替えだけで戻ると、
        // 何も収集しないフォアグラウンドサービスが残り続ける。
        if (collecting) {
            if (action == ACTION_RELOAD_SETTINGS) {
                location.restart()
                systemEvents.applySettings()
            }
            if (action == ACTION_START_RECORDING) {
                ManualRecording.start(applicationContext, ManualRecording.Source.APP)
            }
            return START_STICKY
        }

        store.put(
            Event.instant(
                EventType.SESSION, System.currentTimeMillis(),
                JSONObject().put("action", SessionAction.COLLECTOR_START)
            )
        )

        systemEvents.start()
        location.start()
        ExportWorker.schedule(applicationContext)

        handler.removeCallbacks(tick)
        handler.post(tick)
        collecting = true

        // 画面の録音ボタンで起動された回は、マイクつきの常駐を始めたところで録音を始める。
        if (action == ACTION_START_RECORDING) {
            ManualRecording.start(applicationContext, ManualRecording.Source.APP)
        }

        // 強制終了されても再開させる。
        return START_STICKY
    }

    override fun onDestroy() {
        handler.removeCallbacks(tick)
        collecting = false
        micForegroundActive = false
        cameraForegroundActive = false
        systemEvents.stop()
        location.stop()
        // 録りかけがあれば確定させる。停止そのものは録音スレッドで行われるので、
        // ここでは待たない（メインスレッドなので長く止めると ANR になる）。
        // 手動録音もここで終える。マイクを持っているのはこの常駐なので、録り続けられない。
        audio.stop()
        ManualRecording.abandon(applicationContext, R.string.recording_abandoned_service)
        media.flush()

        // 溜まっている点を書き残さない。
        // onDestroy はメインスレッドなので、ファイル入出力は別スレッドに渡して短く待つ。
        ioExecutor.execute { runCatching { GpxWriter(gpsStore).writeAll() } }
        ioExecutor.shutdown()
        runCatching { ioExecutor.awaitTermination(SHUTDOWN_WAIT_MS, TimeUnit.MILLISECONDS) }
        runCatching { gpsStore.close() }

        store.put(
            Event.instant(
                EventType.SESSION, System.currentTimeMillis(),
                JSONObject().put("action", SessionAction.COLLECTOR_STOP)
            )
        )
        super.onDestroy()
    }

    override fun onBind(intent: Intent?): IBinder? = null

    /**
     * ロック解除を観測したときに、設定が入っていれば写真を撮る。
     *
     * 撮影そのものは [CameraCapture] が自分のスレッドで行う。ここはメインスレッド
     * （ブロードキャストの受け取り）なので、待たずに積むだけにする。
     *
     * **カメラを使用中にできていない間は撮らない。** 再起動の直後はカメラ種別を
     * 宣言できておらず、ここから使い始め直すこともできない（アプリを一度開くと戻る）。
     *
     * 最短間隔は、前に撮れた時刻からの差で見る。間隔を空けたぶんを
     * 後から撮り直すことはしない（撮れなかった時刻の写真をでっち上げない）。
     */
    private fun onUserPresent(at: Long) {
        val config = Config(applicationContext)
        if (!config.captureUnlockPhoto) return
        if (!cameraForegroundActive) {
            Log.i(TAG, "カメラを使用中にできていないので撮らない（アプリを開くと戻る）")
            return
        }

        val minIntervalMs = config.unlockPhotoMinIntervalMinutes * MINUTE_MS
        val last = config.unlockPhotoLastCapturedAt
        if (minIntervalMs > 0 && last != 0L && at - last < minIntervalMs) {
            Log.i(TAG, "前の撮影から最短間隔が空いていないので撮らない")
            return
        }

        CameraCapture.capture(applicationContext, CameraCapture.Source.UNLOCK)
    }

    private fun collectOnce() {
        val now = System.currentTimeMillis()
        val config = Config(applicationContext)

        // 見に行く間隔は設定で決まる。デフォルトは収集ループの周期と同じ（5秒）で、
        // そのときは毎回通る。長くすると電池を使わなくなるが、
        // 再生は積み上げの粒度そのものなので、そのぶん時間が粗くなる。
        if (now - lastAppUsageCollectAt >= config.appUsageIntervalSeconds * SECOND_MS) {
            lastAppUsageCollectAt = now
            appUsage.collect(now)
        }
        if (now - lastMediaCollectAt >= config.mediaPlayIntervalSeconds * SECOND_MS) {
            lastMediaCollectAt = now
            media.collect(now)
        }

        // Chrome の履歴は root コマンドの実行と履歴DBのコピーを伴うので、
        // 撮影と同じくメインスレッドでは行わない。su の許可待ちで固まると ANR になる。
        // 履歴は溜まってから読めるので、tick ごとには行わない。
        if (config.readChromeHistory &&
            now - lastChromeCollectAt >= config.chromeHistoryIntervalSeconds * SECOND_MS &&
            chromeCollecting.compareAndSet(false, true)
        ) {
            lastChromeCollectAt = now
            // 前面表示を確認できた区間だけを渡す。スナップショットを取ってから渡す。
            val ranges = appUsage.recentChromeForegroundRanges()
            ioExecutor.execute {
                try {
                    chromeHistory.collect(ranges, now)
                } finally {
                    chromeCollecting.set(false)
                }
            }
        }

        // 撮影は root コマンドの実行を伴うのでメインスレッドでは行わない。
        ioExecutor.execute { screenshots.captureIfDue(now) }

        // 録音は ioExecutor に載せない。数分かかるので、そこを塞ぐと
        // 書き出し・GPX・撮影・Chrome 履歴まで全部止まる。
        // AudioCollector は自分のスレッドを持っていて、ここでは区切りを見るだけ。
        //
        // マイクつきの常駐を始められていない間は録らない。使用中にできていないマイクから
        // 録っても無音になるだけで、録れなかった時間の音を作ることになる。
        // 途中でマイクを解放したときは、録りかけをそこで確定させる
        // （観測はそこで終わったので、開いたまま捨てない）。手動録音も同じ。
        if (micForegroundActive) {
            audio.recordIfDue(now)
        } else {
            audio.stop()
            ManualRecording.abandon(applicationContext, R.string.recording_abandoned_microphone)
        }

        writeGpxIfDue(now)
        exportIfDue(now)
        // gkill への書き込み。何分もかかることがあるので ioExecutor には載せず、専用のスレッドで行う。
        // ここでは時期が来ているかを見るだけ。
        GkillSync.syncIfDue(applicationContext, now)
    }

    /**
     * 溜まった位置情報を GPX として書き出す。
     *
     * 生ログの書き出しとは別にしてある。GPX は日付をまたぐと別ファイルになるので、
     * 1時間おきだと日付が変わった直後の点をしばらく書き残してしまう。
     */
    private fun writeGpxIfDue(now: Long) {
        if (!Config(applicationContext).recordLocation) return
        if (now - lastGpxWriteAt < GPX_WRITE_INTERVAL_MS) return

        lastGpxWriteAt = now

        // 開始したときに無効だった provider を、ここで受け取り始める。
        // 機内モードを解除したあとなどに、受け取れないままにならないようにする。
        location.ensureSubscribed()

        ioExecutor.execute {
            try {
                GpxWriter(gpsStore).writeAll()
            } catch (e: Exception) {
                // 書けなかった分は点として残っているので、次回やり直す。
                Log.i(TAG, "GPX を書けなかった。次回やり直す: ${e.message}")
            }
        }
    }

    /**
     * 溜まった生ログを書き出す。
     *
     * 書き出した先を読んで gkill へ入れるのは autolog の役目
     * （同梱のもの = [GkillSync]、または Termux のもの）。
     *
     * WorkManager の周期タスクは最初の実行まで最大15分待たされるうえ、
     * 端末の状態によっては後回しにされる。常駐しているのだから、
     * サービス自身が定期的に書き出すほうが確実で速い。
     * WorkManager 側はサービスが動いていないときの保険として残してある。
     */
    private fun exportIfDue(now: Long) {
        val intervalMs = Config(applicationContext).exportIntervalMinutes * MINUTE_MS
        if (now - lastExportAt < intervalMs) return
        if (!exporting.compareAndSet(false, true)) return

        lastExportAt = now
        ioExecutor.execute {
            try {
                val exported = JsonlExporter(applicationContext).export()
                if (exported > 0) {
                    Log.i(TAG, "$exported 件を書き出した")
                }
            } catch (e: Exception) {
                // 書き出せなかった分は端末に残る。次回やり直す。
                Log.i(TAG, "書き出せなかった。次回やり直す: ${e.message}")
            } finally {
                exporting.set(false)
            }
        }
    }

    /**
     * 常駐に入る。入れたかどうかを返す。
     *
     * **位置情報の種別は、実際に使えるときだけ宣言する。**
     * Android 14 以降、`location` を含むフォアグラウンドサービスは
     * 開始する時点で位置情報の権限を持っていないと SecurityException になる。
     * マニフェストに書いてあるだけで検査されるので、位置情報を使わない設定でも
     * 権限が無ければ収集そのものが始められなくなってしまう。
     *
     * 実際、これで「収集を開始」を押すとアプリが異常終了した。
     *
     * **マイクの種別は、位置情報と同じようには扱えない。**
     * 位置情報には「常に許可」があるが、マイクにそれに当たる権限は無い。
     * そのため、アプリがバックグラウンドにいる間は権限があっても
     * マイクつきの常駐を*開始できない*（その場で例外になる）。
     * 端末の再起動から始めるときは明示的に禁止されてもいる。
     *
     * 位置情報と同じように単純に足すと、再起動のたびにここが失敗し、
     * 収集そのものが立ち上がらなくなる。マイクだけ失敗を飲み込んで、
     * 残りの種別で入り直す。音声は次にアプリが開かれたときに始まる。
     *
     * **カメラの種別もマイクと同じ扱いにする。** ロック解除時の撮影は
     * カメラ種別の常駐が要るが、こちらも背景からは宣言できず、再起動からは
     * 明示的に禁止されている。マイクと同じように、失敗したらその種別を除いて開始し直す。
     *
     * 望む種別の組を優先順に試し、**最後は特別利用（＋位置情報）だけで必ず入る。**
     * startForegroundService で起動された回は、常駐を始めずに戻ると
     * ForegroundServiceDidNotStartInTimeException で異常終了するため。
     * マイクやカメラを宣言し直せたら残す方が親切だが、そのために常駐へ入る
     * 手続きを飛ばすと、収集そのものも一緒に止まる。
     *
     * 取り除かれるのは、設定を保存した直後にアプリがバックグラウンドへ回ったときなど
     * ごく狭い場合だけ。そのとき録りかけは collectOnce の audio.stop() が
     * 確定させ、次にアプリを開いたときに録音も撮影も戻る。
     *
     * [forRecording] は画面の録音ボタンから起動された回。設定にかかわらずマイクを宣言する。
     */
    private fun startForegroundCompat(forRecording: Boolean = false): Boolean {
        val notification = buildNotification()
        val wantsMicrophone = wantsMicrophoneForegroundService(forRecording)
        val wantsCamera = wantsCameraForegroundService()

        // 種別の指定が要るのは Android 14 以降。それ以前はマニフェストの宣言で動く。
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.UPSIDE_DOWN_CAKE) {
            return try {
                startForeground(NOTIFICATION_ID, notification)
                micForegroundActive = wantsMicrophone
                cameraForegroundActive = wantsCamera
                true
            } catch (e: Exception) {
                Log.e(TAG, "常駐サービスを開始できなかった", e)
                false
            }
        }

        var types = ServiceInfo.FOREGROUND_SERVICE_TYPE_SPECIAL_USE
        if (canUseLocationForegroundService()) {
            types = types or ServiceInfo.FOREGROUND_SERVICE_TYPE_LOCATION
        }

        // 望む組から順に、減らしながら試す。使えた種別だけをフラグに残す。
        val attempts = buildList {
            if (wantsMicrophone && wantsCamera) {
                add(
                    Attempt(
                        types or ServiceInfo.FOREGROUND_SERVICE_TYPE_MICROPHONE or
                            ServiceInfo.FOREGROUND_SERVICE_TYPE_CAMERA,
                        microphone = true, camera = true,
                    )
                )
            }
            if (wantsMicrophone) {
                add(
                    Attempt(
                        types or ServiceInfo.FOREGROUND_SERVICE_TYPE_MICROPHONE,
                        microphone = true, camera = false,
                    )
                )
            }
            if (wantsCamera) {
                add(
                    Attempt(
                        types or ServiceInfo.FOREGROUND_SERVICE_TYPE_CAMERA,
                        microphone = false, camera = true,
                    )
                )
            }
            add(Attempt(types, microphone = false, camera = false))
        }

        for ((index, attempt) in attempts.withIndex()) {
            try {
                startForeground(NOTIFICATION_ID, notification, attempt.types)
                micForegroundActive = attempt.microphone
                cameraForegroundActive = attempt.camera
                return true
            } catch (e: Exception) {
                if (index == attempts.lastIndex) {
                    Log.e(TAG, "常駐サービスを開始できなかった", e)
                    micForegroundActive = false
                    cameraForegroundActive = false
                    return false
                }
                Log.i(TAG, "この種別では常駐を始められなかった。種別を減らして開始し直す: ${e.message}")
            }
        }
        return false
    }

    /** [startForegroundCompat] が試す、種別の組1つ分。 */
    private class Attempt(val types: Int, val microphone: Boolean, val camera: Boolean)

    /**
     * カメラつきの常駐にしたいか。
     *
     * カメラを使う理由があって、かつ権限があるときだけ（マイクと同じ）。
     * 理由は2つ。ロック解除時の撮影がオン、外部からの撮影操作を受け付ける。
     * 外部操作を受け付けるときは、撮っていなくても使用中にしておく。命令はバックグラウンドで届き、
     * そこからはカメラを使い始められないため（[PhotoReceiver]）。
     */
    private fun wantsCameraForegroundService(): Boolean {
        val config = Config(applicationContext)
        if (!config.captureUnlockPhoto && !config.acceptExternalPhotoControl) return false
        return ContextCompat.checkSelfPermission(this, android.Manifest.permission.CAMERA) ==
            android.content.pm.PackageManager.PERMISSION_GRANTED
    }

    /**
     * マイクつきの常駐にしたいか。
     *
     * マイクを使う理由があって、かつ権限があるときだけ。
     * 権限が欠けていると開始に失敗する（位置情報と同じ）。
     *
     * 理由は4つ。定期録音がオン、外部からの録音操作を受け付ける、手動録音の最中、
     * 画面の録音ボタンから起動された回。
     * 外部操作を受け付けるときは、録っていなくても使用中にしておく。命令はバックグラウンドで届き、
     * そこからはマイクを使い始められないため（[RecordingReceiver]）。
     * 手動録音の最中を入れるのは、録音中に設定を保存して設定の入れ替えが来たとき、
     * 定期録音も外部操作もオフだからとマイクを解放して録音を止めないため。
     */
    private fun wantsMicrophoneForegroundService(forRecording: Boolean): Boolean {
        val config = Config(applicationContext)
        val needed = forRecording ||
            config.recordAudio ||
            config.acceptExternalRecordingControl ||
            ManualRecording.isActive
        if (!needed) return false
        return ContextCompat.checkSelfPermission(this, android.Manifest.permission.RECORD_AUDIO) ==
            android.content.pm.PackageManager.PERMISSION_GRANTED
    }

    /**
     * 位置情報つきの常駐にできるか。
     *
     * 設定でオンにしていて、かつ権限があるときだけ。
     * どちらか欠けていると開始に失敗する。
     *
     * 権限の判定は [LocationCollector] と同じものを使う。
     * 別々に書いていたころは、ここが FINE と COARSE のどちらでも通すのに
     * 収集側は FINE だけを見ていたため、COARSE だけ許可した端末で
     * 位置情報つきの常駐を始めるのに何も記録されない、という食い違いが起きていた。
     */
    private fun canUseLocationForegroundService(): Boolean {
        if (!Config(applicationContext).recordLocation) return false
        return LocationCollector.hasLocationPermission(this)
    }

    private fun buildNotification(): Notification {
        val manager = getSystemService(Context.NOTIFICATION_SERVICE) as NotificationManager
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
            manager.createNotificationChannel(
                NotificationChannel(
                    CHANNEL_ID,
                    getString(R.string.service_channel_name),
                    // 常駐通知が目立たないようにする。
                    NotificationManager.IMPORTANCE_MIN
                )
            )
        }

        val openApp = PendingIntent.getActivity(
            this, 0, Intent(this, MainActivity::class.java),
            PendingIntent.FLAG_IMMUTABLE
        )

        return Notification.Builder(this, CHANNEL_ID)
            .setContentTitle(getString(R.string.service_notification_title))
            .setContentText(getString(R.string.service_notification_text))
            .setSmallIcon(android.R.drawable.ic_menu_recent_history)
            .setContentIntent(openApp)
            .setOngoing(true)
            .build()
    }

    companion object {
        private const val TAG = "AutologService"
        private const val CHANNEL_ID = "gkill_autolog_service"
        private const val NOTIFICATION_ID = 1

        /**
         * マイクつきの常駐に入れているか。
         *
         * マイクはバックグラウンドから使い始められないので、一度使い始めたら録音していない間も
         * 持ち続ける。持てていない間は録らない（無音のファイルをでっち上げないため）。
         *
         * 設定画面が「音声が動いているか」を出すのと、
         * 使い始め直す必要があるかを判断するのに読む。設定画面もサービスも同じプロセスにある。
         */
        @Volatile
        private var micForegroundActive = false

        /** マイクつきの常駐に入れているか。設定画面から読む。 */
        fun isMicrophoneForegroundActive(): Boolean = micForegroundActive

        /**
         * カメラつきの常駐に入れているか。
         *
         * マイクと同じ理由で持つ。カメラはバックグラウンドから使い始められないので、
         * 一度使い始めたら撮っていない間も持ち続ける。持てていない間は撮らない
         * （撮れなかった時刻の写真をでっち上げないため）。
         */
        @Volatile
        private var cameraForegroundActive = false

        /** カメラつきの常駐を始められているか。設定画面と撮影の入口から読む。 */
        fun isCameraForegroundActive(): Boolean = cameraForegroundActive

        /**
         * 収集ループの周期。
         *
         * 何かを見に行く間隔の下限でもある。設定で決める各間隔は、
         * この周期のうえで「そろそろか」を見るだけなので、これより
         * 細かくはならない。周期そのものを設定にはしない。
         * 長くすると撮影や録音の区切りをまたいで見落とす。
         */
        private const val TICK_INTERVAL_MS = 5_000L

        private const val SECOND_MS = 1_000L
        private const val MINUTE_MS = 60 * SECOND_MS

        /**
         * GPX を書き出す間隔。
         *
         * 生ログより短くしてある。日付をまたぐとファイルが変わるので、
         * 間隔が長いと日付が変わった直後の点をしばらく書き残すことになる。
         */
        private const val GPX_WRITE_INTERVAL_MS = 60 * 1000L

        /** 停止時に、書き残しの GPX を待つ時間。長く待つと ANR になる。 */
        private const val SHUTDOWN_WAIT_MS = 2_000L

        /** 設定が変わったことをサービスへ伝える Intent の action。 */
        private const val ACTION_RELOAD_SETTINGS = "com.mt3hr.gkill_autolog.RELOAD_SETTINGS"

        /**
         * 画面の録音ボタンから、マイクを使用中にしてから手動録音を始めさせる Intent の action。
         * サービスは外へ出していないので、自分の画面からしか届かない。
         */
        private const val ACTION_START_RECORDING = "com.mt3hr.gkill_autolog.START_RECORDING_FROM_APP"

        /** 利用者の操作で収集を始める。以後、再起動しても再開する。 */
        fun start(context: Context) {
            Config(context).collectionEnabled = true
            val intent = Intent(context, AutologService::class.java)
            context.startForegroundService(intent)
        }

        /**
         * 収集が有効なときだけ始める。再起動・アプリ更新からの再開用。
         * 利用者が止めたものを勝手に再開しない。
         */
        fun startIfEnabled(context: Context) {
            if (!Config(context).collectionEnabled) return
            context.startForegroundService(Intent(context, AutologService::class.java))
        }

        /** 利用者の操作で収集を止める。通知の収集と再起動後の自動開始も止まる。 */
        fun stop(context: Context) {
            Config(context).collectionEnabled = false
            context.stopService(Intent(context, AutologService::class.java))
            ExportWorker.cancel(context)
        }

        /**
         * 設定の変更を反映させる。
         *
         * 位置情報の記録間隔は受け取りを始めるときに渡すので、
         * 変えたら受け取りを始め直さないと反映されない。
         * サービスが動いていなければ何も起きない。
         */
        fun reloadSettings(context: Context) {
            if (!isRunning(context)) return
            val intent = Intent(context, AutologService::class.java)
                .setAction(ACTION_RELOAD_SETTINGS)
            context.startForegroundService(intent)
        }

        /**
         * マイクを使用中にしてから手動録音を始める。**画面が前に出ているときだけ呼ぶこと。**
         *
         * 常駐がまだマイクを持っていないとき（定期録音も外部操作もオフ、
         * 再起動のあと常駐だけが先に始まった、など）に、画面の録音ボタンから使う。
         * マイクつきの常駐を始められるのは前面から起動したときだけ。
         *
         * 常駐が動いていなければ何もしない。利用者が止めた収集を、録音のついでに始めない。
         */
        fun startRecording(context: Context) {
            if (!isRunning(context)) return
            val intent = Intent(context, AutologService::class.java)
                .setAction(ACTION_START_RECORDING)
            context.startForegroundService(intent)
        }

        /** 常駐が動いているか。 */
        fun isRunning(context: Context): Boolean {
            val manager = context.getSystemService(Context.ACTIVITY_SERVICE) as? ActivityManager
                ?: return false
            @Suppress("DEPRECATION")
            return manager.getRunningServices(Int.MAX_VALUE)
                .any { it.service.className == AutologService::class.java.name }
        }
    }
}
