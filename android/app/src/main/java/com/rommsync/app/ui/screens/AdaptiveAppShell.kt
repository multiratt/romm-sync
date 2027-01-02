package com.rommsync.app.ui.screens

import androidx.compose.ui.res.vectorResource
import com.rommsync.app.R

import android.content.res.Configuration
import androidx.activity.compose.BackHandler
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.ui.window.DialogProperties
import androidx.compose.ui.window.Dialog
import androidx.compose.material3.Surface
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.CheckCircle
import androidx.compose.material.icons.filled.Info
import androidx.compose.material.icons.filled.Home
import androidx.compose.material.icons.filled.Search
import androidx.compose.material.icons.filled.Settings
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.NavigationBar
import androidx.compose.material3.NavigationBarItem
import androidx.compose.material3.NavigationRail
import androidx.compose.material3.NavigationRailItem
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Scaffold
import androidx.compose.material3.SnackbarData
import androidx.compose.material3.SnackbarHost
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.rommsync.app.platform.RetroArchLauncher
import com.rommsync.app.ui.components.ConfirmDialog
import com.rommsync.app.ui.components.HeaderStatusBar
import com.rommsync.app.ui.theme.RommColors
import com.rommsync.app.viewmodel.AppUiState
import com.rommsync.app.viewmodel.MainViewModel
import com.rommsync.app.viewmodel.RootTab
import com.rommsync.app.viewmodel.SubRoute

@Composable
private fun RootTab.icon(): ImageVector = when (this) {
    RootTab.HOME -> Icons.Default.Home
    RootTab.RECENT -> ImageVector.vectorResource(R.drawable.ic_history)
    RootTab.SEARCH -> Icons.Default.Search
    RootTab.DOWNLOADS -> ImageVector.vectorResource(R.drawable.ic_download_done)
    RootTab.SETTINGS -> Icons.Default.Settings
}

