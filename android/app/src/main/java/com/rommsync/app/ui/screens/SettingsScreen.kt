package com.rommsync.app.ui.screens

import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.res.vectorResource
import com.rommsync.app.R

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
import androidx.compose.animation.animateContentSize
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
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Checkbox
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
import com.rommsync.app.data.BIOSOverviewDTO
import com.rommsync.app.data.EmulatorReadinessDTO
import com.rommsync.app.data.ConfigDTO
import com.rommsync.app.data.ConfigPatchDTO
import com.rommsync.app.data.RequiredCoreDTO
import com.rommsync.app.data.RetroArchConfigFileDTO
import com.rommsync.app.data.SyncHistoryEntryDTO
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
    biosOverview: BIOSOverviewDTO,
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
    onRollbackAndroidCore: (String) -> Unit,
    onDownloadAllAndroidCores: (Boolean) -> Unit,
    onSmartSyncAllBios: () -> Unit,
    onSyncSingleBios: (String) -> Unit,
    onUploadSingleBios: (String) -> Unit,
    onDeleteLocalBios: (String) -> Unit,
    onImportBiosUri: (Uri, Int, String, Boolean, Boolean, Boolean) -> Unit,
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
    localRomCount: Int = 0,
    pendingCount: Int = 0,
    syncHistory: List<SyncHistoryEntryDTO> = emptyList(),
    onScanLocalLibrary: () -> Unit = {},
    onSyncNow: () -> Unit = {},
    onRefreshSyncHistory: () -> Unit = {},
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
    onDeleteInputProfile: () -> Unit = {},
    onStartNavCapture: (String) -> Unit = {},
    onCancelNavCapture: () -> Unit = {},
    onClearNavBinding: (String) -> Unit = {},
    onSetTestingControllerInput: (Boolean) -> Unit = {},
    onLogout: () -> Unit,
) {
    var tab by rememberSaveable { mutableIntStateOf(0) }
    var showLogout by remember { mutableStateOf(false) }
    var showExportLogDialog by remember { mutableStateOf(false) }
    var showSyncHistoryDialog by remember { mutableStateOf(false) }
    var showExportRaZipDialog by remember { mutableStateOf(false) }
    var showResetSessionConfirm by remember { mutableStateOf(false) }
    var showNewConfigDialog by remember { mutableStateOf(false) }
    var showDeleteConfigConfirm by remember { mutableStateOf(false) }
    var showDeleteProfileConfirm by remember { mutableStateOf(false) }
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
    var pendingBiosUploadPlatformId by remember { mutableIntStateOf(0) }
    var showBiosUploadOptions by remember { mutableStateOf(false) }
    var biosUploadToServer by remember { mutableStateOf(true) }
    var biosAllowOverwrite by remember { mutableStateOf(false) }
    var biosAllowCustom by remember { mutableStateOf(false) }
    var biosSubDir by remember { mutableStateOf("") }
    var showCoresBiosHelp by remember { mutableStateOf(false) }
    var expandedEmulatorCores by remember { mutableStateOf(setOf<String>()) }
    var pendingRedownloadCore by remember { mutableStateOf<EmulatorReadinessDTO?>(null) }
    var pendingRollbackCore by remember { mutableStateOf<EmulatorReadinessDTO?>(null) }
    var showBatchCoreDialog by remember { mutableStateOf(false) }
    val biosPickerLauncher = rememberLauncherForActivityResult(ActivityResultContracts.OpenDocument()) { uri ->
        if (uri != null) {
            onImportBiosUri(uri, pendingBiosUploadPlatformId, biosSubDir, biosUploadToServer, biosAllowOverwrite, biosAllowCustom)
            pendingBiosUploadPlatformId = 0
        }
    }
    val selectedRaFile = raConfigFiles.firstOrNull { it.path == selectedRaConfigPath }
    val rawByName = remember(biosEntries) { biosEntries.associate { it.first.fileName.lowercase() to it.second } }
    val isEditorModified = raConfigEditorText != raConfigLoadedText

    if (showSyncHistoryDialog) {
        Dialog(
            onDismissRequest = { showSyncHistoryDialog = false },
            properties = DialogProperties(usePlatformDefaultWidth = false),
        ) {
            Surface(
                color = RommColors.Surface,
                shape = RoundedCornerShape(18.dp),
                modifier = Modifier.fillMaxWidth(0.94f).widthIn(max = 560.dp),
            ) {
                Column(
                    modifier = Modifier.fillMaxWidth().padding(16.dp),
                    verticalArrangement = Arrangement.spacedBy(10.dp),
                ) {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.SpaceBetween,
                    ) {
                        Text(
                            "Sync History (${syncHistory.size})",
                            color = RommColors.TextPrimary,
                            style = MaterialTheme.typography.titleMedium,
                            fontWeight = FontWeight.Bold,
                        )
                        OutlinedButton(
                            onClick = onRefreshSyncHistory,
                            contentPadding = PaddingValues(horizontal = 10.dp, vertical = 4.dp),
                            modifier = Modifier.heightIn(min = 34.dp),
                        ) { Text("Refresh", fontSize = 12.sp) }
                    }
                    if (syncHistory.isEmpty()) {
                        Text("No sync history recorded yet.", color = RommColors.TextMuted, style = MaterialTheme.typography.bodySmall)
                    } else {
                        Column(
                            modifier = Modifier.fillMaxWidth().heightIn(max = 400.dp).verticalScroll(rememberScrollState()),
                            verticalArrangement = Arrangement.spacedBy(6.dp),
                        ) {
                            syncHistory.forEach { entry ->
                                val shortTs = entry.ts.replace('T', ' ').removeSuffix("Z").take(16)
                                Card(
                                    colors = CardDefaults.cardColors(containerColor = RommColors.Background),
                                    modifier = Modifier.fillMaxWidth(),
                                ) {
                                    Column(
                                        modifier = Modifier.fillMaxWidth().padding(10.dp),
                                        verticalArrangement = Arrangement.spacedBy(3.dp),
                                    ) {
                                        Row(
                                            modifier = Modifier.fillMaxWidth(),
                                            verticalAlignment = Alignment.CenterVertically,
                                            horizontalArrangement = Arrangement.SpaceBetween,
                                        ) {
                                            Text(
                                                entry.romName.ifBlank { entry.kind.ifBlank { "Sync" } },
                                                color = RommColors.TextPrimary,
                                                fontWeight = FontWeight.SemiBold,
                                                style = MaterialTheme.typography.bodySmall,
                                                maxLines = 1,
                                                overflow = TextOverflow.Ellipsis,
                                                modifier = Modifier.weight(1f).padding(end = 8.dp),
                                            )
                                            SyncBadgePill(
                                                label = if (entry.ok) "OK" else "ERR",
                                                overrideColor = if (entry.ok) RommColors.BadgeSync else RommColors.BadgeConflict,
                                            )
                                        }
                                        Text(
                                            listOfNotNull(
                                                shortTs.takeIf { it.isNotBlank() },
                                                entry.kind.takeIf { it.isNotBlank() },
                                                entry.action.takeIf { it.isNotBlank() },
                                            ).joinToString(" · "),
                                            color = RommColors.TextMuted,
                                            style = MaterialTheme.typography.labelSmall,
                                        )
                                        if (entry.detail.isNotBlank()) {
                                            Text(
                                                entry.detail,
                                                color = RommColors.TextMuted,
                                                style = MaterialTheme.typography.labelSmall,
                                                maxLines = 2,
                                                overflow = TextOverflow.Ellipsis,
                                            )
                                        }
                                    }
                                }
                            }
                        }
                    }
                    Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.End) {
                        TextButton(onClick = { showSyncHistoryDialog = false }) {
                            Text("Close", color = RommColors.TextMuted)
                        }
                    }
                }
            }
        }
    }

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


    if (showBiosUploadOptions) {
        AlertDialog(
            onDismissRequest = { showBiosUploadOptions = false },
            containerColor = RommColors.Surface,
            title = { Text("Upload BIOS File", color = RommColors.TextPrimary, fontWeight = FontWeight.Bold) },
            text = {
                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    Text(
                        "Choose your own BIOS file (max 64 MB). Executables and game images (.iso, .chd, .apk, .exe) are always blocked.",
                        color = RommColors.TextMuted,
                        style = MaterialTheme.typography.bodySmall,
                    )
                    Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth().clickable { biosUploadToServer = !biosUploadToServer }) {
                        Checkbox(checked = biosUploadToServer, onCheckedChange = { biosUploadToServer = it })
                        Text("Also upload to RomM server", color = RommColors.TextPrimary, style = MaterialTheme.typography.bodySmall)
                    }
                    Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth().clickable { biosAllowOverwrite = !biosAllowOverwrite }) {
                        Checkbox(checked = biosAllowOverwrite, onCheckedChange = { biosAllowOverwrite = it })
                        Text("Allow overwriting verified BIOS if checksum differs", color = RommColors.TextPrimary, style = MaterialTheme.typography.bodySmall)
                    }
                    Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth().clickable { biosAllowCustom = !biosAllowCustom }) {
                        Checkbox(checked = biosAllowCustom, onCheckedChange = { biosAllowCustom = it })
                        Text("Allow custom / unknown BIOS file", color = RommColors.TextPrimary, style = MaterialTheme.typography.bodySmall)
                    }
                    Text("Subfolder", color = RommColors.TextMuted, style = MaterialTheme.typography.labelSmall)
                    FlowRow(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                        listOf("" to "Root", "dc" to "dc/", "fbneo" to "fbneo/", "neocd" to "neocd/", "pcsx2" to "pcsx2/", "PPSSPP" to "PPSSPP/").forEach { (dirVal, lbl) ->
                            if (biosSubDir == dirVal) {
                                Button(onClick = { biosSubDir = dirVal }, contentPadding = PaddingValues(horizontal = 8.dp, vertical = 2.dp), modifier = Modifier.height(28.dp)) {
                                    Text(lbl, fontSize = 11.sp)
                                }
                            } else {
                                OutlinedButton(onClick = { biosSubDir = dirVal }, contentPadding = PaddingValues(horizontal = 8.dp, vertical = 2.dp), modifier = Modifier.height(28.dp)) {
                                    Text(lbl, fontSize = 11.sp)
                                }
                            }
                        }
                    }
                }
            },
            confirmButton = {
                Button(onClick = {
                    showBiosUploadOptions = false
                    biosPickerLauncher.launch(arrayOf("application/octet-stream", "application/zip", "*/*"))
                }) { Text("Choose File") }
            },
            dismissButton = {
                TextButton(onClick = { showBiosUploadOptions = false }) { Text("Cancel", color = RommColors.TextMuted) }
            },
        )
    }
    if (showDeleteProfileConfirm) {
        ConfirmDialog(
            title = "Delete Controller Profile?",
            message = "Delete profile '$editingInputProfileKey' and revert to default/auto-match?",
            confirmText = "Delete",
            destructive = true,
            onConfirm = {
                showDeleteProfileConfirm = false
                onDeleteInputProfile()
            },
            onDismiss = { showDeleteProfileConfirm = false },
        )
    }
    pendingRedownloadCore?.let { emu ->
        val soName = emu.soFileName.ifBlank { emu.coreName }
        val locations = emu.detectedPaths.ifEmpty {
            listOfNotNull(emu.activePath.takeIf { it.isNotBlank() }, emu.downloadedPath.takeIf { it.isNotBlank() })
        }
        val locBlock = if (locations.isNotEmpty()) {
            locations.joinToString("\n") { "• $it" }
        } else {
            "• Detected on this device"
        }
        val extraNote = buildString {
            if (emu.hasOsBundled) {
                append("\nNote: An OS-bundled core was detected. It will be left untouched; RomM-Sync backs up any existing user copy and writes the updated core to its writable location.")
            } else {
                append("\nThe existing core will be backed up first so you can Rollback to its exact original location.")
            }
            append("\nAfter downloading on Android, load/install it via RetroArch → Load Core → Install or Restore a Core.")
        }
        ConfirmDialog(
            title = "Core Already Installed — Reinstall?",
            message = "Existing '$soName' found at:\n$locBlock$extraNote",
            confirmText = "Backup & Reinstall",
            destructive = false,
            onConfirm = {
                pendingRedownloadCore = null
                onDownloadAndroidCore(emu.coreName)
            },
            onDismiss = { pendingRedownloadCore = null },
        )
    }
    pendingRollbackCore?.let { emu ->
        val orig = emu.backupOriginalPath.ifBlank { "its original location" }
        val whenStr = if (emu.backupCreatedAt.isNotBlank()) "\nBackup created: ${emu.backupCreatedAt}" else ""
        ConfirmDialog(
            title = "Rollback Core?",
            message = "Restore '${emu.displayName.ifBlank { emu.coreName }}' back to:\n• $orig$whenStr",
            confirmText = "Rollback",
            destructive = false,
            onConfirm = {
                pendingRollbackCore = null
                onRollbackAndroidCore(emu.coreName)
            },
            onDismiss = { pendingRollbackCore = null },
        )
    }
    if (showBatchCoreDialog) {
        AlertDialog(
            onDismissRequest = { showBatchCoreDialog = false },
            containerColor = RommColors.Surface,
            title = { Text("Install / Reinstall Cores", color = RommColors.TextPrimary, fontWeight = FontWeight.Bold) },
            text = {
                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    Text(
                        "Choose whether to download only missing cores or back up and reinstall all required cores.",
                        color = RommColors.TextMuted,
                        style = MaterialTheme.typography.bodySmall,
                    )
                    Button(
                        onClick = {
                            showBatchCoreDialog = false
                            onDownloadAllAndroidCores(false)
                        },
                        modifier = Modifier.fillMaxWidth().heightIn(min = 42.dp),
                    ) { Text("Install Missing Only", maxLines = 1, softWrap = false) }
                    OutlinedButton(
                        onClick = {
                            showBatchCoreDialog = false
                            onDownloadAllAndroidCores(true)
                        },
                        modifier = Modifier.fillMaxWidth().heightIn(min = 42.dp),
                    ) { Text("Backup & Reinstall All", maxLines = 1, softWrap = false) }
                }
            },
            confirmButton = {},
            dismissButton = {
                TextButton(onClick = { showBatchCoreDialog = false }) {
                    Text("Cancel", color = RommColors.TextMuted)
                }
            },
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
                        SwitchRow("Auto-Sync After Exit Game", "Sync changed saves, states, and queued items in background after exiting a game", config.autoSyncOnPlay) {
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
                            title = "Sync Method",
                            current = config.syncMode.ifBlank { "diff" },
                            options = listOf("diff" to "Diff (Fast)", "full" to "Full (All)"),
                            onSelect = { onUpdateConfig(ConfigPatchDTO(syncMode = it)) },
                        )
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
                        ChoiceRow(
                            title = "Backup Retention",
                            current = config.backupKeepCount.let {
                                when {
                                    it <= 1 -> "1"
                                    it <= 3 -> "3"
                                    else -> "5"
                                }
                            },
                            options = listOf("1" to "Keep 1", "3" to "Keep 3", "5" to "Keep 5"),
                            onSelect = { onUpdateConfig(ConfigPatchDTO(backupKeepCount = it.toInt())) },
                        )
                    }
                    item {
                        SwitchRow("Extract Archives", "Auto-extract .zip/.7z ROMs (except Arcade)", config.extractArchives) {
                            onUpdateConfig(ConfigPatchDTO(extractArchives = it))
                        }
                    }
                    item {
                        Card(
                            colors = CardDefaults.cardColors(containerColor = RommColors.SurfaceVariant),
                            modifier = Modifier.fillMaxWidth(),
                        ) {
                            Row(
                                modifier = Modifier.fillMaxWidth().padding(14.dp),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.SpaceBetween,
                            ) {
                                Column(modifier = Modifier.weight(1f).padding(end = 12.dp)) {
                                    Text("Refresh Local Library", color = RommColors.TextPrimary, fontWeight = FontWeight.SemiBold)
                                    Text(
                                        "Scan device ROM folders to link matching files & prune missing ones ($localRomCount local)",
                                        color = RommColors.TextMuted,
                                        style = MaterialTheme.typography.bodySmall,
                                    )
                                }
                                OutlinedButton(onClick = onScanLocalLibrary) {
                                    Text("Refresh")
                                }
                            }
                        }
                    }
                    item {
                        Card(
                            colors = CardDefaults.cardColors(containerColor = RommColors.SurfaceVariant),
                            modifier = Modifier.fillMaxWidth(),
                        ) {
                            Row(
                                modifier = Modifier.fillMaxWidth().padding(14.dp),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.SpaceBetween,
                            ) {
                                Column(modifier = Modifier.weight(1f).padding(end = 12.dp)) {
                                    Text("Manual Sync Now", color = RommColors.TextPrimary, fontWeight = FontWeight.SemiBold)
                                    Text(
                                        if (pendingCount > 0) "Sync catalog, saves & states now ($pendingCount queued)" else "Sync catalog, saves & states with RomM now",
                                        color = RommColors.TextMuted,
                                        style = MaterialTheme.typography.bodySmall,
                                    )
                                }
                                Button(onClick = onSyncNow) {
                                    Text("Sync Now")
                                }
                            }
                        }
                    }
                    item {
                        Card(
                            colors = CardDefaults.cardColors(containerColor = RommColors.SurfaceVariant),
                            modifier = Modifier.fillMaxWidth(),
                        ) {
                            Row(
                                modifier = Modifier.fillMaxWidth().padding(14.dp),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.SpaceBetween,
                            ) {
                                Column(modifier = Modifier.weight(1f).padding(end = 12.dp)) {
                                    Text("Sync History", color = RommColors.TextPrimary, fontWeight = FontWeight.SemiBold)
                                    Text(
                                        "View recent upload, download & conflict activity (${syncHistory.size} loaded)",
                                        color = RommColors.TextMuted,
                                        style = MaterialTheme.typography.bodySmall,
                                    )
                                }
                                OutlinedButton(onClick = {
                                    onRefreshSyncHistory()
                                    showSyncHistoryDialog = true
                                }) {
                                    Text("View History")
                                }
                            }
                        }
                    }
                }
                1 -> {
                    item {
                        Card(modifier = Modifier.fillMaxWidth(), colors = CardDefaults.cardColors(containerColor = RommColors.Surface)) {
                            Column(Modifier.fillMaxWidth().padding(14.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                                Row(
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                                    modifier = Modifier.fillMaxWidth(),
                                ) {
                                    Text(
                                        "Cores & BIOS Status",
                                        color = RommColors.TextPrimary,
                                        fontWeight = FontWeight.Bold,
                                        modifier = Modifier.weight(1f),
                                    )
                                    val cTotal = if (biosOverview.coresTotal > 0) biosOverview.coresTotal else requiredCores.size
                                    val cReady = if (biosOverview.coresTotal > 0) biosOverview.coresReady else requiredCores.count { it.inRetroArch || it.downloaded }
                                    SyncBadgePill(
                                        "CORES $cReady/$cTotal",
                                        overrideColor = if (cTotal > 0 && cReady >= cTotal) RommColors.BadgeSync else RommColors.BadgeLocal,
                                    )
                                    if (biosOverview.biosTotal > 0) {
                                        SyncBadgePill(
                                            "BIOS ${biosOverview.biosReady}/${biosOverview.biosTotal}",
                                            overrideColor = if (biosOverview.biosReady >= biosOverview.biosTotal) RommColors.BadgeSync else RommColors.BadgeLocal,
                                        )
                                    }
                                }
                                FlowRow(
                                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                                    verticalArrangement = Arrangement.spacedBy(8.dp),
                                    modifier = Modifier.fillMaxWidth(),
                                ) {
                                    Button(
                                        onClick = onSmartSyncAllBios,
                                        contentPadding = PaddingValues(horizontal = 12.dp, vertical = 8.dp),
                                        modifier = Modifier.heightIn(min = 40.dp),
                                    ) { Text("Sync BIOS", maxLines = 1, softWrap = false) }
                                    OutlinedButton(
                                        onClick = onSyncRequiredCores,
                                        contentPadding = PaddingValues(horizontal = 12.dp, vertical = 8.dp),
                                        modifier = Modifier.heightIn(min = 40.dp),
                                    ) { Text("Sync Cores", maxLines = 1, softWrap = false) }
                                    OutlinedButton(
                                        onClick = {
                                            pendingBiosUploadPlatformId = 0
                                            showBiosUploadOptions = true
                                        },
                                        contentPadding = PaddingValues(horizontal = 12.dp, vertical = 8.dp),
                                        modifier = Modifier.heightIn(min = 40.dp),
                                    ) { Text("Upload BIOS", maxLines = 1, softWrap = false) }
                                }
                                Row(horizontalArrangement = Arrangement.spacedBy(8.dp), modifier = Modifier.fillMaxWidth()) {
                                    OutlinedButton(
                                        onClick = { showBatchCoreDialog = true },
                                        enabled = requiredCores.isNotEmpty() || biosOverview.emulators.isNotEmpty(),
                                        contentPadding = PaddingValues(horizontal = 10.dp, vertical = 6.dp),
                                        modifier = Modifier.weight(1f).heightIn(min = 38.dp),
                                    ) { Text("Manage All Cores", maxLines = 1, softWrap = false, style = MaterialTheme.typography.labelMedium) }
                                    if (selectedRetroArchPkg.isNotBlank()) {
                                        OutlinedButton(
                                            onClick = onOpenRetroArch,
                                            contentPadding = PaddingValues(horizontal = 10.dp, vertical = 6.dp),
                                            modifier = Modifier.weight(1f).heightIn(min = 38.dp),
                                        ) { Text("Open RetroArch", maxLines = 1, softWrap = false, style = MaterialTheme.typography.labelMedium) }
                                    }
                                }
                                Text(
                                    if (showCoresBiosHelp) "▾ How cores & BIOS work on Android" else "▸ How cores & BIOS work on Android",
                                    color = RommColors.Primary,
                                    style = MaterialTheme.typography.labelMedium,
                                    modifier = Modifier.clickable { showCoresBiosHelp = !showCoresBiosHelp },
                                )
                                if (showCoresBiosHelp) {
                                    Text(
                                        "• Cores (.so): Android blocks writing directly to RetroArch's private folder. Use RetroArch → Online Updater, or tap Download All Cores → RetroArch → Load Core → Install or Restore a Core.\n• BIOS files: Stored in shared RomM-Sync/bios/ (and mirrored to /sdcard/RetroArch). Upload or Sync BIOS works immediately without opening RetroArch.\n• Upload limits: Max 64 MB per file (.bin, .rom, .bios, .img, .pce, .sms, .gg, or neogeo.zip).",
                                        color = RommColors.TextMuted,
                                        style = MaterialTheme.typography.bodySmall,
                                    )
                                }
                                if (biosOverview.emulators.isEmpty() && requiredCores.isEmpty()) {
                                    Text(
                                        "No platforms synced yet. Tap Sync (top right) to refresh your RomM platforms.",
                                        color = RommColors.BadgeLocal,
                                        style = MaterialTheme.typography.bodySmall,
                                    )
                                }
                            }
                        }
                    }
                    if (biosOverview.emulators.isNotEmpty()) {
                        items(biosOverview.emulators, key = { it.coreName }) { emu ->
                            val isExpanded = expandedEmulatorCores.contains(emu.coreName)
                            Card(
                                modifier = Modifier.fillMaxWidth().animateContentSize(),
                                colors = CardDefaults.cardColors(containerColor = RommColors.Surface),
                            ) {
                                Column(
                                    Modifier.fillMaxWidth().padding(horizontal = 10.dp, vertical = 8.dp),
                                    verticalArrangement = Arrangement.spacedBy(6.dp),
                                ) {
                                    // Collapsed header: arrow + Platform badge(s) + Overall status badge
                                    Row(
                                        verticalAlignment = Alignment.CenterVertically,
                                        horizontalArrangement = Arrangement.spacedBy(6.dp),
                                        modifier = Modifier
                                            .fillMaxWidth()
                                            .clickable {
                                                expandedEmulatorCores = if (isExpanded) {
                                                    expandedEmulatorCores - emu.coreName
                                                } else {
                                                    expandedEmulatorCores + emu.coreName
                                                }
                                            }
                                            .padding(vertical = 2.dp),
                                    ) {
                                        Text(
                                            if (isExpanded) "▾" else "▸",
                                            color = RommColors.Primary,
                                            fontWeight = FontWeight.Bold,
                                            style = MaterialTheme.typography.titleSmall,
                                        )
                                        FlowRow(
                                            horizontalArrangement = Arrangement.spacedBy(5.dp),
                                            verticalArrangement = Arrangement.spacedBy(4.dp),
                                            modifier = Modifier.weight(1f),
                                        ) {
                                            if (emu.platforms.isNotEmpty()) {
                                                emu.platforms.forEach { pName ->
                                                    PlatformBadgePill(pName.uppercase(), platformName = pName)
                                                }
                                            } else {
                                                Text(
                                                    emu.displayName.ifBlank { emu.coreName },
                                                    color = RommColors.TextPrimary,
                                                    style = MaterialTheme.typography.titleSmall,
                                                    fontWeight = FontWeight.Bold,
                                                    maxLines = 1,
                                                    overflow = TextOverflow.Ellipsis,
                                                )
                                            }
                                        }
                                        SyncBadgePill(emu.overallStatus.ifBlank { "PARTIAL" })
                                    }

                                    // Expanded body: direct Core (.so) & BIOS file rows (no redundant CORE/BIOS headers)
                                    if (isExpanded) {
                                        Text(
                                            "Core",
                                            color = RommColors.TextMuted,
                                            style = MaterialTheme.typography.labelSmall,
                                            fontWeight = FontWeight.Bold,
                                            modifier = Modifier.padding(top = 2.dp),
                                        )
                                        val coreDetected = emu.detected || emu.inRetroArch || emu.downloaded
                                        val coreLabel = when {
                                            emu.inRetroArch -> "READY"
                                            emu.downloaded -> "DOWNLOADED"
                                            emu.detected -> "DETECTED"
                                            else -> "MISSING"
                                        }
                                        val soTitle = emu.soFileName.ifBlank { emu.coreName }
                                        Column(
                                            verticalArrangement = Arrangement.spacedBy(6.dp),
                                            modifier = Modifier
                                                .fillMaxWidth()
                                                .background(RommColors.Background.copy(alpha = 0.55f), RoundedCornerShape(8.dp))
                                                .padding(horizontal = 10.dp, vertical = 8.dp),
                                        ) {
                                            Row(
                                                verticalAlignment = Alignment.CenterVertically,
                                                horizontalArrangement = Arrangement.spacedBy(8.dp),
                                                modifier = Modifier.fillMaxWidth(),
                                            ) {
                                                Column(modifier = Modifier.weight(1f)) {
                                                    Text(
                                                        soTitle,
                                                        color = RommColors.TextPrimary,
                                                        style = MaterialTheme.typography.labelMedium,
                                                        maxLines = 1,
                                                        overflow = TextOverflow.Ellipsis,
                                                    )
                                                    if (emu.localVersion.isNotBlank()) {
                                                        Text(
                                                            "Version: ${emu.localVersion}",
                                                            color = RommColors.TextMuted,
                                                            style = MaterialTheme.typography.labelSmall,
                                                        )
                                                    }
                                                }
                                                SyncBadgePill(coreLabel)
                                            }
                                            if (emu.detectedPaths.isNotEmpty()) {
                                                Text(
                                                    "Found: ${emu.detectedPaths.joinToString(" | ")}",
                                                    color = RommColors.TextMuted,
                                                    style = MaterialTheme.typography.labelSmall,
                                                    maxLines = 2,
                                                    overflow = TextOverflow.Ellipsis,
                                                )
                                            }
                                            if (emu.hasBackup && emu.backupOriginalPath.isNotBlank()) {
                                                Text(
                                                    "Backup: ${emu.backupOriginalPath}" + if (emu.backupCreatedAt.isNotBlank()) " (${emu.backupCreatedAt})" else "",
                                                    color = RommColors.Primary,
                                                    style = MaterialTheme.typography.labelSmall,
                                                    maxLines = 2,
                                                    overflow = TextOverflow.Ellipsis,
                                                )
                                            }
                                            FlowRow(
                                                horizontalArrangement = Arrangement.spacedBy(8.dp),
                                                verticalArrangement = Arrangement.spacedBy(6.dp),
                                                modifier = Modifier.fillMaxWidth(),
                                            ) {
                                                OutlinedButton(
                                                    onClick = {
                                                        if (coreDetected) {
                                                            pendingRedownloadCore = emu
                                                        } else {
                                                            onDownloadAndroidCore(emu.coreName)
                                                        }
                                                    },
                                                    contentPadding = PaddingValues(horizontal = 10.dp, vertical = 2.dp),
                                                    modifier = Modifier.height(30.dp),
                                                ) {
                                                    Text(if (coreDetected) "Reinstall" else "Install", fontSize = 11.sp, maxLines = 1)
                                                }
                                                if (emu.hasBackup) {
                                                    OutlinedButton(
                                                        onClick = { pendingRollbackCore = emu },
                                                        contentPadding = PaddingValues(horizontal = 10.dp, vertical = 2.dp),
                                                        modifier = Modifier.height(30.dp),
                                                    ) {
                                                        Text("Rollback", fontSize = 11.sp, maxLines = 1)
                                                    }
                                                }
                                            }
                                        }

                                        if (emu.biosEntries.isNotEmpty()) {
                                            Text(
                                                "BIOS",
                                                color = RommColors.TextMuted,
                                                style = MaterialTheme.typography.labelSmall,
                                                fontWeight = FontWeight.Bold,
                                                modifier = Modifier.padding(top = 4.dp),
                                            )
                                        }
                                        emu.biosEntries.forEach { b ->
                                            val raw = rawByName[b.fileName.lowercase()].orEmpty()
                                            Row(
                                                verticalAlignment = Alignment.CenterVertically,
                                                horizontalArrangement = Arrangement.spacedBy(6.dp),
                                                modifier = Modifier
                                                    .fillMaxWidth()
                                                    .background(RommColors.Background.copy(alpha = 0.55f), RoundedCornerShape(8.dp))
                                                    .padding(horizontal = 10.dp, vertical = 7.dp),
                                            ) {
                                                Column(modifier = Modifier.weight(1f)) {
                                                    Text(
                                                        b.fileName,
                                                        color = RommColors.TextPrimary,
                                                        style = MaterialTheme.typography.labelMedium,
                                                        maxLines = 1,
                                                        overflow = TextOverflow.Ellipsis,
                                                    )
                                                    val meta = buildList {
                                                        if (b.localSize > 0) add(formatSizeBytes(b.localSize))
                                                        if (b.localVerified) add("Verified")
                                                        else if (b.hasLocal && b.isKnownBios) add("Unverified")
                                                        if (b.localCrc.isNotBlank()) add("CRC ${b.localCrc}")
                                                    }.joinToString(" · ")
                                                    if (meta.isNotBlank()) {
                                                        Text(
                                                            meta,
                                                            color = RommColors.TextMuted,
                                                            style = MaterialTheme.typography.labelSmall,
                                                            maxLines = 1,
                                                            overflow = TextOverflow.Ellipsis,
                                                        )
                                                    }
                                                }
                                                if (raw.isNotBlank() && b.hasServer && b.hasLocal) {
                                                    OutlinedButton(
                                                        onClick = { onSyncSingleBios(raw) },
                                                        contentPadding = PaddingValues(horizontal = 7.dp, vertical = 0.dp),
                                                        modifier = Modifier.height(24.dp),
                                                    ) { Text("Pull", fontSize = 10.sp, maxLines = 1) }
                                                }
                                                if (raw.isNotBlank() && b.hasLocal) {
                                                    OutlinedButton(
                                                        onClick = { onUploadSingleBios(raw) },
                                                        contentPadding = PaddingValues(horizontal = 7.dp, vertical = 0.dp),
                                                        modifier = Modifier.height(24.dp),
                                                    ) { Text("Push", fontSize = 10.sp, maxLines = 1) }
                                                    OutlinedButton(
                                                        onClick = { onDeleteLocalBios(raw) },
                                                        colors = ButtonDefaults.outlinedButtonColors(contentColor = RommColors.BadgeConflict),
                                                        contentPadding = PaddingValues(horizontal = 7.dp, vertical = 0.dp),
                                                        modifier = Modifier.height(24.dp),
                                                    ) { Text("Del", fontSize = 10.sp, maxLines = 1) }
                                                }
                                                SyncBadgePill(
                                                    b.status,
                                                    modifier = Modifier.clickable {
                                                        when {
                                                            b.status.equals("MISSING", ignoreCase = true) -> {
                                                                pendingBiosUploadPlatformId = emu.primaryPlatformId
                                                                biosAllowCustom = !emu.biosRequired
                                                                showBiosUploadOptions = true
                                                            }
                                                            b.status.equals("SERVER ONLY", ignoreCase = true) && raw.isNotBlank() -> {
                                                                onSyncSingleBios(raw)
                                                            }
                                                            b.status.equals("LOCAL ONLY", ignoreCase = true) && raw.isNotBlank() -> {
                                                                onUploadSingleBios(raw)
                                                            }
                                                        }
                                                    },
                                                )
                                            }
                                        }
                                    }
                                }
                            }
                        }
                    } else {
                        // Fallback if overview hasn't loaded yet
                        items(requiredCores) { rc ->
                            Card(modifier = Modifier.fillMaxWidth(), colors = CardDefaults.cardColors(containerColor = RommColors.Surface)) {
                                Row(
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                                    modifier = Modifier.fillMaxWidth().padding(12.dp),
                                ) {
                                    Text(rc.displayName.ifBlank { rc.coreName }, color = RommColors.TextPrimary, fontWeight = FontWeight.SemiBold, modifier = Modifier.weight(1f))
                                    SyncBadgePill(rc.status.ifBlank { "SERVER" })
                                }
                            }
                        }
                    }
                    if (biosOverview.otherBios.isNotEmpty()) {
                        item {
                            Text("Other BIOS Files", color = RommColors.TextMuted, style = MaterialTheme.typography.labelLarge, fontWeight = FontWeight.Bold)
                        }
                        items(biosOverview.otherBios) { b ->
                            val raw = rawByName[b.fileName.lowercase()].orEmpty()
                            Card(modifier = Modifier.fillMaxWidth(), colors = CardDefaults.cardColors(containerColor = RommColors.Surface)) {
                                Row(
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                                    modifier = Modifier.fillMaxWidth().padding(10.dp),
                                ) {
                                    Text(b.fileName, color = RommColors.TextPrimary, fontWeight = FontWeight.SemiBold, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f))
                                    SyncBadgePill(b.status)
                                    if (raw.isNotBlank() && b.hasLocal) {
                                        OutlinedButton(
                                            onClick = { onDeleteLocalBios(raw) },
                                            colors = ButtonDefaults.outlinedButtonColors(contentColor = RommColors.BadgeConflict),
                                            contentPadding = PaddingValues(horizontal = 8.dp, vertical = 4.dp),
                                            modifier = Modifier.heightIn(min = 30.dp),
                                        ) { Text("Del", style = MaterialTheme.typography.labelSmall, maxLines = 1) }
                                    }
                                }
                            }
                        }
                    }
                    item {
                        Card(modifier = Modifier.fillMaxWidth(), colors = CardDefaults.cardColors(containerColor = RommColors.Surface)) {
                            Column(Modifier.fillMaxWidth().padding(14.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                                Text("Play Button Mode", color = RommColors.TextPrimary, fontWeight = FontWeight.Bold)
                                Row(horizontalArrangement = Arrangement.spacedBy(6.dp), modifier = Modifier.fillMaxWidth()) {
                                    listOf(
                                        "save" to "Save",
                                        "latest_state_all" to "Latest State",
                                        "latest_state_local" to "Local State",
                                    ).forEach { (k, label) ->
                                        val selected = config.playButtonMode == k || (k == "save" && config.playButtonMode.isBlank())
                                        if (selected) {
                                            Button(
                                                onClick = { onUpdateConfig(ConfigPatchDTO(playButtonMode = k)) },
                                                contentPadding = PaddingValues(horizontal = 6.dp, vertical = 6.dp),
                                                modifier = Modifier.weight(1f).heightIn(min = 38.dp),
                                            ) { Text(label, fontSize = 12.sp, maxLines = 1, softWrap = false) }
                                        } else {
                                            OutlinedButton(
                                                onClick = { onUpdateConfig(ConfigPatchDTO(playButtonMode = k)) },
                                                contentPadding = PaddingValues(horizontal = 6.dp, vertical = 6.dp),
                                                modifier = Modifier.weight(1f).heightIn(min = 38.dp),
                                            ) { Text(label, fontSize = 12.sp, maxLines = 1, softWrap = false) }
                                        }
                                    }
                                }
                                val playDesc = when (config.playButtonMode) {
                                    "latest_state_all" -> "Resumes the newest save state across all devices (local or server)."
                                    "latest_state_local" -> "Resumes only the newest save state saved on this device."
                                    else -> "Starts from the battery save (.srm / memory card), synced with RomM."
                                }
                                Text(playDesc, color = RommColors.TextMuted, style = MaterialTheme.typography.bodySmall)
                            }
                        }
                    }
                    item {
                        Card(modifier = Modifier.fillMaxWidth(), colors = CardDefaults.cardColors(containerColor = RommColors.Surface)) {
                            Column(Modifier.fillMaxWidth().padding(14.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                                Text("BIOS Compatibility", color = RommColors.TextPrimary, fontWeight = FontWeight.Bold)
                                Row(horizontalArrangement = Arrangement.spacedBy(8.dp), modifier = Modifier.fillMaxWidth()) {
                                    listOf("auto" to "Auto", "official" to "Official", "hle" to "HLE").forEach { (k, label) ->
                                        val selected = config.biosCompatMode == k || (k == "auto" && config.biosCompatMode.isBlank())
                                        if (selected) {
                                            Button(
                                                onClick = { onUpdateConfig(ConfigPatchDTO(biosCompatMode = k)) },
                                                contentPadding = PaddingValues(horizontal = 10.dp, vertical = 6.dp),
                                                modifier = Modifier.weight(1f).heightIn(min = 38.dp),
                                            ) { Text(label, maxLines = 1, softWrap = false) }
                                        } else {
                                            OutlinedButton(
                                                onClick = { onUpdateConfig(ConfigPatchDTO(biosCompatMode = k)) },
                                                contentPadding = PaddingValues(horizontal = 10.dp, vertical = 6.dp),
                                                modifier = Modifier.weight(1f).heightIn(min = 38.dp),
                                            ) { Text(label, maxLines = 1, softWrap = false) }
                                        }
                                    }
                                }
                                val compatDesc = when (config.biosCompatMode) {
                                    "official" -> "Always requests official BIOS. Cores may still fall back to HLE if no BIOS file exists."
                                    "hle" -> "Always uses built-in HLE emulation, even if BIOS files are installed."
                                    else -> "Uses official BIOS when found; falls back to HLE or matches legacy HLE states."
                                }
                                Text(compatDesc, color = RommColors.TextMuted, style = MaterialTheme.typography.bodySmall)
                            }
                        }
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
                                            Icon(ImageVector.vectorResource(R.drawable.ic_filter_list), contentDescription = "Filter", modifier = Modifier.size(16.dp))
                                            Spacer(Modifier.width(4.dp))
                                            Text(
                                                if (raFilterQuery.isNotBlank()) "Filter: $raFilterQuery" else "Filter Key",
                                                maxLines = 1,
                                                softWrap = false,
                                                overflow = TextOverflow.Ellipsis,
                                            )
                                        }
                                        OutlinedButton(
                                            onClick = {
                                                val fq = raFilterQuery.trim()
                                                val textToCopy = if (fq.isNotEmpty()) {
                                                    raConfigEditorText.lines().filter { it.contains(fq, ignoreCase = true) }.joinToString("\n")
                                                } else {
                                                    raConfigEditorText
                                                }
                                                val cm = context.getSystemService(android.content.Context.CLIPBOARD_SERVICE) as? android.content.ClipboardManager
                                                cm?.setPrimaryClip(android.content.ClipData.newPlainText("RetroArch Config", textToCopy))
                                                val msg = if (fq.isNotEmpty()) {
                                                    val cnt = if (textToCopy.isBlank()) 0 else textToCopy.lines().size
                                                    "Copied $cnt matching line(s)"
                                                } else {
                                                    "Copied config text"
                                                }
                                                android.widget.Toast.makeText(context, msg, android.widget.Toast.LENGTH_SHORT).show()
                                            },
                                            enabled = raConfigEditorText.isNotEmpty(),
                                            contentPadding = PaddingValues(horizontal = 10.dp, vertical = 6.dp),
                                            modifier = Modifier.heightIn(min = 36.dp),
                                        ) {
                                            Text("Copy", maxLines = 1, softWrap = false)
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
                                    SwitchRow(
                                        "Left Analog as D-Pad",
                                        "D-Pad Hat vs KeyEvent is auto-detected when you bind D-Pad below. Turn ON to map the left stick to D-Pad as well.",
                                        activeProf.dpadMode.equals("analog_left", ignoreCase = true),
                                    ) { checked ->
                                        onUpdateInputProfile { it.copy(dpadMode = if (checked) "analog_left" else "hat") }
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
                                    if (editingInputProfileKey != GamepadSupport.DEFAULT_PROFILE_KEY) {
                                        OutlinedButton(
                                            onClick = { showDeleteProfileConfirm = true },
                                            colors = ButtonDefaults.outlinedButtonColors(contentColor = RommColors.BadgeConflict),
                                            modifier = Modifier.heightIn(min = 36.dp),
                                        ) {
                                            Text("Delete", fontSize = 12.sp)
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
                    if (latestRelease != null && (latestRelease.shortNotes.isNotEmpty() || latestRelease.notes.isNotBlank())) {
                        item {
                            Card(
                                modifier = Modifier.fillMaxWidth(),
                                colors = CardDefaults.cardColors(containerColor = RommColors.Surface),
                            ) {
                                Column(Modifier.fillMaxWidth().padding(14.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                                    Text("What's New in v${latestRelease.latestVersion}", color = RommColors.TextPrimary, fontWeight = FontWeight.SemiBold)
                                    if (latestRelease.shortNotes.isNotEmpty()) {
                                        latestRelease.shortNotes.forEach { bullet ->
                                            Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                                                Text("•", color = RommColors.Primary, style = MaterialTheme.typography.bodySmall, fontWeight = FontWeight.Bold)
                                                Text(bullet, color = RommColors.TextMuted, style = MaterialTheme.typography.bodySmall, modifier = Modifier.weight(1f))
                                            }
                                        }
                                    } else {
                                        Text(latestRelease.notes.take(600), color = RommColors.TextMuted, style = MaterialTheme.typography.bodySmall)
                                    }
                                    if (latestRelease.releaseUrl.isNotBlank()) {
                                        TextButton(
                                            onClick = {
                                                runCatching {
                                                    context.startActivity(Intent(Intent.ACTION_VIEW, Uri.parse(latestRelease.releaseUrl)))
                                                }
                                            },
                                            contentPadding = PaddingValues(horizontal = 0.dp, vertical = 2.dp),
                                        ) {
                                            Text("View Full Notes on GitHub", style = MaterialTheme.typography.labelMedium)
                                        }
                                    }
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


private fun formatSizeBytes(bytes: Long): String {
    return when {
        bytes >= 1024L * 1024L -> String.format("%.1f MB", bytes / (1024.0 * 1024.0))
        bytes >= 1024L -> "${bytes / 1024L} KB"
        else -> "$bytes B"
    }
}


private fun shortEmuTitle(raw: String): String {
    var s = raw.trim()
    val prefixes = listOf("Nintendo - ", "Sony - ", "Sega - ", "Atari - ", "NEC - ", "SNK - ", "Arcade - ")
    for (p in prefixes) {
        if (s.startsWith(p, ignoreCase = true)) {
            s = s.substring(p.length).trim()
            break
        }
    }
    val paren = s.indexOf(" (")
    if (paren > 0 && s.endsWith(")")) {
        return s.substring(paren + 2, s.length - 1).trim()
    }
    return s
}
