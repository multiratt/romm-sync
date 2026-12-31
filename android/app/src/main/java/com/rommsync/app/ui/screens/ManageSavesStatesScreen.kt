package com.rommsync.app.ui.screens

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.navigationBars
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.filled.Refresh
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Tab
import androidx.compose.material3.TabRow
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.res.vectorResource
import com.rommsync.app.R
import com.rommsync.app.data.LocalRomFileDTO
import com.rommsync.app.data.SaveEntryDTO
import com.rommsync.app.data.StateEntryDTO
import com.rommsync.app.platform.RetroArchLauncher
import com.rommsync.app.ui.components.ConfirmDialog
import com.rommsync.app.ui.components.CoverImage
import com.rommsync.app.ui.components.SyncBadgePill
import com.rommsync.app.ui.components.formatBytes
import com.rommsync.app.ui.components.formatTimestamp
import com.rommsync.app.ui.theme.RommColors

private fun formatSaveTitle(sv: SaveEntryDTO): String {
    val activePrefix = if (sv.isActive) "* " else ""
    val idSuffix = if (sv.hasServer && sv.serverId > 0) " #${sv.serverId}" else ""
    return "$activePrefix${sv.displayName}$idSuffix"
}

private fun formatStateTitle(st: StateEntryDTO): String {
    val idSuffix = if (st.hasServer && st.serverId > 0) " #${st.serverId}" else ""
    return "${st.displayName}$idSuffix"
}

