package com.jarvislu.pebbleremotedesktop.ui.screens

import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import androidx.annotation.DrawableRes
import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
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
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.ExtendedFloatingActionButton
import androidx.compose.material3.FilledTonalButton
import androidx.compose.material3.FilterChip
import androidx.compose.material3.FilterChipDefaults
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.OutlinedTextFieldDefaults
import androidx.compose.material3.Scaffold
import androidx.compose.material3.SegmentedButton
import androidx.compose.material3.SegmentedButtonDefaults
import androidx.compose.material3.SingleChoiceSegmentedButtonRow
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.TopAppBarDefaults
import androidx.compose.material3.pulltorefresh.PullToRefreshBox
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.input.nestedscroll.nestedScroll
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.input.VisualTransformation
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.jarvislu.pebbleremotedesktop.data.AuditEvent
import com.jarvislu.pebbleremotedesktop.data.BiometricAuthHelper
import com.jarvislu.pebbleremotedesktop.data.BiometricSessionCache
import com.jarvislu.pebbleremotedesktop.data.VaultAccessGate
import com.jarvislu.pebbleremotedesktop.data.CreateVaultItemRequest
import com.jarvislu.pebbleremotedesktop.data.FillModeOption
import com.jarvislu.pebbleremotedesktop.data.RemoteAppState
import com.jarvislu.pebbleremotedesktop.data.SafeClipboard
import com.jarvislu.pebbleremotedesktop.data.SecureScreenEffect
import com.jarvislu.pebbleremotedesktop.data.TotpLiveState
import com.jarvislu.pebbleremotedesktop.data.UpdateVaultItemRequest
import com.jarvislu.pebbleremotedesktop.data.VaultItem
import com.jarvislu.pebbleremotedesktop.data.VaultRevealedItem
import com.jarvislu.pebbleremotedesktop.i18n.PebbleI18n
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import com.jarvislu.pebbleremotedesktop.ui.components.PebbleMotion
import com.jarvislu.pebbleremotedesktop.ui.components.rememberPebbleReducedMotion
import com.jarvislu.pebbleremotedesktop.ui.theme.LocalPalette
import com.jarvislu.pebbleremotedesktop.ui.theme.MonoFont
import com.jarvislu.pebbleremotedesktop.ui.theme.PebbleDimens
import com.jarvislu.pebbleremotedesktop.ui.theme.PebbleIcon
import com.jarvislu.pebbleremotedesktop.ui.theme.PebbleIcons

private enum class VaultSubTab(val label: String) {
    Credentials("Credentials"),
    Audit("Audit"),
}

private enum class VaultCategoryFilter(val label: String) {
    All("All"),
    Website("Website"),
    Passkey("Passkey"),
    OsPassword("OS Password"),
    Ssh("SSH"),
    ApiEnv("API Env");

    fun matches(item: VaultItem): Boolean {
        val kind = item.kind.lowercase()
        val sub = item.resolvedSubtype.lowercase()
        return when (this) {
            All -> true
            Website -> (kind == "login" || kind == "website_login") && sub != "os_password" && sub != "os" && sub != "sudo"
            Passkey -> kind == "passkey" || item.passkeyRpId.isNotBlank()
            OsPassword -> kind == "os_password" || sub == "os_password" || sub == "sudo" ||
                ((kind == "system" || kind == "system_key") && sub != "api_env" && item.envKeys.isEmpty())
            Ssh -> kind == "ssh" || kind == "ssh_key" || sub == "ssh"
            ApiEnv -> kind == "env" || kind == "api_env" || kind == "api" || kind == "secret" ||
                sub == "api_env" || item.envKeys.isNotEmpty()
        }
    }
}

