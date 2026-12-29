package com.rommsync.app.ui.screens

import android.net.Uri
import com.rommsync.app.data.ReleaseInfoDTO
import com.rommsync.app.platform.AndroidInputProfile
import com.rommsync.app.platform.ConnectedController
import com.rommsync.app.platform.GamepadSupport
import kotlinx.coroutines.launch
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.IconButton
import androidx.compose.material3.Icon
import androidx.compose.material.icons.filled.FilterList
import androidx.compose.material.icons.filled.Close
import androidx.compose.material.icons.Icons
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.BorderStroke
import android.content.res.Configuration
import android.content.Intent
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.background
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.ScrollableTabRow
import androidx.compose.material3.Surface
import androidx.compose.material3.Switch
import androidx.compose.material3.Tab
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
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import com.rommsync.app.BuildConfig
import com.rommsync.app.data.BIOSEntryDTO
import com.rommsync.app.data.ConfigDTO
import com.rommsync.app.data.ConfigPatchDTO
import com.rommsync.app.data.RequiredCoreDTO
import com.rommsync.app.data.RetroArchConfigFileDTO
import com.rommsync.app.data.ZipImportPreviewDTO
import com.rommsync.app.platform.RetroArchInstall
import com.rommsync.app.platform.RetroArchLauncher
import com.rommsync.app.ui.components.ConfirmDialog
import com.rommsync.app.ui.components.PlatformBadgePill
import com.rommsync.app.ui.components.SyncBadgePill
import com.rommsync.app.ui.theme.RommColors

