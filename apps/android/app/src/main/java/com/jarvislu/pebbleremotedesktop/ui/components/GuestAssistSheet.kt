package com.jarvislu.pebbleremotedesktop.ui.components

import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.IconButton
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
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
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.jarvislu.pebbleremotedesktop.data.GuestPermissionMode
import com.jarvislu.pebbleremotedesktop.data.GuestSession
import com.jarvislu.pebbleremotedesktop.data.GuestSessionResponse
import com.jarvislu.pebbleremotedesktop.data.GuestSessionState
import com.jarvislu.pebbleremotedesktop.data.MappedGuestError
import com.jarvislu.pebbleremotedesktop.data.RemoteClient
import com.jarvislu.pebbleremotedesktop.data.computeGuestRemainingSeconds
import com.jarvislu.pebbleremotedesktop.data.formatGuestCode9
import com.jarvislu.pebbleremotedesktop.data.formatGuestCountdownMMSS
import com.jarvislu.pebbleremotedesktop.data.mapGuestError
import com.jarvislu.pebbleremotedesktop.data.normalizeGuestCode9
import com.jarvislu.pebbleremotedesktop.i18n.PebbleI18n
import com.jarvislu.pebbleremotedesktop.ui.theme.LocalPalette
import com.jarvislu.pebbleremotedesktop.ui.theme.MonoFont
import com.jarvislu.pebbleremotedesktop.ui.theme.PebbleDimens
import com.jarvislu.pebbleremotedesktop.ui.theme.PebbleIcon
import com.jarvislu.pebbleremotedesktop.ui.theme.PebbleIcons
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch

enum class GuestAssistTab {
    HOST,
    JOIN,
}

