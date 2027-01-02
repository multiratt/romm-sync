package com.rommsync.app.viewmodel

import android.app.Application
import com.rommsync.app.data.BIOSOverviewDTO
import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import android.content.Intent
import android.net.ConnectivityManager
import android.net.Network
import android.net.Uri
import com.rommsync.app.data.ReleaseInfoDTO
import androidx.core.content.FileProvider
import android.provider.Settings
import android.os.Build
import android.os.Environment
import android.provider.OpenableColumns
import androidx.lifecycle.AndroidViewModel
import com.rommsync.app.BuildConfig
import java.io.File
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale
import androidx.lifecycle.viewModelScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import com.rommsync.app.data.BIOSEntryDTO
import com.rommsync.app.data.ConfigDTO
import com.rommsync.app.data.ConfigPatchDTO
import com.rommsync.app.data.CoreCompatEntryDTO
import com.rommsync.app.data.DashboardStatusDTO
import com.rommsync.app.data.ExternalLaunchSpec
import com.rommsync.app.data.MissingStateErrorDTO
import com.rommsync.app.data.PlatformDTO
import com.rommsync.app.data.RecentGameDTO
import com.rommsync.app.data.RequiredCoreDTO
import com.rommsync.app.data.RetroArchConfigFileDTO
import com.rommsync.app.data.RomDetailDTO
import com.rommsync.app.data.RomSummaryDTO
import com.rommsync.app.data.RommCoreRepository
import com.rommsync.app.data.SaveEntryDTO
import com.rommsync.app.data.StateEntryDTO
import com.rommsync.app.data.SyncConflictDTO
import com.rommsync.app.data.SyncHistoryEntryDTO
import com.rommsync.app.data.ZipImportPreviewDTO
import com.rommsync.app.platform.GameSessionSyncService
import com.rommsync.app.platform.AndroidInputProfile
import com.rommsync.app.platform.ConnectedController
import com.rommsync.app.platform.GamepadSupport
import com.rommsync.app.platform.RetroArchInstall
import com.rommsync.app.platform.RetroArchLauncher
import com.rommsync.app.platform.StoragePermissionHelper

enum class RootTab(val label: String) {
    HOME("Home"),
    RECENT("Recent"),
    SEARCH("Search"),
    DOWNLOADS("Downloads"),
    SETTINGS("Settings"),
}

sealed interface SubRoute {
    data class PlatformGames(val platform: PlatformDTO) : SubRoute
    data class GameDetail(val romId: Int) : SubRoute
    data class ManageSavesStates(val romId: Int, val romName: String, val initialTab: Int = 0) : SubRoute
    data object Conflicts : SubRoute
}

data class DownloadProgressState(
    val romId: Int,
    val romName: String,
    val stage: String,
    val fraction: Float,
    val detail: String,
)

data class SessionDiagAlert(
    val romId: Int,
    val coreName: String,
    val stateSlotKey: String,
    val stateLoadFailed: Boolean,
    val coreMissing: Boolean,
    val message: String,
    val suggestedCores: List<String>,
)

data class AppUiState(
    val initialized: Boolean = false,
    val hasStoragePermission: Boolean = false,
    val config: ConfigDTO = ConfigDTO(),
    val dashboard: DashboardStatusDTO = DashboardStatusDTO(),
    val activeTab: RootTab = RootTab.HOME,
    val backStack: List<SubRoute> = emptyList(),
    val busyMessage: String? = null,
    val snackbarMessage: String? = null,
    val loginError: String? = null,
    val platforms: List<PlatformDTO> = emptyList(),
    val platformRoms: List<RomSummaryDTO> = emptyList(),
    val recentGames: List<RecentGameDTO> = emptyList(),
    val recentLoading: Boolean = false,
    val recentError: String? = null,
    val syncHistory: List<SyncHistoryEntryDTO> = emptyList(),
    val searchQuery: String = "",
    val searchResults: List<RomSummaryDTO> = emptyList(),
    val downloadedRoms: List<RomSummaryDTO> = emptyList(),
    val activeDetail: RomDetailDTO? = null,
    val availableCores: List<String> = emptyList(),
    val saveCatalog: List<SaveEntryDTO> = emptyList(),
    val stateCatalog: List<StateEntryDTO> = emptyList(),
    val conflicts: List<SyncConflictDTO> = emptyList(),
    val biosEntries: List<Pair<BIOSEntryDTO, String>> = emptyList(),
    val biosOverview: BIOSOverviewDTO = BIOSOverviewDTO(),
    val coreCompatEntries: List<CoreCompatEntryDTO> = emptyList(),
    val requiredCores: List<RequiredCoreDTO> = emptyList(),
    val logsText: String = "",
    val downloadProgress: DownloadProgressState? = null,
    val installedRetroArch: List<RetroArchInstall> = emptyList(),
    val selectedRetroArchPkg: String = "",
    val manageRetroArchConfig: Boolean = true,
    val forceCleanRetroArchExit: Boolean = true,
    val raMenuScale: String = "",
    val activeSessionId: String? = null,
    val activeSessionRomId: Int = 0,
    val isBackgroundSyncing: Boolean = false,
    val missingStateError: MissingStateErrorDTO? = null,
    val sessionDiagAlert: SessionDiagAlert? = null,
    val raConfigFiles: List<RetroArchConfigFileDTO> = emptyList(),
    val selectedRaConfigPath: String = "",
    val raConfigLoadedText: String = "",
    val raConfigEditorText: String = "",
    val pendingZipImportPath: String? = null,
    val pendingZipImportName: String = "",
    val zipImportPreview: ZipImportPreviewDTO? = null,
    val latestRelease: ReleaseInfoDTO? = null,
    val showUpdatePopup: Boolean = false,
    val updateCheckBusy: Boolean = false,
    val updateStatusText: String = "",
    val updateDownloadFraction: Float? = null,
    val updateDownloadDetail: String = "",
    val downloadedApkPath: String? = null,
    val needsInstallPermission: Boolean = false,
    val connectedControllers: List<ConnectedController> = emptyList(),
    val inputProfiles: Map<String, AndroidInputProfile> = emptyMap(),
    val editingInputProfileKey: String = GamepadSupport.DEFAULT_PROFILE_KEY,
    val activeInputProfileMode: String = "",
    val capturingInputAction: String? = null,
    val testingControllerInput: Boolean = false,
    val lastTestedInputText: String = "",
)

class MainViewModel(application: Application) : AndroidViewModel(application) {
    private val prefs = application.getSharedPreferences("rommsync_android_prefs", Context.MODE_PRIVATE)
    private val _state = MutableStateFlow(AppUiState())
    val state: StateFlow<AppUiState> = _state.asStateFlow()

    private var downloadJob: Job? = null
    private var searchJob: Job? = null
    private var activeSessionLaunchedAtMs: Long = 0L
    private var activeSessionSawPause: Boolean = false
    private var lastLaunchStateSlotKey: String = ""
    private var launchInProgress: Boolean = false
    private var pendingLaunchIntent: Intent? = null
    private var retriedBounceLaunch: Boolean = false
    private var lastOnlineCheckAtMs: Long = 0L
    @Volatile private var initialProbeDone: Boolean = false
    private var bgSyncRunning: Boolean = false
    private var bgSyncPending: Boolean = false
    private var lastRecentRefreshAtMs: Long = 0L
    private var lastUpdateCheckAtMs: Long = 0L
    private var periodicUpdateJob: Job? = null
    @Volatile private var hostInForeground: Boolean = true
    private val updateCheckIntervalMs: Long = 15L * 60L * 1000L
    private var networkCallback: ConnectivityManager.NetworkCallback? = null

    init {
        registerNetworkMonitor()
        bootstrap()
    }

    private fun registerNetworkMonitor() {
        runCatching {
            val cm = getApplication<Application>().getSystemService(Context.CONNECTIVITY_SERVICE) as? ConnectivityManager ?: return
            val cb = object : ConnectivityManager.NetworkCallback() {
                override fun onAvailable(network: Network) {
                    val cur = _state.value
                    if (initialProbeDone && cur.initialized && cur.config.isConfigured) {
                        refreshOnlineAndDashboard(triggerReconnectSync = true)
                    }
                }
            }
            cm.registerDefaultNetworkCallback(cb)
            networkCallback = cb
        }
    }

    override fun onCleared() {
        periodicUpdateJob?.cancel()
        periodicUpdateJob = null
        networkCallback?.let { cb ->
            runCatching {
                val cm = getApplication<Application>().getSystemService(Context.CONNECTIVITY_SERVICE) as? ConnectivityManager
                cm?.unregisterNetworkCallback(cb)
            }
        }
        networkCallback = null
        super.onCleared()
    }

    fun refreshPermissionsAndInit() {
        hostInForeground = true
        val ctx = getApplication<Application>()
        val granted = StoragePermissionHelper.hasAllFilesAccess()
        val raList = RetroArchLauncher.detectInstalled(ctx)
        val savedPkg = prefs.getString("retroarch_pkg", "").orEmpty()
        val chosenPkg = RetroArchLauncher.preferredPackage(ctx, savedPkg).orEmpty()
        _state.update {
            it.copy(
                hasStoragePermission = granted,
                installedRetroArch = raList,
                selectedRetroArchPkg = chosenPkg,
            )
        }
        if (granted && !_state.value.initialized) {
            bootstrap()
        } else if (granted) {
            StoragePermissionHelper.ensureDirectories()
        }
    }

    private fun bootstrap() {
        val ctx = getApplication<Application>()
        val granted = StoragePermissionHelper.hasAllFilesAccess()
        val raList = RetroArchLauncher.detectInstalled(ctx)
        val savedPkg = prefs.getString("retroarch_pkg", "").orEmpty()
        val chosenPkg = RetroArchLauncher.preferredPackage(ctx, savedPkg).orEmpty()
        val manageCfg = prefs.getBoolean("manage_ra_config_v6", false)
        val forceCleanExit = prefs.getBoolean("ra_quit_on_leave", true)
        val menuScale = prefs.getString("ra_menu_scale_v2", "").orEmpty()
        val savedProfiles = GamepadSupport.deserializeProfiles(prefs.getString("input_profiles_json", null))
        val savedActiveMode = prefs.getString("active_input_profile_mode", "").orEmpty()
        val connectedPads = runCatching { GamepadSupport.detectConnectedControllers() }.getOrDefault(emptyList())
        val initialProfileKey = GamepadSupport.effectiveProfileKey(savedActiveMode, savedProfiles, connectedPads)

        viewModelScope.launch {
            runCatching {
                RommCoreRepository.ensureInitialized(ctx)
                val raVer = raList.firstOrNull { it.packageName == chosenPkg }?.versionName
                if (!raVer.isNullOrBlank()) RommCoreRepository.setRetroArchVersion(raVer)
                RommCoreRepository.setAndroidRetroArchPrefs(menuScale)
                val cfg = RommCoreRepository.getConfig()
                val initProf = savedProfiles[initialProfileKey] ?: AndroidInputProfile(buttonLayout = cfg.buttonLayout.ifBlank { "auto" })
                val initLayout = GamepadSupport.resolvedLayout(initProf, connectedPads, cfg.buttonLayout)
                RommCoreRepository.setAndroidInputOverrides(GamepadSupport.buildRetroArchAndroidInputLines(initProf, initLayout))
                logInputEvent("bootstrap count=${connectedPads.size} activeProfile=\"$initialProfileKey\" override=${initProf.overrideInGame} pads=[${connectedPads.joinToString(", ") { GamepadSupport.describeController(it) }}]")
                val dash = RommCoreRepository.getDashboard()
                _state.update {
                    it.copy(
                        initialized = true,
                        hasStoragePermission = granted,
                        config = cfg,
                        dashboard = dash,
                        installedRetroArch = raList,
                        selectedRetroArchPkg = chosenPkg,
                        manageRetroArchConfig = manageCfg,
                        forceCleanRetroArchExit = forceCleanExit,
                        raMenuScale = menuScale,
                        connectedControllers = connectedPads,
                        inputProfiles = savedProfiles,
                        editingInputProfileKey = initialProfileKey,
                        activeInputProfileMode = savedActiveMode,
                    )
                }
                if (cfg.isConfigured) {
                    loadInitialData()
                }
                checkForUpdates(manual = false)
                startPeriodicUpdateChecks()
            }.onFailure { err ->
                _state.update {
                    it.copy(
                        initialized = true,
                        hasStoragePermission = granted,
                        snackbarMessage = "Init failed: ${err.message}",
                    )
                }
            }
        }
    }

