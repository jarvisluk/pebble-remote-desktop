package com.jarvislu.pebbleremotedesktop.ui.screens

import android.annotation.SuppressLint
import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import android.graphics.Color as AndroidColor
import android.os.Handler
import android.os.Looper
import android.view.View
import android.view.ViewGroup
import android.webkit.JavascriptInterface
import android.webkit.WebView
import android.webkit.WebViewClient
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.ime
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Button
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalSoftwareKeyboardController
import androidx.compose.ui.platform.LocalWindowInfo
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.viewinterop.AndroidView
import com.jarvislu.pebbleremotedesktop.data.RemoteAppState
import com.jarvislu.pebbleremotedesktop.data.TerminalSessionInfo
import com.jarvislu.pebbleremotedesktop.ui.theme.PebbleIcon
import com.jarvislu.pebbleremotedesktop.ui.theme.PebbleIcons
import okhttp3.Response
import okhttp3.WebSocket
import okhttp3.WebSocketListener
import org.json.JSONObject

private class TerminalPaneHandle(
    private val sendInputFn: (String) -> Unit,
    private val clearFn: () -> Unit,
    private val copyFn: () -> Unit,
    private val reconnectFn: () -> Unit,
) {
    fun sendInput(text: String) = sendInputFn(text)
    fun clear() = clearFn()
    fun copySelection() = copyFn()
    fun reconnect() = reconnectFn()
}

