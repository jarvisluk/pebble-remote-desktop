package com.jarvislu.pebbleremotedesktop.ui.screens

import androidx.activity.compose.BackHandler
import androidx.annotation.DrawableRes
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Snackbar
import androidx.compose.material3.SnackbarDuration
import androidx.compose.material3.SnackbarHost
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.jarvislu.pebbleremotedesktop.data.RemoteAppState
import com.jarvislu.pebbleremotedesktop.ui.theme.LocalPalette
import com.jarvislu.pebbleremotedesktop.ui.theme.PebbleDimens
import com.jarvislu.pebbleremotedesktop.ui.theme.PebbleIcon
import com.jarvislu.pebbleremotedesktop.ui.theme.PebbleIcons

private enum class MainTab(
    val label: String,
    @DrawableRes val iconRes: Int,
) {
    Computers("Computers", PebbleIcons.DesktopWindows),
    Vault("Vault", PebbleIcons.VpnKey),
    Settings("Settings", PebbleIcons.Settings),
}

@Composable
fun MainScreen(state: RemoteAppState) {
    val p = LocalPalette.current
    var activeTab by rememberSaveable { mutableStateOf(MainTab.Computers) }
    var isSessionOpen by rememberSaveable { mutableStateOf(false) }
    val snackbarHostState = remember { SnackbarHostState() }

    LaunchedEffect(state.showPairingModal) {
        if (state.showPairingModal) {
            isSessionOpen = false
            activeTab = MainTab.Computers
        }
    }

    LaunchedEffect(state.snackbarMessage) {
        val msg = state.snackbarMessage ?: return@LaunchedEffect
        snackbarHostState.showSnackbar(
            message = msg,
            duration = SnackbarDuration.Short,
        )
        state.clearSnackbar()
    }

    BackHandler(enabled = isSessionOpen) {
        isSessionOpen = false
    }

    Box(
        modifier = Modifier
            .fillMaxSize()
            .background(p.page),
    ) {
        if (isSessionOpen) {
            // L2 Fullscreen Remote Desktop Session (no bottom tab bar)
            RemoteDesktopScreen(
                state = state,
                onExitSession = { isSessionOpen = false },
            )
        } else {
            Scaffold(
                containerColor = p.page,
                snackbarHost = {
                    SnackbarHost(hostState = snackbarHostState) { data ->
                        Snackbar(
                            snackbarData = data,
                            containerColor = p.s1,
                            contentColor = p.text,
                            shape = RoundedCornerShape(16.dp),
                        )
                    }
                },
                bottomBar = {
                    PebbleBottomBar(
                        activeTab = activeTab,
                        onSelect = { tab ->
                            activeTab = tab
                            when (tab) {
                                MainTab.Vault -> {
                                    state.loadVaultItems()
                                    state.loadAuditEvents()
                                }
                                MainTab.Computers, MainTab.Settings -> {
                                    state.refreshMeshPeers()
                                }
                            }
                        },
                    )
                },
            ) { innerPadding ->
                Box(
                    modifier = Modifier
                        .fillMaxSize()
                        .padding(innerPadding)
                        .background(p.page),
                ) {
                    when (activeTab) {
                        MainTab.Computers -> HostsScreen(
                            state = state,
                            onOpenDesktop = { isSessionOpen = true },
                        )
                        MainTab.Vault -> VaultScreen(state = state)
                        MainTab.Settings -> HostSettingsScreen(state = state)
                    }
                }
            }
        }

        if (isSessionOpen) {
            SnackbarHost(
                hostState = snackbarHostState,
                modifier = Modifier
                    .align(Alignment.BottomCenter)
                    .navigationBarsPadding()
                    .padding(bottom = 16.dp),
            ) { data ->
                Snackbar(
                    snackbarData = data,
                    containerColor = p.s1,
                    contentColor = p.text,
                    shape = RoundedCornerShape(16.dp),
                )
            }
        }
    }

    if (state.showAutofillSheet) {
        AutofillBottomSheet(
            state = state,
            onDismiss = { state.closeAutofillSheet() },
        )
    }
}

@Composable
private fun PebbleBottomBar(
    activeTab: MainTab,
    onSelect: (MainTab) -> Unit,
) {
    val p = LocalPalette.current
    Box(
        modifier = Modifier
            .fillMaxWidth()
            .background(p.page)
            .border(width = 0.5.dp, color = p.s2)
            .navigationBarsPadding()
            .padding(horizontal = 24.dp, vertical = 8.dp),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.spacedBy(12.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            MainTab.entries.forEach { tab ->
                val selected = tab == activeTab
                val bg = if (selected) p.s1 else p.page
                val tint = if (selected) p.brand else p.mute
                Column(
                    modifier = Modifier
                        .weight(1f)
                        .clip(PebbleDimens.rowShape)
                        .background(bg)
                        .clickable { onSelect(tab) }
                        .padding(vertical = 8.dp),
                    horizontalAlignment = Alignment.CenterHorizontally,
                ) {
                    PebbleIcon(
                        iconRes = tab.iconRes,
                        contentDescription = tab.label,
                        tint = tint,
                        size = 21.dp,
                    )
                    Spacer(Modifier.height(3.dp))
                    Text(
                        text = tab.label,
                        color = if (selected) p.text else p.mute,
                        fontSize = 11.sp,
                        fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Medium,
                    )
                }
            }
        }
    }
}
