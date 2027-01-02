package com.rommsync.app.data

import android.content.Context
import coil.ImageLoader
import coil.disk.DiskCache
import coil.memory.MemoryCache
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import kotlinx.serialization.encodeToString
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import okhttp3.OkHttpClient
import java.io.File
import java.security.SecureRandom
import java.security.cert.X509Certificate
import javax.net.ssl.SSLContext
import javax.net.ssl.TrustManager
import javax.net.ssl.X509TrustManager
import com.rommsync.app.platform.DeviceInfoHelper
import com.rommsync.app.platform.StoragePermissionHelper
import rommcore.Engine
import rommcore.ProgressListener
import java.util.TimeZone
import rommcore.Rommcore

object RommCoreRepository {
    val json = Json {
        ignoreUnknownKeys = true
        coerceInputValues = true
        isLenient = true
        encodeDefaults = false
    }

    @Volatile
    private var engine: Engine? = null

    @Volatile
    private var imageLoader: ImageLoader? = null

    @Volatile
    private var imageLoaderInsecure: Boolean = false

    fun invalidateImageLoader() {
        synchronized(this) {
            imageLoader = null
        }
    }

    fun syncTimeZone() {
        runCatching {
            val tz = TimeZone.getDefault()
            val offsetSec = tz.getOffset(System.currentTimeMillis()) / 1000
            Rommcore.setTimeZone(tz.id, offsetSec.toLong())
        }
    }

    fun ensureInitialized(context: Context): Engine {
        syncTimeZone()
        engine?.let { return it }
        synchronized(this) {
            engine?.let { return it }
            val appDir = context.filesDir.absolutePath
            val root = StoragePermissionHelper.defaultStorageRoot()
            if (StoragePermissionHelper.hasAllFilesAccess()) {
                StoragePermissionHelper.ensureDirectories(root)
            }
            val created = Rommcore.newEngine(appDir, root.absolutePath, DeviceInfoHelper.deviceName())
            engine = created
            return created
        }
    }

    fun getImageLoader(context: Context): ImageLoader {
        val wantInsecure = runCatching { engine?.isInsecureSkipVerify == true }.getOrDefault(false)
        imageLoader?.let {
            if (imageLoaderInsecure == wantInsecure) return it
        }
        synchronized(this) {
            imageLoader?.let {
                if (imageLoaderInsecure == wantInsecure) return it
            }
            val builder = OkHttpClient.Builder()
                .addInterceptor { chain ->
                    val req = chain.request()
                    val auth = engine?.authHeader.orEmpty()
                    val next = if (auth.isNotBlank()) {
                        req.newBuilder().header("Authorization", auth).build()
                    } else {
                        req
                    }
                    chain.proceed(next)
                }
            if (wantInsecure) {
                runCatching {
                    val trustAll = arrayOf<TrustManager>(object : X509TrustManager {
                        override fun checkClientTrusted(chain: Array<X509Certificate>, authType: String) {}
                        override fun checkServerTrusted(chain: Array<X509Certificate>, authType: String) {}
                        override fun getAcceptedIssuers(): Array<X509Certificate> = arrayOf()
                    })
                    val sslContext = SSLContext.getInstance("TLS").apply {
                        init(null, trustAll, SecureRandom())
                    }
                    builder.sslSocketFactory(sslContext.socketFactory, trustAll[0] as X509TrustManager)
                    builder.hostnameVerifier { _, _ -> true }
                }
            }
            val loader = ImageLoader.Builder(context.applicationContext)
                .okHttpClient(builder.build())
                .memoryCache {
                    MemoryCache.Builder(context.applicationContext)
                        .maxSizePercent(0.25)
                        .build()
                }
                .diskCache {
                    DiskCache.Builder()
                        .directory(File(context.applicationContext.cacheDir, "coil_covers"))
                        .maxSizeBytes(64L * 1024L * 1024L)
                        .build()
                }
                .crossfade(150)
                .allowHardware(true)
                .build()
            imageLoader = loader
            imageLoaderInsecure = wantInsecure
            return loader
        }
    }

    private fun eng(): Engine = checkNotNull(engine) { "RommCoreRepository not initialized" }