    fun loadInitialData() {
        viewModelScope.launch {
            // Render cached SQLite data immediately before hitting the network.
            refreshLocalLists()
            if (_state.value.recentGames.isEmpty()) {
                runCatching { RommCoreRepository.listRecentGamesCached(30) }
                    .onSuccess { cached ->
                        if (cached.isNotEmpty()) {
                            _state.update { it.copy(recentGames = cached) }
                        }
                    }
            }
            // Perform a single cold-start connectivity probe without triggering reconnect sync.
            runCatching { RommCoreRepository.checkOnline() }
            lastOnlineCheckAtMs = System.currentTimeMillis()
            initialProbeDone = true
            val dash = runCatching { RommCoreRepository.getDashboard() }.getOrDefault(_state.value.dashboard)
            val conflicts = runCatching { RommCoreRepository.listConflicts() }.getOrDefault(_state.value.conflicts)
            _state.update { it.copy(dashboard = dash, conflicts = conflicts) }

            // When Auto-Sync on App Start is OFF, stop here — do not hit catalog, BIOS, or saves APIs.
            if (!dash.online || !_state.value.config.autoSyncOnStartup) {
                if (dash.online && _state.value.activeTab == RootTab.RECENT) {
                    refreshRecentGames(forceNetwork = true)
                }
                return@launch
            }
            var changed = false
            runCatching {
                RommCoreRepository.refreshCatalog {}
                changed = true
            }
            if (_state.value.config.biosSyncMode != "off") {
                runCatching { RommCoreRepository.smartSyncAllBios(_state.value.config.biosSyncMode) {} }
            }
            runCatching {
                val res = RommCoreRepository.syncAll {}
                if (res.conflicts.isNotEmpty() || res.uploaded > 0 || res.downloaded > 0) {
                    changed = true
                }
            }
            if (changed) {
                refreshLocalLists()
                refreshRecentGames(forceNetwork = true)
                refreshOnlineAndDashboard()
            }
        }
    }

    fun refreshOnlineAndDashboard(triggerReconnectSync: Boolean = false) {
        viewModelScope.launch {
            runCatching {
                val status = RommCoreRepository.checkOnline()
                lastOnlineCheckAtMs = System.currentTimeMillis()
                val dash = RommCoreRepository.getDashboard()
                val conflicts = RommCoreRepository.listConflicts()
                val hadStaleOfflineBadge = dash.online && _state.value.recentGames.any { it.badge == "OFFLINE" }
                _state.update { it.copy(dashboard = dash, conflicts = conflicts) }
                if (triggerReconnectSync && status.changed && _state.value.config.autoSyncOnReconnect &&
                    (dash.pendingCount > 0 || dash.pendingSessionCount > 0)
                ) {
                    startBackgroundQueueSync()
                }
                if (status.changed || hadStaleOfflineBadge) {
                    refreshLocalLists()
                    if (_state.value.activeTab == RootTab.RECENT) {
                        refreshRecentGames(forceNetwork = true)
                    }
                }
            }
        }
    }

    fun refreshLocalLists() {
        viewModelScope.launch {
            runCatching {
                val plats = RommCoreRepository.listPlatforms()
                val dl = RommCoreRepository.listRoms(downloadedOnly = true)
                val conflicts = RommCoreRepository.listConflicts()
                val dash = RommCoreRepository.getDashboard()
                val cur = _state.value
                val platRoute = cur.backStack.lastOrNull { it is SubRoute.PlatformGames } as? SubRoute.PlatformGames
                val platRoms = if (platRoute != null) RommCoreRepository.listRoms(platformId = platRoute.platform.id) else cur.platformRoms
                val searchRes = if (cur.searchQuery.isNotBlank()) RommCoreRepository.listRoms(query = cur.searchQuery) else cur.searchResults
                _state.update {
                    it.copy(
                        platforms = plats,
                        downloadedRoms = dl,
                        conflicts = conflicts,
                        dashboard = dash,
                        platformRoms = platRoms,
                        searchResults = searchRes,
                    )
                }
            }
        }
    }

    fun refreshRecentGames(forceNetwork: Boolean = false) {
        viewModelScope.launch {
            // Show local cached recent list immediately when empty.
            if (_state.value.recentGames.isEmpty()) {
                runCatching { RommCoreRepository.listRecentGamesCached(30) }
                    .onSuccess { cached ->
                        if (cached.isNotEmpty()) {
                            _state.update { it.copy(recentGames = cached) }
                        }
                    }
            }
            val now = System.currentTimeMillis()
            val cur = _state.value
            val hasOfflineBadge = cur.recentGames.any { it.badge == "OFFLINE" }
            val stale = (now - lastRecentRefreshAtMs) > 30_000L
            val shouldFetch = forceNetwork || cur.recentGames.isEmpty() || stale || hasOfflineBadge
            if (!shouldFetch) return@launch
            if (!forceNetwork && !cur.dashboard.online && cur.recentGames.isNotEmpty() && !hasOfflineBadge) {
                return@launch
            }
            _state.update { it.copy(recentLoading = true, recentError = null) }
            runCatching {
                val rec = RommCoreRepository.listRecentGamesOnline(30)
                val dash = runCatching { RommCoreRepository.getDashboard() }.getOrDefault(_state.value.dashboard)
                if (dash.online) lastRecentRefreshAtMs = System.currentTimeMillis()
                val errMsg = if (!dash.online && forceNetwork) "Offline — showing cached recent games" else null
                _state.update { it.copy(recentGames = rec, dashboard = dash, recentLoading = false, recentError = errMsg) }
            }.onFailure { err ->
                _state.update { it.copy(recentLoading = false, recentError = "Failed to load recent games: ${err.message}") }
            }
        }
    }

    fun flushQueueNow() {
        val dash = _state.value.dashboard
        if (dash.pendingCount > 0 || dash.pendingSessionCount > 0) {
            startBackgroundQueueSync()
        } else {
            syncNow()
        }
    }

    fun refreshSyncHistory() {
        viewModelScope.launch {
            runCatching { RommCoreRepository.listSyncHistory(30) }
                .onSuccess { history -> _state.update { it.copy(syncHistory = history) } }
                .onFailure { err -> RommCoreRepository.logMessage("listSyncHistory failed: ${err.message}") }
        }
    }

    fun refreshLists() {
        refreshLocalLists()
        refreshRecentGames(forceNetwork = false)
    }

    fun loginPassword(url: String, user: String, pass: String, insecure: Boolean) {
        viewModelScope.launch {
            _state.update { it.copy(busyMessage = "Signing in...", loginError = null) }
            runCatching {
                val cfg = RommCoreRepository.loginPassword(url, user, pass, insecure)
                _state.update { it.copy(config = cfg, busyMessage = "Syncing library...") }
                RommCoreRepository.refreshCatalog { msg ->
                    _state.update { it.copy(busyMessage = msg) }
                }
                _state.update { it.copy(busyMessage = null) }
                loadInitialData()
            }.onFailure { err ->
                _state.update { it.copy(busyMessage = null, loginError = err.message ?: "Login failed") }
            }
        }
    }

    fun loginToken(url: String, token: String, insecure: Boolean) {
        viewModelScope.launch {
            _state.update { it.copy(busyMessage = "Verifying token...", loginError = null) }
            runCatching {
                val cfg = RommCoreRepository.loginToken(url, token, insecure)
                _state.update { it.copy(config = cfg, busyMessage = "Syncing library...") }
                RommCoreRepository.refreshCatalog { msg ->
                    _state.update { it.copy(busyMessage = msg) }
                }
                _state.update { it.copy(busyMessage = null) }
                loadInitialData()
            }.onFailure { err ->
                _state.update { it.copy(busyMessage = null, loginError = err.message ?: "Token login failed") }
            }
        }
    }

    fun applyQrSetup(payload: String) {
        viewModelScope.launch {
            _state.update { it.copy(busyMessage = "Applying QR login...", loginError = null) }
            runCatching {
                val cfg = RommCoreRepository.applyQrSetup(payload)
                _state.update { it.copy(config = cfg, busyMessage = "Syncing library...") }
                RommCoreRepository.refreshCatalog { msg ->
                    _state.update { it.copy(busyMessage = msg) }
                }
                _state.update { it.copy(busyMessage = null, snackbarMessage = "Connected to server") }
                loadInitialData()
            }.onFailure { err ->
                _state.update { it.copy(busyMessage = null, loginError = err.message ?: "QR setup failed") }
            }
        }
    }

    fun logout() {
        viewModelScope.launch {
            runCatching {
                RommCoreRepository.logout()
                val cfg = RommCoreRepository.getConfig()
                _state.update {
                    it.copy(
                        config = cfg,
                        backStack = emptyList(),
                        activeTab = RootTab.HOME,
                        snackbarMessage = "Signed out",
                    )
                }
            }
        }
    }

    fun scanLocalLibrary() {
        viewModelScope.launch {
            _state.update { it.copy(busyMessage = "Scanning local ROM folders...") }
            runCatching {
                val sum = RommCoreRepository.scanLocalLibrary { msg ->
                    _state.update { it.copy(busyMessage = msg) }
                }
                refreshLists()
                refreshSyncHistory()
                _state.value.activeDetail?.let { openGameDetail(it.id, pushRoute = false) }
                _state.update {
                    it.copy(
                        busyMessage = null,
                        snackbarMessage = "Local library: ${sum.linked} linked, ${sum.pruned} pruned (${sum.localTotal} local)",
                    )
                }
            }.onFailure { err ->
                _state.update { it.copy(busyMessage = null, snackbarMessage = "Local scan failed: ${err.message}") }
            }
        }
    }

    fun syncNow() {
        viewModelScope.launch {
            _state.update { it.copy(busyMessage = "Syncing with RomM...") }
            runCatching {
                RommCoreRepository.checkOnline()
                RommCoreRepository.refreshCatalog { msg ->
                    _state.update { it.copy(busyMessage = msg) }
                }
                val res = RommCoreRepository.syncAll { msg ->
                    _state.update { it.copy(busyMessage = msg) }
                }
                refreshLists()
                refreshSyncHistory()
                _state.value.activeDetail?.let { openGameDetail(it.id, pushRoute = false) }
                val msg = buildString {
                    append("Sync done")
                    if (res.conflicts.isNotEmpty()) append(" · ${res.conflicts.size} conflict(s)")
                    if (res.errors.isNotEmpty()) append(" · ${res.errors.size} error(s)")
                }
                _state.update { it.copy(busyMessage = null, snackbarMessage = msg) }
            }.onFailure { err ->
                _state.update { it.copy(busyMessage = null, snackbarMessage = "Sync failed: ${err.message}") }
            }
        }
    }

    fun selectTab(tab: RootTab) {
        _state.update { it.copy(activeTab = tab, backStack = emptyList()) }
        when (tab) {
            RootTab.HOME, RootTab.DOWNLOADS -> refreshLocalLists()
            RootTab.RECENT -> refreshRecentGames(
                forceNetwork = _state.value.recentGames.isEmpty() || _state.value.recentGames.any { it.badge == "OFFLINE" }
            )
            RootTab.SETTINGS -> loadSettingsExtras()
            RootTab.SEARCH -> Unit
        }
    }