@OptIn(ExperimentalLayoutApi::class)
@Composable
fun SettingsScreen(
    config: ConfigDTO,
    installedRetroArch: List<RetroArchInstall>,
    selectedRetroArchPkg: String,
    manageRetroArchConfig: Boolean,
    forceCleanRetroArchExit: Boolean,
    raMenuScale: String,
    biosEntries: List<Pair<BIOSEntryDTO, String>>,
    requiredCores: List<RequiredCoreDTO>,
    logsText: String,
    raConfigFiles: List<RetroArchConfigFileDTO>,
    selectedRaConfigPath: String,
    raConfigLoadedText: String,
    raConfigEditorText: String,
    pendingZipImportName: String,
    zipImportPreview: ZipImportPreviewDTO?,
    onUpdateConfig: (ConfigPatchDTO) -> Unit,
    onSelectRetroArchPkg: (String) -> Unit,
    onSetManageRetroArchConfig: (Boolean) -> Unit,
    onSetForceCleanRetroArchExit: (Boolean) -> Unit,
    onSetRaMenuScale: (String) -> Unit,
    onSyncRequiredCores: () -> Unit,
    onOpenRetroArch: () -> Unit,
    onDownloadAndroidCore: (String) -> Unit,
    onDownloadAllAndroidCores: () -> Unit,
    onSmartSyncAllBios: () -> Unit,
    onSyncSingleBios: (String) -> Unit,
    onUploadSingleBios: (String) -> Unit,
    onDeleteLocalBios: (String) -> Unit,
    onRefreshRaConfigs: () -> Unit,
    onSelectRaConfigFile: (String) -> Unit,
    onEditRaConfigText: (String) -> Unit,
    onSaveRaConfig: () -> Unit,
    onRestoreRaConfigBackup: () -> Unit,
    onDeleteRaConfig: () -> Unit,
    onResetRaSessionConfig: () -> Unit,
    onExportRaZip: (mode: String) -> Unit,
    onApplyRecommendedSaveConfig: () -> Unit,
    onCreateRaConfigFile: (String, String) -> Unit,
    onPickZipUri: (Uri) -> Unit,
    onChangeZipImportMode: (String) -> Unit,
    onConfirmZipImport: () -> Unit,
    onDismissZipImport: () -> Unit,
    onRefreshLogs: () -> Unit,
    onCopyLogs: () -> Unit,
    latestRelease: ReleaseInfoDTO?,
    updateCheckBusy: Boolean,
    updateStatusText: String,
    updateDownloadFraction: Float?,
    updateDownloadDetail: String,
    downloadedApkPath: String?,
    needsInstallPermission: Boolean,
    onCheckUpdates: () -> Unit,
    onDownloadInstallUpdate: (ReleaseInfoDTO) -> Unit,
    onInstallDownloadedApk: () -> Unit,
    onClearSkippedUpdate: () -> Unit,
    onExportLogs: (mode: String) -> Unit,
    onClearLogs: () -> Unit,
    connectedControllers: List<ConnectedController> = emptyList(),
    inputProfiles: Map<String, AndroidInputProfile> = emptyMap(),
    editingInputProfileKey: String = GamepadSupport.DEFAULT_PROFILE_KEY,
    activeInputProfileMode: String = "",
    capturingInputAction: String? = null,
    testingControllerInput: Boolean = false,
    lastTestedInputText: String = "",
    onRefreshControllers: () -> Unit = {},
    onSelectInputProfile: (String) -> Unit = {},
    onToggleInputProfileLock: () -> Unit = {},
    onUpdateInputProfile: ((AndroidInputProfile) -> AndroidInputProfile) -> Unit = {},
    onResetInputProfile: () -> Unit = {},
    onStartNavCapture: (String) -> Unit = {},
    onCancelNavCapture: () -> Unit = {},
    onClearNavBinding: (String) -> Unit = {},
    onSetTestingControllerInput: (Boolean) -> Unit = {},
    onLogout: () -> Unit,
) {
    var tab by rememberSaveable { mutableIntStateOf(0) }
    var showLogout by remember { mutableStateOf(false) }
    var showExportLogDialog by remember { mutableStateOf(false) }
    var showExportRaZipDialog by remember { mutableStateOf(false) }
    var showResetSessionConfirm by remember { mutableStateOf(false) }
    var showNewConfigDialog by remember { mutableStateOf(false) }
    var showDeleteConfigConfirm by remember { mutableStateOf(false) }
    var raFilterQuery by rememberSaveable { mutableStateOf("") }
    var showRaFilter by rememberSaveable { mutableStateOf(false) }
    val isLandscape = LocalConfiguration.current.orientation == Configuration.ORIENTATION_LANDSCAPE
    val coroutineScope = rememberCoroutineScope()
    var newCoreName by remember { mutableStateOf("Mupen64Plus-Next") }
    var newFileKind by remember { mutableStateOf("opt") }
    val context = LocalContext.current
    val zipPickerLauncher = rememberLauncherForActivityResult(ActivityResultContracts.OpenDocument()) { uri ->
        if (uri != null) onPickZipUri(uri)
    }
    val selectedRaFile = raConfigFiles.firstOrNull { it.path == selectedRaConfigPath }
    val isEditorModified = raConfigEditorText != raConfigLoadedText

    if (showExportLogDialog) {
        Dialog(
            onDismissRequest = { showExportLogDialog = false },
            properties = DialogProperties(usePlatformDefaultWidth = false),
        ) {
            Surface(
                color = RommColors.Surface,
                shape = RoundedCornerShape(18.dp),
                modifier = Modifier
                    .fillMaxWidth(0.92f)
                    .widthIn(max = 520.dp),
            ) {
                Column(
                    modifier = Modifier
                        .fillMaxWidth()
                        .verticalScroll(rememberScrollState())
                        .padding(18.dp),
                    verticalArrangement = Arrangement.spacedBy(10.dp),
                ) {
                    Text("Export Log File", color = RommColors.TextPrimary, style = MaterialTheme.typography.titleMedium, fontWeight = FontWeight.Bold)
                    Text(
                        "Choose how much of romm-sync.log to save to Downloads (.txt):",
                        color = RommColors.TextMuted,
                        style = MaterialTheme.typography.bodySmall,
                    )
                    Button(
                        onClick = {
                            showExportLogDialog = false
                            onExportLogs("compact_ra")
                        },
                        contentPadding = PaddingValues(horizontal = 12.dp, vertical = 8.dp),
                        modifier = Modifier.fillMaxWidth().heightIn(min = 42.dp),
                    ) {
                        Text("Compact + RetroArch Config", maxLines = 1, softWrap = false, overflow = TextOverflow.Ellipsis)
                    }
                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp), modifier = Modifier.fillMaxWidth()) {
                        OutlinedButton(
                            onClick = {
                                showExportLogDialog = false
                                onExportLogs("compact")
                            },
                            contentPadding = PaddingValues(horizontal = 10.dp, vertical = 8.dp),
                            modifier = Modifier.weight(1f).heightIn(min = 42.dp),
                        ) {
                            Text("Compact (100 Lines)", fontSize = 12.sp, maxLines = 1, softWrap = false, overflow = TextOverflow.Ellipsis)
                        }
                        OutlinedButton(
                            onClick = {
                                showExportLogDialog = false
                                onExportLogs("full")
                            },
                            contentPadding = PaddingValues(horizontal = 10.dp, vertical = 8.dp),
                            modifier = Modifier.weight(1f).heightIn(min = 42.dp),
                        ) {
                            Text("Full Log", fontSize = 12.sp, maxLines = 1, softWrap = false, overflow = TextOverflow.Ellipsis)
                        }
                    }
                    Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.End) {
                        TextButton(onClick = { showExportLogDialog = false }) {
                            Text("Cancel", color = RommColors.TextMuted)
                        }
                    }
                }
            }
        }
    }

    if (showExportRaZipDialog) {
        Dialog(
            onDismissRequest = { showExportRaZipDialog = false },
            properties = DialogProperties(usePlatformDefaultWidth = false),
        ) {
            Surface(
                color = RommColors.Surface,
                shape = RoundedCornerShape(18.dp),
                modifier = Modifier
                    .fillMaxWidth(0.92f)
                    .widthIn(max = 520.dp),
            ) {
                Column(
                    modifier = Modifier
                        .fillMaxWidth()
                        .verticalScroll(rememberScrollState())
                        .padding(18.dp),
                    verticalArrangement = Arrangement.spacedBy(10.dp),
                ) {
                    Text("Export RetroArch Config (.zip)", color = RommColors.TextPrimary, style = MaterialTheme.typography.titleMedium, fontWeight = FontWeight.Bold)
                    Text(
                        "Pack your RetroArch settings to Downloads (.zip). Compatible with Import .zip (Auto Smart):",
                        color = RommColors.TextMuted,
                        style = MaterialTheme.typography.bodySmall,
                    )
                    Button(
                        onClick = {
                            showExportRaZipDialog = false
                            onExportRaZip("configs")
                        },
                        contentPadding = PaddingValues(horizontal = 12.dp, vertical = 8.dp),
                        modifier = Modifier.fillMaxWidth().heightIn(min = 42.dp),
                    ) {
                        Text("Configs & Overrides (Recommended)", maxLines = 1, softWrap = false, overflow = TextOverflow.Ellipsis)
                    }
                    OutlinedButton(
                        onClick = {
                            showExportRaZipDialog = false
                            onExportRaZip("configs_assets")
                        },
                        contentPadding = PaddingValues(horizontal = 12.dp, vertical = 8.dp),
                        modifier = Modifier.fillMaxWidth().heightIn(min = 42.dp),
                    ) {
                        Text("Configs + Remaps / Shaders / Overlays", fontSize = 12.sp, maxLines = 1, softWrap = false, overflow = TextOverflow.Ellipsis)
                    }
                    OutlinedButton(
                        onClick = {
                            showExportRaZipDialog = false
                            onExportRaZip("full")
                        },
                        contentPadding = PaddingValues(horizontal = 12.dp, vertical = 8.dp),
                        modifier = Modifier.fillMaxWidth().heightIn(min = 42.dp),
                    ) {
                        Text("Full Pack (+ BIOS)", fontSize = 12.sp, maxLines = 1, softWrap = false, overflow = TextOverflow.Ellipsis)
                    }
                    Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.End) {
                        TextButton(onClick = { showExportRaZipDialog = false }) {
                            Text("Cancel", color = RommColors.TextMuted)
                        }
                    }
                }
            }
        }
    }

    if (showResetSessionConfirm) {
        ConfirmDialog(
            title = "Reset Session Config?",
            message = "Regenerate retroarch-session.cfg back to RomM-Sync defaults? Your current file will be saved to .bak.",
            confirmText = "Reset Default",
            destructive = true,
            onConfirm = {
                showResetSessionConfirm = false
                onResetRaSessionConfig()
            },
            onDismiss = { showResetSessionConfirm = false },
        )
    }

    if (showLogout) {
        ConfirmDialog(
            title = "Sign Out?",
            message = "Sign out of ${config.serverUrl}? Local ROMs and saves will remain on this device.",
            confirmText = "Sign Out",
            destructive = true,
            onConfirm = {
                showLogout = false
                onLogout()
            },
            onDismiss = { showLogout = false },
        )
    }

    if (showDeleteConfigConfirm && selectedRaFile != null) {
        ConfirmDialog(
            title = "Delete Config File?",
            message = "Delete ${selectedRaFile.label} (and its .bak backup)?",
            confirmText = "Delete",
            destructive = true,
            onConfirm = {
                showDeleteConfigConfirm = false
                onDeleteRaConfig()
            },
            onDismiss = { showDeleteConfigConfirm = false },
        )
    }

    if (showNewConfigDialog) {
        val corePresets = listOf(
            "Mupen64Plus-Next",
            "mGBA",
            "Gambatte",
            "PCSX-ReARMed",
            "Snes9x",
            "FCEUmm",
            "Genesis Plus GX",
            "PPSSPP",
            "melonDS",
        )
        AlertDialog(
            onDismissRequest = { showNewConfigDialog = false },
            containerColor = RommColors.Surface,
            title = { Text("New RetroArch Config File", color = RommColors.TextPrimary, fontWeight = FontWeight.Bold) },
            text = {
                Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                    Text(
                        "Creates a file under /sdcard/RetroArch/config/<Core>/ so you can edit options directly.",
                        color = RommColors.TextMuted,
                        style = MaterialTheme.typography.bodySmall,
                    )
                    FlowRow(
                        horizontalArrangement = Arrangement.spacedBy(6.dp),
                        verticalArrangement = Arrangement.spacedBy(6.dp),
                    ) {
                        corePresets.forEach { preset ->
                            val active = newCoreName.equals(preset, ignoreCase = true)
                            if (active) {
                                Button(
                                    onClick = { newCoreName = preset },
                                    contentPadding = PaddingValues(horizontal = 10.dp, vertical = 4.dp),
                                    modifier = Modifier.heightIn(min = 34.dp),
                                ) { Text(preset, fontSize = 11.sp) }
                            } else {
                                OutlinedButton(
                                    onClick = { newCoreName = preset },
                                    contentPadding = PaddingValues(horizontal = 10.dp, vertical = 4.dp),
                                    modifier = Modifier.heightIn(min = 34.dp),
                                ) { Text(preset, fontSize = 11.sp) }
                            }
                        }
                    }
                    OutlinedTextField(
                        value = newCoreName,
                        onValueChange = { newCoreName = it },
                        label = { Text("Core Folder Name") },
                        singleLine = true,
                        modifier = Modifier.fillMaxWidth(),
                    )
                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp), modifier = Modifier.fillMaxWidth()) {
                        listOf("opt" to ".opt (Core Options)", "cfg" to ".cfg (Core Override)").forEach { (kind, lbl) ->
                            if (newFileKind == kind) {
                                Button(
                                    onClick = { newFileKind = kind },
                                    modifier = Modifier.weight(1f).heightIn(min = 40.dp),
                                    contentPadding = PaddingValues(horizontal = 8.dp, vertical = 6.dp),
                                ) { Text(lbl, fontSize = 11.sp, textAlign = TextAlign.Center) }
                            } else {
                                OutlinedButton(
                                    onClick = { newFileKind = kind },
                                    modifier = Modifier.weight(1f).heightIn(min = 40.dp),
                                    contentPadding = PaddingValues(horizontal = 8.dp, vertical = 6.dp),
                                ) { Text(lbl, fontSize = 11.sp, textAlign = TextAlign.Center) }
                            }
                        }
                    }
                }
            },
            confirmButton = {
                Button(
                    onClick = {
                        val name = newCoreName.trim()
                        if (name.isNotEmpty()) {
                            showNewConfigDialog = false
                            onCreateRaConfigFile(name, newFileKind)
                        }
                    },
                ) { Text("Create / Open") }
            },
            dismissButton = {
                TextButton(onClick = { showNewConfigDialog = false }) {
                    Text("Cancel", color = RommColors.TextMuted)
                }
            },
        )
    }

    if (zipImportPreview != null) {
        val modeOptions = listOf(
            "auto" to "Auto (Smart)",
            "ra_root" to "RetroArch Root",
            "ra_config" to "RetroArch Config",
            "bios" to "BIOS",
            "cores" to "Cores",
        )
        val sizeKb = (zipImportPreview.totalBytes + 1023L) / 1024L
        AlertDialog(
            onDismissRequest = onDismissZipImport,
            containerColor = RommColors.Surface,
            title = { Text("Import .zip Archive", color = RommColors.TextPrimary, fontWeight = FontWeight.Bold) },
            text = {
                Column(
                    verticalArrangement = Arrangement.spacedBy(8.dp),
                    modifier = Modifier.heightIn(max = 420.dp).verticalScroll(rememberScrollState()),
                ) {
                    Text(
                        "$pendingZipImportName • ${zipImportPreview.totalFiles} file(s) • ${sizeKb} KB" +
                            if (zipImportPreview.overwriteCount > 0) " • ${zipImportPreview.overwriteCount} overwrite (.bak)" else "",
                        color = RommColors.TextPrimary,
                        style = MaterialTheme.typography.bodySmall,
                        fontWeight = FontWeight.SemiBold,
                    )
                    Text("Target destination:", color = RommColors.TextMuted, style = MaterialTheme.typography.labelSmall)
                    FlowRow(
                        horizontalArrangement = Arrangement.spacedBy(6.dp),
                        verticalArrangement = Arrangement.spacedBy(6.dp),
                    ) {
                        modeOptions.forEach { (mode, lbl) ->
                            val selected = zipImportPreview.mode == mode
                            if (selected) {
                                Button(
                                    onClick = { onChangeZipImportMode(mode) },
                                    contentPadding = PaddingValues(horizontal = 10.dp, vertical = 4.dp),
                                    modifier = Modifier.heightIn(min = 34.dp),
                                ) { Text(lbl, fontSize = 11.sp) }
                            } else {
                                OutlinedButton(
                                    onClick = { onChangeZipImportMode(mode) },
                                    contentPadding = PaddingValues(horizontal = 10.dp, vertical = 4.dp),
                                    modifier = Modifier.heightIn(min = 34.dp),
                                ) { Text(lbl, fontSize = 11.sp) }
                            }
                        }
                    }
                    zipImportPreview.warnings.forEach { warn ->
                        Text("Note: $warn", color = RommColors.BadgeLocal, style = MaterialTheme.typography.bodySmall)
                    }
                    Column(
                        verticalArrangement = Arrangement.spacedBy(4.dp),
                        modifier = Modifier
                            .fillMaxWidth()
                            .clip(RoundedCornerShape(8.dp))
                            .background(RommColors.Background)
                            .padding(8.dp),
                    ) {
                        zipImportPreview.entries.take(30).forEach { entry ->
                            val tag = if (entry.willOverwrite) " [OVERWRITE]" else ""
                            Text(
                                "${entry.zipName}$tag\n→ ${entry.destPath}",
                                fontFamily = FontFamily.Monospace,
                                fontSize = 10.sp,
                                lineHeight = 13.sp,
                                color = if (entry.willOverwrite) RommColors.BadgeLocal else RommColors.TextMuted,
                            )
                        }
                        if (zipImportPreview.entries.size > 30) {
                            Text(
                                "... and ${zipImportPreview.entries.size - 30} more file(s)",
                                fontSize = 11.sp,
                                color = RommColors.TextMuted,
                            )
                        }
                    }
                }
            },
            confirmButton = {
                Button(onClick = onConfirmZipImport) { Text("Import Now") }
            },
            dismissButton = {
                TextButton(onClick = onDismissZipImport) {
                    Text("Cancel", color = RommColors.TextMuted)
                }
            },
        )
    }

    Box(modifier = Modifier.fillMaxSize()) {
    Column(modifier = Modifier.fillMaxSize()) {
        ScrollableTabRow(selectedTabIndex = tab, containerColor = RommColors.Surface, edgePadding = 8.dp) {
            listOf("Sync", "Play & BIOS", "RetroArch Config", "Display & Input", "Update", "Account & Logs").forEachIndexed { idx, title ->
                Tab(selected = tab == idx, onClick = { tab = idx }, text = { Text(title) })
            }
        }

        LazyColumn(
            modifier = Modifier.fillMaxSize(),
            contentPadding = PaddingValues(14.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            when (tab) {
                0 -> {
                    item {
                        SwitchRow("Auto-Sync on App Start", "Refresh catalog, BIOS, and saves when the app opens", config.autoSyncOnStartup) {
                            onUpdateConfig(ConfigPatchDTO(autoSyncOnStartup = it))
                        }
                    }
                    item {
                        SwitchRow("Auto-Sync on Play", "Sync before launch, live during play, and after exit", config.autoSyncOnPlay) {
                            onUpdateConfig(ConfigPatchDTO(autoSyncOnPlay = it))
                        }
                    }
                    item {
                        SwitchRow("Auto-Sync on Reconnect", "Upload queued saves when back online", config.autoSyncOnReconnect) {
                            onUpdateConfig(ConfigPatchDTO(autoSyncOnReconnect = it))
                        }
                    }
                    item {
                        ChoiceRow(
                            title = "Conflict Policy",
                            current = config.syncPolicy,
                            options = listOf("newest_wins" to "Newest", "manual" to "Manual"),
                            onSelect = { onUpdateConfig(ConfigPatchDTO(syncPolicy = it)) },
                        )
                    }
                    item {
                        ChoiceRow(
                            title = "Save Mode",
                            current = config.saveMode,
                            options = listOf("both" to "Save + State", "srm_only" to "SRM Only"),
                            onSelect = { onUpdateConfig(ConfigPatchDTO(saveMode = it)) },
                        )
                    }
                    item {
                        SwitchRow("Extract Archives", "Auto-extract .zip/.7z ROMs (except Arcade)", config.extractArchives) {
                            onUpdateConfig(ConfigPatchDTO(extractArchives = it))
                        }
                    }
                }
                1 -> {
                    item {
                        Card(modifier = Modifier.fillMaxWidth(), colors = CardDefaults.cardColors(containerColor = RommColors.Surface)) {
                            Column(Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                                Text("Required Cores by Platform (${requiredCores.size})", color = RommColors.TextPrimary, fontWeight = FontWeight.Bold)
                                Text(
                                    "Android blocks other apps from writing directly into RetroArch's private cores folder.\n• Fastest: Open RetroArch → Online Updater → Update Installed Cores\n• Or download .so here → RomM-Sync/cores/ → RetroArch → Load Core → Install or Restore a Core\n• Tap Sync Cores to scan RetroArch's installed cores directly (RetroArch will flash briefly for ~1s).",
                                    color = RommColors.TextMuted,
                                    style = MaterialTheme.typography.bodySmall,
                                )
                                if (requiredCores.isEmpty()) {
                                    Text(
                                        "No platforms synced yet. Tap Sync (top right) to refresh your RomM platforms.",
                                        color = RommColors.BadgeLocal,
                                        style = MaterialTheme.typography.bodySmall,
                                    )
                                }
                                Row(horizontalArrangement = Arrangement.spacedBy(8.dp), modifier = Modifier.fillMaxWidth()) {
                                    Button(
                                        onClick = onSyncRequiredCores,
                                        contentPadding = PaddingValues(horizontal = 10.dp, vertical = 8.dp),
                                        modifier = Modifier.weight(1f).heightIn(min = 42.dp),
                                    ) { Text("Sync Cores", maxLines = 1, softWrap = false) }
                                    OutlinedButton(
                                        onClick = onDownloadAllAndroidCores,
                                        enabled = requiredCores.isNotEmpty(),
                                        contentPadding = PaddingValues(horizontal = 10.dp, vertical = 8.dp),
                                        modifier = Modifier.weight(1f).heightIn(min = 42.dp),
                                    ) { Text("Download All .so", maxLines = 1, softWrap = false) }
                                }
                                if (selectedRetroArchPkg.isNotBlank()) {
                                    OutlinedButton(
                                        onClick = onOpenRetroArch,
                                        contentPadding = PaddingValues(horizontal = 10.dp, vertical = 8.dp),
                                        modifier = Modifier.fillMaxWidth().heightIn(min = 42.dp),
                                    ) { Text("Open RetroArch", maxLines = 1, softWrap = false) }
                                }
                            }
                        }
                    }
                    items(requiredCores) { rc ->
                        Card(modifier = Modifier.fillMaxWidth(), colors = CardDefaults.cardColors(containerColor = RommColors.Surface)) {
                            Column(Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 8.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                                Row(
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                                    modifier = Modifier.fillMaxWidth(),
                                ) {
                                    val verTag = if (rc.localVersion.isNotBlank()) {
                                        val v = if (rc.localVersion.startsWith("v", ignoreCase = true)) rc.localVersion else "v${rc.localVersion}"
                                        " · $v"
                                    } else {
                                        ""
                                    }
                                    Text(
                                        "${rc.displayName.ifBlank { rc.coreName }}$verTag",
                                        color = RommColors.TextPrimary,
                                        fontWeight = FontWeight.SemiBold,
                                        maxLines = 1,
                                        overflow = TextOverflow.Ellipsis,
                                        modifier = Modifier.weight(1f),
                                    )
                                    SyncBadgePill(
                                        rc.status.ifBlank {
                                            when {
                                                rc.inRetroArch -> "IN RETROARCH"
                                                rc.downloaded -> "DOWNLOADED"
                                                else -> "SERVER"
                                            }
                                        }
                                    )
                                }
                                Row(
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                                    modifier = Modifier.fillMaxWidth(),
                                ) {
                                    FlowRow(
                                        horizontalArrangement = Arrangement.spacedBy(4.dp),
                                        verticalArrangement = Arrangement.spacedBy(3.dp),
                                        itemVerticalAlignment = Alignment.CenterVertically,
                                        modifier = Modifier.weight(1f),
                                    ) {
                                        rc.platforms.forEach { pName ->
                                            PlatformBadgePill(pName.uppercase(), platformName = pName)
                                        }
                                        Text(
                                            rc.soFileName,
                                            color = RommColors.TextMuted,
                                            style = MaterialTheme.typography.labelSmall,
                                            maxLines = 1,
                                            overflow = TextOverflow.Ellipsis,
                                        )
                                    }
                                    OutlinedButton(
                                        onClick = { onDownloadAndroidCore(rc.coreName) },
                                        contentPadding = PaddingValues(horizontal = 10.dp, vertical = 4.dp),
                                        modifier = Modifier.heightIn(min = 32.dp),
                                    ) {
                                        Text(
                                            if (rc.downloaded) "Re-download" else "Download",
                                            style = MaterialTheme.typography.labelSmall,
                                            maxLines = 1,
                                            softWrap = false,
                                        )
                                    }
                                }
                            }
                        }
                    }
                    item {
                        ChoiceRow(
                            title = "Play Button Mode",
                            current = config.playButtonMode,
                            options = listOf(
                                "save" to "Battery Save",
                                "latest_state_all" to "Latest State (All)",
                                "latest_state_local" to "Latest State (Local)",
                            ),
                            onSelect = { onUpdateConfig(ConfigPatchDTO(playButtonMode = it)) },
                        )
                    }
                    item {
                        ChoiceRow(
                            title = "BIOS Compatibility",
                            current = config.biosCompatMode,
                            options = listOf("hle" to "HLE Default", "official" to "Official BIOS"),
                            onSelect = { onUpdateConfig(ConfigPatchDTO(biosCompatMode = it)) },
                        )
                    }
                    item {
                        ChoiceRow(
                            title = "BIOS Auto-Sync",
                            current = config.biosSyncMode,
                            options = listOf("2way" to "2-Way Smart", "download" to "Download Only", "off" to "Off"),
                            onSelect = { onUpdateConfig(ConfigPatchDTO(biosSyncMode = it)) },
                        )
                    }
                    if (installedRetroArch.isNotEmpty()) {
                        item {
                            ChoiceRow(
                                title = "RetroArch App",
                                current = selectedRetroArchPkg,
                                options = installedRetroArch.map { it.packageName to "${it.label} (${it.versionName})" },
                                onSelect = onSelectRetroArchPkg,
                            )
                        }
                    }
                    item {
                        SwitchRow(
                            "Auto-Close RetroArch on Leave (Anti-Black-Screen)",
                            "Passes QUITFOCUS so RetroArch exits cleanly when leaving a game, preventing stale black screens on relaunch.",
                            forceCleanRetroArchExit,
                            onSetForceCleanRetroArchExit,
                        )
                    }
                    item {
                        SwitchRow(
                            "Custom Session Config (Experimental)",
                            "Keep OFF (default): Android RetroArch may black-screen with custom CONFIGFILE. Saves/states/BIOS mirror automatically via /sdcard/RetroArch.",
                            manageRetroArchConfig,
                            onSetManageRetroArchConfig,
                        )
                    }
                    item {
                        ChoiceRow(
                            title = "RetroArch Menu Scale",
                            current = raMenuScale,
                            options = listOf(
                                "" to "Auto",
                                "0.750000" to "0.75x",
                                "1.000000" to "1.0x",
                                "1.250000" to "1.25x",
                                "1.500000" to "1.5x",
                            ),
                            onSelect = onSetRaMenuScale,
                        )
                    }
                    item {
                        Button(
                            onClick = onSmartSyncAllBios,
                            contentPadding = PaddingValues(horizontal = 10.dp, vertical = 8.dp),
                            modifier = Modifier.fillMaxWidth().heightIn(min = 44.dp),
                        ) {
                            Text("Smart Sync All BIOS", maxLines = 2, textAlign = TextAlign.Center)
                        }
                    }
                    items(biosEntries) { (b, raw) ->
                        Card(modifier = Modifier.fillMaxWidth(), colors = CardDefaults.cardColors(containerColor = RommColors.Surface)) {
                            Column(Modifier.padding(10.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                                Row(
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                                    modifier = Modifier.fillMaxWidth(),
                                ) {
                                    if (b.platformName.isNotBlank() || b.platformDir.isNotBlank()) {
                                        PlatformBadgePill(
                                            b.platformName.ifBlank { b.platformDir }.uppercase(),
                                            platformDir = b.platformDir,
                                            platformSlug = b.platformDir,
                                            platformName = b.platformName,
                                        )
                                    }
                                    Text(b.fileName, color = RommColors.TextPrimary, fontWeight = FontWeight.SemiBold, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f))
                                    SyncBadgePill(b.status)
                                }
                                FlowRow(
                                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                                    verticalArrangement = Arrangement.spacedBy(6.dp),
                                ) {
                                    if (b.hasServer) {
                                        OutlinedButton(
                                            onClick = { onSyncSingleBios(raw) },
                                            contentPadding = PaddingValues(horizontal = 10.dp, vertical = 6.dp),
                                            modifier = Modifier.heightIn(min = 36.dp),
                                        ) {
                                            Text("Pull", style = MaterialTheme.typography.labelSmall, maxLines = 1, softWrap = false)
                                        }
                                    }
                                    if (b.hasLocal) {
                                        OutlinedButton(
                                            onClick = { onUploadSingleBios(raw) },
                                            contentPadding = PaddingValues(horizontal = 10.dp, vertical = 6.dp),
                                            modifier = Modifier.heightIn(min = 36.dp),
                                        ) {
                                            Text("Push", style = MaterialTheme.typography.labelSmall, maxLines = 1, softWrap = false)
                                        }
                                        OutlinedButton(
                                            onClick = { onDeleteLocalBios(raw) },
                                            colors = ButtonDefaults.outlinedButtonColors(contentColor = RommColors.BadgeConflict),
                                            contentPadding = PaddingValues(horizontal = 10.dp, vertical = 6.dp),
                                            modifier = Modifier.heightIn(min = 36.dp),
                                        ) { Text("Del", style = MaterialTheme.typography.labelSmall, maxLines = 1, softWrap = false) }
                                    }
                                }
                            }
                        }
                    }
                }
                2 -> {
                    item {
                        Card(modifier = Modifier.fillMaxWidth(), colors = CardDefaults.cardColors(containerColor = RommColors.Surface)) {
                            Column(Modifier.fillMaxWidth().padding(14.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                                Text("One-Click Save Setup", color = RommColors.TextPrimary, fontWeight = FontWeight.Bold)
                                Text(
                                    "Applies recommended save, state, BIOS & log settings to user-overrides.cfg and enables Custom Session Config automatically.",
                                    color = RommColors.TextMuted,
                                    style = MaterialTheme.typography.bodySmall,
                                )
                                Row(horizontalArrangement = Arrangement.spacedBy(8.dp), modifier = Modifier.fillMaxWidth()) {
                                    Button(
                                        onClick = onApplyRecommendedSaveConfig,
                                        contentPadding = PaddingValues(horizontal = 10.dp, vertical = 8.dp),
                                        modifier = Modifier.weight(1f).heightIn(min = 42.dp),
                                    ) {
                                        Text("Apply Save Config", maxLines = 1, softWrap = false, overflow = TextOverflow.Ellipsis)
                                    }
                                    if (selectedRetroArchPkg.isNotBlank()) {
                                        OutlinedButton(
                                            onClick = onOpenRetroArch,
                                            contentPadding = PaddingValues(horizontal = 10.dp, vertical = 8.dp),
                                            modifier = Modifier.heightIn(min = 42.dp),
                                        ) {
                                            Text("Open RetroArch", maxLines = 1, softWrap = false)
                                        }
                                    }
                                }
                            }
                        }
                    }
                    item {
                        Card(modifier = Modifier.fillMaxWidth(), colors = CardDefaults.cardColors(containerColor = RommColors.Surface)) {
                            Column(Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                                Text("RetroArch Config & Fix Pack Import", color = RommColors.TextPrimary, fontWeight = FontWeight.Bold)
                                if (!manageRetroArchConfig) {
                                    Row(
                                        modifier = Modifier
                                            .fillMaxWidth()
                                            .clip(RoundedCornerShape(8.dp))
                                            .background(RommColors.BadgeLocal.copy(alpha = 0.16f))
                                            .padding(horizontal = 10.dp, vertical = 8.dp),
                                        verticalAlignment = Alignment.CenterVertically,
                                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                                    ) {
                                        Text(
                                            "Custom Session Config is OFF — RetroArch will ignore user-overrides.cfg and retroarch-session.cfg.",
                                            color = RommColors.BadgeLocal,
                                            style = MaterialTheme.typography.labelSmall,
                                            modifier = Modifier.weight(1f),
                                        )
                                        Button(
                                            onClick = { onSetManageRetroArchConfig(true) },
                                            contentPadding = PaddingValues(horizontal = 10.dp, vertical = 4.dp),
                                            modifier = Modifier.heightIn(min = 32.dp),
                                        ) {
                                            Text("Enable", style = MaterialTheme.typography.labelSmall, maxLines = 1, softWrap = false)
                                        }
                                    }
                                }
                                Text(
                                    "Edit RetroArch core options (.opt), per-core/per-game overrides (.cfg), or RomM-Sync's user-overrides.cfg directly. You can also import a .zip fix pack (configs, shaders, overlays, BIOS, or .so cores).",
                                    color = RommColors.TextMuted,
                                    style = MaterialTheme.typography.bodySmall,
                                )
                                FlowRow(
                                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                                    verticalArrangement = Arrangement.spacedBy(8.dp),
                                    modifier = Modifier.fillMaxWidth(),
                                ) {
                                    Button(
                                        onClick = {
                                            zipPickerLauncher.launch(
                                                arrayOf("application/zip", "application/x-zip-compressed", "application/octet-stream", "*/*"),
                                            )
                                        },
                                        contentPadding = PaddingValues(horizontal = 10.dp, vertical = 8.dp),
                                        modifier = Modifier.heightIn(min = 42.dp),
                                    ) { Text("Import", maxLines = 1, softWrap = false) }
                                    OutlinedButton(
                                        onClick = { showExportRaZipDialog = true },
                                        contentPadding = PaddingValues(horizontal = 10.dp, vertical = 8.dp),
                                        modifier = Modifier.heightIn(min = 42.dp),
                                    ) { Text("Export", maxLines = 1, softWrap = false) }
                                    OutlinedButton(
                                        onClick = { showNewConfigDialog = true },
                                        contentPadding = PaddingValues(horizontal = 10.dp, vertical = 8.dp),
                                        modifier = Modifier.heightIn(min = 42.dp),
                                    ) { Text("New File", maxLines = 1, softWrap = false) }
                                    OutlinedButton(
                                        onClick = onRefreshRaConfigs,
                                        contentPadding = PaddingValues(horizontal = 10.dp, vertical = 8.dp),
                                        modifier = Modifier.heightIn(min = 42.dp),
                                    ) { Text("Refresh", maxLines = 1, softWrap = false) }
                                }
                            }
                        }
                    }
                    item {
                        Card(modifier = Modifier.fillMaxWidth(), colors = CardDefaults.cardColors(containerColor = RommColors.Surface)) {
                            Column(Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                                Text("Config Files (${raConfigFiles.size})", color = RommColors.TextPrimary, fontWeight = FontWeight.SemiBold)
                                if (raConfigFiles.isEmpty()) {
                                    Text("No RetroArch config files found yet. Tap + New File or Import .zip.", color = RommColors.TextMuted, style = MaterialTheme.typography.bodySmall)
                                } else {
                                    FlowRow(
                                        horizontalArrangement = Arrangement.spacedBy(6.dp),
                                        verticalArrangement = Arrangement.spacedBy(6.dp),
                                        modifier = Modifier.fillMaxWidth(),
                                    ) {
                                        raConfigFiles.forEach { f ->
                                            val selected = f.path == selectedRaConfigPath
                                            val suffix = when {
                                                f.readOnly -> " (RO)"
                                                !f.exists -> " (new)"
                                                else -> ""
                                            }
                                            if (selected) {
                                                Button(
                                                    onClick = { onSelectRaConfigFile(f.path) },
                                                    contentPadding = PaddingValues(horizontal = 10.dp, vertical = 6.dp),
                                                    modifier = Modifier.heightIn(min = 38.dp),
                                                ) { Text("${f.label}$suffix", fontSize = 11.sp, maxLines = 1, overflow = TextOverflow.Ellipsis) }
                                            } else {
                                                OutlinedButton(
                                                    onClick = { onSelectRaConfigFile(f.path) },
                                                    contentPadding = PaddingValues(horizontal = 10.dp, vertical = 6.dp),
                                                    modifier = Modifier.heightIn(min = 38.dp),
                                                ) { Text("${f.label}$suffix", fontSize = 11.sp, maxLines = 1, overflow = TextOverflow.Ellipsis) }
                                            }
                                        }
                                    }
                                }
                            }
                        }
                    }
                    if (selectedRaFile != null) {
                        item {
                            Card(modifier = Modifier.fillMaxWidth(), colors = CardDefaults.cardColors(containerColor = RommColors.Surface)) {
                                Column(Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                                    Row(
                                        verticalAlignment = Alignment.CenterVertically,
                                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                                        modifier = Modifier.fillMaxWidth(),
                                    ) {
                                        Column(Modifier.weight(1f)) {
                                            Text(selectedRaFile.label, color = RommColors.TextPrimary, fontWeight = FontWeight.SemiBold)
                                            Text(selectedRaFile.path, color = RommColors.TextMuted, fontSize = 10.sp, fontFamily = FontFamily.Monospace)
                                        }
                                        if (selectedRaFile.readOnly) {
                                            SyncBadgePill("READ-ONLY")
                                        } else if (isEditorModified) {
                                            SyncBadgePill("UNSAVED")
                                        }
                                    }
                                    if (selectedRaFile.category == "session_cfg") {
                                        Text(
                                            "Edits persist across game launches; only per-platform paths & savestate_auto_load update automatically.",
                                            color = RommColors.TextMuted,
                                            style = MaterialTheme.typography.bodySmall,
                                        )
                                    }

                                    Row(
                                        modifier = Modifier.fillMaxWidth(),
                                        verticalAlignment = Alignment.CenterVertically,
                                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                                    ) {
                                        OutlinedButton(
                                            onClick = { showRaFilter = !showRaFilter },
                                            contentPadding = PaddingValues(horizontal = 10.dp, vertical = 6.dp),
                                            modifier = Modifier.heightIn(min = 36.dp),
                                        ) {
                                            Icon(Icons.Default.FilterList, contentDescription = "Filter", modifier = Modifier.size(16.dp))
                                            Spacer(Modifier.width(4.dp))
                                            Text(
                                                if (raFilterQuery.isNotBlank()) "Filter: $raFilterQuery" else "Filter Key",
                                                maxLines = 1,
                                                softWrap = false,
                                                overflow = TextOverflow.Ellipsis,
                                            )
                                        }
                                        if (raFilterQuery.isNotBlank()) {
                                            TextButton(onClick = {
                                                raFilterQuery = ""
                                                showRaFilter = false
                                            }) {
                                                Text("Clear", color = RommColors.TextMuted)
                                            }
                                        }
                                    }
                                    if (showRaFilter || raFilterQuery.isNotBlank()) {
                                        OutlinedTextField(
                                            value = raFilterQuery,
                                            onValueChange = { raFilterQuery = it },
                                            label = { Text("Find / Filter key") },
                                            singleLine = true,
                                            trailingIcon = {
                                                IconButton(onClick = {
                                                    raFilterQuery = ""
                                                    showRaFilter = false
                                                }) {
                                                    Icon(Icons.Default.Close, contentDescription = "Close filter")
                                                }
                                            },
                                            modifier = Modifier.fillMaxWidth(),
                                        )
                                    }

                                    val q = raFilterQuery.trim()
                                    if (q.isNotEmpty()) {
                                        val matchingLines = raConfigEditorText.lines().mapIndexedNotNull { idx, line ->
                                            if (line.contains(q, ignoreCase = true)) "${idx + 1}: $line" else null
                                        }
                                        SelectionContainer {
                                            Text(
                                                text = if (matchingLines.isEmpty()) "No matching lines for \"$q\"." else matchingLines.take(30).joinToString("\n"),
                                                fontFamily = FontFamily.Monospace,
                                                fontSize = 11.sp,
                                                color = RommColors.TextMuted,
                                                modifier = Modifier
                                                    .fillMaxWidth()
                                                    .clip(RoundedCornerShape(8.dp))
                                                    .background(RommColors.Background)
                                                    .horizontalScroll(rememberScrollState())
                                                    .padding(8.dp),
                                            )
                                        }
                                    }

                                    OutlinedTextField(
                                        value = raConfigEditorText,
                                        onValueChange = { if (!selectedRaFile.readOnly) onEditRaConfigText(it) },
                                        readOnly = selectedRaFile.readOnly,
                                        textStyle = TextStyle(
                                            fontFamily = FontFamily.Monospace,
                                            fontSize = 12.sp,
                                            lineHeight = 16.sp,
                                            color = RommColors.TextPrimary,
                                        ),
                                        minLines = 10,
                                        maxLines = 22,
                                        modifier = Modifier.fillMaxWidth(),
                                    )

                                    FlowRow(
                                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                                        verticalArrangement = Arrangement.spacedBy(8.dp),
                                        modifier = Modifier.fillMaxWidth(),
                                    ) {
                                        if (!selectedRaFile.readOnly) {
                                            Button(
                                                onClick = onSaveRaConfig,
                                                contentPadding = PaddingValues(horizontal = 14.dp, vertical = 8.dp),
                                                modifier = Modifier.heightIn(min = 42.dp),
                                            ) { Text("Save") }
                                        }
                                        OutlinedButton(
                                            onClick = { onSelectRaConfigFile(selectedRaFile.path) },
                                            contentPadding = PaddingValues(horizontal = 12.dp, vertical = 8.dp),
                                            modifier = Modifier.heightIn(min = 42.dp),
                                        ) { Text("Reload") }
                                        if (selectedRaFile.hasBackup && !selectedRaFile.readOnly) {
                                            OutlinedButton(
                                                onClick = onRestoreRaConfigBackup,
                                                contentPadding = PaddingValues(horizontal = 12.dp, vertical = 8.dp),
                                                modifier = Modifier.heightIn(min = 42.dp),
                                            ) { Text("Restore .bak") }
                                        }
                                        if (selectedRaFile.category == "session_cfg") {
                                            OutlinedButton(
                                                onClick = { showResetSessionConfirm = true },
                                                contentPadding = PaddingValues(horizontal = 12.dp, vertical = 8.dp),
                                                modifier = Modifier.heightIn(min = 42.dp),
                                            ) { Text("Reset Default", maxLines = 1, softWrap = false) }
                                        }
                                        if (selectedRaFile.exists && !selectedRaFile.readOnly && selectedRaFile.category != "shared_cfg" && selectedRaFile.category != "session_cfg") {
                                            OutlinedButton(
                                                onClick = { showDeleteConfigConfirm = true },
                                                colors = ButtonDefaults.outlinedButtonColors(contentColor = RommColors.BadgeConflict),
                                                contentPadding = PaddingValues(horizontal = 12.dp, vertical = 8.dp),
                                                modifier = Modifier.heightIn(min = 42.dp),
                                            ) { Text("Delete") }
                                        }
                                    }
                                }
                            }
                        }
                    }
                }
                3 -> {
                    val activeProf = inputProfiles[editingInputProfileKey]
                        ?: AndroidInputProfile(buttonLayout = config.buttonLayout.ifBlank { "auto" })
                    val resolvedLayout = GamepadSupport.resolvedLayout(activeProf, connectedControllers, config.buttonLayout)
                    val profileChoices = buildList {
                        add(GamepadSupport.DEFAULT_PROFILE_KEY)
                        connectedControllers.forEach { if (!contains(it.name)) add(it.name) }
                        inputProfiles.keys.forEach { if (!contains(it)) add(it) }
                    }
                    item {
                        ChoiceRow(
                            title = "Home Layout",
                            current = config.homeLayout,
                            options = listOf("grid" to "Grid", "list" to "List"),
                            onSelect = { onUpdateConfig(ConfigPatchDTO(homeLayout = it)) },
                        )
                    }
                    item {
                        ChoiceRow(
                            title = "Gamepad Button Layout",
                            current = activeProf.buttonLayout,
                            options = listOf("auto" to "Auto", "xbox" to "Xbox (A)", "nintendo" to "Nintendo (B)"),
                            onSelect = { chosen ->
                                onUpdateConfig(ConfigPatchDTO(buttonLayout = chosen))
                                onUpdateInputProfile { it.copy(buttonLayout = chosen) }
                            },
                        )
                    }
                    item {
                        SwitchRow("Show Clock in Header", "Display live time on top bar", config.showHeaderClock) {
                            onUpdateConfig(ConfigPatchDTO(showHeaderClock = it))
                        }
                    }
                    item {
                        SwitchRow("Show Battery in Header", "Display battery level on top bar", config.showHeaderBattery) {
                            onUpdateConfig(ConfigPatchDTO(showHeaderBattery = it))
                        }
                    }
                    item {
                        Card(
                            modifier = Modifier.fillMaxWidth(),
                            colors = CardDefaults.cardColors(containerColor = RommColors.Surface),
                        ) {
                            Column(Modifier.fillMaxWidth().padding(14.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                                Row(
                                    modifier = Modifier.fillMaxWidth(),
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.SpaceBetween,
                                ) {
                                    Text("Connected Controllers", color = RommColors.TextPrimary, style = MaterialTheme.typography.titleSmall, fontWeight = FontWeight.Bold)
                                    OutlinedButton(onClick = onRefreshControllers, modifier = Modifier.heightIn(min = 34.dp), contentPadding = PaddingValues(horizontal = 12.dp, vertical = 4.dp)) {
                                        Text("Refresh", fontSize = 12.sp)
                                    }
                                }
                                if (connectedControllers.isEmpty()) {
                                    Text("No gamepad detected. Connect via Bluetooth or USB and tap Refresh.", color = RommColors.TextMuted, style = MaterialTheme.typography.bodySmall)
                                } else {
                                    connectedControllers.forEach { pad ->
                                        Row(
                                            modifier = Modifier
                                                .fillMaxWidth()
                                                .clip(RoundedCornerShape(8.dp))
                                                .background(RommColors.Background)
                                                .padding(horizontal = 10.dp, vertical = 8.dp),
                                            verticalAlignment = Alignment.CenterVertically,
                                            horizontalArrangement = Arrangement.SpaceBetween,
                                        ) {
                                            Column(modifier = Modifier.weight(1f)) {
                                                Text(pad.name, color = RommColors.TextPrimary, style = MaterialTheme.typography.bodySmall, fontWeight = FontWeight.SemiBold)
                                                if (pad.vidPidHex.isNotBlank()) {
                                                    Text("VID:PID ${pad.vidPidHex}", color = RommColors.TextMuted, style = MaterialTheme.typography.labelSmall)
                                                }
                                            }
                                            SyncBadgePill(if (pad.isExternal) "EXTERNAL" else "BUILT-IN")
                                        }
                                    }
                                }
                            }
                        }
                    }
                    item {
                        Card(
                            modifier = Modifier.fillMaxWidth(),
                            colors = CardDefaults.cardColors(containerColor = RommColors.Surface),
                        ) {
                            Column(Modifier.fillMaxWidth().padding(14.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                                Row(
                                    modifier = Modifier.fillMaxWidth(),
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.SpaceBetween,
                                ) {
                                    Text("Controller Profile", color = RommColors.TextPrimary, style = MaterialTheme.typography.titleSmall, fontWeight = FontWeight.Bold)
                                    SyncBadgePill(if (activeInputProfileMode.isBlank()) "AUTO-MATCH" else "LOCKED")
                                }
                                FlowRow(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                                    profileChoices.forEach { key ->
                                        val selected = key == editingInputProfileKey
                                        if (selected) {
                                            Button(onClick = { onSelectInputProfile(key) }, modifier = Modifier.heightIn(min = 34.dp), contentPadding = PaddingValues(horizontal = 12.dp, vertical = 4.dp)) {
                                                Text(key, fontSize = 12.sp)
                                            }
                                        } else {
                                            OutlinedButton(onClick = { onSelectInputProfile(key) }, modifier = Modifier.heightIn(min = 34.dp), contentPadding = PaddingValues(horizontal = 12.dp, vertical = 4.dp)) {
                                                Text(key, fontSize = 12.sp)
                                            }
                                        }
                                    }
                                }
                                val ovSummary = GamepadSupport.summarizeOverrides(activeProf, resolvedLayout)
                                val ovSub = if (activeProf.overrideInGame) {
                                    "ON — $ovSummary"
                                } else {
                                    "OFF — lets RetroArch autoconfig handle games cleanly"
                                }
                                SwitchRow(
                                    "Override In-Game Controls",
                                    ovSub,
                                    activeProf.overrideInGame,
                                ) { checked ->
                                    onUpdateInputProfile { it.copy(overrideInGame = checked) }
                                }
                                if (activeProf.overrideInGame) {
                                    Text("D-Pad Mode", color = RommColors.TextMuted, style = MaterialTheme.typography.labelSmall)
                                    FlowRow(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                                        listOf("hat" to "Hat (Default)", "keys" to "KeyEvent (19-22)", "analog_left" to "Left Stick").forEach { (dm, label) ->
                                            if (activeProf.dpadMode == dm) {
                                                Button(onClick = { onUpdateInputProfile { it.copy(dpadMode = dm) } }, modifier = Modifier.heightIn(min = 32.dp), contentPadding = PaddingValues(horizontal = 10.dp, vertical = 2.dp)) {
                                                    Text(label, fontSize = 11.sp)
                                                }
                                            } else {
                                                OutlinedButton(onClick = { onUpdateInputProfile { it.copy(dpadMode = dm) } }, modifier = Modifier.heightIn(min = 32.dp), contentPadding = PaddingValues(horizontal = 10.dp, vertical = 2.dp)) {
                                                    Text(label, fontSize = 11.sp)
                                                }
                                            }
                                        }
                                    }
                                }
                                FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                                    OutlinedButton(onClick = onToggleInputProfileLock, modifier = Modifier.heightIn(min = 36.dp)) {
                                        Text(if (activeInputProfileMode.isBlank()) "Lock Profile" else "Use Auto-Match", fontSize = 12.sp)
                                    }
                                    Button(onClick = { onSetTestingControllerInput(true) }, modifier = Modifier.heightIn(min = 36.dp)) {
                                        Text("Test Input", fontSize = 12.sp)
                                    }
                                    OutlinedButton(onClick = onResetInputProfile, modifier = Modifier.heightIn(min = 36.dp)) {
                                        Text("Reset", fontSize = 12.sp)
                                    }
                                }
                            }
                        }
                    }
                    item {
                        Card(
                            modifier = Modifier.fillMaxWidth(),
                            colors = CardDefaults.cardColors(containerColor = RommColors.Surface),
                        ) {
                            Column(Modifier.fillMaxWidth().padding(14.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                                Text("UI Navigation Map ($editingInputProfileKey)", color = RommColors.TextPrimary, style = MaterialTheme.typography.titleSmall, fontWeight = FontWeight.Bold)
                                Text(
                                    "Controls RomM-Sync menus only. Clear a button before assigning it to another action.",
                                    color = RommColors.TextMuted,
                                    style = MaterialTheme.typography.labelSmall,
                                )
                                GamepadSupport.navActionSpecs.forEach { spec ->
                                    val bound = activeProf.navMap[spec.key]
                                    val effCode = GamepadSupport.effectiveKeyCodeForAction(activeProf, spec.key, resolvedLayout)
                                    val statusText = when {
                                        bound == GamepadSupport.CLEARED_KEYCODE -> "Cleared"
                                        bound != null -> GamepadSupport.keyCodeLabel(bound)
                                        else -> "${GamepadSupport.keyCodeLabel(effCode)} (Auto)"
                                    }
                                    val statusColor = when {
                                        bound == GamepadSupport.CLEARED_KEYCODE -> RommColors.BadgeLocal
                                        bound != null -> RommColors.Primary
                                        else -> RommColors.TextMuted
                                    }
                                    Row(
                                        modifier = Modifier
                                            .fillMaxWidth()
                                            .clip(RoundedCornerShape(8.dp))
                                            .background(RommColors.Background)
                                            .padding(horizontal = 10.dp, vertical = 6.dp),
                                        verticalAlignment = Alignment.CenterVertically,
                                        horizontalArrangement = Arrangement.SpaceBetween,
                                    ) {
                                        Column(modifier = Modifier.weight(1f)) {
                                            Text(spec.label, color = RommColors.TextPrimary, style = MaterialTheme.typography.bodySmall, fontWeight = FontWeight.Medium)
                                            Text(statusText, color = statusColor, style = MaterialTheme.typography.labelSmall)
                                        }
                                        Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                                            OutlinedButton(
                                                onClick = { onStartNavCapture(spec.key) },
                                                modifier = Modifier.heightIn(min = 32.dp),
                                                contentPadding = PaddingValues(horizontal = 10.dp, vertical = 2.dp),
                                            ) { Text("Bind", fontSize = 11.sp) }
                                            OutlinedButton(
                                                onClick = { onClearNavBinding(spec.key) },
                                                modifier = Modifier.heightIn(min = 32.dp),
                                                contentPadding = PaddingValues(horizontal = 10.dp, vertical = 2.dp),
                                            ) { Text("Clear", fontSize = 11.sp) }
                                        }
                                    }
                                }
                            }
                        }
                    }
                }
                4 -> {
                    item {
                        Card(
                            modifier = Modifier.fillMaxWidth(),
                            colors = CardDefaults.cardColors(containerColor = RommColors.Surface),
                        ) {
                            Column(Modifier.fillMaxWidth().padding(14.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                                Row(
                                    modifier = Modifier.fillMaxWidth(),
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.SpaceBetween,
                                ) {
                                    Text("App Update", color = RommColors.TextPrimary, style = MaterialTheme.typography.titleMedium, fontWeight = FontWeight.Bold)
                                    if (latestRelease?.hasUpdate == true) {
                                        SyncBadgePill("UPDATE")
                                    } else if (latestRelease != null) {
                                        SyncBadgePill("UP TO DATE")
                                    }
                                }
                                Text("Installed: v${BuildConfig.VERSION_NAME}", color = RommColors.TextMuted, style = MaterialTheme.typography.bodySmall)
                                Text(
                                    "Latest: ${latestRelease?.let { "v${it.latestVersion}" } ?: "Not checked yet"}",
                                    color = RommColors.TextPrimary,
                                    style = MaterialTheme.typography.bodySmall,
                                    fontWeight = FontWeight.SemiBold,
                                )
                                if (config.skippedUpdateVer.isNotBlank()) {
                                    Text("Skipped version: v${config.skippedUpdateVer}", color = RommColors.TextMuted, style = MaterialTheme.typography.labelSmall)
                                }
                                if (updateStatusText.isNotBlank()) {
                                    Text(updateStatusText, color = RommColors.Primary, style = MaterialTheme.typography.bodySmall)
                                }
                                updateDownloadFraction?.let { frac ->
                                    if (frac >= 0f) {
                                        LinearProgressIndicator(progress = { frac }, modifier = Modifier.fillMaxWidth())
                                    } else {
                                        LinearProgressIndicator(modifier = Modifier.fillMaxWidth())
                                    }
                                    Text(updateDownloadDetail, color = RommColors.TextMuted, style = MaterialTheme.typography.labelSmall)
                                }
                                Row(
                                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                                    modifier = Modifier.fillMaxWidth(),
                                ) {
                                    Button(
                                        onClick = onCheckUpdates,
                                        enabled = !updateCheckBusy && updateDownloadFraction == null,
                                        contentPadding = PaddingValues(horizontal = 10.dp, vertical = 8.dp),
                                        modifier = Modifier.weight(1f).heightIn(min = 42.dp),
                                    ) { Text(if (updateCheckBusy) "Checking..." else "Check Updates", fontSize = 12.sp, maxLines = 1, softWrap = false, overflow = TextOverflow.Ellipsis) }
                                    if (latestRelease?.releaseUrl?.isNotBlank() == true) {
                                        OutlinedButton(
                                            onClick = {
                                                runCatching {
                                                    context.startActivity(Intent(Intent.ACTION_VIEW, Uri.parse(latestRelease.releaseUrl)))
                                                }
                                            },
                                            contentPadding = PaddingValues(horizontal = 10.dp, vertical = 8.dp),
                                            modifier = Modifier.weight(1f).heightIn(min = 42.dp),
                                        ) { Text("Open Release Page", fontSize = 12.sp, maxLines = 1, softWrap = false, overflow = TextOverflow.Ellipsis) }
                                    }
                                }
                                if ((latestRelease != null && latestRelease.hasUpdate) || (downloadedApkPath != null && updateDownloadFraction == null) || config.skippedUpdateVer.isNotBlank()) {
                                    FlowRow(
                                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                                        verticalArrangement = Arrangement.spacedBy(8.dp),
                                        modifier = Modifier.fillMaxWidth(),
                                    ) {
                                        if (latestRelease != null && latestRelease.hasUpdate) {
                                            Button(
                                                onClick = { onDownloadInstallUpdate(latestRelease) },
                                                enabled = updateDownloadFraction == null,
                                                modifier = Modifier.heightIn(min = 42.dp),
                                            ) { Text("Download & Install APK", maxLines = 1, softWrap = false) }
                                        }
                                        if (downloadedApkPath != null && updateDownloadFraction == null) {
                                            OutlinedButton(
                                                onClick = onInstallDownloadedApk,
                                                modifier = Modifier.heightIn(min = 42.dp),
                                            ) { Text(if (needsInstallPermission) "Grant & Install APK" else "Install APK", maxLines = 1, softWrap = false) }
                                        }
                                        if (config.skippedUpdateVer.isNotBlank()) {
                                            OutlinedButton(
                                                onClick = onClearSkippedUpdate,
                                                modifier = Modifier.heightIn(min = 42.dp),
                                            ) { Text("Clear Skipped", maxLines = 1, softWrap = false) }
                                        }
                                    }
                                }
                            }
                        }
                    }
                    if (latestRelease?.notes?.isNotBlank() == true) {
                        item {
                            Card(
                                modifier = Modifier.fillMaxWidth(),
                                colors = CardDefaults.cardColors(containerColor = RommColors.Surface),
                            ) {
                                Column(Modifier.fillMaxWidth().padding(14.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                                    Text("Release Notes (v${latestRelease.latestVersion})", color = RommColors.TextPrimary, fontWeight = FontWeight.SemiBold)
                                    Text(latestRelease.notes, color = RommColors.TextMuted, style = MaterialTheme.typography.bodySmall)
                                }
                            }
                        }
                    }
                }
                5 -> {
                    item {
                        Card(
                            modifier = Modifier.fillMaxWidth(),
                            colors = CardDefaults.cardColors(containerColor = RommColors.Surface),
                        ) {
                            Column(Modifier.fillMaxWidth().padding(14.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                                Text("Server: ${config.serverUrl}", color = RommColors.TextPrimary, fontWeight = FontWeight.SemiBold, maxLines = 1, overflow = TextOverflow.Ellipsis)
                                Text("Device: ${config.deviceName}", color = RommColors.TextMuted, style = MaterialTheme.typography.bodySmall, maxLines = 1, overflow = TextOverflow.Ellipsis)
                                Text("Storage: ${config.romsDir}", color = RommColors.TextMuted, style = MaterialTheme.typography.bodySmall, maxLines = 2, overflow = TextOverflow.Ellipsis)
                                Text("Version: ${BuildConfig.VERSION_NAME}", color = RommColors.TextMuted, style = MaterialTheme.typography.bodySmall, maxLines = 1)
                            }
                        }
                    }
                    item {
                        Button(
                            onClick = { showLogout = true },
                            colors = ButtonDefaults.buttonColors(containerColor = RommColors.BadgeConflict),
                            contentPadding = PaddingValues(horizontal = 10.dp, vertical = 8.dp),
                            modifier = Modifier.fillMaxWidth().heightIn(min = 44.dp),
                        ) { Text("Sign Out from Server", maxLines = 2, textAlign = TextAlign.Center) }
                    }
                    item {
                        ChoiceRow(
                            title = "Log Level",
                            current = config.logLevel,
                            options = listOf("normal" to "Normal", "verbose" to "Verbose"),
                            onSelect = { onUpdateConfig(ConfigPatchDTO(logLevel = it)) },
                        )
                    }
                    item {
                        Row(horizontalArrangement = Arrangement.spacedBy(8.dp), modifier = Modifier.fillMaxWidth()) {
                            OutlinedButton(
                                onClick = onRefreshLogs,
                                contentPadding = PaddingValues(horizontal = 10.dp, vertical = 8.dp),
                                modifier = Modifier.weight(1f).heightIn(min = 44.dp),
                            ) { Text("Refresh Logs", maxLines = 2, textAlign = TextAlign.Center) }
                            OutlinedButton(
                                onClick = onClearLogs,
                                contentPadding = PaddingValues(horizontal = 10.dp, vertical = 8.dp),
                                modifier = Modifier.weight(1f).heightIn(min = 44.dp),
                            ) { Text("Clear Logs", maxLines = 2, textAlign = TextAlign.Center) }
                        }
                    }
                    item {
                        Row(horizontalArrangement = Arrangement.spacedBy(8.dp), modifier = Modifier.fillMaxWidth()) {
                            Button(
                                onClick = onCopyLogs,
                                contentPadding = PaddingValues(horizontal = 10.dp, vertical = 8.dp),
                                modifier = Modifier.weight(1f).heightIn(min = 44.dp),
                            ) { Text("Copy Logs", maxLines = 2, textAlign = TextAlign.Center) }
                            OutlinedButton(
                                onClick = { showExportLogDialog = true },
                                contentPadding = PaddingValues(horizontal = 10.dp, vertical = 8.dp),
                                modifier = Modifier.weight(1f).heightIn(min = 44.dp),
                            ) { Text("Export .txt", maxLines = 2, textAlign = TextAlign.Center) }
                        }
                    }
                    item {
                        val logVScroll = rememberScrollState()
                        val logHScroll = rememberScrollState()
                        val lineCount = if (logsText.isBlank()) 0 else logsText.lineSequence().count()
                        Surface(
                            color = RommColors.Surface,
                            shape = RoundedCornerShape(12.dp),
                            border = BorderStroke(1.dp, RommColors.Border),
                            modifier = Modifier.fillMaxWidth(),
                        ) {
                            Column(Modifier.fillMaxWidth().padding(10.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                                Row(
                                    modifier = Modifier.fillMaxWidth(),
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.SpaceBetween,
                                ) {
                                    Text(
                                        "Logs ($lineCount / 100 lines)",
                                        color = RommColors.TextPrimary,
                                        style = MaterialTheme.typography.labelSmall,
                                        fontWeight = FontWeight.SemiBold,
                                    )
                                    TextButton(
                                        onClick = {
                                            coroutineScope.launch {
                                                logVScroll.animateScrollTo(logVScroll.maxValue)
                                            }
                                        },
                                        contentPadding = PaddingValues(horizontal = 8.dp, vertical = 2.dp),
                                        modifier = Modifier.heightIn(min = 28.dp),
                                    ) {
                                        Text("Jump to Latest", fontSize = 11.sp)
                                    }
                                }
                                SelectionContainer {
                                    androidx.compose.foundation.layout.Box(
                                        modifier = Modifier
                                            .fillMaxWidth()
                                            .height(if (isLandscape) 320.dp else 480.dp)
                                            .clip(RoundedCornerShape(8.dp))
                                            .background(RommColors.Background)
                                            .verticalScroll(logVScroll)
                                            .horizontalScroll(logHScroll)
                                            .padding(10.dp),
                                    ) {
                                        Text(
                                            text = logsText.ifBlank { "No log entries yet." },
                                            fontFamily = FontFamily.Monospace,
                                            fontSize = 11.sp,
                                            lineHeight = 14.sp,
                                            color = RommColors.TextMuted,
                                            softWrap = false,
                                        )
                                    }
                                }
                            }
                        }
                    }
                }
            }
        }
    }

    // In-window overlays (NOT AlertDialog) so MainActivity.dispatchKeyEvent and
    // dispatchGenericMotionEvent capture every gamepad button, trigger, and D-pad hat.
    if (capturingInputAction != null) {
        val label = GamepadSupport.navActionSpecs.firstOrNull { it.key == capturingInputAction }?.label ?: capturingInputAction
        Box(
            modifier = Modifier
                .fillMaxSize()
                .background(Color.Black.copy(alpha = 0.72f))
                .clickable(
                    interactionSource = remember { MutableInteractionSource() },
                    indication = null,
                    onClick = {},
                ),
            contentAlignment = Alignment.Center,
        ) {
            Card(
                modifier = Modifier.fillMaxWidth(0.88f),
                colors = CardDefaults.cardColors(containerColor = RommColors.Surface),
                border = BorderStroke(1.dp, RommColors.Primary),
            ) {
                Column(Modifier.fillMaxWidth().padding(18.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                    Text("Bind $label", color = RommColors.TextPrimary, style = MaterialTheme.typography.titleMedium, fontWeight = FontWeight.Bold)
                    Text(
                        "Press any button, trigger (L2/R2), or D-pad direction on your controller.\nButtons already in use must be cleared first.",
                        color = RommColors.TextMuted,
                        style = MaterialTheme.typography.bodySmall,
                    )
                    Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.End) {
                        TextButton(onClick = onCancelNavCapture) { Text("Cancel", color = RommColors.Primary) }
                    }
                }
            }
        }
    }

    if (testingControllerInput) {
        Box(
            modifier = Modifier
                .fillMaxSize()
                .background(Color.Black.copy(alpha = 0.72f))
                .clickable(
                    interactionSource = remember { MutableInteractionSource() },
                    indication = null,
                    onClick = {},
                ),
            contentAlignment = Alignment.Center,
        ) {
            Card(
                modifier = Modifier.fillMaxWidth(0.88f),
                colors = CardDefaults.cardColors(containerColor = RommColors.Surface),
                border = BorderStroke(1.dp, RommColors.Primary),
            ) {
                Column(Modifier.fillMaxWidth().padding(18.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                    Text("Test Controller Input", color = RommColors.TextPrimary, style = MaterialTheme.typography.titleMedium, fontWeight = FontWeight.Bold)
                    Text(
                        lastTestedInputText.ifBlank { "Press any controller button..." },
                        color = RommColors.Primary,
                        style = MaterialTheme.typography.titleSmall,
                        fontWeight = FontWeight.Bold,
                    )
                    Text(
                        "Events are also logged to RomM-Sync logs ([input] ...).",
                        color = RommColors.TextMuted,
                        style = MaterialTheme.typography.labelSmall,
                    )
                    Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.End) {
                        Button(onClick = { onSetTestingControllerInput(false) }) { Text("Close") }
                    }
                }
            }
        }
    }
    }
}

@Composable
private fun SwitchRow(title: String, subtitle: String, checked: Boolean, onCheckedChange: (Boolean) -> Unit) {
    Card(modifier = Modifier.fillMaxWidth(), colors = CardDefaults.cardColors(containerColor = RommColors.Surface)) {
        Row(
            modifier = Modifier.fillMaxWidth().padding(14.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Column(modifier = Modifier.weight(1f)) {
                Text(title, color = RommColors.TextPrimary, fontWeight = FontWeight.SemiBold)
                Text(subtitle, color = RommColors.TextMuted, style = MaterialTheme.typography.bodySmall)
            }
            Switch(checked = checked, onCheckedChange = onCheckedChange)
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun ChoiceRow(
    title: String,
    current: String,
    options: List<Pair<String, String>>,
    onSelect: (String) -> Unit,
) {
    val useEqualRow = (options.size <= 2 && options.all { it.second.length <= 16 }) || (options.size == 3 && options.all { it.second.length <= 13 })
    Card(modifier = Modifier.fillMaxWidth(), colors = CardDefaults.cardColors(containerColor = RommColors.Surface)) {
        Column(modifier = Modifier.fillMaxWidth().padding(14.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Text(title, color = RommColors.TextPrimary, fontWeight = FontWeight.SemiBold)
            if (useEqualRow) {
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp), modifier = Modifier.fillMaxWidth()) {
                    options.forEach { (value, label) ->
                        val selected = current == value
                        val textContent: @Composable () -> Unit = {
                            Text(
                                label,
                                fontSize = 12.sp,
                                lineHeight = 15.sp,
                                maxLines = 2,
                                textAlign = TextAlign.Center,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }
                        if (selected) {
                            Button(
                                onClick = { onSelect(value) },
                                modifier = Modifier.weight(1f).heightIn(min = 44.dp),
                                contentPadding = PaddingValues(horizontal = 8.dp, vertical = 8.dp),
                            ) { textContent() }
                        } else {
                            OutlinedButton(
                                onClick = { onSelect(value) },
                                modifier = Modifier.weight(1f).heightIn(min = 44.dp),
                                contentPadding = PaddingValues(horizontal = 8.dp, vertical = 8.dp),
                            ) { textContent() }
                        }
                    }
                }
            } else {
                FlowRow(
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                    verticalArrangement = Arrangement.spacedBy(8.dp),
                    modifier = Modifier.fillMaxWidth(),
                ) {
                    options.forEach { (value, label) ->
                        val selected = current == value
                        val textContent: @Composable () -> Unit = {
                            Text(
                                label,
                                fontSize = 12.sp,
                                lineHeight = 15.sp,
                                maxLines = 2,
                                textAlign = TextAlign.Center,
                            )
                        }
                        if (selected) {
                            Button(
                                onClick = { onSelect(value) },
                                modifier = Modifier.heightIn(min = 40.dp),
                                contentPadding = PaddingValues(horizontal = 12.dp, vertical = 8.dp),
                            ) { textContent() }
                        } else {
                            OutlinedButton(
                                onClick = { onSelect(value) },
                                modifier = Modifier.heightIn(min = 40.dp),
                                contentPadding = PaddingValues(horizontal = 12.dp, vertical = 8.dp),
                            ) { textContent() }
                        }
                    }
                }
            }
        }
    }
}
