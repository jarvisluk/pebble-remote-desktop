package com.jarvislu.pebbleremotedesktop.i18n

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import java.util.Locale

internal data class LanguageOption(
    val code: String,
    val nativeName: String,
)

internal object PebbleI18n {
    const val SYSTEM_CODE = "system"

    val supportedLocales: List<String> = listOf(
        "en", "zh-CN", "zh-TW", "ja", "ko", "ru", "es", "fr", "de",
    )

    val nativeLabels: Map<String, String> = linkedMapOf(
        "en" to "English",
        "zh-CN" to "简体中文", // i18n:allow-cjk
        "zh-TW" to "繁體中文", // i18n:allow-cjk
        "ja" to "日本語", // i18n:allow-cjk
        "ko" to "한국어", // i18n:allow-cjk
        "ru" to "Русский",
        "es" to "Español",
        "fr" to "Français",
        "de" to "Deutsch",
    )

    private var activeLanguagePref by mutableStateOf(SYSTEM_CODE)

    val languagePreference: String
        get() = activeLanguagePref

    fun setLanguagePreference(pref: String?) {
        val cleaned = pref?.trim().orEmpty()
        activeLanguagePref = if (cleaned.isEmpty() || cleaned.equals(SYSTEM_CODE, ignoreCase = true)) {
            SYSTEM_CODE
        } else {
            normalizeLocaleTag(cleaned)
        }
    }

    fun normalizeLocaleTag(raw: String): String {
        val lower = raw.trim().replace('_', '-').lowercase(Locale.ROOT)
        if (lower.isEmpty() || lower == SYSTEM_CODE) return "en"
        if (lower.startsWith("zh-hant") || lower.startsWith("zh-tw") || lower.startsWith("zh-hk") || lower.startsWith("zh-mo")) {
            return "zh-TW"
        }
        return when {
            lower.startsWith("zh") -> "zh-CN"
            lower.startsWith("ja") -> "ja"
            lower.startsWith("ko") -> "ko"
            lower.startsWith("ru") -> "ru"
            lower.startsWith("es") -> "es"
            lower.startsWith("fr") -> "fr"
            lower.startsWith("de") -> "de"
            else -> "en"
        }
    }

    fun resolveSystemLocale(locale: Locale = Locale.getDefault()): String {
        val lang = locale.language.lowercase(Locale.ROOT)
        if (lang == "zh") {
            val script = locale.script.lowercase(Locale.ROOT)
            val country = locale.country.uppercase(Locale.ROOT)
            if (script == "hant" || country == "TW" || country == "HK" || country == "MO") {
                return "zh-TW"
            }
            return "zh-CN"
        }
        return normalizeLocaleTag(locale.toLanguageTag())
    }

    fun activeLocale(): String {
        val pref = languagePreference
        return if (pref == SYSTEM_CODE) resolveSystemLocale() else normalizeLocaleTag(pref)
    }

    fun options(): List<LanguageOption> = buildList {
        add(LanguageOption(SYSTEM_CODE, t("settings_language_system", "Follow System")))
        for (code in supportedLocales) {
            add(LanguageOption(code, nativeLabels[code] ?: code))
        }
    }

    fun displayLabel(pref: String): String {
        if (pref.isBlank() || pref == SYSTEM_CODE) {
            return t("settings_language_system", "Follow System")
        }
        val norm = normalizeLocaleTag(pref)
        return nativeLabels[norm] ?: norm
    }

    private fun dictFor(locale: String): Map<String, String> = when (locale) {
        "zh-CN" -> zhStrings
        "zh-TW" -> zhTWStrings
        "ja" -> jaStrings
        "ko" -> koStrings
        "ru" -> ruStrings
        "es" -> esStrings
        "fr" -> frStrings
        "de" -> deStrings
        else -> enStrings
    }

    fun t(key: String, fallback: String = key): String {
        val primary = dictFor(activeLocale())
        return primary[key] ?: enStrings[key] ?: fallback
    }
}
