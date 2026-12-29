package com.mt3hr.gkill_autolog.sync

import java.net.URI

/**
 * gkill のサーバー URL の条件と、URL から取り出す値。
 *
 * 決まりは gkill の Wear コンパニオンの GkillServerUrlPolicy・GkillServerTrust と同じ。
 * Android の API を使わないので、単体テストで確かめられる。
 */
object GkillServerUrl {

    /**
     * 使ってよい URL か。
     *
     * 平文の http:// は同じ端末（localhost・127.0.0.0/8・::1）だけに許す。ほかのホストへ平文でつなぐと、
     * パスワードのハッシュとセッション ID がそのまま流れる。gkill ではハッシュがそのまま認証に使えるので、
     * 平文のパスワードを流すのと変わらない。https:// は制限しない（自己署名の証明書は利用者が確認して許可する）。
     */
    fun isAllowed(serverUrl: String): Boolean {
        val uri = parse(serverUrl) ?: return false
        val host = uri.host ?: return false
        return when (uri.scheme?.lowercase()) {
            "https" -> true
            "http" -> isLoopback(host)
            else -> false
        }
    }

    /** 接続先のホスト名。IPv6 の角括弧は取り除く。読めなければ空。 */
    fun hostOf(serverUrl: String): String =
        parse(serverUrl)?.host?.trim('[', ']').orEmpty()

    /** 確認した証明書をホストごとに覚えるためのキー。ポートが違えば別のサーバーとして扱う。 */
    fun hostKeyOf(serverUrl: String): String {
        val uri = parse(serverUrl)
        val host = uri?.host?.lowercase()
        return when {
            host.isNullOrEmpty() -> serverUrl.trim().lowercase()
            uri.port > 0 -> "$host:${uri.port}"
            else -> host
        }
    }

    /** 証明書のフィンガープリントを、見比べやすい `AB:CD:...` の形にする。 */
    fun formatFingerprint(hex: String): String =
        hex.replace(":", "").chunked(2).joinToString(":").uppercase()

    private fun parse(serverUrl: String): URI? = runCatching { URI(serverUrl.trim()) }.getOrNull()

    /** 名前解決はしない。文字列だけで同じ端末と分かるものに限る。 */
    private fun isLoopback(host: String): Boolean {
        val name = host.trim('[', ']').lowercase()
        return name == "localhost" || name == "::1" || name == "0:0:0:0:0:0:0:1" ||
            LOOPBACK_V4.matches(name)
    }

    private val LOOPBACK_V4 = Regex("""127\.\d{1,3}\.\d{1,3}\.\d{1,3}""")
}
