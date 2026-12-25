package com.jarvislu.pebbleremotedesktop

import com.jarvislu.pebbleremotedesktop.i18n.PebbleI18n
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import java.util.Locale

class PebbleI18nTest {

    @After
    fun tearDown() {
        PebbleI18n.setLanguagePreference(PebbleI18n.SYSTEM_CODE)
    }

    @Test
    fun normalizeLocaleTagHandlesTraditionalAndSimplifiedChinese() {
        assertEquals("zh-TW", PebbleI18n.normalizeLocaleTag("zh-Hant"))
        assertEquals("zh-TW", PebbleI18n.normalizeLocaleTag("zh-Hant-TW"))
        assertEquals("zh-TW", PebbleI18n.normalizeLocaleTag("zh_TW"))
        assertEquals("zh-TW", PebbleI18n.normalizeLocaleTag("zh-HK"))
        assertEquals("zh-TW", PebbleI18n.normalizeLocaleTag("zh-MO"))
        assertEquals("zh-CN", PebbleI18n.normalizeLocaleTag("zh-CN"))
        assertEquals("zh-CN", PebbleI18n.normalizeLocaleTag("zh-Hans"))
        assertEquals("zh-CN", PebbleI18n.normalizeLocaleTag("zh"))
        assertEquals("ja", PebbleI18n.normalizeLocaleTag("ja-JP"))
        assertEquals("ko", PebbleI18n.normalizeLocaleTag("ko-KR"))
        assertEquals("ru", PebbleI18n.normalizeLocaleTag("ru-RU"))
        assertEquals("es", PebbleI18n.normalizeLocaleTag("es-ES"))
        assertEquals("fr", PebbleI18n.normalizeLocaleTag("fr-FR"))
        assertEquals("de", PebbleI18n.normalizeLocaleTag("de-DE"))
        assertEquals("en", PebbleI18n.normalizeLocaleTag("en-US"))
    }

    @Test
    fun resolveSystemLocaleDistinguishesHantVsHans() {
        assertEquals("zh-TW", PebbleI18n.resolveSystemLocale(Locale.forLanguageTag("zh-Hant-TW")))
        assertEquals("zh-TW", PebbleI18n.resolveSystemLocale(Locale.forLanguageTag("zh-HK")))
        assertEquals("zh-CN", PebbleI18n.resolveSystemLocale(Locale.forLanguageTag("zh-Hans-CN")))
        assertEquals("ru", PebbleI18n.resolveSystemLocale(Locale.forLanguageTag("ru-RU")))
        assertEquals("de", PebbleI18n.resolveSystemLocale(Locale.forLanguageTag("de-DE")))
    }

    @Test
    fun allNineLocalesResolveSettingsTitle() {
        assertEquals(9, PebbleI18n.supportedLocales.size)
        val seen = mutableSetOf<String>()
        for (loc in PebbleI18n.supportedLocales) {
            PebbleI18n.setLanguagePreference(loc)
            assertEquals(loc, PebbleI18n.activeLocale())
            val title = PebbleI18n.t("settings_title")
            assertTrue("Expected non-empty settings_title for $loc", title.isNotBlank())
            assertNotEquals("settings_title", title)
            seen.add(title)
        }
        assertTrue("Expected distinct translations across locales, got $seen", seen.size >= 8)
    }

    @Test
    fun optionsIncludesFollowSystemAndAllNineLocales() {
        val opts = PebbleI18n.options()
        assertEquals(10, opts.size)
        assertEquals(PebbleI18n.SYSTEM_CODE, opts.first().code)
        assertEquals(PebbleI18n.supportedLocales, opts.drop(1).map { it.code })
    }
}
