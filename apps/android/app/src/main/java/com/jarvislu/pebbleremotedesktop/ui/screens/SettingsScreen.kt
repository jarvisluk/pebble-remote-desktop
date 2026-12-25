package com.jarvislu.pebbleremotedesktop.ui.screens

import android.os.Build
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.selection.selectableGroup
import androidx.compose.foundation.verticalScroll
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.FilledTonalButton
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.IconButton
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.ListItem
import androidx.compose.material3.ListItemDefaults
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.RadioButton
import androidx.compose.material3.Scaffold
import androidx.compose.material3.SegmentedButton
import androidx.compose.material3.SegmentedButtonDefaults
import androidx.compose.material3.SingleChoiceSegmentedButtonRow
import androidx.compose.material3.Slider
import androidx.compose.material3.Surface
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.TopAppBarDefaults
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.jarvislu.pebbleremotedesktop.BuildConfig
import com.jarvislu.pebbleremotedesktop.data.ApkSelfUpdater
import com.jarvislu.pebbleremotedesktop.data.ApkUpdatePhase
import com.jarvislu.pebbleremotedesktop.data.BiometricAuthHelper
import com.jarvislu.pebbleremotedesktop.data.BiometricSessionCache
import com.jarvislu.pebbleremotedesktop.data.BiometricToggleGuard
import com.jarvislu.pebbleremotedesktop.data.MeshPeer
import com.jarvislu.pebbleremotedesktop.data.QualityPreset
import com.jarvislu.pebbleremotedesktop.data.RemoteAppState
import com.jarvislu.pebbleremotedesktop.data.SavedHost
import com.jarvislu.pebbleremotedesktop.data.ThemeMode
import com.jarvislu.pebbleremotedesktop.data.TouchInputMode
import com.jarvislu.pebbleremotedesktop.data.hostDisplayLabel
import com.jarvislu.pebbleremotedesktop.data.normalizeMeshHostUrl
import com.jarvislu.pebbleremotedesktop.i18n.PebbleI18n
import com.jarvislu.pebbleremotedesktop.ui.theme.LocalPalette
import com.jarvislu.pebbleremotedesktop.ui.theme.MonoFont
import com.jarvislu.pebbleremotedesktop.ui.theme.pebbleSwitchColors
import com.jarvislu.pebbleremotedesktop.ui.theme.PebbleDimens
import com.jarvislu.pebbleremotedesktop.ui.theme.PebbleIcon
import com.jarvislu.pebbleremotedesktop.ui.theme.PebbleIcons
import java.util.Locale

