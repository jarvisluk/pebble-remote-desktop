package com.jarvislu.pebbleremotedesktop.ui.theme

import android.os.Build
import android.provider.Settings
import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.SwitchColors
import androidx.compose.material3.SwitchDefaults
import androidx.compose.material3.Typography
import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.dynamicDarkColorScheme
import androidx.compose.material3.dynamicLightColorScheme
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.compositionLocalOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.compose.LocalLifecycleOwner
import com.jarvislu.pebbleremotedesktop.data.ThemeMode

const val PEBBLE_BRAND_HEX = "#5A8EC8"

private fun parseRgb(hex: String): Triple<Double, Double, Double> {
    var s = hex.trim().removePrefix("#")
    if (s.length == 3) s = s.map { "$it$it" }.joinToString("")
    val v = s.toLongOrNull(16) ?: 0L
    return Triple(
        ((v shr 16) and 0xff).toDouble(),
        ((v shr 8) and 0xff).toDouble(),
        (v and 0xff).toDouble(),
    )
}

fun colorFromHex(hex: String): Color {
    val (r, g, b) = parseRgb(hex)
    return Color(
        red = (r / 255.0).toFloat(),
        green = (g / 255.0).toFloat(),
        blue = (b / 255.0).toFloat(),
        alpha = 1f,
    )
}

@Immutable
data class PebblePalette(
    val page: Color,
    val card: Color,
    val formCard: Color,
    val s1: Color,
    val s2: Color,
    val s3: Color,
    val text: Color,
    val text2: Color,
    val mute: Color,
    val brand: Color,
    val accent: Color,
    val onAccent: Color,
    val accentSoft: Color,
    val sel: Color,
    val pink: Color,
    val pinkInk: Color,
    val lilac: Color,
    val lilacInk: Color,
    val sage: Color,
    val sageInk: Color,
    val amberBg: Color,
    val busy: Color,
    val busyInk: Color,
    val danger: Color,
    val eye: Color,
    val mascotPrimary: Color,
    val mascotLocked: Color,
    val mascotError: Color,
    val mascotEye: Color,
    val stage: Color,
    val stagePill: Color,
    val stageText: Color,
    val stageMute: Color,
    val stageDangerBg: Color,
    val stageDangerInk: Color,
) {
    companion object {
        val Dark = PebblePalette(
            page = colorFromHex("#000000"),
            card = colorFromHex("#171717"),
            formCard = colorFromHex("#1c1c1e"),
            s1 = colorFromHex("#232323"),
            s2 = colorFromHex("#303030"),
            s3 = colorFromHex("#404040"),
            text = colorFromHex("#f3f1ee"),
            text2 = colorFromHex("#ccc7c1"),
            mute = colorFromHex("#948e88"),
            brand = colorFromHex("#7CB0E4"),
            accent = colorFromHex("#f3f1ee"),
            onAccent = colorFromHex("#171717"),
            accentSoft = colorFromHex("#2a2a2a"),
            sel = colorFromHex("#262626"),
            pink = colorFromHex("#2c1616"),
            pinkInk = colorFromHex("#ff6961"),
            lilac = colorFromHex("#24203a"),
            lilacInk = colorFromHex("#b7aaf5"),
            sage = colorFromHex("#14261c"),
            sageInk = colorFromHex("#30d158"),
            amberBg = colorFromHex("#2b2110"),
            busy = colorFromHex("#ff9f0a"),
            busyInk = colorFromHex("#ff9f0a"),
            danger = colorFromHex("#ff453a"),
            eye = colorFromHex("#1c1917"),
            mascotPrimary = colorFromHex("#7cb0e4"),
            mascotLocked = colorFromHex("#8b9cc7"),
            mascotError = colorFromHex("#e07a78"),
            mascotEye = colorFromHex("#1c1917"),
            stage = colorFromHex("#050505"),
            stagePill = colorFromHex("#232323"),
            stageText = colorFromHex("#f3f1ee"),
            stageMute = colorFromHex("#9b958f"),
            stageDangerBg = colorFromHex("#2c1616"),
            stageDangerInk = colorFromHex("#ff6961"),
        )

        val Light = PebblePalette(
            page = colorFromHex("#f6f5f2"),
            card = colorFromHex("#ffffff"),
            formCard = colorFromHex("#f0eee9"),
            s1 = colorFromHex("#eceae4"),
            s2 = colorFromHex("#dbd8d0"),
            s3 = colorFromHex("#c4c0b6"),
            text = colorFromHex("#1a1917"),
            text2 = colorFromHex("#4a4742"),
            mute = colorFromHex("#736e67"),
            brand = colorFromHex("#2E629E"),
            accent = colorFromHex("#1a1917"),
            onAccent = colorFromHex("#ffffff"),
            accentSoft = colorFromHex("#e6e4de"),
            sel = colorFromHex("#e8e6e0"),
            pink = colorFromHex("#fdecec"),
            pinkInk = colorFromHex("#c62828"),
            lilac = colorFromHex("#efecfc"),
            lilacInk = colorFromHex("#5946b2"),
            sage = colorFromHex("#e4f4eb"),
            sageInk = colorFromHex("#1b7f42"),
            amberBg = colorFromHex("#fef3dc"),
            busy = colorFromHex("#c47500"),
            busyInk = colorFromHex("#a45f00"),
            danger = colorFromHex("#d32f2f"),
            eye = colorFromHex("#ffffff"),
            mascotPrimary = colorFromHex("#5a8ec8"),
            mascotLocked = colorFromHex("#6d7da6"),
            mascotError = colorFromHex("#c4605e"),
            mascotEye = colorFromHex("#1c1917"),
            stage = colorFromHex("#090909"),
            stagePill = colorFromHex("#232323"),
            stageText = colorFromHex("#f3f1ee"),
            stageMute = colorFromHex("#9b958f"),
            stageDangerBg = colorFromHex("#2c1616"),
            stageDangerInk = colorFromHex("#ff6961"),
        )
    }
}

