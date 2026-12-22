package com.jarvislu.pebbleremotedesktop.ui.components

import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.jarvislu.pebbleremotedesktop.data.GuestSession
import com.jarvislu.pebbleremotedesktop.data.RemoteClient
import com.jarvislu.pebbleremotedesktop.i18n.PebbleI18n
import com.jarvislu.pebbleremotedesktop.ui.theme.LocalPalette
import com.jarvislu.pebbleremotedesktop.ui.theme.PebbleDimens
import com.jarvislu.pebbleremotedesktop.ui.theme.PebbleIcon
import com.jarvislu.pebbleremotedesktop.ui.theme.PebbleIcons
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

private const val GUEST_SECURITY_BAR_COLLAPSE_MS = 5_000L

@Composable
fun GuestSecurityBar(
    session: GuestSession?,
    client: RemoteClient,
    hostUrl: String,
    modifier: Modifier = Modifier,
    onSessionChange: (GuestSession?) -> Unit,
) {
    if (session == null || !session.state.isSecurityBarVisible) return

    val p = LocalPalette.current
    val scope = rememberCoroutineScope()
    var collapsed by remember(session.sessionId) { mutableStateOf(false) }
    var interactionNonce by remember(session.sessionId) { mutableIntStateOf(0) }
    var busyAction by remember { mutableStateOf<String?>(null) }

    LaunchedEffect(session.sessionId, collapsed, interactionNonce) {
        if (!collapsed) {
            delay(GUEST_SECURITY_BAR_COLLAPSE_MS)
            collapsed = true
        }
    }

    val isPaused = session.pausedInput
    val isPreempted = session.ownerPriorityPreempted
    val dotColor = if (isPaused || isPreempted) p.busy else p.brand

    AnimatedContent(
        targetState = collapsed,
        transitionSpec = { fadeIn() togetherWith fadeOut() },
        label = "guest_security_bar_mode",
        modifier = modifier,
    ) { isCollapsed ->
        if (isCollapsed) {
            Surface(
                shape = PebbleDimens.pillShape,
                color = p.card.copy(alpha = 0.96f),
                shadowElevation = 6.dp,
                modifier = Modifier
                    .clip(PebbleDimens.pillShape)
                    .border(0.75.dp, p.s2, PebbleDimens.pillShape)
                    .clickable {
                        collapsed = false
                        interactionNonce++
                    },
            ) {
                Row(
                    modifier = Modifier.padding(horizontal = 12.dp, vertical = 8.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    Box(
                        modifier = Modifier
                            .size(8.dp)
                            .clip(CircleShape)
                            .background(dotColor),
                    )
                    Text(
                        text = PebbleI18n.t("guest_control_bar_title", "Assistance Active"),
                        color = p.text,
                        fontSize = 12.sp,
                        fontWeight = FontWeight.SemiBold,
                        maxLines = 1,
                    )
                }
            }
        } else {
            Surface(
                shape = RoundedCornerShape(16.dp),
                color = p.card.copy(alpha = 0.96f),
                shadowElevation = 8.dp,
                modifier = Modifier
                    .fillMaxWidth()
                    .border(0.75.dp, p.s2, RoundedCornerShape(16.dp)),
            ) {
                Column(
                    modifier = Modifier.padding(horizontal = 12.dp, vertical = 10.dp),
                    verticalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.SpaceBetween,
                    ) {
                        Row(
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(8.dp),
                            modifier = Modifier.weight(1f),
                        ) {
                            Box(
                                modifier = Modifier
                                    .size(8.dp)
                                    .clip(CircleShape)
                                    .background(dotColor),
                            )
                            Text(
                                text = PebbleI18n.t("guest_control_bar_title", "Assistance Active"),
                                color = p.text,
                                fontSize = 13.sp,
                                fontWeight = FontWeight.Bold,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }
                        Box(
                            modifier = Modifier
                                .size(28.dp)
                                .clip(CircleShape)
                                .clickable { collapsed = true },
                            contentAlignment = Alignment.Center,
                        ) {
                            PebbleIcon(
                                iconRes = PebbleIcons.Close,
                                contentDescription = PebbleI18n.t("action_close", "Close"),
                                tint = p.mute,
                                size = 15.dp,
                            )
                        }
                    }

                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.spacedBy(6.dp),
                    ) {
                        OutlinedButton(
                            onClick = {
                                if (busyAction != null) return@OutlinedButton
                                interactionNonce++
                                scope.launch {
                                    busyAction = "pause"
                                    runCatching { client.pauseGuestSession(hostUrl, !isPaused) }
                                        .onSuccess { onSessionChange(it.toDomainSession()) }
                                    busyAction = null
                                }
                            },
                            enabled = busyAction == null,
                            shape = PebbleDimens.pillShape,
                            contentPadding = PaddingValues(horizontal = 10.dp, vertical = 4.dp),
                            colors = ButtonDefaults.outlinedButtonColors(
                                containerColor = if (isPaused) p.amberBg else p.s1,
                            ),
                            modifier = Modifier.weight(1f),
                        ) {
                            Text(
                                text = if (isPaused) {
                                    PebbleI18n.t("guest_resume_input", "Resume Control")
                                } else {
                                    PebbleI18n.t("guest_pause_input", "Pause Control")
                                },
                                color = if (isPaused) p.busyInk else p.text,
                                fontSize = 11.sp,
                                fontWeight = FontWeight.SemiBold,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }

                        OutlinedButton(
                            onClick = {
                                if (busyAction != null) return@OutlinedButton
                                interactionNonce++
                                scope.launch {
                                    busyAction = "blackout"
                                    runCatching { client.blackoutGuestSession(hostUrl, !session.screenBlackout) }
                                        .onSuccess { onSessionChange(it.toDomainSession()) }
                                    busyAction = null
                                }
                            },
                            enabled = busyAction == null,
                            shape = PebbleDimens.pillShape,
                            contentPadding = PaddingValues(horizontal = 10.dp, vertical = 4.dp),
                            colors = ButtonDefaults.outlinedButtonColors(
                                containerColor = if (session.screenBlackout) p.amberBg else p.s1,
                            ),
                            modifier = Modifier.weight(1f),
                        ) {
                            Text(
                                text = PebbleI18n.t("guest_blackout_screen", "Blackout Screen"),
                                color = if (session.screenBlackout) p.busyInk else p.text,
                                fontSize = 11.sp,
                                fontWeight = FontWeight.SemiBold,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }

                        OutlinedButton(
                            onClick = {
                                if (busyAction != null) return@OutlinedButton
                                scope.launch {
                                    busyAction = "end"
                                    runCatching { client.deleteGuestSession(hostUrl) }
                                        .onSuccess { onSessionChange(null) }
                                    busyAction = null
                                }
                            },
                            enabled = busyAction == null,
                            shape = PebbleDimens.pillShape,
                            contentPadding = PaddingValues(horizontal = 10.dp, vertical = 4.dp),
                            colors = ButtonDefaults.outlinedButtonColors(containerColor = p.pink),
                        ) {
                            Text(
                                text = PebbleI18n.t("guest_end_session", "End Session"),
                                color = p.pinkInk,
                                fontSize = 11.sp,
                                fontWeight = FontWeight.SemiBold,
                                maxLines = 1,
                            )
                        }
                    }

                    if (isPreempted) {
                        Text(
                            text = PebbleI18n.t(
                                "guest_owner_preempted",
                                "Local input detected — remote control paused briefly",
                            ),
                            color = p.busyInk,
                            fontSize = 11.sp,
                            modifier = Modifier
                                .fillMaxWidth()
                                .clip(RoundedCornerShape(8.dp))
                                .background(p.amberBg)
                                .padding(horizontal = 10.dp, vertical = 6.dp),
                        )
                    }
                }
            }
        }
    }
}
