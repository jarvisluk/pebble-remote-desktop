package com.jarvislu.pebbleremotedesktop.ui.screens

import androidx.activity.compose.BackHandler
import androidx.annotation.DrawableRes
import androidx.compose.animation.Crossfade
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.NavigationBar
import androidx.compose.material3.NavigationBarItem
import androidx.compose.material3.NavigationRail
import androidx.compose.material3.NavigationRailItem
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
import androidx.compose.ui.unit.dp
import androidx.compose.ui.text.style.TextOverflow
import com.jarvislu.pebbleremotedesktop.data.RemoteAppState
import com.jarvislu.pebbleremotedesktop.i18n.PebbleI18n
import com.jarvislu.pebbleremotedesktop.ui.theme.PebbleIcon
import com.jarvislu.pebbleremotedesktop.ui.theme.PebbleIcons

private enum class MainTab(
    val i18nKey: String,
    val fallbackLabel: String,
    @DrawableRes val iconRes: Int,
) {
    Computers("nav_hosts", "Devices", PebbleIcons.DesktopWindows),
    Terminal("nav_terminal", "Terminal", PebbleIcons.Terminal),
    Vault("nav_vault", "Vault", PebbleIcons.Lock),
    Settings("nav_settings", "Settings", PebbleIcons.Settings);

    fun localizedLabel(): String = PebbleI18n.t(i18nKey, fallbackLabel)
}

