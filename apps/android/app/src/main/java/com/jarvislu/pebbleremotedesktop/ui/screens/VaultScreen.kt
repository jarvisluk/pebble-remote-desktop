package com.jarvislu.pebbleremotedesktop.ui.screens

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.FloatingActionButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.jarvislu.pebbleremotedesktop.data.AuditEvent
import com.jarvislu.pebbleremotedesktop.data.CreateVaultItemRequest
import com.jarvislu.pebbleremotedesktop.data.FillModeOption
import com.jarvislu.pebbleremotedesktop.data.RemoteAppState
import com.jarvislu.pebbleremotedesktop.data.TotpLiveState
import com.jarvislu.pebbleremotedesktop.data.VaultItem
import com.jarvislu.pebbleremotedesktop.ui.theme.LocalPalette
import com.jarvislu.pebbleremotedesktop.ui.theme.MonoFont
import com.jarvislu.pebbleremotedesktop.ui.theme.PebbleDimens
import com.jarvislu.pebbleremotedesktop.ui.theme.PebbleIcon
import com.jarvislu.pebbleremotedesktop.ui.theme.PebbleIcons

private enum class VaultSubTab(val label: String) {
    Credentials("Credentials"),
    Audit("Audit Log"),
}

private enum class VaultCategoryFilter(val label: String, val kindKey: String?) {
    All("All", null),
    Website("Website", "website_login"),
    Ssh("SSH", "ssh_key"),
    System("System", "system_key"),
}

