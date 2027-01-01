package com.jarvislu.pebbleremotedesktop.ui.screens

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Switch
import androidx.compose.material3.SwitchDefaults
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.platform.LocalContext
import com.jarvislu.pebbleremotedesktop.data.AutofillChallenge
import com.jarvislu.pebbleremotedesktop.data.BiometricAuthHelper
import com.jarvislu.pebbleremotedesktop.data.FillCandidate
import com.jarvislu.pebbleremotedesktop.data.FillModeOption
import com.jarvislu.pebbleremotedesktop.data.RemoteAppState
import com.jarvislu.pebbleremotedesktop.data.SecureScreenEffect
import com.jarvislu.pebbleremotedesktop.i18n.PebbleI18n
import com.jarvislu.pebbleremotedesktop.ui.components.PebbleMascot
import com.jarvislu.pebbleremotedesktop.ui.components.PebbleMascotMood
import com.jarvislu.pebbleremotedesktop.ui.theme.LocalPalette
import com.jarvislu.pebbleremotedesktop.ui.theme.MonoFont
import com.jarvislu.pebbleremotedesktop.ui.theme.PebbleDimens
import com.jarvislu.pebbleremotedesktop.ui.theme.PebbleIcon
import com.jarvislu.pebbleremotedesktop.ui.theme.PebbleIcons
import java.util.Locale

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun AutofillBottomSheet(
    state: RemoteAppState,
    onDismiss: () -> Unit,
) {
    val p = LocalPalette.current
    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)

    SecureScreenEffect(enabled = state.screenSecurityEnabled && state.activeChallenge != null)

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
                .padding(horizontal = 16.dp)
                .padding(bottom = 28.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            // Header
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                PebbleMascot(mood = PebbleMascotMood.Autofill, size = 36.dp, interactive = false)
                Column(modifier = Modifier.weight(1f)) {
                    Text(
                        text = PebbleI18n.t("autofill_title", "Smart Autofill"),
                        color = p.text,
                        fontSize = 18.sp,
                        fontWeight = FontWeight.Bold,
                    )
                    Text(
                        text = PebbleI18n.t("autofill_subtitle", "Zero-Clipboard HID Direct Injection"),
                        color = p.mute,
                        fontSize = 12.sp,
                    )
                }
                Box(
                    modifier = Modifier
                        .heightIn(min = 48.dp)
                        .clip(PebbleDimens.pillShape)
                        .clickable { state.probeAndMatchAutofill() },
                    contentAlignment = Alignment.Center,
                ) {
                    Box(
                        modifier = Modifier
                            .clip(PebbleDimens.pillShape)
                            .background(p.s1)
                            .padding(horizontal = 10.dp, vertical = 6.dp),
                    ) {
                        Row(
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(4.dp),
                        ) {
                            PebbleIcon(PebbleIcons.Refresh, contentDescription = PebbleI18n.t("autofill_probe", "Probe"), tint = p.text2, size = 15.dp)
                            Text(PebbleI18n.t("autofill_probe", "Probe"), color = p.text2, fontSize = 12.sp, fontWeight = FontWeight.Medium)
                        }
                    }
                }
            }

            // If we have an active challenge, show the Explicit Human Confirmation Step
            val challenge = state.activeChallenge
            val candidate = state.activeCandidate
            if (challenge != null && candidate != null) {
                ChallengeConfirmationStep(
                    state = state,
                    candidate = candidate,
                    challenge = challenge,
                )
            } else {
                // Live FocusContext Probe Card
                FocusContextCard(state = state)

                // Fill Mode Chips + Auto-Submit Toggle
                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    Text(PebbleI18n.t("autofill_fill_mode", "Fill Mode"), color = p.text2, fontSize = 12.sp, fontWeight = FontWeight.SemiBold)
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .horizontalScroll(rememberScrollState()),
                        horizontalArrangement = Arrangement.spacedBy(6.dp),
                    ) {
                        FillModeOption.entries.forEach { mode ->
                            val selected = mode == state.selectedFillMode
                            Box(
                                modifier = Modifier
                                    .heightIn(min = 48.dp)
                                    .clip(PebbleDimens.pillShape)
                                    .clickable { state.selectedFillMode = mode },
                                contentAlignment = Alignment.Center,
                            ) {
                                Box(
                                    modifier = Modifier
                                        .clip(PebbleDimens.pillShape)
                                        .background(if (selected) p.lilac else p.s1)
                                        .border(
                                            width = 0.75.dp,
                                            color = if (selected) p.lilacInk else p.s2,
                                            shape = PebbleDimens.pillShape,
                                        )
                                        .padding(horizontal = 12.dp, vertical = 7.dp),
                                ) {
                                    Text(
                                        text = mode.shortLabel,
                                        color = if (selected) p.lilacInk else p.text2,
                                        fontSize = 12.sp,
                                        fontWeight = FontWeight.SemiBold,
                                    )
                                }
                            }
                        }
                    }

                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .clip(PebbleDimens.rowShape)
                            .background(p.s1)
                            .padding(horizontal = 12.dp, vertical = 6.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.SpaceBetween,
                    ) {
                        Text(PebbleI18n.t("autofill_press_enter_after", "Press Enter after injection"), color = p.text2, fontSize = 13.sp)
                        Switch(
                            checked = state.submitAfterFill,
                            onCheckedChange = { state.submitAfterFill = it },
                            colors = SwitchDefaults.colors(
                                checkedThumbColor = p.eye,
                                checkedTrackColor = p.brand,
                            ),
                        )
                    }
                }

                // Multi-Account Disambiguation Banner
                if (state.isAmbiguous) {
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .clip(PebbleDimens.rowShape)
                            .background(p.amberBg)
                            .border(0.75.dp, p.busy.copy(alpha = 0.6f), PebbleDimens.rowShape)
                            .padding(10.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        PebbleIcon(PebbleIcons.Warning, contentDescription = null, tint = p.busy, size = 18.dp)
                        Text(
                            text = PebbleI18n.t("autofill_multi_account_short", "Multiple accounts matched this context. Select the exact credential below."),
                            color = p.busyInk,
                            fontSize = 12.sp,
                        )
                    }
                }

                state.autofillError?.let { err ->
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .clip(PebbleDimens.rowShape)
                            .background(p.pink)
                            .padding(10.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        PebbleIcon(PebbleIcons.Warning, contentDescription = null, tint = p.pinkInk, size = 18.dp)
                        Text(err, color = p.pinkInk, fontSize = 12.sp)
                    }
                }

                // Ranked Candidates
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.SpaceBetween,
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Text(
                        text = PebbleI18n.t("autofill_matched_credentials", "Matched Credentials"),
                        color = p.text2,
                        fontSize = 12.sp,
                        fontWeight = FontWeight.SemiBold,
                    )
                    Text(
                        text = "${state.candidates.size} ${PebbleI18n.t("autofill_found_count", "found")}",
                        color = p.mute,
                        fontSize = 12.sp,
                        fontFamily = MonoFont,
                    )
                }

                if (state.isProbingAutofill) {
                    Box(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(vertical = 20.dp),
                        contentAlignment = Alignment.Center,
                    ) {
                        CircularProgressIndicator(color = p.brand, strokeWidth = 2.5.dp, modifier = Modifier.size(26.dp))
                    }
                } else if (state.candidates.isEmpty()) {
                    Box(
                        modifier = Modifier
                            .fillMaxWidth()
                            .clip(PebbleDimens.rowShape)
                            .background(p.s1)
                            .padding(16.dp),
                    ) {
                        Text(
                            text = PebbleI18n.t("autofill_no_matches_android", "No matching credentials found for the active remote focus. Add one in the Vault tab."),
                            color = p.mute,
                            fontSize = 13.sp,
                        )
                    }
                } else {
                    state.candidates.forEach { cand ->
                        CandidateCard(
                            candidate = cand,
                            onFillClick = { state.requestChallenge(cand) },
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun FocusContextCard(state: RemoteAppState) {
    val p = LocalPalette.current
    val fc = state.focusContext
    val badgeBg = if (state.isSecureField) p.sage else p.amberBg
    val badgeInk = if (state.isSecureField) p.sageInk else p.busyInk
    val badgeText = when {
        fc == null -> PebbleI18n.t("autofill_not_probed", "Not Probed")
        state.isSecureField -> PebbleI18n.t("autofill_secure_field", "Secure Field")
        else -> PebbleI18n.t("autofill_non_secure_field", "Non-Secure Field")
    }

    Column(
        modifier = Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(18.dp))
            .background(p.formCard)
            .border(0.75.dp, p.s2, RoundedCornerShape(18.dp))
            .padding(12.dp),
        verticalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.SpaceBetween,
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Text(
                text = PebbleI18n.t("autofill_active_remote_focus", "Active Remote Focus"),
                color = p.text2,
                fontSize = 12.sp,
                fontWeight = FontWeight.SemiBold,
            )
            Box(
                modifier = Modifier
                    .clip(PebbleDimens.pillShape)
                    .background(if (fc == null) p.s2 else badgeBg)
                    .padding(horizontal = 9.dp, vertical = 3.dp),
            ) {
                Text(
                    text = badgeText,
                    color = if (fc == null) p.mute else badgeInk,
                    fontSize = 11.sp,
                    fontWeight = FontWeight.SemiBold,
                )
            }
        }

        FocusMetaRow(PebbleI18n.t("autofill_label_app", "App"), fc?.app?.ifBlank { fc.bundleId } ?: "—")
        FocusMetaRow(PebbleI18n.t("autofill_label_window", "Window"), fc?.windowTitle?.ifBlank { "—" } ?: "—")
        FocusMetaRow(PebbleI18n.t("autofill_label_url", "URL"), fc?.url?.ifBlank { "—" } ?: "—")
        val role = listOfNotNull(
            fc?.focusedRole?.takeIf { it.isNotBlank() },
            fc?.focusedSubrole?.takeIf { it.isNotBlank() },
        ).joinToString(" / ").ifBlank { "—" }
        FocusMetaRow(PebbleI18n.t("autofill_label_ax_role", "AX Role"), role)
    }
}

@Composable
private fun FocusMetaRow(label: String, value: String) {
    val p = LocalPalette.current
    Row(
        modifier = Modifier.fillMaxWidth(),
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Text(
            text = label,
            color = p.mute,
            fontSize = 12.sp,
            modifier = Modifier.width(56.dp),
        )
        Text(
            text = value,
            color = p.text,
            fontSize = 12.sp,
            fontFamily = MonoFont,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.weight(1f),
        )
    }
}

@Composable
private fun CandidateCard(
    candidate: FillCandidate,
    onFillClick: () -> Unit,
) {
    val p = LocalPalette.current
    val context = LocalContext.current
    val item = candidate.resolvedItem
    Column(
        modifier = Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(16.dp))
            .background(p.s1)
            .border(0.75.dp, p.s2, RoundedCornerShape(16.dp))
            .padding(12.dp),
        verticalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.SpaceBetween,
        ) {
            Column(modifier = Modifier.weight(1f)) {
                Text(
                    text = item.title.ifBlank { PebbleI18n.t("autofill_untitled_credential", "Untitled Credential") },
                    color = p.text,
                    fontSize = 14.sp,
                    fontWeight = FontWeight.SemiBold,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
                Text(
                    text = item.username.ifBlank { item.url.ifBlank { "—" } },
                    color = p.text2,
                    fontSize = 12.sp,
                    fontFamily = MonoFont,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
            Spacer(Modifier.width(8.dp))
            Box(
                modifier = Modifier
                    .clip(PebbleDimens.pillShape)
                    .background(p.lilac)
                    .padding(horizontal = 8.dp, vertical = 3.dp),
            ) {
                Text(
                    text = "${PebbleI18n.t("autofill_score_prefix", "Score")} ${candidate.score}",
                    color = p.lilacInk,
                    fontSize = 11.sp,
                    fontFamily = MonoFont,
                    fontWeight = FontWeight.SemiBold,
                )
            }
        }

        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.SpaceBetween,
        ) {
            Text(
                text = candidate.reason.ifBlank { PebbleI18n.t("autofill_matched_context", "Matched active context") },
                color = p.mute,
                fontSize = 11.sp,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f),
            )
            Spacer(Modifier.width(8.dp))
            Button(
                onClick = onFillClick,
                colors = ButtonDefaults.buttonColors(containerColor = p.brand, contentColor = p.eye),
                shape = PebbleDimens.pillShape,
            ) {
                Text(PebbleI18n.t("autofill_fill_btn", "Fill"), fontSize = 12.sp, fontWeight = FontWeight.SemiBold)
            }
        }
    }
}