    fun openPlatform(platform: PlatformDTO) {
        _state.update { it.copy(backStack = it.backStack + SubRoute.PlatformGames(platform), platformRoms = emptyList()) }
        viewModelScope.launch {
            runCatching {
                val roms = RommCoreRepository.listRoms(platformId = platform.id)
                _state.update { it.copy(platformRoms = roms) }
            }
        }
    }

    fun openGameDetail(romId: Int, pushRoute: Boolean = true) {
        if (pushRoute) {
            _state.update { it.copy(backStack = it.backStack + SubRoute.GameDetail(romId)) }
        }
        viewModelScope.launch {
            runCatching {
                val detail = RommCoreRepository.getRomDetail(romId)
                val cores = RommCoreRepository.getAvailableCores(detail.platformDir)
                _state.update { it.copy(activeDetail = detail, availableCores = cores) }
            }.onFailure { err ->
                _state.update { it.copy(snackbarMessage = "Load detail failed: ${err.message}") }
            }
        }
    }

    fun openManageSavesStates(romId: Int, romName: String, initialTab: Int = 0) {
        _state.update {
            it.copy(
                backStack = it.backStack + SubRoute.ManageSavesStates(romId, romName, initialTab),
                saveCatalog = emptyList(),
                stateCatalog = emptyList(),
            )
        }
        refreshSaveStateCatalogs(romId)
    }

    fun refreshSaveStateCatalogs(romId: Int) {
        viewModelScope.launch {
            runCatching {
                val saves = RommCoreRepository.buildSaveCatalog(romId)
                val states = RommCoreRepository.buildStateCatalog(romId)
                _state.update { it.copy(saveCatalog = saves, stateCatalog = states) }
            }.onFailure { err ->
                _state.update { it.copy(snackbarMessage = "Load saves failed: ${err.message}") }
            }
        }
    }

    fun openConflicts() {
        _state.update { it.copy(backStack = it.backStack + SubRoute.Conflicts) }
        refreshOnlineAndDashboard()
    }

    fun popBack(): Boolean {
        val stack = _state.value.backStack
        if (stack.isEmpty()) return false
        _state.update { it.copy(backStack = stack.dropLast(1)) }
        return true
    }

    fun updateSearchQuery(q: String) {
        _state.update { it.copy(searchQuery = q) }
        searchJob?.cancel()
        searchJob = viewModelScope.launch {
            if (q.isNotBlank()) delay(150L)
            runCatching {
                val results = if (q.isBlank()) emptyList() else RommCoreRepository.listRoms(query = q)
                _state.update { it.copy(searchResults = results) }
            }
        }
    }

    fun downloadAndOptionallyLaunch(
        romId: Int,
        romName: String,
        launchAfter: Boolean = false,
        fileId: Int = 0,
        downloadAll: Boolean = false,
        replaceExisting: Boolean = false,
    ) {
        if (downloadJob?.isActive == true) {
            _state.update { it.copy(snackbarMessage = "Another download is already in progress") }
            return
        }
        downloadJob = viewModelScope.launch {
            _state.update {
                it.copy(downloadProgress = DownloadProgressState(romId, romName, "Starting...", 0f, "Preparing download"))
            }
            runCatching {
                RommCoreRepository.downloadRomFile(romId, fileId, downloadAll, replaceExisting) { stage, frac, detail ->
                    _state.update {
                        it.copy(downloadProgress = DownloadProgressState(romId, romName, stage, frac, detail))
                    }
                }
                _state.update { it.copy(downloadProgress = null, snackbarMessage = "Downloaded $romName") }
                refreshLists()
                if (_state.value.activeDetail?.id == romId) {
                    openGameDetail(romId, pushRoute = false)
                }
                if (launchAfter) {
                    _state.update { it.copy(busyMessage = "Syncing saves...") }
                    runCatching { RommCoreRepository.syncRom(romId) }
                    _state.update { it.copy(busyMessage = null) }
                    launchGame(romId)
                }
            }.onFailure { err ->
                _state.update {
                    it.copy(
                        downloadProgress = null,
                        snackbarMessage = if (err.message?.contains("cancel", true) == true) "Download cancelled" else "Download failed: ${err.message}",
                    )
                }
            }
        }
    }

    fun refreshRomFiles(romId: Int, onDone: ((RomDetailDTO?) -> Unit)? = null) {
        viewModelScope.launch {
            _state.update { it.copy(busyMessage = "Refreshing ROM file list...") }
            runCatching {
                val refreshed = RommCoreRepository.refreshRomDetail(romId)
                val cnt = if (refreshed.files.isNotEmpty()) refreshed.files.size else if (refreshed.fsName.isNotBlank()) 1 else 0
                _state.update {
                    it.copy(
                        busyMessage = null,
                        activeDetail = if (it.activeDetail?.id == romId) refreshed else it.activeDetail,
                        snackbarMessage = if (onDone == null) "Updated: $cnt file(s) on server" else null,
                    )
                }
                onDone?.invoke(refreshed)
            }.onFailure { err ->
                _state.update { it.copy(busyMessage = null, snackbarMessage = "Showing cached list (offline/error: ${err.message})") }
                onDone?.invoke(null)
            }
        }
    }

    fun switchAndPlaySaveWithFile(romId: Int, entry: SaveEntryDTO, filePath: String) {
        viewModelScope.launch {
            runCatching {
                if (filePath.isNotBlank()) RommCoreRepository.setActiveLocalRomFile(romId, filePath)
                switchAndPlaySave(romId, entry)
            }.onFailure { err ->
                _state.update { it.copy(snackbarMessage = "Failed to select file: ${err.message}") }
            }
        }
    }

    fun launchStateWithFile(romId: Int, stateSlotKey: String, biosModeOverride: String, filePath: String) {
        viewModelScope.launch {
            runCatching {
                if (filePath.isNotBlank()) RommCoreRepository.setActiveLocalRomFile(romId, filePath)
                launchGame(romId, stateSlotKey = stateSlotKey, biosModeOverride = biosModeOverride)
            }.onFailure { err ->
                _state.update { it.copy(snackbarMessage = "Failed to select file: ${err.message}") }
            }
        }
    }

    fun playSelectedLocalFile(romId: Int, filePath: String) {
        viewModelScope.launch {
            runCatching {
                RommCoreRepository.setActiveLocalRomFile(romId, filePath)
                openGameDetail(romId, pushRoute = false)
                launchGame(romId)
            }.onFailure { err ->
                _state.update { it.copy(snackbarMessage = "Failed to select file: ${err.message}") }
            }
        }
    }

    fun deleteLocalRomFile(romId: Int, filePath: String) {
        viewModelScope.launch {
            runCatching {
                RommCoreRepository.deleteLocalRomFile(romId, filePath)
                refreshLists()
                openGameDetail(romId, pushRoute = false)
                _state.update { it.copy(snackbarMessage = "Deleted local ROM file (saves kept)") }
            }.onFailure { err ->
                _state.update { it.copy(snackbarMessage = "Delete failed: ${err.message}") }
            }
        }
    }

    fun cancelDownload() {
        RommCoreRepository.cancelDownload()
        downloadJob?.cancel()
        _state.update { it.copy(downloadProgress = null, snackbarMessage = "Cancelling download...") }
    }

    fun deleteLocalRom(romId: Int, deleteSaves: Boolean) {
        viewModelScope.launch {
            runCatching {
                RommCoreRepository.deleteLocalRom(romId, deleteSaves)
                refreshLists()
                openGameDetail(romId, pushRoute = false)
                _state.update { it.copy(snackbarMessage = "Removed from device") }
            }.onFailure { err ->
                _state.update { it.copy(snackbarMessage = "Delete failed: ${err.message}") }
            }
        }
    }

    fun syncSingleRom(romId: Int) {
        viewModelScope.launch {
            _state.update { it.copy(busyMessage = "Syncing game...") }
            runCatching {
                val res = RommCoreRepository.syncRom(romId)
                openGameDetail(romId, pushRoute = false)
                if (_state.value.backStack.lastOrNull() is SubRoute.ManageSavesStates) {
                    refreshSaveStateCatalogs(romId)
                }
                refreshOnlineAndDashboard()
                _state.update {
                    it.copy(busyMessage = null, snackbarMessage = "Synced")
                }
            }.onFailure { err ->
                _state.update { it.copy(busyMessage = null, snackbarMessage = "Sync failed: ${err.message}") }
            }
        }
    }

    fun setCoreOverride(romId: Int, core: String) {
        viewModelScope.launch {
            runCatching {
                RommCoreRepository.setRomCoreOverride(romId, core)
                openGameDetail(romId, pushRoute = false)
                _state.update { it.copy(snackbarMessage = "Core set to ${core.ifBlank { "Auto" }}") }
            }
        }
    }

    fun launchGame(romId: Int, stateSlotKey: String = "", coreOverride: String = "", biosModeOverride: String = "") {
        if (launchInProgress) {
            return
        }
        val ctx = getApplication<Application>()
        val pkg = _state.value.selectedRetroArchPkg.ifBlank {
            RetroArchLauncher.preferredPackage(ctx).orEmpty()
        }
        if (pkg.isBlank()) {
            _state.update { it.copy(snackbarMessage = "RetroArch is not installed on this device") }
            return
        }
        launchInProgress = true
        viewModelScope.launch {
            _state.update { it.copy(busyMessage = "Preparing launch & syncing...") }
            try {
                val stoppedStale = withContext(Dispatchers.IO) {
                    RetroArchLauncher.gracefulStopIfRunning(ctx, pkg)
                }
                if (stoppedStale) {
                    RommCoreRepository.logMessage("Gracefully stopped stale RetroArch instance before launch rom=$romId")
                }
                val spec: ExternalLaunchSpec = RommCoreRepository.prepareLaunch(
                    romId = romId,
                    stateSlotKey = stateSlotKey,
                    coreOverride = coreOverride,
                    retroarchPkg = pkg,
                    manageConfig = _state.value.manageRetroArchConfig,
                    biosModeOverride = biosModeOverride,
                )
                val launchState = _state.value
                val launchProfKey = launchState.editingInputProfileKey.ifBlank { GamepadSupport.DEFAULT_PROFILE_KEY }
                val launchProf = launchState.inputProfiles[launchProfKey]
                    ?: AndroidInputProfile(buttonLayout = launchState.config.buttonLayout.ifBlank { "auto" })
                val launchLayout = GamepadSupport.resolvedLayout(launchProf, launchState.connectedControllers, launchState.config.buttonLayout)
                val launchInputLines = GamepadSupport.buildRetroArchAndroidInputLines(launchProf, launchLayout)
                RommCoreRepository.setAndroidInputOverrides(launchInputLines)
                logInputEvent("launch profile=\"$launchProfKey\" layout=$launchLayout override=${launchProf.overrideInGame} summary=(${GamepadSupport.summarizeOverrides(launchProf, launchLayout)}) lines=${launchInputLines.lines().count { it.isNotBlank() }}")
                val quitOnFocusLoss = _state.value.forceCleanRetroArchExit
                val intent: Intent = RetroArchLauncher.buildLaunchIntent(ctx, spec, pkg, quitOnFocusLoss)
                RommCoreRepository.logMessage(
                    "LaunchExternalRetroArch rom=$romId pkg=$pkg core=${spec.coreLibretroFile} " +
                        "cfg=${spec.configFilePath.ifBlank { "default" }} state=${spec.stagedAutoStatePath.isNotBlank()} quitFocus=$quitOnFocusLoss"
                )
                activeSessionSawPause = false
                activeSessionLaunchedAtMs = System.currentTimeMillis()
                lastLaunchStateSlotKey = stateSlotKey
                pendingLaunchIntent = intent
                retriedBounceLaunch = false
                _state.update {
                    it.copy(
                        busyMessage = null,
                        activeSessionId = spec.sessionId,
                        activeSessionRomId = romId,
                    )
                }
                // Mid-game live polling is intentionally disabled: changes sync in background after exit.
                ctx.startActivity(intent)
            } catch (err: Throwable) {
                pendingLaunchIntent = null
                retriedBounceLaunch = false
                val msg = err.message.orEmpty()
                if (msg.contains("MISSING_STATE:")) {
                    val jsonPart = msg.substringAfter("MISSING_STATE:")
                    val dto = runCatching { RommCoreRepository.json.decodeFromString<MissingStateErrorDTO>(jsonPart) }.getOrNull()
                    _state.update { it.copy(busyMessage = null, missingStateError = dto) }
                } else {
                    _state.update { it.copy(busyMessage = null, snackbarMessage = "Launch failed: $msg") }
                }
            } finally {
                launchInProgress = false
            }
        }
    }