val LocalPalette = staticCompositionLocalOf { PebblePalette.Dark }
val LocalReduceMotion = staticCompositionLocalOf { false }
val LocalIsLifecycleStarted = compositionLocalOf { true }
val LocalIsDarkTheme = staticCompositionLocalOf { true }

object PebbleDimens {
    val gap = 8.dp
    val pad = 12.dp
    val barHeight = 48.dp
    val cardRadius = 24.dp
    val rowRadius = 12.dp
    val bubbleRadius = 20.dp
    val pillRadius = 999.dp
    val cardShape = RoundedCornerShape(cardRadius)
    val rowShape = RoundedCornerShape(rowRadius)
    val bubbleShape = RoundedCornerShape(bubbleRadius)
    val pillShape = RoundedCornerShape(pillRadius)
}

object PebbleFont {
    val caption = 12.sp
    val secondary = 14.sp
    val body = 16.sp
    val cardTitle = 16.sp
    val title = 20.sp
    val hero = 22.sp
}

val MonoFont = FontFamily.Monospace

private val PebbleTypography = Typography(
    titleLarge = TextStyle(fontSize = PebbleFont.hero, fontWeight = FontWeight.Bold, lineHeight = PebbleFont.hero * 1.27f),
    titleMedium = TextStyle(fontSize = PebbleFont.cardTitle, fontWeight = FontWeight.SemiBold, lineHeight = PebbleFont.cardTitle * 1.45f),
    titleSmall = TextStyle(fontSize = PebbleFont.secondary, fontWeight = FontWeight.Medium, lineHeight = PebbleFont.secondary * 1.43f),
    bodyLarge = TextStyle(fontSize = PebbleFont.body, fontWeight = FontWeight.Normal, lineHeight = PebbleFont.body * 1.5f),
    bodyMedium = TextStyle(fontSize = PebbleFont.secondary, fontWeight = FontWeight.Normal, lineHeight = PebbleFont.secondary * 1.43f),
    bodySmall = TextStyle(fontSize = PebbleFont.caption, fontWeight = FontWeight.Normal, lineHeight = PebbleFont.caption * 1.35f),
    labelLarge = TextStyle(fontSize = PebbleFont.secondary, fontWeight = FontWeight.SemiBold, lineHeight = PebbleFont.secondary * 1.43f),
    labelMedium = TextStyle(fontSize = PebbleFont.caption, fontWeight = FontWeight.Medium, lineHeight = PebbleFont.caption * 1.35f),
    labelSmall = TextStyle(fontSize = 11.sp, fontWeight = FontWeight.Medium, lineHeight = 16.sp),
)

@Composable
fun resolveDarkTheme(themeMode: ThemeMode): Boolean = when (themeMode) {
    ThemeMode.System -> isSystemInDarkTheme()
    ThemeMode.Dark -> true
    ThemeMode.Light -> false
}

