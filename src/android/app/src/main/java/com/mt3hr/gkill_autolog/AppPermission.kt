package com.mt3hr.gkill_autolog

import android.Manifest
import android.app.AppOpsManager
import android.content.Context
import android.content.pm.PackageManager
import android.os.Build
import android.os.PowerManager
import android.os.Process
import android.provider.Settings
import com.mt3hr.gkill_autolog.sync.SyncSettings

/**
 * 利用者に許可してもらうもの。並びは許可の確認の画面に出す順。
 *
 * [labelRes] は名前、[actionRes] は許可を求めるボタンの文言。
 */
enum class AppPermission(val labelRes: Int, val actionRes: Int) {
    STORAGE(R.string.status_label_storage, R.string.permission_storage),
    USAGE(R.string.status_label_usage, R.string.permission_usage),
    NOTIFICATION(R.string.status_label_notification, R.string.permission_notification),

    /** 位置情報・Bluetooth・通知の表示。ボタン1つでまとめて求める。 */
    LOCATION(R.string.status_label_location, R.string.permission_location),
    BACKGROUND_LOCATION(
        R.string.status_label_background_location, R.string.permission_background_location,
    ),
    MICROPHONE(R.string.status_label_microphone, R.string.permission_microphone),
    CAMERA(R.string.status_label_camera, R.string.permission_camera),
    BATTERY(R.string.status_label_battery, R.string.permission_battery),
    ACCESSIBILITY(R.string.status_label_accessibility, R.string.permission_accessibility);

    fun isGranted(context: Context): Boolean = when (this) {
        STORAGE -> SharedStorage.canWrite()
        USAGE -> hasUsageStats(context)
        NOTIFICATION -> isListed(context, "enabled_notification_listeners")
        LOCATION -> hasLocation(context) && runtimePermissions().drop(1).all { has(context, it) }
        BACKGROUND_LOCATION -> Build.VERSION.SDK_INT < Build.VERSION_CODES.Q ||
            has(context, Manifest.permission.ACCESS_BACKGROUND_LOCATION)
        MICROPHONE -> has(context, Manifest.permission.RECORD_AUDIO)
        CAMERA -> has(context, Manifest.permission.CAMERA)
        BATTERY -> (context.getSystemService(Context.POWER_SERVICE) as? PowerManager)
            ?.isIgnoringBatteryOptimizations(context.packageName) == true
        ACCESSIBILITY -> isListed(context, Settings.Secure.ENABLED_ACCESSIBILITY_SERVICES)
    }

    /** いまの設定で要るか。ホームの「許可が足りない」の案内に使う。 */
    fun isNeeded(context: Context, config: Config): Boolean = when (this) {
        // 生ログはアプリから書き込むなら共有ストレージを通らないが、ファイルはいつも通る。
        STORAGE -> !SyncSettings(context).enabled || config.captureScreenshots ||
            config.recordLocation || config.recordAudio || config.acceptExternalRecordingControl ||
            config.captureUnlockPhoto || config.acceptExternalPhotoControl
        USAGE -> config.collectAppUsage
        // 再生の情報 (MediaSession) を取るのにも、通知へのアクセスが要る。
        NOTIFICATION -> config.collectNotifications || config.collectMediaPlay
        LOCATION -> config.recordLocation || config.collectWifi || config.collectBluetooth
        BACKGROUND_LOCATION -> config.recordLocation
        MICROPHONE -> config.recordAudio || config.acceptExternalRecordingControl
        CAMERA -> config.captureUnlockPhoto || config.acceptExternalPhotoControl
        BATTERY -> true
        // 前面アプリの検出の補助で、無くても記録は続く。
        ACCESSIBILITY -> false
    }

    /** 許可のダイアログで求めるもの。設定画面を開いて許可するものは空。 */
    fun runtimePermissions(): List<String> = when (this) {
        LOCATION -> buildList {
            add(Manifest.permission.ACCESS_FINE_LOCATION)
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
                add(Manifest.permission.BLUETOOTH_CONNECT)
            }
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
                add(Manifest.permission.POST_NOTIFICATIONS)
            }
        }
        MICROPHONE -> listOf(Manifest.permission.RECORD_AUDIO)
        CAMERA -> listOf(Manifest.permission.CAMERA)
        else -> emptyList()
    }

    private fun has(context: Context, permission: String): Boolean =
        context.checkSelfPermission(permission) == PackageManager.PERMISSION_GRANTED

    // LocationCollector の判定 (FINE または COARSE) と揃える。
    // FINE だけを見ると、COARSE のみ許可した端末で「未許可」と表示され続けるのに
    // 収集は動く、というちぐはぐな状態になる。
    private fun hasLocation(context: Context): Boolean =
        has(context, Manifest.permission.ACCESS_FINE_LOCATION) ||
            has(context, Manifest.permission.ACCESS_COARSE_LOCATION)

    private fun isListed(context: Context, setting: String): Boolean =
        Settings.Secure.getString(context.contentResolver, setting)
            ?.contains(context.packageName) == true

    /**
     * 使用状況へのアクセスは通常の権限ではなく AppOps で確認する。
     * 確認用の API はいずれも deprecated だが、これ以外に判定する手段が無い。
     */
    @Suppress("DEPRECATION")
    private fun hasUsageStats(context: Context): Boolean {
        val appOps = context.getSystemService(Context.APP_OPS_SERVICE) as? AppOpsManager
            ?: return false
        val mode = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
            appOps.unsafeCheckOpNoThrow(
                AppOpsManager.OPSTR_GET_USAGE_STATS, Process.myUid(), context.packageName,
            )
        } else {
            appOps.checkOpNoThrow(
                AppOpsManager.OPSTR_GET_USAGE_STATS, Process.myUid(), context.packageName,
            )
        }
        return mode == AppOpsManager.MODE_ALLOWED
    }

    companion object {
        /** いまの設定で要るのに、まだ許可されていないもの。 */
        fun missing(context: Context, config: Config): List<AppPermission> =
            entries.filter { it.isNeeded(context, config) && !it.isGranted(context) }
    }
}