private val FPS_OPTIONS = listOf(15, 30, 60, 120)
private val CLIPBOARD_CLEAR_OPTIONS = listOf(
    30 to "30 seconds",
    60 to "60 seconds",
    120 to "120 seconds",
    0 to "Off",
)

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun SettingsScreen(
    state: RemoteAppState,
    onOpenDiagnostics: () -> Unit,
) {
    val cs = MaterialTheme.colorScheme
    val p = LocalPalette.current
    val context = LocalContext.current
    val biometricToggleGuard = remember { BiometricToggleGuard() }
    var biometricAuthInProgress by remember { mutableStateOf(false) }

    val discoveredLanHosts by state.lanDiscovery.discoveredHosts.collectAsState()
    val isScanningLan by state.lanDiscovery.isScanning.collectAsState()
    val lanError by state.lanDiscovery.error.collectAsState()

    var showAddHostDialog by remember { mutableStateOf(false) }
    var showAdvancedConnection by remember { mutableStateOf(false) }
    var pendingDeleteHost by remember { mutableStateOf<SavedHost?>(null) }
    var pendingRevokePeer by remember { mutableStateOf<MeshPeer?>(null) }
    var showLeaveNetworkDialog by remember { mutableStateOf(false) }

    var showQualityDialog by remember { mutableStateOf(false) }
    var showFpsDialog by remember { mutableStateOf(false) }
    var showPointerModeDialog by remember { mutableStateOf(false) }
    var showClipboardDialog by remember { mutableStateOf(false) }
    var showThemeDialog by remember { mutableStateOf(false) }
    var showLanguageDialog by remember { mutableStateOf(false) }

    DisposableEffect(Unit) {
        onDispose { state.lanDiscovery.stopScan() }
    }

    Scaffold(
        modifier = Modifier
            .fillMaxSize()
            .statusBarsPadding(),
        containerColor = cs.background,
        contentWindowInsets = WindowInsets(0, 0, 0, 0),
        topBar = {
            TopAppBar(
                windowInsets = WindowInsets(0, 0, 0, 0),
                title = {
                    Text(
                        text = PebbleI18n.t("settings_title", "Settings"),
                        style = MaterialTheme.typography.titleLarge,
                        fontWeight = FontWeight.Bold,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                },
                actions = {
                    IconButton(
                        onClick = {
                            state.refreshMetadataOnly()
                            state.showToast("Refreshing host & settings…")
                        },
                    ) {
                        if (state.isRefreshingHost || state.isSyncingSettings) {
                            CircularProgressIndicator(
                                modifier = Modifier.size(18.dp),
                                strokeWidth = 2.dp,
                                color = cs.primary,
                            )
                        } else {
                            PebbleIcon(
                                iconRes = PebbleIcons.Refresh,
                                contentDescription = "Refresh",
                                tint = cs.onSurfaceVariant,
                                size = 22.dp,
                            )
                        }
                    }
                },
                colors = TopAppBarDefaults.topAppBarColors(
                    containerColor = cs.background,
                    titleContentColor = cs.onBackground,
                ),
            )
        },
    ) { innerPadding ->
        LazyColumn(
            modifier = Modifier
                .fillMaxSize()
                .padding(innerPadding),
            contentPadding = PaddingValues(horizontal = 16.dp, vertical = 8.dp),
            verticalArrangement = Arrangement.spacedBy(16.dp),
        ) {
            // =================================================================
            // Group 1: System Permissions (macOS Host TCC only)
            // =================================================================
            val currentHost = state.hostInfo
            if (currentHost != null) {
                val requiresMacOSPerms = currentHost.isMacOSHost
                item(key = "group-permissions") {
                    SettingsSectionHeader(title = "System Permissions")
                    SettingsCard {
                        HostPermissionListItem(
                            title = PebbleI18n.t("settings_perm_screen_recording", "Screen Recording"),
                            subtitle = "Required for remote desktop capture",
                            granted = if (requiresMacOSPerms) currentHost.permissions.screenRecording else null,
                            notRequired = !requiresMacOSPerms,
                            onRequest = { state.requestHostPermission("screen_recording") },
                        )
                        HorizontalDivider(color = cs.outlineVariant)
                        HostPermissionListItem(
                            title = "Accessibility (AX)",
                            subtitle = "Required for HID control & Smart Autofill",
                            granted = if (requiresMacOSPerms) currentHost.permissions.accessibility else null,
                            notRequired = !requiresMacOSPerms,
                            onRequest = { state.requestHostPermission("accessibility") },
                        )
                    }
                }
            }

            // =================================================================
            // Group 2: Paired Devices (AGENTS.md: Revoke tucked in ••• + AlertDialog)
            // =================================================================
            item(key = "group-peers") {
                SettingsSectionHeader(
                    title = "Paired Devices (${state.meshPeers.size})",
                    actionLabel = if (state.isLoadingMeshPeers) "Syncing…" else "Refresh",
                    onAction = { state.refreshMeshPeers() },
                )
                SettingsCard {
                    if (state.meshPeers.isEmpty()) {
                        ListItem(
                            headlineContent = {
                                Text(if (state.isLoadingMeshPeers) "Syncing paired devices…" else "No paired devices")
                            },
                            supportingContent = {
                                Text(state.meshPeersError ?: "Use QR Mesh Pair on the Computers tab to pair devices.")
                            },
                            leadingContent = {
                                PebbleIcon(
                                    iconRes = PebbleIcons.Devices,
                                    contentDescription = null,
                                    tint = cs.onSurfaceVariant,
                                )
                            },
                            colors = ListItemDefaults.colors(containerColor = cs.surfaceContainer),
                        )
                    } else {
                        state.meshPeers.forEachIndexed { idx, peer ->
                            if (idx > 0) HorizontalDivider(color = cs.outlineVariant)
                            val isRevoking = peer.id in state.revokingPeerIds
                            var menuExpanded by remember(peer.id) { mutableStateOf(false) }

                            ListItem(
                                headlineContent = {
                                    Row(
                                        verticalAlignment = Alignment.CenterVertically,
                                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                                    ) {
                                        Surface(
                                            shape = CircleShape,
                                            color = if (peer.online) p.sageInk else cs.outline,
                                            modifier = Modifier.size(8.dp),
                                        ) {}
                                        Text(
                                            text = peer.displayName,
                                            maxLines = 1,
                                            overflow = TextOverflow.Ellipsis,
                                        )
                                    }
                                },
                                supportingContent = {
                                    val osLabel = peer.osBadge.ifBlank { "Device" }
                                    val statusText = if (peer.online) "Online" else "Offline"
                                    Text("$osLabel · $statusText")
                                },
                                leadingContent = {
                                    PebbleIcon(
                                        iconRes = PebbleIcons.Devices,
                                        contentDescription = null,
                                        tint = if (peer.online) cs.primary else cs.onSurfaceVariant,
                                    )
                                },
                                trailingContent = {
                                    if (isRevoking) {
                                        CircularProgressIndicator(
                                            modifier = Modifier.size(18.dp),
                                            strokeWidth = 2.dp,
                                            color = cs.error,
                                        )
                                    } else {
                                        Box {
                                            IconButton(onClick = { menuExpanded = true }) {
                                                PebbleIcon(
                                                    iconRes = PebbleIcons.MoreVert,
                                                    contentDescription = "Device actions",
                                                    tint = cs.onSurfaceVariant,
                                                )
                                            }
                                            DropdownMenu(
                                                expanded = menuExpanded,
                                                onDismissRequest = { menuExpanded = false },
                                            ) {
                                                DropdownMenuItem(
                                                    text = {
                                                        Text(
                                                            text = "Revoke Device",
                                                            color = cs.error,
                                                            fontWeight = FontWeight.Medium,
                                                        )
                                                    },
                                                    leadingIcon = {
                                                        PebbleIcon(
                                                            iconRes = PebbleIcons.DeleteOutline,
                                                            contentDescription = null,
                                                            tint = cs.error,
                                                            size = 18.dp,
                                                        )
                                                    },
                                                    onClick = {
                                                        menuExpanded = false
                                                        pendingRevokePeer = peer
                                                    },
                                                )
                                            }
                                        }
                                    }
                                },
                                colors = ListItemDefaults.colors(containerColor = cs.surfaceContainer),
                            )
                        }
                    }
                }
            }

            // =================================================================
            // Group 3: Remote Desktop & Input
            // =================================================================
            item(key = "group-desktop-input") {
                SettingsSectionHeader(
                    title = "Remote Desktop & Input",
                    badge = if (!state.remoteSettingsSupported && state.hostUrl.isNotBlank()) "Local Only" else null,
                )
                SettingsCard {
                    ListItem(
                        modifier = Modifier.clickable { showQualityDialog = true },
                        headlineContent = { Text("Default Quality Preset") },
                        supportingContent = { Text(state.qualityPreset.label) },
                        leadingContent = {
                            PebbleIcon(iconRes = PebbleIcons.Tune, contentDescription = null, tint = cs.onSurfaceVariant)
                        },
                        colors = ListItemDefaults.colors(containerColor = cs.surfaceContainer),
                    )
                    HorizontalDivider(color = cs.outlineVariant)
                    ListItem(
                        modifier = Modifier.clickable { showFpsDialog = true },
                        headlineContent = { Text("Default Frame Rate") },
                        supportingContent = { Text("${state.localSettings.defaultFps} FPS") },
                        leadingContent = {
                            PebbleIcon(iconRes = PebbleIcons.DesktopWindows, contentDescription = null, tint = cs.onSurfaceVariant)
                        },
                        colors = ListItemDefaults.colors(containerColor = cs.surfaceContainer),
                    )
                    HorizontalDivider(color = cs.outlineVariant)
                    ListItem(
                        modifier = Modifier.clickable { showPointerModeDialog = true },
                        headlineContent = { Text("Default Pointer Mode") },
                        supportingContent = { Text(TouchInputMode.fromWire(state.localSettings.defaultTouchMode).label) },
                        leadingContent = {
                            PebbleIcon(iconRes = PebbleIcons.PanTool, contentDescription = null, tint = cs.onSurfaceVariant)
                        },
                        colors = ListItemDefaults.colors(containerColor = cs.surfaceContainer),
                    )
                    HorizontalDivider(color = cs.outlineVariant)
                    Column(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(horizontal = 16.dp, vertical = 12.dp),
                    ) {
                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            horizontalArrangement = Arrangement.SpaceBetween,
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            Text("Trackpad Sensitivity", style = MaterialTheme.typography.bodyLarge)
                            Text(
                                text = String.format(Locale.US, "%.2f×", state.trackpadSensitivity),
                                style = MaterialTheme.typography.labelLarge,
                                fontFamily = MonoFont,
                                color = cs.primary,
                            )
                        }
                        Slider(
                            value = state.trackpadSensitivity,
                            onValueChange = { next ->
                                state.updateSettings(syncToHost = false) { it.copy(trackpadSensitivity = next) }
                            },
                            valueRange = 0.5f..2.5f,
                            steps = 7,
                        )
                    }
                    HorizontalDivider(color = cs.outlineVariant)
                    ListItem(
                        headlineContent = { Text("Remote Audio by Default") },
                        supportingContent = { Text("Stream desktop audio when opening a session") },
                        trailingContent = {
                            Switch(
                                checked = state.localSettings.audioEnabled,
                                onCheckedChange = { enabled ->
                                    state.updateSettings(syncToHost = true) { it.copy(audioEnabled = enabled) }
                                },
                                colors = pebbleSwitchColors(),
                            )
                        },
                        colors = ListItemDefaults.colors(containerColor = cs.surfaceContainer),
                    )
                    HorizontalDivider(color = cs.outlineVariant)
                    ListItem(
                        headlineContent = { Text("Privacy Curtain by Default") },
                        supportingContent = { Text("Blank the remote physical monitor during sessions") },
                        trailingContent = {
                            Switch(
                                checked = state.localSettings.curtainEnabled,
                                onCheckedChange = { enabled ->
                                    state.updateSettings(syncToHost = true) { it.copy(curtainEnabled = enabled) }
                                },
                                colors = pebbleSwitchColors(),
                            )
                        },
                        colors = ListItemDefaults.colors(containerColor = cs.surfaceContainer),
                    )
                }
            }

            // =================================================================
            // Group 4: Security & Privacy
            // =================================================================
            item(key = "group-security") {
                SettingsSectionHeader(title = "Security & Privacy")
                SettingsCard {
                    ListItem(
                        headlineContent = { Text("Biometric Lock") },
                        supportingContent = { Text("This device only · Require biometrics or PIN for Vault & Autofill (5 min session)") },
                        leadingContent = {
                            PebbleIcon(iconRes = PebbleIcons.VpnKey, contentDescription = null, tint = cs.onSurfaceVariant)
                        },
                        trailingContent = {
                            Switch(
                                checked = state.requireBiometricLock,
                                enabled = !biometricAuthInProgress,
                                onCheckedChange = { nextEnabled ->
                                    val started = biometricToggleGuard.requestToggle(
                                        currentValue = state.requireBiometricLock,
                                        targetValue = nextEnabled,
                                        authenticate = { onSuccess, onError ->
                                            BiometricAuthHelper.authenticate(
                                                context = context,
                                                title = PebbleI18n.t("android_biometric_toggle_title", "Confirm Biometric Lock"),
                                                subtitle = if (nextEnabled) {
                                                    PebbleI18n.t(
                                                        "android_biometric_toggle_enable_subtitle",
                                                        "Verify your identity to enable Vault lock.",
                                                    )
                                                } else {
                                                    PebbleI18n.t(
                                                        "android_biometric_toggle_disable_subtitle",
                                                        "Verify your identity to disable Vault lock.",
                                                    )
                                                },
                                                onSuccess = onSuccess,
                                                onError = onError,
                                            )
                                        },
                                        onCommit = { confirmed ->
                                            biometricAuthInProgress = false
                                            if (!confirmed) {
                                                BiometricSessionCache.invalidate()
                                            }
                                            state.updateSettings(syncToHost = false) { it.copy(requireBiometricLock = confirmed) }
                                        },
                                        onCancelled = { err ->
                                            biometricAuthInProgress = false
                                            state.showToast(err)
                                        },
                                    )
                                    if (started) {
                                        biometricAuthInProgress = true
                                    }
                                },
                                colors = pebbleSwitchColors(),
                            )
                        },
                        colors = ListItemDefaults.colors(containerColor = cs.surfaceContainer),
                    )
                    HorizontalDivider(color = cs.outlineVariant)
                    val clearLabel = CLIPBOARD_CLEAR_OPTIONS.firstOrNull { it.first == state.clipboardClearSeconds }?.second
                        ?: "${state.clipboardClearSeconds}s"
                    ListItem(
                        modifier = Modifier.clickable { showClipboardDialog = true },
                        headlineContent = { Text("Clipboard Auto-Clear") },
                        supportingContent = { Text("Clear copied secrets after $clearLabel") },
                        leadingContent = {
                            PebbleIcon(iconRes = PebbleIcons.Schedule, contentDescription = null, tint = cs.onSurfaceVariant)
                        },
                        colors = ListItemDefaults.colors(containerColor = cs.surfaceContainer),
                    )
                    HorizontalDivider(color = cs.outlineVariant)
                    ListItem(
                        headlineContent = { Text("Screen Capture Protection") },
                        supportingContent = { Text("Block screenshots on sensitive Vault & Autofill screens") },
                        leadingContent = {
                            PebbleIcon(iconRes = PebbleIcons.VisibilityOff, contentDescription = null, tint = cs.onSurfaceVariant)
                        },
                        trailingContent = {
                            Switch(
                                checked = state.screenSecurityEnabled,
                                onCheckedChange = { enabled ->
                                    state.updateSettings(syncToHost = false) { it.copy(screenSecurityEnabled = enabled) }
                                },
                                colors = pebbleSwitchColors(),
                            )
                        },
                        colors = ListItemDefaults.colors(containerColor = cs.surfaceContainer),
                    )
                }
            }

            // =================================================================
            // Group 5: Appearance, Diagnostics & About
            // =================================================================
            item(key = "group-appearance-about") {
                SettingsSectionHeader(title = PebbleI18n.t("settings_section_general", "General"))
                SettingsCard {
                    ListItem(
                        modifier = Modifier.clickable { showThemeDialog = true },
                        headlineContent = { Text(PebbleI18n.t("settings_theme", "Appearance")) },
                        supportingContent = { Text(state.themeMode.localizedLabel()) },
                        colors = ListItemDefaults.colors(containerColor = cs.surfaceContainer),
                    )
                    HorizontalDivider(color = cs.outlineVariant)
                    ListItem(
                        modifier = Modifier.clickable { showLanguageDialog = true },
                        headlineContent = { Text(PebbleI18n.t("settings_language", "Language")) },
                        supportingContent = { Text(PebbleI18n.displayLabel(state.languagePreference)) },
                        colors = ListItemDefaults.colors(containerColor = cs.surfaceContainer),
                    )
                    if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
                        HorizontalDivider(color = cs.outlineVariant)
                        ListItem(
                            headlineContent = { Text("Material You Dynamic Color") },
                            supportingContent = { Text("Adapt colors from your wallpaper (Android 12+)") },
                            trailingContent = {
                                Switch(
                                    checked = state.dynamicColorEnabled,
                                    onCheckedChange = { enabled ->
                                        state.updateSettings(syncToHost = false) { it.copy(dynamicColorEnabled = enabled) }
                                    },
                                    colors = pebbleSwitchColors(),
                                )
                            },
                            colors = ListItemDefaults.colors(containerColor = cs.surfaceContainer),
                        )
                    }
                    HorizontalDivider(color = cs.outlineVariant)
                    ListItem(
                        modifier = Modifier.clickable(onClick = onOpenDiagnostics),
                        headlineContent = { Text("Diagnostics & Hardware Decoders") },
                        supportingContent = { Text("MediaCodec capabilities, live stream telemetry & host health") },
                        trailingContent = {
                            PebbleIcon(
                                iconRes = PebbleIcons.ExpandMore,
                                contentDescription = "Open Diagnostics",
                                tint = cs.onSurfaceVariant,
                            )
                        },
                        colors = ListItemDefaults.colors(containerColor = cs.surfaceContainer),
                    )
                    HorizontalDivider(color = cs.outlineVariant)
                    ListItem(
                        headlineContent = { Text("Pebble Remote Desktop") },
                        supportingContent = { Text("Version ${BuildConfig.VERSION_NAME} (${BuildConfig.VERSION_CODE})") },
                        colors = ListItemDefaults.colors(containerColor = cs.surfaceContainer),
                    )
                }
            }

            // =================================================================
            // Group 5b: Software Updates (Host + Client APK Self-Updater)
            // =================================================================
            item(key = "group-updates") {
                val compatWarning = state.clientCompatibilityWarning
                val st = state.updateStatus
                val isHostChecking = state.updateChecking || st?.isChecking == true
                val isHostApplying = st?.isApplying == true
                val apkState = state.apkUpdateState
                var releaseNotesExpanded by remember { mutableStateOf(false) }

                SettingsSectionHeader(title = "Software Updates")
                SettingsCard {
                    if (compatWarning != null) {
                        Column(
                            modifier = Modifier
                                .fillMaxWidth()
                                .padding(horizontal = 16.dp, vertical = 12.dp),
                            verticalArrangement = Arrangement.spacedBy(8.dp),
                        ) {
                            Text(
                                text = compatWarning,
                                style = MaterialTheme.typography.bodySmall,
                                color = cs.error,
                            )
                            Button(
                                onClick = {
                                    if (state.clientUpdateInfo?.apkAsset != null) {
                                        state.downloadAndInstallClientApk(context)
                                    } else {
                                        ApkSelfUpdater.openExternalUrl(context, ApkSelfUpdater.RELEASES_PAGE_URL)
                                    }
                                },
                            ) {
                                Text("Update App")
                            }
                        }
                        HorizontalDivider(color = cs.outlineVariant)
                    }

                    // Host Software Update
                    if (state.hostUrl.isNotBlank() && state.updateSupported) {
                        ListItem(
                            headlineContent = { Text("Host Software") },
                            supportingContent = {
                                val text = when {
                                    isHostChecking -> "Checking for updates…"
                                    st == null -> "Not checked yet"
                                    st.state == "downloading" -> "Downloading update (${st.progress ?: 0}%)…"
                                    st.state == "staging" || st.state == "verifying" -> "Verifying & staging update…"
                                    st.state == "ready_to_install" -> "Ready to install ${st.latest?.displayTag.orEmpty()}"
                                    st.state == "applying" || st.state == "restarting" -> "Installing & restarting…"
                                    st.state == "waiting_idle" || st.state == "draining" -> "Waiting for active sessions to finish…"
                                    st.hasUpdate -> "Update available: ${st.latest?.displayTag.orEmpty()}"
                                    st.state == "error" -> st.error?.ifBlank { st.errorCode } ?: "Update failed"
                                    else -> {
                                        val cur = st.currentVersion.takeIf { it.isNotBlank() }?.let { " (v$it)" }.orEmpty()
                                        "Up to date$cur"
                                    }
                                }
                                Text(
                                    text = text,
                                    color = if (st?.state == "error") cs.error else cs.onSurfaceVariant,
                                )
                            },
                            trailingContent = {
                                when {
                                    isHostChecking -> CircularProgressIndicator(
                                        modifier = Modifier.size(18.dp),
                                        strokeWidth = 2.dp,
                                    )
                                    isHostApplying -> TextButton(onClick = { state.cancelUpdate() }) {
                                        Text("Cancel")
                                    }
                                    else -> FilledTonalButton(onClick = { state.checkForUpdates() }) {
                                        Text("Check Now")
                                    }
                                }
                            },
                            colors = ListItemDefaults.colors(containerColor = cs.surfaceContainer),
                        )

                        if (isHostApplying && (st?.progress ?: -1) >= 0) {
                            LinearProgressIndicator(
                                progress = { ((st?.progress ?: 0).coerceIn(0, 100)) / 100f },
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .padding(horizontal = 16.dp, vertical = 4.dp),
                            )
                        }

                        if (!isHostApplying && st?.hasUpdate == true && st.selfUpdateSupported) {
                            Row(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .padding(horizontal = 16.dp, vertical = 8.dp),
                                horizontalArrangement = Arrangement.spacedBy(8.dp),
                            ) {
                                Button(
                                    onClick = { state.applyUpdate() },
                                    modifier = Modifier.fillMaxWidth(),
                                ) {
                                    Text("Install & Restart")
                                }
                            }
                        }

                        val notes = st?.latest?.notes.orEmpty().trim()
                        if (st?.hasUpdate == true && notes.isNotEmpty()) {
                            HorizontalDivider(color = cs.outlineVariant)
                            ListItem(
                                modifier = Modifier.clickable { releaseNotesExpanded = !releaseNotesExpanded },
                                headlineContent = { Text("Release Notes") },
                                trailingContent = {
                                    PebbleIcon(
                                        iconRes = if (releaseNotesExpanded) PebbleIcons.ExpandLess else PebbleIcons.ExpandMore,
                                        contentDescription = null,
                                        tint = cs.onSurfaceVariant,
                                    )
                                },
                                colors = ListItemDefaults.colors(containerColor = cs.surfaceContainer),
                            )
                            if (releaseNotesExpanded) {
                                Text(
                                    text = notes,
                                    style = MaterialTheme.typography.bodySmall,
                                    fontFamily = MonoFont,
                                    color = cs.onSurfaceVariant,
                                    modifier = Modifier.padding(horizontal = 16.dp, vertical = 8.dp),
                                )
                            }
                        }

                        if (st != null) {
                            HorizontalDivider(color = cs.outlineVariant)
                            Column(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .padding(horizontal = 16.dp, vertical = 10.dp),
                                verticalArrangement = Arrangement.spacedBy(8.dp),
                            ) {
                                Text(
                                    text = "Update Channel",
                                    style = MaterialTheme.typography.labelLarge,
                                    color = cs.onSurfaceVariant,
                                )
                                val channels = listOf("stable" to "Stable", "prerelease" to "Prerelease")
                                SingleChoiceSegmentedButtonRow(modifier = Modifier.fillMaxWidth()) {
                                    channels.forEachIndexed { idx, (wire, label) ->
                                        SegmentedButton(
                                            selected = st.config.channel == wire,
                                            onClick = { state.updateUpdateConfig(channel = wire) },
                                            shape = SegmentedButtonDefaults.itemShape(idx, channels.size),
                                            label = { Text(label, maxLines = 1, overflow = TextOverflow.Ellipsis) },
                                        )
                                    }
                                }
                            }
                            HorizontalDivider(color = cs.outlineVariant)
                            ListItem(
                                headlineContent = { Text("Auto-Check for Updates") },
                                trailingContent = {
                                    Switch(
                                        checked = st.config.autoCheck,
                                        onCheckedChange = { state.updateUpdateConfig(autoCheck = it) },
                                        colors = pebbleSwitchColors(),
                                    )
                                },
                                colors = ListItemDefaults.colors(containerColor = cs.surfaceContainer),
                            )
                            HorizontalDivider(color = cs.outlineVariant)
                            ListItem(
                                headlineContent = { Text("Install Automatically When Idle") },
                                supportingContent = { Text("Defers restart until active desktop sessions end") },
                                trailingContent = {
                                    Switch(
                                        checked = st.config.autoApply,
                                        onCheckedChange = { state.updateUpdateConfig(autoApply = it) },
                                        colors = pebbleSwitchColors(),
                                    )
                                },
                                colors = ListItemDefaults.colors(containerColor = cs.surfaceContainer),
                            )
                        }
                        HorizontalDivider(color = cs.outlineVariant)
                    }

                    // Client Android APK Self-Updater
                    val clientInfo = state.clientUpdateInfo
                    ListItem(
                        headlineContent = { Text("This App (Android APK)") },
                        supportingContent = {
                            val summary = when {
                                state.clientUpdateChecking -> "Checking for app updates…"
                                apkState.phase == ApkUpdatePhase.DOWNLOADING -> "Downloading & verifying APK (${apkState.progress}%)…"
                                apkState.phase == ApkUpdatePhase.VERIFYING -> "Verifying SHA-256 & signing certificate…"
                                apkState.phase == ApkUpdatePhase.READY_TO_INSTALL -> "Verified & ready to install"
                                apkState.phase == ApkUpdatePhase.ERROR -> apkState.error ?: "Update failed"
                                clientInfo?.error != null -> clientInfo.error
                                clientInfo?.hasUpdate == true -> "v${clientInfo.latestVersion} available (current: v${BuildConfig.VERSION_NAME})"
                                clientInfo != null -> "Up to date (v${BuildConfig.VERSION_NAME})"
                                else -> "v${BuildConfig.VERSION_NAME}"
                            }
                            val isErr = apkState.phase == ApkUpdatePhase.ERROR || clientInfo?.error != null
                            Text(summary, color = if (isErr) cs.error else cs.onSurfaceVariant)
                        },
                        trailingContent = {
                            if (state.clientUpdateChecking || apkState.phase == ApkUpdatePhase.DOWNLOADING || apkState.phase == ApkUpdatePhase.VERIFYING) {
                                CircularProgressIndicator(
                                    modifier = Modifier.size(18.dp),
                                    strokeWidth = 2.dp,
                                )
                            } else {
                                FilledTonalButton(onClick = { state.checkClientUpdate() }) {
                                    Text("Check Now")
                                }
                            }
                        },
                        colors = ListItemDefaults.colors(containerColor = cs.surfaceContainer),
                    )

                    if (apkState.phase == ApkUpdatePhase.DOWNLOADING) {
                        LinearProgressIndicator(
                            progress = { (apkState.progress.coerceIn(0, 100)) / 100f },
                            modifier = Modifier
                                .fillMaxWidth()
                                .padding(horizontal = 16.dp, vertical = 4.dp),
                        )
                    }

                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(horizontal = 16.dp, vertical = 10.dp),
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        if (apkState.phase == ApkUpdatePhase.READY_TO_INSTALL) {
                            Button(
                                onClick = { state.installDownloadedApkIfReady(context) },
                                modifier = Modifier.weight(1f),
                            ) {
                                Text("Install Verified APK")
                            }
                        } else if (clientInfo?.hasUpdate == true && clientInfo.apkAsset != null) {
                            Button(
                                onClick = { state.downloadAndInstallClientApk(context) },
                                enabled = apkState.phase != ApkUpdatePhase.DOWNLOADING && apkState.phase != ApkUpdatePhase.VERIFYING,
                                modifier = Modifier.weight(1f),
                            ) {
                                Text("Download & Verify APK")
                            }
                        }
                        OutlinedButton(
                            onClick = {
                                ApkSelfUpdater.openExternalUrl(
                                    context,
                                    clientInfo?.htmlUrl?.ifBlank { null } ?: ApkSelfUpdater.RELEASES_PAGE_URL,
                                )
                            },
                            modifier = if (apkState.phase == ApkUpdatePhase.READY_TO_INSTALL || (clientInfo?.hasUpdate == true && clientInfo.apkAsset != null)) {
                                Modifier
                            } else {
                                Modifier.fillMaxWidth()
                            },
                        ) {
                            Text("Releases")
                        }
                    }
                }
            }

            // =================================================================
            // Group 6: Network & Membership (Advanced Connection + Leave Network)
            // =================================================================
            item(key = "group-network-membership") {
                SettingsSectionHeader(title = "Network & Membership")
                SettingsCard {
                    ListItem(
                        modifier = Modifier.clickable { showAdvancedConnection = !showAdvancedConnection },
                        headlineContent = { Text("Advanced Connection") },
                        supportingContent = {
                            Text(
                                if (state.savedHosts.isEmpty()) {
                                    "Manual host endpoints and LAN discovery"
                                } else {
                                    "${state.savedHosts.size} saved endpoint(s) · LAN discovery"
                                },
                            )
                        },
                        leadingContent = {
                            PebbleIcon(
                                iconRes = PebbleIcons.Public,
                                contentDescription = null,
                                tint = cs.onSurfaceVariant,
                            )
                        },
                        trailingContent = {
                            PebbleIcon(
                                iconRes = if (showAdvancedConnection) PebbleIcons.ExpandLess else PebbleIcons.ExpandMore,
                                contentDescription = if (showAdvancedConnection) "Collapse" else "Expand",
                                tint = cs.onSurfaceVariant,
                            )
                        },
                        colors = ListItemDefaults.colors(containerColor = cs.surfaceContainer),
                    )

                    if (showAdvancedConnection) {
                        HorizontalDivider(color = cs.outlineVariant)
                        if (state.savedHosts.isEmpty()) {
                            ListItem(
                                headlineContent = { Text("No saved hosts") },
                                supportingContent = {
                                    Text("Add a host endpoint manually, scan a QR code, or discover hosts on your LAN.")
                                },
                                leadingContent = {
                                    PebbleIcon(
                                        iconRes = PebbleIcons.Computer,
                                        contentDescription = null,
                                        tint = cs.onSurfaceVariant,
                                    )
                                },
                                colors = ListItemDefaults.colors(containerColor = cs.surfaceContainer),
                            )
                        } else {
                            val activeNorm = normalizeMeshHostUrl(state.hostUrl).lowercase()
                            state.savedHosts.forEachIndexed { idx, host ->
                                if (idx > 0) HorizontalDivider(color = cs.outlineVariant)
                                val isActive = normalizeMeshHostUrl(host.url).lowercase() == activeNorm
                                var hostMenuOpen by remember(host.id) { mutableStateOf(false) }

                                ListItem(
                                    modifier = Modifier.clickable { state.selectSavedHost(host) },
                                    headlineContent = {
                                        Text(
                                            text = host.name.ifBlank { hostDisplayLabel(host.url) },
                                            maxLines = 1,
                                            overflow = TextOverflow.Ellipsis,
                                            fontWeight = if (isActive) FontWeight.SemiBold else FontWeight.Normal,
                                        )
                                    },
                                    supportingContent = {
                                        Text(
                                            text = host.url,
                                            fontFamily = MonoFont,
                                            maxLines = 1,
                                            overflow = TextOverflow.Ellipsis,
                                        )
                                    },
                                    leadingContent = {
                                        PebbleIcon(
                                            iconRes = if (isActive) PebbleIcons.CheckCircle else PebbleIcons.Computer,
                                            contentDescription = null,
                                            tint = if (isActive) cs.primary else cs.onSurfaceVariant,
                                        )
                                    },
                                    trailingContent = {
                                        Box {
                                            IconButton(onClick = { hostMenuOpen = true }) {
                                                PebbleIcon(
                                                    iconRes = PebbleIcons.MoreVert,
                                                    contentDescription = "Host options",
                                                    tint = cs.onSurfaceVariant,
                                                )
                                            }
                                            DropdownMenu(
                                                expanded = hostMenuOpen,
                                                onDismissRequest = { hostMenuOpen = false },
                                            ) {
                                                if (!isActive) {
                                                    DropdownMenuItem(
                                                        text = { Text("Connect") },
                                                        onClick = {
                                                            hostMenuOpen = false
                                                            state.selectSavedHost(host)
                                                        },
                                                    )
                                                }
                                                DropdownMenuItem(
                                                    text = {
                                                        Text(
                                                            text = "Remove Host",
                                                            color = cs.error,
                                                        )
                                                    },
                                                    leadingIcon = {
                                                        PebbleIcon(
                                                            iconRes = PebbleIcons.DeleteOutline,
                                                            contentDescription = null,
                                                            tint = cs.error,
                                                            size = 18.dp,
                                                        )
                                                    },
                                                    onClick = {
                                                        hostMenuOpen = false
                                                        pendingDeleteHost = host
                                                    },
                                                )
                                            }
                                        }
                                    },
                                    colors = ListItemDefaults.colors(containerColor = cs.surfaceContainer),
                                )
                            }
                        }

                        HorizontalDivider(color = cs.outlineVariant)
                        ListItem(
                            modifier = Modifier.clickable { showAddHostDialog = true },
                            headlineContent = {
                                Text(
                                    text = "Add Host",
                                    color = cs.primary,
                                    fontWeight = FontWeight.Medium,
                                )
                            },
                            leadingContent = {
                                PebbleIcon(
                                    iconRes = PebbleIcons.Add,
                                    contentDescription = null,
                                    tint = cs.primary,
                                )
                            },
                            colors = ListItemDefaults.colors(containerColor = cs.surfaceContainer),
                        )

                        HorizontalDivider(color = cs.outlineVariant)
                        ListItem(
                            headlineContent = { Text("LAN Discovery (mDNS)") },
                            supportingContent = {
                                Text(
                                    text = when {
                                        lanError != null -> lanError!!
                                        isScanningLan -> "Scanning local network for Pebble hosts…"
                                        discoveredLanHosts.isNotEmpty() -> "${discoveredLanHosts.size} host(s) found on local network"
                                        else -> "Find nearby Pebble hosts without typing IP addresses"
                                    },
                                )
                            },
                            leadingContent = {
                                PebbleIcon(
                                    iconRes = PebbleIcons.Search,
                                    contentDescription = null,
                                    tint = cs.primary,
                                )
                            },
                            trailingContent = {
                                FilledTonalButton(
                                    onClick = {
                                        if (isScanningLan) state.lanDiscovery.stopScan() else state.lanDiscovery.startScan()
                                    },
                                ) {
                                    Text(if (isScanningLan) "Stop" else "Scan")
                                }
                            },
                            colors = ListItemDefaults.colors(containerColor = cs.surfaceContainer),
                        )

                        discoveredLanHosts.forEach { found ->
                            HorizontalDivider(color = cs.outlineVariant)
                            ListItem(
                                modifier = Modifier.clickable {
                                    state.addAndSelectHost(found.displayName, found.url)
                                    state.lanDiscovery.stopScan()
                                },
                                headlineContent = { Text(found.displayName, maxLines = 1, overflow = TextOverflow.Ellipsis) },
                                supportingContent = { Text(found.url, fontFamily = MonoFont) },
                                leadingContent = {
                                    PebbleIcon(
                                        iconRes = PebbleIcons.Hub,
                                        contentDescription = null,
                                        tint = p.sageInk,
                                    )
                                },
                                trailingContent = {
                                    TextButton(
                                        onClick = {
                                            state.addAndSelectHost(found.displayName, found.url)
                                            state.lanDiscovery.stopScan()
                                        },
                                    ) {
                                        Text("Connect")
                                    }
                                },
                                colors = ListItemDefaults.colors(containerColor = cs.surfaceContainer),
                            )
                        }
                    }

                    HorizontalDivider(color = cs.outlineVariant)

                    ListItem(
                        headlineContent = {
                            Text(
                                text = "Leave Network",
                                color = cs.error,
                                fontWeight = FontWeight.Medium,
                            )
                        },
                        supportingContent = {
                            Text("Disconnect active sessions, clear paired devices and saved network credentials.")
                        },
                        leadingContent = {
                            PebbleIcon(
                                iconRes = PebbleIcons.Hub,
                                contentDescription = null,
                                tint = cs.error,
                            )
                        },
                        trailingContent = {
                            if (state.isLeavingNetwork) {
                                CircularProgressIndicator(
                                    modifier = Modifier.size(18.dp),
                                    strokeWidth = 2.dp,
                                    color = cs.error,
                                )
                            } else {
                                TextButton(
                                    onClick = { showLeaveNetworkDialog = true },
                                    colors = ButtonDefaults.textButtonColors(contentColor = cs.error),
                                ) {
                                    Text("Leave")
                                }
                            }
                        },
                        colors = ListItemDefaults.colors(containerColor = cs.surfaceContainer),
                    )
                }
                Spacer(Modifier.height(16.dp))
            }
        }
    }

    // =========================================================================
    // Dialogs
    // =========================================================================
    if (showAddHostDialog) {
        AddHostDialog(
            onDismiss = { showAddHostDialog = false },
            onAdd = { name, url ->
                state.addAndSelectHost(name, url)
                showAddHostDialog = false
            },
        )
    }

    pendingDeleteHost?.let { host ->
        val label = host.name.ifBlank { hostDisplayLabel(host.url) }
        AlertDialog(
            onDismissRequest = { pendingDeleteHost = null },
            title = { Text("Remove Host?", fontWeight = FontWeight.Bold) },
            text = { Text("Remove \"$label\" (${host.url}) from your saved hosts list?") },
            confirmButton = {
                Button(
                    onClick = {
                        state.removeSavedHost(host)
                        pendingDeleteHost = null
                    },
                    colors = ButtonDefaults.buttonColors(containerColor = cs.error, contentColor = cs.onError),
                ) {
                    Text("Remove")
                }
            },
            dismissButton = {
                TextButton(onClick = { pendingDeleteHost = null }) { Text("Cancel") }
            },
        )
    }

    pendingRevokePeer?.let { peer ->
        AlertDialog(
            onDismissRequest = { pendingRevokePeer = null },
            title = { Text("Revoke Paired Device?", fontWeight = FontWeight.Bold) },
            text = {
                Text("Are you sure you want to revoke \"${peer.displayName}\"? It will lose access to this Pebble Mesh until paired again.")
            },
            confirmButton = {
                Button(
                    onClick = {
                        state.revokeMeshPeer(peer.id)
                        pendingRevokePeer = null
                    },
                    colors = ButtonDefaults.buttonColors(containerColor = cs.error, contentColor = cs.onError),
                ) {
                    Text("Revoke")
                }
            },
            dismissButton = {
                TextButton(onClick = { pendingRevokePeer = null }) { Text("Cancel") }
            },
        )
    }

    if (showLeaveNetworkDialog) {
        AlertDialog(
            onDismissRequest = { showLeaveNetworkDialog = false },
            title = { Text("Leave Network?", fontWeight = FontWeight.Bold) },
            text = {
                Text("Leaving disconnects active sessions and clears paired devices and network credentials. You will need to pair again to rejoin.")
            },
            confirmButton = {
                Button(
                    onClick = {
                        showLeaveNetworkDialog = false
                        state.leaveNetwork()
                    },
                    colors = ButtonDefaults.buttonColors(containerColor = cs.error, contentColor = cs.onError),
                ) {
                    Text("Leave")
                }
            },
            dismissButton = {
                TextButton(onClick = { showLeaveNetworkDialog = false }) { Text("Cancel") }
            },
        )
    }

    if (showQualityDialog) {
        SingleChoiceDialog(
            title = "Default Quality Preset",
            options = QualityPreset.entries.map { it.wireValue to it.label },
            selectedKey = state.qualityPreset.wireValue,
            onSelect = { wire ->
                state.updateSettings(syncToHost = true) { it.copy(defaultPreset = wire) }
                showQualityDialog = false
            },
            onDismiss = { showQualityDialog = false },
        )
    }

    if (showFpsDialog) {
        SingleChoiceDialog(
            title = "Default Frame Rate",
            options = FPS_OPTIONS.map { it.toString() to "$it FPS" },
            selectedKey = state.localSettings.defaultFps.toString(),
            onSelect = { key ->
                val fps = key.toIntOrNull() ?: 60
                state.updateSettings(syncToHost = true) { it.copy(defaultFps = fps) }
                showFpsDialog = false
            },
            onDismiss = { showFpsDialog = false },
        )
    }

    if (showPointerModeDialog) {
        SingleChoiceDialog(
            title = "Default Pointer Mode",
            options = TouchInputMode.entries.map { it.wireValue to it.label },
            selectedKey = state.localSettings.defaultTouchMode,
            onSelect = { wire ->
                state.updateSettings(syncToHost = false) { it.copy(defaultTouchMode = wire) }
                showPointerModeDialog = false
            },
            onDismiss = { showPointerModeDialog = false },
        )
    }

    if (showClipboardDialog) {
        SingleChoiceDialog(
            title = "Clipboard Auto-Clear",
            options = CLIPBOARD_CLEAR_OPTIONS.map { it.first.toString() to it.second },
            selectedKey = state.clipboardClearSeconds.toString(),
            onSelect = { key ->
                val secs = key.toIntOrNull() ?: 60
                state.updateSettings(syncToHost = true) { it.copy(clipboardClearSeconds = secs) }
                showClipboardDialog = false
            },
            onDismiss = { showClipboardDialog = false },
        )
    }

    if (showThemeDialog) {
        SingleChoiceDialog(
            title = PebbleI18n.t("settings_theme", "Appearance"),
            options = ThemeMode.entries.map { it.wireValue to it.localizedLabel() },
            selectedKey = state.themeMode.wireValue,
            onSelect = { wire ->
                state.updateSettings(syncToHost = false) { it.copy(themeMode = wire) }
                showThemeDialog = false
            },
            onDismiss = { showThemeDialog = false },
        )
    }

    if (showLanguageDialog) {
        SingleChoiceDialog(
            title = PebbleI18n.t("settings_language", "Language"),
            options = PebbleI18n.options().map { it.code to it.nativeName },
            selectedKey = state.languagePreference,
            onSelect = { code ->
                state.updateSettings(syncToHost = false) { it.copy(language = code) }
                showLanguageDialog = false
            },
            onDismiss = { showLanguageDialog = false },
        )
    }
}