@Composable
fun PebbleTheme(
    themeMode: ThemeMode = ThemeMode.System,
    dynamicColor: Boolean = true,
    content: @Composable () -> Unit,
) {
    val context = LocalContext.current
    val isDark = resolveDarkTheme(themeMode)
    val reduceMotion = remember(context) {
        runCatching {
            Settings.Global.getFloat(context.contentResolver, Settings.Global.ANIMATOR_DURATION_SCALE, 1f) <= 0f
        }.getOrDefault(false)
    }
    val lifecycleOwner = LocalLifecycleOwner.current
    var isLifecycleStarted by remember(lifecycleOwner) {
        mutableStateOf(lifecycleOwner.lifecycle.currentState.isAtLeast(Lifecycle.State.STARTED))
    }
    DisposableEffect(lifecycleOwner) {
        val obs = LifecycleEventObserver { _, _ ->
            isLifecycleStarted = lifecycleOwner.lifecycle.currentState.isAtLeast(Lifecycle.State.STARTED)
        }
        lifecycleOwner.lifecycle.addObserver(obs)
        onDispose { lifecycleOwner.lifecycle.removeObserver(obs) }
    }

    val useDynamic = dynamicColor && Build.VERSION.SDK_INT >= Build.VERSION_CODES.S
    val colorScheme = remember(isDark, useDynamic, context) {
        if (useDynamic && Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
            if (isDark) dynamicDarkColorScheme(context) else dynamicLightColorScheme(context)
        } else {
            val base = if (isDark) PebblePalette.Dark else PebblePalette.Light
            if (isDark) {
                darkColorScheme(
                    primary = base.brand,
                    onPrimary = base.eye,
                    primaryContainer = base.sage,
                    onPrimaryContainer = base.text,
                    secondary = base.brand,
                    onSecondary = base.eye,
                    secondaryContainer = base.s1,
                    onSecondaryContainer = base.text,
                    background = base.page,
                    onBackground = base.text,
                    surface = base.card,
                    onSurface = base.text,
                    surfaceVariant = base.s1,
                    onSurfaceVariant = base.text2,
                    surfaceContainerLowest = base.page,
                    surfaceContainerLow = base.card,
                    surfaceContainer = base.card,
                    surfaceContainerHigh = base.s1,
                    surfaceContainerHighest = base.s2,
                    outline = base.mute,
                    outlineVariant = base.s2,
                    error = base.danger,
                    onError = Color.White,
                    errorContainer = base.pink,
                    onErrorContainer = base.pinkInk,
                )
            } else {
                lightColorScheme(
                    primary = base.brand,
                    onPrimary = Color.White,
                    primaryContainer = base.sage,
                    onPrimaryContainer = base.text,
                    secondary = base.brand,
                    onSecondary = Color.White,
                    secondaryContainer = base.s1,
                    onSecondaryContainer = base.text,
                    background = base.page,
                    onBackground = base.text,
                    surface = base.card,
                    onSurface = base.text,
                    surfaceVariant = base.s1,
                    onSurfaceVariant = base.text2,
                    surfaceContainerLowest = base.card,
                    surfaceContainerLow = base.page,
                    surfaceContainer = base.card,
                    surfaceContainerHigh = base.s1,
                    surfaceContainerHighest = base.s2,
                    outline = base.mute,
                    outlineVariant = base.s2,
                    error = base.danger,
                    onError = Color.White,
                    errorContainer = base.pink,
                    onErrorContainer = base.pinkInk,
                )
            }
        }
    }

    val pal = remember(isDark, useDynamic, colorScheme) {
        val base = if (isDark) PebblePalette.Dark else PebblePalette.Light
        if (useDynamic) {
            base.copy(
                page = colorScheme.background,
                card = colorScheme.surfaceContainer,
                formCard = colorScheme.surfaceContainerHigh,
                s1 = colorScheme.surfaceContainerHigh,
                s2 = colorScheme.outlineVariant,
                text = colorScheme.onSurface,
                text2 = colorScheme.onSurfaceVariant,
                brand = colorScheme.primary,
                eye = colorScheme.onPrimary,
            )
        } else {
            base
        }
    }

    CompositionLocalProvider(
        LocalPalette provides pal,
        LocalReduceMotion provides reduceMotion,
        LocalIsLifecycleStarted provides isLifecycleStarted,
        LocalIsDarkTheme provides isDark,
    ) {
        MaterialTheme(
            colorScheme = colorScheme,
            typography = PebbleTypography,
            content = content,
        )
    }
}

/**
 * High-contrast Switch colors for both Dark Mode and Light Mode.
 * Ensures the checked track and unchecked thumb/border remain clearly legible
 * against dark card surfaces (#171717 / #1c1c1e) as well as light surfaces.
 */
@Composable
fun pebbleSwitchColors(): SwitchColors {
    val cs = MaterialTheme.colorScheme
    return SwitchDefaults.colors(
        checkedThumbColor = cs.onPrimary,
        checkedTrackColor = cs.primary,
        checkedBorderColor = cs.primary,
        uncheckedThumbColor = cs.onSurfaceVariant,
        uncheckedTrackColor = cs.surfaceContainerHighest,
        uncheckedBorderColor = cs.outline,
    )
}
