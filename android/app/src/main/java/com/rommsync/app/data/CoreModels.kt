package com.rommsync.app.data

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable

@Serializable
data class ConfigDTO(
    @SerialName("server_url") val serverUrl: String = "",
    @SerialName("auth_type") val authType: String = "bearer",
    val username: String = "",
    @SerialName("device_id") val deviceId: String = "",
    @SerialName("device_name") val deviceName: String = "",
    @SerialName("insecure_skip_verify") val insecureSkipVerify: Boolean = false,
    @SerialName("is_configured") val isConfigured: Boolean = false,
    @SerialName("roms_dir") val romsDir: String = "",
    @SerialName("savestates_dir") val savestatesDir: String = "",
    @SerialName("bios_dir") val biosDir: String = "",
    @SerialName("auto_sync_on_startup") val autoSyncOnStartup: Boolean = true,
    @SerialName("auto_sync_on_reconnect") val autoSyncOnReconnect: Boolean = true,
    @SerialName("auto_sync_on_play") val autoSyncOnPlay: Boolean = true,
    @SerialName("sync_mode") val syncMode: String = "diff",
    @SerialName("sync_policy") val syncPolicy: String = "newest_wins",
    @SerialName("save_mode") val saveMode: String = "both",
    @SerialName("sync_states") val syncStates: Boolean = true,
    @SerialName("extract_archives") val extractArchives: Boolean = true,
    @SerialName("backup_keep_count") val backupKeepCount: Int = 3,
    @SerialName("default_save_slot") val defaultSaveSlot: String = "autosave",
    @SerialName("play_button_mode") val playButtonMode: String = "save",
    @SerialName("bios_compat_mode") val biosCompatMode: String = "hle",
    @SerialName("bios_sync_mode") val biosSyncMode: String = "2way",
    @SerialName("show_header_clock") val showHeaderClock: Boolean = true,
    @SerialName("show_header_battery") val showHeaderBattery: Boolean = true,
    @SerialName("home_layout") val homeLayout: String = "grid",
    @SerialName("button_layout") val buttonLayout: String = "auto",
    @SerialName("log_max_size_kb") val logMaxSizeKb: Int = 2048,
    @SerialName("log_level") val logLevel: String = "normal",
    @SerialName("auto_check_updates") val autoCheckUpdates: Boolean = true,
    @SerialName("skipped_update_version") val skippedUpdateVer: String = "",
    @SerialName("update_repo") val updateRepo: String = "",
    @SerialName("core_overrides") val coreOverrides: Map<String, String> = emptyMap(),
)

@Serializable
data class ConfigPatchDTO(
    @SerialName("device_name") val deviceName: String? = null,
    @SerialName("auto_sync_on_startup") val autoSyncOnStartup: Boolean? = null,
    @SerialName("auto_sync_on_reconnect") val autoSyncOnReconnect: Boolean? = null,
    @SerialName("auto_sync_on_play") val autoSyncOnPlay: Boolean? = null,
    @SerialName("sync_mode") val syncMode: String? = null,
    @SerialName("sync_policy") val syncPolicy: String? = null,
    @SerialName("save_mode") val saveMode: String? = null,
    @SerialName("extract_archives") val extractArchives: Boolean? = null,
    @SerialName("backup_keep_count") val backupKeepCount: Int? = null,
    @SerialName("default_save_slot") val defaultSaveSlot: String? = null,
    @SerialName("play_button_mode") val playButtonMode: String? = null,
    @SerialName("bios_compat_mode") val biosCompatMode: String? = null,
    @SerialName("bios_sync_mode") val biosSyncMode: String? = null,
    @SerialName("show_header_clock") val showHeaderClock: Boolean? = null,
    @SerialName("show_header_battery") val showHeaderBattery: Boolean? = null,
    @SerialName("home_layout") val homeLayout: String? = null,
    @SerialName("button_layout") val buttonLayout: String? = null,
    @SerialName("log_max_size_kb") val logMaxSizeKb: Int? = null,
    @SerialName("log_level") val logLevel: String? = null,
    @SerialName("auto_check_updates") val autoCheckUpdates: Boolean? = null,
    @SerialName("skipped_update_version") val skippedUpdateVer: String? = null,
)

