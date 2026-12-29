package com.mt3hr.gkill_autolog.sync

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class SyncSettingsTest {

    private val minute = 60_000L
    private val last = 1_000_000_000L

    @Test
    fun `間隔が空いたら書き込む`() {
        assertFalse(SyncSettings.isDue(last + 60 * minute - 1, last, 60, ""))
        assertTrue(SyncSettings.isDue(last + 60 * minute, last, 60, ""))
        // まだ1度も書き込んでいない
        assertTrue(SyncSettings.isDue(last, 0, 1440, ""))
    }

    @Test
    fun `つながらなかったときだけ早くやり直す`() {
        val soon = last + SyncSettings.RETRY_MINUTES * minute
        assertTrue(SyncSettings.isDue(soon, last, 60, SyncResult.ERROR_CONNECT))
        // ログインを断られたときに早くやり直すと、IP ごとの回数制限を使い切る。
        assertFalse(SyncSettings.isDue(soon, last, 60, "login"))
        // 設定した間隔のほうが短ければ、そちらに従う。
        assertTrue(SyncSettings.isDue(last + 5 * minute, last, 5, SyncResult.ERROR_CONNECT))
    }

    @Test
    fun `時計が巻き戻っても止まらない`() {
        assertTrue(SyncSettings.isDue(last - 1, last, 60, ""))
    }

    @Test
    fun `間隔を扱える範囲へ丸める`() {
        assertEquals(5, SyncSettings.clampInterval(1))
        assertEquals(1440, SyncSettings.clampInterval(99_999))
    }

    @Test
    fun `パスワードは SHA-256 の16進にする`() {
        // 出所: FIPS 180 の "abc" の例
        assertEquals(
            "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad", SyncSettings.sha256("abc"),
        )
    }
}