@Composable
private fun ChallengeConfirmationStep(
    state: RemoteAppState,
    candidate: FillCandidate,
    challenge: AutofillChallenge,
) {
    val p = LocalPalette.current
    val context = LocalContext.current
    val item = candidate.resolvedItem
    val remainingMs = state.challengeTimer.remainingMs
    val totalMs = state.challengeTimer.totalMs
    val progress = (remainingMs.toFloat() / totalMs.coerceAtLeast(1L).toFloat())
        .coerceIn(0f, 1f)
    val expired = remainingMs <= 0L
    val lowTtl = remainingMs in 1L..7_000L

    Column(
        modifier = Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(20.dp))
            .background(p.formCard)
            .border(1.dp, p.lilacInk.copy(alpha = 0.55f), RoundedCornerShape(20.dp))
            .padding(14.dp),
        verticalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        // Shield Badge
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .clip(PebbleDimens.rowShape)
                .background(p.sage)
                .padding(horizontal = 10.dp, vertical = 8.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            PebbleIcon(PebbleIcons.CheckCircle, contentDescription = null, tint = p.sageInk, size = 18.dp)
            Text(
                text = PebbleI18n.t("autofill_subtitle", "Zero-Clipboard HID Direct Injection"),
                color = p.sageInk,
                fontSize = 12.sp,
                fontWeight = FontWeight.SemiBold,
            )
        }

        if (!state.isSecureField) {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .clip(PebbleDimens.rowShape)
                    .background(p.amberBg)
                    .padding(horizontal = 10.dp, vertical = 8.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                PebbleIcon(PebbleIcons.Warning, contentDescription = null, tint = p.busy, size = 18.dp)
                Text(
                    text = PebbleI18n.t("autofill_non_secure_warning", "Focused field is not marked as a secure password input. Verify target before confirming."),
                    color = p.busyInk,
                    fontSize = 12.sp,
                )
            }
        }

        Text(
            text = PebbleI18n.t("autofill_confirm_header", "Explicit Human Confirmation"),
            color = p.text,
            fontSize = 15.sp,
            fontWeight = FontWeight.Bold,
        )

        FocusMetaRow(PebbleI18n.t("autofill_label_item", "Item"), item.title.ifBlank { item.id })
        FocusMetaRow(PebbleI18n.t("autofill_label_user", "User"), item.username.ifBlank { "—" })
        FocusMetaRow(PebbleI18n.t("autofill_label_node", "Node"), challenge.targetNodeId.ifBlank { "local" })
        FocusMetaRow(PebbleI18n.t("autofill_label_mode", "Mode"), FillModeOption.fromWire(challenge.mode).label)
        val hash = challenge.focusHash.ifBlank { state.focusHash }
        FocusMetaRow(PebbleI18n.t("autofill_label_hash", "Hash"), if (hash.isNotBlank()) "${hash.take(16)}…" else "—")

        // Live TTL Progress Bar
        Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
            ) {
                Text(PebbleI18n.t("autofill_challenge_ttl", "Challenge TTL"), color = p.mute, fontSize = 11.sp)
                Text(
                    text = if (expired) PebbleI18n.t("autofill_expired", "Expired") else String.format(Locale.US, "%.1fs", remainingMs / 1000.0),
                    color = when {
                        expired -> p.danger
                        lowTtl -> p.busy
                        else -> p.sageInk
                    },
                    fontSize = 11.sp,
                    fontFamily = MonoFont,
                    fontWeight = FontWeight.SemiBold,
                )
            }
            LinearProgressIndicator(
                progress = { progress },
                modifier = Modifier
                    .fillMaxWidth()
                    .height(6.dp)
                    .clip(PebbleDimens.pillShape),
                color = when {
                    expired -> p.danger
                    lowTtl -> p.busy
                    else -> p.brand
                },
                trackColor = p.s2,
            )
        }

        Row(
            modifier = Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            OutlinedButton(
                onClick = { state.clearChallenge() },
                shape = PebbleDimens.pillShape,
                modifier = Modifier.weight(1f),
            ) {
                Text(PebbleI18n.t("autofill_back", "Back"), color = p.text2)
            }

            if (expired) {
                Button(
                    onClick = { state.requestChallenge(candidate) },
                    colors = ButtonDefaults.buttonColors(containerColor = p.busy, contentColor = p.eye),
                    shape = PebbleDimens.pillShape,
                    modifier = Modifier.weight(1.4f),
                ) {
                    Text(PebbleI18n.t("autofill_reissue", "Re-issue"), fontWeight = FontWeight.SemiBold)
                }
            } else {
                Button(
                    onClick = {
                        BiometricAuthHelper.authenticateIfNeeded(
                            context = context,
                            requireLock = state.requireBiometricLock || state.hostRequireBiometricAutofill,
                            title = PebbleI18n.t("autofill_confirm_biometric_title", "Confirm Autofill"),
                            subtitle = "${PebbleI18n.t("autofill_confirm_biometric_subtitle", "Authenticate to inject")} ${item.title.ifBlank { item.id }}",
                            onSuccess = { state.executeActiveChallenge() },
                            onError = { err -> state.showToast(err) },
                        )
                    },
                    enabled = !state.isExecutingChallenge,
                    colors = ButtonDefaults.buttonColors(containerColor = p.sageInk, contentColor = p.eye),
                    shape = PebbleDimens.pillShape,
                    modifier = Modifier.weight(1.4f),
                ) {
                    Text(
                        text = if (state.isExecutingChallenge) PebbleI18n.t("autofill_injecting", "Injecting…") else PebbleI18n.t("autofill_confirm_inject", "Confirm & Inject"),
                        fontWeight = FontWeight.Bold,
                    )
                }
            }
        }
    }
}