@Serializable
data class OnlineStatusDTO(
    val online: Boolean = false,
    val changed: Boolean = false,
    @SerialName("server_version") val serverVersion: String = "",
)

@Serializable
data class DashboardStatusDTO(
    val online: Boolean = false,
    @SerialName("server_url") val serverUrl: String = "",
    @SerialName("server_version") val serverVersion: String = "",
    @SerialName("device_name") val deviceName: String = "",
    @SerialName("platform_count") val platformCount: Int = 0,
    @SerialName("downloaded_count") val downloadedCount: Int = 0,
    @SerialName("pending_count") val pendingCount: Int = 0,
    @SerialName("pending_session_count") val pendingSessionCount: Int = 0,
    @SerialName("conflict_count") val conflictCount: Int = 0,
)

@Serializable
data class SyncHistoryEntryDTO(
    val id: Long = 0,
    val ts: String = "",
    val kind: String = "",
    val action: String = "",
    @SerialName("rom_id") val romId: Int = 0,
    @SerialName("rom_name") val romName: String = "",
    val detail: String = "",
    val ok: Boolean = true,
)

@Serializable
data class PlatformDTO(
    val id: Int = 0,
    val slug: String = "",
    @SerialName("fs_slug") val fsSlug: String = "",
    @SerialName("platform_dir") val platformDir: String = "",
    val name: String = "",
    @SerialName("rom_count") val romCount: Int = 0,
    @SerialName("downloaded_count") val downloadedCount: Int = 0,
    @SerialName("pending_count") val pendingCount: Int = 0,
)

@Serializable
data class RomSummaryDTO(
    val id: Int = 0,
    @SerialName("platform_id") val platformId: Int = 0,
    @SerialName("platform_slug") val platformSlug: String = "",
    @SerialName("platform_dir") val platformDir: String = "",
    @SerialName("platform_name") val platformName: String = "",
    val name: String = "",
    @SerialName("fs_name") val fsName: String = "",
    @SerialName("fs_size_bytes") val fsSizeBytes: Long = 0,
    @SerialName("cover_url") val coverUrl: String = "",
    @SerialName("local_cover") val localCover: String = "",
    val downloaded: Boolean = false,
    @SerialName("local_path") val localPath: String = "",
    @SerialName("save_badge") val saveBadge: String = "",
    @SerialName("state_badge") val stateBadge: String = "",
    @SerialName("last_played_ms") val lastPlayedMs: Long = 0,
)

@Serializable
data class RomFileDTO(
    val id: Int = 0,
    @SerialName("file_name") val fileName: String = "",
    @SerialName("file_path") val filePath: String = "",
    @SerialName("file_size_bytes") val fileSizeBytes: Long = 0,
    @SerialName("is_local") val isLocal: Boolean = false,
    @SerialName("local_path") val localPath: String = "",
)

@Serializable
data class LocalRomFileDTO(
    val path: String = "",
    @SerialName("file_name") val fileName: String = "",
    @SerialName("size_bytes") val sizeBytes: Long = 0,
    @SerialName("is_active") val isActive: Boolean = false,
)