@Composable
private fun SettingsSectionHeader(
    title: String,
    badge: String? = null,
    actionLabel: String? = null,
    onAction: (() -> Unit)? = null,
) {
    val cs = MaterialTheme.colorScheme
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .padding(horizontal = 4.dp, vertical = 4.dp),
        horizontalArrangement = Arrangement.SpaceBetween,
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Row(
            modifier = Modifier.weight(1f, fill = false),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Text(
                text = title,
                style = MaterialTheme.typography.labelLarge,
                color = cs.primary,
                fontWeight = FontWeight.SemiBold,
                maxLines = 2,
                overflow = TextOverflow.Ellipsis,
            )
            if (!badge.isNullOrBlank()) {
                Surface(
                    shape = PebbleDimens.pillShape,
                    color = cs.secondaryContainer,
                ) {
                    Text(
                        text = badge,
                        style = MaterialTheme.typography.labelSmall,
                        color = cs.onSecondaryContainer,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.padding(horizontal = 8.dp, vertical = 2.dp),
                    )
                }
            }
        }
        if (actionLabel != null && onAction != null) {
            TextButton(onClick = onAction, contentPadding = PaddingValues(horizontal = 8.dp, vertical = 0.dp)) {
                Text(actionLabel, maxLines = 1, overflow = TextOverflow.Ellipsis)
            }
        }
    }
}

