package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

type Store struct {
	db *sql.DB
}

type Platform struct {
	ID         int    `json:"id"`
	Slug       string `json:"slug"`
	FSSlug     string `json:"fs_slug"`
	Name       string `json:"name"`
	RocknixDir string `json:"rocknix_dir"`
	RomCount   int    `json:"rom_count"`
	UpdatedAt    string `json:"updated_at"`
	LocalCount   int    `json:"local_count,omitempty"`
	PendingCount int    `json:"pending_count,omitempty"`
}

type RomFileInfo struct {
	ID            int    `json:"id"`
	FileName      string `json:"file_name"`
	FilePath      string `json:"file_path"`
	FileSizeBytes int64  `json:"file_size_bytes"`
	Category      string `json:"category,omitempty"`
}

type Rom struct {
	ID             int           `json:"id"`
	PlatformID     int           `json:"platform_id"`
	PlatformSlug   string        `json:"platform_slug"`
	Name           string        `json:"name"`
	FSName         string        `json:"fs_name"`
	FSNameNoExt    string        `json:"fs_name_no_ext"`
	FSSizeBytes    int64         `json:"fs_size_bytes"`
	CoverURL       string        `json:"cover_url"`
	LocalCoverPath string        `json:"local_cover_path"`
	MultiFile      bool          `json:"multi_file"`
	Files          []RomFileInfo `json:"files,omitempty"`
	Summary        string        `json:"summary"`
	UpdatedAt      string        `json:"updated_at"`

	// Joined from local_roms / pending_ops when queried for UI
	IsLocal      bool   `json:"is_local,omitempty"`
	LocalPath    string `json:"local_path,omitempty"`
	PlatformDir  string `json:"platform_dir,omitempty"`
	RomStem      string `json:"rom_stem,omitempty"`
	CoreOverride string `json:"core_override,omitempty"`
	SaveSlot     string `json:"save_slot,omitempty"`
	PendingCount int    `json:"pending_count,omitempty"`
}

type LocalRom struct {
	RomID        int
	PlatformDir  string
	LocalPath    string
	RomStem      string
	CoreOverride string
	SaveSlot     string
	DownloadedAt string
	LastPlayedAt string
}

type SaveLedgerEntry struct {
	RomID              int
	Slot               string
	FileName           string
	LocalPath          string
	LastSyncedLocalMD5 string
	LastSyncedServerID int
	LastSyncedSrvMD5   string
	LastSyncedAt       string
}

type StateLedgerEntry struct {
	RomID              int
	SlotKey            string
	FileName           string
	LocalPath          string
	Core               string
	Emulator           string
	LastSyncedLocalMD5 string
	LastSyncedServerID int
	LastSyncedSrvMD5   string
	ServerUpdatedAt    string
	LocalThumbPath     string
	LastSyncedAt       string
}

type PendingOp struct {
	ID          int64
	Kind        string // "save" | "state"
	RomID       int
	PlatformDir string
	SlotKey     string
	LocalPath   string
	ThumbPath   string
	Core        string
	FileMD5     string
	CreatedAt   string
	Attempts    int
	LastError   string
}

type SyncHistoryEntry struct {
	ID      int64
	TS      string
	Kind    string
	Action  string
	RomID   int
	RomName string
	Detail  string
	OK      bool
}

type RecentCacheEntry struct {
	RomID          int
	PlayedAt       string
	SourceDevice   string
	SourceDeviceID string
	HasServerSave  bool
	HasServerState bool
	SaveSlot       string
	UpdatedAt      string
}

type PendingPlaySession struct {
	ID         int64
	RomID      int
	SaveSlot   string
	StartTime  string
	EndTime    string
	DurationMS int64
	CreatedAt  string
}

type RomFilter struct {
	PlatformID     int
	DownloadedOnly bool
	PendingOnly    bool
	Search         string
	Limit          int
	Offset         int
}

// Open opens the SQLite store with exFAT-safe DELETE+FULL journaling (Linux handhelds).
func Open(dbPath string) (*Store, error) {
	return OpenWithOptions(dbPath, false)
}

