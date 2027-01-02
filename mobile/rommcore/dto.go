package rommcore

import "romm-sync/internal/syncer"

// ProgressListener receives progress callbacks from long-running Go operations
// (catalog refresh, ROM download, sync all, BIOS smart sync).
type ProgressListener interface {
	OnProgress(stage string, current int64, total int64, message string)
}

type ConfigDTO struct {
	ServerURL          string            `json:"server_url"`
	AuthType           string            `json:"auth_type"`
	Username           string            `json:"username,omitempty"`
	DeviceID           string            `json:"device_id,omitempty"`
	DeviceName         string            `json:"device_name"`
	InsecureSkipVerify bool              `json:"insecure_skip_verify"`
	IsConfigured       bool              `json:"is_configured"`
	RomsDir            string            `json:"roms_dir"`
	SaveStatesDir      string            `json:"savestates_dir"`
	BIOSDir            string            `json:"bios_dir"`
	AutoSyncOnStartup   bool             `json:"auto_sync_on_startup"`
	AutoSyncOnReconnect bool             `json:"auto_sync_on_reconnect"`
	AutoSyncOnPlay     bool              `json:"auto_sync_on_play"`
	SyncMode           string            `json:"sync_mode"`
	SyncPolicy         string            `json:"sync_policy"`
	SaveMode           string            `json:"save_mode"`
	SyncStates         bool              `json:"sync_states"`
	ExtractArchives    bool              `json:"extract_archives"`
	BackupKeepCount    int               `json:"backup_keep_count"`
	DefaultSaveSlot    string            `json:"default_save_slot"`
	PlayButtonMode     string            `json:"play_button_mode"`
	BIOSCompatMode     string            `json:"bios_compat_mode"`
	BIOSSyncMode       string            `json:"bios_sync_mode"`
	ShowHeaderClock    bool              `json:"show_header_clock"`
	ShowHeaderBattery  bool              `json:"show_header_battery"`
	HomeLayout         string            `json:"home_layout"`
	ButtonLayout       string            `json:"button_layout"`
	LogMaxSizeKB       int               `json:"log_max_size_kb"`
	LogLevel           string            `json:"log_level"`
	AutoCheckUpdates   bool              `json:"auto_check_updates"`
	SkippedUpdateVer   string            `json:"skipped_update_version,omitempty"`
	UpdateRepo         string            `json:"update_repo,omitempty"`
	CoreOverrides      map[string]string `json:"core_overrides,omitempty"`
}

type ConfigPatchDTO struct {
	DeviceName          *string `json:"device_name,omitempty"`
	AutoSyncOnStartup   *bool   `json:"auto_sync_on_startup,omitempty"`
	AutoSyncOnReconnect *bool   `json:"auto_sync_on_reconnect,omitempty"`
	AutoSyncOnPlay      *bool   `json:"auto_sync_on_play,omitempty"`
	SyncMode            *string `json:"sync_mode,omitempty"`
	SyncPolicy          *string `json:"sync_policy,omitempty"`
	SaveMode            *string `json:"save_mode,omitempty"`
	ExtractArchives     *bool   `json:"extract_archives,omitempty"`
	BackupKeepCount     *int    `json:"backup_keep_count,omitempty"`
	DefaultSaveSlot     *string `json:"default_save_slot,omitempty"`
	PlayButtonMode      *string `json:"play_button_mode,omitempty"`
	BIOSCompatMode      *string `json:"bios_compat_mode,omitempty"`
	BIOSSyncMode        *string `json:"bios_sync_mode,omitempty"`
	ShowHeaderClock     *bool   `json:"show_header_clock,omitempty"`
	ShowHeaderBattery   *bool   `json:"show_header_battery,omitempty"`
	HomeLayout          *string `json:"home_layout,omitempty"`
	ButtonLayout        *string `json:"button_layout,omitempty"`
	LogMaxSizeKB        *int    `json:"log_max_size_kb,omitempty"`
	LogLevel            *string `json:"log_level,omitempty"`
	AutoCheckUpdates    *bool   `json:"auto_check_updates,omitempty"`
	SkippedUpdateVer    *string `json:"skipped_update_version,omitempty"`
}