private val GUEST_TTL_PRESETS = listOf(
    900 to "15m",
    1800 to "30m",
    3600 to "60m",
)

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun GuestAssistSheet(
    client: RemoteClient,
    hostUrl: String,
    session: GuestSession?,
    initialTab: GuestAssistTab = GuestAssistTab.HOST,
    onDismiss: () -> Unit,
    onSessionChange: (GuestSession?) -> Unit,
    onJoined: (GuestSessionResponse) -> Unit = {},
) {
    val p = LocalPalette.current
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)

    var activeTab by remember(initialTab) { mutableStateOf(initialTab) }
    var selectedTtlSec by remember { mutableIntStateOf(1800) }
    var defaultPermission by remember { mutableStateOf(GuestPermissionMode.DEFAULT) }
    var approvalPermission by remember(session?.sessionId, session?.permissionMode) {
        mutableStateOf(session?.permissionMode ?: GuestPermissionMode.DEFAULT)
    }
    var joinCodeInput by remember { mutableStateOf("") }
    var busyAction by remember { mutableStateOf<String?>(null) }
    var errorInfo by remember { mutableStateOf<MappedGuestError?>(null) }
    var copiedKey by remember { mutableStateOf<String?>(null) }
    var remainingSec by remember { mutableIntStateOf(session?.remainingSec ?: 0) }

    LaunchedEffect(session?.expiresAt, session?.remainingSec) {
        if (session == null || !session.state.isLiveSession) {
            remainingSec = 0
            return@LaunchedEffect
        }
        while (isActive) {
            val computed = if (session.expiresAt.isNotBlank()) {
                computeGuestRemainingSeconds(session.expiresAt)
            } else {
                session.remainingSec
            }
            remainingSec = computed
            if (session.expiresAt.isBlank()) break
            delay(1000L)
        }
    }

    LaunchedEffect(copiedKey) {
        if (copiedKey != null) {
            delay(1600L)
            copiedKey = null
        }
    }

    fun copyToClipboard(label: String, text: String, key: String) {
        val cm = context.getSystemService(Context.CLIPBOARD_SERVICE) as? ClipboardManager
        cm?.setPrimaryClip(ClipData.newPlainText(label, text))
        copiedKey = key
    }

    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = sheetState,
        containerColor = p.card,
        contentColor = p.text,
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .navigationBarsPadding()
                .verticalScroll(rememberScrollState())
                .padding(horizontal = 20.dp)
                .padding(bottom = 24.dp),
            verticalArrangement = Arrangement.spacedBy(14.dp),
        ) {
            // Header
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.SpaceBetween,
            ) {
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(10.dp),
                ) {
                    PebbleMascot(
                        mood = when (session?.state) {
                            GuestSessionState.PENDING_APPROVAL -> PebbleMascotMood.Locked
                            GuestSessionState.ACTIVE -> PebbleMascotMood.Connected
                            else -> PebbleMascotMood.Idle
                        },
                        size = 32.dp,
                    )
                    Text(
                        text = PebbleI18n.t("guest_title", "Temporary Assistance"),
                        color = p.text,
                        fontSize = 19.sp,
                        fontWeight = FontWeight.Bold,
                    )
                }
                IconButton(onClick = onDismiss) {
                    Box(
                        modifier = Modifier
                            .size(36.dp)
                            .clip(CircleShape)
                            .background(p.s1),
                        contentAlignment = Alignment.Center,
                    ) {
                        PebbleIcon(
                            iconRes = PebbleIcons.Close,
                            contentDescription = PebbleI18n.t("action_close", "Close"),
                            tint = p.text2,
                            size = 18.dp,
                        )
                    }
                }
            }

            // Dual Tab Selector
            GuestSegmentedRow(
                options = listOf(
                    GuestAssistTab.HOST to PebbleI18n.t("guest_tab_host", "Share Code"),
                    GuestAssistTab.JOIN to PebbleI18n.t("guest_tab_join", "Join with Code"),
                ),
                selected = activeTab,
                onSelect = { next ->
                    activeTab = next
                    errorInfo = null
                },
            )

            if (activeTab == GuestAssistTab.HOST) {
                when {
                    session?.state == GuestSessionState.PENDING_APPROVAL -> {
                        HostApprovalSection(
                            session = session,
                            approvalPermission = approvalPermission,
                            onApprovalPermissionChange = { approvalPermission = it },
                            busyAction = busyAction,
                            errorInfo = errorInfo,
                            onReject = {
                                if (busyAction != null) return@HostApprovalSection
                                scope.launch {
                                    busyAction = "reject"
                                    errorInfo = null
                                    runCatching { client.rejectGuestSession(hostUrl) }
                                        .onSuccess { onSessionChange(null) }
                                        .onFailure { errorInfo = mapGuestError(it) }
                                    busyAction = null
                                }
                            },
                            onApprove = {
                                if (busyAction != null) return@HostApprovalSection
                                scope.launch {
                                    busyAction = "approve"
                                    errorInfo = null
                                    runCatching {
                                        client.approveGuestSession(
                                            baseUrl = hostUrl,
                                            allowInput = approvalPermission.allowInput,
                                        )
                                    }.onSuccess { resp ->
                                        onSessionChange(resp.toDomainSession())
                                    }.onFailure { errorInfo = mapGuestError(it) }
                                    busyAction = null
                                }
                            },
                        )
                    }

                    session != null && session.state.isLiveSession -> {
                        HostActiveCodeSection(
                            session = session,
                            remainingSec = remainingSec,
                            copiedKey = copiedKey,
                            busyAction = busyAction,
                            errorInfo = errorInfo,
                            onCopyCode = { copyToClipboard("assist_code", session.displayCode, "code") },
                            onCopyLink = { copyToClipboard("invite_url", session.inviteUrl, "link") },
                            onEndSession = {
                                if (busyAction != null) return@HostActiveCodeSection
                                scope.launch {
                                    busyAction = "end"
                                    errorInfo = null
                                    runCatching { client.deleteGuestSession(hostUrl) }
                                        .onSuccess { onSessionChange(null) }
                                        .onFailure { errorInfo = mapGuestError(it) }
                                    busyAction = null
                                }
                            },
                        )
                    }

                    else -> {
                        HostCreateSection(
                            selectedTtlSec = selectedTtlSec,
                            onSelectTtl = { selectedTtlSec = it },
                            selectedPermission = defaultPermission,
                            onSelectPermission = { defaultPermission = it },
                            busyAction = busyAction,
                            errorInfo = errorInfo,
                            onCancel = onDismiss,
                            onCreate = {
                                if (busyAction != null) return@HostCreateSection
                                scope.launch {
                                    busyAction = "create"
                                    errorInfo = null
                                    runCatching {
                                        client.createGuestSession(
                                            baseUrl = hostUrl,
                                            ttlSec = selectedTtlSec,
                                            allowInput = defaultPermission.allowInput,
                                            mode = "app",
                                        )
                                    }.onSuccess { resp ->
                                        onSessionChange(resp.toDomainSession())
                                    }.onFailure { errorInfo = mapGuestError(it) }
                                    busyAction = null
                                }
                            },
                        )
                    }
                }
            } else {
                GuestJoinSection(
                    codeInput = joinCodeInput,
                    onCodeInputChange = { raw ->
                        joinCodeInput = formatGuestCode9(raw)
                    },
                    busyAction = busyAction,
                    errorInfo = errorInfo,
                    onCancel = onDismiss,
                    onSubmit = {
                        if (busyAction != null) return@GuestJoinSection
                        val normalized = normalizeGuestCode9(joinCodeInput)
                        if (normalized.length != 9) {
                            errorInfo = MappedGuestError(
                                code = "GUEST_CODE_INVALID",
                                message = PebbleI18n.t("GUEST_CODE_INVALID", "Invalid assistance code"),
                            )
                            return@GuestJoinSection
                        }
                        scope.launch {
                            busyAction = "join"
                            errorInfo = null
                            runCatching {
                                client.joinGuestSession(hostUrl, normalized)
                            }.onSuccess { resp ->
                                onJoined(resp)
                                onDismiss()
                            }.onFailure { err ->
                                // Preserve user input on error so they can inspect and fix it.
                                errorInfo = mapGuestError(err)
                            }
                            busyAction = null
                        }
                    },
                )
            }
        }
    }
}