    fun dismissMissingStateError() {
        _state.update { it.copy(missingStateError = null) }
    }

    fun onHostPaused() {
        hostInForeground = false
        if (_state.value.activeSessionId != null) {
            activeSessionSawPause = true
        }
    }

    fun onHostResumed() {
        RommCoreRepository.syncTimeZone()
        val sessionId = _state.value.activeSessionId
        val ctx = getApplication<Application>()
        if (sessionId == null) {
            val cur = _state.value
            if (initialProbeDone && cur.initialized && cur.config.isConfigured) {
                if (!cur.dashboard.online || System.currentTimeMillis() - lastOnlineCheckAtMs > 15_000L) {
                    refreshOnlineAndDashboard(triggerReconnectSync = true)
                }
            }
            if (cur.initialized && !cur.updateCheckBusy && !cur.showUpdatePopup &&
                System.currentTimeMillis() - lastUpdateCheckAtMs >= updateCheckIntervalMs
            ) {
                checkForUpdates(manual = false)
            }
            if (cur.activeTab == RootTab.SETTINGS) {
                refreshRequiredCores(silent = true)
            }
            return
        }
        val elapsed = System.currentTimeMillis() - activeSessionLaunchedAtMs
        if (activeSessionSawPause && elapsed < 2000L && !retriedBounceLaunch && pendingLaunchIntent != null) {
            // RetroArch v1.22.2 onNewIntent() calls finish(); System.exit(0) when a stale
            // instance was running; automatically relaunch once after the old process exits.
            val relaunch = pendingLaunchIntent!!
            retriedBounceLaunch = true
            activeSessionSawPause = false
            activeSessionLaunchedAtMs = System.currentTimeMillis()
            viewModelScope.launch {
                RommCoreRepository.logMessage(
                    "RetroArch returned early after ${elapsed}ms (stale instance exit); auto-relaunching fresh instance"
                )
                delay(300L)
                runCatching { ctx.startActivity(relaunch) }.onFailure { err ->
                    pendingLaunchIntent = null
                    retriedBounceLaunch = false
                    GameSessionSyncService.stop(ctx)
                    _state.update { it.copy(activeSessionId = null, snackbarMessage = "Launch failed: ${err.message}") }
                }
            }
            return
        }
        if (!activeSessionSawPause || elapsed < 2000L) {
            return
        }
        val romId = _state.value.activeSessionRomId
        GameSessionSyncService.stop(ctx)
        activeSessionSawPause = false
        activeSessionLaunchedAtMs = 0L
        pendingLaunchIntent = null
        retriedBounceLaunch = false
        _state.update { it.copy(activeSessionId = null) }
        viewModelScope.launch {
            runCatching {
                // Defer network sync so returning from RetroArch is instant with no blocking popup.
                val out = RommCoreRepository.finishActiveSessionDeferred(sessionId)
                refreshLocalLists()
                if (romId > 0) openGameDetail(romId, pushRoute = false)
                val diagAlert = if (out.stateLoadFailed || out.coreMissing) {
                    SessionDiagAlert(
                        romId = romId,
                        coreName = out.effectiveCore,
                        stateSlotKey = lastLaunchStateSlotKey,
                        stateLoadFailed = out.stateLoadFailed,
                        coreMissing = out.coreMissing,
                        message = out.diagMessage.ifBlank { "RetroArch session issue detected" },
                        suggestedCores = out.suggestedCores,
                    )
                } else {
                    null
                }
                if (diagAlert != null) {
                    _state.update { it.copy(sessionDiagAlert = diagAlert) }
                }
                val dashNow = runCatching { RommCoreRepository.getDashboard() }.getOrDefault(_state.value.dashboard)
                _state.update { it.copy(dashboard = dashNow) }
                if (_state.value.activeTab == RootTab.RECENT) {
                    refreshRecentGames(forceNetwork = false)
                }
                if (_state.value.config.autoSyncOnPlay &&
                    (out.queued > 0 || dashNow.pendingCount > 0 || dashNow.pendingSessionCount > 0)
                ) {
                    startBackgroundQueueSync(romId)
                } else if (out.queued > 0) {
                    _state.update { it.copy(snackbarMessage = "Queued ${out.queued} save/state change(s)") }
                }
                refreshRequiredCores(silent = true)
            }.onFailure { err ->
                _state.update { it.copy(snackbarMessage = "Post-play queue error: ${err.message}") }
            }
        }
    }

    private fun startBackgroundQueueSync(focusRomId: Int = 0) {
        if (bgSyncRunning) {
            bgSyncPending = true
            return
        }
        bgSyncRunning = true
        _state.update { it.copy(isBackgroundSyncing = true) }
        viewModelScope.launch {
            try {
                while (true) {
                    bgSyncPending = false
                    val res = runCatching { RommCoreRepository.flushPendingQueue() }
                    refreshLocalLists()
                    refreshRecentGames(forceNetwork = false)
                    if (focusRomId > 0) {
                        val activeRoute = _state.value.backStack.lastOrNull()
                        if (activeRoute is SubRoute.GameDetail && activeRoute.romId == focusRomId) {
                            openGameDetail(focusRomId, pushRoute = false)
                        } else if (activeRoute is SubRoute.ManageSavesStates && activeRoute.romId == focusRomId) {
                            refreshSaveStateCatalogs(focusRomId)
                        }
                    }
                    res.onSuccess { syncRes ->
                        when {
                            syncRes.conflicts.isNotEmpty() -> {
                                _state.update { it.copy(snackbarMessage = "${syncRes.conflicts.size} sync conflict(s) detected") }
                            }
                            syncRes.errors.isNotEmpty() -> {
                                _state.update { it.copy(snackbarMessage = "Queue sync error: ${syncRes.errors.first()}") }
                            }
                        }
                    }.onFailure { err ->
                        _state.update { it.copy(snackbarMessage = "Queue sync error: ${err.message}") }
                    }
                    if (!bgSyncPending) break
                }
            } finally {
                bgSyncRunning = false
                bgSyncPending = false
                _state.update { it.copy(isBackgroundSyncing = false) }
            }
        }
    }

    // Save & State actions
    fun switchAndPlaySave(romId: Int, entry: SaveEntryDTO) {
        viewModelScope.launch {
            val detail = runCatching { RommCoreRepository.getRomDetail(romId) }.getOrNull()
            if (detail != null && !detail.downloaded) {
                _state.update { it.copy(busyMessage = "Downloading ${detail.name}...") }
                runCatching {
                    RommCoreRepository.downloadRom(romId) { stage, _, msg ->
                        _state.update { it.copy(busyMessage = if (msg.isNotBlank()) msg else stage) }
                    }
                    refreshLists()
                }.onFailure { err ->
                    _state.update { it.copy(busyMessage = null, snackbarMessage = "Download failed: ${err.message}") }
                    return@launch
                }
            }
            _state.update { it.copy(busyMessage = "Switching save slot...") }
            runCatching {
                RommCoreRepository.switchSaveSlot(romId, entry.rawJson)
                _state.update { it.copy(busyMessage = null) }
                launchGame(romId, stateSlotKey = "__SAVE_ONLY_NOSYNC__")
            }.onFailure { err ->
                _state.update { it.copy(busyMessage = null, snackbarMessage = "Switch failed: ${err.message}") }
            }
        }
    }

    fun uploadSave(romId: Int, entry: SaveEntryDTO, overwrite: Boolean = true) {
        viewModelScope.launch {
            runCatching {
                RommCoreRepository.uploadSaveSlot(romId, entry.rawJson, overwrite)
                refreshSaveStateCatalogs(romId)
                _state.update { it.copy(snackbarMessage = "Save uploaded") }
            }.onFailure { err ->
                _state.update { it.copy(snackbarMessage = "Upload failed: ${err.message}") }
            }
        }
    }

    fun duplicateSave(romId: Int, entry: SaveEntryDTO, newSlot: String, switchToNew: Boolean) {
        viewModelScope.launch {
            runCatching {
                RommCoreRepository.duplicateSaveToSlot(romId, entry.rawJson, newSlot, switchToNew)
                refreshSaveStateCatalogs(romId)
                _state.update { it.copy(snackbarMessage = "Duplicated to slot $newSlot") }
            }.onFailure { err ->
                _state.update { it.copy(snackbarMessage = "Duplicate failed: ${err.message}") }
            }
        }
    }

    fun deleteSave(romId: Int, entry: SaveEntryDTO, deleteServer: Boolean) {
        viewModelScope.launch {
            runCatching {
                if (deleteServer) RommCoreRepository.deleteServerSave(romId, entry.rawJson)
                else RommCoreRepository.deleteLocalSave(romId, entry.rawJson)
                refreshSaveStateCatalogs(romId)
                _state.update { it.copy(snackbarMessage = if (deleteServer) "Deleted server save" else "Deleted local save") }
            }.onFailure { err ->
                _state.update { it.copy(snackbarMessage = "Delete failed: ${err.message}") }
            }
        }
    }

    fun uploadState(romId: Int, entry: StateEntryDTO) {
        viewModelScope.launch {
            runCatching {
                RommCoreRepository.uploadLocalState(romId, entry.rawJson)
                refreshSaveStateCatalogs(romId)
                _state.update { it.copy(snackbarMessage = "State uploaded") }
            }.onFailure { err ->
                _state.update { it.copy(snackbarMessage = "Upload failed: ${err.message}") }
            }
        }
    }

    fun downloadState(romId: Int, entry: StateEntryDTO, targetSlot: String = entry.slotKey) {
        viewModelScope.launch {
            runCatching {
                RommCoreRepository.downloadServerStateToSlot(romId, entry.rawJson, targetSlot)
                refreshSaveStateCatalogs(romId)
                _state.update { it.copy(snackbarMessage = "State downloaded") }
            }.onFailure { err ->
                _state.update { it.copy(snackbarMessage = "Download failed: ${err.message}") }
            }
        }
    }

    fun deleteState(romId: Int, entry: StateEntryDTO, deleteServer: Boolean) {
        viewModelScope.launch {
            runCatching {
                if (deleteServer) RommCoreRepository.deleteServerState(romId, entry.rawJson)
                else RommCoreRepository.deleteLocalState(romId, entry.rawJson)
                refreshSaveStateCatalogs(romId)
                _state.update { it.copy(snackbarMessage = if (deleteServer) "Deleted server state" else "Deleted local state") }
            }.onFailure { err ->
                _state.update { it.copy(snackbarMessage = "Delete failed: ${err.message}") }
            }
        }
    }