    suspend fun getConfig(): ConfigDTO = withContext(Dispatchers.IO) {
        json.decodeFromString(eng().configJSON)
    }

    suspend fun updateConfig(patch: ConfigPatchDTO): ConfigDTO = withContext(Dispatchers.IO) {
        val raw = json.encodeToString(patch)
        json.decodeFromString(eng().updateConfigJSON(raw))
    }

    suspend fun loginPassword(url: String, user: String, pass: String, insecure: Boolean): ConfigDTO =
        withContext(Dispatchers.IO) {
            invalidateImageLoader()
            json.decodeFromString(eng().loginPassword(url, user, pass, insecure))
        }

    suspend fun loginToken(url: String, token: String, insecure: Boolean): ConfigDTO =
        withContext(Dispatchers.IO) {
            invalidateImageLoader()
            json.decodeFromString(eng().loginToken(url, token, insecure))
        }

    suspend fun applyQrSetup(payload: String): ConfigDTO = withContext(Dispatchers.IO) {
        invalidateImageLoader()
        json.decodeFromString(eng().applyQRSetup(payload))
    }

    suspend fun logout() = withContext(Dispatchers.IO) {
        invalidateImageLoader()
        eng().logout()
    }

    suspend fun setRetroArchVersion(version: String) = withContext(Dispatchers.IO) {
        eng().setRetroArchVersion(version)
    }

    suspend fun setAndroidRetroArchPrefs(menuScale: String) = withContext(Dispatchers.IO) {
        eng().setAndroidRetroArchPrefs(menuScale)
    }

    suspend fun setAndroidInputOverrides(lines: String) = withContext(Dispatchers.IO) {
        eng().setAndroidInputOverrides(lines)
    }

    suspend fun checkOnline(): OnlineStatusDTO = withContext(Dispatchers.IO) {
        json.decodeFromString(eng().checkOnlineJSON())
    }

    suspend fun getDashboard(): DashboardStatusDTO = withContext(Dispatchers.IO) {
        json.decodeFromString(eng().dashboardStatusJSON)
    }

    suspend fun refreshCatalog(onProgress: (String) -> Unit) = withContext(Dispatchers.IO) {
        eng().refreshCatalog(object : ProgressListener {
            override fun onProgress(stage: String?, current: Long, total: Long, message: String?) {
                if (!message.isNullOrBlank()) onProgress(message)
            }
        })
    }

    suspend fun scanLocalLibrary(onProgress: (String) -> Unit): LocalScanSummaryDTO = withContext(Dispatchers.IO) {
        val raw = eng().scanLocalLibraryJSON(object : ProgressListener {
            override fun onProgress(stage: String?, current: Long, total: Long, message: String?) {
                if (!message.isNullOrBlank()) onProgress(message)
            }
        })
        json.decodeFromString(raw)
    }

    suspend fun listPlatforms(): List<PlatformDTO> = withContext(Dispatchers.IO) {
        json.decodeFromString(eng().listPlatformsJSON())
    }

    suspend fun listRoms(platformId: Int = 0, query: String = "", downloadedOnly: Boolean = false): List<RomSummaryDTO> =
        withContext(Dispatchers.IO) {
            json.decodeFromString(eng().listRomsJSON(platformId.toLong(), query, downloadedOnly))
        }

    suspend fun getRomDetail(romId: Int): RomDetailDTO = withContext(Dispatchers.IO) {
        json.decodeFromString(eng().getRomDetailJSON(romId.toLong()))
    }

    suspend fun refreshRomDetail(romId: Int): RomDetailDTO = withContext(Dispatchers.IO) {
        json.decodeFromString(eng().refreshRomDetailJSON(romId.toLong()))
    }

    suspend fun setActiveLocalRomFile(romId: Int, filePath: String) = withContext(Dispatchers.IO) {
        eng().setActiveLocalRomFile(romId.toLong(), filePath)
    }

    suspend fun deleteLocalRomFile(romId: Int, filePath: String) = withContext(Dispatchers.IO) {
        eng().deleteLocalRomFile(romId.toLong(), filePath)
    }