private enum class VaultCreateCategory(
    val label: String,
    val wireKind: String,
    val wireSubtype: String,
) {
    Website("Website", "website_login", ""),
    OsPassword("OS Password", "system_key", "os_password"),
    Ssh("SSH", "ssh_key", ""),
    ApiEnv("API Env", "system_key", "api_env"),
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun VaultScreen(state: RemoteAppState) {
    val p = LocalPalette.current
    var subTab by remember { mutableStateOf(VaultSubTab.Credentials) }
    var searchQuery by remember { mutableStateOf("") }
    var category by remember { mutableStateOf(VaultCategoryFilter.All) }
    var showAddSheet by remember { mutableStateOf(false) }
    var selectedItem by remember { mutableStateOf<VaultItem?>(null) }
    var editingItem by remember { mutableStateOf<VaultItem?>(null) }
    var pendingDelete by remember { mutableStateOf<VaultItem?>(null) }
    val vaultContext = LocalContext.current
    val lifecycleOwner = LocalLifecycleOwner.current
    val vaultAccessGate = remember {
        VaultAccessGate(
            lockEnabled = state.requireBiometricLock,
            isSessionUnlocked = BiometricSessionCache.isUnlocked(),
        )
    }
    var vaultGateTick by remember { mutableIntStateOf(0) }
    var isLifecycleResumed by remember(lifecycleOwner) {
        mutableStateOf(lifecycleOwner.lifecycle.currentState.isAtLeast(Lifecycle.State.RESUMED))
    }
    LaunchedEffect(state.requireBiometricLock) {
        vaultAccessGate.syncLockState(
            lockEnabled = state.requireBiometricLock,
            isSessionUnlocked = BiometricSessionCache.isUnlocked(),
        )
        vaultGateTick += 1
    }
    DisposableEffect(lifecycleOwner, state.requireBiometricLock) {
        val observer = LifecycleEventObserver { _, event ->
            when (event) {
                Lifecycle.Event.ON_RESUME -> {
                    isLifecycleResumed = true
                    vaultAccessGate.syncLockState(
                        lockEnabled = state.requireBiometricLock,
                        isSessionUnlocked = BiometricSessionCache.isUnlocked(),
                    )
                    vaultGateTick += 1
                }
                Lifecycle.Event.ON_STOP -> {
                    isLifecycleResumed = false
                    if (state.requireBiometricLock && !vaultAccessGate.isAuthenticating) {
                        vaultAccessGate.handleAppBackgrounded()
                        vaultGateTick += 1
                    }
                }
                else -> Unit
            }
        }
        lifecycleOwner.lifecycle.addObserver(observer)
        onDispose { lifecycleOwner.lifecycle.removeObserver(observer) }
    }
    val gateSnapshot = vaultGateTick
    val isVaultAccessLocked = remember(state.requireBiometricLock, gateSnapshot) {
        state.requireBiometricLock && !vaultAccessGate.isUnlocked
    }
    LaunchedEffect(state.requireBiometricLock, isVaultAccessLocked, isLifecycleResumed) {
        if (!state.requireBiometricLock || !isVaultAccessLocked || !isLifecycleResumed) return@LaunchedEffect
        vaultAccessGate.requestAutoUnlock(
            lockEnabled = state.requireBiometricLock,
            isSessionUnlocked = BiometricSessionCache.isUnlocked(),
            authenticate = { onSuccess, onErr ->
                BiometricAuthHelper.authenticate(
                    context = vaultContext,
                    title = PebbleI18n.t("android_biometric_title", "Unlock Vault"),
                    subtitle = PebbleI18n.t("android_biometric_subtitle", "Verify your identity to access saved credentials."),
                    onSuccess = onSuccess,
                    onError = { err ->
                        onErr(err.ifBlank { PebbleI18n.t("android_biometric_cancelled", "Authentication cancelled.") })
                    },
                )
            },
            onStateChanged = { vaultGateTick += 1 },
        )
    }

    val filteredItems = remember(state.vaultItems, searchQuery, category) {
        val q = searchQuery.trim().lowercase()
        state.vaultItems.filter { item ->
            val catOk = category.matches(item)
            val queryOk = q.isEmpty() || listOf(
                item.title,
                item.subtitle,
                item.username,
                item.url,
                item.kind,
                item.resolvedSubtype,
                item.hosts.joinToString(" "),
                item.envKeys.joinToString(" "),
            ).joinToString(" ").lowercase().contains(q)
            catOk && queryOk
        }
    }

    val sortedAudit = remember(state.auditEvents, searchQuery) {
        val q = searchQuery.trim().lowercase()
        state.auditEvents
            .sortedByDescending { it.resolvedTimestamp }
            .filter { ev ->
                q.isEmpty() || listOf(
                    ev.action,
                    ev.outcome,
                    ev.mode,
                    ev.reason,
                    ev.itemId,
                ).joinToString(" ").lowercase().contains(q)
            }
    }

    val scrollBehavior = TopAppBarDefaults.enterAlwaysScrollBehavior()

    Scaffold(
        modifier = Modifier
            .statusBarsPadding()
            .nestedScroll(scrollBehavior.nestedScrollConnection),
        containerColor = p.page,
        contentWindowInsets = WindowInsets(0, 0, 0, 0),
        topBar = {
            TopAppBar(
                scrollBehavior = scrollBehavior,
                windowInsets = WindowInsets(0, 0, 0, 0),
                title = {
                    Text(
                        text = "Vault",
                        style = MaterialTheme.typography.titleLarge,
                        fontWeight = FontWeight.Bold,
                    )
                },
                actions = {
                    IconButton(
                        onClick = {
                            state.loadVaultItems()
                            state.loadAuditEvents()
                        },
                        enabled = !state.isLoadingVault,
                    ) {
                        if (state.isLoadingVault) {
                            CircularProgressIndicator(
                                modifier = Modifier.size(18.dp),
                                strokeWidth = 2.dp,
                                color = p.brand,
                            )
                        } else {
                            PebbleIcon(
                                iconRes = PebbleIcons.Refresh,
                                contentDescription = "Refresh",
                                tint = p.text2,
                                size = 22.dp,
                            )
                        }
                    }
                },
                colors = TopAppBarDefaults.topAppBarColors(
                    containerColor = p.page,
                    scrolledContainerColor = p.card,
                    titleContentColor = p.text,
                    actionIconContentColor = p.text2,
                ),
            )
        },
        floatingActionButton = {
            if (!isVaultAccessLocked && subTab == VaultSubTab.Credentials) {
                ExtendedFloatingActionButton(
                    onClick = { showAddSheet = true },
                    containerColor = p.brand,
                    contentColor = p.eye,
                    icon = {
                        PebbleIcon(
                            iconRes = PebbleIcons.Add,
                            contentDescription = null,
                            tint = p.eye,
                            size = 20.dp,
                        )
                    },
                    text = {
                        Text("Add", fontWeight = FontWeight.SemiBold)
                    },
                )
            }
        },
    ) { innerPadding ->
        PullToRefreshBox(
            isRefreshing = state.isLoadingVault,
            onRefresh = {
                state.loadVaultItems()
                state.loadAuditEvents()
            },
            modifier = Modifier
                .fillMaxSize()
                .padding(innerPadding),
        ) {
            if (isVaultAccessLocked) {
                Column(
                    modifier = Modifier
                        .fillMaxSize()
                        .padding(horizontal = 16.dp),
                    verticalArrangement = Arrangement.spacedBy(12.dp),
                ) {
                    Spacer(Modifier.weight(1f))
                    Column(
                        modifier = Modifier.fillMaxWidth().padding(24.dp),
                        horizontalAlignment = Alignment.CenterHorizontally,
                        verticalArrangement = Arrangement.spacedBy(12.dp),
                    ) {
                        Text(
                            text = "Vault Locked",
                            style = MaterialTheme.typography.titleMedium,
                            fontWeight = FontWeight.SemiBold,
                            color = p.text,
                        )
                        Text(
                            text = "Verify your identity with biometrics or device passcode before viewing or managing Vault credentials.",
                            style = MaterialTheme.typography.bodySmall,
                            color = p.text2,
                        )
                        if (!vaultAccessGate.authError.isNullOrBlank()) {
                            Text(
                                text = vaultAccessGate.authError.orEmpty(),
                                style = MaterialTheme.typography.bodySmall,
                                color = p.danger,
                            )
                        }
                        Button(
                            enabled = !vaultAccessGate.isAuthenticating,
                            onClick = {
                                vaultAccessGate.requestManualUnlock(
                                    lockEnabled = state.requireBiometricLock,
                                    isSessionUnlocked = BiometricSessionCache.isUnlocked(),
                                    authenticate = { onSuccess, onErr ->
                                        BiometricAuthHelper.authenticate(
                                            context = vaultContext,
                                            title = PebbleI18n.t("android_biometric_title", "Unlock Vault"),
                                            subtitle = PebbleI18n.t("android_biometric_subtitle", "Verify your identity to access saved credentials."),
                                            onSuccess = onSuccess,
                                            onError = { err ->
                                                onErr(err.ifBlank { PebbleI18n.t("android_biometric_cancelled", "Authentication cancelled.") })
                                            },
                                        )
                                    },
                                    onStateChanged = { vaultGateTick += 1 },
                                )
                            },
                        ) {
                            Text(if (vaultAccessGate.hasAttemptedVerification) "Retry Unlock" else "Unlock Vault")
                        }
                    }
                    Spacer(Modifier.weight(1f))
                }
            } else {
                LazyColumn(
                    modifier = Modifier.fillMaxSize(),
                    contentPadding = PaddingValues(
                        start = 16.dp,
                        end = 16.dp,
                        top = 4.dp,
                        bottom = if (subTab == VaultSubTab.Credentials) 96.dp else 24.dp,
                    ),
                    verticalArrangement = Arrangement.spacedBy(10.dp),
                ) {
                    item(key = "vault-subtabs") {
                        // Native Material 3 SingleChoiceSegmentedButtonRow
                        SingleChoiceSegmentedButtonRow(
                            modifier = Modifier.fillMaxWidth(),
                        ) {
                            VaultSubTab.entries.forEachIndexed { idx, tab ->
                                val count = if (tab == VaultSubTab.Credentials) state.vaultItems.size else state.auditEvents.size
                                val label = if (count > 0) "${tab.label} ($count)" else tab.label
                                SegmentedButton(
                                    selected = subTab == tab,
                                    onClick = {
                                        subTab = tab
                                        if (tab == VaultSubTab.Audit) state.loadAuditEvents()
                                    },
                                    shape = SegmentedButtonDefaults.itemShape(idx, VaultSubTab.entries.size),
                                    icon = {},
                                    colors = SegmentedButtonDefaults.colors(
                                        activeContainerColor = p.s2,
                                        activeContentColor = p.text,
                                        activeBorderColor = p.s3,
                                        inactiveContainerColor = p.card,
                                        inactiveContentColor = p.mute,
                                        inactiveBorderColor = p.s2,
                                    ),
                                    label = {
                                        Text(
                                            text = label,
                                            maxLines = 1,
                                            softWrap = false,
                                            overflow = TextOverflow.Ellipsis,
                                            fontWeight = FontWeight.SemiBold,
                                        )
                                    },
                                )
                            }
                        }
                    }

                    item(key = "vault-search") {
                        // Native Material 3 Pill Search Field
                        OutlinedTextField(
                            value = searchQuery,
                            onValueChange = { searchQuery = it },
                            singleLine = true,
                            shape = RoundedCornerShape(28.dp),
                            placeholder = {
                                Text(
                                    text = if (subTab == VaultSubTab.Credentials) {
                                        "Search credentials, hosts…"
                                    } else {
                                        "Search audit events…"
                                    },
                                    color = p.mute,
                                    style = MaterialTheme.typography.bodyMedium,
                                )
                            },
                            leadingIcon = {
                                PebbleIcon(
                                    iconRes = PebbleIcons.Search,
                                    contentDescription = null,
                                    tint = p.mute,
                                    size = 20.dp,
                                )
                            },
                            trailingIcon = if (searchQuery.isNotEmpty()) {
                                {
                                    IconButton(onClick = { searchQuery = "" }) {
                                        PebbleIcon(
                                            iconRes = PebbleIcons.Close,
                                            contentDescription = "Clear search",
                                            tint = p.mute,
                                            size = 18.dp,
                                        )
                                    }
                                }
                            } else {
                                null
                            },
                            textStyle = TextStyle(color = p.text, fontSize = 15.sp),
                            colors = OutlinedTextFieldDefaults.colors(
                                focusedContainerColor = p.card,
                                unfocusedContainerColor = p.card,
                                focusedBorderColor = p.brand,
                                unfocusedBorderColor = p.s2,
                                cursorColor = p.brand,
                            ),
                            modifier = Modifier.fillMaxWidth(),
                        )
                    }

                    if (subTab == VaultSubTab.Credentials) {
                        item(key = "vault-filters") {
                            // Native Material 3 FilterChip Row
                            Row(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .horizontalScroll(rememberScrollState()),
                                horizontalArrangement = Arrangement.spacedBy(8.dp),
                            ) {
                                VaultCategoryFilter.entries.forEach { f ->
                                    val selected = f == category
                                    FilterChip(
                                        selected = selected,
                                        onClick = { category = f },
                                        label = {
                                            Text(
                                                text = f.label,
                                                style = MaterialTheme.typography.labelMedium,
                                                fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Medium,
                                            )
                                        },
                                        leadingIcon = if (selected) {
                                            {
                                                PebbleIcon(
                                                    iconRes = PebbleIcons.Check,
                                                    contentDescription = null,
                                                    tint = p.eye,
                                                    size = 16.dp,
                                                )
                                            }
                                        } else {
                                            null
                                        },
                                        colors = FilterChipDefaults.filterChipColors(
                                            containerColor = p.card,
                                            labelColor = p.text2,
                                            selectedContainerColor = p.brand,
                                            selectedLabelColor = p.eye,
                                            selectedLeadingIconColor = p.eye,
                                        ),
                                        border = FilterChipDefaults.filterChipBorder(
                                            enabled = true,
                                            selected = selected,
                                            borderColor = p.s2,
                                            selectedBorderColor = p.brand,
                                        ),
                                    )
                                }
                            }
                        }

                        if (filteredItems.isEmpty()) {
                            item(key = "vault-empty") {
                                VaultEmptyStateCard(
                                    iconRes = if (state.vaultItems.isEmpty()) PebbleIcons.Lock else PebbleIcons.Search,
                                    title = when {
                                        state.isLoadingVault -> "Syncing Vault…"
                                        state.vaultError != null -> "Unable to Load Vault"
                                        state.vaultItems.isEmpty() -> "Vault is Empty"
                                        else -> "No Matching Credentials"
                                    },
                                    description = when {
                                        state.vaultError != null -> state.vaultError!!
                                        state.vaultItems.isEmpty() -> PebbleI18n.t(
                                            "vault_encrypted_hid_hint",
                                            "Credentials stay encrypted on the host and type directly via native HID.",
                                        )
                                        else -> "Try a different search term or reset the category filter."
                                    },
                                    actionLabel = when {
                                        state.vaultItems.isEmpty() && !state.isLoadingVault -> "Add Credential"
                                        state.vaultItems.isNotEmpty() -> "Reset Filters"
                                        else -> null
                                    },
                                    onAction = {
                                        if (state.vaultItems.isEmpty()) {
                                            showAddSheet = true
                                        } else {
                                            searchQuery = ""
                                            category = VaultCategoryFilter.All
                                        }
                                    },
                                )
                            }
                        } else {
                            items(
                                items = filteredItems,
                                key = { it.id },
                            ) { item ->
                                Surface(
                                    shape = RoundedCornerShape(18.dp),
                                    color = p.card,
                                    tonalElevation = 1.dp,
                                    modifier = Modifier.fillMaxWidth(),
                                ) {
                                    VaultItemRow(
                                        item = item,
                                        totp = state.totpMap[item.id],
                                        onClick = { selectedItem = item },
                                        onEditClick = { editingItem = item },
                                        onRefreshTotp = { state.refreshTotp(item.id) },
                                        onDeleteClick = { pendingDelete = item },
                                    )
                                }
                            }
                            item(key = "vault-footer") {
                                Text(
                                    text = PebbleI18n.t(
                                        "vault_encrypted_hid_hint",
                                        "Credentials stay encrypted on the host and type directly via native HID.",
                                    ),
                                    color = p.mute,
                                    style = MaterialTheme.typography.bodySmall,
                                    modifier = Modifier.padding(horizontal = 8.dp, vertical = 2.dp),
                                )
                            }
                        }
                    } else {
                        if (sortedAudit.isEmpty()) {
                            item(key = "audit-empty") {
                                VaultEmptyStateCard(
                                    iconRes = PebbleIcons.CheckCircle,
                                    title = if (state.auditEvents.isEmpty()) "No Audit Events Yet" else "No Matching Events",
                                    description = if (state.auditEvents.isEmpty()) {
                                        "Every autofill challenge, completion, or security abort is recorded here."
                                    } else {
                                        "Try clearing your search query."
                                    },
                                    actionLabel = if (searchQuery.isNotEmpty()) "Clear Search" else null,
                                    onAction = { searchQuery = "" },
                                )
                            }
                        } else {
                            itemsIndexed(
                                items = sortedAudit,
                                key = { idx, ev -> "${ev.id}-${ev.resolvedTimestamp}-$idx" },
                            ) { _, ev ->
                                AuditEventCard(event = ev)
                            }
                        }
                    }
                }
            }
        }
    }

    if (showAddSheet) {
        val defaultCat = when (category) {
            VaultCategoryFilter.OsPassword -> VaultCreateCategory.OsPassword
            VaultCategoryFilter.Ssh -> VaultCreateCategory.Ssh
            VaultCategoryFilter.ApiEnv -> VaultCreateCategory.ApiEnv
            else -> VaultCreateCategory.Website
        }
        AddCredentialBottomSheet(
            initialCategory = defaultCat,
            defaultNodeId = state.hostInfo?.nodeId.orEmpty(),
            onDismiss = { showAddSheet = false },
            onSave = { req ->
                state.createVaultItem(req) { showAddSheet = false }
            },
        )
    }

    selectedItem?.let { item ->
        VaultItemDetailBottomSheet(
            item = item,
            state = state,
            onDismiss = { selectedItem = null },
            onRequestEdit = { target ->
                selectedItem = null
                editingItem = target
            },
            onRequestDelete = { target ->
                selectedItem = null
                pendingDelete = target
            },
        )
    }

    editingItem?.let { target ->
        EditCredentialBottomSheet(
            item = target,
            onDismiss = { editingItem = null },
            onSave = { req ->
                state.updateVaultItem(target.id, req) { editingItem = null }
            },
        )
    }

    pendingDelete?.let { target ->
        val displayTitle = target.title.ifBlank { target.id }
        AlertDialog(
            onDismissRequest = { pendingDelete = null },
            containerColor = p.card,
            titleContentColor = p.text,
            textContentColor = p.text2,
            title = { Text("Delete Credential?", fontWeight = FontWeight.Bold) },
            text = { Text("Are you sure you want to permanently delete \"$displayTitle\"? This action cannot be undone.") },
            confirmButton = {
                Button(
                    onClick = {
                        state.deleteVaultItem(target)
                        pendingDelete = null
                    },
                    colors = ButtonDefaults.buttonColors(containerColor = p.danger, contentColor = MaterialTheme.colorScheme.onError),
                ) {
                    Text("Delete", fontWeight = FontWeight.SemiBold)
                }
            },
            dismissButton = {
                TextButton(onClick = { pendingDelete = null }) {
                    Text("Cancel", color = p.text2)
                }
            },
        )
    }
}

@Composable
private fun VaultEmptyStateCard(
    @DrawableRes iconRes: Int,
    title: String,
    description: String,
    actionLabel: String? = null,
    onAction: () -> Unit = {},
) {
    val p = LocalPalette.current
    Surface(
        shape = RoundedCornerShape(20.dp),
        color = p.card,
        tonalElevation = 1.dp,
        modifier = Modifier.fillMaxWidth(),
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 24.dp, vertical = 36.dp),
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            Box(
                modifier = Modifier
                    .size(48.dp)
                    .clip(RoundedCornerShape(14.dp))
                    .background(p.s1),
                contentAlignment = Alignment.Center,
            ) {
                PebbleIcon(iconRes = iconRes, contentDescription = null, tint = p.brand, size = 24.dp)
            }
            Text(
                text = title,
                color = p.text,
                style = MaterialTheme.typography.titleMedium,
                fontWeight = FontWeight.SemiBold,
                textAlign = TextAlign.Center,
            )
            Text(
                text = description,
                color = p.mute,
                style = MaterialTheme.typography.bodySmall,
                textAlign = TextAlign.Center,
            )
            if (actionLabel != null) {
                Spacer(Modifier.height(4.dp))
                FilledTonalButton(onClick = onAction) {
                    Text(actionLabel)
                }
            }
        }
    }
}