@Serializable
data class RomDetailDTO(
    val id: Int = 0,
    @SerialName("platform_id") val platformId: Int = 0,
    @SerialName("platform_slug") val platformSlug: String = "",
    @SerialName("platform_dir") val platformDir: String = "",
    @SerialName("platform_name") val platformName: String = "",
    val name: String = "",
    val summary: String = "",
    @SerialName("fs_name") val fsName: String = "",
    @SerialName("fs_size_bytes") val fsSizeBytes: Long = 0,
    @SerialName("cover_url") val coverUrl: String = "",
    @SerialName("local_cover") val localCover: String = "",
    val downloaded: Boolean = false,
    @SerialName("local_path") val localPath: String = "",
    @SerialName("rom_stem") val romStem: String = "",
    @SerialName("active_core") val activeCore: String = "",
    @SerialName("core_override") val coreOverride: String = "",
    @SerialName("active_save_slot") val activeSaveSlot: String = "",
    @SerialName("save_badge") val saveBadge: String = "NO SAVE",
    @SerialName("save_reason") val saveReason: String = "",
    @SerialName("state_badge") val stateBadge: String = "NO SAVE",
    @SerialName("state_reason") val stateReason: String = "",
    @SerialName("latest_save_line") val latestSaveLine: String = "",
    @SerialName("latest_state_line") val latestStateLine: String = "",
    @SerialName("checked_online") val checkedOnline: Boolean = false,
    @SerialName("local_state_count") val localStateCount: Int = 0,
    @SerialName("server_state_count") val serverStateCount: Int = 0,
    @SerialName("multi_file") val multiFile: Boolean = false,
    val files: List<RomFileDTO> = emptyList(),
    @SerialName("local_files") val localFiles: List<LocalRomFileDTO> = emptyList(),
)

@Serializable
data class RecentGameDTO(
    @SerialName("rom_id") val romId: Int = 0,
    @SerialName("platform_id") val platformId: Int = 0,
    @SerialName("platform_slug") val platformSlug: String = "",
    @SerialName("platform_dir") val platformDir: String = "",
    @SerialName("platform_name") val platformName: String = "",
    @SerialName("rom_name") val romName: String = "",
    @SerialName("cover_url") val coverUrl: String = "",
    @SerialName("local_cover") val localCover: String = "",
    val downloaded: Boolean = false,
    @SerialName("last_played_ms") val lastPlayedMs: Long = 0,
    @SerialName("source_device") val sourceDevice: String = "",
    @SerialName("is_local_device") val isLocalDevice: Boolean = true,
    @SerialName("save_slot") val saveSlot: String = "",
    @SerialName("latest_kind") val latestKind: String = "",
    val badge: String = "SYNC",
    @SerialName("badge_reason") val badgeReason: String = "",
)

@Serializable
data class SyncResultDTO(
    val uploaded: Int = 0,
    val downloaded: Int = 0,
    val conflicts: List<SyncConflictDTO> = emptyList(),
    val errors: List<String> = emptyList(),
)

@Serializable
data class SyncConflictDTO(
    val kind: String = "",
    @SerialName("rom_id") val romId: Int = 0,
    @SerialName("rom_name") val romName: String = "",
    @SerialName("platform_dir") val platformDir: String = "",
    @SerialName("slot_key") val slotKey: String = "",
    @SerialName("file_name") val fileName: String = "",
    @SerialName("local_path") val localPath: String = "",
    @SerialName("local_md5") val localMd5: String = "",
    @SerialName("local_size") val localSize: Long = 0,
    @SerialName("local_mod_time_ms") val localModTimeMs: Long = 0,
    @SerialName("local_core") val localCore: String = "",
    @SerialName("local_thumb") val localThumb: String = "",
    @SerialName("server_id") val serverId: Int = 0,
    @SerialName("server_md5") val serverMd5: String = "",
    @SerialName("server_size") val serverSize: Long = 0,
    @SerialName("server_mod_time_ms") val serverModTimeMs: Long = 0,
    @SerialName("server_core") val serverCore: String = "",
    @SerialName("server_device") val serverDevice: String = "",
    @SerialName("server_thumb_url") val serverThumbUrl: String = "",
    val reason: String = "",
    @SerialName("raw_json") val rawJson: String = "",
)