@Composable
private fun SettingsCard(content: @Composable () -> Unit) {
    val cs = MaterialTheme.colorScheme
    Surface(
        shape = RoundedCornerShape(20.dp),
        color = cs.surfaceContainer,
        tonalElevation = 1.dp,
        modifier = Modifier.fillMaxWidth(),
    ) {
        Column(modifier = Modifier.fillMaxWidth()) {
            content()
        }
    }
}

@Composable
private fun HostPermissionListItem(
    title: String,
    subtitle: String,
    granted: Boolean?,
    notRequired: Boolean = false,
    onRequest: () -> Unit,
) {
    val cs = MaterialTheme.colorScheme
    val p = LocalPalette.current
    val (bg, ink, label) = when {
        notRequired -> Triple(cs.surfaceContainerHighest, cs.onSurfaceVariant, "Not required")
        granted == true -> Triple(p.sage, p.sageInk, "Granted")
        granted == false -> Triple(p.pink, p.pinkInk, "Denied")
        else -> Triple(cs.surfaceContainerHighest, cs.onSurfaceVariant, "Unknown")
    }
    ListItem(
        headlineContent = { Text(title) },
        supportingContent = { Text(subtitle) },
        trailingContent = {
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                Surface(shape = PebbleDimens.pillShape, color = bg) {
                    Text(
                        text = label,
                        color = ink,
                        style = MaterialTheme.typography.labelSmall,
                        fontWeight = FontWeight.SemiBold,
                        modifier = Modifier.padding(horizontal = 10.dp, vertical = 4.dp),
                    )
                }
                if (!notRequired && granted == false) {
                    TextButton(onClick = onRequest, contentPadding = PaddingValues(horizontal = 8.dp)) {
                        Text("Request")
                    }
                }
            }
        },
        colors = ListItemDefaults.colors(containerColor = cs.surfaceContainer),
    )
}