    fun resolveConflict(conflict: SyncConflictDTO, choice: String, newSlotName: String = "") {
        viewModelScope.launch {
            runCatching {
                RommCoreRepository.resolveConflict(conflict.rawJson, choice, newSlotName)
                refreshOnlineAndDashboard()
                _state.update { it.copy(snackbarMessage = "Conflict resolved") }
            }.onFailure { err ->
                _state.update { it.copy(snackbarMessage = "Resolve failed: ${err.message}") }
            }
        }
    }

    // Settings
    fun updateConfig(patch: ConfigPatchDTO) {
        viewModelScope.launch {
            runCatching {
                val updated = RommCoreRepository.updateConfig(patch)
                _state.update { it.copy(config = updated, snackbarMessage = "Settings saved") }
            }.onFailure { err ->
                _state.update { it.copy(snackbarMessage = "Save failed: ${err.message}") }
            }
        }
    }

    // Controller & Input Profiles
    fun logInputEvent(msg: String) {
        RommCoreRepository.logMessage("[input] $msg")
    }

    private fun syncAndroidInputOverridesAsync(stateSnap: AppUiState) {
        val profKey = stateSnap.editingInputProfileKey.ifBlank { GamepadSupport.DEFAULT_PROFILE_KEY }
        val prof = stateSnap.inputProfiles[profKey]
            ?: AndroidInputProfile(buttonLayout = stateSnap.config.buttonLayout.ifBlank { "auto" })
        val layout = GamepadSupport.resolvedLayout(prof, stateSnap.connectedControllers, stateSnap.config.buttonLayout)
        val lines = GamepadSupport.buildRetroArchAndroidInputLines(prof, layout)
        viewModelScope.launch {
            runCatching { RommCoreRepository.setAndroidInputOverrides(lines) }
        }
    }

    fun refreshControllers() {
        val pads = runCatching { GamepadSupport.detectConnectedControllers() }.getOrDefault(emptyList())
        val prevDesc = _state.value.connectedControllers.joinToString(", ") { GamepadSupport.describeController(it) }
        val nextDesc = pads.joinToString(", ") { GamepadSupport.describeController(it) }
        _state.update { cur ->
            val nextKey = if (cur.activeInputProfileMode.isNotBlank()) {
                cur.editingInputProfileKey
            } else {
                GamepadSupport.effectiveProfileKey(cur.activeInputProfileMode, cur.inputProfiles, pads)
            }
            val updated = cur.copy(
                connectedControllers = pads,
                editingInputProfileKey = nextKey,
            )
            syncAndroidInputOverridesAsync(updated)
            updated
        }
        if (prevDesc != nextDesc) {
            logInputEvent("scan count=${pads.size} activeProfile=\"${_state.value.editingInputProfileKey}\" pads=[$nextDesc]")
        }
    }

    private fun saveInputProfilesLocked(profiles: Map<String, AndroidInputProfile>, activeMode: String) {
        prefs.edit()
            .putString("input_profiles_json", GamepadSupport.serializeProfiles(profiles))
            .putString("active_input_profile_mode", activeMode)
            .apply()
    }

    fun selectEditingInputProfile(key: String) {
        val clean = key.trim().ifEmpty { GamepadSupport.DEFAULT_PROFILE_KEY }
        _state.update { cur ->
            val profiles = if (cur.inputProfiles.containsKey(clean)) {
                cur.inputProfiles
            } else {
                cur.inputProfiles + (clean to AndroidInputProfile(buttonLayout = cur.config.buttonLayout.ifBlank { "auto" }))
            }
            saveInputProfilesLocked(profiles, cur.activeInputProfileMode)
            val updated = cur.copy(
                inputProfiles = profiles,
                editingInputProfileKey = clean,
            )
            syncAndroidInputOverridesAsync(updated)
            updated
        }
        logInputEvent("profile select key=\"$clean\" mode=\"${_state.value.activeInputProfileMode.ifBlank { "auto" }}\"")
    }

    fun toggleInputProfileLock() {
        _state.update { cur ->
            val nextMode = if (cur.activeInputProfileMode.isBlank()) cur.editingInputProfileKey else ""
            saveInputProfilesLocked(cur.inputProfiles, nextMode)
            cur.copy(
                activeInputProfileMode = nextMode,
                snackbarMessage = if (nextMode.isBlank()) "Profile mode: Auto-Match" else "Locked to: $nextMode",
            )
        }
    }

    fun updateEditingInputProfile(updater: (AndroidInputProfile) -> AndroidInputProfile) {
        _state.update { cur ->
            val key = cur.editingInputProfileKey.ifBlank { GamepadSupport.DEFAULT_PROFILE_KEY }
            val existing = cur.inputProfiles[key] ?: AndroidInputProfile(buttonLayout = cur.config.buttonLayout.ifBlank { "auto" })
            val updated = updater(existing)
            val nextMap = cur.inputProfiles + (key to updated)
            saveInputProfilesLocked(nextMap, cur.activeInputProfileMode)
            val nextState = cur.copy(inputProfiles = nextMap)
            syncAndroidInputOverridesAsync(nextState)
            logInputEvent("profile update key=\"$key\" layout=${updated.buttonLayout} override=${updated.overrideInGame} navKeys=${updated.navMap.size}")
            nextState
        }
    }

    fun resetEditingInputProfile() {
        _state.update { cur ->
            val key = cur.editingInputProfileKey.ifBlank { GamepadSupport.DEFAULT_PROFILE_KEY }
            val nextMap = cur.inputProfiles + (key to AndroidInputProfile())
            saveInputProfilesLocked(nextMap, cur.activeInputProfileMode)
            val nextState = cur.copy(
                inputProfiles = nextMap,
                snackbarMessage = "Profile '$key' reset to defaults",
            )
            syncAndroidInputOverridesAsync(nextState)
            logInputEvent("profile reset key=\"$key\"")
            nextState
        }
    }

    fun deleteEditingInputProfile() {
        _state.update { cur ->
            val key = cur.editingInputProfileKey.ifBlank { GamepadSupport.DEFAULT_PROFILE_KEY }
            if (key == GamepadSupport.DEFAULT_PROFILE_KEY) {
                return@update cur.copy(snackbarMessage = "Default profile cannot be deleted")
            }
            val nextMap = cur.inputProfiles - key
            val nextMode = if (cur.activeInputProfileMode == key) "" else cur.activeInputProfileMode
            saveInputProfilesLocked(nextMap, nextMode)
            val nextState = cur.copy(
                inputProfiles = nextMap,
                activeInputProfileMode = nextMode,
                editingInputProfileKey = GamepadSupport.DEFAULT_PROFILE_KEY,
                snackbarMessage = "Deleted profile '$key'",
            )
            syncAndroidInputOverridesAsync(nextState)
            logInputEvent("profile deleted key=\"$key\"")
            nextState
        }
    }

    fun clearNavBinding(actionKey: String) {
        updateEditingInputProfile { prof ->
            prof.copy(
                navMap = prof.navMap + (actionKey to GamepadSupport.CLEARED_KEYCODE),
                navSources = prof.navSources - actionKey,
            )
        }
        logInputEvent("bind cleared action=$actionKey profile=\"${_state.value.editingInputProfileKey}\"")
        val label = GamepadSupport.navActionSpecs.firstOrNull { it.key == actionKey }?.label ?: actionKey
        _state.update { it.copy(snackbarMessage = "$label cleared") }
    }

    fun startNavCapture(actionKey: String) {
        logInputEvent("bind start action=$actionKey profile=\"${_state.value.editingInputProfileKey}\"")
        _state.update { it.copy(capturingInputAction = actionKey, testingControllerInput = false) }
    }

    fun cancelNavCapture() {
        logInputEvent("bind cancelled action=${_state.value.capturingInputAction.orEmpty()}")
        _state.update { it.copy(capturingInputAction = null) }
    }

    fun setTestingControllerInput(active: Boolean) {
        logInputEvent("test input ${if (active) "started" else "closed"}")
        _state.update {
            it.copy(
                testingControllerInput = active,
                capturingInputAction = if (active) null else it.capturingInputAction,
                lastTestedInputText = if (active) "Press any controller button..." else "",
            )
        }
    }

    fun handleCapturedKeyEvent(keyCode: Int, deviceName: String, source: String = "KeyEvent"): Boolean {
        val cur = _state.value
        val devSuffix = if (deviceName.isNotBlank()) " · $deviceName" else ""
        if (cur.testingControllerInput) {
            val label = GamepadSupport.keyCodeLabel(keyCode)
            logInputEvent("test event src=$source key=$keyCode ($label) dev=\"$deviceName\"")
            _state.update {
                it.copy(lastTestedInputText = "$label (code $keyCode, $source)$devSuffix")
            }
            return true
        }
        val actionKey = cur.capturingInputAction ?: return false
        logInputEvent("bind event src=$source key=$keyCode (${GamepadSupport.keyCodeLabel(keyCode)}) dev=\"$deviceName\" target=$actionKey")
        if (keyCode == android.view.KeyEvent.KEYCODE_ESCAPE) {
            _state.update { it.copy(capturingInputAction = null, snackbarMessage = "Bind cancelled") }
            return true
        }
        val profKey = cur.editingInputProfileKey.ifBlank { GamepadSupport.DEFAULT_PROFILE_KEY }
        val prof = cur.inputProfiles[profKey] ?: AndroidInputProfile(buttonLayout = cur.config.buttonLayout.ifBlank { "auto" })
        val layout = GamepadSupport.resolvedLayout(prof, cur.connectedControllers, cur.config.buttonLayout)
        val conflict = GamepadSupport.findNavConflict(prof, actionKey, keyCode, layout)
        if (conflict != null) {
            val conflictLabel = GamepadSupport.navActionSpecs.firstOrNull { it.key == conflict }?.label ?: conflict
            logInputEvent("bind conflict key=$keyCode (${GamepadSupport.keyCodeLabel(keyCode)}) target=$actionKey usedBy=$conflict (blocked)")
            _state.update {
                it.copy(
                    capturingInputAction = null,
                    snackbarMessage = "${GamepadSupport.keyCodeLabel(keyCode)} is used by $conflictLabel (clear it first)",
                )
            }
            return true
        }
        val nextProf = prof.copy(
            navMap = prof.navMap + (actionKey to keyCode),
            navSources = prof.navSources + (actionKey to source),
        )
        val nextMap = cur.inputProfiles + (profKey to nextProf)
        saveInputProfilesLocked(nextMap, cur.activeInputProfileMode)
        val actionLabel = GamepadSupport.navActionSpecs.firstOrNull { it.key == actionKey }?.label ?: actionKey
        logInputEvent("bind saved profile=\"$profKey\" action=$actionKey -> key=$keyCode (${GamepadSupport.keyCodeLabel(keyCode)})")
        val nextState = cur.copy(
            inputProfiles = nextMap,
            capturingInputAction = null,
            snackbarMessage = "Bound $actionLabel → ${GamepadSupport.keyCodeLabel(keyCode)}",
        )
        syncAndroidInputOverridesAsync(nextState)
        _state.update { nextState }
        return true
    }

    fun selectRetroArchPackage(pkg: String) {
        prefs.edit().putString("retroarch_pkg", pkg).apply()
        val ver = _state.value.installedRetroArch.firstOrNull { it.packageName == pkg }?.versionName
        viewModelScope.launch {
            if (!ver.isNullOrBlank()) RommCoreRepository.setRetroArchVersion(ver)
            _state.update { it.copy(selectedRetroArchPkg = pkg, snackbarMessage = "RetroArch set to $pkg") }
        }
    }

    fun setManageRetroArchConfig(enabled: Boolean) {
        prefs.edit().putBoolean("manage_ra_config_v6", enabled).apply()
        _state.update { it.copy(manageRetroArchConfig = enabled) }
    }