@Composable
private fun HostCreateSection(
    selectedTtlSec: Int,
    onSelectTtl: (Int) -> Unit,
    selectedPermission: GuestPermissionMode,
    onSelectPermission: (GuestPermissionMode) -> Unit,
    busyAction: String?,
    errorInfo: MappedGuestError?,
    onCancel: () -> Unit,
    onCreate: () -> Unit,
) {
    val p = LocalPalette.current

    Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
        Text(
            text = PebbleI18n.t("pairing_expires_in", "Expires in"),
            color = p.text2,
            fontSize = 12.sp,
            fontWeight = FontWeight.SemiBold,
        )
        GuestSegmentedRow(
            options = GUEST_TTL_PRESETS,
            selected = selectedTtlSec,
            onSelect = onSelectTtl,
        )

        Text(
            text = PebbleI18n.t("guest_permission_label", "Permission"),
            color = p.text2,
            fontSize = 12.sp,
            fontWeight = FontWeight.SemiBold,
        )
        GuestSegmentedRow(
            options = listOf(
                GuestPermissionMode.VIEW_ONLY to PebbleI18n.t("guest_perm_view_only", "View Only"),
                GuestPermissionMode.FULL_CONTROL to PebbleI18n.t("guest_perm_full_control", "Allow Control"),
            ),
            selected = selectedPermission,
            onSelect = onSelectPermission,
        )

        GuestHintText(PebbleI18n.t("guest_share_code_hint", "One-time code expires automatically after timeout or when the session ends."))
        GuestHintText(PebbleI18n.t("guest_clipboard_guest_to_host", "Clipboard: Guest to Host (text only)"))

        if (errorInfo != null) {
            GuestErrorBanner(errorInfo)
        }

        Row(
            modifier = Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            OutlinedButton(
                onClick = onCancel,
                shape = PebbleDimens.pillShape,
                modifier = Modifier.weight(1f),
            ) {
                Text(PebbleI18n.t("action_cancel", "Cancel"), color = p.text)
            }
            Button(
                onClick = onCreate,
                enabled = busyAction == null,
                shape = PebbleDimens.pillShape,
                colors = ButtonDefaults.buttonColors(containerColor = p.brand, contentColor = p.eye),
                modifier = Modifier.weight(1f),
            ) {
                if (busyAction == "create") {
                    CircularProgressIndicator(modifier = Modifier.size(16.dp), strokeWidth = 2.dp, color = p.eye)
                } else {
                    Text(
                        text = PebbleI18n.t("guest_create_code", "Create Code"),
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        fontWeight = FontWeight.SemiBold,
                    )
                }
            }
        }
    }
}