@Composable
private fun AddHostDialog(
    onDismiss: () -> Unit,
    onAdd: (name: String, url: String) -> Unit,
) {
    var name by remember { mutableStateOf("") }
    var url by remember { mutableStateOf("") }

    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text("Add Host", fontWeight = FontWeight.Bold) },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                OutlinedTextField(
                    value = name,
                    onValueChange = { name = it },
                    label = { Text("Display Name (optional)") },
                    singleLine = true,
                    modifier = Modifier.fillMaxWidth(),
                )
                OutlinedTextField(
                    value = url,
                    onValueChange = { url = it },
                    label = { Text("Host URL (e.g. http://192.168.1.10:7890)") },
                    singleLine = true,
                    modifier = Modifier.fillMaxWidth(),
                )
            }
        },
        confirmButton = {
            Button(
                onClick = { onAdd(name, url) },
                enabled = url.trim().isNotEmpty(),
            ) {
                Text("Save & Connect")
            }
        },
        dismissButton = {
            TextButton(onClick = onDismiss) { Text("Cancel") }
        },
    )
}

@Composable
private fun SingleChoiceDialog(
    title: String,
    options: List<Pair<String, String>>,
    selectedKey: String,
    onSelect: (String) -> Unit,
    onDismiss: () -> Unit,
) {
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(title, fontWeight = FontWeight.Bold) },
        text = {
            Column(
                modifier = Modifier
                    .verticalScroll(rememberScrollState())
                    .selectableGroup(),
            ) {
                options.forEach { (key, label) ->
                    val selected = key == selectedKey
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .clip(RoundedCornerShape(12.dp))
                            .selectable(
                                selected = selected,
                                onClick = { onSelect(key) },
                                role = Role.RadioButton,
                            )
                            .padding(vertical = 10.dp, horizontal = 4.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        RadioButton(
                            selected = selected,
                            onClick = null,
                        )
                        Spacer(Modifier.width(12.dp))
                        Text(text = label, style = MaterialTheme.typography.bodyLarge)
                    }
                }
            }
        },
        confirmButton = {
            TextButton(onClick = onDismiss) { Text(PebbleI18n.t("action_close", "Close")) }
        },
    )
}