    suspend fun listRecentGames(limit: Int = 30): List<RecentGameDTO> = withContext(Dispatchers.IO) {
        json.decodeFromString(eng().listRecentGamesJSON(limit.toLong()))
    }

    suspend fun listRecentGamesOnline(limit: Int = 30): List<RecentGameDTO> = withContext(Dispatchers.IO) {
        json.decodeFromString(eng().listRecentGamesOnlineJSON(limit.toLong()))
    }

    suspend fun listRecentGamesCached(limit: Int = 30): List<RecentGameDTO> = withContext(Dispatchers.IO) {
        json.decodeFromString(eng().listRecentGamesCachedJSON(limit.toLong()))
    }

    suspend fun listSyncHistory(limit: Int = 30): List<SyncHistoryEntryDTO> = withContext(Dispatchers.IO) {
        json.decodeFromString(eng().listSyncHistoryJSON(limit.toLong()))
    }

    suspend fun downloadRom(
        romId: Int,
        onProgress: (stage: String, fraction: Float, detail: String) -> Unit,
    ): String = downloadRomFile(romId, 0, false, false, onProgress)

    suspend fun downloadRomFile(
        romId: Int,
        fileId: Int,
        downloadAll: Boolean,
        replaceExisting: Boolean,
        onProgress: (stage: String, fraction: Float, detail: String) -> Unit,
    ): String = withContext(Dispatchers.IO) {
        eng().downloadRomFile(
            romId.toLong(),
            fileId.toLong(),
            downloadAll,
            replaceExisting,
            object : ProgressListener {
                override fun onProgress(stage: String?, current: Long, total: Long, message: String?) {
                    val frac = if (current >= 0 && total > 0) (current.toFloat() / total.toFloat()).coerceIn(0f, 1f) else -1f
                    onProgress(stage.orEmpty(), frac, message.orEmpty())
                }
            },
        )
    }

    fun cancelDownload() {
        engine?.cancelDownload()
    }

    suspend fun deleteLocalRom(romId: Int, deleteSaves: Boolean) = withContext(Dispatchers.IO) {
        eng().deleteLocalRom(romId.toLong(), deleteSaves)
    }

    suspend fun syncAll(onProgress: (String) -> Unit): SyncResultDTO = withContext(Dispatchers.IO) {
        json.decodeFromString(eng().syncAll(object : ProgressListener {
            override fun onProgress(stage: String?, current: Long, total: Long, message: String?) {
                if (!message.isNullOrBlank()) onProgress(message)
            }
        }))
    }

    suspend fun syncRom(romId: Int): SyncResultDTO = withContext(Dispatchers.IO) {
        json.decodeFromString(eng().syncRomJSON(romId.toLong()))
    }

    suspend fun listConflicts(): List<SyncConflictDTO> = withContext(Dispatchers.IO) {
        json.decodeFromString(eng().listConflictsJSON())
    }

    suspend fun resolveConflict(conflictRawJson: String, choice: String, newSlotName: String = "") =
        withContext(Dispatchers.IO) {
            eng().resolveConflict(conflictRawJson, choice, newSlotName)
        }

    suspend fun buildSaveCatalog(romId: Int): List<SaveEntryDTO> = withContext(Dispatchers.IO) {
        json.decodeFromString(eng().buildSaveCatalogJSON(romId.toLong()))
    }

    suspend fun buildStateCatalog(romId: Int): List<StateEntryDTO> = withContext(Dispatchers.IO) {
        json.decodeFromString(eng().buildStateCatalogJSON(romId.toLong()))
    }

    suspend fun switchSaveSlot(romId: Int, entryRawJson: String) = withContext(Dispatchers.IO) {
        eng().switchSaveSlot(romId.toLong(), entryRawJson)
    }

    suspend fun duplicateSaveToSlot(romId: Int, entryRawJson: String, newSlot: String, switchToNew: Boolean) =
        withContext(Dispatchers.IO) {
            eng().duplicateSaveToSlot(romId.toLong(), entryRawJson, newSlot, switchToNew)
        }

    suspend fun uploadSaveSlot(romId: Int, entryRawJson: String, overwrite: Boolean) = withContext(Dispatchers.IO) {
        eng().uploadSaveSlot(romId.toLong(), entryRawJson, overwrite)
    }