@Composable
private fun HostActiveCodeSection(
    session: GuestSession,
    remainingSec: Int,
    copiedKey: String?,
    busyAction: String?,
    errorInfo: MappedGuestError?,
    onCopyCode: () -> Unit,
    onCopyLink: () -> Unit,
    onEndSession: () -> Unit,
) {
    val p = LocalPalette.current

    Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .clip(PebbleDimens.cardShape)
                .background(p.s1)
                .border(0.75.dp, p.s2, PebbleDimens.cardShape)
                .padding(16.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
            horizontalAlignment = Alignment.CenterHorizontally,
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.SpaceBetween,
            ) {
                Text(
                    text = PebbleI18n.t("guest_share_code_title", "One-Time Assistance Code"),
                    color = p.text2,
                    fontSize = 12.sp,
                    fontWeight = FontWeight.SemiBold,
                )
                Box(
                    modifier = Modifier
                        .clip(PebbleDimens.pillShape)
                        .background(p.card)
                        .border(0.75.dp, p.s2, PebbleDimens.pillShape)
                        .padding(horizontal = 10.dp, vertical = 3.dp),
                ) {
                    Text(
                        text = formatGuestCountdownMMSS(remainingSec),
                        color = p.brand,
                        fontFamily = MonoFont,
                        fontSize = 12.sp,
                        fontWeight = FontWeight.SemiBold,
                    )
                }
            }

            Text(
                text = session.displayCode.ifBlank { "--- --- ---" },
                color = p.text,
                fontFamily = MonoFont,
                fontSize = 28.sp,
                fontWeight = FontWeight.Bold,
                letterSpacing = 2.sp,
                textAlign = TextAlign.Center,
            )
        }

        if (session.inviteUrl.isNotBlank()) {
            Box(
                modifier = Modifier
                    .fillMaxWidth()
                    .clip(PebbleDimens.rowShape)
                    .background(p.formCard)
                    .border(0.75.dp, p.s2, PebbleDimens.rowShape)
                    .padding(horizontal = 12.dp, vertical = 10.dp),
            ) {
                Text(
                    text = session.inviteUrl,
                    color = p.text2,
                    fontFamily = MonoFont,
                    fontSize = 11.sp,
                    maxLines = 2,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        }

        Row(
            modifier = Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            Button(
                onClick = onCopyCode,
                shape = PebbleDimens.pillShape,
                colors = ButtonDefaults.buttonColors(containerColor = p.brand, contentColor = p.eye),
                modifier = Modifier.weight(1f),
            ) {
                PebbleIcon(
                    iconRes = if (copiedKey == "code") PebbleIcons.Check else PebbleIcons.ContentCopy,
                    contentDescription = null,
                    tint = p.eye,
                    size = 15.dp,
                )
                Spacer(Modifier.width(6.dp))
                Text(
                    text = if (copiedKey == "code") {
                        PebbleI18n.t("action_copied", "Copied")
                    } else {
                        PebbleI18n.t("action_copy", "Copy")
                    },
                    fontSize = 13.sp,
                    fontWeight = FontWeight.SemiBold,
                )
            }
            if (session.inviteUrl.isNotBlank()) {
                OutlinedButton(
                    onClick = onCopyLink,
                    shape = PebbleDimens.pillShape,
                    modifier = Modifier.weight(1f),
                ) {
                    PebbleIcon(
                        iconRes = if (copiedKey == "link") PebbleIcons.Check else PebbleIcons.ContentCopy,
                        contentDescription = null,
                        tint = p.text,
                        size = 15.dp,
                    )
                    Spacer(Modifier.width(6.dp))
                    Text(
                        text = if (copiedKey == "link") {
                            PebbleI18n.t("action_copied", "Copied")
                        } else {
                            PebbleI18n.t("guest_copy_link", "Copy Link")
                        },
                        color = p.text,
                        fontSize = 13.sp,
                    )
                }
            }
        }

        GuestHintText(PebbleI18n.t("guest_share_code_hint", "One-time code expires automatically after timeout or when the session ends."))
        GuestHintText(PebbleI18n.t("guest_clipboard_guest_to_host", "Clipboard: Guest to Host (text only)"))

        if (errorInfo != null) {
            GuestErrorBanner(errorInfo)
        }

        OutlinedButton(
            onClick = onEndSession,
            enabled = busyAction == null,
            shape = PebbleDimens.pillShape,
            modifier = Modifier.fillMaxWidth(),
        ) {
            Text(
                text = PebbleI18n.t("guest_end_session", "End Session"),
                color = p.danger,
                fontWeight = FontWeight.SemiBold,
            )
        }
    }
}