@Composable
fun TerminalScreen(state: RemoteAppState) {
    val cs = MaterialTheme.colorScheme
    val context = LocalContext.current
    val density = LocalDensity.current
    val imeVisible = WindowInsets.ime.getBottom(density) > 0
    val isWindowFocused = LocalWindowInfo.current.isWindowFocused
    val keyboardController = LocalSoftwareKeyboardController.current
    val lifecycleOwner = LocalLifecycleOwner.current
    val darkTheme = isSystemInDarkTheme()

    var targetMenuExpanded by remember { mutableStateOf(false) }
    var ctrlArmed by remember { mutableStateOf(false) }
    var terminalHasFocus by remember { mutableStateOf(false) }
    val paneHandles = remember { mutableStateMapOf<String, TerminalPaneHandle>() }
    val connectedMap = remember { mutableStateMapOf<String, Boolean>() }

    LaunchedEffect(imeVisible, isWindowFocused) {
        if (!imeVisible || !isWindowFocused) {
            ctrlArmed = false
        }
    }

    DisposableEffect(lifecycleOwner) {
        val obs = LifecycleEventObserver { _, event ->
            if (event == Lifecycle.Event.ON_PAUSE || event == Lifecycle.Event.ON_STOP) {
                ctrlArmed = false
                terminalHasFocus = false
                keyboardController?.hide()
            }
        }
        lifecycleOwner.lifecycle.addObserver(obs)
        onDispose { lifecycleOwner.lifecycle.removeObserver(obs) }
    }

    LaunchedEffect(state.hostUrl) {
        state.refreshTerminalTargetsAndSessions()
    }

    val targets = state.terminalTargets
    val sessions = state.terminalSessions
    val activeId = state.activeTerminalId
    LaunchedEffect(activeId) {
        ctrlArmed = false
    }
    val shouldShowAccessoryKeybar = shouldShowSoftKeyboardAccessoryBar(
        isReadOnly = sessions.isEmpty(),
        isWindowFocused = isWindowFocused,
        isImeVisible = imeVisible,
        isInputOwned = terminalHasFocus,
    )
    val selectedTargetName = remember(targets, state.selectedTerminalTargetId, state.hostInfo) {
        targets.firstOrNull { it.id == state.selectedTerminalTargetId }?.name
            ?: state.hostInfo?.hostname?.takeIf { it.isNotBlank() }
            ?: "This Device"
    }

    fun sendKey(seq: String) {
        val handle = activeId?.let { paneHandles[it] } ?: return
        if (ctrlArmed && seq.length == 1) {
            val ch = seq[0].uppercaseChar().code
            if (ch in 64..95) {
                handle.sendInput(Char(ch - 64).toString())
                ctrlArmed = false
                return
            }
        }
        handle.sendInput(seq)
    }

    fun pasteFromClipboard() {
        val handle = activeId?.let { paneHandles[it] } ?: return
        val cm = context.getSystemService(Context.CLIPBOARD_SERVICE) as? ClipboardManager
        val text = cm?.primaryClip?.getItemAt(0)?.coerceToText(context)?.toString().orEmpty()
        if (text.isNotEmpty()) {
            handle.sendInput(text)
        }
    }

    Column(
        modifier = Modifier
            .fillMaxSize()
            .background(cs.background)
            .statusBarsPadding()
            .imePadding(),
    ) {
        // Top toolbar: target machine selector + New Tab + Copy/Paste/Clear/Reconnect
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .background(cs.surfaceContainer)
                .padding(horizontal = 10.dp, vertical = 6.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            Box {
                Surface(
                    shape = RoundedCornerShape(10.dp),
                    color = cs.surfaceContainerHigh,
                    modifier = Modifier.clickable { targetMenuExpanded = true },
                ) {
                    Row(
                        modifier = Modifier.padding(horizontal = 10.dp, vertical = 8.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(6.dp),
                    ) {
                        PebbleIcon(
                            iconRes = PebbleIcons.Terminal,
                            contentDescription = "Target machine",
                            tint = cs.onSurface,
                            size = 16.dp,
                        )
                        Text(
                            text = selectedTargetName,
                            style = MaterialTheme.typography.labelLarge,
                            color = cs.onSurface,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                        PebbleIcon(
                            iconRes = PebbleIcons.ExpandMore,
                            contentDescription = null,
                            tint = cs.onSurfaceVariant,
                            size = 16.dp,
                        )
                    }
                }
                DropdownMenu(
                    expanded = targetMenuExpanded,
                    onDismissRequest = { targetMenuExpanded = false },
                ) {
                    if (targets.isEmpty()) {
                        DropdownMenuItem(
                            text = { Text(selectedTargetName, style = MaterialTheme.typography.bodyMedium) },
                            onClick = {
                                state.selectTerminalTarget("local")
                                targetMenuExpanded = false
                            },
                        )
                    } else {
                        targets.forEach { target ->
                            DropdownMenuItem(
                                text = {
                                    Text(
                                        text = if (target.online) target.name else "${target.name} (Offline)",
                                        style = MaterialTheme.typography.bodyMedium,
                                    )
                                },
                                enabled = target.online,
                                onClick = {
                                    state.selectTerminalTarget(target.id)
                                    targetMenuExpanded = false
                                },
                            )
                        }
                    }
                }
            }

            IconButton(
                onClick = { state.openNewTerminal() },
                enabled = !state.isCreatingTerminal,
            ) {
                PebbleIcon(
                    iconRes = PebbleIcons.Add,
                    contentDescription = "New Terminal",
                    tint = cs.primary,
                    size = 20.dp,
                )
            }

            Spacer(Modifier.weight(1f))

            if (activeId != null) {
                IconButton(onClick = { paneHandles[activeId]?.copySelection() }) {
                    PebbleIcon(
                        iconRes = PebbleIcons.ContentCopy,
                        contentDescription = "Copy",
                        tint = cs.onSurfaceVariant,
                        size = 18.dp,
                    )
                }
                IconButton(onClick = { pasteFromClipboard() }) {
                    PebbleIcon(
                        iconRes = PebbleIcons.ContentPaste,
                        contentDescription = "Paste",
                        tint = cs.onSurfaceVariant,
                        size = 18.dp,
                    )
                }
                IconButton(onClick = { paneHandles[activeId]?.clear() }) {
                    PebbleIcon(
                        iconRes = PebbleIcons.DeleteOutline,
                        contentDescription = "Clear",
                        tint = cs.onSurfaceVariant,
                        size = 18.dp,
                    )
                }
                IconButton(onClick = { paneHandles[activeId]?.reconnect() }) {
                    PebbleIcon(
                        iconRes = PebbleIcons.Refresh,
                        contentDescription = "Reconnect",
                        tint = cs.onSurfaceVariant,
                        size = 18.dp,
                    )
                }
            }
        }

        HorizontalDivider(color = cs.outlineVariant)

        // Multi-tab strip
        if (sessions.isNotEmpty()) {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .background(cs.surface)
                    .horizontalScroll(rememberScrollState())
                    .padding(horizontal = 10.dp, vertical = 6.dp),
                horizontalArrangement = Arrangement.spacedBy(6.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                sessions.forEachIndexed { idx, sess ->
                    val isSelected = sess.id == activeId
                    val isConnected = connectedMap[sess.id] == true
                    val tabShape = RoundedCornerShape(8.dp)
                    Row(
                        modifier = Modifier
                            .clip(tabShape)
                            .background(if (isSelected) cs.secondaryContainer else cs.surfaceContainer)
                            .border(
                                width = 1.dp,
                                color = if (isSelected) cs.primary else cs.outlineVariant,
                                shape = tabShape,
                            )
                            .clickable { state.selectTerminalTab(sess.id) }
                            .padding(start = 10.dp, end = 4.dp, top = 4.dp, bottom = 4.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(6.dp),
                    ) {
                        Box(
                            modifier = Modifier
                                .size(7.dp)
                                .clip(CircleShape)
                                .background(if (isConnected) cs.primary else cs.outline),
                        )
                        Text(
                            text = "${sess.hostDisplayLabel} #${idx + 1}",
                            style = MaterialTheme.typography.labelMedium,
                            fontWeight = if (isSelected) FontWeight.SemiBold else FontWeight.Normal,
                            color = if (isSelected) cs.onSecondaryContainer else cs.onSurfaceVariant,
                            maxLines = 1,
                        )
                        IconButton(onClick = { state.closeTerminalTab(sess.id) }) {
                            PebbleIcon(
                                iconRes = PebbleIcons.Close,
                                contentDescription = "Close tab",
                                tint = cs.onSurfaceVariant,
                                size = 14.dp,
                            )
                        }
                    }
                }
            }
            HorizontalDivider(color = cs.outlineVariant)
        }

        // Error banner
        val err = state.terminalError
        if (!err.isNullOrBlank()) {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .background(cs.errorContainer)
                    .padding(horizontal = 12.dp, vertical = 8.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text(
                    text = err,
                    style = MaterialTheme.typography.bodySmall,
                    color = cs.onErrorContainer,
                    modifier = Modifier.weight(1f),
                )
                IconButton(onClick = { state.clearTerminalError() }) {
                    PebbleIcon(
                        iconRes = PebbleIcons.Close,
                        contentDescription = "Dismiss error",
                        tint = cs.onErrorContainer,
                        size = 16.dp,
                    )
                }
            }
        }

        // Terminal canvas stage
        Box(
            modifier = Modifier
                .weight(1f)
                .fillMaxWidth(),
        ) {
            if (sessions.isEmpty()) {
                Column(
                    modifier = Modifier
                        .fillMaxSize()
                        .padding(24.dp),
                    verticalArrangement = Arrangement.Center,
                    horizontalAlignment = Alignment.CenterHorizontally,
                ) {
                    PebbleIcon(
                        iconRes = PebbleIcons.Terminal,
                        contentDescription = null,
                        tint = cs.onSurfaceVariant,
                        size = 36.dp,
                    )
                    Spacer(Modifier.height(12.dp))
                    Text(
                        text = "No Open Terminals",
                        style = MaterialTheme.typography.titleMedium,
                        color = cs.onSurface,
                    )
                    Spacer(Modifier.height(6.dp))
                    Text(
                        text = "Open an interactive shell directly on any online machine without starting remote desktop video.",
                        style = MaterialTheme.typography.bodySmall,
                        color = cs.onSurfaceVariant,
                    )
                    Spacer(Modifier.height(16.dp))
                    Button(
                        onClick = { state.openNewTerminal() },
                        enabled = !state.isCreatingTerminal,
                    ) {
                        PebbleIcon(
                            iconRes = PebbleIcons.Add,
                            contentDescription = null,
                            tint = cs.onPrimary,
                            size = 18.dp,
                        )
                        Spacer(Modifier.width(6.dp))
                        Text("Open Terminal", style = MaterialTheme.typography.labelLarge)
                    }
                }
            } else {
                sessions.forEach { sess ->
                    key(sess.id) {
                        TerminalSessionWebViewPane(
                            state = state,
                            session = sess,
                            visible = sess.id == activeId,
                            darkTheme = darkTheme,
                            onConnectedChange = { connectedMap[sess.id] = it },
                            onFocusChange = { focused ->
                                if (sess.id == activeId) {
                                    terminalHasFocus = focused
                                } else if (!focused) {
                                    terminalHasFocus = false
                                }
                            },
                            onRegisterHandle = { handle ->
                                if (handle != null) {
                                    paneHandles[sess.id] = handle
                                } else {
                                    paneHandles.remove(sess.id)
                                    connectedMap.remove(sess.id)
                                }
                            },
                        )
                    }
                }
            }
        }

        // Touch accessory keybar: strictly follows actual system IME visibility
        if (shouldShowAccessoryKeybar) {
            HorizontalDivider(color = cs.outlineVariant)
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .background(cs.surfaceContainer)
                    .horizontalScroll(rememberScrollState())
                    .padding(horizontal = 8.dp, vertical = 6.dp),
                horizontalArrangement = Arrangement.spacedBy(6.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                TerminalKeyChip("Esc") { sendKey("\u001B") }
                TerminalKeyChip("Tab") { sendKey("\t") }
                TerminalKeyChip("Ctrl", active = ctrlArmed) { ctrlArmed = !ctrlArmed }
                TerminalKeyChip("^C") { sendKey("\u0003") }
                TerminalKeyChip("^D") { sendKey("\u0004") }
                TerminalKeyChip("^L") { sendKey("\u000C") }
                TerminalKeyChip("↑") { sendKey("\u001B[A") }
                TerminalKeyChip("↓") { sendKey("\u001B[B") }
                TerminalKeyChip("←") { sendKey("\u001B[D") }
                TerminalKeyChip("→") { sendKey("\u001B[C") }
            }
        }
    }
}

@Composable
private fun TerminalKeyChip(
    label: String,
    active: Boolean = false,
    onClick: () -> Unit,
) {
    val cs = MaterialTheme.colorScheme
    Surface(
        shape = RoundedCornerShape(8.dp),
        color = if (active) cs.primary else cs.surfaceContainerHigh,
        modifier = Modifier.clickable(onClick = onClick),
    ) {
        Text(
            text = label,
            style = MaterialTheme.typography.labelMedium.copy(fontFamily = FontFamily.Monospace),
            color = if (active) cs.onPrimary else cs.onSurface,
            modifier = Modifier.padding(horizontal = 12.dp, vertical = 8.dp),
        )
    }
}

@SuppressLint("SetJavaScriptEnabled")
@Composable
private fun TerminalSessionWebViewPane(
    state: RemoteAppState,
    session: TerminalSessionInfo,
    visible: Boolean,
    darkTheme: Boolean,
    onConnectedChange: (Boolean) -> Unit,
    onFocusChange: (Boolean) -> Unit,
    onRegisterHandle: (TerminalPaneHandle?) -> Unit,
) {
    val context = LocalContext.current
    val mainHandler = remember { Handler(Looper.getMainLooper()) }
    var webViewRef by remember { mutableStateOf<WebView?>(null) }
    var webReady by remember { mutableStateOf(false) }
    var wsRef by remember { mutableStateOf<WebSocket?>(null) }
    var reconnectEpoch by remember { mutableIntStateOf(0) }
    val pendingChunks = remember { mutableListOf<String>() }

    fun sendWsJson(obj: JSONObject) {
        wsRef?.send(obj.toString())
    }

    fun writeBase64ToWeb(b64: String) {
        val wv = webViewRef
        if (wv == null || !webReady) {
            pendingChunks.add(b64)
            return
        }
        val quoted = JSONObject.quote(b64)
        wv.evaluateJavascript("window.__pebbleTerm && window.__pebbleTerm.writeBase64($quoted);", null)
    }

    DisposableEffect(session.id, reconnectEpoch) {
        onConnectedChange(false)
        val ws = state.client.openTerminalWebSocket(
            termId = session.id,
            listener = object : WebSocketListener() {
                override fun onOpen(webSocket: WebSocket, response: Response) {
                    mainHandler.post {
                        onConnectedChange(true)
                        webViewRef?.evaluateJavascript("window.__pebbleTerm && window.__pebbleTerm.fit();", null)
                    }
                }

                override fun onMessage(webSocket: WebSocket, text: String) {
                    val obj = runCatching { JSONObject(text) }.getOrNull() ?: return
                    when (obj.optString("type")) {
                        "output" -> {
                            val b64 = obj.optString("data")
                            if (b64.isNotEmpty()) {
                                mainHandler.post { writeBase64ToWeb(b64) }
                            }
                        }
                        "exit" -> {
                            mainHandler.post { onConnectedChange(false) }
                        }
                    }
                }

                override fun onFailure(webSocket: WebSocket, t: Throwable, response: Response?) {
                    mainHandler.post { onConnectedChange(false) }
                }

                override fun onClosed(webSocket: WebSocket, code: Int, reason: String) {
                    mainHandler.post { onConnectedChange(false) }
                }
            },
        )
        wsRef = ws
        onDispose {
            ws?.close(1000, "pane disposed")
            if (wsRef === ws) wsRef = null
        }
    }

    DisposableEffect(session.id) {
        onRegisterHandle(
            TerminalPaneHandle(
                sendInputFn = { data ->
                    val obj = JSONObject().put("type", "input").put("data", data)
                    sendWsJson(obj)
                },
                clearFn = {
                    webViewRef?.evaluateJavascript("window.__pebbleTerm && window.__pebbleTerm.clear();", null)
                    sendWsJson(JSONObject().put("type", "clear"))
                },
                copyFn = {
                    webViewRef?.evaluateJavascript("window.__pebbleTerm && window.__pebbleTerm.getSelection();") { raw ->
                        val text = runCatching {
                            if (raw != null && raw != "null") JSONObject("{\"v\":$raw}").optString("v") else ""
                        }.getOrDefault("")
                        if (text.isNotEmpty()) {
                            val cm = context.getSystemService(Context.CLIPBOARD_SERVICE) as? ClipboardManager
                            cm?.setPrimaryClip(ClipData.newPlainText("terminal", text))
                        }
                    }
                },
                reconnectFn = {
                    reconnectEpoch += 1
                },
            ),
        )
        onDispose {
            onRegisterHandle(null)
        }
    }

    LaunchedEffect(darkTheme, webReady) {
        if (webReady) {
            webViewRef?.evaluateJavascript(
                "window.__pebbleTerm && window.__pebbleTerm.setTheme(${if (darkTheme) "true" else "false"});",
                null,
            )
        }
    }

    LaunchedEffect(visible, webReady) {
        if (visible && webReady) {
            webViewRef?.evaluateJavascript(
                "window.__pebbleTerm && (window.__pebbleTerm.setActive(true), window.__pebbleTerm.fit());",
                null,
            )
        }
    }

    AndroidView(
        modifier = Modifier.fillMaxSize(),
        factory = { ctx ->
            WebView(ctx).apply {
                layoutParams = ViewGroup.LayoutParams(
                    ViewGroup.LayoutParams.MATCH_PARENT,
                    ViewGroup.LayoutParams.MATCH_PARENT,
                )
                setBackgroundColor(AndroidColor.parseColor(if (darkTheme) "#171717" else "#F8F7F4"))
                settings.javaScriptEnabled = true
                settings.domStorageEnabled = true
                setOnFocusChangeListener { _, hasFocus ->
                    mainHandler.post { onFocusChange(hasFocus) }
                }
                addJavascriptInterface(
                    object {
                        @JavascriptInterface
                        fun postMessage(raw: String) {
                            val obj = runCatching { JSONObject(raw) }.getOrNull() ?: return
                            when (obj.optString("type")) {
                                "ready" -> mainHandler.post {
                                    webReady = true
                                    evaluateJavascript(
                                        "window.__pebbleTerm && window.__pebbleTerm.setTheme(${if (darkTheme) "true" else "false"});",
                                        null,
                                    )
                                    if (pendingChunks.isNotEmpty()) {
                                        val copy = pendingChunks.toList()
                                        pendingChunks.clear()
                                        copy.forEach { writeBase64ToWeb(it) }
                                    }
                                    evaluateJavascript("window.__pebbleTerm && window.__pebbleTerm.fit();", null)
                                }
                                "input" -> {
                                    val data = obj.optString("data")
                                    if (data.isNotEmpty()) {
                                        sendWsJson(JSONObject().put("type", "input").put("data", data))
                                    }
                                }
                                "resize" -> {
                                    val cols = obj.optInt("cols", 0)
                                    val rows = obj.optInt("rows", 0)
                                    if (cols > 0 && rows > 0) {
                                        sendWsJson(JSONObject().put("type", "resize").put("cols", cols).put("rows", rows))
                                    }
                                }
                            }
                        }
                    },
                    "PebbleTerm",
                )
                webViewClient = WebViewClient()
                loadUrl("file:///android_asset/terminal-embed.html")
                webViewRef = this
            }
        },
        update = { wv ->
            wv.visibility = if (visible) View.VISIBLE else View.GONE
        },
    )
}