@Composable
fun AdaptiveAppShell(
    ui: AppUiState,
    vm: MainViewModel,
    isWideWidth: Boolean,
    onExitApp: () -> Unit,
) {
    val configuration = LocalConfiguration.current
    val context = LocalContext.current
    val isLandscape = isWideWidth || configuration.orientation == Configuration.ORIENTATION_LANDSCAPE
    val snackbarHostState = remember { SnackbarHostState() }
    var showExitConfirm by remember { mutableStateOf(false) }

    LaunchedEffect(ui.snackbarMessage) {
        val msg = ui.snackbarMessage ?: return@LaunchedEffect
        snackbarHostState.showSnackbar(msg)
        vm.clearSnackbar()
    }

    BackHandler {
        if (!vm.popBack()) {
            if (ui.activeTab != RootTab.HOME) {
                vm.selectTab(RootTab.HOME)
            } else {
                showExitConfirm = true
            }
        }
    }

    if (showExitConfirm) {
        ConfirmDialog(
            title = "Exit RomM-Sync?",
            message = "Are you sure you want to close RomM-Sync?",
            confirmText = "Exit",
            onConfirm = {
                showExitConfirm = false
                onExitApp()
            },
            onDismiss = { showExitConfirm = false },
        )
    }

    val updatePopupInfo = ui.latestRelease
    if (ui.showUpdatePopup && updatePopupInfo != null && updatePopupInfo.hasUpdate) {
        Dialog(
            onDismissRequest = { vm.dismissUpdatePopup() },
            properties = DialogProperties(usePlatformDefaultWidth = false),
        ) {
            Surface(
                color = RommColors.Surface,
                shape = RoundedCornerShape(18.dp),
                modifier = Modifier.fillMaxWidth(0.92f).widthIn(max = 520.dp),
            ) {
                Column(
                    modifier = Modifier
                        .fillMaxWidth()
                        .verticalScroll(rememberScrollState())
                        .padding(18.dp),
                    verticalArrangement = Arrangement.spacedBy(10.dp),
                ) {
                    Text(
                        "Update Available",
                        color = RommColors.Primary,
                        style = MaterialTheme.typography.titleMedium,
                        fontWeight = FontWeight.Bold,
                    )
                    Text(
                        "v${updatePopupInfo.currentVersion} → v${updatePopupInfo.latestVersion}",
                        color = RommColors.TextPrimary,
                        fontWeight = FontWeight.SemiBold,
                    )
                    if (updatePopupInfo.shortNotes.isNotEmpty()) {
                        Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
                            updatePopupInfo.shortNotes.forEach { bullet ->
                                Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                                    Text("•", color = RommColors.Primary, style = MaterialTheme.typography.bodySmall, fontWeight = FontWeight.Bold)
                                    Text(bullet, color = RommColors.TextMuted, style = MaterialTheme.typography.bodySmall, modifier = Modifier.weight(1f))
                                }
                            }
                        }
                    } else if (updatePopupInfo.notes.isNotBlank()) {
                        Text(
                            updatePopupInfo.notes.take(500),
                            color = RommColors.TextMuted,
                            style = MaterialTheme.typography.bodySmall,
                        )
                    }
                    ui.updateDownloadFraction?.let { frac ->
                        if (frac >= 0f) {
                            LinearProgressIndicator(progress = { frac }, modifier = Modifier.fillMaxWidth())
                        } else {
                            LinearProgressIndicator(modifier = Modifier.fillMaxWidth())
                        }
                        Text(ui.updateDownloadDetail, color = RommColors.TextMuted, style = MaterialTheme.typography.labelSmall)
                    }
                    Button(
                        onClick = { vm.downloadAndInstallUpdate(updatePopupInfo) },
                        enabled = ui.updateDownloadFraction == null,
                        modifier = Modifier.fillMaxWidth().heightIn(min = 42.dp),
                    ) {
                        Text("Download & Install")
                    }
                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp), modifier = Modifier.fillMaxWidth()) {
                        OutlinedButton(
                            onClick = { vm.skipUpdateVersion(updatePopupInfo.latestVersion) },
                            enabled = ui.updateDownloadFraction == null,
                            modifier = Modifier.weight(1f).heightIn(min = 40.dp),
                        ) { Text("Skip v${updatePopupInfo.latestVersion}", maxLines = 1) }
                        TextButton(
                            onClick = { vm.dismissUpdatePopup() },
                            modifier = Modifier.weight(1f).heightIn(min = 40.dp),
                        ) { Text("Later", color = RommColors.TextMuted) }
                    }
                }
            }
        }
    }

    ui.sessionDiagAlert?.let { alert ->
        AlertDialog(
            onDismissRequest = { vm.dismissSessionDiag() },
            containerColor = RommColors.Surface,
            title = {
                Text(
                    if (alert.coreMissing) "RetroArch Core Missing" else "Save State Could Not Load",
                    color = RommColors.TextPrimary,
                    fontWeight = FontWeight.Bold,
                )
            },
            text = {
                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    Text(alert.message, color = RommColors.TextMuted)
                    alert.suggestedCores.forEach { core ->
                        Button(
                            onClick = {
                                vm.dismissSessionDiag()
                                vm.launchGame(alert.romId, stateSlotKey = alert.stateSlotKey, coreOverride = core)
                            },
                            modifier = Modifier.fillMaxWidth(),
                        ) {
                            Text("Try with $core")
                        }
                    }
                    if (alert.stateLoadFailed) {
                        OutlinedButton(
                            onClick = {
                                vm.dismissSessionDiag()
                                vm.launchGame(alert.romId, stateSlotKey = "__SAVE_ONLY__")
                            },
                            modifier = Modifier.fillMaxWidth(),
                        ) {
                            Text("Continue from Battery Save (.srm)")
                        }
                    }
                    if (alert.coreMissing && ui.selectedRetroArchPkg.isNotBlank()) {
                        OutlinedButton(
                            onClick = {
                                vm.dismissSessionDiag()
                                RetroArchLauncher.buildOpenAppIntent(context, ui.selectedRetroArchPkg)?.let {
                                    context.startActivity(it)
                                }
                            },
                            modifier = Modifier.fillMaxWidth(),
                        ) {
                            Text("Open RetroArch")
                        }
                    }
                }
            },
            confirmButton = {},
            dismissButton = {
                TextButton(onClick = { vm.dismissSessionDiag() }) {
                    Text("Close", color = RommColors.TextMuted)
                }
            },
        )
    }

    val currentHeaderTitle = when (val top = ui.backStack.lastOrNull()) {
        is SubRoute.PlatformGames -> top.platform.name
        is SubRoute.GameDetail -> "Game Details"
        is SubRoute.ManageSavesStates -> "Saves & States"
        is SubRoute.Conflicts -> "Conflicts"
        null -> "RomM-Sync · ${ui.activeTab.label}"
    }

    val contentBody: @Composable () -> Unit = {
        Box(modifier = Modifier.fillMaxSize().background(RommColors.Background)) {
            when (val top = ui.backStack.lastOrNull()) {
                is SubRoute.PlatformGames -> PlatformGamesScreen(
                    platform = top.platform,
                    roms = ui.platformRoms,
                    isLandscape = isLandscape,
                    onBack = { vm.popBack() },
                    onOpenGame = { vm.openGameDetail(it) },
                )
                is SubRoute.GameDetail -> GameDetailScreen(
                    detail = ui.activeDetail,
                    availableCores = ui.availableCores,
                    downloadProgress = ui.downloadProgress,
                    missingStateError = ui.missingStateError,
                    playButtonMode = ui.config.playButtonMode,
                    isLandscape = isLandscape,
                    onBack = { vm.popBack() },
                    onPlay = { vm.launchGame(it) },
                    onPlaySaveOnly = { vm.launchGame(it, stateSlotKey = "__SAVE_ONLY__") },
                    onDownload = { id, name, fileId, downloadAll, replaceExisting -> vm.downloadAndOptionallyLaunch(id, name, launchAfter = false, fileId = fileId, downloadAll = downloadAll, replaceExisting = replaceExisting) },
                    onRefreshFiles = { id, onDone -> vm.refreshRomFiles(id, onDone) },
                    onPlayFile = { id, path -> vm.playSelectedLocalFile(id, path) },
                    onDeleteLocalFile = { id, path -> vm.deleteLocalRomFile(id, path) },
                    onCancelDownload = { vm.cancelDownload() },
                    onManageSaves = { id, name -> vm.openManageSavesStates(id, name) },
                    onSelectCore = { id, core -> vm.setCoreOverride(id, core) },
                    onDeleteLocal = { id, delSaves -> vm.deleteLocalRom(id, delSaves) },
                    onDismissMissingState = { vm.dismissMissingStateError() },
                )
                is SubRoute.ManageSavesStates -> ManageSavesStatesScreen(
                    romId = top.romId,
                    romName = top.romName,
                    initialTab = top.initialTab,
                    saves = ui.saveCatalog,
                    states = ui.stateCatalog,
                    localFiles = if (ui.activeDetail?.id == top.romId) ui.activeDetail.localFiles else emptyList(),
                    isLandscape = isLandscape,
                    selectedRetroArchPkg = ui.selectedRetroArchPkg,
                    onBack = { vm.popBack() },
                    onRefresh = { vm.refreshSaveStateCatalogs(top.romId) },
                    onSync = { vm.syncSingleRom(top.romId) },
                    onLoadPlaySave = { sv, path -> vm.switchAndPlaySaveWithFile(top.romId, sv, path) },
                    onUploadSave = { vm.uploadSave(top.romId, it) },
                    onDuplicateSave = { sv, name -> vm.duplicateSave(top.romId, sv, name, switchToNew = false) },
                    onDeleteSave = { sv, isServer -> vm.deleteSave(top.romId, sv, isServer) },
                    onLoadPlayState = { st, path -> vm.launchStateWithFile(top.romId, st.rawJson.ifBlank { st.slotKey }, "", path) },
                    onLoadPlayStateWithBios = { st, mode, path ->
                        vm.launchStateWithFile(
                            top.romId,
                            st.rawJson.ifBlank { st.slotKey },
                            mode,
                            path,
                        )
                    },
                    onUploadState = { vm.uploadState(top.romId, it) },
                    onDownloadState = { vm.downloadState(top.romId, it) },
                    onDeleteState = { st, isServer -> vm.deleteState(top.romId, st, isServer) },
                )
                is SubRoute.Conflicts -> ConflictResolverScreen(
                    conflicts = ui.conflicts,
                    onBack = { vm.popBack() },
                    onResolve = { c, choice -> vm.resolveConflict(c, choice) },
                )
                null -> when (ui.activeTab) {
                    RootTab.HOME -> HomeScreen(
                        platforms = ui.platforms,
                        recentCount = ui.recentGames.size,
                        downloadedCount = ui.dashboard.downloadedCount,
                        homeLayout = ui.config.homeLayout,
                        isLandscape = isLandscape,
                        onOpenRecent = { vm.selectTab(RootTab.RECENT) },
                        onOpenSearch = { vm.selectTab(RootTab.SEARCH) },
                        onOpenDownloads = { vm.selectTab(RootTab.DOWNLOADS) },
                        onOpenSettings = { vm.selectTab(RootTab.SETTINGS) },
                        onOpenPlatform = { vm.openPlatform(it) },
                    )
                    RootTab.RECENT -> RecentScreen(
                        entries = ui.recentGames,
                        playButtonMode = ui.config.playButtonMode,
                        deviceName = ui.config.deviceName,
                        downloadProgress = ui.downloadProgress,
                        isLandscape = isLandscape,
                        loading = ui.recentLoading,
                        errorMessage = ui.recentError,
                        onRefresh = { vm.refreshRecentGames(forceNetwork = true) },
                        onOpenGame = { vm.openGameDetail(it) },
                        onContinuePlay = { item ->
                            if (item.downloaded) vm.launchGame(item.romId)
                            else vm.downloadAndOptionallyLaunch(item.romId, item.romName, launchAfter = true)
                        },
                    )
                    RootTab.SEARCH -> SearchScreen(
                        query = ui.searchQuery,
                        results = ui.searchResults,
                        onQueryChange = { vm.updateSearchQuery(it) },
                        onOpenGame = { vm.openGameDetail(it) },
                    )
                    RootTab.DOWNLOADS -> DownloadsScreen(
                        downloadedRoms = ui.downloadedRoms,
                        downloadProgress = ui.downloadProgress,
                        isLandscape = isLandscape,
                        onCancelDownload = { vm.cancelDownload() },
                        onOpenGame = { vm.openGameDetail(it) },
                        onDeleteLocal = { id, delSaves -> vm.deleteLocalRom(id, delSaves) },
                    )
                    RootTab.SETTINGS -> SettingsScreen(
                        config = ui.config,
                        installedRetroArch = ui.installedRetroArch,
                        selectedRetroArchPkg = ui.selectedRetroArchPkg,
                        manageRetroArchConfig = ui.manageRetroArchConfig,
                        forceCleanRetroArchExit = ui.forceCleanRetroArchExit,
                        raMenuScale = ui.raMenuScale,
                        biosEntries = ui.biosEntries,
                        biosOverview = ui.biosOverview,
                        requiredCores = ui.requiredCores,
                        logsText = ui.logsText,
                        raConfigFiles = ui.raConfigFiles,
                        selectedRaConfigPath = ui.selectedRaConfigPath,
                        raConfigLoadedText = ui.raConfigLoadedText,
                        raConfigEditorText = ui.raConfigEditorText,
                        pendingZipImportName = ui.pendingZipImportName,
                        zipImportPreview = ui.zipImportPreview,
                        onUpdateConfig = { vm.updateConfig(it) },
                        onSelectRetroArchPkg = { vm.selectRetroArchPackage(it) },
                        onSetManageRetroArchConfig = { vm.setManageRetroArchConfig(it) },
                        onSetForceCleanRetroArchExit = { vm.setForceCleanRetroArchExit(it) },
                        onSetRaMenuScale = { vm.setRaMenuScale(it) },
                        onSyncRequiredCores = { vm.syncRequiredCores() },
                        onOpenRetroArch = { vm.openRetroArchApp() },
                        onDownloadAndroidCore = { vm.downloadAndroidCore(it) },
                        onRollbackAndroidCore = { vm.rollbackAndroidCore(it) },
                        onDownloadAllAndroidCores = { reinstall -> vm.downloadAllAndroidCores(reinstall) },
                        onSmartSyncAllBios = { vm.smartSyncAllBios() },
                        onSyncSingleBios = { vm.syncSingleBios(it) },
                        onUploadSingleBios = { vm.uploadSingleBios(it) },
                        onDeleteLocalBios = { vm.deleteLocalBios(it) },
                        onImportBiosUri = { uri, platId, subDir, upSrv, allowOv, allowCustom -> vm.importBiosUri(uri, platId, subDir, upSrv, allowOv, allowCustom) },
                        onRefreshRaConfigs = { vm.refreshRetroArchConfigFiles() },
                        onSelectRaConfigFile = { vm.loadRetroArchConfigFile(it) },
                        onEditRaConfigText = { vm.updateRaConfigEditorText(it) },
                        onSaveRaConfig = { vm.saveCurrentRetroArchConfig() },
                        onRestoreRaConfigBackup = { vm.restoreCurrentRetroArchConfigBackup() },
                        onDeleteRaConfig = { vm.deleteCurrentRetroArchConfig() },
                        onResetRaSessionConfig = { vm.resetCurrentRetroArchSessionConfig() },
                        onExportRaZip = { mode -> vm.exportRetroArchConfigZip(mode) },
                        onApplyRecommendedSaveConfig = { vm.applyRecommendedSaveConfig() },
                        onCreateRaConfigFile = { core, kind -> vm.createRetroArchConfigFile(core, kind) },
                        onPickZipUri = { vm.startZipImportFromUri(it) },
                        onChangeZipImportMode = { vm.changeZipImportMode(it) },
                        onConfirmZipImport = { vm.confirmZipImport() },
                        onDismissZipImport = { vm.dismissZipImport() },
                        onRefreshLogs = { vm.refreshLogs() },
                        onCopyLogs = { vm.copyLogsToClipboard() },
                        latestRelease = ui.latestRelease,
                        updateCheckBusy = ui.updateCheckBusy,
                        updateStatusText = ui.updateStatusText,
                        updateDownloadFraction = ui.updateDownloadFraction,
                        updateDownloadDetail = ui.updateDownloadDetail,
                        downloadedApkPath = ui.downloadedApkPath,
                        needsInstallPermission = ui.needsInstallPermission,
                        localRomCount = ui.dashboard.downloadedCount,
                        pendingCount = ui.dashboard.pendingCount,
                        syncHistory = ui.syncHistory,
                        onScanLocalLibrary = { vm.scanLocalLibrary() },
                        onSyncNow = { vm.syncNow() },
                        onRefreshSyncHistory = { vm.refreshSyncHistory() },
                        onCheckUpdates = { vm.checkForUpdates(manual = true) },
                        onDownloadInstallUpdate = { info -> vm.downloadAndInstallUpdate(info) },
                        onInstallDownloadedApk = { vm.installDownloadedApk() },
                        onClearSkippedUpdate = { vm.clearSkippedUpdate() },
                        onExportLogs = { mode -> vm.exportLogsToTxt(mode) },
                        onClearLogs = { vm.clearLogs() },
                        connectedControllers = ui.connectedControllers,
                        inputProfiles = ui.inputProfiles,
                        editingInputProfileKey = ui.editingInputProfileKey,
                        activeInputProfileMode = ui.activeInputProfileMode,
                        capturingInputAction = ui.capturingInputAction,
                        testingControllerInput = ui.testingControllerInput,
                        lastTestedInputText = ui.lastTestedInputText,
                        onRefreshControllers = { vm.refreshControllers() },
                        onSelectInputProfile = { vm.selectEditingInputProfile(it) },
                        onToggleInputProfileLock = { vm.toggleInputProfileLock() },
                        onUpdateInputProfile = { updater -> vm.updateEditingInputProfile(updater) },
                        onResetInputProfile = { vm.resetEditingInputProfile() },
                        onDeleteInputProfile = { vm.deleteEditingInputProfile() },
                        onStartNavCapture = { vm.startNavCapture(it) },
                        onCancelNavCapture = { vm.cancelNavCapture() },
                        onClearNavBinding = { vm.clearNavBinding(it) },
                        onSetTestingControllerInput = { vm.setTestingControllerInput(it) },
                        onLogout = { vm.logout() },
                    )
                }
            }

            if (ui.busyMessage != null) {
                Box(
                    modifier = Modifier.fillMaxSize().background(RommColors.Background.copy(alpha = 0.72f)),
                    contentAlignment = Alignment.Center,
                ) {
                    Column(horizontalAlignment = Alignment.CenterHorizontally) {
                        CircularProgressIndicator(color = RommColors.Primary)
                        Text(ui.busyMessage, color = RommColors.TextPrimary, modifier = Modifier.padding(top = 12.dp))
                    }
                }
            }
        }
    }

    Scaffold(
        containerColor = RommColors.Background,
        snackbarHost = { SnackbarHost(snackbarHostState) { data -> ModernToastBanner(data) } },
        bottomBar = {
            if (!isLandscape) {
                NavigationBar(containerColor = RommColors.Surface) {
                    RootTab.entries.forEach { tab ->
                        NavigationBarItem(
                            selected = ui.activeTab == tab && ui.backStack.isEmpty(),
                            onClick = { vm.selectTab(tab) },
                            icon = { Icon(tab.icon(), contentDescription = tab.label) },
                            label = { Text(tab.label, maxLines = 1, overflow = TextOverflow.Ellipsis, softWrap = false) },
                        )
                    }
                }
            }
        },
    ) { innerPadding ->
        Row(modifier = Modifier.fillMaxSize().padding(innerPadding)) {
            if (isLandscape) {
                NavigationRail(
                    containerColor = RommColors.Surface,
                    modifier = Modifier.fillMaxHeight(),
                ) {
                    RootTab.entries.forEach { tab ->
                        NavigationRailItem(
                            selected = ui.activeTab == tab && ui.backStack.isEmpty(),
                            onClick = { vm.selectTab(tab) },
                            icon = { Icon(tab.icon(), contentDescription = tab.label) },
                            label = { Text(tab.label, maxLines = 1, overflow = TextOverflow.Ellipsis, softWrap = false) },
                        )
                    }
                }
            }
            Column(modifier = Modifier.weight(1f).fillMaxHeight()) {
                HeaderStatusBar(
                    title = currentHeaderTitle,
                    online = ui.dashboard.online,
                    conflictCount = ui.dashboard.conflictCount,
                    pendingCount = ui.dashboard.pendingCount,
                    showClock = ui.config.showHeaderClock,
                    showBattery = ui.config.showHeaderBattery,
                    onSyncClick = { vm.syncNow() },
                    onConflictsClick = { vm.openConflicts() },
                    onQueueClick = { vm.flushQueueNow() },
                    isSyncing = ui.isBackgroundSyncing,
                    modifier = Modifier.fillMaxWidth(),
                )
                contentBody()
            }
        }
    }
}