    suspend fun deleteLocalSave(romId: Int, entryRawJson: String) = withContext(Dispatchers.IO) {
        eng().deleteLocalSave(romId.toLong(), entryRawJson)
    }

    suspend fun deleteServerSave(romId: Int, entryRawJson: String) = withContext(Dispatchers.IO) {
        eng().deleteServerSave(romId.toLong(), entryRawJson)
    }

    suspend fun uploadLocalState(romId: Int, entryRawJson: String) = withContext(Dispatchers.IO) {
        eng().uploadLocalState(romId.toLong(), entryRawJson)
    }

    suspend fun downloadServerStateToSlot(romId: Int, entryRawJson: String, targetSlot: String): String =
        withContext(Dispatchers.IO) {
            eng().downloadServerStateToSlot(romId.toLong(), entryRawJson, targetSlot)
        }

    suspend fun deleteLocalState(romId: Int, entryRawJson: String) = withContext(Dispatchers.IO) {
        eng().deleteLocalState(romId.toLong(), entryRawJson)
    }

    suspend fun deleteServerState(romId: Int, entryRawJson: String) = withContext(Dispatchers.IO) {
        eng().deleteServerState(romId.toLong(), entryRawJson)
    }

    suspend fun prepareLaunch(
        romId: Int,
        stateSlotKey: String,
        coreOverride: String,
        retroarchPkg: String,
        manageConfig: Boolean,
        biosModeOverride: String = "",
    ): ExternalLaunchSpec = withContext(Dispatchers.IO) {
        json.decodeFromString(
            eng().prepareLaunchWithBIOSJSON(romId.toLong(), stateSlotKey, coreOverride, biosModeOverride, retroarchPkg, manageConfig)
        )
    }

    suspend fun pollActiveSession(sessionId: String): PollResultDTO = withContext(Dispatchers.IO) {
        json.decodeFromString(eng().pollActiveSessionJSON(sessionId))
    }

    suspend fun finishActiveSession(sessionId: String): FinishSessionDTO = withContext(Dispatchers.IO) {
        json.decodeFromString(eng().finishActiveSessionJSON(sessionId))
    }

    suspend fun finishActiveSessionDeferred(sessionId: String): FinishSessionDTO = withContext(Dispatchers.IO) {
        json.decodeFromString(eng().finishActiveSessionDeferredJSON(sessionId))
    }

    suspend fun flushPendingQueue(): SyncResultDTO = withContext(Dispatchers.IO) {
        json.decodeFromString(eng().flushPendingQueueJSON())
    }

    suspend fun getAvailableCores(platformDir: String): List<String> = withContext(Dispatchers.IO) {
        json.decodeFromString(eng().getAvailableCoresJSON(platformDir))
    }

    suspend fun setRomCoreOverride(romId: Int, core: String) = withContext(Dispatchers.IO) {
        eng().setRomCoreOverride(romId.toLong(), core)
    }

    suspend fun buildBiosCatalogRaw(): List<Pair<BIOSEntryDTO, String>> = withContext(Dispatchers.IO) {
        val raw = eng().buildBIOSCatalogJSON()
        val arr = json.decodeFromString<JsonArray>(raw)
        arr.map { elem: JsonElement ->
            val obj = elem as JsonObject
            json.decodeFromString<BIOSEntryDTO>(obj.toString()) to obj.toString()
        }
    }

    suspend fun buildCoreCompatCatalog(): List<CoreCompatEntryDTO> = withContext(Dispatchers.IO) {
        json.decodeFromString(eng().buildCoreCompatCatalogJSON())
    }

    suspend fun listRequiredCores(): List<RequiredCoreDTO> = withContext(Dispatchers.IO) {
        json.decodeFromString(eng().listRequiredCoresJSON())
    }

    suspend fun syncRequiredCores(): List<RequiredCoreDTO> = withContext(Dispatchers.IO) {
        json.decodeFromString(eng().syncRequiredCoresJSON())
    }

    suspend fun prepareRetroArchCoreProbe(retroarchPkg: String): CoreProbeSpecDTO =
        withContext(Dispatchers.IO) {
            json.decodeFromString(eng().prepareRetroArchCoreProbeJSON(retroarchPkg))
        }