    fun setForceCleanRetroArchExit(enabled: Boolean) {
        prefs.edit().putBoolean("ra_quit_on_leave", enabled).apply()
        _state.update { it.copy(forceCleanRetroArchExit = enabled) }
    }

    fun setRaMenuScale(scale: String) {
        prefs.edit().putString("ra_menu_scale_v2", scale).apply()
        viewModelScope.launch {
            runCatching { RommCoreRepository.setAndroidRetroArchPrefs(scale) }
            _state.update {
                it.copy(
                    raMenuScale = scale,
                    snackbarMessage = "Menu scale set to ${if (scale.isBlank()) "Auto" else scale}",
                )
            }
        }
    }

    fun dismissSessionDiag() {
        _state.update { it.copy(sessionDiagAlert = null) }
    }

    private suspend fun refreshCoreAndBiosState() {
        runCatching { RommCoreRepository.buildSettingsBundle() }
            .onSuccess { bundle ->
                _state.update {
                    it.copy(
                        biosOverview = bundle.overview,
                        biosEntries = bundle.biosEntries,
                        requiredCores = bundle.requiredCores,
                    )
                }
            }
            .onFailure { err ->
                RommCoreRepository.logMessage("buildSettingsBundle failed: ${err.message}")
            }
    }

    fun downloadAndroidCore(coreName: String) {
        viewModelScope.launch {
            _state.update { it.copy(busyMessage = "Installing $coreName core (.so)...") }
            runCatching {
                val insp = RommCoreRepository.installAndroidCoreWithBackup(coreName)
                refreshCoreAndBiosState()
                val msg = if (insp.backup != null) {
                    "Reinstalled ${insp.soFileName} (backup saved)"
                } else {
                    "Installed ${insp.soFileName}"
                }
                _state.update {
                    it.copy(
                        busyMessage = null,
                        snackbarMessage = msg,
                    )
                }
            }.onFailure { err ->
                _state.update { it.copy(busyMessage = null, snackbarMessage = "Core install failed: ${err.message}") }
            }
        }
    }

    fun rollbackAndroidCore(coreName: String) {
        viewModelScope.launch {
            _state.update { it.copy(busyMessage = "Rolling back $coreName...") }
            runCatching {
                val insp = RommCoreRepository.rollbackAndroidCore(coreName)
                refreshCoreAndBiosState()
                val msg = if (insp.activePath.isNotBlank()) {
                    "Rolled back $coreName -> ${insp.activePath}"
                } else {
                    "Rolled back $coreName"
                }
                _state.update { it.copy(busyMessage = null, snackbarMessage = msg) }
            }.onFailure { err ->
                _state.update { it.copy(busyMessage = null, snackbarMessage = "Rollback failed: ${err.message}") }
            }
        }
    }

    fun downloadAllAndroidCores(reinstallExisting: Boolean = false) {
        viewModelScope.launch {
            _state.update {
                it.copy(busyMessage = if (reinstallExisting) "Backing up & reinstalling cores..." else "Installing missing cores...")
            }
            runCatching {
                val res = RommCoreRepository.downloadAllAndroidCores(reinstallExisting) { msg ->
                    _state.update { it.copy(busyMessage = msg) }
                }
                refreshCoreAndBiosState()
                val msg = if (res.errors.isNotEmpty()) {
                    "Updated ${res.downloaded} (skip ${res.skipped}), err: ${res.errors.first()}"
                } else {
                    "Updated ${res.downloaded} core(s), skipped ${res.skipped}"
                }
                _state.update { it.copy(busyMessage = null, snackbarMessage = msg) }
            }.onFailure { err ->
                _state.update { it.copy(busyMessage = null, snackbarMessage = "Core install failed: ${err.message}") }
            }
        }
    }

    fun openRetroArchApp() {
        val ctx = getApplication<Application>()
        val pkg = _state.value.selectedRetroArchPkg.ifBlank {
            RetroArchLauncher.preferredPackage(ctx).orEmpty()
        }
        if (pkg.isBlank()) {
            _state.update { it.copy(snackbarMessage = "RetroArch is not installed on this device") }
            return
        }
        viewModelScope.launch {
            val intent = runCatching {
                val cfgPath = RommCoreRepository.prepareRetroArchManageConfig(pkg)
                RetroArchLauncher.buildConfigOnlyIntent(ctx, pkg, cfgPath)
            }.getOrElse {
                RetroArchLauncher.buildOpenAppIntent(ctx, pkg)
            }
            if (intent != null) {
                runCatching { ctx.startActivity(intent) }.onFailure { err ->
                    _state.update { it.copy(snackbarMessage = "Failed to open RetroArch: ${err.message}") }
                }
            }
        }
    }

    fun syncRequiredCores() {
        val ctx = getApplication<Application>()
        val pkg = _state.value.selectedRetroArchPkg.ifBlank {
            RetroArchLauncher.preferredPackage(ctx).orEmpty()
        }
        viewModelScope.launch {
            _state.update { it.copy(busyMessage = "Scanning RetroArch cores...") }
            runCatching {
                if (pkg.isNotBlank()) {
                    val probe = RommCoreRepository.prepareRetroArchCoreProbe(pkg)
                    val cacheFile = File(probe.cachePath)
                    withContext(Dispatchers.IO) {
                        RetroArchLauncher.gracefulStopIfRunning(ctx, pkg)
                    }
                    val probeIntent = RetroArchLauncher.buildConfigOnlyIntent(
                        ctx,
                        pkg,
                        probe.configPath,
                        emptyRomForReset = true,
                    )
                    ctx.startActivity(probeIntent)

                    var waitedMs = 0L
                    var retried = false
                    while (waitedMs < 4500L) {
                        delay(150L)
                        waitedMs += 150L
                        if (cacheFile.exists() && cacheFile.length() > 0L) {
                            break
                        }
                        if (!retried && waitedMs >= 900L) {
                            // RetroArch v1.22.2 onNewIntent() exits stale instances on first launch; retry once.
                            retried = true
                            runCatching { ctx.startActivity(probeIntent) }
                        }
                    }
                    if (cacheFile.exists() && cacheFile.length() > 0L) {
                        delay(150L)
                    } else {
                        RommCoreRepository.logMessage("RetroArch core probe timed out waiting for ${probe.cachePath}")
                    }
                    withContext(Dispatchers.IO) {
                        RetroArchLauncher.gracefulStopIfRunning(ctx, pkg)
                    }
                    delay(150L)
                }
                val reqs = RommCoreRepository.syncRequiredCores()
                refreshCoreAndBiosState()
                val inRa = reqs.count { it.inRetroArch }
                val dl = reqs.count { !it.inRetroArch && it.downloaded }
                val summary = if (dl > 0) {
                    "Cores synced: $inRa in RetroArch, $dl downloaded"
                } else {
                    "Cores synced: $inRa in RetroArch"
                }
                _state.update {
                    it.copy(
                        busyMessage = null,
                        requiredCores = reqs,
                        snackbarMessage = summary,
                    )
                }
            }.onFailure { err ->
                RommCoreRepository.logMessage("syncRequiredCores failed: ${err.message}")
                _state.update { it.copy(busyMessage = null, snackbarMessage = "Core sync failed: ${err.message}") }
            }
        }
    }

    private fun refreshRequiredCores(silent: Boolean) {
        viewModelScope.launch {
            if (!silent) {
                _state.update { it.copy(busyMessage = "Syncing cores...") }
            }
            runCatching {
                val reqs = if (silent) {
                    RommCoreRepository.listRequiredCores()
                } else {
                    RommCoreRepository.syncRequiredCores()
                }
                val inRa = reqs.count { it.inRetroArch }
                val dl = reqs.count { !it.inRetroArch && it.downloaded }
                val summary = if (dl > 0) {
                    "Cores synced: $inRa in RetroArch, $dl downloaded"
                } else {
                    "Cores synced: $inRa in RetroArch"
                }
                _state.update {
                    it.copy(
                        busyMessage = if (silent) it.busyMessage else null,
                        requiredCores = reqs,
                        snackbarMessage = if (silent) it.snackbarMessage else summary,
                    )
                }
            }.onFailure { err ->
                RommCoreRepository.logMessage("syncRequiredCores failed: ${err.message}")
                if (!silent) {
                    _state.update { it.copy(busyMessage = null, snackbarMessage = "Core sync failed: ${err.message}") }
                }
            }
        }
    }

    fun loadSettingsExtras() {
        // Load fast local logs & configs plus unified single-pass Core+BIOS bundle.
        viewModelScope.launch {
            runCatching { RommCoreRepository.readLogs(100) }
                .onSuccess { logs -> _state.update { it.copy(logsText = logs) } }
        }
        refreshSyncHistory()
        viewModelScope.launch {
            refreshCoreAndBiosState()
        }
        refreshRetroArchConfigFiles()
    }

    fun refreshRetroArchConfigFiles(selectPath: String? = null) {
        viewModelScope.launch {
            runCatching { RommCoreRepository.listRetroArchConfigFiles() }
                .onSuccess { files ->
                    val current = selectPath ?: _state.value.selectedRaConfigPath
                    val chosen = files.firstOrNull { it.path == current }?.path
                        ?: files.firstOrNull()?.path.orEmpty()
                    _state.update { it.copy(raConfigFiles = files, selectedRaConfigPath = chosen) }
                    if (chosen.isNotBlank()) {
                        loadRetroArchConfigFile(chosen)
                    } else {
                        _state.update { it.copy(raConfigLoadedText = "", raConfigEditorText = "") }
                    }
                }
                .onFailure { err ->
                    RommCoreRepository.logMessage("listRetroArchConfigFiles failed: ${err.message}")
                }
        }
    }

    fun loadRetroArchConfigFile(path: String) {
        if (path.isBlank()) return
        viewModelScope.launch {
            runCatching { RommCoreRepository.readRetroArchConfigFile(path) }
                .onSuccess { text ->
                    _state.update {
                        it.copy(
                            selectedRaConfigPath = path,
                            raConfigLoadedText = text,
                            raConfigEditorText = text,
                        )
                    }
                }
                .onFailure { err ->
                    _state.update { it.copy(snackbarMessage = "Read config failed: ${err.message}") }
                }
        }
    }

    fun updateRaConfigEditorText(text: String) {
        _state.update { it.copy(raConfigEditorText = text) }
    }

    fun applyRecommendedSaveConfig() {
        val pkg = _state.value.selectedRetroArchPkg.ifBlank { "com.retroarch.aarch64" }
        viewModelScope.launch {
            runCatching { RommCoreRepository.applyRecommendedSaveConfig(pkg) }
                .onSuccess { summary ->
                    setManageRetroArchConfig(true)
                    refreshRetroArchConfigFiles()
                    _state.update { it.copy(snackbarMessage = summary) }
                }
                .onFailure { err ->
                    _state.update { it.copy(snackbarMessage = "Apply config failed: ${err.message}") }
                }
        }
    }

    fun saveCurrentRetroArchConfig() {
        val path = _state.value.selectedRaConfigPath
        val content = _state.value.raConfigEditorText
        if (path.isBlank()) return
        viewModelScope.launch {
            runCatching { RommCoreRepository.saveRetroArchConfigFile(path, content) }
                .onSuccess {
                    refreshRetroArchConfigFiles(selectPath = path)
                    _state.update { it.copy(snackbarMessage = "Saved ${File(path).name} (backup created)") }
                }
                .onFailure { err ->
                    _state.update { it.copy(snackbarMessage = "Save failed: ${err.message}") }
                }
        }
    }