@Composable
private fun ModernToastBanner(data: SnackbarData) {
    val msg = data.visuals.message
    val lower = msg.lowercase()
    val (accent, icon) = when {
        "failed" in lower || "error" in lower || "could not" in lower || "missing" in lower || "not installed" in lower ->
            RommColors.BadgeConflict to ImageVector.vectorResource(R.drawable.ic_error_outline)
        "conflict" in lower || "warning" in lower || "offline" in lower || "cancel" in lower || "allow " in lower ->
            RommColors.BadgeQueue to ImageVector.vectorResource(R.drawable.ic_warning_amber)
        "sync done" in lower || "synced" in lower || "downloaded" in lower || "uploaded" in lower ||
            "saved" in lower || "applied" in lower || "exported" in lower || "imported" in lower ||
            "connected" in lower || "cleared" in lower || "removed" in lower || "duplicated" in lower ||
            "resolved" in lower || "core set" in lower || "up to date" in lower ||
            "already on latest" in lower || "signed out" in lower ->
            RommColors.BadgeSync to Icons.Default.CheckCircle
        else ->
            RommColors.Primary to Icons.Default.Info
    }

    Box(
        modifier = Modifier
            .fillMaxWidth()
            .padding(horizontal = 16.dp, vertical = 10.dp),
        contentAlignment = Alignment.Center,
    ) {
        Surface(
            shape = RoundedCornerShape(14.dp),
            color = Color(0xFF1C2230),
            border = BorderStroke(1.dp, RommColors.Border),
            shadowElevation = 8.dp,
            modifier = Modifier
                .fillMaxWidth()
                .widthIn(max = 520.dp)
                .clickable { data.dismiss() },
        ) {
            Row(
                modifier = Modifier.padding(horizontal = 12.dp, vertical = 11.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                Box(
                    modifier = Modifier
                        .width(3.dp)
                        .height(22.dp)
                        .clip(RoundedCornerShape(2.dp))
                        .background(accent),
                )
                Icon(
                    imageVector = icon,
                    contentDescription = null,
                    tint = accent,
                    modifier = Modifier.size(20.dp),
                )
                Text(
                    text = msg,
                    color = RommColors.TextPrimary,
                    style = MaterialTheme.typography.bodyMedium,
                    fontWeight = FontWeight.Medium,
                    maxLines = 2,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f),
                )
                data.visuals.actionLabel?.let { label ->
                    TextButton(onClick = { data.performAction() }) {
                        Text(label, color = accent, fontWeight = FontWeight.SemiBold)
                    }
                }
            }
        }
    }
}