@Composable
fun MainScreen(state: RemoteAppState) {
    val cs = MaterialTheme.colorScheme
    var activeTab by rememberSaveable { mutableStateOf(MainTab.Computers) }
    var isSessionOpen by rememberSaveable { mutableStateOf(false) }
    var showDiagnostics by rememberSaveable { mutableStateOf(false) }
    var returnToSessionAfterDiagnostics by rememberSaveable { mutableStateOf(false) }
    val snackbarHostState = remember { SnackbarHostState() }

    LaunchedEffect(state.showPairingModal) {
        if (state.showPairingModal) {
            if (isSessionOpen) {
                isSessionOpen = false
                state.exitDesktopSession()
            }
            showDiagnostics = false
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

    BackHandler(enabled = showDiagnostics) {
        if (
            resolveRemoteDesktopBackAction(
                showKeyboardBar = false,
                isDrawerOpen = false,
                showDiagnostics = showDiagnostics,
                isSessionOpen = isSessionOpen,
            ) == RemoteDesktopBackAction.CLOSE_DIAGNOSTICS
        ) {
            showDiagnostics = false
            if (returnToSessionAfterDiagnostics) {
                returnToSessionAfterDiagnostics = false
                isSessionOpen = true
            }
        }
    }

    // Back precedence inside an active session is handled innermost-first:
    // RemoteDesktopScreen consumes Back to dismiss SoftKeyboardBar -> close control drawer,
    // and only falls through here to exit the session once both are closed.
    BackHandler(enabled = isSessionOpen && !showDiagnostics) {
        if (
            resolveRemoteDesktopBackAction(
                showKeyboardBar = false,
                isDrawerOpen = false,
                showDiagnostics = showDiagnostics,
                isSessionOpen = isSessionOpen,
            ) == RemoteDesktopBackAction.EXIT_SESSION
        ) {
            isSessionOpen = false
            state.exitDesktopSession()
        }
    }

    fun selectTab(tab: MainTab) {
        activeTab = tab
        showDiagnostics = false
        returnToSessionAfterDiagnostics = false
        when (tab) {
            MainTab.Terminal -> {
                state.refreshTerminalTargetsAndSessions()
            }
            MainTab.Vault -> {
                state.loadVaultItems()
                state.loadAuditEvents()
            }
            MainTab.Computers -> {
                state.refreshMeshPeers()
            }
            MainTab.Settings -> {
                state.refreshMeshPeers()
                state.loadRemoteSettings()
            }
        }
    }

    Box(
        modifier = Modifier
            .fillMaxSize()
            .background(cs.background),
    ) {
        when {
            showDiagnostics -> {
                DiagnosticsScreen(
                    state = state,
                    onBack = {
                        showDiagnostics = false
                        if (returnToSessionAfterDiagnostics) {
                            returnToSessionAfterDiagnostics = false
                            isSessionOpen = true
                        }
                    },
                )
            }

            isSessionOpen -> {
                RemoteDesktopScreen(
                    state = state,
                    onExitSession = {
                        isSessionOpen = false
                        state.exitDesktopSession()
                    },
                    onOpenDiagnostics = {
                        returnToSessionAfterDiagnostics = true
                        isSessionOpen = false
                        showDiagnostics = true
                    },
                )
            }

            else -> {
                BoxWithConstraints(modifier = Modifier.fillMaxSize()) {
                    val useRail = maxWidth >= 600.dp

                    val contentBody: @Composable (Modifier) -> Unit = { mod ->
                        Crossfade(
                            targetState = activeTab,
                            label = "mainTabCrossfade",
                            modifier = mod,
                        ) { tab ->
                            when (tab) {
                                MainTab.Computers -> HostsScreen(
                                    state = state,
                                    onOpenDesktop = { isSessionOpen = true },
                                    onOpenTerminal = { target, name ->
                                        activeTab = MainTab.Terminal
                                        state.openNewTerminal(targetOverride = target, targetNameOverride = name)
                                    },
                                    onOpenSettings = { selectTab(MainTab.Settings) },
                                )
                                MainTab.Terminal -> TerminalScreen(state = state)
                                MainTab.Vault -> VaultScreen(state = state)
                                MainTab.Settings -> SettingsScreen(
                                    state = state,
                                    onOpenDiagnostics = {
                                        returnToSessionAfterDiagnostics = false
                                        showDiagnostics = true
                                    },
                                )
                            }
                        }
                    }

                    if (useRail) {
                        Row(modifier = Modifier.fillMaxSize()) {
                            NavigationRail(
                                containerColor = cs.surfaceContainer,
                                modifier = Modifier.fillMaxHeight(),
                            ) {
                                MainTab.entries.forEach { tab ->
                                    val selected = tab == activeTab
                                    val tabLabel = tab.localizedLabel()
                                    NavigationRailItem(
                                        selected = selected,
                                        onClick = { selectTab(tab) },
                                        icon = {
                                            PebbleIcon(
                                                iconRes = tab.iconRes,
                                                contentDescription = tabLabel,
                                                tint = if (selected) cs.onSecondaryContainer else cs.onSurfaceVariant,
                                                size = 22.dp,
                                            )
                                        },
                                        label = {
                                            Text(
                                                text = tabLabel,
                                                maxLines = 1,
                                                softWrap = false,
                                                overflow = TextOverflow.Ellipsis,
                                            )
                                        },
                                    )
                                }
                            }
                            Scaffold(
                                containerColor = cs.background,
                                snackbarHost = {
                                    SnackbarHost(hostState = snackbarHostState) { data ->
                                        Snackbar(
                                            snackbarData = data,
                                            shape = RoundedCornerShape(16.dp),
                                        )
                                    }
                                },
                                modifier = Modifier.weight(1f),
                            ) { innerPadding ->
                                contentBody(
                                    Modifier
                                        .fillMaxSize()
                                        .padding(innerPadding),
                                )
                            }
                        }
                    } else {
                        Scaffold(
                            containerColor = cs.background,
                            snackbarHost = {
                                SnackbarHost(hostState = snackbarHostState) { data ->
                                    Snackbar(
                                        snackbarData = data,
                                        shape = RoundedCornerShape(16.dp),
                                    )
                                }
                            },
                            bottomBar = {
                                NavigationBar(containerColor = cs.surfaceContainer) {
                                    MainTab.entries.forEach { tab ->
                                        val selected = tab == activeTab
                                        val tabLabel = tab.localizedLabel()
                                        NavigationBarItem(
                                            selected = selected,
                                            onClick = { selectTab(tab) },
                                            icon = {
                                                PebbleIcon(
                                                    iconRes = tab.iconRes,
                                                    contentDescription = tabLabel,
                                                    tint = if (selected) cs.onSecondaryContainer else cs.onSurfaceVariant,
                                                    size = 22.dp,
                                                )
                                            },
                                            label = {
                                                Text(
                                                    text = tabLabel,
                                                    maxLines = 1,
                                                    softWrap = false,
                                                    overflow = TextOverflow.Ellipsis,
                                                )
                                            },
                                        )
                                    }
                                }
                            },
                        ) { innerPadding ->
                            contentBody(
                                Modifier
                                    .fillMaxSize()
                                    .padding(innerPadding),
                            )
                        }
                    }
                }
            }
        }

        if (isSessionOpen || showDiagnostics) {
            SnackbarHost(
                hostState = snackbarHostState,
                modifier = Modifier
                    .align(Alignment.BottomCenter)
                    .navigationBarsPadding()
                    .padding(bottom = 16.dp),
            ) { data ->
                Snackbar(
                    snackbarData = data,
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