@Serializable
data class SaveEntryDTO(
    @SerialName("slot_name") val slotName: String = "",
    @SerialName("display_name") val displayName: String = "",
    val location: String = "",
    val badge: String = "",
    val reason: String = "",
    @SerialName("is_active") val isActive: Boolean = false,
    @SerialName("has_local") val hasLocal: Boolean = false,
    @SerialName("has_server") val hasServer: Boolean = false,
    @SerialName("is_historical") val isHistorical: Boolean = false,
    @SerialName("local_path") val localPath: String = "",
    @SerialName("local_size") val localSize: Long = 0,
    @SerialName("local_time_ms") val localTimeMs: Long = 0,
    @SerialName("local_core") val localCore: String = "",
    @SerialName("local_thumb") val localThumb: String = "",
    @SerialName("server_id") val serverId: Int = 0,
    @SerialName("server_size") val serverSize: Long = 0,
    @SerialName("server_time_ms") val serverTimeMs: Long = 0,
    @SerialName("server_core") val serverCore: String = "",
    @SerialName("server_device") val serverDevice: String = "",
    @SerialName("server_thumb_url") val serverThumbUrl: String = "",
    @SerialName("effective_time_ms") val effectiveTimeMs: Long = 0,
    @SerialName("compat_status") val compatStatus: String = "",
    @SerialName("raw_json") val rawJson: String = "",
)

@Serializable
data class StateEntryDTO(
    @SerialName("slot_key") val slotKey: String = "",
    @SerialName("display_name") val displayName: String = "",
    val location: String = "",
    val badge: String = "",
    val reason: String = "",
    @SerialName("has_local") val hasLocal: Boolean = false,
    @SerialName("has_server") val hasServer: Boolean = false,
    @SerialName("is_historical") val isHistorical: Boolean = false,
    @SerialName("local_path") val localPath: String = "",
    @SerialName("local_size") val localSize: Long = 0,
    @SerialName("local_time_ms") val localTimeMs: Long = 0,
    @SerialName("local_core") val localCore: String = "",
    @SerialName("local_thumb") val localThumb: String = "",
    @SerialName("server_id") val serverId: Int = 0,
    @SerialName("server_size") val serverSize: Long = 0,
    @SerialName("server_time_ms") val serverTimeMs: Long = 0,
    @SerialName("server_core") val serverCore: String = "",
    @SerialName("server_device") val serverDevice: String = "",
    @SerialName("server_thumb_url") val serverThumbUrl: String = "",
    @SerialName("effective_time_ms") val effectiveTimeMs: Long = 0,
    @SerialName("compat_status") val compatStatus: String = "",
    @SerialName("raw_json") val rawJson: String = "",
)

@Serializable
data class ExternalLaunchSpec(
    @SerialName("session_id") val sessionId: String = "",
    @SerialName("rom_id") val romId: Int = 0,
    @SerialName("rom_name") val romName: String = "",
    @SerialName("platform_dir") val platformDir: String = "",
    @SerialName("rom_path") val romPath: String = "",
    @SerialName("rom_stem") val romStem: String = "",
    @SerialName("core_name") val coreName: String = "",
    @SerialName("core_libretro_file") val coreLibretroFile: String = "",
    @SerialName("config_file_path") val configFilePath: String = "",
    @SerialName("save_dir") val saveDir: String = "",
    @SerialName("state_dir") val stateDir: String = "",
    @SerialName("active_save_slot") val activeSaveSlot: String = "",
    @SerialName("staged_auto_state_path") val stagedAutoStatePath: String = "",
    @SerialName("switched_core_from") val switchedCoreFrom: String = "",
    @SerialName("switched_core_to") val switchedCoreTo: String = "",
    val offline: Boolean = false,
    val warnings: List<String> = emptyList(),
)

@Serializable
data class PollResultDTO(
    @SerialName("session_id") val sessionId: String = "",
    val active: Boolean = false,
    @SerialName("uploaded_saves") val uploadedSaves: Int = 0,
    @SerialName("uploaded_states") val uploadedStates: Int = 0,
    val queued: Int = 0,
    val online: Boolean = false,
    val error: String = "",
)

