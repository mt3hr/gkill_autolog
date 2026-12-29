package com.mt3hr.gkill_autolog

import android.os.Bundle
import android.view.View
import android.widget.ArrayAdapter
import android.widget.Button
import android.widget.CheckBox
import android.widget.EditText
import android.widget.LinearLayout
import android.widget.Spinner
import android.widget.TextView
import android.widget.Toast
import androidx.appcompat.app.AlertDialog
import androidx.appcompat.app.AppCompatActivity
import androidx.core.view.ViewCompat
import androidx.core.view.WindowInsetsCompat
import com.mt3hr.gkill_autolog.sync.GkillServerUrl
import com.mt3hr.gkill_autolog.sync.GkillSync
import com.mt3hr.gkill_autolog.sync.SyncKind
import com.mt3hr.gkill_autolog.sync.SyncResult
import com.mt3hr.gkill_autolog.sync.SyncSettings
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale

/**
 * gkill への書き込みの設定画面。
 *
 * 接続の部分（URL・ユーザー ID・パスワード・自己署名証明書の確認）は gkill の Wear コンパニオンと
 * 同じ項目・同じ動きにしてある。その下に、書き込みのオン／オフ・間隔・種類ごとの保存先を置く。
 */
class GkillSettingsActivity : AppCompatActivity() {

    private lateinit var settings: SyncSettings
    private lateinit var connectionStatus: TextView
    private lateinit var syncStatus: TextView
    private lateinit var testButton: Button
    private lateinit var syncNowButton: Button
    private val repSpinners = mutableMapOf<SyncKind, Spinner>()

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        setContentView(R.layout.activity_gkill_settings)
        applyWindowInsets()

        settings = SyncSettings(this)
        connectionStatus = findViewById(R.id.gkill_connection_status)
        syncStatus = findViewById(R.id.gkill_sync_status)
        testButton = findViewById(R.id.gkill_save_and_test)
        syncNowButton = findViewById(R.id.gkill_sync_now)

        val urlInput = findViewById<EditText>(R.id.gkill_server_url)
        val userInput = findViewById<EditText>(R.id.gkill_user_id)
        val passwordInput = findViewById<EditText>(R.id.gkill_password)
        val selfSignedCheckBox = findViewById<CheckBox>(R.id.gkill_allow_self_signed)
        val enabledCheckBox = findViewById<CheckBox>(R.id.gkill_sync_enabled)
        val intervalInput = findViewById<EditText>(R.id.gkill_sync_interval)

        urlInput.setText(settings.serverUrl)
        userInput.setText(settings.userId)
        selfSignedCheckBox.isChecked = settings.allowSelfSigned
        enabledCheckBox.isChecked = settings.enabled
        intervalInput.setText(settings.intervalMinutes.toString())
        showPasswordHint(passwordInput)
        buildRepRows(findViewById(R.id.gkill_reps))

        if (!GkillSync.isSupported(this)) {
            // 使えない端末では、設定しても動かないことを先に知らせる。
            findViewById<TextView>(R.id.gkill_intro).setText(R.string.gkill_unsupported_device)
            listOf(testButton, syncNowButton, enabledCheckBox, findViewById(R.id.gkill_sync_save))
                .forEach { it.isEnabled = false }
        }

