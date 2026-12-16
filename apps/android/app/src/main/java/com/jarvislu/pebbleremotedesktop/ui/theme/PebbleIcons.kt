package com.jarvislu.pebbleremotedesktop.ui.theme

import androidx.annotation.DrawableRes
import androidx.compose.foundation.layout.size
import androidx.compose.material3.Icon
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.jarvislu.pebbleremotedesktop.R

object PebbleIcons {
    @DrawableRes val Add: Int = R.drawable.ms_add
    @DrawableRes val ArrowBack: Int = R.drawable.ms_arrow_back
    @DrawableRes val Check: Int = R.drawable.ms_check
    @DrawableRes val CheckCircle: Int = R.drawable.ms_check_circle
    @DrawableRes val Close: Int = R.drawable.ms_close
    @DrawableRes val CloseFullscreen: Int = R.drawable.ms_close_fullscreen
    @DrawableRes val Computer: Int = R.drawable.ms_computer
    @DrawableRes val ContentPaste: Int = R.drawable.ms_content_paste
    @DrawableRes val DeleteOutline: Int = R.drawable.ms_delete_outline
    @DrawableRes val DesktopWindows: Int = R.drawable.ms_desktop_windows
    @DrawableRes val Devices: Int = R.drawable.ms_devices
    @DrawableRes val ExpandLess: Int = R.drawable.ms_expand_less
    @DrawableRes val ExpandMore: Int = R.drawable.ms_expand_more
    @DrawableRes val Hub: Int = R.drawable.ms_hub
    @DrawableRes val Keyboard: Int = R.drawable.ms_keyboard
    @DrawableRes val List: Int = R.drawable.ms_list
    @DrawableRes val MoreVert: Int = R.drawable.ms_more_vert
    @DrawableRes val OpenInFull: Int = R.drawable.ms_open_in_full
    @DrawableRes val PanTool: Int = R.drawable.ms_pan_tool
    @DrawableRes val Pause: Int = R.drawable.ms_pause
    @DrawableRes val PlayArrow: Int = R.drawable.ms_play_arrow
    @DrawableRes val Public: Int = R.drawable.ms_public
    @DrawableRes val Refresh: Int = R.drawable.ms_refresh
    @DrawableRes val Schedule: Int = R.drawable.ms_schedule
    @DrawableRes val Search: Int = R.drawable.ms_search
    @DrawableRes val Settings: Int = R.drawable.ms_settings
    @DrawableRes val Star: Int = R.drawable.ms_star
    @DrawableRes val Stop: Int = R.drawable.ms_stop
    @DrawableRes val SyncProblem: Int = R.drawable.ms_sync_problem
    @DrawableRes val Tune: Int = R.drawable.ms_tune
    @DrawableRes val Visibility: Int = R.drawable.ms_visibility
    @DrawableRes val VisibilityOff: Int = R.drawable.ms_visibility_off
    @DrawableRes val VpnKey: Int = R.drawable.ms_vpn_key
    @DrawableRes val Warning: Int = R.drawable.ms_warning
}

@Composable
fun PebbleIcon(
    @DrawableRes iconRes: Int,
    contentDescription: String?,
    modifier: Modifier = Modifier,
    size: Dp = 20.dp,
    tint: Color = LocalPalette.current.text,
) {
    Icon(
        painter = painterResource(iconRes),
        contentDescription = contentDescription,
        tint = tint,
        modifier = modifier.size(size),
    )
}
