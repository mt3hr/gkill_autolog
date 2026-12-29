package com.mt3hr.gkill_autolog

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import org.w3c.dom.Element
import java.io.File
import javax.xml.parsers.DocumentBuilderFactory

/**
 * 7言語の strings.xml のキーと、埋め込む値の形が揃っていること。
 *
 * Android はキーが欠けても例外を出さずデフォルト（英語）の文言に切り替わり、埋め込む値の形が違うと
 * その言語の端末でだけ異常終了する。どちらも開発者の端末では気づけない。
 */
class StringsParityTest {

    private val resDir = File("src/main/res")
    private val default = load("values")
    private val locales = listOf("ja", "zh", "ko", "es", "fr", "de").associateWith { load("values-$it") }

    /** キーと文言。plurals は数の区分ごとに1つの文言として並べる。 */
    private fun load(dir: String): Map<String, List<String>> {
        val document = DocumentBuilderFactory.newInstance().newDocumentBuilder()
            .parse(File(resDir, "$dir/strings.xml"))
        val result = linkedMapOf<String, List<String>>()
        for (tag in listOf("string", "plurals")) {
            val nodes = document.getElementsByTagName(tag)
            for (element in (0 until nodes.length).map { nodes.item(it) as Element }) {
                if (element.getAttribute("translatable") == "false") continue
                val items = element.getElementsByTagName("item")
                val name = element.getAttribute("name")
                assertFalse("$dir/$name が2つある", name in result)
                result[name] = if (tag == "string") {
                    listOf(element.textContent)
                } else {
                    (0 until items.length).map { items.item(it).textContent }
                }
            }
        }
        return result
    }

    private fun placeholders(text: String) =
        Regex("""%(\d+\$)?[-.\d]*[a-zA-Z]""").findAll(text).map { it.value }.sorted().toList()

    @Test
    fun `どの言語にも同じキーがある`() {
        for ((locale, strings) in locales) {
            assertEquals("values-$locale", default.keys.sorted(), strings.keys.sorted())
        }
    }

    @Test
    fun `埋め込む値の形が英語と同じ`() {
        for ((locale, strings) in locales) {
            for ((key, texts) in strings) {
                val expected = placeholders(default.getValue(key).last())
                for (text in texts) assertEquals("values-$locale/$key", expected, placeholders(text))
            }
        }
    }

    @Test
    fun `空の文言と、エスケープしていない引用符が無い`() {
        for ((locale, strings) in locales + ("en" to default)) {
            for ((key, texts) in strings) for (text in texts) {
                assertTrue("$locale/$key が空", text.isNotBlank())
                val quoted = text.startsWith("\"") && text.endsWith("\"")
                assertFalse("$locale/$key の ' に \\ が無い", !quoted && Regex("""(?<!\\)'""").containsMatchIn(text))
            }
        }
    }

    @Test
    fun `autolog へ渡す言語はディレクトリと同じ`() {
        assertEquals(listOf("en"), default["language_code"])
        for ((locale, strings) in locales) assertEquals(listOf(locale), strings["language_code"])
    }
}