@Serializable
data class FinishSessionDTO(
    val offline: Boolean = false,
    @SerialName("effective_core") val effectiveCore: String = "",
    val uploaded: Int = 0,
    val downloaded: Int = 0,
    val queued: Int = 0,
    @SerialName("conflict_count") val conflictCount: Int = 0,
    val errors: List<String> = emptyList(),
    @SerialName("state_load_failed") val stateLoadFailed: Boolean = false,
    @SerialName("core_missing") val coreMissing: Boolean = false,
    @SerialName("diag_message") val diagMessage: String = "",
    @SerialName("suggested_cores") val suggestedCores: List<String> = emptyList(),
)

@Serializable
data class RequiredCoreDTO(
    @SerialName("core_name") val coreName: String = "",
    @SerialName("display_name") val displayName: String = "",
    @SerialName("so_file_name") val soFileName: String = "",
    val platforms: List<String> = emptyList(),
    @SerialName("local_version") val localVersion: String = "",
    val downloaded: Boolean = false,
    @SerialName("in_retroarch") val inRetroArch: Boolean = false,
    val status: String = "",
    @SerialName("local_path") val localPath: String = "",
    val detected: Boolean = false,
    @SerialName("detected_paths") val detectedPaths: List<String> = emptyList(),
    @SerialName("active_path") val activePath: String = "",
    @SerialName("has_os_bundled") val hasOsBundled: Boolean = false,
    @SerialName("has_backup") val hasBackup: Boolean = false,
    @SerialName("backup_original_path") val backupOriginalPath: String = "",
    @SerialName("backup_created_at") val backupCreatedAt: String = "",
)

@Serializable
data class CoreLocationMatchDTO(
    val path: String = "",
    @SerialName("info_path") val infoPath: String = "",
    val label: String = "",
    @SerialName("read_only_os") val readOnlyOs: Boolean = false,
    val writable: Boolean = false,
    val version: String = "",
    @SerialName("size_bytes") val sizeBytes: Long = 0,
    @SerialName("mod_time") val modTime: String = "",
    @SerialName("is_active") val isActive: Boolean = false,
)

@Serializable
data class CoreBackupManifestDTO(
    val core: String = "",
    @SerialName("created_at") val createdAt: String = "",
    @SerialName("original_path") val originalPath: String = "",
    @SerialName("original_label") val originalLabel: String = "",
    @SerialName("original_read_only_os") val originalReadOnlyOs: Boolean = false,
    @SerialName("original_version") val originalVersion: String = "",
    @SerialName("installed_path") val installedPath: String = "",
    @SerialName("prefer_user_override") val preferUserOverride: Boolean = false,
)

@Serializable
data class CoreInspectionDTO(
    @SerialName("core_name") val coreName: String = "",
    @SerialName("so_file_name") val soFileName: String = "",
    val detected: Boolean = false,
    @SerialName("has_os_bundled") val hasOsBundled: Boolean = false,
    @SerialName("has_user_installed") val hasUserInstalled: Boolean = false,
    @SerialName("active_path") val activePath: String = "",
    @SerialName("active_label") val activeLabel: String = "",
    @SerialName("target_install_dir") val targetInstallDir: String = "",
    val matches: List<CoreLocationMatchDTO> = emptyList(),
    val backup: CoreBackupManifestDTO? = null,
)

@Serializable
data class CoreDownloadSummaryDTO(
    val downloaded: Int = 0,
    val skipped: Int = 0,
    val errors: List<String> = emptyList(),
)

@Serializable
data class CoreProbeSpecDTO(
    @SerialName("config_path") val configPath: String = "",
    @SerialName("cache_path") val cachePath: String = "",
)

@Serializable
data class MissingStateErrorDTO(
    val kind: String = "",
    @SerialName("rom_id") val romId: Int = 0,
    @SerialName("state_id") val stateId: Int = 0,
    val label: String = "",
    val message: String = "",
)

@Serializable
data class BIOSSyncAllDTO(
    val downloaded: Int = 0,
    val uploaded: Int = 0,
    val skipped: Int = 0,
    val errors: List<String> = emptyList(),
)

