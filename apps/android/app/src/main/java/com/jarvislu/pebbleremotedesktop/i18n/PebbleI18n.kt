package com.jarvislu.pebbleremotedesktop.i18n

import java.util.Locale

internal object PebbleI18n {
    fun t(key: String, fallback: String = key): String {
        val isZh = Locale.getDefault().language.equals("zh", ignoreCase = true)
        val primary = if (isZh) zhStrings else enStrings
        return primary[key] ?: enStrings[key] ?: fallback
    }
}