type OnlineStatusDTO struct {
	Online        bool   `json:"online"`
	Changed       bool   `json:"changed"`
	ServerVersion string `json:"server_version"`
}

type DashboardStatusDTO struct {
	Online              bool   `json:"online"`
	ServerURL           string `json:"server_url"`
	ServerVersion       string `json:"server_version"`
	DeviceName          string `json:"device_name"`
	PlatformCount       int    `json:"platform_count"`
	DownloadedCount     int    `json:"downloaded_count"`
	PendingCount        int    `json:"pending_count"`
	PendingSessionCount int    `json:"pending_session_count"`
	ConflictCount       int    `json:"conflict_count"`
}

type SyncHistoryEntryDTO struct {
	ID      int64  `json:"id"`
	TS      string `json:"ts"`
	Kind    string `json:"kind"`
	Action  string `json:"action"`
	RomID   int    `json:"rom_id"`
	RomName string `json:"rom_name"`
	Detail  string `json:"detail"`
	OK      bool   `json:"ok"`
}

type PlatformDTO struct {
	ID              int    `json:"id"`
	Slug            string `json:"slug"`
	FSSlug          string `json:"fs_slug"`
	PlatformDir     string `json:"platform_dir"`
	Name            string `json:"name"`
	RomCount        int    `json:"rom_count"`
	DownloadedCount int    `json:"downloaded_count"`
	PendingCount    int    `json:"pending_count"`
}

type RomSummaryDTO struct {
	ID           int    `json:"id"`
	PlatformID   int    `json:"platform_id"`
	PlatformSlug string `json:"platform_slug"`
	PlatformDir  string `json:"platform_dir"`
	PlatformName string `json:"platform_name"`
	Name         string `json:"name"`
	FSName       string `json:"fs_name"`
	FSSizeBytes  int64  `json:"fs_size_bytes"`
	CoverURL     string `json:"cover_url"`
	LocalCover   string `json:"local_cover"`
	Downloaded   bool   `json:"downloaded"`
	LocalPath    string `json:"local_path,omitempty"`
	SaveBadge    string `json:"save_badge,omitempty"`
	StateBadge   string `json:"state_badge,omitempty"`
	LastPlayedMs int64  `json:"last_played_ms,omitempty"`
}

type RomFileDTO struct {
	ID            int    `json:"id"`
	FileName      string `json:"file_name"`
	FilePath      string `json:"file_path"`
	FileSizeBytes int64  `json:"file_size_bytes"`
	IsLocal       bool   `json:"is_local"`
	LocalPath     string `json:"local_path,omitempty"`
}

type LocalRomFileDTO struct {
	Path      string `json:"path"`
	FileName  string `json:"file_name"`
	SizeBytes int64  `json:"size_bytes"`
	IsActive  bool   `json:"is_active"`
}

type RomDetailDTO struct {
	ID              int    `json:"id"`
	PlatformID      int    `json:"platform_id"`
	PlatformSlug    string `json:"platform_slug"`
	PlatformDir     string `json:"platform_dir"`
	PlatformName    string `json:"platform_name"`
	Name            string `json:"name"`
	Summary         string `json:"summary"`
	FSName          string `json:"fs_name"`
	FSSizeBytes     int64  `json:"fs_size_bytes"`
	CoverURL        string `json:"cover_url"`
	LocalCover      string `json:"local_cover"`
	Downloaded      bool   `json:"downloaded"`
	LocalPath       string `json:"local_path,omitempty"`
	RomStem         string `json:"rom_stem,omitempty"`
	ActiveCore      string `json:"active_core"`
	CoreOverride    string `json:"core_override"`
	ActiveSaveSlot  string `json:"active_save_slot"`
	SaveBadge       string `json:"save_badge"`
	SaveReason      string `json:"save_reason"`
	StateBadge      string `json:"state_badge"`
	StateReason     string `json:"state_reason"`
	LatestSaveLine  string `json:"latest_save_line"`
	LatestStateLine string `json:"latest_state_line"`
	CheckedOnline   bool              `json:"checked_online"`
	LocalStateCount int               `json:"local_state_count"`
	ServerStateCnt  int               `json:"server_state_count"`
	MultiFile       bool              `json:"multi_file"`
	Files           []RomFileDTO      `json:"files,omitempty"`
	LocalFiles      []LocalRomFileDTO `json:"local_files,omitempty"`
}