@DrawableRes
private fun iconForVaultItem(item: VaultItem): Int {
    val sub = item.resolvedSubtype.lowercase()
    if (sub == "api_env" || item.envKeys.isNotEmpty()) return PebbleIcons.Tune
    return when (item.kind.lowercase()) {
        "ssh", "ssh_key" -> PebbleIcons.Code
        "env", "api_env", "api" -> PebbleIcons.Tune
        "os_password", "system", "system_key" -> PebbleIcons.DesktopWindows
        "payment_card", "bank_account", "billing_address" -> PebbleIcons.Lock
        else -> PebbleIcons.Public
    }
}

private fun badgeLabelForVaultItem(item: VaultItem): String {
    val sub = item.resolvedSubtype.lowercase()
    if (sub == "api_env" || item.envKeys.isNotEmpty()) return "API Env"
    if (sub == "os_password" || sub == "sudo") return "OS"
    return when (item.kind.lowercase()) {
        "website_login", "login" -> "Website"
        "ssh_key", "ssh" -> "SSH"
        "system_key", "system", "os_password" -> "System"
        "payment_card" -> "Card"
        "bank_account" -> "Bank"
        "billing_address" -> "Address"
        else -> item.kind.ifBlank { "Secret" }
    }
}

@Composable
private fun VaultItemRow(
    item: VaultItem,
    totp: TotpLiveState?,
    onClick: () -> Unit,
    onEditClick: () -> Unit,
    onRefreshTotp: () -> Unit,
    onDeleteClick: () -> Unit,
) {
    val p = LocalPalette.current
    var menuExpanded by remember { mutableStateOf(false) }

    Column(
        modifier = Modifier
            .fillMaxWidth()
            .clickable(onClick = onClick)
            .padding(start = 16.dp, end = 6.dp, top = 12.dp, bottom = 12.dp),
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Box(
                modifier = Modifier
                    .size(40.dp)
                    .clip(RoundedCornerShape(12.dp))
                    .background(p.brand.copy(alpha = 0.16f)),
                contentAlignment = Alignment.Center,
            ) {
                PebbleIcon(
                    iconRes = iconForVaultItem(item),
                    contentDescription = null,
                    tint = p.brand,
                    size = 20.dp,
                )
            }

            Column(
                modifier = Modifier.weight(1f),
                verticalArrangement = Arrangement.spacedBy(2.dp),
            ) {
                Text(
                    text = item.title.ifBlank { "Untitled" },
                    color = p.text,
                    style = MaterialTheme.typography.titleMedium,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
                val primaryDetail = when {
                    item.cardLast4.isNotBlank() -> listOf(item.cardBrand, "•••• ${item.cardLast4}").filter { it.isNotBlank() }.joinToString(" · ")
                    item.accountLast4.isNotBlank() -> listOf(item.bankName, "•••• ${item.accountLast4}").filter { it.isNotBlank() }.joinToString(" · ")
                    item.addrCitySummary.isNotBlank() -> listOf(item.addrLabel, item.addrCitySummary).filter { it.isNotBlank() }.joinToString(" · ")
                    else -> item.username.ifBlank { item.subtitle }
                }
                if (primaryDetail.isNotBlank()) {
                    Text(
                        text = primaryDetail,
                        color = p.text2,
                        fontSize = 13.sp,
                        fontFamily = MonoFont,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
                val hostSummary = item.hosts.takeIf { it.isNotEmpty() }?.joinToString(", ")
                    ?: item.url.ifBlank {
                        item.subtitle.takeIf { it.isNotBlank() && it != item.username }.orEmpty()
                    }
                if (hostSummary.isNotBlank()) {
                    Text(
                        text = hostSummary,
                        color = p.mute,
                        style = MaterialTheme.typography.bodySmall,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
            }

            Surface(
                shape = PebbleDimens.pillShape,
                color = p.s1,
            ) {
                Text(
                    text = badgeLabelForVaultItem(item),
                    color = p.text2,
                    style = MaterialTheme.typography.labelSmall,
                    fontWeight = FontWeight.SemiBold,
                    modifier = Modifier.padding(horizontal = 9.dp, vertical = 4.dp),
                )
            }

            Box {
                IconButton(onClick = { menuExpanded = true }) {
                    PebbleIcon(
                        iconRes = PebbleIcons.MoreVert,
                        contentDescription = "More actions",
                        tint = p.mute,
                        size = 20.dp,
                    )
                }
                DropdownMenu(
                    expanded = menuExpanded,
                    onDismissRequest = { menuExpanded = false },
                    containerColor = p.s1,
                ) {
                    DropdownMenuItem(
                        text = { Text("Edit Credential", color = p.text) },
                        leadingIcon = {
                            PebbleIcon(
                                iconRes = PebbleIcons.Tune,
                                contentDescription = null,
                                tint = p.text2,
                                size = 18.dp,
                            )
                        },
                        onClick = {
                            menuExpanded = false
                            onEditClick()
                        },
                    )
                    if (item.hasTotp) {
                        DropdownMenuItem(
                            text = { Text("Refresh TOTP", color = p.text) },
                            leadingIcon = {
                                PebbleIcon(
                                    iconRes = PebbleIcons.Schedule,
                                    contentDescription = null,
                                    tint = p.brand,
                                    size = 18.dp,
                                )
                            },
                            onClick = {
                                menuExpanded = false
                                onRefreshTotp()
                            },
                        )
                    }
                    DropdownMenuItem(
                        text = {
                            Text(
                                text = "Delete Credential",
                                color = p.danger,
                                fontWeight = FontWeight.Medium,
                            )
                        },
                        leadingIcon = {
                            PebbleIcon(
                                iconRes = PebbleIcons.DeleteOutline,
                                contentDescription = null,
                                tint = p.danger,
                                size = 18.dp,
                            )
                        },
                        onClick = {
                            menuExpanded = false
                            onDeleteClick()
                        },
                    )
                }
            }
        }

        if (item.hasTotp) {
            val formattedCode = totp?.code?.let { raw ->
                if (raw.length == 6) "${raw.take(3)} ${raw.drop(3)}" else raw
            } ?: "••• •••"
            val rem = totp?.remainingSec ?: 30
            val period = (totp?.period ?: 30).coerceAtLeast(1)
            val progress = (rem.toFloat() / period.toFloat()).coerceIn(0f, 1f)
            val expiring = rem <= 5

            Row(
                modifier = Modifier
                    .padding(start = 52.dp, end = 10.dp)
                    .clip(PebbleDimens.pillShape)
                    .background(if (expiring) p.amberBg else p.sage)
                    .clickable(onClick = onRefreshTotp)
                    .padding(horizontal = 12.dp, vertical = 6.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                CircularProgressIndicator(
                    progress = { progress },
                    modifier = Modifier.size(16.dp),
                    strokeWidth = 2.dp,
                    color = if (expiring) p.busyInk else p.sageInk,
                    trackColor = (if (expiring) p.busyInk else p.sageInk).copy(alpha = 0.22f),
                )
                Text(
                    text = formattedCode,
                    color = if (expiring) p.busyInk else p.sageInk,
                    fontSize = 14.sp,
                    fontFamily = MonoFont,
                    fontWeight = FontWeight.Bold,
                )
                Text(
                    text = "${rem}s",
                    color = if (expiring) p.busyInk else p.sageInk,
                    fontSize = 11.sp,
                    fontFamily = MonoFont,
                )
            }
        }
    }
}

@Composable
private fun AuditEventCard(event: AuditEvent) {
    val p = LocalPalette.current
    val outcomeLower = (event.outcome.ifBlank { event.action }).lowercase()
    val (badgeBg, badgeInk) = when {
        outcomeLower.contains("success") || outcomeLower.contains("ok") || outcomeLower.contains("complete") ->
            p.sage to p.sageInk
        outcomeLower.contains("deny") || outcomeLower.contains("fail") || outcomeLower.contains("reject") || outcomeLower.contains("abort") ->
            p.pink to p.pinkInk
        else -> p.lilac to p.lilacInk
    }

    Surface(
        shape = RoundedCornerShape(18.dp),
        color = p.card,
        tonalElevation = 1.dp,
        modifier = Modifier.fillMaxWidth(),
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(14.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text(
                    text = if (event.mode.isNotBlank()) FillModeOption.fromWire(event.mode).label else event.action.ifBlank { "Autofill Event" },
                    color = p.text,
                    style = MaterialTheme.typography.titleMedium,
                )
                Surface(
                    shape = PebbleDimens.pillShape,
                    color = badgeBg,
                ) {
                    Text(
                        text = event.outcome.ifBlank { event.action.ifBlank { "recorded" } }.uppercase(),
                        color = badgeInk,
                        style = MaterialTheme.typography.labelSmall,
                        fontWeight = FontWeight.SemiBold,
                        modifier = Modifier.padding(horizontal = 9.dp, vertical = 3.dp),
                    )
                }
            }

            Row(
                horizontalArrangement = Arrangement.spacedBy(8.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                val clipClean = !event.clipboardTouched
                Surface(
                    shape = PebbleDimens.pillShape,
                    color = if (clipClean) p.sage else p.pink,
                ) {
                    Text(
                        text = if (clipClean) "Clipboard Clean" else "Clipboard Touched",
                        color = if (clipClean) p.sageInk else p.pinkInk,
                        style = MaterialTheme.typography.labelSmall,
                        fontWeight = FontWeight.SemiBold,
                        modifier = Modifier.padding(horizontal = 9.dp, vertical = 3.dp),
                    )
                }
                if (event.resolvedTimestamp.isNotBlank()) {
                    Text(
                        text = event.resolvedTimestamp.take(19).replace("T", " "),
                        color = p.mute,
                        fontSize = 11.sp,
                        fontFamily = MonoFont,
                    )
                }
            }

            val detail = event.injectedFields.takeIf { it.isNotEmpty() }?.joinToString(", ")
                ?: event.reason.ifBlank { event.itemId.take(16) }
            if (detail.isNotBlank()) {
                Text(
                    text = detail,
                    color = p.text2,
                    style = MaterialTheme.typography.bodySmall,
                )
            }
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun AddCredentialBottomSheet(
    initialCategory: VaultCreateCategory,
    defaultNodeId: String,
    onDismiss: () -> Unit,
    onSave: (CreateVaultItemRequest) -> Unit,
) {
    val p = LocalPalette.current
    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)

    var category by remember { mutableStateOf(initialCategory) }
    var title by remember { mutableStateOf("") }
    var username by remember { mutableStateOf("") }
    var password by remember { mutableStateOf("") }
    var showPassword by remember { mutableStateOf(false) }
    var url by remember { mutableStateOf("") }
    var hosts by remember { mutableStateOf("") }
    var totpSecret by remember { mutableStateOf("") }

    val fieldShape = RoundedCornerShape(14.dp)
    val fieldColors = OutlinedTextFieldDefaults.colors(
        focusedBorderColor = p.brand,
        unfocusedBorderColor = p.s2,
        focusedLabelColor = p.brand,
        unfocusedLabelColor = p.mute,
        cursorColor = p.brand,
    )

    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = sheetState,
        containerColor = p.card,
        contentColor = p.text,
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .verticalScroll(rememberScrollState())
                .navigationBarsPadding()
                .imePadding()
                .padding(horizontal = 20.dp)
                .padding(bottom = 20.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Text(
                text = "Add Credential",
                style = MaterialTheme.typography.titleLarge,
                color = p.text,
            )

            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .horizontalScroll(rememberScrollState()),
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                VaultCreateCategory.entries.forEach { cat ->
                    val selected = cat == category
                    FilterChip(
                        selected = selected,
                        onClick = { category = cat },
                        label = { Text(cat.label) },
                        leadingIcon = if (selected) {
                            {
                                PebbleIcon(
                                    iconRes = PebbleIcons.Check,
                                    contentDescription = null,
                                    tint = p.eye,
                                    size = 16.dp,
                                )
                            }
                        } else {
                            null
                        },
                        colors = FilterChipDefaults.filterChipColors(
                            containerColor = p.s1,
                            labelColor = p.text2,
                            selectedContainerColor = p.brand,
                            selectedLabelColor = p.eye,
                        ),
                    )
                }
            }

            OutlinedTextField(
                value = title,
                onValueChange = { title = it },
                label = { Text("Title *") },
                singleLine = true,
                shape = fieldShape,
                colors = fieldColors,
                modifier = Modifier.fillMaxWidth(),
            )

            if (category != VaultCreateCategory.ApiEnv) {
                OutlinedTextField(
                    value = username,
                    onValueChange = { username = it },
                    label = { Text("Username / Email") },
                    singleLine = true,
                    shape = fieldShape,
                    colors = fieldColors,
                    modifier = Modifier.fillMaxWidth(),
                )
            }

            OutlinedTextField(
                value = password,
                onValueChange = { password = it },
                label = {
                    Text(if (category == VaultCreateCategory.ApiEnv) "Secret / Token Value" else "Password / Secret")
                },
                singleLine = true,
                shape = fieldShape,
                colors = fieldColors,
                visualTransformation = if (showPassword) VisualTransformation.None else PasswordVisualTransformation(),
                trailingIcon = {
                    IconButton(onClick = { showPassword = !showPassword }) {
                        PebbleIcon(
                            iconRes = if (showPassword) PebbleIcons.VisibilityOff else PebbleIcons.Visibility,
                            contentDescription = if (showPassword) "Hide secret" else "Show secret",
                            tint = p.mute,
                            size = 20.dp,
                        )
                    }
                },
                modifier = Modifier.fillMaxWidth(),
            )

            if (category == VaultCreateCategory.Website) {
                OutlinedTextField(
                    value = url,
                    onValueChange = { url = it },
                    label = { Text("URL (https://...)") },
                    singleLine = true,
                    shape = fieldShape,
                    colors = fieldColors,
                    modifier = Modifier.fillMaxWidth(),
                )
            }

            if (category != VaultCreateCategory.ApiEnv) {
                OutlinedTextField(
                    value = hosts,
                    onValueChange = { hosts = it },
                    label = { Text("Hosts (comma separated, optional)") },
                    singleLine = true,
                    shape = fieldShape,
                    colors = fieldColors,
                    modifier = Modifier.fillMaxWidth(),
                )
            }

            if (category == VaultCreateCategory.Website) {
                OutlinedTextField(
                    value = totpSecret,
                    onValueChange = { totpSecret = it },
                    label = { Text("TOTP Secret (optional)") },
                    singleLine = true,
                    shape = fieldShape,
                    colors = fieldColors,
                    modifier = Modifier.fillMaxWidth(),
                )
            }

            Spacer(Modifier.height(4.dp))

            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.End,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                TextButton(onClick = onDismiss) {
                    Text("Cancel", color = p.text2)
                }
                Spacer(Modifier.width(8.dp))
                Button(
                    onClick = {
                        val hostList = hosts.split(",").map { it.trim() }.filter { it.isNotEmpty() }
                        onSave(
                            CreateVaultItemRequest(
                                kind = category.wireKind,
                                subtype = category.wireSubtype,
                                title = title.trim(),
                                username = username.trim(),
                                password = password.takeIf { it.isNotEmpty() },
                                url = url.trim(),
                                hosts = hostList,
                                targetNodeId = defaultNodeId,
                                totpSecret = totpSecret.trim().takeIf { it.isNotEmpty() },
                            ),
                        )
                    },
                    enabled = title.trim().isNotEmpty(),
                    colors = ButtonDefaults.buttonColors(containerColor = p.brand, contentColor = p.eye),
                ) {
                    Text("Save Credential", fontWeight = FontWeight.SemiBold)
                }
            }
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun VaultItemDetailBottomSheet(
    item: VaultItem,
    state: RemoteAppState,
    onDismiss: () -> Unit,
    onRequestEdit: (VaultItem) -> Unit,
    onRequestDelete: (VaultItem) -> Unit,
) {
    val p = LocalPalette.current
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)

    SecureScreenEffect(enabled = state.screenSecurityEnabled)

    val initialNeedsUnlock = remember(item.id, state.requireBiometricLock) {
        state.requireBiometricLock && !BiometricSessionCache.isUnlocked()
    }
    var revealed by remember(item.id) { mutableStateOf<VaultRevealedItem?>(null) }
    var isLoading by remember(item.id) { mutableStateOf(!initialNeedsUnlock) }
    var isLockedByBiometric by remember(item.id) { mutableStateOf(initialNeedsUnlock) }
    var errorMessage by remember(item.id) { mutableStateOf<String?>(null) }
    var visibleFields by remember(item.id) { mutableStateOf<Set<String>>(emptySet()) }

    fun loadReveal() {
        isLockedByBiometric = false
        isLoading = true
        errorMessage = null
        scope.launch {
            runCatching { state.revealVaultItem(item.id) }
                .onSuccess { res ->
                    revealed = res
                    if (item.hasTotp) state.refreshTotp(item.id)
                }
                .onFailure { err ->
                    errorMessage = err.message ?: "Failed to decrypt credential"
                }
            isLoading = false
        }
    }

    fun requestUnlockAndReveal() {
        errorMessage = null
        BiometricAuthHelper.authenticateIfNeeded(
            context = context,
            requireLock = state.requireBiometricLock,
            title = PebbleI18n.t("android_biometric_reveal_title", "Unlock Credential"),
            subtitle = PebbleI18n.t(
                "android_biometric_reveal_subtitle",
                "Verify your identity to reveal {name}.",
            ).replace("{name}", item.title.ifBlank { item.id }),
            onSuccess = { loadReveal() },
            onError = { err ->
                isLockedByBiometric = true
                errorMessage = err
            },
        )
    }

    LaunchedEffect(item.id) {
        if (!state.requireBiometricLock || BiometricSessionCache.isUnlocked()) {
            loadReveal()
        } else {
            // Do not force-pop BiometricPrompt on open; let the user tap the clean unlock button.
            isLockedByBiometric = true
            isLoading = false
            errorMessage = null
        }
    }

    val reducedMotion = rememberPebbleReducedMotion()
    var copiedFieldId by remember { mutableStateOf<String?>(null) }
    var copyResetJob by remember { mutableStateOf<Job?>(null) }

    fun copyValue(fieldId: String, label: String, value: String, sensitive: Boolean = false) {
        if (value.isEmpty()) return
        SafeClipboard.copy(
            context = context,
            label = label,
            value = value,
            sensitive = sensitive,
            clearAfterSeconds = state.clipboardClearSeconds,
            scope = state.scope,
        )
        state.notifyCopied(label, clearAfterSeconds = if (sensitive) state.clipboardClearSeconds else 0)
        copiedFieldId = fieldId
        copyResetJob?.cancel()
        copyResetJob = scope.launch {
            delay(1600L)
            if (copiedFieldId == fieldId) copiedFieldId = null
        }
    }

    val activeItem = revealed?.item ?: item
    val displayTitle = activeItem.title.ifBlank { activeItem.id }
    val totpLive = state.totpMap[item.id]

    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = sheetState,
        containerColor = p.card,
        contentColor = p.text,
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .verticalScroll(rememberScrollState())
                .navigationBarsPadding()
                .padding(horizontal = 20.dp)
                .padding(bottom = 24.dp),
            verticalArrangement = Arrangement.spacedBy(14.dp),
        ) {
            // Header
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                Box(
                    modifier = Modifier
                        .size(44.dp)
                        .clip(RoundedCornerShape(12.dp))
                        .background(p.brand.copy(alpha = 0.16f)),
                    contentAlignment = Alignment.Center,
                ) {
                    PebbleIcon(
                        iconRes = iconForVaultItem(activeItem),
                        contentDescription = null,
                        tint = p.brand,
                        size = 22.dp,
                    )
                }
                Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                    Text(
                        text = displayTitle,
                        color = p.text,
                        style = MaterialTheme.typography.titleLarge,
                        maxLines = 2,
                        overflow = TextOverflow.Ellipsis,
                    )
                    Text(
                        text = badgeLabelForVaultItem(activeItem),
                        color = p.mute,
                        style = MaterialTheme.typography.bodySmall,
                    )
                }
                IconButton(
                    onClick = {
                        if (isLockedByBiometric) requestUnlockAndReveal() else loadReveal()
                    },
                    enabled = !isLoading,
                ) {
                    PebbleIcon(
                        iconRes = PebbleIcons.Refresh,
                        contentDescription = "Refresh",
                        tint = p.text2,
                        size = 20.dp,
                    )
                }
            }

            // Live TOTP card if applicable
            if (activeItem.hasTotp || !revealed?.totpCode.isNullOrBlank()) {
                val codeRaw = totpLive?.code?.takeIf { it.isNotBlank() } ?: revealed?.totpCode.orEmpty()
                val rem = totpLive?.remainingSec ?: (revealed?.totpRemainingSec ?: 30)
                val period = (totpLive?.period ?: 30).coerceAtLeast(1)
                val progress = (rem.toFloat() / period.toFloat()).coerceIn(0f, 1f)
                val expiring = rem <= 5
                val formatted = if (codeRaw.length == 6) "${codeRaw.take(3)} ${codeRaw.drop(3)}" else codeRaw.ifBlank { "••• •••" }

                Surface(
                    shape = RoundedCornerShape(16.dp),
                    color = if (expiring) p.amberBg else p.sage,
                    modifier = Modifier.fillMaxWidth(),
                ) {
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(horizontal = 14.dp, vertical = 12.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(12.dp),
                    ) {
                        CircularProgressIndicator(
                            progress = { progress },
                            modifier = Modifier.size(22.dp),
                            strokeWidth = 2.5.dp,
                            color = if (expiring) p.busyInk else p.sageInk,
                            trackColor = (if (expiring) p.busyInk else p.sageInk).copy(alpha = 0.22f),
                        )
                        Column(modifier = Modifier.weight(1f)) {
                            Text(
                                text = "One-Time Password (${rem}s)",
                                color = (if (expiring) p.busyInk else p.sageInk).copy(alpha = 0.85f),
                                style = MaterialTheme.typography.labelSmall,
                            )
                            Text(
                                text = formatted,
                                color = if (expiring) p.busyInk else p.sageInk,
                                fontSize = 20.sp,
                                fontFamily = MonoFont,
                                fontWeight = FontWeight.Bold,
                            )
                        }
                        if (codeRaw.isNotBlank()) {
                            VaultCopyTextButton(
                                copied = copiedFieldId == "totp",
                                defaultColor = if (expiring) p.busyInk else p.sageInk,
                                copiedColor = p.sageInk,
                                reducedMotion = reducedMotion,
                                onClick = { copyValue("totp", "TOTP code", codeRaw, sensitive = true) },
                            )
                        }
                    }
                }
            }

            // Secrets section
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text(
                    text = "SECRET VALUES",
                    color = p.mute,
                    style = MaterialTheme.typography.labelSmall,
                    fontWeight = FontWeight.SemiBold,
                )
                val envMap = revealed?.secret?.env.orEmpty()
                if (envMap.isNotEmpty()) {
                    VaultCopyTextButton(
                        copied = copiedFieldId == "env-all",
                        defaultLabel = "Copy All (.env)",
                        defaultColor = p.brand,
                        copiedColor = p.sageInk,
                        reducedMotion = reducedMotion,
                        contentPadding = PaddingValues(horizontal = 8.dp, vertical = 2.dp),
                        onClick = {
                            val allEnv = envMap.keys.sorted().joinToString("\n") { k -> "$k=${envMap[k].orEmpty()}" }
                            copyValue("env-all", ".env", allEnv, sensitive = true)
                        },
                    )
                }
            }

            Surface(
                shape = RoundedCornerShape(16.dp),
                color = p.s1,
                modifier = Modifier.fillMaxWidth(),
            ) {
                when {
                    isLockedByBiometric && revealed == null -> {
                        Column(
                            modifier = Modifier
                                .fillMaxWidth()
                                .padding(horizontal = 18.dp, vertical = 22.dp),
                            horizontalAlignment = Alignment.CenterHorizontally,
                            verticalArrangement = Arrangement.spacedBy(10.dp),
                        ) {
                            Box(
                                modifier = Modifier
                                    .size(44.dp)
                                    .clip(RoundedCornerShape(12.dp))
                                    .background(p.brand.copy(alpha = 0.14f)),
                                contentAlignment = Alignment.Center,
                            ) {
                                PebbleIcon(
                                    iconRes = PebbleIcons.Lock,
                                    contentDescription = null,
                                    tint = p.brand,
                                    size = 22.dp,
                                )
                            }
                            Text(
                                text = "Biometric Lock Enabled",
                                color = p.text,
                                style = MaterialTheme.typography.titleSmall,
                                fontWeight = FontWeight.SemiBold,
                            )
                            Text(
                                text = "Tap below to authenticate and reveal secrets. Stays unlocked for 5 minutes.",
                                color = p.text2,
                                style = MaterialTheme.typography.bodySmall,
                                textAlign = TextAlign.Center,
                            )
                            if (!errorMessage.isNullOrBlank()) {
                                Text(
                                    text = errorMessage!!,
                                    color = p.danger,
                                    style = MaterialTheme.typography.bodySmall,
                                    textAlign = TextAlign.Center,
                                )
                            }
                            Spacer(Modifier.height(2.dp))
                            Button(
                                onClick = { requestUnlockAndReveal() },
                                colors = ButtonDefaults.buttonColors(containerColor = p.brand, contentColor = p.eye),
                                shape = PebbleDimens.pillShape,
                            ) {
                                Text("Unlock & Reveal", fontWeight = FontWeight.SemiBold)
                            }
                        }
                    }
                    isLoading && revealed == null -> {
                        Row(
                            modifier = Modifier
                                .fillMaxWidth()
                                .padding(16.dp),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(12.dp),
                        ) {
                            CircularProgressIndicator(
                                modifier = Modifier.size(18.dp),
                                strokeWidth = 2.dp,
                                color = p.brand,
                            )
                            Text("Decrypting credential on host…", color = p.text2, style = MaterialTheme.typography.bodyMedium)
                        }
                    }
                    errorMessage != null && revealed == null -> {
                        Column(
                            modifier = Modifier
                                .fillMaxWidth()
                                .padding(16.dp),
                            verticalArrangement = Arrangement.spacedBy(8.dp),
                        ) {
                            Text(errorMessage!!, color = p.danger, style = MaterialTheme.typography.bodySmall)
                            OutlinedButton(onClick = { loadReveal() }) {
                                Text("Retry", color = p.text)
                            }
                        }
                    }
                    else -> {
                        val sec = revealed?.secret
                        val rows = buildList {
                            if (activeItem.username.isNotBlank()) add(Triple("username", "Username", activeItem.username to false))
                            if (!sec?.password.isNullOrEmpty()) add(Triple("password", "Password", sec!!.password to true))
                            sec?.env?.keys?.sorted()?.forEach { k ->
                                add(Triple("env-$k", k, (sec.env[k].orEmpty()) to true))
                            }
                            if (activeItem.sshPublicKey.isNotBlank()) add(Triple("ssh-pub", "SSH Public Key", activeItem.sshPublicKey to false))
                            if (!sec?.privateKey.isNullOrBlank()) add(Triple("ssh-priv", "SSH Private Key", sec!!.privateKey to true))
                            if (!sec?.passphrase.isNullOrEmpty()) add(Triple("ssh-pass", "Key Passphrase", sec!!.passphrase to true))
                            if (!sec?.totpSecret.isNullOrBlank()) add(Triple("totp-sec", "TOTP Secret", sec!!.totpSecret to true))
                            sec?.customFields?.keys?.sorted()?.forEach { k ->
                                add(Triple("custom-$k", k, (sec.customFields[k].orEmpty()) to true))
                            }
                        }
                        if (rows.isEmpty() && sec?.note.isNullOrBlank()) {
                            Text(
                                text = "No secret fields stored for this credential.",
                                color = p.mute,
                                style = MaterialTheme.typography.bodySmall,
                                modifier = Modifier.padding(16.dp),
                            )
                        } else {
                            Column(modifier = Modifier.fillMaxWidth()) {
                                rows.forEachIndexed { idx, (fieldId, label, pair) ->
                                    val (rawVal, sensitive) = pair
                                    if (idx > 0) {
                                        HorizontalDivider(color = p.s2.copy(alpha = 0.7f), thickness = 0.75.dp)
                                    }
                                    val shown = !sensitive || fieldId in visibleFields
                                    VaultDetailFieldRow(
                                        label = label,
                                        value = rawVal,
                                        sensitive = sensitive,
                                        shown = shown,
                                        copied = copiedFieldId == fieldId,
                                        reducedMotion = reducedMotion,
                                        onToggleShown = {
                                            visibleFields = if (fieldId in visibleFields) {
                                                visibleFields - fieldId
                                            } else {
                                                visibleFields + fieldId
                                            }
                                        },
                                        onCopy = { copyValue(fieldId, label, rawVal, sensitive = sensitive) },
                                    )
                                }
                                if (!sec?.note.isNullOrBlank()) {
                                    if (rows.isNotEmpty()) {
                                        HorizontalDivider(color = p.s2.copy(alpha = 0.7f), thickness = 0.75.dp)
                                    }
                                    Column(
                                        modifier = Modifier
                                            .fillMaxWidth()
                                            .padding(14.dp),
                                        verticalArrangement = Arrangement.spacedBy(4.dp),
                                    ) {
                                        Text("Note", color = p.mute, style = MaterialTheme.typography.labelSmall)
                                        SelectionContainer {
                                            Text(sec!!.note, color = p.text, style = MaterialTheme.typography.bodyMedium)
                                        }
                                    }
                                }
                            }
                        }
                    }
                }
            }

            // Metadata section
            val metaRows = buildList {
                if (activeItem.url.isNotBlank()) add("URL" to activeItem.url)
                if (activeItem.hosts.isNotEmpty()) add("Hosts" to activeItem.hosts.joinToString(", "))
                if (activeItem.sshHost.isNotBlank()) {
                    val target = if (activeItem.sshPort > 0 && activeItem.sshPort != 22) {
                        "${activeItem.sshHost}:${activeItem.sshPort}"
                    } else {
                        activeItem.sshHost
                    }
                    add("SSH Host" to target)
                }
                if (activeItem.sshFingerprint.isNotBlank()) add("Fingerprint" to activeItem.sshFingerprint)
                if (activeItem.targetNodeId.isNotBlank()) add("Target Device" to activeItem.targetNodeId.removePrefix("host:"))
                if (activeItem.updatedAt.isNotBlank()) add("Updated" to activeItem.updatedAt.take(19).replace("T", " "))
            }
            if (metaRows.isNotEmpty()) {
                Text(
                    text = "DETAILS",
                    color = p.mute,
                    style = MaterialTheme.typography.labelSmall,
                    fontWeight = FontWeight.SemiBold,
                )
                Surface(
                    shape = RoundedCornerShape(16.dp),
                    color = p.s1,
                    modifier = Modifier.fillMaxWidth(),
                ) {
                    Column(modifier = Modifier.fillMaxWidth()) {
                        metaRows.forEachIndexed { idx, (label, value) ->
                            if (idx > 0) {
                                HorizontalDivider(color = p.s2.copy(alpha = 0.7f), thickness = 0.75.dp)
                            }
                            Row(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .padding(horizontal = 14.dp, vertical = 10.dp),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(8.dp),
                            ) {
                                Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                                    Text(label, color = p.mute, style = MaterialTheme.typography.labelSmall)
                                    SelectionContainer {
                                        Text(
                                            text = value,
                                            color = p.text,
                                            fontSize = 13.sp,
                                            fontFamily = if (label == "Fingerprint" || label == "Updated") MonoFont else null,
                                            maxLines = 2,
                                            overflow = TextOverflow.Ellipsis,
                                        )
                                    }
                                }
                                if (label == "URL" || label == "Hosts" || label == "SSH Host" || label == "Fingerprint") {
                                    val metaId = "meta-$label"
                                    VaultCopyTextButton(
                                        copied = copiedFieldId == metaId,
                                        defaultColor = p.brand,
                                        copiedColor = p.sageInk,
                                        reducedMotion = reducedMotion,
                                        onClick = { copyValue(metaId, label, value) },
                                    )
                                }
                            }
                        }
                    }
                }
            }

            // Edit & Destructive actions (delete opens 2-step confirmation AlertDialog)
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Row(horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                    TextButton(onClick = { onRequestEdit(activeItem) }) {
                        PebbleIcon(
                            iconRes = PebbleIcons.Tune,
                            contentDescription = null,
                            tint = p.brand,
                            size = 18.dp,
                        )
                        Spacer(Modifier.width(6.dp))
                        Text("Edit", color = p.brand, fontWeight = FontWeight.Medium)
                    }
                    TextButton(
                        onClick = { onRequestDelete(activeItem) },
                        colors = ButtonDefaults.textButtonColors(contentColor = p.danger),
                    ) {
                        PebbleIcon(
                            iconRes = PebbleIcons.DeleteOutline,
                            contentDescription = null,
                            tint = p.danger,
                            size = 18.dp,
                        )
                        Spacer(Modifier.width(6.dp))
                        Text("Delete", fontWeight = FontWeight.Medium)
                    }
                }
                TextButton(onClick = onDismiss) {
                    Text("Done", color = p.text2)
                }
            }
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun EditCredentialBottomSheet(
    item: VaultItem,
    onDismiss: () -> Unit,
    onSave: (UpdateVaultItemRequest) -> Unit,
) {
    val p = LocalPalette.current
    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)

    var title by remember(item.id) { mutableStateOf(item.title) }
    var username by remember(item.id) { mutableStateOf(item.username) }
    var password by remember(item.id) { mutableStateOf("") }
    var showPassword by remember(item.id) { mutableStateOf(false) }
    var url by remember(item.id) { mutableStateOf(item.url) }
    var hosts by remember(item.id) { mutableStateOf(item.hosts.joinToString(", ")) }
    var totpSecret by remember(item.id) { mutableStateOf("") }

    val fieldShape = RoundedCornerShape(14.dp)
    val fieldColors = OutlinedTextFieldDefaults.colors(
        focusedBorderColor = p.brand,
        unfocusedBorderColor = p.s2,
        focusedLabelColor = p.brand,
        unfocusedLabelColor = p.mute,
        cursorColor = p.brand,
    )

    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = sheetState,
        containerColor = p.card,
        contentColor = p.text,
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .verticalScroll(rememberScrollState())
                .navigationBarsPadding()
                .imePadding()
                .padding(horizontal = 20.dp)
                .padding(bottom = 20.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Text(
                text = "Edit Credential",
                style = MaterialTheme.typography.titleLarge,
                color = p.text,
            )

            OutlinedTextField(
                value = title,
                onValueChange = { title = it },
                label = { Text("Title *") },
                singleLine = true,
                shape = fieldShape,
                colors = fieldColors,
                modifier = Modifier.fillMaxWidth(),
            )
            OutlinedTextField(
                value = username,
                onValueChange = { username = it },
                label = { Text("Username / Email") },
                singleLine = true,
                shape = fieldShape,
                colors = fieldColors,
                modifier = Modifier.fillMaxWidth(),
            )
            OutlinedTextField(
                value = password,
                onValueChange = { password = it },
                label = { Text("New Password / Secret (leave blank to keep)") },
                singleLine = true,
                shape = fieldShape,
                colors = fieldColors,
                visualTransformation = if (showPassword) VisualTransformation.None else PasswordVisualTransformation(),
                trailingIcon = {
                    IconButton(onClick = { showPassword = !showPassword }) {
                        PebbleIcon(
                            iconRes = if (showPassword) PebbleIcons.VisibilityOff else PebbleIcons.Visibility,
                            contentDescription = if (showPassword) "Hide secret" else "Show secret",
                            tint = p.mute,
                            size = 20.dp,
                        )
                    }
                },
                modifier = Modifier.fillMaxWidth(),
            )
            OutlinedTextField(
                value = url,
                onValueChange = { url = it },
                label = { Text("URL") },
                singleLine = true,
                shape = fieldShape,
                colors = fieldColors,
                modifier = Modifier.fillMaxWidth(),
            )
            OutlinedTextField(
                value = hosts,
                onValueChange = { hosts = it },
                label = { Text("Hosts (comma separated)") },
                singleLine = true,
                shape = fieldShape,
                colors = fieldColors,
                modifier = Modifier.fillMaxWidth(),
            )
            OutlinedTextField(
                value = totpSecret,
                onValueChange = { totpSecret = it },
                label = { Text("New TOTP Secret (leave blank to keep)") },
                singleLine = true,
                shape = fieldShape,
                colors = fieldColors,
                modifier = Modifier.fillMaxWidth(),
            )

            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.End,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                TextButton(onClick = onDismiss) {
                    Text("Cancel", color = p.text2)
                }
                Spacer(Modifier.width(8.dp))
                Button(
                    onClick = {
                        val hostList = hosts.split(",").map { it.trim() }.filter { it.isNotEmpty() }
                        onSave(
                            UpdateVaultItemRequest(
                                title = title.trim(),
                                username = username.trim(),
                                password = password.takeIf { it.isNotEmpty() },
                                url = url.trim(),
                                hosts = hostList,
                                totpSecret = totpSecret.trim().takeIf { it.isNotEmpty() },
                            ),
                        )
                    },
                    enabled = title.trim().isNotEmpty(),
                    colors = ButtonDefaults.buttonColors(containerColor = p.brand, contentColor = p.eye),
                ) {
                    Text("Save Changes", fontWeight = FontWeight.SemiBold)
                }
            }
        }
    }
}

