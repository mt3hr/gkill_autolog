package com.mt3hr.gkill_autolog.sync

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class GkillServerUrlTest {

    @Test
    fun `平文の http は同じ端末だけに許す`() {
        for (url in listOf(
            "http://localhost:9999", "http://LOCALHOST", "http://127.0.0.1:9999", "http://127.5.6.7", "http://[::1]:9999",
        )) assertTrue(url, GkillServerUrl.isAllowed(url))

        for (url in listOf(
            "http://192.168.1.10:9999", "http://example.com",
            // 同じ端末に見せかけた名前
            "http://127.0.0.1.example.com", "http://localhost.example.com",
        )) assertFalse(url, GkillServerUrl.isAllowed(url))
    }

    @Test
    fun `https はどのホストにも許し、ほかの形式は断る`() {
        for (url in listOf("https://example.com:9999", "https://192.168.1.10", "https://localhost")) {
            assertTrue(url, GkillServerUrl.isAllowed(url))
        }
        for (url in listOf("", "localhost:9999", "ftp://localhost", "http://", "https:// a b")) {
            assertFalse(url, GkillServerUrl.isAllowed(url))
        }
    }

    @Test
    fun `証明書はホストとポートごとに覚える`() {
        assertEquals("example.com:9999", GkillServerUrl.hostKeyOf("https://Example.com:9999/"))
        assertEquals("example.com", GkillServerUrl.hostKeyOf("https://example.com"))
    }

    @Test
    fun `名前解決に渡すホスト名を取り出す`() {
        assertEquals("example.com", GkillServerUrl.hostOf("https://example.com:9999"))
        assertEquals("::1", GkillServerUrl.hostOf("http://[::1]:9999"))
        assertEquals("", GkillServerUrl.hostOf("https:// a b"))
    }

    @Test
    fun `フィンガープリントを2桁ずつ区切る`() {
        assertEquals("AB:CD:01", GkillServerUrl.formatFingerprint("abcd01"))
    }
}