type RecentGameDTO struct {
	RomID          int    `json:"rom_id"`
	PlatformID     int    `json:"platform_id"`
	PlatformSlug   string `json:"platform_slug"`
	PlatformDir    string `json:"platform_dir"`
	PlatformName   string `json:"platform_name"`
	RomName        string `json:"rom_name"`
	CoverURL       string `json:"cover_url"`
	LocalCover     string `json:"local_cover"`
	Downloaded     bool   `json:"downloaded"`
	LastPlayedMs   int64  `json:"last_played_ms"`
	SourceDevice   string `json:"source_device"`
	IsLocalDevice  bool   `json:"is_local_device"`
	SaveSlot       string `json:"save_slot"`
	LatestKind     string `json:"latest_kind"`
	Badge          string `json:"badge"`
	BadgeReason    string `json:"badge_reason"`
}

type SyncResultDTO struct {
	Uploaded   int                 `json:"uploaded"`
	Downloaded int                 `json:"downloaded"`
	Conflicts  []SyncConflictDTO   `json:"conflicts"`
	Errors     []string            `json:"errors"`
}

type SyncConflictDTO struct {
	Kind           string `json:"kind"`
	RomID          int    `json:"rom_id"`
	RomName        string `json:"rom_name"`
	PlatformDir    string `json:"platform_dir"`
	SlotKey        string `json:"slot_key"`
	FileName       string `json:"file_name"`
	LocalPath      string `json:"local_path"`
	LocalMD5       string `json:"local_md5"`
	LocalSize      int64  `json:"local_size"`
	LocalModTimeMs int64  `json:"local_mod_time_ms"`
	LocalCore      string `json:"local_core"`
	LocalThumb     string `json:"local_thumb"`
	ServerID       int    `json:"server_id"`
	ServerMD5      string `json:"server_md5"`
	ServerSize     int64  `json:"server_size"`
	ServerModTimeMs int64 `json:"server_mod_time_ms"`
	ServerCore     string `json:"server_core"`
	ServerDevice   string `json:"server_device"`
	ServerThumbURL string `json:"server_thumb_url"`
	Reason         string `json:"reason"`
	RawJSON        string `json:"raw_json"`
}

type SaveEntryDTO struct {
	SlotName        string `json:"slot_name"`
	DisplayName     string `json:"display_name"`
	Location        string `json:"location"`
	Badge           string `json:"badge"`
	Reason          string `json:"reason"`
	IsActive        bool   `json:"is_active"`
	HasLocal        bool   `json:"has_local"`
	HasServer       bool   `json:"has_server"`
	IsHistorical    bool   `json:"is_historical"`
	LocalPath       string `json:"local_path,omitempty"`
	LocalSize       int64  `json:"local_size,omitempty"`
	LocalTimeMs     int64  `json:"local_time_ms,omitempty"`
	LocalCore       string `json:"local_core,omitempty"`
	LocalThumb      string `json:"local_thumb,omitempty"`
	ServerID        int    `json:"server_id,omitempty"`
	ServerSize      int64  `json:"server_size,omitempty"`
	ServerTimeMs    int64  `json:"server_time_ms,omitempty"`
	ServerCore      string `json:"server_core,omitempty"`
	ServerDevice    string `json:"server_device,omitempty"`
	ServerThumbURL  string `json:"server_thumb_url,omitempty"`
	EffectiveTimeMs int64  `json:"effective_time_ms"`
	CompatStatus    string `json:"compat_status,omitempty"`
	RawJSON         string `json:"raw_json"`
}