    fun restoreCurrentRetroArchConfigBackup() {
        val path = _state.value.selectedRaConfigPath
        if (path.isBlank()) return
        viewModelScope.launch {
            runCatching { RommCoreRepository.restoreRetroArchConfigBackup(path) }
                .onSuccess { restored ->
                    _state.update {
                        it.copy(
                            raConfigLoadedText = restored,
                            raConfigEditorText = restored,
                            snackbarMessage = "Restored ${File(path).name} from .bak",
                        )
                    }
                    refreshRetroArchConfigFiles(selectPath = path)
                }
                .onFailure { err ->
                    _state.update { it.copy(snackbarMessage = "Restore failed: ${err.message}") }
                }
        }
    }

    fun deleteCurrentRetroArchConfig() {
        val path = _state.value.selectedRaConfigPath
        if (path.isBlank()) return
        viewModelScope.launch {
            runCatching { RommCoreRepository.deleteRetroArchConfigFile(path) }
                .onSuccess {
                    _state.update { it.copy(snackbarMessage = "Deleted ${File(path).name}") }
                    refreshRetroArchConfigFiles(selectPath = "")
                }
                .onFailure { err ->
                    _state.update { it.copy(snackbarMessage = "Delete failed: ${err.message}") }
                }
        }
    }

    fun resetCurrentRetroArchSessionConfig() {
        val path = _state.value.selectedRaConfigPath
        val pkg = _state.value.selectedRetroArchPkg.ifBlank { "com.retroarch.aarch64" }
        if (path.isBlank()) return
        viewModelScope.launch {
            runCatching { RommCoreRepository.resetRetroArchSessionConfig(pkg) }
                .onSuccess { content ->
                    _state.update {
                        it.copy(
                            raConfigLoadedText = content,
                            raConfigEditorText = content,
                            snackbarMessage = "Reset retroarch-session.cfg to default (backup saved)",
                        )
                    }
                    refreshRetroArchConfigFiles(selectPath = path)
                }
                .onFailure { err ->
                    _state.update { it.copy(snackbarMessage = "Reset failed: ${err.message}") }
                }
        }
    }

    fun exportRetroArchConfigZip(mode: String) {
        viewModelScope.launch {
            _state.update { it.copy(busyMessage = "Exporting RetroArch config .zip...") }
            runCatching {
                val ts = SimpleDateFormat("yyyyMMdd-HHmmss", Locale.US).format(Date())
                val modeTag = when (mode) {
                    "configs_assets" -> "configs-assets"
                    "full" -> "full"
                    else -> "configs"
                }
                val fileName = "romm-sync-retroarch-$modeTag-$ts.zip"
                val dlDir = Environment.getExternalStoragePublicDirectory(Environment.DIRECTORY_DOWNLOADS)
                val targetDir = if (dlDir != null && (dlDir.exists() || dlDir.mkdirs())) {
                    dlDir
                } else {
                    StoragePermissionHelper.defaultStorageRoot().also { it.mkdirs() }
                }
                val outFile = File(targetDir, fileName)
                RommCoreRepository.exportRetroArchConfigZip(outFile.absolutePath, mode)
            }.onSuccess { res ->
                _state.update {
                    it.copy(
                        busyMessage = null,
                        snackbarMessage = "${res.summary} in Downloads",
                    )
                }
            }.onFailure { err ->
                _state.update {
                    it.copy(
                        busyMessage = null,
                        snackbarMessage = "Export .zip failed: ${err.message}",
                    )
                }
            }
        }
    }

    fun createRetroArchConfigFile(coreDisplayName: String, fileKind: String) {
        viewModelScope.launch {
            runCatching { RommCoreRepository.createRetroArchConfigFile(coreDisplayName, fileKind) }
                .onSuccess { createdPath ->
                    _state.update { it.copy(snackbarMessage = "Opened ${File(createdPath).name}") }
                    refreshRetroArchConfigFiles(selectPath = createdPath)
                }
                .onFailure { err ->
                    _state.update { it.copy(snackbarMessage = "Create failed: ${err.message}") }
                }
        }
    }

    fun startZipImportFromUri(uri: Uri) {
        val ctx = getApplication<Application>()
        viewModelScope.launch {
            _state.update { it.copy(busyMessage = "Inspecting .zip archive...") }
            runCatching {
                val displayName = withContext(Dispatchers.IO) {
                    var name = "import.zip"
                    ctx.contentResolver.query(uri, arrayOf(OpenableColumns.DISPLAY_NAME), null, null, null)?.use { c ->
                        if (c.moveToFirst()) {
                            val idx = c.getColumnIndex(OpenableColumns.DISPLAY_NAME)
                            if (idx >= 0) {
                                val v = c.getString(idx)
                                if (!v.isNullOrBlank()) name = v
                            }
                        }
                    }
                    name
                }
                val tempFile = withContext(Dispatchers.IO) {
                    val dir = File(ctx.cacheDir, "zip_import").also { it.mkdirs() }
                    dir.listFiles()?.forEach { it.delete() }
                    val out = File(dir, "pending_import.zip")
                    ctx.contentResolver.openInputStream(uri)?.use { input ->
                        out.outputStream().use { output -> input.copyTo(output) }
                    } ?: error("Cannot read selected file")
                    out
                }
                val preview = RommCoreRepository.previewRetroArchZipImport(tempFile.absolutePath, "auto")
                Triple(tempFile.absolutePath, displayName, preview)
            }.onSuccess { (tmpPath, displayName, preview) ->
                _state.update {
                    it.copy(
                        busyMessage = null,
                        pendingZipImportPath = tmpPath,
                        pendingZipImportName = displayName,
                        zipImportPreview = preview,
                    )
                }
            }.onFailure { err ->
                _state.update {
                    it.copy(
                        busyMessage = null,
                        snackbarMessage = "Zip inspect failed: ${err.message}",
                    )
                }
            }
        }
    }

    fun changeZipImportMode(mode: String) {
        val tmpPath = _state.value.pendingZipImportPath ?: return
        viewModelScope.launch {
            runCatching { RommCoreRepository.previewRetroArchZipImport(tmpPath, mode) }
                .onSuccess { preview ->
                    _state.update { it.copy(zipImportPreview = preview) }
                }
                .onFailure { err ->
                    _state.update { it.copy(snackbarMessage = "Preview failed: ${err.message}") }
                }
        }
    }

    fun confirmZipImport() {
        val tmpPath = _state.value.pendingZipImportPath ?: return
        val mode = _state.value.zipImportPreview?.mode ?: "auto"
        viewModelScope.launch {
            _state.update { it.copy(busyMessage = "Importing .zip files...") }
            runCatching { RommCoreRepository.applyRetroArchZipImport(tmpPath, mode) }
                .onSuccess { res ->
                    runCatching { File(tmpPath).delete() }
                    _state.update {
                        it.copy(
                            busyMessage = null,
                            pendingZipImportPath = null,
                            pendingZipImportName = "",
                            zipImportPreview = null,
                            snackbarMessage = res.summary,
                        )
                    }
                    refreshRetroArchConfigFiles()
                    loadSettingsExtras()
                }
                .onFailure { err ->
                    _state.update {
                        it.copy(
                            busyMessage = null,
                            snackbarMessage = "Zip import failed: ${err.message}",
                        )
                    }
                }
        }
    }

    fun dismissZipImport() {
        val tmpPath = _state.value.pendingZipImportPath
        if (tmpPath != null) {
            runCatching { File(tmpPath).delete() }
        }
        _state.update {
            it.copy(
                pendingZipImportPath = null,
                pendingZipImportName = "",
                zipImportPreview = null,
            )
        }
    }

    fun smartSyncAllBios() {
        viewModelScope.launch {
            val mode = _state.value.config.biosSyncMode.ifBlank { "2way" }
            _state.update { it.copy(busyMessage = "Syncing BIOS files...") }
            runCatching {
                val res = RommCoreRepository.smartSyncAllBios(mode) { msg ->
                    _state.update { it.copy(busyMessage = msg) }
                }
                loadSettingsExtras()
                _state.update {
                    it.copy(
                        busyMessage = null,
                        snackbarMessage = "BIOS synced",
                    )
                }
            }.onFailure { err ->
                _state.update { it.copy(busyMessage = null, snackbarMessage = "BIOS sync failed: ${err.message}") }
            }
        }
    }

    fun syncSingleBios(rawJson: String) {
        viewModelScope.launch {
            runCatching {
                RommCoreRepository.syncSingleBios(rawJson)
                loadSettingsExtras()
                _state.update { it.copy(snackbarMessage = "BIOS downloaded") }
            }.onFailure { err ->
                _state.update { it.copy(snackbarMessage = "BIOS download failed: ${err.message}") }
            }
        }
    }

    fun uploadSingleBios(rawJson: String) {
        viewModelScope.launch {
            runCatching {
                RommCoreRepository.uploadSingleBios(rawJson)
                loadSettingsExtras()
                _state.update { it.copy(snackbarMessage = "BIOS uploaded") }
            }.onFailure { err ->
                _state.update { it.copy(snackbarMessage = "BIOS upload failed: ${err.message}") }
            }
        }
    }

    fun deleteLocalBios(rawJson: String) {
        viewModelScope.launch {
            runCatching {
                RommCoreRepository.deleteLocalBios(rawJson)
                loadSettingsExtras()
                _state.update { it.copy(snackbarMessage = "Local BIOS deleted") }
            }.onFailure { err ->
                _state.update { it.copy(snackbarMessage = "BIOS delete failed: ${err.message}") }
            }
        }
    }

    fun importBiosUri(uri: Uri, platformId: Int = 0, subDir: String = "", uploadToServer: Boolean = true, allowUnverifiedOverwrite: Boolean = false, allowCustom: Boolean = false) {
        viewModelScope.launch {
            val ctx = getApplication<Application>()
            val maxBytes = 64L * 1024L * 1024L
            _state.update { it.copy(busyMessage = "Validating BIOS file...") }
            runCatching {
                var displayName = "bios.bin"
                ctx.contentResolver.query(uri, arrayOf(OpenableColumns.DISPLAY_NAME, OpenableColumns.SIZE), null, null, null)?.use { c ->
                    if (c.moveToFirst()) {
                        val nIdx = c.getColumnIndex(OpenableColumns.DISPLAY_NAME)
                        val sIdx = c.getColumnIndex(OpenableColumns.SIZE)
                        if (nIdx >= 0 && !c.isNull(nIdx)) displayName = c.getString(nIdx)
                        if (sIdx >= 0 && !c.isNull(sIdx)) {
                            val sz = c.getLong(sIdx)
                            if (sz > maxBytes) throw IllegalArgumentException("BIOS file exceeds 64 MB limit")
                            if (sz == 0L) throw IllegalArgumentException("Selected BIOS file is empty")
                        }
                    }
                }
                val tmpDir = java.io.File(ctx.cacheDir, "bios_import").apply { mkdirs() }
                val tmpFile = java.io.File(tmpDir, "upload.tmp")
                try {
                    val ins = ctx.contentResolver.openInputStream(uri)
                        ?: throw IllegalStateException("Cannot open selected file")
                    ins.use { input ->
                        java.io.FileOutputStream(tmpFile).use { out ->
                            val buf = ByteArray(64 * 1024)
                            var total = 0L
                            while (true) {
                                val r = input.read(buf)
                                if (r <= 0) break
                                total += r
                                if (total > maxBytes) throw IllegalArgumentException("BIOS file exceeds 64 MB limit")
                                out.write(buf, 0, r)
                            }
                            if (total == 0L) throw IllegalArgumentException("Selected BIOS file is empty")
                        }
                    }
                    _state.update { it.copy(busyMessage = "Importing $displayName...") }
                    val res = RommCoreRepository.importBiosFile(
                        srcPath = tmpFile.absolutePath,
                        displayName = displayName,
                        platformId = platformId,
                        subDir = subDir,
                        uploadToServer = uploadToServer,
                        allowUnverifiedOverwrite = allowUnverifiedOverwrite,
                        allowCustom = allowCustom,
                    )
                    loadSettingsExtras()
                    val notes = buildList {
                        add(
                            when {
                                res.verified -> "Saved ${res.fileName} (verified)"
                                res.isKnownBios -> "Saved ${res.fileName} (unverified)"
                                else -> "Saved ${res.fileName}"
                            }
                        )
                        if (res.serverUploaded) add("uploaded to server")
                        if (res.warning.isNotBlank()) add(res.warning)
                        if (res.serverWarning.isNotBlank()) add(res.serverWarning)
                    }
                    _state.update { it.copy(busyMessage = null, snackbarMessage = notes.joinToString(" · ")) }
                } finally {
                    runCatching { tmpFile.delete() }
                }
            }.onFailure { err ->
                _state.update { it.copy(busyMessage = null, snackbarMessage = "BIOS import failed: ${err.message}") }
            }
        }
    }