@Serializable
data class BIOSEntryDTO(
    @SerialName("FileName") val fileName: String = "",
    @SerialName("PlatformID") val platformId: Int = 0,
    @SerialName("PlatformName") val platformName: String = "",
    @SerialName("PlatformDir") val platformDir: String = "",
    @SerialName("Status") val status: String = "",
    @SerialName("HasLocal") val hasLocal: Boolean = false,
    @SerialName("HasServer") val hasServer: Boolean = false,
    @SerialName("LocalSize") val localSize: Long = 0,
    @SerialName("ServerSize") val serverSize: Long = 0,
    @SerialName("LocalMD5") val localMd5: String = "",
    @SerialName("LocalCRC") val localCrc: String = "",
    @SerialName("LocalVerified") val localVerified: Boolean = false,
    @SerialName("IsKnownBIOS") val isKnownBios: Boolean = false,
    @SerialName("UsedByCores") val usedByCores: List<String> = emptyList(),
)

@Serializable
data class EmulatorReadinessDTO(
    @SerialName("core_name") val coreName: String = "",
    @SerialName("display_name") val displayName: String = "",
    @SerialName("so_file_name") val soFileName: String = "",
    val platforms: List<String> = emptyList(),
    @SerialName("primary_platform_id") val primaryPlatformId: Int = 0,
    @SerialName("primary_platform_dir") val primaryPlatformDir: String = "",
    @SerialName("local_version") val localVersion: String = "",
    val downloaded: Boolean = false,
    @SerialName("in_retroarch") val inRetroArch: Boolean = false,
    @SerialName("downloaded_path") val downloadedPath: String = "",
    val detected: Boolean = false,
    @SerialName("detected_paths") val detectedPaths: List<String> = emptyList(),
    @SerialName("active_path") val activePath: String = "",
    @SerialName("has_os_bundled") val hasOsBundled: Boolean = false,
    @SerialName("has_backup") val hasBackup: Boolean = false,
    @SerialName("backup_original_path") val backupOriginalPath: String = "",
    @SerialName("backup_created_at") val backupCreatedAt: String = "",
    @SerialName("core_status") val coreStatus: String = "",
    @SerialName("supports_hle") val supportsHle: Boolean = false,
    @SerialName("bios_required") val biosRequired: Boolean = false,
    @SerialName("allow_bios_upload") val allowBiosUpload: Boolean = true,
    @SerialName("bios_status") val biosStatus: String = "",
    @SerialName("bios_summary") val biosSummary: String = "",
    @SerialName("bios_ready_count") val biosReadyCount: Int = 0,
    @SerialName("bios_total_count") val biosTotalCount: Int = 0,
    @SerialName("bios_entries") val biosEntries: List<BIOSEntryDTO> = emptyList(),
    @SerialName("overall_status") val overallStatus: String = "",
)

@Serializable
data class BIOSOverviewDTO(
    val emulators: List<EmulatorReadinessDTO> = emptyList(),
    @SerialName("other_bios") val otherBios: List<BIOSEntryDTO> = emptyList(),
    @SerialName("cores_ready") val coresReady: Int = 0,
    @SerialName("cores_total") val coresTotal: Int = 0,
    @SerialName("bios_ready") val biosReady: Int = 0,
    @SerialName("bios_total") val biosTotal: Int = 0,
    @SerialName("missing_count") val missingCount: Int = 0,
    @SerialName("bios_compat_mode") val biosCompatMode: String = "auto",
    @SerialName("bios_sync_mode") val biosSyncMode: String = "2way",
)

@Serializable
data class BIOSImportResultDTO(
    @SerialName("file_name") val fileName: String = "",
    @SerialName("local_path") val localPath: String = "",
    val size: Long = 0,
    val md5: String = "",
    val crc32: String = "",
    @SerialName("is_known_bios") val isKnownBios: Boolean = false,
    val verified: Boolean = false,
    val warning: String = "",
    @SerialName("platform_id") val platformId: Int = 0,
    @SerialName("platform_dir") val platformDir: String = "",
    @SerialName("server_uploaded") val serverUploaded: Boolean = false,
    @SerialName("server_warning") val serverWarning: String = "",
)

