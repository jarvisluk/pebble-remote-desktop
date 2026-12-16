package com.jarvislu.pebbleremotedesktop.ui.theme

import android.provider.Settings
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Typography
import androidx.compose.material3.darkColorScheme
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

const val PEBBLE_BRAND_HEX = "#7aaa98"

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
            brand = colorFromHex(PEBBLE_BRAND_HEX),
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
            stage = colorFromHex("#050505"),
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
fun PebbleTheme(
    content: @Composable () -> Unit,
) {
    val context = LocalContext.current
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

    val pal = PebblePalette.Dark
    val colorScheme = remember(pal) {
        darkColorScheme(
            primary = pal.accent,
            onPrimary = pal.onAccent,
            primaryContainer = pal.accentSoft,
            onPrimaryContainer = pal.text,
            secondary = pal.brand,
            onSecondary = pal.eye,
            secondaryContainer = pal.s1,
            onSecondaryContainer = pal.text,
            background = pal.page,
            onBackground = pal.text,
            surface = pal.card,
            onSurface = pal.text,
            surfaceVariant = pal.s1,
            onSurfaceVariant = pal.text2,
            surfaceContainerLowest = pal.page,
            surfaceContainerLow = pal.card,
            surfaceContainer = pal.card,
            surfaceContainerHigh = pal.s1,
            surfaceContainerHighest = pal.s2,
            outline = pal.s2,
            outlineVariant = pal.s2,
            error = pal.danger,
            onError = Color.White,
            errorContainer = pal.pink,
            onErrorContainer = pal.pinkInk,
        )
    }

    CompositionLocalProvider(
        LocalPalette provides pal,
        LocalReduceMotion provides reduceMotion,
        LocalIsLifecycleStarted provides isLifecycleStarted,
    ) {
        MaterialTheme(
            colorScheme = colorScheme,
            typography = PebbleTypography,
            content = content,
        )
    }
}