@Composable
private fun HostApprovalSection(
    session: GuestSession,
    approvalPermission: GuestPermissionMode,
    onApprovalPermissionChange: (GuestPermissionMode) -> Unit,
    busyAction: String?,
    errorInfo: MappedGuestError?,
    onReject: () -> Unit,
    onApprove: () -> Unit,
) {
    val p = LocalPalette.current

    Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
        Text(
            text = PebbleI18n.t("android_pair_sas_hint", "Confirm the code matches before approving"),
            color = p.text2,
            fontSize = 13.sp,
            lineHeight = 18.sp,
        )

        Column(
            modifier = Modifier
                .fillMaxWidth()
                .clip(PebbleDimens.cardShape)
                .background(p.s1)
                .border(0.75.dp, p.s2, PebbleDimens.cardShape)
                .padding(16.dp),
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            Text(
                text = PebbleI18n.t("android_pair_sas_title", "Security Code"),
                color = p.mute,
                fontSize = 11.sp,
                fontWeight = FontWeight.SemiBold,
            )
            Text(
                text = session.displaySas,
                color = p.text,
                fontFamily = MonoFont,
                fontSize = 30.sp,
                fontWeight = FontWeight.Bold,
                letterSpacing = 3.sp,
            )
        }

        GuestSegmentedRow(
            options = listOf(
                GuestPermissionMode.VIEW_ONLY to PebbleI18n.t("guest_perm_view_only", "View Only"),
                GuestPermissionMode.FULL_CONTROL to PebbleI18n.t("guest_perm_full_control", "Allow Control"),
            ),
            selected = approvalPermission,
            onSelect = onApprovalPermissionChange,
        )

        GuestHintText(PebbleI18n.t("guest_clipboard_guest_to_host", "Clipboard: Guest to Host (text only)"))

        if (errorInfo != null) {
            GuestErrorBanner(errorInfo)
        }

        Row(
            modifier = Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            OutlinedButton(
                onClick = onReject,
                enabled = busyAction == null,
                shape = PebbleDimens.pillShape,
                modifier = Modifier.weight(1f),
            ) {
                Text(
                    text = PebbleI18n.t("action_cancel", "Cancel"),
                    color = p.danger,
                    fontWeight = FontWeight.SemiBold,
                )
            }
            Button(
                onClick = onApprove,
                enabled = busyAction == null,
                shape = PebbleDimens.pillShape,
                colors = ButtonDefaults.buttonColors(containerColor = p.brand, contentColor = p.eye),
                modifier = Modifier.weight(1f),
            ) {
                if (busyAction == "approve") {
                    CircularProgressIndicator(modifier = Modifier.size(16.dp), strokeWidth = 2.dp, color = p.eye)
                } else {
                    Text(
                        text = PebbleI18n.t("action_confirm", "Confirm"),
                        fontWeight = FontWeight.SemiBold,
                    )
                }
            }
        }
    }
}