    suspend fun prepareRetroArchManageConfig(retroarchPkg: String): String =
        withContext(Dispatchers.IO) {
            eng().prepareRetroArchManageConfig(retroarchPkg)
        }

    suspend fun inspectCore(coreName: String): CoreInspectionDTO = withContext(Dispatchers.IO) {
        json.decodeFromString(eng().inspectCoreJSON(coreName))
    }

    suspend fun installAndroidCoreWithBackup(coreName: String): CoreInspectionDTO = withContext(Dispatchers.IO) {
        json.decodeFromString(eng().installAndroidCoreWithBackupJSON(coreName))
    }

    suspend fun rollbackAndroidCore(coreName: String): CoreInspectionDTO = withContext(Dispatchers.IO) {
        json.decodeFromString(eng().rollbackAndroidCoreJSON(coreName))
    }

    suspend fun downloadAndroidCore(coreName: String): String = withContext(Dispatchers.IO) {
        eng().downloadAndroidCore(coreName)
    }

    suspend fun downloadAllAndroidCores(
        reinstallExisting: Boolean = false,
        onProgress: (String) -> Unit,
    ): CoreDownloadSummaryDTO =
        withContext(Dispatchers.IO) {
            json.decodeFromString(
                eng().downloadAllAndroidCoresWithOpts(
                    reinstallExisting,
                    object : ProgressListener {
                        override fun onProgress(stage: String?, current: Long, total: Long, message: String?) {
                            if (!message.isNullOrBlank()) onProgress(message)
                        }
                    },
                )
            )
        }

    data class SettingsBundle(
        val overview: BIOSOverviewDTO,
        val biosEntries: List<Pair<BIOSEntryDTO, String>>,
        val requiredCores: List<RequiredCoreDTO>,
    )

    suspend fun buildSettingsBundle(): SettingsBundle = withContext(Dispatchers.IO) {
        val raw = eng().buildSettingsBundleJSON()
        val obj = json.parseToJsonElement(raw).jsonObject
        val overview = obj["overview"]?.let { json.decodeFromString<BIOSOverviewDTO>(it.toString()) } ?: BIOSOverviewDTO()
        val biosEntries = obj["bios_entries"]?.jsonArray?.map { elem ->
            val o = elem.jsonObject
            json.decodeFromString<BIOSEntryDTO>(o.toString()) to o.toString()
        } ?: emptyList()
        val requiredCores = obj["required_cores"]?.let {
            json.decodeFromString<List<RequiredCoreDTO>>(it.toString())
        } ?: emptyList()
        SettingsBundle(overview = overview, biosEntries = biosEntries, requiredCores = requiredCores)
    }

    suspend fun smartSyncAllBios(mode: String, onProgress: (String) -> Unit): BIOSSyncAllDTO =
        withContext(Dispatchers.IO) {
            json.decodeFromString(eng().smartSyncAllBIOS(mode, object : ProgressListener {
                override fun onProgress(stage: String?, current: Long, total: Long, message: String?) {
                    if (!message.isNullOrBlank()) onProgress(message)
                }
            }))
        }

    suspend fun syncSingleBios(rawJson: String) = withContext(Dispatchers.IO) {
        eng().syncSingleBIOS(rawJson)
    }

    suspend fun uploadSingleBios(rawJson: String) = withContext(Dispatchers.IO) {
        eng().uploadSingleBIOS(rawJson)
    }

    suspend fun deleteLocalBios(rawJson: String) = withContext(Dispatchers.IO) {
        eng().deleteLocalBIOS(rawJson)
    }

    suspend fun buildBiosOverview(): BIOSOverviewDTO = withContext(Dispatchers.IO) {
        json.decodeFromString(eng().buildBIOSOverviewJSON())
    }

    suspend fun importBiosFile(
        srcPath: String,
        displayName: String,
        platformId: Int,
        subDir: String,
        uploadToServer: Boolean,
        allowUnverifiedOverwrite: Boolean,
        allowCustom: Boolean,
    ): BIOSImportResultDTO = withContext(Dispatchers.IO) {
        json.decodeFromString(
            eng().importBIOSFileJSON(
                srcPath,
                displayName,
                platformId.toLong(),
                subDir,
                uploadToServer,
                allowUnverifiedOverwrite,
                allowCustom,
            )
        )
    }

