package com.mt3hr.gkill_autolog

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.util.Log
import com.mt3hr.gkill_autolog.collect.CameraCapture

/**
 * 外から写真を撮らせるための受け口。Tasker から叩く。
 *
 *   am broadcast -a com.mt3hr.gkill_autolog.TAKE_PHOTO -n com.mt3hr.gkill_autolog/.PhotoReceiver
 *
 * 撮るカメラは設定（背面を撮る・前面を撮る）に従う。ロック解除時の撮影が
 * オフでも、この受け口を開けていれば撮れる。
 *
 * **設定でオンにしていないと受け付けない（既定はオフ）。** 誰でも叩ける受け口なので、
 * 入れただけで他のアプリがカメラを使える経路にしない。断ったときも撮ったときも、
 * 結果はトーストで見えるようにしてある（[CameraCapture]）。
 *
 * **ここから常駐を起こしてカメラを掴み直さない。** カメラ種別の前景サービスは
 * アプリが前に出ている間しか始められず、ブロードキャストが届くのはたいてい背景にいるとき。
 * 常駐が既に掴んでいるカメラで撮り、掴めていなければ理由をトーストに出して断る
 * （[RecordingReceiver] と同じ）。
 *
 * intent-filter は付けない（[ExportReceiver] と同じ）。呼ぶ側にコンポーネント名を
 * 明示させることで、他のアプリのブロードキャストにたまたま反応することがなくなる。
 */
class PhotoReceiver : BroadcastReceiver() {

    override fun onReceive(context: Context, intent: Intent) {
        val reply = when (intent.action) {
            ACTION_TAKE_PHOTO -> CameraCapture.capture(context, CameraCapture.Source.EXTERNAL)
            else -> CameraCapture.Reply(
                false, context.getString(R.string.unknown_action, intent.action.toString()),
            )
        }
        Log.i(TAG, reply.message)

        // am broadcast（順序付き）で叩いたときだけ結果を返す。Tasker の送り方は
        // 順序付きにならず、そこで結果を書くとエラーがログに出る。
        if (isOrderedBroadcast) {
            setResult(if (reply.accepted) RESULT_ACCEPTED else RESULT_REFUSED, reply.message, null)
        }
    }

    companion object {
        // ログタグは撮影の他の部分と揃える（logcat でまとめて絞るため）。
        private const val TAG = "AutologCamera"

        /** 設定で選ばれているカメラで1枚ずつ撮る。 */
        const val ACTION_TAKE_PHOTO = "com.mt3hr.gkill_autolog.TAKE_PHOTO"

        /** 受け付けたときの結果コード。 */
        const val RESULT_ACCEPTED = 1

        /** 断ったときの結果コード。理由は結果データの文字列に入る。 */
        const val RESULT_REFUSED = 0
    }
}