        testButton.setOnClickListener {
            if (saveConnection(urlInput, userInput, passwordInput, selfSignedCheckBox.isChecked)) {
                testConnection(allowPinPrompt = true)
            }
        }
        findViewById<Button>(R.id.gkill_sync_save).setOnClickListener {
            saveSyncSettings(enabledCheckBox, intervalInput)
        }
        syncNowButton.setOnClickListener { syncNow() }
    }

    override fun onResume() {
        super.onResume()
        showSyncStatus()
    }

    /** 入力を確かめて接続の設定を保存する。保存しなかったら false。 */
    private fun saveConnection(
        urlInput: EditText,
        userInput: EditText,
        passwordInput: EditText,
        allowSelfSigned: Boolean,
    ): Boolean {
        val serverUrl = urlInput.text.toString().trim().trimEnd('/')
        val userId = userInput.text.toString().trim()
        val password = passwordInput.text.toString()

        if (serverUrl.isEmpty() || userId.isEmpty()) return refuse(R.string.toast_fill_all_fields)
        if (!GkillServerUrl.isAllowed(serverUrl)) return refuse(R.string.url_policy_rejection)
        if (password.isEmpty()) {
            if (settings.passwordSha256.isEmpty()) return refuse(R.string.toast_fill_all_fields)
            // 保存してあるパスワードを、入力し直さずに別の相手へ送らない。
            val sameTarget = userId == settings.userId &&
                GkillServerUrl.hostKeyOf(serverUrl) == GkillServerUrl.hostKeyOf(settings.serverUrl)
            if (!sameTarget) return refuse(R.string.toast_password_needed_again)
        } else if (!settings.savePasswordSha256(SyncSettings.sha256(password))) {
            return refuse(R.string.toast_credential_save_failed)
        }

        settings.serverUrl = serverUrl
        settings.userId = userId
        settings.allowSelfSigned = allowSelfSigned
        urlInput.setText(serverUrl)
        passwordInput.text.clear()
        showPasswordHint(passwordInput)
        return true
    }

    private fun refuse(message: Int): Boolean {
        Toast.makeText(this, message, Toast.LENGTH_LONG).show()
        return false
    }

    private fun showPasswordHint(passwordInput: EditText) {
        passwordInput.setHint(
            if (settings.passwordSha256.isEmpty()) R.string.hint_password else R.string.hint_password_saved
        )
    }

    /**
     * 接続テスト。
     *
     * 自己署名の証明書を許可していて、サーバーの証明書を確かめられなかったときは、フィンガープリントを見せて
     * 利用者に確認する。信頼するなら保存して1回だけつなぎ直す（[allowPinPrompt] を false にして、確認を繰り返さない）。
     */
    private fun testConnection(allowPinPrompt: Boolean) {
        testButton.isEnabled = false
        connectionStatus.setText(R.string.status_testing)
        Thread({
            val result = GkillSync.check(this)
            runOnUiThread {
                if (isDestroyed) return@runOnUiThread
                testButton.isEnabled = true
                showTestResult(result, allowPinPrompt)
            }
        }, "AutologSyncCheck").start()
    }

    private fun showTestResult(result: SyncResult, allowPinPrompt: Boolean) {
        if (result.ok) {
            settings.availableReps = result.reps
            fillRepSpinners()
            connectionStatus.text = getString(R.string.status_connected, result.reps.size)
            return
        }
        if (result.errorKind == SyncResult.ERROR_CERT && result.certSha256.isNotEmpty()) {
            if (!settings.allowSelfSigned) {
                connectionStatus.setText(R.string.status_failed_cert_hint)
                return
            }
            if (allowPinPrompt) {
                confirmCertificate(result.certSha256)
                return
            }
        }
        connectionStatus.text = getString(R.string.status_failed, result.error)
    }

    private fun confirmCertificate(fingerprint: String) {
        AlertDialog.Builder(this)
            .setTitle(R.string.cert_dialog_title)
            .setMessage(
                getString(R.string.cert_dialog_message, GkillServerUrl.formatFingerprint(fingerprint))
            )
            .setCancelable(false)
            .setPositiveButton(R.string.cert_dialog_trust) { _, _ ->
                settings.pinnedCertSha256 = fingerprint
                testConnection(allowPinPrompt = false)
            }
            .setNegativeButton(R.string.cert_dialog_reject) { _, _ ->
                connectionStatus.setText(R.string.status_failed_cert_unapproved)
            }
            .show()
    }

    /** 種類ごとに、見出しと保存先のプルダウンを並べる。 */
    private fun buildRepRows(container: LinearLayout) {
        for (kind in SyncKind.entries) {
            val spinner = Spinner(this).apply { id = View.generateViewId() }
            val label = TextView(this).apply {
                setText(kind.labelRes)
                labelFor = spinner.id
            }
            container.addView(label)
            container.addView(spinner)
            repSpinners[kind] = spinner
        }
        fillRepSpinners()
    }

    /**
     * プルダウンを、最後の接続テストで取った一覧で埋める。
     *
     * 選んであった rep が一覧に無くても残す。一覧を取り直せないだけのときに、選択が消えないようにするため。
     */
    private fun fillRepSpinners() {
        val available = settings.availableReps
        for ((kind, spinner) in repSpinners) {
            val previous = spinner.tag as? List<*>
            val current = previous?.getOrNull(spinner.selectedItemPosition) as? String
                ?: settings.repOf(kind)
            val names = buildList {
                add("")
                addAll(available.filter { it.type == kind.repType }.map { it.name })
                if (current !in this) add(current)
            }
            spinner.adapter = ArrayAdapter(
                this,
                android.R.layout.simple_spinner_dropdown_item,
                names.map { it.ifEmpty { getString(R.string.rep_none) } },
            )
            spinner.tag = names
            spinner.setSelection(names.indexOf(current))
        }
    }

    private fun selectedRep(kind: SyncKind): String {
        val spinner = repSpinners.getValue(kind)
        return (spinner.tag as List<*>).getOrNull(spinner.selectedItemPosition) as? String ?: ""
    }

    private fun saveSyncSettings(enabledCheckBox: CheckBox, intervalInput: EditText) {
        if (enabledCheckBox.isChecked && !settings.hasConnection()) {
            refuse(R.string.sync_need_connection)
            return
        }
        val interval = SyncSettings.clampInterval(
            intervalInput.text.toString().toIntOrNull() ?: SyncSettings.DEFAULT_INTERVAL_MINUTES
        )
        settings.intervalMinutes = interval
        intervalInput.setText(interval.toString())
        for (kind in SyncKind.entries) settings.setRepOf(kind, selectedRep(kind))
        settings.enabled = enabledCheckBox.isChecked
        Toast.makeText(this, R.string.sync_settings_saved, Toast.LENGTH_SHORT).show()
        showSyncStatus()
    }

    private fun syncNow() {
        if (!settings.enabled) {
            refuse(R.string.sync_need_enabled)
            return
        }
        GkillSync.syncNow(this) {
            runOnUiThread { if (!isDestroyed) showSyncStatus() }
        }
        showSyncStatus()
    }

    private fun showSyncStatus() {
        syncNowButton.isEnabled = GkillSync.isSupported(this) && !GkillSync.isRunning
        syncStatus.text = describeStatus(this)
    }

    /** 上下がシステムバーとキーボードに隠れないようにする（[MainActivity] と同じ理由）。 */
    private fun applyWindowInsets() {
        val scroll = findViewById<View>(R.id.gkill_root_scroll)
        ViewCompat.setOnApplyWindowInsetsListener(scroll) { view, windowInsets ->
            val insets = windowInsets.getInsets(
                WindowInsetsCompat.Type.systemBars() or WindowInsetsCompat.Type.displayCutout() or
                    WindowInsetsCompat.Type.ime()
            )
            view.setPadding(insets.left, insets.top, insets.right, insets.bottom)
            windowInsets
        }
        ViewCompat.requestApplyInsets(scroll)
    }

    companion object {
        /** 書き込みの状況。メイン画面にも出す。 */
        fun describeStatus(context: android.content.Context): String {
            val settings = SyncSettings(context)
            if (!settings.enabled) return context.getString(R.string.sync_status_off)
            if (GkillSync.isRunning) return context.getString(R.string.sync_status_running)
            val outcome = settings.lastOutcome ?: return context.getString(R.string.sync_status_never)
            val at = SimpleDateFormat("MM-dd HH:mm", Locale.US).format(Date(outcome.at))
            return if (outcome.ok) {
                context.getString(R.string.sync_status_ok, at, outcome.written, outcome.files)
            } else {
                context.getString(R.string.sync_status_failed, at, outcome.message)
            }
        }
    }
}
