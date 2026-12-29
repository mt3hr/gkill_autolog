package com.mt3hr.gkill_autolog

import android.annotation.SuppressLint
import android.content.Intent
import android.net.Uri
import android.os.Build
import android.os.Bundle
import android.provider.Settings
import android.view.View
import android.view.ViewGroup
import android.widget.Button
import android.widget.TextView
import android.widget.Toast
import androidx.core.app.ActivityCompat

/**
 * 許可の確認の画面。
 *
 * 必要な権限は Android の仕組み上、利用者が端末の設定画面で許可するしかないものが多い。
 * ここではいまの状態と、許可を求めるボタンを並べる。許可済みのものにはボタンを出さない。
 */
class PermissionsActivity : AutologActivity() {

    private val rows = mutableMapOf<AppPermission, View>()

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        setContentView(R.layout.activity_permissions)
        applyWindowInsets(findViewById(R.id.permissions_scroll))

        val container = findViewById<ViewGroup>(R.id.permission_rows)
        for (permission in AppPermission.entries) {
            val row = layoutInflater.inflate(R.layout.item_permission, container, false)
            row.findViewById<TextView>(R.id.permission_name).setText(permission.labelRes)
            row.findViewById<Button>(R.id.permission_request).apply {
                setText(permission.actionRes)
                setOnClickListener { request(permission) }
            }
            container.addView(row)
            rows[permission] = row
        }
    }

    // 許可のダイアログや端末の設定画面から戻ったときも、ここを通る。
    override fun onResume() {
        super.onResume()
        for ((permission, row) in rows) {
            val granted = permission.isGranted(this)
            row.findViewById<TextView>(R.id.permission_state)
                .setText(if (granted) R.string.status_granted else R.string.status_not_granted)
            row.findViewById<View>(R.id.permission_request).visibility =
                if (granted) View.GONE else View.VISIBLE
        }
    }

    private fun request(permission: AppPermission) {
        when (permission) {
            AppPermission.STORAGE -> requestManageExternalStorage()
            AppPermission.USAGE -> openSettings(Settings.ACTION_USAGE_ACCESS_SETTINGS)
            AppPermission.NOTIFICATION ->
                openSettings(Settings.ACTION_NOTIFICATION_LISTENER_SETTINGS)
            AppPermission.BACKGROUND_LOCATION -> requestBackgroundLocation()
            AppPermission.BATTERY -> requestIgnoreBatteryOptimizations()
            AppPermission.ACCESSIBILITY -> openSettings(Settings.ACTION_ACCESSIBILITY_SETTINGS)
            // 1つのボタンで求めるものと、実際に出るダイアログを揃える。
            AppPermission.LOCATION, AppPermission.MICROPHONE, AppPermission.CAMERA ->
                ActivityCompat.requestPermissions(
                    this, permission.runtimePermissions().toTypedArray(), REQUEST_PERMISSIONS,
                )
        }
    }

    /**
     * 全ファイルアクセスを求める。
     *
     * 撮影・録音・GPX の保存先と、Termux の autolog への生ログの受け渡し先
     * （/sdcard/gkill_autolog）は、アプリ専用領域では渡せない。
     * targetSdk 30 以降、そこへ書くにはこの許可が要る。
     */
    private fun requestManageExternalStorage() {
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.R) {
            toast(R.string.storage_permission_not_needed)
            return
        }
        openAppSettings(
            Settings.ACTION_MANAGE_APP_ALL_FILES_ACCESS_PERMISSION,
            fallback = Settings.ACTION_MANAGE_ALL_FILES_ACCESS_PERMISSION,
        )
    }

    /**
     * 位置情報を「常に許可」にしてもらう。
     *
     * 画面が消えている間も GPX を記録するのに要る。
     * 通常の許可ダイアログでは出せず、アプリの設定画面から選ぶしかない。
     */
    private fun requestBackgroundLocation() {
        toast(R.string.background_location_hint)
        openAppSettings(Settings.ACTION_APPLICATION_DETAILS_SETTINGS, fallback = null)
    }

    @SuppressLint("BatteryLife")
    private fun requestIgnoreBatteryOptimizations() {
        openAppSettings(
            Settings.ACTION_REQUEST_IGNORE_BATTERY_OPTIMIZATIONS,
            fallback = Settings.ACTION_IGNORE_BATTERY_OPTIMIZATION_SETTINGS,
        )
    }

    /** このアプリ向けの設定画面を開く。開けない端末では [fallback] の一覧を開く。 */
    private fun openAppSettings(action: String, fallback: String?) {
        try {
            startActivity(Intent(action, Uri.parse("package:$packageName")))
        } catch (_: Exception) {
            if (fallback != null) openSettings(fallback) else toast(R.string.error_open_settings)
        }
    }

    private fun openSettings(action: String) {
        try {
            startActivity(Intent(action))
        } catch (_: Exception) {
            toast(R.string.error_open_settings)
        }
    }

    private fun toast(message: Int) = Toast.makeText(this, message, Toast.LENGTH_LONG).show()

    companion object {
        private const val REQUEST_PERMISSIONS = 1
    }
}
