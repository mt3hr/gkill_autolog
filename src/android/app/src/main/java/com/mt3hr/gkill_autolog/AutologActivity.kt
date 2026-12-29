package com.mt3hr.gkill_autolog

// 編集前に読む: .claude/skills/autolog-android/SKILL.md（この領域で必ず守る条件の定義元）

import android.content.res.Configuration
import android.os.Bundle
import android.view.View
import androidx.appcompat.app.AppCompatActivity
import androidx.core.view.ViewCompat
import androidx.core.view.WindowCompat
import androidx.core.view.WindowInsetsCompat

/** このアプリの画面に共通の処理。画面を足すときは必ずこれを継承する。 */
abstract class AutologActivity : AppCompatActivity() {

    protected lateinit var config: Config
        private set

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        config = Config(this)
        config.syncDeviceFromSharedConfig()

        // 明るい表示のときにステータスバーの文字まで白いと、背景に溶けて読めない。
        val night = resources.configuration.uiMode and Configuration.UI_MODE_NIGHT_MASK
        WindowCompat.getInsetsController(window, window.decorView).isAppearanceLightStatusBars =
            night != Configuration.UI_MODE_NIGHT_YES
    }

    /**
     * どの画面から戻ってきても、マイクとカメラを使い始め直す。
     *
     * 最近使ったアプリから戻ると、ホームではなく最後に開いていた画面が前に出る。
     * ホームだけで行うと、そのときに音声と写真が止まったままになる。
     */
    override fun onResume() {
        super.onResume()
        rearmMicrophoneAndCamera()
    }

    /**
     * マイクつき・カメラつきの常駐を始め直す。
     *
     * マイクとカメラを使う常駐は、アプリがバックグラウンドにいる間は開始できない。
     * 端末の再起動から始まった常駐はどちらも持てないので、音声と写真だけ記録されない。
     * 画面が見えているいまなら始められるので、必要なら始め直させる。
     *
     * これが再起動後に音声と撮影が戻る唯一の道になる。Tasker から手動録音や
     * 撮影を使うときは、Tasker が起動時にホームを一度開くことで、ここを通す。
     */
    private fun rearmMicrophoneAndCamera() {
        val needsMicrophone = AppPermission.MICROPHONE.isNeeded(this, config) &&
            AppPermission.MICROPHONE.isGranted(this)
        val needsCamera = AppPermission.CAMERA.isNeeded(this, config) &&
            AppPermission.CAMERA.isGranted(this)
        if (!needsMicrophone && !needsCamera) return
        if (!AutologService.isRunning(this)) {
            // 再起動の直後に Tasker が画面を開くと、BootReceiver が常駐を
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
     * 画面の上下がシステムバーとキーボードに隠れないようにする。
     *
     * targetSdk 35 以降は画面の端まで描画するのがデフォルトになるため、
     * 余白を固定値にすると上部がステータスバーやアプリバーの下に潜る。
     * 実際の余白は端末とその時の表示状態で変わるので、
     * WindowInsets から受け取った値をそのまま padding にする。
     */
    protected fun applyWindowInsets(root: View) {
        ViewCompat.setOnApplyWindowInsetsListener(root) { view, windowInsets ->
            val insets = windowInsets.getInsets(
                WindowInsetsCompat.Type.systemBars() or WindowInsetsCompat.Type.displayCutout() or
                    WindowInsetsCompat.Type.ime()
            )
            view.setPadding(insets.left, insets.top, insets.right, insets.bottom)
            windowInsets
        }
        ViewCompat.requestApplyInsets(root)
    }
}