    fun refreshLogs() {
        viewModelScope.launch {
            runCatching {
                val logs = RommCoreRepository.readLogs(100)
                _state.update { it.copy(logsText = logs) }
            }
        }
    }

    fun copyLogsToClipboard() {
        val ctx = getApplication<Application>()
        viewModelScope.launch {
            runCatching {
                val compact = RommCoreRepository.readLogsCompact(100).ifBlank { "No log entries yet." }
                val cm = ctx.getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager
                cm.setPrimaryClip(ClipData.newPlainText("RomM-Sync Logs (Compact 100)", compact))
                _state.update { it.copy(snackbarMessage = "Compact logs (latest 100 lines) copied") }
            }.onFailure { err ->
                _state.update { it.copy(snackbarMessage = "Copy failed: ${err.message}") }
            }
        }
    }

    fun exportLogsToTxt(mode: String) {
        viewModelScope.launch {
            runCatching {
                val st = _state.value
                val pkg = st.selectedRetroArchPkg.ifBlank { "com.retroarch.aarch64" }
                val raVer = st.installedRetroArch.firstOrNull { it.packageName == pkg }?.versionName.orEmpty().ifBlank { "unknown" }
                val cfg = st.config
                val inputDiag = GamepadSupport.buildInputProfilesDiagnostic(
                    connected = st.connectedControllers,
                    profiles = st.inputProfiles,
                    editingKey = st.editingInputProfileKey,
                    activeMode = st.activeInputProfileMode,
                    fallbackLayout = cfg.buttonLayout,
                )
                val androidSummary = listOf(
                    "app_version=${BuildConfig.VERSION_NAME} (${BuildConfig.VERSION_CODE})",
                    "device=${Build.MANUFACTURER} ${Build.MODEL}",
                    "android=API ${Build.VERSION.SDK_INT} (${Build.VERSION.RELEASE})",
                    "retroarch_pkg=$pkg",
                    "retroarch_ver=$raVer",
                    "manage_ra_config=${st.manageRetroArchConfig}",
                    "force_clean_exit=${st.forceCleanRetroArchExit}",
                    "ra_menu_scale=${st.raMenuScale.ifBlank { "auto" }}",
                    "all_files_access=${st.hasStoragePermission}",
                    "home_layout=${cfg.homeLayout}",
                    "button_layout=${cfg.buttonLayout}",
                    "show_header_clock=${cfg.showHeaderClock}",
                    "show_header_battery=${cfg.showHeaderBattery}",
                    "auto_sync_on_startup=${cfg.autoSyncOnStartup}",
                    "auto_sync_on_reconnect=${cfg.autoSyncOnReconnect}",
                    "auto_sync_on_play=${cfg.autoSyncOnPlay}",
                    "sync_mode=${cfg.syncMode}",
                    "sync_states=${cfg.syncStates}",
                    "extract_archives=${cfg.extractArchives}",
                    "default_save_slot=${cfg.defaultSaveSlot}",
                    "backup_keep_count=${cfg.backupKeepCount}",
                    "log_level=${cfg.logLevel}",
                    "skipped_update_ver=${cfg.skippedUpdateVer}",
                    "",
                    "[Input Profiles]",
                    inputDiag,
                ).joinToString("\n")

                val (content, modeTag, label) = when (mode) {
                    "compact_ra" -> Triple(
                        RommCoreRepository.readLogsCompactWithRetroArchConfig(100, pkg, androidSummary).ifBlank { "No log entries yet." },
                        "compact-ra",
                        "Compact + RetroArch Config",
                    )
                    "full" -> Triple(
                        RommCoreRepository.readLogsFull().ifBlank { "No log entries yet." },
                        "full",
                        "Full Log",
                    )
                    else -> Triple(
                        RommCoreRepository.readLogsCompact(100).ifBlank { "No log entries yet." },
                        "compact",
                        "Compact (100 lines)",
                    )
                }
                val ts = SimpleDateFormat("yyyyMMdd-HHmmss", Locale.US).format(Date())
                val fileName = "romm-sync-log-$modeTag-$ts.txt"
                val dlDir = Environment.getExternalStoragePublicDirectory(Environment.DIRECTORY_DOWNLOADS)
                val targetDir = if (dlDir != null && (dlDir.exists() || dlDir.mkdirs())) {
                    dlDir
                } else {
                    StoragePermissionHelper.defaultStorageRoot().also { it.mkdirs() }
                }
                val outFile = File(targetDir, fileName)
                outFile.writeText(content)
                _state.update { it.copy(snackbarMessage = "Exported $label: ${outFile.name}") }
            }.onFailure { err ->
                _state.update { it.copy(snackbarMessage = "Export failed: ${err.message}") }
            }
        }
    }

    private fun startPeriodicUpdateChecks() {
        if (periodicUpdateJob?.isActive == true) return
        periodicUpdateJob = viewModelScope.launch {
            while (true) {
                delay(updateCheckIntervalMs)
                val cur = _state.value
                if (hostInForeground && !cur.updateCheckBusy && !cur.showUpdatePopup) {
                    checkForUpdates(manual = false)
                }
            }
        }
    }

    fun checkForUpdates(manual: Boolean) {
        lastUpdateCheckAtMs = System.currentTimeMillis()
        viewModelScope.launch {
            if (manual) {
                _state.update { it.copy(updateCheckBusy = true, updateStatusText = "Checking GitHub Releases...") }
            }
            runCatching { RommCoreRepository.checkForUpdate(BuildConfig.VERSION_NAME) }
                .onSuccess { info ->
                    val shouldPopup = info.hasUpdate && (manual || !info.skipped)
                    val statusText = when {
                        info.hasUpdate -> "Update available: v${info.latestVersion}"
                        else -> ""
                    }
                    val snackMsg = when {
                        info.hasUpdate && info.skipped && !manual -> null
                        info.hasUpdate -> "Update available: v${info.latestVersion}"
                        manual -> "Already on latest version"
                        else -> null
                    }
                    _state.update {
                        it.copy(
                            latestRelease = info,
                            showUpdatePopup = if (manual) it.showUpdatePopup || info.hasUpdate else shouldPopup,
                            updateCheckBusy = false,
                            updateStatusText = statusText,
                            snackbarMessage = snackMsg ?: it.snackbarMessage,
                        )
                    }
                }
                .onFailure { err ->
                    val m = err.message ?: "Unknown error"
                    if (manual) {
                        _state.update {
                            it.copy(
                                updateCheckBusy = false,
                                updateStatusText = "Check failed: $m",
                                snackbarMessage = "Update check failed: $m",
                            )
                        }
                    } else {
                        _state.update { it.copy(updateCheckBusy = false) }
                        RommCoreRepository.logMessage("Silent update check failed: $m")
                    }
                }
        }
    }

    fun dismissUpdatePopup() {
        _state.update { it.copy(showUpdatePopup = false) }
    }

    fun skipUpdateVersion(version: String) {
        val clean = version.trim()
        if (clean.isBlank()) return
        _state.update { it.copy(showUpdatePopup = false) }
        updateConfig(ConfigPatchDTO(skippedUpdateVer = clean))
    }

    fun clearSkippedUpdate() {
        updateConfig(ConfigPatchDTO(skippedUpdateVer = ""))
    }

    fun downloadAndInstallUpdate(info: ReleaseInfoDTO) {
        val ctx = getApplication<Application>()
        viewModelScope.launch {
            val outDir = File(ctx.cacheDir, "updates").apply { mkdirs() }
            val apkFile = File(outDir, info.assetName.ifBlank { "romm-sync-android.apk" })
            _state.update {
                it.copy(
                    updateDownloadFraction = -1f,
                    updateDownloadDetail = "Starting download...",
                    updateStatusText = "Downloading v${info.latestVersion}...",
                    needsInstallPermission = false,
                )
            }
            runCatching {
                RommCoreRepository.downloadUpdate(info, apkFile.absolutePath) { done, total, _ ->
                    val frac = if (total > 0L) (done.toFloat() / total.toFloat()).coerceIn(0f, 1f) else -1f
                    val detail = if (total > 0L) {
                        String.format(Locale.US, "%.1f / %.1f MB (%d%%)", done / (1024f * 1024f), total / (1024f * 1024f), (frac * 100f).toInt())
                    } else {
                        String.format(Locale.US, "%.1f MB", done / (1024f * 1024f))
                    }
                    _state.update { it.copy(updateDownloadFraction = frac, updateDownloadDetail = detail) }
                }
                apkFile
            }.onSuccess { file ->
                _state.update {
                    it.copy(
                        updateDownloadFraction = null,
                        updateDownloadDetail = "",
                        downloadedApkPath = file.absolutePath,
                        updateStatusText = "Downloaded v${info.latestVersion}. Ready to install.",
                        showUpdatePopup = false,
                    )
                }
                launchApkInstaller(file)
            }.onFailure { err ->
                _state.update {
                    it.copy(
                        updateDownloadFraction = null,
                        updateDownloadDetail = "",
                        updateStatusText = "Download failed: ${err.message}",
                        snackbarMessage = "Update download failed: ${err.message}",
                    )
                }
            }
        }
    }

    fun installDownloadedApk() {
        val path = _state.value.downloadedApkPath ?: return
        val file = File(path)
        if (!file.exists()) {
            _state.update { it.copy(snackbarMessage = "Downloaded APK not found; please download again") }
            return
        }
        launchApkInstaller(file)
    }

    private fun launchApkInstaller(apkFile: File) {
        val ctx = getApplication<Application>()
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O && !ctx.packageManager.canRequestPackageInstalls()) {
            _state.update {
                it.copy(
                    needsInstallPermission = true,
                    snackbarMessage = "Allow Install Unknown Apps, then tap Install APK",
                )
            }
            val permIntent = Intent(Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES).apply {
                data = Uri.parse("package:${ctx.packageName}")
                addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
            }
            runCatching { ctx.startActivity(permIntent) }
            return
        }
        _state.update { it.copy(needsInstallPermission = false) }
        val uri = FileProvider.getUriForFile(ctx, "${BuildConfig.APPLICATION_ID}.fileprovider", apkFile)
        val intent = Intent(Intent.ACTION_VIEW).apply {
            setDataAndType(uri, "application/vnd.android.package-archive")
            addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_GRANT_READ_URI_PERMISSION)
        }
        runCatching { ctx.startActivity(intent) }
            .onFailure { err ->
                _state.update { it.copy(snackbarMessage = "Could not launch installer: ${err.message}") }
            }
    }

    fun clearLogs() {
        viewModelScope.launch {
            runCatching {
                RommCoreRepository.clearLogs()
                _state.update { it.copy(logsText = "", snackbarMessage = "Logs cleared") }
            }
        }
    }

    fun clearSnackbar() {
        _state.update { it.copy(snackbarMessage = null) }
    }
}