@Composable
fun VaultScreen(state: RemoteAppState) {
    val p = LocalPalette.current
    var subTab by remember { mutableStateOf(VaultSubTab.Credentials) }
    var searchQuery by remember { mutableStateOf("") }
    var category by remember { mutableStateOf(VaultCategoryFilter.All) }
    var showAddDialog by remember { mutableStateOf(false) }
    var pendingDelete by remember { mutableStateOf<VaultItem?>(null) }

    Box(
        modifier = Modifier
            .fillMaxSize()
            .background(p.page)
            .statusBarsPadding(),
    ) {
        Column(
            modifier = Modifier
                .fillMaxSize()
                .padding(horizontal = 16.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            Spacer(Modifier.height(4.dp))

            // Title + Refresh
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Column {
                    Text(
                        text = "Pebble Vault",
                        color = p.text,
                        fontSize = 22.sp,
                        fontWeight = FontWeight.Bold,
                    )
                    Text(
                        text = "Redacted metadata · Zero-clipboard autofill",
                        color = p.mute,
                        fontSize = 12.sp,
                    )
                }
                Box(
                    modifier = Modifier
                        .clip(PebbleDimens.pillShape)
                        .background(p.s1)
                        .clickable {
                            state.loadVaultItems()
                            state.loadAuditEvents()
                        }
                        .padding(10.dp),
                ) {
                    PebbleIcon(PebbleIcons.Refresh, contentDescription = "Refresh", tint = p.text2, size = 18.dp)
                }
            }

            // Segmented Tab Switch (Credentials / Audit Log)
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .clip(PebbleDimens.pillShape)
                    .background(p.card)
                    .border(0.75.dp, p.s2, PebbleDimens.pillShape)
                    .padding(4.dp),
                horizontalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                VaultSubTab.entries.forEach { tab ->
                    val active = tab == subTab
                    Box(
                        modifier = Modifier
                            .weight(1f)
                            .clip(PebbleDimens.pillShape)
                            .background(if (active) p.s2 else p.card)
                            .clickable {
                                subTab = tab
                                if (tab == VaultSubTab.Audit) state.loadAuditEvents()
                            }
                            .padding(vertical = 8.dp),
                        contentAlignment = Alignment.Center,
                    ) {
                        Text(
                            text = if (tab == VaultSubTab.Credentials) {
                                "${tab.label} (${state.vaultItems.size})"
                            } else {
                                "${tab.label} (${state.auditEvents.size})"
                            },
                            color = if (active) p.text else p.mute,
                            fontSize = 13.sp,
                            fontWeight = FontWeight.SemiBold,
                        )
                    }
                }
            }

            if (subTab == VaultSubTab.Credentials) {
                // Search Bar
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .clip(PebbleDimens.rowShape)
                        .background(p.card)
                        .border(0.75.dp, p.s2, PebbleDimens.rowShape)
                        .padding(horizontal = 12.dp, vertical = 10.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    PebbleIcon(PebbleIcons.Search, contentDescription = null, tint = p.mute, size = 18.dp)
                    Box(modifier = Modifier.weight(1f)) {
                        if (searchQuery.isEmpty()) {
                            Text("Search title, username, host…", color = p.mute, fontSize = 14.sp)
                        }
                        BasicTextField(
                            value = searchQuery,
                            onValueChange = { searchQuery = it },
                            singleLine = true,
                            textStyle = TextStyle(color = p.text, fontSize = 14.sp),
                            cursorBrush = SolidColor(p.brand),
                            modifier = Modifier.fillMaxWidth(),
                        )
                    }
                    if (searchQuery.isNotEmpty()) {
                        PebbleIcon(
                            iconRes = PebbleIcons.Close,
                            contentDescription = "Clear",
                            tint = p.mute,
                            size = 16.dp,
                            modifier = Modifier.clickable { searchQuery = "" },
                        )
                    }
                }

                // Category Filter Chips
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .horizontalScroll(rememberScrollState()),
                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    VaultCategoryFilter.entries.forEach { f ->
                        val selected = f == category
                        Box(
                            modifier = Modifier
                                .clip(PebbleDimens.pillShape)
                                .background(if (selected) p.brand else p.s1)
                                .clickable { category = f }
                                .padding(horizontal = 12.dp, vertical = 6.dp),
                        ) {
                            Text(
                                text = f.label,
                                color = if (selected) p.eye else p.text2,
                                fontSize = 12.sp,
                                fontWeight = FontWeight.SemiBold,
                            )
                        }
                    }
                }

                val filtered = remember(state.vaultItems, searchQuery, category) {
                    val q = searchQuery.trim().lowercase()
                    state.vaultItems.filter { item ->
                        val catOk = category.kindKey == null || item.kind == category.kindKey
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

                if (filtered.isEmpty()) {
                    Box(
                        modifier = Modifier
                            .fillMaxWidth()
                            .clip(PebbleDimens.cardShape)
                            .background(p.card)
                            .padding(24.dp),
                        contentAlignment = Alignment.Center,
                    ) {
                        Text(
                            text = when {
                                state.isLoadingVault -> "Syncing Pebble Vault…"
                                state.vaultError != null -> state.vaultError!!
                                searchQuery.isNotBlank() -> "No vault items match \"$searchQuery\"."
                                else -> "Your credential vault is empty. Tap + to add one."
                            },
                            color = p.mute,
                            fontSize = 13.sp,
                        )
                    }
                } else {
                    LazyColumn(
                        verticalArrangement = Arrangement.spacedBy(10.dp),
                        contentPadding = PaddingValues(bottom = 88.dp),
                    ) {
                        items(filtered, key = { it.id }) { item ->
                            VaultItemCard(
                                item = item,
                                totp = state.totpMap[item.id],
                                onRefreshTotp = { state.refreshTotp(item.id) },
                                onDeleteClick = { pendingDelete = item },
                            )
                        }
                    }
                }
            } else {
                // Audit Log Tab
                val sortedAudit = remember(state.auditEvents) {
                    state.auditEvents.sortedByDescending { it.resolvedTimestamp }
                }
                if (sortedAudit.isEmpty()) {
                    Box(
                        modifier = Modifier
                            .fillMaxWidth()
                            .clip(PebbleDimens.cardShape)
                            .background(p.card)
                            .padding(24.dp),
                        contentAlignment = Alignment.Center,
                    ) {
                        Text("No autofill audit events recorded yet.", color = p.mute, fontSize = 13.sp)
                    }
                } else {
                    LazyColumn(
                        verticalArrangement = Arrangement.spacedBy(10.dp),
                        contentPadding = PaddingValues(bottom = 24.dp),
                    ) {
                        items(sortedAudit) { ev ->
                            AuditEventCard(event = ev)
                        }
                    }
                }
            }
        }

        if (subTab == VaultSubTab.Credentials) {
            FloatingActionButton(
                onClick = { showAddDialog = true },
                containerColor = p.brand,
                contentColor = p.eye,
                shape = RoundedCornerShape(18.dp),
                modifier = Modifier
                    .align(Alignment.BottomEnd)
                    .padding(18.dp),
            ) {
                PebbleIcon(PebbleIcons.Add, contentDescription = "Add Credential", tint = p.eye, size = 24.dp)
            }
        }
    }

    if (showAddDialog) {
        AddCredentialDialog(
            defaultNodeId = state.hostInfo?.nodeId.orEmpty(),
            onDismiss = { showAddDialog = false },
            onSave = { req ->
                state.createVaultItem(req) { showAddDialog = false }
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
            text = { Text("Remove \"$displayTitle\" from Pebble Vault? This action cannot be undone.") },
            confirmButton = {
                Button(
                    onClick = {
                        state.deleteVaultItem(target)
                        pendingDelete = null
                    },
                    colors = ButtonDefaults.buttonColors(containerColor = p.danger, contentColor = p.text),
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
private fun VaultItemCard(
    item: VaultItem,
    totp: TotpLiveState?,
    onRefreshTotp: () -> Unit,
    onDeleteClick: () -> Unit,
) {
    val p = LocalPalette.current
    var menuExpanded by remember { mutableStateOf(false) }
    val kindLabel = when (item.kind) {
        "website_login" -> "Website"
        "ssh_key" -> "SSH"
        "system_key" -> when (item.resolvedSubtype) {
            "os_password" -> "OS Password"
            "api_env" -> "API Env"
            else -> "System Key"
        }
        else -> item.kind.ifBlank { "Secret" }
    }

    Column(
        modifier = Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(18.dp))
            .background(p.card)
            .border(0.75.dp, p.s2, RoundedCornerShape(18.dp))
            .padding(14.dp),
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.SpaceBetween,
            verticalAlignment = Alignment.Top,
        ) {
            Column(modifier = Modifier.weight(1f)) {
                Text(
                    text = item.title.ifBlank { "Untitled" },
                    color = p.text,
                    fontSize = 15.sp,
                    fontWeight = FontWeight.SemiBold,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
                Text(
                    text = item.username.ifBlank { item.subtitle.ifBlank { "—" } },
                    color = p.text2,
                    fontSize = 12.sp,
                    fontFamily = MonoFont,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                Box(
                    modifier = Modifier
                        .clip(PebbleDimens.pillShape)
                        .background(p.s1)
                        .padding(horizontal = 9.dp, vertical = 4.dp),
                ) {
                    Text(kindLabel, color = p.brand, fontSize = 11.sp, fontWeight = FontWeight.SemiBold)
                }
                Box {
                    Box(
                        modifier = Modifier
                            .clip(CircleShape)
                            .clickable { menuExpanded = true }
                            .padding(6.dp),
                        contentAlignment = Alignment.Center,
                    ) {
                        PebbleIcon(
                            iconRes = PebbleIcons.MoreVert,
                            contentDescription = "More actions",
                            tint = p.mute,
                            size = 18.dp,
                        )
                    }
                    DropdownMenu(
                        expanded = menuExpanded,
                        onDismissRequest = { menuExpanded = false },
                        containerColor = p.s1,
                    ) {
                        DropdownMenuItem(
                            text = {
                                Text(
                                    text = "Delete",
                                    color = p.danger,
                                    fontSize = 13.sp,
                                    fontWeight = FontWeight.Medium,
                                )
                            },
                            leadingIcon = {
                                PebbleIcon(
                                    iconRes = PebbleIcons.DeleteOutline,
                                    contentDescription = null,
                                    tint = p.danger,
                                    size = 16.dp,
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
        }

        val hostSummary = item.hosts.takeIf { it.isNotEmpty() }?.joinToString(", ")
            ?: item.url.ifBlank {
                item.subtitle.takeIf { it.isNotBlank() && it != item.username } ?: ""
            }
        if (hostSummary.isNotBlank()) {
            Text(
                text = hostSummary,
                color = p.mute,
                fontSize = 12.sp,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
        }

        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.SpaceBetween,
        ) {
            if (item.hasTotp) {
                val formattedCode = totp?.code?.let { raw ->
                    if (raw.length == 6) "${raw.take(3)} ${raw.drop(3)}" else raw
                } ?: "••• •••"
                val rem = totp?.remainingSec ?: 30
                val expiring = rem <= 5
                Row(
                    modifier = Modifier
                        .clip(PebbleDimens.pillShape)
                        .background(if (expiring) p.amberBg else p.sage)
                        .clickable(onClick = onRefreshTotp)
                        .padding(horizontal = 10.dp, vertical = 5.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    Text(
                        text = formattedCode,
                        color = if (expiring) p.busyInk else p.sageInk,
                        fontSize = 13.sp,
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
            } else {
                Text(
                    text = if (item.targetNodeId.isNotBlank()) "Ready on ${item.targetNodeId.removePrefix("host:")}" else "Ready for HID fill",
                    color = p.mute,
                    fontSize = 11.sp,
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

    Column(
        modifier = Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(16.dp))
            .background(p.card)
            .border(0.75.dp, p.s2, RoundedCornerShape(16.dp))
            .padding(12.dp),
        verticalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.SpaceBetween,
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Text(
                text = if (event.mode.isNotBlank()) FillModeOption.fromWire(event.mode).label else event.action.ifBlank { "Autofill Event" },
                color = p.text,
                fontSize = 14.sp,
                fontWeight = FontWeight.SemiBold,
            )
            Box(
                modifier = Modifier
                    .clip(PebbleDimens.pillShape)
                    .background(badgeBg)
                    .padding(horizontal = 8.dp, vertical = 3.dp),
            ) {
                Text(
                    text = event.outcome.ifBlank { event.action.ifBlank { "recorded" } },
                    color = badgeInk,
                    fontSize = 11.sp,
                    fontWeight = FontWeight.SemiBold,
                )
            }
        }

        Row(
            horizontalArrangement = Arrangement.spacedBy(6.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            val clipClean = !event.clipboardTouched
            Box(
                modifier = Modifier
                    .clip(PebbleDimens.pillShape)
                    .background(if (clipClean) p.sage else p.pink)
                    .padding(horizontal = 8.dp, vertical = 3.dp),
            ) {
                Text(
                    text = if (clipClean) "Clipboard: Untouched" else "Clipboard: Touched",
                    color = if (clipClean) p.sageInk else p.pinkInk,
                    fontSize = 10.sp,
                    fontWeight = FontWeight.SemiBold,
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
            Text(detail, color = p.text2, fontSize = 12.sp)
        }
    }
}

@Composable
private fun AddCredentialDialog(
    defaultNodeId: String,
    onDismiss: () -> Unit,
    onSave: (CreateVaultItemRequest) -> Unit,
) {
    val p = LocalPalette.current
    var kind by remember { mutableStateOf("website_login") }
    var title by remember { mutableStateOf("") }
    var username by remember { mutableStateOf("") }
    var password by remember { mutableStateOf("") }
    var url by remember { mutableStateOf("") }
    var hosts by remember { mutableStateOf("") }
    var totpSecret by remember { mutableStateOf("") }

    AlertDialog(
        onDismissRequest = onDismiss,
        containerColor = p.card,
        titleContentColor = p.text,
        title = { Text("Add Vault Credential", fontWeight = FontWeight.Bold) },
        text = {
            Column(
                modifier = Modifier.verticalScroll(rememberScrollState()),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                    listOf("website_login" to "Website", "system_key" to "System", "ssh_key" to "SSH").forEach { (k, lbl) ->
                        val active = kind == k
                        Box(
                            modifier = Modifier
                                .clip(PebbleDimens.pillShape)
                                .background(if (active) p.brand else p.s1)
                                .clickable { kind = k }
                                .padding(horizontal = 10.dp, vertical = 6.dp),
                        ) {
                            Text(lbl, color = if (active) p.eye else p.text2, fontSize = 12.sp, fontWeight = FontWeight.SemiBold)
                        }
                    }
                }
                OutlinedTextField(value = title, onValueChange = { title = it }, label = { Text("Title *") }, singleLine = true)
                OutlinedTextField(value = username, onValueChange = { username = it }, label = { Text("Username") }, singleLine = true)
                OutlinedTextField(
                    value = password,
                    onValueChange = { password = it },
                    label = { Text("Password / Secret") },
                    singleLine = true,
                    visualTransformation = PasswordVisualTransformation(),
                )
                OutlinedTextField(value = url, onValueChange = { url = it }, label = { Text("URL") }, singleLine = true)
                OutlinedTextField(value = hosts, onValueChange = { hosts = it }, label = { Text("Hosts (comma separated)") }, singleLine = true)
                OutlinedTextField(value = totpSecret, onValueChange = { totpSecret = it }, label = { Text("TOTP Secret (optional)") }, singleLine = true)
            }
        },
        confirmButton = {
            Button(
                onClick = {
                    val hostList = hosts.split(",").map { it.trim() }.filter { it.isNotEmpty() }
                    onSave(
                        CreateVaultItemRequest(
                            kind = kind,
                            subtype = if (kind == "system_key") "os_password" else "",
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
                Text("Save", fontWeight = FontWeight.SemiBold)
            }
        },
        dismissButton = {
            TextButton(onClick = onDismiss) {
                Text("Cancel", color = p.text2)
            }
        },
    )
}
