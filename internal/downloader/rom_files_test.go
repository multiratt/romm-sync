package downloader

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"romm-sync/internal/rocknix"
	"romm-sync/internal/romm"
	"romm-sync/internal/store"
)

func newTestDownloaderEnv(t *testing.T, handler http.Handler) (*Downloader, *store.Store, string) {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)

	tmp := t.TempDir()
	st, err := store.Open(filepath.Join(tmp, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	client := romm.NewClient(srv.URL, false)
	paths := rocknix.Paths{
		RomsDir:       filepath.Join(tmp, "roms"),
		SaveStatesDir: filepath.Join(tmp, "savestates"),
		BIOSDir:       filepath.Join(tmp, "bios"),
	}
	dl := New(client, st, Options{
		ExtractArchives: false,
		Paths:           paths,
		SkipGamelist:    true,
	})
	return dl, st, paths.RomsDir
}

func TestDownloadRomUsesFileNameWhenFSNameMatchesDir(t *testing.T) {
	// Reproduces RG353V Resident Evil 3 bug: fs_name is folder name without extension,
	// existing directory has same name with saves, real file is resident-evil-3-nemesis.pbp.
	var gotPath string
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/roms/414", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(romm.Rom{
			ID:               414,
			PlatformID:       1,
			PlatformSlug:     "psx",
			Name:             "Resident Evil 3: Nemesis",
			FSName:           "Resident Evil 3 - Nemesis (USA)",
			FSNameNoExt:      "Resident Evil 3 - Nemesis (USA)",
			FSSizeBytes:      11,
			HasMultipleFiles: false,
			Files: []romm.RomFile{
				{ID: 422, RomID: 414, FileName: "resident-evil-3-nemesis.pbp", FileSizeBytes: 11},
			},
		})
	})
	mux.HandleFunc("GET /api/roms/414/content/resident-evil-3-nemesis.pbp", func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		_, _ = w.Write([]byte("PBP_CONTENT"))
	})

	dl, _, romsRoot := newTestDownloaderEnv(t, mux)
	// Existing directory with same name as fs_name holding user save.
	existingDir := filepath.Join(romsRoot, "psx", "Resident Evil 3 - Nemesis (USA)")
	if err := os.MkdirAll(existingDir, 0o755); err != nil {
		t.Fatal(err)
	}
	savePath := filepath.Join(existingDir, "Resident Evil 3 - Nemesis (USA).srm")
	_ = os.WriteFile(savePath, []byte("KEEP_SAVE"), 0o644)

	res, err := dl.DownloadRom(context.Background(), store.Rom{
		ID:           414,
		PlatformID:   1,
		PlatformSlug: "psx",
		Name:         "Resident Evil 3: Nemesis",
		FSName:       "Resident Evil 3 - Nemesis (USA)",
	}, "psx", nil)
	if err != nil {
		t.Fatalf("DownloadRom failed: %v", err)
	}
	if !strings.HasSuffix(res.LocalPath, "resident-evil-3-nemesis.pbp") {
		t.Fatalf("expected .pbp destination, got %s", res.LocalPath)
	}
	if !strings.HasSuffix(gotPath, "/resident-evil-3-nemesis.pbp") {
		t.Fatalf("expected request to .pbp, got %s", gotPath)
	}
	if _, err := os.Stat(savePath); err != nil {
		t.Fatalf("existing save must remain untouched: %v", err)
	}
}

func TestRefreshRomMetadataClearsDeletedFiles(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/roms/7", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(romm.Rom{
			ID:               7,
			PlatformID:       1,
			PlatformSlug:     "psx",
			Name:             "Multi Game",
			FSName:           "game_new.chd",
			FSNameNoExt:      "game_new",
			FSSizeBytes:      4,
			HasMultipleFiles: false,
			Files:            []romm.RomFile{},
		})
	})
	dl, st, _ := newTestDownloaderEnv(t, mux)
	_ = st.UpsertRoms([]store.Rom{{
		ID:           7,
		PlatformID:   1,
		PlatformSlug: "psx",
		Name:         "Multi Game",
		MultiFile:    true,
		Files: []store.RomFileInfo{
			{ID: 1, FileName: "old1.bin"},
			{ID: 2, FileName: "old2.bin"},
		},
	}})

	refreshed, err := dl.RefreshRomMetadata(context.Background(), 7)
	if err != nil {
		t.Fatalf("RefreshRomMetadata failed: %v", err)
	}
	if len(refreshed.Files) != 0 || refreshed.MultiFile {
		t.Fatalf("expected stale files cleared, got %+v", refreshed)
	}
	saved, _ := st.GetRom(7)
	if saved == nil || len(saved.Files) != 0 {
		t.Fatalf("expected DB stale files cleared, got %+v", saved)
	}
}

func TestDownloadRomSelectedSingleFileAndHTTP416Recovery(t *testing.T) {
	var gotQuery string
	first416 := true
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/roms/20", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(romm.Rom{
			ID:               20,
			PlatformID:       1,
			PlatformSlug:     "psx",
			Name:             "Dual Version",
			FSName:           "Dual Version",
			FSNameNoExt:      "Dual Version",
			HasMultipleFiles: true,
			Files: []romm.RomFile{
				{ID: 101, RomID: 20, FileName: "disc_v1.chd", FileSizeBytes: 5},
				{ID: 102, RomID: 20, FileName: "disc_v2.chd", FileSizeBytes: 6},
			},
		})
	})
	mux.HandleFunc("GET /api/roms/20/content/disc_v2.chd", func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.RawQuery
		if first416 && r.Header.Get("Range") != "" {
			first416 = false
			w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
			return
		}
		_, _ = w.Write([]byte("NEW_V2"))
	})

	dl, _, romsRoot := newTestDownloaderEnv(t, mux)
	psxDir := filepath.Join(romsRoot, "psx")
	_ = os.MkdirAll(psxDir, 0o755)
	// Plant stale oversized .part file to trigger HTTP 416.
	_ = os.WriteFile(filepath.Join(psxDir, "disc_v2.chd.part"), []byte("STALE_OVERSIZED_PART_DATA"), 0o644)

	res, err := dl.DownloadRomWithOptions(context.Background(), store.Rom{ID: 20, PlatformID: 1, PlatformSlug: "psx", Name: "Dual Version"}, "psx", RomDownloadOptions{
		SelectedFileID: 102,
	}, nil)
	if err != nil {
		t.Fatalf("DownloadRomWithOptions failed: %v", err)
	}
	if gotQuery != "" {
		t.Fatalf("expected direct single-file request without file_ids zip query, got ?%s", gotQuery)
	}
	gotBytes, _ := os.ReadFile(res.LocalPath)
	if string(gotBytes) != "NEW_V2" {
		t.Fatalf("expected clean redownload NEW_V2 after 416, got %q", string(gotBytes))
	}
}