    suspend fun readLogs(maxLines: Int = 200): String = withContext(Dispatchers.IO) {
        eng().readLogs(maxLines.toLong())
    }

    suspend fun readLogsFull(): String = withContext(Dispatchers.IO) {
        eng().readLogsFull()
    }

    suspend fun readLogsCompact(maxLines: Int = 100): String = withContext(Dispatchers.IO) {
        eng().readLogsCompact(maxLines.toLong())
    }

    suspend fun readLogsCompactWithRetroArchConfig(
        maxLines: Int = 100,
        retroarchPkg: String,
        androidSummary: String,
    ): String = withContext(Dispatchers.IO) {
        eng().readLogsCompactWithRetroArchConfig(maxLines.toLong(), retroarchPkg, androidSummary)
    }

    fun logMessage(msg: String) {
        runCatching { engine?.logMessage(msg) }
    }

    suspend fun clearLogs() = withContext(Dispatchers.IO) {
        eng().clearLogs()
    }

    suspend fun listRetroArchConfigFiles(): List<RetroArchConfigFileDTO> = withContext(Dispatchers.IO) {
        json.decodeFromString(eng().listRetroArchConfigFilesJSON())
    }

    suspend fun readRetroArchConfigFile(targetPath: String): String = withContext(Dispatchers.IO) {
        eng().readRetroArchConfigFile(targetPath)
    }

    suspend fun saveRetroArchConfigFile(targetPath: String, content: String) = withContext(Dispatchers.IO) {
        eng().saveRetroArchConfigFile(targetPath, content)
    }

    suspend fun restoreRetroArchConfigBackup(targetPath: String): String = withContext(Dispatchers.IO) {
        eng().restoreRetroArchConfigBackup(targetPath)
    }

    suspend fun deleteRetroArchConfigFile(targetPath: String) = withContext(Dispatchers.IO) {
        eng().deleteRetroArchConfigFile(targetPath)
    }

    suspend fun createRetroArchConfigFile(coreDisplayName: String, fileKind: String): String = withContext(Dispatchers.IO) {
        eng().createRetroArchConfigFile(coreDisplayName, fileKind)
    }

    suspend fun previewRetroArchZipImport(zipPath: String, mode: String): ZipImportPreviewDTO = withContext(Dispatchers.IO) {
        json.decodeFromString(eng().previewRetroArchZipImportJSON(zipPath, mode))
    }

    suspend fun applyRetroArchZipImport(zipPath: String, mode: String): ZipImportResultDTO = withContext(Dispatchers.IO) {
        json.decodeFromString(eng().applyRetroArchZipImportJSON(zipPath, mode))
    }

    suspend fun resetRetroArchSessionConfig(retroarchPkg: String): String = withContext(Dispatchers.IO) {
        eng().resetRetroArchSessionConfig(retroarchPkg)
    }

    suspend fun exportRetroArchConfigZip(outZipPath: String, mode: String): ZipExportResultDTO = withContext(Dispatchers.IO) {
        json.decodeFromString(eng().exportRetroArchConfigZipJSON(outZipPath, mode))
    }

    suspend fun applyRecommendedSaveConfig(retroarchPkg: String): String = withContext(Dispatchers.IO) {
        eng().applyRecommendedSaveConfig(retroarchPkg)
    }

    suspend fun checkForUpdate(currentVersion: String): ReleaseInfoDTO = withContext(Dispatchers.IO) {
        json.decodeFromString(eng().checkForUpdateJSON(currentVersion))
    }

    suspend fun downloadUpdate(
        info: ReleaseInfoDTO,
        destPath: String,
        onProgress: (Long, Long, String) -> Unit,
    ) = withContext(Dispatchers.IO) {
        val raw = json.encodeToString(info)
        eng().downloadUpdate(
            raw,
            destPath,
            object : ProgressListener {
                override fun onProgress(stage: String, current: Long, total: Long, message: String) {
                    onProgress(current, total, message)
                }
            },
        )
    }
}