@Composable
private fun GuestJoinSection(
    codeInput: String,
    onCodeInputChange: (String) -> Unit,
    busyAction: String?,
    errorInfo: MappedGuestError?,
    onCancel: () -> Unit,
    onSubmit: () -> Unit,
) {
    val p = LocalPalette.current

    Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
        OutlinedTextField(
            value = codeInput,
            onValueChange = onCodeInputChange,
            label = { Text(PebbleI18n.t("guest_share_code_title", "One-Time Assistance Code")) },
            placeholder = { Text("XXX XXX XXX", fontFamily = MonoFont) },
            singleLine = true,
            isError = errorInfo != null,
            textStyle = TextStyle(
                fontFamily = MonoFont,
                fontSize = 18.sp,
                fontWeight = FontWeight.SemiBold,
                letterSpacing = 1.5.sp,
            ),
            shape = PebbleDimens.rowShape,
            modifier = Modifier.fillMaxWidth(),
        )

        GuestHintText(PebbleI18n.t("guest_clipboard_guest_to_host", "Clipboard: Guest to Host (text only)"))

        if (errorInfo != null) {
            GuestErrorBanner(errorInfo)
        }

        Row(
            modifier = Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            OutlinedButton(
                onClick = onCancel,
                shape = PebbleDimens.pillShape,
                modifier = Modifier.weight(1f),
            ) {
                Text(PebbleI18n.t("action_cancel", "Cancel"), color = p.text)
            }
            Button(
                onClick = onSubmit,
                enabled = busyAction == null,
                shape = PebbleDimens.pillShape,
                colors = ButtonDefaults.buttonColors(containerColor = p.brand, contentColor = p.eye),
                modifier = Modifier.weight(1f),
            ) {
                if (busyAction == "join") {
                    CircularProgressIndicator(modifier = Modifier.size(16.dp), strokeWidth = 2.dp, color = p.eye)
                } else {
                    Text(
                        text = PebbleI18n.t("action_connect", "Connect"),
                        fontWeight = FontWeight.SemiBold,
                    )
                }
            }
        }
    }
}

@Composable
private fun <T> GuestSegmentedRow(
    options: List<Pair<T, String>>,
    selected: T,
    onSelect: (T) -> Unit,
) {
    val p = LocalPalette.current
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .clip(PebbleDimens.pillShape)
            .background(p.s1)
            .border(0.75.dp, p.s2, PebbleDimens.pillShape)
            .padding(3.dp),
        horizontalArrangement = Arrangement.spacedBy(3.dp),
    ) {
        options.forEach { (value, label) ->
            val isSelected = value == selected
            Box(
                modifier = Modifier
                    .weight(1f)
                    .clip(PebbleDimens.pillShape)
                    .background(if (isSelected) p.card else p.s1)
                    .clickable { onSelect(value) }
                    .padding(horizontal = 8.dp, vertical = 9.dp),
                contentAlignment = Alignment.Center,
            ) {
                Text(
                    text = label,
                    color = if (isSelected) p.text else p.mute,
                    fontSize = 12.sp,
                    fontWeight = if (isSelected) FontWeight.SemiBold else FontWeight.Medium,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        }
    }
}

@Composable
private fun GuestHintText(text: String) {
    val p = LocalPalette.current
    Text(
        text = text,
        color = p.mute,
        fontSize = 12.sp,
        lineHeight = 16.sp,
    )
}

@Composable
private fun GuestErrorBanner(errorInfo: MappedGuestError) {
    val p = LocalPalette.current
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(12.dp))
            .background(p.pink)
            .border(0.75.dp, p.danger.copy(alpha = 0.4f), RoundedCornerShape(12.dp))
            .padding(horizontal = 12.dp, vertical = 10.dp),
        verticalAlignment = Alignment.Top,
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        PebbleIcon(
            iconRes = PebbleIcons.Warning,
            contentDescription = null,
            tint = p.pinkInk,
            size = 16.dp,
        )
        Column(
            modifier = Modifier.weight(1f),
            verticalArrangement = Arrangement.spacedBy(2.dp),
        ) {
            if (!errorInfo.code.isNullOrBlank()) {
                Text(
                    text = errorInfo.code,
                    color = p.pinkInk,
                    fontFamily = MonoFont,
                    fontSize = 11.sp,
                    fontWeight = FontWeight.Bold,
                )
            }
            Text(
                text = errorInfo.message,
                color = p.pinkInk,
                fontSize = 12.sp,
                lineHeight = 16.sp,
            )
        }
    }
}
