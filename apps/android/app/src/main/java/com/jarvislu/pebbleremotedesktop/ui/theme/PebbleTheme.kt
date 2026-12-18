package com.jarvislu.pebbleremotedesktop.ui.theme

import android.os.Build
import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.SwitchColors
import androidx.compose.material3.SwitchDefaults
import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.dynamicDarkColorScheme
import androidx.compose.material3.dynamicLightColorScheme
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.remember
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import com.jarvislu.pebbleremotedesktop.data.ThemeMode

const val PEBBLE_BRAND_HEX = "#5A8EC8"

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
            page = PebbleDarkColors.page,
            card = PebbleDarkColors.card,
            formCard = PebbleDarkColors.formCard,
            s1 = PebbleDarkColors.s1,
            s2 = PebbleDarkColors.s2,
            s3 = PebbleDarkColors.s3,
            text = PebbleDarkColors.text,
            text2 = PebbleDarkColors.text2,
            mute = PebbleDarkColors.mute,
            brand = colorFromHex("#7CB0E4"),
            accent = PebbleDarkColors.accent,
            onAccent = PebbleDarkColors.onAccent,
            accentSoft = PebbleDarkColors.accentSoft,
            sel = PebbleDarkColors.sel,
            pink = PebbleDarkColors.pink,
            pinkInk = PebbleDarkColors.pinkInk,
            lilac = PebbleDarkColors.lilac,
            lilacInk = PebbleDarkColors.lilacInk,
            sage = PebbleDarkColors.sage,
            sageInk = PebbleDarkColors.sageInk,
            amberBg = colorFromHex("#2b2110"),
            busy = PebbleDarkColors.busy,
            busyInk = PebbleDarkColors.busyInk,
            danger = PebbleDarkColors.danger,
            eye = PebbleDarkColors.eye,
            mascotPrimary = colorFromHex("#7cb0e4"),
            mascotLocked = colorFromHex("#8b9cc7"),
            mascotError = colorFromHex("#e07a78"),
            mascotEye = colorFromHex("#1c1917"),
            stage = PebbleDarkColors.stage,
            stagePill = PebbleDarkColors.stagePill,
            stageText = PebbleDarkColors.stageText,
            stageMute = PebbleDarkColors.stageMute,
            stageDangerBg = PebbleDarkColors.stageDangerBg,
            stageDangerInk = PebbleDarkColors.stageDangerInk,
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
val LocalIsDarkTheme = staticCompositionLocalOf { true }

object PebbleDimens {
    val gap = PebbleDimensCore.gap
    val pad = PebbleDimensCore.pad
    val barHeight = PebbleDimensCore.barHeight
    val cardRadius = PebbleDimensCore.cardRadius
    val rowRadius = PebbleDimensCore.rowRadius
    val bubbleRadius = PebbleDimensCore.bubbleRadius
    val pillRadius = 999.dp
    val cardShape = PebbleDimensCore.cardShape
    val rowShape = PebbleDimensCore.rowShape
    val bubbleShape = PebbleDimensCore.bubbleShape
    val pillShape = RoundedCornerShape(pillRadius)
}

private val PebbleTypography = pebbleTypography(titleMediumLineHeightScale = 1.45f)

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
    val reduceMotion = rememberReduceMotion()
    val isLifecycleStarted = rememberIsLifecycleStarted()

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
