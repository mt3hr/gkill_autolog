package com.mt3hr.gkill_autolog.sync

import org.json.JSONArray
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** JSON の形は src/autolog/cmd/autolog/cmd_sync.go の syncResult と揃える。 */
class SyncResultTest {

    @Test
    fun `書き込みの結果を読む`() {
        val result = SyncResult.parse(
            """{"ok":true,"written":12,"failed":0,"uploads":[""" +
                """{"kind":"screenshot","sent":3,"failed":0,"remaining":1},""" +
                """{"kind":"gps","sent":1,"failed":0,"remaining":0}]}""" + "\n"
        )!!
        assertTrue(result.ok)
        assertEquals(12, result.written)
        assertEquals(4, result.filesSent)
        assertEquals(1, result.uploads[0].remaining)
        assertEquals("", result.error)
    }

    @Test
    fun `失敗の種類と証明書を読む`() {
        val result = SyncResult.parse(
            """{"ok":false,"written":0,"failed":0,"error_kind":"cert","error":"理由","cert_sha256":"ab"}"""
        )!!
        assertFalse(result.ok)
        assertEquals(SyncResult.ERROR_CERT, result.errorKind)
        assertEquals("理由", result.error)
        assertEquals("ab", result.certSha256)
    }

    @Test
    fun `結果の行が無ければ null`() {
        for (output in listOf("", "\n", "panic: x", "{", """{"x":1}""")) {
            assertNull(output, SyncResult.parse(output))
        }
    }

    @Test
    fun `rep の一覧は保存して読み直しても同じ`() {
        val reps = listOf(
            SyncRep(SyncRep.TYPE_DIRECTORY, "Shots", true), SyncRep(SyncRep.TYPE_GPS_LOG, "Track", false),
        )
        assertEquals(reps, SyncRep.listFromJson(JSONArray(SyncRep.listToJson(reps))))
    }
}