@Serializable
data class CoreCompatEntryDTO(
    @SerialName("Core") val coreName: String = "",
    @SerialName("DisplayName") val coreDisplayName: String = "",
    @SerialName("PlatformName") val displayName: String = "",
    @SerialName("LocalVersion") val localVersion: String = "",
    @SerialName("LocalRAVersion") val localRaVersion: String = "",
    @SerialName("ServerVersion") val serverVersion: String = "",
    @SerialName("ServerRAVersion") val serverRaVersion: String = "",
    @SerialName("InRetroArch") val inRetroArch: Boolean = false,
    @SerialName("Status") val status: String = "",
)

@Serializable
data class RetroArchConfigFileDTO(
    @SerialName("path") val path: String = "",
    @SerialName("label") val label: String = "",
    @SerialName("category") val category: String = "",
    @SerialName("size") val size: Long = 0,
    @SerialName("exists") val exists: Boolean = false,
    @SerialName("has_backup") val hasBackup: Boolean = false,
    @SerialName("read_only") val readOnly: Boolean = false,
)

@Serializable
data class ZipImportEntryDTO(
    @SerialName("zip_name") val zipName: String = "",
    @SerialName("dest_path") val destPath: String = "",
    @SerialName("size") val size: Long = 0,
    @SerialName("will_overwrite") val willOverwrite: Boolean = false,
)

@Serializable
data class ZipImportPreviewDTO(
    @SerialName("mode") val mode: String = "auto",
    @SerialName("total_files") val totalFiles: Int = 0,
    @SerialName("total_bytes") val totalBytes: Long = 0,
    @SerialName("overwrite_count") val overwriteCount: Int = 0,
    @SerialName("entries") val entries: List<ZipImportEntryDTO> = emptyList(),
    @SerialName("warnings") val warnings: List<String> = emptyList(),
)

@Serializable
data class ZipImportResultDTO(
    @SerialName("mode") val mode: String = "auto",
    @SerialName("imported_files") val importedFiles: Int = 0,
    @SerialName("backed_up_files") val backedUpFiles: Int = 0,
    @SerialName("mirrored_bios") val mirroredBios: Int = 0,
    @SerialName("has_core_so") val hasCoreSo: Boolean = false,
    @SerialName("summary") val summary: String = "",
)

@Serializable
data class ZipExportResultDTO(
    @SerialName("mode") val mode: String = "configs",
    @SerialName("out_path") val outPath: String = "",
    @SerialName("exported_files") val exportedFiles: Int = 0,
    @SerialName("total_bytes") val totalBytes: Long = 0,
    @SerialName("summary") val summary: String = "",
)

@Serializable
data class ReleaseInfoDTO(
    @SerialName("repo") val repo: String = "",
    @SerialName("current_version") val currentVersion: String = "",
    @SerialName("latest_version") val latestVersion: String = "",
    @SerialName("tag_name") val tagName: String = "",
    @SerialName("release_url") val releaseUrl: String = "",
    @SerialName("asset_name") val assetName: String = "",
    @SerialName("asset_url") val assetUrl: String = "",
    @SerialName("asset_size") val assetSize: Long = 0,
    @SerialName("asset_sha256") val assetSha256: String = "",
    @SerialName("notes") val notes: String = "",
    @SerialName("short_notes") val shortNotes: List<String> = emptyList(),
    @SerialName("published_at") val publishedAt: String = "",
    @SerialName("has_update") val hasUpdate: Boolean = false,
    @SerialName("skipped") val skipped: Boolean = false,
    @SerialName("checked_at") val checkedAt: String = "",
)

@Serializable
data class LocalScanSummaryDTO(
    val checked: Int = 0,
    val linked: Int = 0,
    val pruned: Int = 0,
    @SerialName("already_linked") val alreadyLinked: Int = 0,
    @SerialName("local_total") val localTotal: Int = 0,
)