@OptIn(ExperimentalMaterial3Api::class, ExperimentalLayoutApi::class)
@Composable
fun ManageSavesStatesScreen(
    romId: Int,
    romName: String,
    initialTab: Int,
    saves: List<SaveEntryDTO>,
    states: List<StateEntryDTO>,
    localFiles: List<LocalRomFileDTO>,
    isLandscape: Boolean,
    selectedRetroArchPkg: String,
    onBack: () -> Unit,
    onRefresh: () -> Unit,
    onSync: () -> Unit,
    onLoadPlaySave: (SaveEntryDTO, String) -> Unit,
    onUploadSave: (SaveEntryDTO) -> Unit,
    onDuplicateSave: (SaveEntryDTO, String) -> Unit,
    onDeleteSave: (SaveEntryDTO, Boolean) -> Unit,
    onLoadPlayState: (StateEntryDTO, String) -> Unit,
    onLoadPlayStateWithBios: (StateEntryDTO, String, String) -> Unit,
    onUploadState: (StateEntryDTO) -> Unit,
    onDownloadState: (StateEntryDTO) -> Unit,
    onDeleteState: (StateEntryDTO, Boolean) -> Unit,
) {
    val context = LocalContext.current
    var tab by rememberSaveable { mutableIntStateOf(initialTab) }
    var selectedSave by remember(saves) { mutableStateOf(saves.firstOrNull()) }
    var selectedState by remember(states) { mutableStateOf(states.firstOrNull()) }
    var showSheet by remember { mutableStateOf(false) }
    var dupTarget by remember { mutableStateOf<SaveEntryDTO?>(null) }
    var dupSlotName by remember { mutableStateOf("slot-copy") }
    var confirmDeleteSave by remember { mutableStateOf<Pair<SaveEntryDTO, Boolean>?>(null) }
    var confirmDeleteState by remember { mutableStateOf<Pair<StateEntryDTO, Boolean>?>(null) }
    var syncPromptDismissed by rememberSaveable(romId) { mutableStateOf(false) }
    var showSyncPrompt by remember { mutableStateOf(false) }
    var syncDiffSummary by remember { mutableStateOf("") }
    var pendingSaveLaunch by remember { mutableStateOf<SaveEntryDTO?>(null) }
    var pendingStateLaunch by remember { mutableStateOf<Pair<StateEntryDTO, String>?>(null) }

    androidx.compose.runtime.LaunchedEffect(saves, states) {
        if (!syncPromptDismissed && (saves.isNotEmpty() || states.isNotEmpty())) {
            val diffSaves = saves.count {
                if (it.compatStatus.equals("EMPTY", ignoreCase = true)) return@count false
                val b = it.badge.uppercase()
                b == "CONFLICT" || b == "QUEUE" || b == "QUEUED" ||
                    b == "LOCAL NEWER" || b == "SERVER NEWER" ||
                    (it.hasLocal && it.hasServer && (b == "LOCAL" || b == "SERVER"))
            }
            val diffStates = states.count {
                if (it.compatStatus.equals("EMPTY", ignoreCase = true)) return@count false
                val b = it.badge.uppercase()
                b == "CONFLICT" || b == "QUEUE" || b == "QUEUED" ||
                    b == "LOCAL NEWER" || b == "SERVER NEWER" ||
                    (it.hasLocal && it.hasServer && (b == "LOCAL" || b == "SERVER"))
            }
            if (diffSaves > 0 || diffStates > 0) {
                syncDiffSummary = "$diffSaves save(s) · $diffStates state(s) differ from server"
                showSyncPrompt = true
                syncPromptDismissed = true
            }
        }
    }

    if (showSyncPrompt) {
        AlertDialog(
            onDismissRequest = { showSyncPrompt = false },
            containerColor = RommColors.Surface,
            title = { Text("Saves / States Out of Sync", color = RommColors.TextPrimary, fontWeight = FontWeight.Bold) },
            text = { Text("$syncDiffSummary. Sync this game now?", color = RommColors.TextMuted) },
            confirmButton = {
                Button(onClick = { showSyncPrompt = false; onSync() }) { Text("Sync Now") }
            },
            dismissButton = {
                TextButton(onClick = { showSyncPrompt = false }) { Text("Later", color = RommColors.TextMuted) }
            },
        )
    }

    pendingSaveLaunch?.let { sv ->
        AlertDialog(
            onDismissRequest = { pendingSaveLaunch = null },
            containerColor = RommColors.Surface,
            title = { Text("Choose ROM File to Play", color = RommColors.TextPrimary, fontWeight = FontWeight.Bold) },
            text = {
                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    localFiles.forEach { lf ->
                        OutlinedButton(
                            onClick = {
                                pendingSaveLaunch = null
                                onLoadPlaySave(sv, lf.path)
                            },
                            modifier = Modifier.fillMaxWidth(),
                        ) {
                            Column(modifier = Modifier.fillMaxWidth()) {
                                Text(lf.fileName, color = RommColors.TextPrimary, maxLines = 1, overflow = TextOverflow.Ellipsis)
                                Text(formatBytes(lf.sizeBytes), color = RommColors.TextMuted, style = MaterialTheme.typography.labelSmall)
                            }
                        }
                    }
                }
            },
            confirmButton = { TextButton(onClick = { pendingSaveLaunch = null }) { Text("Cancel") } },
        )
    }

    pendingStateLaunch?.let { (st, mode) ->
        AlertDialog(
            onDismissRequest = { pendingStateLaunch = null },
            containerColor = RommColors.Surface,
            title = { Text("Choose ROM File to Play", color = RommColors.TextPrimary, fontWeight = FontWeight.Bold) },
            text = {
                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    localFiles.forEach { lf ->
                        OutlinedButton(
                            onClick = {
                                pendingStateLaunch = null
                                if (mode.isBlank()) onLoadPlayState(st, lf.path)
                                else onLoadPlayStateWithBios(st, mode, lf.path)
                            },
                            modifier = Modifier.fillMaxWidth(),
                        ) {
                            Column(modifier = Modifier.fillMaxWidth()) {
                                Text(lf.fileName, color = RommColors.TextPrimary, maxLines = 1, overflow = TextOverflow.Ellipsis)
                                Text(formatBytes(lf.sizeBytes), color = RommColors.TextMuted, style = MaterialTheme.typography.labelSmall)
                            }
                        }
                    }
                }
            },
            confirmButton = { TextButton(onClick = { pendingStateLaunch = null }) { Text("Cancel") } },
        )
    }

    dupTarget?.let { sv ->
        AlertDialog(
            onDismissRequest = { dupTarget = null },
            containerColor = RommColors.Surface,
            title = { Text("Duplicate Save Slot", color = RommColors.TextPrimary) },
            text = {
                OutlinedTextField(
                    value = dupSlotName,
                    onValueChange = { dupSlotName = it },
                    label = { Text("New Slot Name") },
                    singleLine = true,
                )
            },
            confirmButton = {
                Button(onClick = {
                    val name = dupSlotName.trim()
                    dupTarget = null
                    if (name.isNotBlank()) onDuplicateSave(sv, name)
                }) { Text("Duplicate") }
            },
            dismissButton = {
                TextButton(onClick = { dupTarget = null }) { Text("Cancel", color = RommColors.TextMuted) }
            },
        )
    }

    confirmDeleteSave?.let { (sv, isServer) ->
        ConfirmDialog(
            title = if (isServer) "Delete Server Save?" else "Delete Local Save?",
            message = "Delete \"${formatSaveTitle(sv)}\" (${if (isServer) "server" else "local device"})?",
            confirmText = "Delete",
            destructive = true,
            onConfirm = {
                confirmDeleteSave = null
                onDeleteSave(sv, isServer)
            },
            onDismiss = { confirmDeleteSave = null },
        )
    }

    confirmDeleteState?.let { (st, isServer) ->
        ConfirmDialog(
            title = if (isServer) "Delete Server State?" else "Delete Local State?",
            message = "Delete \"${formatStateTitle(st)}\" (${if (isServer) "server" else "local device"})?",
            confirmText = "Delete",
            destructive = true,
            onConfirm = {
                confirmDeleteState = null
                onDeleteState(st, isServer)
            },
            onDismiss = { confirmDeleteState = null },
        )
    }

    val saveActions: @Composable (SaveEntryDTO) -> Unit = { sv ->
        Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Button(
                onClick = { showSheet = false; if (localFiles.size > 1) pendingSaveLaunch = sv else onLoadPlaySave(sv, "") },
                contentPadding = PaddingValues(horizontal = 12.dp, vertical = 8.dp),
                modifier = Modifier.fillMaxWidth().heightIn(min = 44.dp),
            ) {
                Text("Load & Play Save", textAlign = TextAlign.Center)
            }
            if (sv.hasLocal) {
                OutlinedButton(
                    onClick = { showSheet = false; onUploadSave(sv) },
                    contentPadding = PaddingValues(horizontal = 12.dp, vertical = 8.dp),
                    modifier = Modifier.fillMaxWidth().heightIn(min = 44.dp),
                ) {
                    Text("Upload to Server", textAlign = TextAlign.Center)
                }
            }
            OutlinedButton(
                onClick = {
                    showSheet = false
                    dupSlotName = "${sv.slotName.ifBlank { "save" }}-copy"
                    dupTarget = sv
                },
                contentPadding = PaddingValues(horizontal = 12.dp, vertical = 8.dp),
                modifier = Modifier.fillMaxWidth().heightIn(min = 44.dp),
            ) {
                Text("Duplicate to New Slot", textAlign = TextAlign.Center)
            }
            if (sv.hasLocal) {
                OutlinedButton(
                    onClick = { showSheet = false; confirmDeleteSave = sv to false },
                    colors = ButtonDefaults.outlinedButtonColors(contentColor = RommColors.BadgeConflict),
                    contentPadding = PaddingValues(horizontal = 12.dp, vertical = 8.dp),
                    modifier = Modifier.fillMaxWidth().heightIn(min = 44.dp),
                ) { Text("Delete Local", textAlign = TextAlign.Center) }
            }
            if (sv.hasServer) {
                OutlinedButton(
                    onClick = { showSheet = false; confirmDeleteSave = sv to true },
                    colors = ButtonDefaults.outlinedButtonColors(contentColor = RommColors.BadgeConflict),
                    contentPadding = PaddingValues(horizontal = 12.dp, vertical = 8.dp),
                    modifier = Modifier.fillMaxWidth().heightIn(min = 44.dp),
                ) { Text("Delete Server", textAlign = TextAlign.Center) }
            }
        }
    }

    val stateActions: @Composable (StateEntryDTO) -> Unit = { st ->
        Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Button(
                onClick = { showSheet = false; if (localFiles.size > 1) pendingStateLaunch = st to "" else onLoadPlayState(st, "") },
                contentPadding = PaddingValues(horizontal = 12.dp, vertical = 8.dp),
                modifier = Modifier.fillMaxWidth().heightIn(min = 44.dp),
            ) {
                Text("Load & Play State", textAlign = TextAlign.Center)
            }
            Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                OutlinedButton(
                    onClick = { showSheet = false; if (localFiles.size > 1) pendingStateLaunch = st to "official" else onLoadPlayStateWithBios(st, "official", "") },
                    contentPadding = PaddingValues(horizontal = 8.dp, vertical = 6.dp),
                    modifier = Modifier.weight(1f).heightIn(min = 40.dp),
                ) {
                    Text(
                        "Official BIOS",
                        style = MaterialTheme.typography.labelSmall,
                        maxLines = 2,
                        textAlign = TextAlign.Center,
                    )
                }
                OutlinedButton(
                    onClick = { showSheet = false; if (localFiles.size > 1) pendingStateLaunch = st to "hle" else onLoadPlayStateWithBios(st, "hle", "") },
                    contentPadding = PaddingValues(horizontal = 8.dp, vertical = 6.dp),
                    modifier = Modifier.weight(1f).heightIn(min = 40.dp),
                ) {
                    Text(
                        "HLE (No BIOS)",
                        style = MaterialTheme.typography.labelSmall,
                        maxLines = 2,
                        textAlign = TextAlign.Center,
                    )
                }
            }
            if (st.hasLocal) {
                OutlinedButton(
                    onClick = { showSheet = false; onUploadState(st) },
                    contentPadding = PaddingValues(horizontal = 12.dp, vertical = 8.dp),
                    modifier = Modifier.fillMaxWidth().heightIn(min = 44.dp),
                ) {
                    Text("Upload to Server", textAlign = TextAlign.Center)
                }
            }
            if (st.hasServer) {
                OutlinedButton(
                    onClick = { showSheet = false; onDownloadState(st) },
                    contentPadding = PaddingValues(horizontal = 12.dp, vertical = 8.dp),
                    modifier = Modifier.fillMaxWidth().heightIn(min = 44.dp),
                ) {
                    Text("Download to Device", textAlign = TextAlign.Center)
                }
            }
            if (st.hasLocal) {
                OutlinedButton(
                    onClick = { showSheet = false; confirmDeleteState = st to false },
                    colors = ButtonDefaults.outlinedButtonColors(contentColor = RommColors.BadgeConflict),
                    contentPadding = PaddingValues(horizontal = 12.dp, vertical = 8.dp),
                    modifier = Modifier.fillMaxWidth().heightIn(min = 44.dp),
                ) { Text("Delete Local", textAlign = TextAlign.Center) }
            }
            if (st.hasServer) {
                OutlinedButton(
                    onClick = { showSheet = false; confirmDeleteState = st to true },
                    colors = ButtonDefaults.outlinedButtonColors(contentColor = RommColors.BadgeConflict),
                    contentPadding = PaddingValues(horizontal = 12.dp, vertical = 8.dp),
                    modifier = Modifier.fillMaxWidth().heightIn(min = 44.dp),
                ) { Text("Delete Server", textAlign = TextAlign.Center) }
            }
        }
    }

    if (showSheet && !isLandscape) {
        ModalBottomSheet(
            onDismissRequest = { showSheet = false },
            containerColor = RommColors.Surface,
            contentWindowInsets = { WindowInsets.navigationBars },
        ) {
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .navigationBarsPadding()
                    .padding(start = 16.dp, end = 16.dp, top = 8.dp, bottom = 20.dp)
                    .verticalScroll(rememberScrollState()),
                verticalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                if (tab == 0) {
                    selectedSave?.let { sv ->
                        Text(formatSaveTitle(sv), color = RommColors.TextPrimary, fontWeight = FontWeight.Bold)
                        saveActions(sv)
                    }
                } else {
                    selectedState?.let { st ->
                        Text(formatStateTitle(st), color = RommColors.TextPrimary, fontWeight = FontWeight.Bold)
                        stateActions(st)
                    }
                }
            }
        }
    }

    Column(modifier = Modifier.fillMaxSize()) {
        Row(
            modifier = Modifier.fillMaxWidth().padding(horizontal = 8.dp, vertical = 4.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            IconButton(onClick = onBack) {
                Icon(Icons.AutoMirrored.Filled.ArrowBack, contentDescription = "Back", tint = RommColors.TextPrimary)
            }
            Text(
                romName,
                style = MaterialTheme.typography.titleMedium,
                fontWeight = FontWeight.Bold,
                color = RommColors.TextPrimary,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f),
            )
            IconButton(onClick = onSync) {
                Icon(ImageVector.vectorResource(R.drawable.ic_sync), contentDescription = "Sync This Game Now", tint = RommColors.Primary)
            }
            IconButton(onClick = onRefresh) {
                Icon(Icons.Default.Refresh, contentDescription = "Refresh", tint = RommColors.Primary)
            }
        }

        TabRow(selectedTabIndex = tab, containerColor = RommColors.Surface) {
            Tab(selected = tab == 0, onClick = { tab = 0 }, text = { Text("Saves (${saves.size})") })
            Tab(selected = tab == 1, onClick = { tab = 1 }, text = { Text("States (${states.size})") })
        }

        if (tab == 0) {
            Card(
                colors = CardDefaults.cardColors(containerColor = RommColors.SurfaceVariant),
                modifier = Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 6.dp),
            ) {
                val hintText = "One-time RetroArch setup for .srm saves: Settings → Saving → Write Saves to Content Directory = ON, then Main Menu → Configuration File → Save Current Configuration."
                if (isLandscape) {
                    Row(
                        modifier = Modifier.padding(10.dp).fillMaxWidth(),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        Text(
                            hintText,
                            color = RommColors.TextMuted,
                            style = MaterialTheme.typography.labelSmall,
                            modifier = Modifier.weight(1f),
                        )
                        if (selectedRetroArchPkg.isNotBlank()) {
                            OutlinedButton(
                                onClick = {
                                    RetroArchLauncher.buildOpenAppIntent(context, selectedRetroArchPkg)?.let {
                                        context.startActivity(it)
                                    }
                                },
                                contentPadding = PaddingValues(horizontal = 10.dp, vertical = 6.dp),
                                modifier = Modifier.heightIn(min = 38.dp),
                            ) {
                                Text("Open RetroArch", style = MaterialTheme.typography.labelSmall, maxLines = 1, softWrap = false)
                            }
                        }
                    }
                } else {
                    Column(
                        modifier = Modifier.padding(10.dp).fillMaxWidth(),
                        verticalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        Text(
                            hintText,
                            color = RommColors.TextMuted,
                            style = MaterialTheme.typography.labelSmall,
                            modifier = Modifier.fillMaxWidth(),
                        )
                        if (selectedRetroArchPkg.isNotBlank()) {
                            OutlinedButton(
                                onClick = {
                                    RetroArchLauncher.buildOpenAppIntent(context, selectedRetroArchPkg)?.let {
                                        context.startActivity(it)
                                    }
                                },
                                contentPadding = PaddingValues(horizontal = 12.dp, vertical = 6.dp),
                                modifier = Modifier.fillMaxWidth().heightIn(min = 40.dp),
                            ) {
                                Text("Open RetroArch", style = MaterialTheme.typography.labelSmall, maxLines = 1, softWrap = false)
                            }
                        }
                    }
                }
            }
        }

        if (isLandscape) {
            Row(modifier = Modifier.fillMaxSize()) {
                LazyColumn(
                    modifier = Modifier.weight(0.56f).fillMaxHeight(),
                    contentPadding = PaddingValues(12.dp),
                    verticalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    if (tab == 0) {
                        items(saves) { sv ->
                            EntryRowCard(
                                title = formatSaveTitle(sv),
                                subtitle = "${formatTimestamp(sv.effectiveTimeMs)} · ${(sv.serverCore.ifBlank { sv.localCore }).ifBlank { "unknown core" }}\nFrom: ${sv.serverDevice.ifBlank { "Local" }}",
                                badge = sv.badge,
                                extraBadge = when {
                                    sv.compatStatus.equals("EMPTY", true) -> "EMPTY"
                                    sv.isActive -> "ACTIVE"
                                    else -> ""
                                },
                                localThumb = sv.localThumb,
                                remoteThumb = sv.serverThumbUrl,
                                highlighted = selectedSave?.rawJson == sv.rawJson,
                                onClick = { selectedSave = sv },
                            )
                        }
                    } else {
                        items(states) { st ->
                            EntryRowCard(
                                title = formatStateTitle(st),
                                subtitle = "${formatTimestamp(st.effectiveTimeMs)} · ${(st.serverCore.ifBlank { st.localCore }).ifBlank { "unknown core" }}\nFrom: ${st.serverDevice.ifBlank { "Local" }}",
                                badge = st.badge,
                                extraBadge = st.compatStatus,
                                localThumb = st.localThumb,
                                remoteThumb = st.serverThumbUrl,
                                highlighted = selectedState?.rawJson == st.rawJson,
                                onClick = { selectedState = st },
                            )
                        }
                    }
                }
                Column(
                    modifier = Modifier
                        .weight(0.44f)
                        .fillMaxHeight()
                        .verticalScroll(rememberScrollState())
                        .padding(14.dp),
                    verticalArrangement = Arrangement.spacedBy(10.dp),
                ) {
                    if (tab == 0) {
                        val sv = selectedSave
                        if (sv == null) {
                            Box(modifier = Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
                                Text("No saves found.", color = RommColors.TextMuted)
                            }
                        } else {
                            CoverImage(sv.localThumb, sv.serverThumbUrl, formatSaveTitle(sv), Modifier.fillMaxWidth().height(160.dp).clip(RoundedCornerShape(12.dp)))
                            Text("${formatSaveTitle(sv)} · ${formatBytes(maxOf(sv.localSize, sv.serverSize))}", color = RommColors.TextPrimary, fontWeight = FontWeight.Bold)
                            Text(
                                "${formatTimestamp(sv.effectiveTimeMs)} · ${(sv.serverCore.ifBlank { sv.localCore }).ifBlank { "unknown core" }} · From: ${sv.serverDevice.ifBlank { "Local" }}",
                                color = RommColors.TextMuted,
                                style = MaterialTheme.typography.bodySmall,
                            )
                            saveActions(sv)
                        }
                    } else {
                        val st = selectedState
                        if (st == null) {
                            Box(modifier = Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
                                Text("No states found.", color = RommColors.TextMuted)
                            }
                        } else {
                            CoverImage(st.localThumb, st.serverThumbUrl, formatStateTitle(st), Modifier.fillMaxWidth().height(160.dp).clip(RoundedCornerShape(12.dp)))
                            Text("${formatStateTitle(st)} · ${formatBytes(maxOf(st.localSize, st.serverSize))}", color = RommColors.TextPrimary, fontWeight = FontWeight.Bold)
                            Text(
                                "${formatTimestamp(st.effectiveTimeMs)} · ${(st.serverCore.ifBlank { st.localCore }).ifBlank { "unknown core" }} · From: ${st.serverDevice.ifBlank { "Local" }}",
                                color = RommColors.TextMuted,
                                style = MaterialTheme.typography.bodySmall,
                            )
                            stateActions(st)
                        }
                    }
                }
            }
        } else {
            LazyColumn(
                modifier = Modifier.fillMaxSize(),
                contentPadding = PaddingValues(12.dp),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                if (tab == 0) {
                    if (saves.isEmpty()) {
                        item { Box(Modifier.fillMaxWidth().padding(32.dp), contentAlignment = Alignment.Center) { Text("No saves found.", color = RommColors.TextMuted) } }
                    }
                    items(saves) { sv ->
                        EntryRowCard(
                            title = formatSaveTitle(sv),
                            subtitle = "${formatTimestamp(sv.effectiveTimeMs)} · ${(sv.serverCore.ifBlank { sv.localCore }).ifBlank { "unknown core" }}\nFrom: ${sv.serverDevice.ifBlank { "Local" }}",
                            badge = sv.badge,
                            extraBadge = when {
                                sv.compatStatus.equals("EMPTY", true) -> "EMPTY"
                                sv.isActive -> "ACTIVE"
                                else -> ""
                            },
                            localThumb = sv.localThumb,
                            remoteThumb = sv.serverThumbUrl,
                            highlighted = false,
                            onClick = {
                                selectedSave = sv
                                showSheet = true
                            },
                        )
                    }
                } else {
                    if (states.isEmpty()) {
                        item { Box(Modifier.fillMaxWidth().padding(32.dp), contentAlignment = Alignment.Center) { Text("No states found.", color = RommColors.TextMuted) } }
                    }
                    items(states) { st ->
                        EntryRowCard(
                            title = formatStateTitle(st),
                            subtitle = "${formatTimestamp(st.effectiveTimeMs)} · ${(st.serverCore.ifBlank { st.localCore }).ifBlank { "unknown core" }}\nFrom: ${st.serverDevice.ifBlank { "Local" }}",
                            badge = st.badge,
                            extraBadge = st.compatStatus,
                            localThumb = st.localThumb,
                            remoteThumb = st.serverThumbUrl,
                            highlighted = false,
                            onClick = {
                                selectedState = st
                                showSheet = true
                            },
                        )
                    }
                }
            }
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun EntryRowCard(
    title: String,
    subtitle: String,
    badge: String,
    extraBadge: String,
    localThumb: String,
    remoteThumb: String,
    highlighted: Boolean,
    onClick: () -> Unit,
) {
    Card(
        modifier = Modifier.fillMaxWidth().clickable(onClick = onClick),
        colors = CardDefaults.cardColors(containerColor = if (highlighted) RommColors.SurfaceVariant else RommColors.Surface),
        border = BorderStroke(1.dp, if (highlighted) RommColors.Primary else RommColors.Border),
        shape = RoundedCornerShape(12.dp),
    ) {
        Row(
            modifier = Modifier.padding(10.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            CoverImage(localThumb, remoteThumb, title, Modifier.size(62.dp).clip(RoundedCornerShape(8.dp)))
            Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                Text(title, color = RommColors.TextPrimary, fontWeight = FontWeight.SemiBold, maxLines = 2, overflow = TextOverflow.Ellipsis)
                FlowRow(
                    horizontalArrangement = Arrangement.spacedBy(5.dp),
                    verticalArrangement = Arrangement.spacedBy(4.dp),
                ) {
                    SyncBadgePill(badge)
                    if (extraBadge.isNotBlank()) SyncBadgePill(extraBadge)
                }
                Text(subtitle, color = RommColors.TextMuted, style = MaterialTheme.typography.labelSmall, maxLines = 3, overflow = TextOverflow.Ellipsis)
            }
        }
    }
}