// OpenWithOptions opens the SQLite store; enable useWAL only on internal ext4/f2fs
// storage (e.g. Android app-private dir), never on exFAT SD cards.
func OpenWithOptions(dbPath string, useWAL bool) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		return nil, fmt.Errorf("mkdir db dir: %w", err)
	}
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, fmt.Errorf("open sqlite %s: %w", dbPath, err)
	}
	// Single connection keeps SQLite safe and lock-free on exFAT SD cards.
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)

	var pragmas []string
	if useWAL {
		pragmas = []string{
			"PRAGMA journal_mode=WAL;",
			"PRAGMA synchronous=NORMAL;",
			"PRAGMA busy_timeout=5000;",
			"PRAGMA foreign_keys=ON;",
			"PRAGMA temp_store=MEMORY;",
			"PRAGMA cache_size=-8000;",
		}
	} else {
		// CRITICAL: Never use WAL mode on ROCKNIX/handheld exFAT TF2 SD cards.
		pragmas = []string{
			"PRAGMA journal_mode=DELETE;",
			"PRAGMA synchronous=FULL;",
			"PRAGMA busy_timeout=5000;",
			"PRAGMA foreign_keys=ON;",
			"PRAGMA temp_store=MEMORY;",
			"PRAGMA cache_size=-8000;",
		}
	}
	for _, p := range pragmas {
		if _, err := db.Exec(p); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("exec %s: %w", p, err)
		}
	}

	s := &Store{db: db}
	if err := s.migrate(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error {
	if s.db == nil {
		return nil
	}
	return s.db.Close()
}

func (s *Store) migrate() error {
	schema := `
CREATE TABLE IF NOT EXISTS platforms (
	id INTEGER PRIMARY KEY,
	slug TEXT NOT NULL,
	fs_slug TEXT NOT NULL,
	name TEXT NOT NULL,
	rocknix_dir TEXT NOT NULL,
	rom_count INTEGER NOT NULL DEFAULT 0,
	updated_at TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS roms (
	id INTEGER PRIMARY KEY,
	platform_id INTEGER NOT NULL,
	platform_slug TEXT NOT NULL,
	name TEXT NOT NULL,
	fs_name TEXT NOT NULL,
	fs_name_no_ext TEXT NOT NULL,
	fs_size_bytes INTEGER NOT NULL DEFAULT 0,
	cover_url TEXT NOT NULL DEFAULT '',
	local_cover_path TEXT NOT NULL DEFAULT '',
	multi_file INTEGER NOT NULL DEFAULT 0,
	files_json TEXT NOT NULL DEFAULT '[]',
	summary TEXT NOT NULL DEFAULT '',
	updated_at TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_roms_platform ON roms(platform_id);
CREATE INDEX IF NOT EXISTS idx_roms_name ON roms(name);

CREATE TABLE IF NOT EXISTS local_roms (
	rom_id INTEGER PRIMARY KEY,
	platform_dir TEXT NOT NULL,
	local_path TEXT NOT NULL,
	rom_stem TEXT NOT NULL,
	core_override TEXT NOT NULL DEFAULT '',
	save_slot TEXT NOT NULL DEFAULT '',
	downloaded_at TEXT NOT NULL,
	last_played_at TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS save_ledger (
	rom_id INTEGER NOT NULL,
	slot TEXT NOT NULL,
	file_name TEXT NOT NULL,
	local_path TEXT NOT NULL DEFAULT '',
	last_synced_local_md5 TEXT NOT NULL DEFAULT '',
	last_synced_server_id INTEGER NOT NULL DEFAULT 0,
	last_synced_server_md5 TEXT NOT NULL DEFAULT '',
	last_synced_at TEXT NOT NULL DEFAULT '',
	PRIMARY KEY (rom_id, slot, file_name)
);

CREATE TABLE IF NOT EXISTS state_ledger (
	rom_id INTEGER NOT NULL,
	slot_key TEXT NOT NULL,
	file_name TEXT NOT NULL,
	local_path TEXT NOT NULL DEFAULT '',
	core TEXT NOT NULL DEFAULT '',
	emulator TEXT NOT NULL DEFAULT 'retroarch',
	last_synced_local_md5 TEXT NOT NULL DEFAULT '',
	last_synced_server_id INTEGER NOT NULL DEFAULT 0,
	last_synced_server_md5 TEXT NOT NULL DEFAULT '',
	server_updated_at TEXT NOT NULL DEFAULT '',
	local_thumb_path TEXT NOT NULL DEFAULT '',
	last_synced_at TEXT NOT NULL DEFAULT '',
	PRIMARY KEY (rom_id, slot_key)
);

CREATE TABLE IF NOT EXISTS pending_ops (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	kind TEXT NOT NULL,
	rom_id INTEGER NOT NULL,
	platform_dir TEXT NOT NULL,
	slot_key TEXT NOT NULL,
	local_path TEXT NOT NULL,
	thumb_path TEXT NOT NULL DEFAULT '',
	core TEXT NOT NULL DEFAULT '',
	file_md5 TEXT NOT NULL,
	created_at TEXT NOT NULL,
	attempts INTEGER NOT NULL DEFAULT 0,
	last_error TEXT NOT NULL DEFAULT '',
	UNIQUE(kind, rom_id, slot_key)
);
CREATE INDEX IF NOT EXISTS idx_pending_ops_rom ON pending_ops(rom_id);

CREATE TABLE IF NOT EXISTS sync_history (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	ts TEXT NOT NULL,
	kind TEXT NOT NULL,
	action TEXT NOT NULL,
	rom_id INTEGER NOT NULL DEFAULT 0,
	rom_name TEXT NOT NULL DEFAULT '',
	detail TEXT NOT NULL DEFAULT '',
	ok INTEGER NOT NULL DEFAULT 1
);
CREATE INDEX IF NOT EXISTS idx_sync_history_rom_kind ON sync_history(rom_id, kind, id DESC);

CREATE TABLE IF NOT EXISTS recent_cache (
	rom_id INTEGER PRIMARY KEY,
	played_at TEXT NOT NULL,
	source_device TEXT NOT NULL DEFAULT '',
	source_device_id TEXT NOT NULL DEFAULT '',
	has_server_save INTEGER NOT NULL DEFAULT 0,
	has_server_state INTEGER NOT NULL DEFAULT 0,
	save_slot TEXT NOT NULL DEFAULT '',
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS pending_sessions (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	rom_id INTEGER NOT NULL,
	save_slot TEXT NOT NULL DEFAULT '',
	start_time TEXT NOT NULL,
	end_time TEXT NOT NULL,
	duration_ms INTEGER NOT NULL,
	created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS sync_meta (
	key TEXT PRIMARY KEY,
	value TEXT NOT NULL
);
`
	if _, err := s.db.Exec(schema); err != nil {
		return fmt.Errorf("migrate sqlite schema: %w", err)
	}
	return nil
}

func nowISO() string {
	return time.Now().UTC().Format(time.RFC3339)
}

func (s *Store) UpsertPlatforms(platforms []Platform) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	stmt, err := tx.Prepare(`
INSERT INTO platforms (id, slug, fs_slug, name, rocknix_dir, rom_count, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET
	slug=excluded.slug,
	fs_slug=excluded.fs_slug,
	name=excluded.name,
	rocknix_dir=excluded.rocknix_dir,
	rom_count=excluded.rom_count,
	updated_at=excluded.updated_at`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	for _, p := range platforms {
		updated := p.UpdatedAt
		if updated == "" {
			updated = nowISO()
		}
		if _, err := stmt.Exec(p.ID, p.Slug, p.FSSlug, p.Name, p.RocknixDir, p.RomCount, updated); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// PruneRemovedPlatforms deletes cached platforms removed from the RomM server,
// preserving any platform or ROM that still has local downloaded files.
func (s *Store) PruneRemovedPlatforms(activeIDs []int) error {
	if len(activeIDs) == 0 {
		return nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	ph := make([]string, len(activeIDs))
	args := make([]any, len(activeIDs))
	for i, id := range activeIDs {
		ph[i] = "?"
		args[i] = id
	}
	inClause := strings.Join(ph, ",")

	if _, err := tx.Exec(
		fmt.Sprintf(`DELETE FROM roms WHERE platform_id NOT IN (%s) AND id NOT IN (SELECT rom_id FROM local_roms)`, inClause),
		args...,
	); err != nil {
		return err
	}
	if _, err := tx.Exec(
		fmt.Sprintf(`DELETE FROM platforms WHERE id NOT IN (%s) AND NOT EXISTS (SELECT 1 FROM roms r JOIN local_roms lr ON lr.rom_id = r.id WHERE r.platform_id = platforms.id)`, inClause),
		args...,
	); err != nil {
		return err
	}
	return tx.Commit()
}

// PruneRemovedRomsForPlatform deletes cached ROM rows for platformID that are no longer
// returned by the RomM server, while preserving any ROM downloaded locally.
func (s *Store) PruneRemovedRomsForPlatform(platformID int, activeRomIDs []int) error {
	if len(activeRomIDs) == 0 {
		_, err := s.db.Exec(
			`DELETE FROM roms WHERE platform_id = ? AND id NOT IN (SELECT rom_id FROM local_roms)`,
			platformID,
		)
		return err
	}
	ph := make([]string, len(activeRomIDs))
	args := make([]any, 0, len(activeRomIDs)+1)
	args = append(args, platformID)
	for i, id := range activeRomIDs {
		ph[i] = "?"
		args = append(args, id)
	}
	query := fmt.Sprintf(
		`DELETE FROM roms WHERE platform_id = ? AND id NOT IN (%s) AND id NOT IN (SELECT rom_id FROM local_roms)`,
		strings.Join(ph, ","),
	)
	_, err := s.db.Exec(query, args...)
	return err
}

func (s *Store) ListPlatforms() ([]Platform, error) {
	rows, err := s.db.Query(`
SELECT p.id, p.slug, p.fs_slug, p.name, p.rocknix_dir, p.rom_count, p.updated_at,
       COUNT(lr.rom_id) AS local_count,
       (SELECT COUNT(*) FROM pending_ops po JOIN roms r2 ON r2.id = po.rom_id WHERE r2.platform_id = p.id) AS pending_count
FROM platforms p
LEFT JOIN roms r ON r.platform_id = p.id
LEFT JOIN local_roms lr ON lr.rom_id = r.id
GROUP BY p.id
ORDER BY LOWER(p.name) ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Platform
	for rows.Next() {
		var p Platform
		if err := rows.Scan(&p.ID, &p.Slug, &p.FSSlug, &p.Name, &p.RocknixDir, &p.RomCount, &p.UpdatedAt, &p.LocalCount, &p.PendingCount); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) GetPlatformByID(id int) (*Platform, error) {
	var p Platform
	err := s.db.QueryRow(`
SELECT p.id, p.slug, p.fs_slug, p.name, p.rocknix_dir, p.rom_count, p.updated_at,
       (SELECT COUNT(*) FROM roms r JOIN local_roms lr ON lr.rom_id = r.id WHERE r.platform_id = p.id),
       (SELECT COUNT(*) FROM pending_ops po JOIN roms r2 ON r2.id = po.rom_id WHERE r2.platform_id = p.id)
FROM platforms p WHERE p.id = ?`, id).Scan(
		&p.ID, &p.Slug, &p.FSSlug, &p.Name, &p.RocknixDir, &p.RomCount, &p.UpdatedAt, &p.LocalCount, &p.PendingCount,
	)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &p, nil
}

func (s *Store) UpsertRoms(roms []Rom) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	stmt, err := tx.Prepare(`
INSERT INTO roms (
	id, platform_id, platform_slug, name, fs_name, fs_name_no_ext, fs_size_bytes,
	cover_url, local_cover_path, multi_file, files_json, summary, updated_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET
	platform_id=excluded.platform_id,
	platform_slug=excluded.platform_slug,
	name=excluded.name,
	fs_name=excluded.fs_name,
	fs_name_no_ext=excluded.fs_name_no_ext,
	fs_size_bytes=excluded.fs_size_bytes,
	cover_url=excluded.cover_url,
	local_cover_path=CASE WHEN excluded.local_cover_path != '' THEN excluded.local_cover_path ELSE roms.local_cover_path END,
	multi_file=excluded.multi_file,
	files_json=excluded.files_json,
	summary=excluded.summary,
	updated_at=excluded.updated_at`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	for _, r := range roms {
		filesJSON := "[]"
		if len(r.Files) > 0 {
			b, err := json.Marshal(r.Files)
			if err == nil {
				filesJSON = string(b)
			}
		}
		mf := 0
		if r.MultiFile {
			mf = 1
		}
		updated := r.UpdatedAt
		if updated == "" {
			updated = nowISO()
		}
		if _, err := stmt.Exec(
			r.ID, r.PlatformID, r.PlatformSlug, r.Name, r.FSName, r.FSNameNoExt, r.FSSizeBytes,
			r.CoverURL, r.LocalCoverPath, mf, filesJSON, r.Summary, updated,
		); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) SetRomLocalCover(romID int, coverPath string) error {
	_, err := s.db.Exec(`UPDATE roms SET local_cover_path = ? WHERE id = ?`, coverPath, romID)
	return err
}

func (s *Store) GetRom(id int) (*Rom, error) {
	rows, err := s.queryRoms(`WHERE r.id = ?`, []any{id}, 1, 0)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return &rows[0], nil
}

func (s *Store) ListRoms(filter RomFilter) ([]Rom, error) {
	var clauses []string
	var args []any

	if filter.PlatformID > 0 {
		clauses = append(clauses, "r.platform_id = ?")
		args = append(args, filter.PlatformID)
	}
	if filter.DownloadedOnly {
		clauses = append(clauses, "lr.rom_id IS NOT NULL")
	}
	if filter.PendingOnly {
		clauses = append(clauses, "EXISTS (SELECT 1 FROM pending_ops po WHERE po.rom_id = r.id)")
	}
	if q := strings.TrimSpace(filter.Search); q != "" {
		like := "%" + strings.ToLower(q) + "%"
		clauses = append(clauses, "(LOWER(r.name) LIKE ? OR LOWER(r.fs_name) LIKE ? OR LOWER(COALESCE(p.name, '')) LIKE ? OR LOWER(COALESCE(p.slug, '')) LIKE ?)")
		args = append(args, like, like, like, like)
	}

	where := ""
	if len(clauses) > 0 {
		where = "WHERE " + strings.Join(clauses, " AND ")
	}
	return s.queryRoms(where, args, filter.Limit, filter.Offset)
}

func (s *Store) queryRoms(where string, args []any, limit, offset int) ([]Rom, error) {
	q := `
SELECT r.id, r.platform_id, r.platform_slug, r.name, r.fs_name, r.fs_name_no_ext,
       r.fs_size_bytes, r.cover_url, r.local_cover_path, r.multi_file, r.files_json,
       r.summary, r.updated_at,
       lr.rom_id IS NOT NULL,
       COALESCE(lr.local_path, ''),
       COALESCE(lr.platform_dir, ''),
       COALESCE(lr.rom_stem, ''),
       COALESCE(lr.core_override, ''),
       COALESCE(lr.save_slot, ''),
       (SELECT COUNT(*) FROM pending_ops po WHERE po.rom_id = r.id)
FROM roms r
LEFT JOIN platforms p ON p.id = r.platform_id
LEFT JOIN local_roms lr ON lr.rom_id = r.id
` + where + `
ORDER BY LOWER(r.name) ASC`
	if limit > 0 {
		q += " LIMIT ? OFFSET ?"
		args = append(args, limit, offset)
	}
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Rom
	for rows.Next() {
		var r Rom
		var mf int
		var filesJSON string
		var isLocal int
		if err := rows.Scan(
			&r.ID, &r.PlatformID, &r.PlatformSlug, &r.Name, &r.FSName, &r.FSNameNoExt,
			&r.FSSizeBytes, &r.CoverURL, &r.LocalCoverPath, &mf, &filesJSON,
			&r.Summary, &r.UpdatedAt,
			&isLocal, &r.LocalPath, &r.PlatformDir, &r.RomStem, &r.CoreOverride, &r.SaveSlot,
			&r.PendingCount,
		); err != nil {
			return nil, err
		}
		r.MultiFile = mf != 0
		r.IsLocal = isLocal != 0
		if filesJSON != "" && filesJSON != "[]" {
			_ = json.Unmarshal([]byte(filesJSON), &r.Files)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) UpsertLocalRom(lr LocalRom) error {
	if lr.DownloadedAt == "" {
		lr.DownloadedAt = nowISO()
	}
	_, err := s.db.Exec(`
INSERT INTO local_roms (rom_id, platform_dir, local_path, rom_stem, core_override, save_slot, downloaded_at, last_played_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(rom_id) DO UPDATE SET
	platform_dir=excluded.platform_dir,
	local_path=excluded.local_path,
	rom_stem=excluded.rom_stem,
	core_override=CASE WHEN excluded.core_override != '' THEN excluded.core_override ELSE local_roms.core_override END,
	save_slot=CASE WHEN excluded.save_slot != '' THEN excluded.save_slot ELSE local_roms.save_slot END,
	downloaded_at=excluded.downloaded_at,
	last_played_at=CASE WHEN excluded.last_played_at != '' THEN excluded.last_played_at ELSE local_roms.last_played_at END`,
		lr.RomID, lr.PlatformDir, lr.LocalPath, lr.RomStem, lr.CoreOverride, lr.SaveSlot, lr.DownloadedAt, lr.LastPlayedAt,
	)
	return err
}

func (s *Store) GetLocalRom(romID int) (*LocalRom, error) {
	var lr LocalRom
	err := s.db.QueryRow(`
SELECT rom_id, platform_dir, local_path, rom_stem, core_override, save_slot, downloaded_at, last_played_at
FROM local_roms WHERE rom_id = ?`, romID).Scan(
		&lr.RomID, &lr.PlatformDir, &lr.LocalPath, &lr.RomStem, &lr.CoreOverride, &lr.SaveSlot, &lr.DownloadedAt, &lr.LastPlayedAt,
	)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &lr, nil
}

func (s *Store) ListLocalRoms() ([]LocalRom, error) {
	rows, err := s.db.Query(`
SELECT rom_id, platform_dir, local_path, rom_stem, core_override, save_slot, downloaded_at, last_played_at
FROM local_roms ORDER BY downloaded_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []LocalRom
	for rows.Next() {
		var lr LocalRom
		if err := rows.Scan(
			&lr.RomID, &lr.PlatformDir, &lr.LocalPath, &lr.RomStem, &lr.CoreOverride, &lr.SaveSlot, &lr.DownloadedAt, &lr.LastPlayedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, lr)
	}
	return out, rows.Err()
}

func (s *Store) CountLocalRoms() (int, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM local_roms`).Scan(&n)
	return n, err
}

func (s *Store) DeleteLocalRom(romID int) error {
	_, err := s.db.Exec(`DELETE FROM local_roms WHERE rom_id = ?`, romID)
	return err
}

func (s *Store) SetRomCoreOverride(romID int, core string) error {
	_, err := s.db.Exec(`UPDATE local_roms SET core_override = ? WHERE rom_id = ?`, core, romID)
	return err
}

func (s *Store) SetRomSaveSlot(romID int, slot string) error {
	_, err := s.db.Exec(`UPDATE local_roms SET save_slot = ? WHERE rom_id = ?`, slot, romID)
	return err
}

func (s *Store) TouchRomPlayed(romID int) error {
	_, err := s.db.Exec(`UPDATE local_roms SET last_played_at = ? WHERE rom_id = ?`, nowISO(), romID)
	return err
}

func (s *Store) UpsertSaveLedger(e SaveLedgerEntry) error {
	if e.LastSyncedAt == "" {
		e.LastSyncedAt = nowISO()
	}
	_, err := s.db.Exec(`
INSERT INTO save_ledger (
	rom_id, slot, file_name, local_path, last_synced_local_md5,
	last_synced_server_id, last_synced_server_md5, last_synced_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(rom_id, slot, file_name) DO UPDATE SET
	local_path=excluded.local_path,
	last_synced_local_md5=excluded.last_synced_local_md5,
	last_synced_server_id=excluded.last_synced_server_id,
	last_synced_server_md5=excluded.last_synced_server_md5,
	last_synced_at=excluded.last_synced_at`,
		e.RomID, e.Slot, e.FileName, e.LocalPath, e.LastSyncedLocalMD5,
		e.LastSyncedServerID, e.LastSyncedSrvMD5, e.LastSyncedAt,
	)
	return err
}

func (s *Store) GetSaveLedger(romID int, slot, fileName string) (*SaveLedgerEntry, error) {
	var e SaveLedgerEntry
	err := s.db.QueryRow(`
SELECT rom_id, slot, file_name, local_path, last_synced_local_md5,
       last_synced_server_id, last_synced_server_md5, last_synced_at
FROM save_ledger WHERE rom_id = ? AND slot = ? AND file_name = ?`,
		romID, slot, fileName,
	).Scan(&e.RomID, &e.Slot, &e.FileName, &e.LocalPath, &e.LastSyncedLocalMD5,
		&e.LastSyncedServerID, &e.LastSyncedSrvMD5, &e.LastSyncedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &e, nil
}

func (s *Store) ListSaveLedgerForRom(romID int) ([]SaveLedgerEntry, error) {
	rows, err := s.db.Query(`
SELECT rom_id, slot, file_name, local_path, last_synced_local_md5,
       last_synced_server_id, last_synced_server_md5, last_synced_at
FROM save_ledger WHERE rom_id = ?`, romID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SaveLedgerEntry
	for rows.Next() {
		var e SaveLedgerEntry
		if err := rows.Scan(&e.RomID, &e.Slot, &e.FileName, &e.LocalPath, &e.LastSyncedLocalMD5,
			&e.LastSyncedServerID, &e.LastSyncedSrvMD5, &e.LastSyncedAt); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (s *Store) DeleteSaveLedger(romID int, slot string) error {
	_, err := s.db.Exec(`DELETE FROM save_ledger WHERE rom_id = ? AND slot = ?`, romID, slot)
	return err
}

func (s *Store) UpsertStateLedger(e StateLedgerEntry) error {
	if e.LastSyncedAt == "" {
		e.LastSyncedAt = nowISO()
	}
	if e.Emulator == "" {
		e.Emulator = "retroarch"
	}
	_, err := s.db.Exec(`
INSERT INTO state_ledger (
	rom_id, slot_key, file_name, local_path, core, emulator,
	last_synced_local_md5, last_synced_server_id, last_synced_server_md5,
	server_updated_at, local_thumb_path, last_synced_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(rom_id, slot_key) DO UPDATE SET
	file_name=excluded.file_name,
	local_path=excluded.local_path,
	core=excluded.core,
	emulator=excluded.emulator,
	last_synced_local_md5=excluded.last_synced_local_md5,
	last_synced_server_id=excluded.last_synced_server_id,
	last_synced_server_md5=excluded.last_synced_server_md5,
	server_updated_at=excluded.server_updated_at,
	local_thumb_path=excluded.local_thumb_path,
	last_synced_at=excluded.last_synced_at`,
		e.RomID, e.SlotKey, e.FileName, e.LocalPath, e.Core, e.Emulator,
		e.LastSyncedLocalMD5, e.LastSyncedServerID, e.LastSyncedSrvMD5,
		e.ServerUpdatedAt, e.LocalThumbPath, e.LastSyncedAt,
	)
	return err
}

func (s *Store) GetStateLedger(romID int, slotKey string) (*StateLedgerEntry, error) {
	var e StateLedgerEntry
	err := s.db.QueryRow(`
SELECT rom_id, slot_key, file_name, local_path, core, emulator,
       last_synced_local_md5, last_synced_server_id, last_synced_server_md5,
       server_updated_at, local_thumb_path, last_synced_at
FROM state_ledger WHERE rom_id = ? AND slot_key = ?`, romID, slotKey,
	).Scan(
		&e.RomID, &e.SlotKey, &e.FileName, &e.LocalPath, &e.Core, &e.Emulator,
		&e.LastSyncedLocalMD5, &e.LastSyncedServerID, &e.LastSyncedSrvMD5,
		&e.ServerUpdatedAt, &e.LocalThumbPath, &e.LastSyncedAt,
	)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &e, nil
}

func (s *Store) ListStateLedgerForRom(romID int) ([]StateLedgerEntry, error) {
	rows, err := s.db.Query(`
SELECT rom_id, slot_key, file_name, local_path, core, emulator,
       last_synced_local_md5, last_synced_server_id, last_synced_server_md5,
       server_updated_at, local_thumb_path, last_synced_at
FROM state_ledger WHERE rom_id = ? ORDER BY slot_key ASC`, romID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []StateLedgerEntry
	for rows.Next() {
		var e StateLedgerEntry
		if err := rows.Scan(
			&e.RomID, &e.SlotKey, &e.FileName, &e.LocalPath, &e.Core, &e.Emulator,
			&e.LastSyncedLocalMD5, &e.LastSyncedServerID, &e.LastSyncedSrvMD5,
			&e.ServerUpdatedAt, &e.LocalThumbPath, &e.LastSyncedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (s *Store) DeleteStateLedger(romID int, slotKey string) error {
	_, err := s.db.Exec(`DELETE FROM state_ledger WHERE rom_id = ? AND slot_key = ?`, romID, slotKey)
	return err
}

func (s *Store) UpsertPendingOp(op PendingOp) error {
	if op.CreatedAt == "" {
		op.CreatedAt = nowISO()
	}
	_, err := s.db.Exec(`
INSERT INTO pending_ops (kind, rom_id, platform_dir, slot_key, local_path, thumb_path, core, file_md5, created_at, attempts, last_error)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(kind, rom_id, slot_key) DO UPDATE SET
	platform_dir=excluded.platform_dir,
	local_path=excluded.local_path,
	thumb_path=excluded.thumb_path,
	core=excluded.core,
	file_md5=excluded.file_md5,
	created_at=excluded.created_at,
	attempts=0,
	last_error=''`,
		op.Kind, op.RomID, op.PlatformDir, op.SlotKey, op.LocalPath, op.ThumbPath, op.Core, op.FileMD5, op.CreatedAt, op.Attempts, op.LastError,
	)
	return err
}

func (s *Store) ListPendingOps() ([]PendingOp, error) {
	rows, err := s.db.Query(`
SELECT id, kind, rom_id, platform_dir, slot_key, local_path, thumb_path, core, file_md5, created_at, attempts, last_error
FROM pending_ops ORDER BY created_at ASC, id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PendingOp
	for rows.Next() {
		var op PendingOp
		if err := rows.Scan(&op.ID, &op.Kind, &op.RomID, &op.PlatformDir, &op.SlotKey, &op.LocalPath, &op.ThumbPath, &op.Core, &op.FileMD5, &op.CreatedAt, &op.Attempts, &op.LastError); err != nil {
			return nil, err
		}
		out = append(out, op)
	}
	return out, rows.Err()
}

func (s *Store) CountPendingOps() (int, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM pending_ops`).Scan(&n)
	return n, err
}

func (s *Store) CountPendingPlaySessions() (int, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM pending_sessions`).Scan(&n)
	return n, err
}

func (s *Store) DeletePendingOp(id int64) error {
	_, err := s.db.Exec(`DELETE FROM pending_ops WHERE id = ?`, id)
	return err
}

func (s *Store) DeletePendingOpByKey(kind string, romID int, slotKey string) error {
	_, err := s.db.Exec(`DELETE FROM pending_ops WHERE kind = ? AND rom_id = ? AND slot_key = ?`, kind, romID, slotKey)
	return err
}

func (s *Store) RecordPendingError(id int64, errMsg string) error {
	_, err := s.db.Exec(`UPDATE pending_ops SET attempts = attempts + 1, last_error = ? WHERE id = ?`, errMsg, id)
	return err
}

func (s *Store) AddHistory(e SyncHistoryEntry) error {
	if e.TS == "" {
		e.TS = nowISO()
	}
	ok := 0
	if e.OK {
		ok = 1
	}
	_, err := s.db.Exec(`
INSERT INTO sync_history (ts, kind, action, rom_id, rom_name, detail, ok)
VALUES (?, ?, ?, ?, ?, ?, ?)`, e.TS, e.Kind, e.Action, e.RomID, e.RomName, e.Detail, ok)
	if err != nil {
		return err
	}
	// Keep last 500 entries so DB stays tiny.
	_, _ = s.db.Exec(`DELETE FROM sync_history WHERE id NOT IN (SELECT id FROM sync_history ORDER BY id DESC LIMIT 500)`)
	return nil
}

func (s *Store) ListHistory(limit int) ([]SyncHistoryEntry, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := s.db.Query(`
SELECT id, ts, kind, action, rom_id, rom_name, detail, ok
FROM sync_history ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SyncHistoryEntry
	for rows.Next() {
		var e SyncHistoryEntry
		var ok int
		if err := rows.Scan(&e.ID, &e.TS, &e.Kind, &e.Action, &e.RomID, &e.RomName, &e.Detail, &ok); err != nil {
			return nil, err
		}
		e.OK = ok != 0
		out = append(out, e)
	}
	return out, rows.Err()
}

func (s *Store) LatestHistoryForRom(romID int, kind string) (*SyncHistoryEntry, error) {
	var e SyncHistoryEntry
	var ok int
	err := s.db.QueryRow(`
SELECT id, ts, kind, action, rom_id, rom_name, detail, ok
FROM sync_history WHERE rom_id = ? AND kind = ? ORDER BY id DESC LIMIT 1`, romID, kind,
	).Scan(&e.ID, &e.TS, &e.Kind, &e.Action, &e.RomID, &e.RomName, &e.Detail, &ok)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	e.OK = ok != 0
	return &e, nil
}

func (s *Store) DeleteAllSaveLedgersForRom(romID int) error {
	_, err := s.db.Exec(`DELETE FROM save_ledger WHERE rom_id = ?`, romID)
	return err
}

func (s *Store) DeleteAllStateLedgersForRom(romID int) error {
	_, err := s.db.Exec(`DELETE FROM state_ledger WHERE rom_id = ?`, romID)
	return err
}

func (s *Store) DeleteAllPendingOpsForRom(romID int) error {
	_, err := s.db.Exec(`DELETE FROM pending_ops WHERE rom_id = ?`, romID)
	return err
}

func (s *Store) ListLocalRomsByLastPlayed(limit int) ([]LocalRom, error) {
	if limit <= 0 {
		limit = 30
	}
	rows, err := s.db.Query(`
SELECT rom_id, platform_dir, local_path, rom_stem, core_override, save_slot, downloaded_at, last_played_at
FROM local_roms
WHERE last_played_at != ''
ORDER BY last_played_at DESC, downloaded_at DESC
LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []LocalRom
	for rows.Next() {
		var lr LocalRom
		if err := rows.Scan(&lr.RomID, &lr.PlatformDir, &lr.LocalPath, &lr.RomStem, &lr.CoreOverride, &lr.SaveSlot, &lr.DownloadedAt, &lr.LastPlayedAt); err != nil {
			return nil, err
		}
		out = append(out, lr)
	}
	return out, rows.Err()
}

func (s *Store) ReplaceRecentCache(entries []RecentCacheEntry) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM recent_cache`); err != nil {
		_ = tx.Rollback()
		return err
	}
	stmt, err := tx.Prepare(`
INSERT INTO recent_cache (rom_id, played_at, source_device, source_device_id, has_server_save, has_server_state, save_slot, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		_ = tx.Rollback()
		return err
	}
	defer stmt.Close()
	now := nowISO()
	for _, e := range entries {
		hs, hst := 0, 0
		if e.HasServerSave {
			hs = 1
		}
		if e.HasServerState {
			hst = 1
		}
		ua := e.UpdatedAt
		if ua == "" {
			ua = now
		}
		if _, err := stmt.Exec(e.RomID, e.PlayedAt, e.SourceDevice, e.SourceDeviceID, hs, hst, e.SaveSlot, ua); err != nil {
			_ = tx.Rollback()
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) ListRecentCache(limit int) ([]RecentCacheEntry, error) {
	if limit <= 0 {
		limit = 30
	}
	rows, err := s.db.Query(`
SELECT rom_id, played_at, source_device, source_device_id, has_server_save, has_server_state, save_slot, updated_at
FROM recent_cache ORDER BY played_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []RecentCacheEntry
	for rows.Next() {
		var e RecentCacheEntry
		var hs, hst int
		if err := rows.Scan(&e.RomID, &e.PlayedAt, &e.SourceDevice, &e.SourceDeviceID, &hs, &hst, &e.SaveSlot, &e.UpdatedAt); err != nil {
			return nil, err
		}
		e.HasServerSave = hs != 0
		e.HasServerState = hst != 0
		out = append(out, e)
	}
	return out, rows.Err()
}

func (s *Store) EnqueuePlaySession(ps PendingPlaySession) error {
	if ps.CreatedAt == "" {
		ps.CreatedAt = nowISO()
	}
	_, err := s.db.Exec(`
INSERT INTO pending_sessions (rom_id, save_slot, start_time, end_time, duration_ms, created_at)
VALUES (?, ?, ?, ?, ?, ?)`, ps.RomID, ps.SaveSlot, ps.StartTime, ps.EndTime, ps.DurationMS, ps.CreatedAt)
	return err
}

func (s *Store) ListPendingPlaySessions() ([]PendingPlaySession, error) {
	rows, err := s.db.Query(`
SELECT id, rom_id, save_slot, start_time, end_time, duration_ms, created_at
FROM pending_sessions ORDER BY id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PendingPlaySession
	for rows.Next() {
		var ps PendingPlaySession
		if err := rows.Scan(&ps.ID, &ps.RomID, &ps.SaveSlot, &ps.StartTime, &ps.EndTime, &ps.DurationMS, &ps.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, ps)
	}
	return out, rows.Err()
}

func (s *Store) DeletePendingPlaySession(id int64) error {
	_, err := s.db.Exec(`DELETE FROM pending_sessions WHERE id = ?`, id)
	return err
}

func (s *Store) GetSyncMeta(key string) (string, error) {
	var val string
	err := s.db.QueryRow(`SELECT value FROM sync_meta WHERE key = ?`, key).Scan(&val)
	if err == sql.ErrNoRows {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return val, nil
}

func (s *Store) SetSyncMeta(key, value string) error {
	_, err := s.db.Exec(`
INSERT INTO sync_meta (key, value) VALUES (?, ?)
ON CONFLICT(key) DO UPDATE SET value=excluded.value`, key, value)
	return err
}

func (s *Store) CountRomsByPlatform() (map[int]int, error) {
	rows, err := s.db.Query(`SELECT platform_id, COUNT(*) FROM roms GROUP BY platform_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int]int{}
	for rows.Next() {
		var pid, cnt int
		if err := rows.Scan(&pid, &cnt); err != nil {
			return nil, err
		}
		out[pid] = cnt
	}
	return out, rows.Err()
}