type StateEntryDTO struct {
	SlotKey         string `json:"slot_key"`
	DisplayName     string `json:"display_name"`
	Location        string `json:"location"`
	Badge           string `json:"badge"`
	Reason          string `json:"reason"`
	HasLocal        bool   `json:"has_local"`
	HasServer       bool   `json:"has_server"`
	IsHistorical    bool   `json:"is_historical"`
	LocalPath       string `json:"local_path,omitempty"`
	LocalSize       int64  `json:"local_size,omitempty"`
	LocalTimeMs     int64  `json:"local_time_ms,omitempty"`
	LocalCore       string `json:"local_core,omitempty"`
	LocalThumb      string `json:"local_thumb,omitempty"`
	ServerID        int    `json:"server_id,omitempty"`
	ServerSize      int64  `json:"server_size,omitempty"`
	ServerTimeMs    int64  `json:"server_time_ms,omitempty"`
	ServerCore      string `json:"server_core,omitempty"`
	ServerDevice    string `json:"server_device,omitempty"`
	ServerThumbURL  string `json:"server_thumb_url,omitempty"`
	EffectiveTimeMs int64  `json:"effective_time_ms"`
	CompatStatus    string `json:"compat_status,omitempty"`
	RawJSON         string `json:"raw_json"`
}

type FinishSessionDTO struct {
	Offline         bool     `json:"offline"`
	EffectiveCore   string   `json:"effective_core"`
	Uploaded        int      `json:"uploaded"`
	Downloaded      int      `json:"downloaded"`
	Queued          int      `json:"queued"`
	ConflictCount   int      `json:"conflict_count"`
	Errors          []string `json:"errors"`
	StateLoadFailed bool     `json:"state_load_failed"`
	CoreMissing     bool     `json:"core_missing"`
	DiagMessage     string   `json:"diag_message,omitempty"`
	SuggestedCores  []string `json:"suggested_cores,omitempty"`
}

type RequiredCoreDTO struct {
	CoreName           string   `json:"core_name"`
	DisplayName        string   `json:"display_name"`
	SoFileName         string   `json:"so_file_name"`
	Platforms          []string `json:"platforms"`
	LocalVersion       string   `json:"local_version,omitempty"`
	Downloaded         bool     `json:"downloaded"`
	InRetroArch        bool     `json:"in_retroarch"`
	Status             string   `json:"status,omitempty"`
	LocalPath          string   `json:"local_path,omitempty"`
	Detected           bool     `json:"detected"`
	DetectedPaths      []string `json:"detected_paths,omitempty"`
	ActivePath         string   `json:"active_path,omitempty"`
	HasOSBundled       bool     `json:"has_os_bundled"`
	HasBackup          bool     `json:"has_backup"`
	BackupOriginalPath string   `json:"backup_original_path,omitempty"`
	BackupCreatedAt    string   `json:"backup_created_at,omitempty"`
}

type CoreDownloadSummaryDTO struct {
	Downloaded int      `json:"downloaded"`
	Skipped    int      `json:"skipped"`
	Errors     []string `json:"errors"`
}

type BIOSSyncAllDTO struct {
	Downloaded int      `json:"downloaded"`
	Uploaded   int      `json:"uploaded"`
	Skipped    int      `json:"skipped"`
	Errors     []string `json:"errors"`
}

type MissingStateErrorDTO struct {
	Kind    string `json:"kind"`
	RomID   int    `json:"rom_id"`
	StateID int    `json:"state_id"`
	Label   string `json:"label"`
	Message string `json:"message"`
}

func fromSyncResult(res syncer.SyncResult) SyncResultDTO {
	out := SyncResultDTO{
		Uploaded:   res.Uploaded,
		Downloaded: res.Downloaded,
		Conflicts:  make([]SyncConflictDTO, 0, len(res.Conflicts)),
		Errors:     res.Errors,
	}
	if out.Errors == nil {
		out.Errors = []string{}
	}
	for _, c := range res.Conflicts {
		out.Conflicts = append(out.Conflicts, toConflictDTO(c))
	}
	return out
}