@Composable
private fun VaultCopyTextButton(
    copied: Boolean,
    defaultLabel: String = "Copy",
    defaultColor: Color,
    copiedColor: Color,
    reducedMotion: Boolean,
    contentPadding: PaddingValues = ButtonDefaults.TextButtonContentPadding,
    onClick: () -> Unit,
) {
    val labelColor by animateColorAsState(
        targetValue = if (copied) copiedColor else defaultColor,
        animationSpec = PebbleMotion.fastTween(reducedMotion),
        label = "vault_copy_color",
    )
    val scale by animateFloatAsState(
        targetValue = if (copied && !reducedMotion) 1.05f else 1f,
        animationSpec = PebbleMotion.fastTween(reducedMotion),
        label = "vault_copy_scale",
    )
    TextButton(
        onClick = onClick,
        contentPadding = contentPadding,
        modifier = Modifier.graphicsLayer {
            scaleX = scale
            scaleY = scale
        },
    ) {
        Text(
            text = if (copied) "Copied" else defaultLabel,
            color = labelColor,
            style = MaterialTheme.typography.labelMedium,
            fontWeight = FontWeight.SemiBold,
        )
    }
}

@Composable
private fun VaultDetailFieldRow(
    label: String,
    value: String,
    sensitive: Boolean,
    shown: Boolean,
    copied: Boolean,
    reducedMotion: Boolean,
    onToggleShown: () -> Unit,
    onCopy: () -> Unit,
) {
    val p = LocalPalette.current
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .clickable(enabled = sensitive, onClick = onToggleShown)
            .padding(start = 14.dp, end = 6.dp, top = 10.dp, bottom = 10.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(3.dp)) {
            Text(label, color = p.mute, style = MaterialTheme.typography.labelSmall)
            if (shown) {
                SelectionContainer {
                    Text(
                        text = value,
                        color = p.text,
                        fontSize = 13.sp,
                        fontFamily = MonoFont,
                        maxLines = 5,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
            } else {
                Text(
                    text = "•".repeat(value.length.coerceIn(8, 18)),
                    color = p.text2,
                    fontSize = 13.sp,
                    fontFamily = MonoFont,
                    maxLines = 1,
                )
            }
        }
        if (sensitive) {
            IconButton(onClick = onToggleShown) {
                PebbleIcon(
                    iconRes = if (shown) PebbleIcons.VisibilityOff else PebbleIcons.Visibility,
                    contentDescription = if (shown) "Hide $label" else "Show $label",
                    tint = p.text2,
                    size = 19.dp,
                )
            }
        }
        VaultCopyTextButton(
            copied = copied,
            defaultColor = p.brand,
            copiedColor = p.sageInk,
            reducedMotion = reducedMotion,
            contentPadding = PaddingValues(horizontal = 8.dp, vertical = 4.dp),
            onClick = onCopy,
        )
    }
}
