package downloader

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"romm-sync/internal/store"
)

func TestAutoLinkMatchingLocalRom(t *testing.T) {
	dl, st, romsDir := newTestDownloaderEnv(t, http.NotFoundHandler())

	gbcDir := filepath.Join(romsDir, "gbc")
	if err := os.MkdirAll(gbcDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	matchPath := filepath.Join(gbcDir, "031 Pac-Man.gbc")
	if err := os.WriteFile(matchPath, make([]byte, 32768), 0o644); err != nil {
		t.Fatalf("write match: %v", err)
	}
	diffPath := filepath.Join(gbcDir, "099 Diff.gbc")
	if err := os.WriteFile(diffPath, make([]byte, 1024), 0o644); err != nil {
		t.Fatalf("write diff: %v", err)
	}

	if err := st.UpsertPlatforms([]store.Platform{{ID: 1, Slug: "gbc", Name: "Game Boy Color"}}); err != nil {
		t.Fatalf("UpsertPlatforms: %v", err)
	}
	romMatch := store.Rom{
		ID: 270, PlatformID: 1, PlatformSlug: "gbc", Name: "031 Pac-Man",
		FSName: "031 Pac-Man.gbc", FSSizeBytes: 32768,
		Files: []store.RomFileInfo{{ID: 276, FileName: "031 Pac-Man.gbc", FileSizeBytes: 32768}},
	}
	romDiff := store.Rom{
		ID: 271, PlatformID: 1, PlatformSlug: "gbc", Name: "099 Diff",
		FSName: "099 Diff.gbc", FSSizeBytes: 65536,
		Files: []store.RomFileInfo{{ID: 277, FileName: "099 Diff.gbc", FileSizeBytes: 65536}},
	}
	if err := st.UpsertRoms([]store.Rom{romMatch, romDiff}); err != nil {
		t.Fatalf("UpsertRoms: %v", err)
	}

	lr, files, linked := dl.AutoLinkMatchingLocalRom("gbc", romMatch, nil)
	if !linked || lr == nil || lr.LocalPath != matchPath {
		t.Fatalf("expected auto-link to %q, got linked=%v lr=%+v", matchPath, linked, lr)
	}
	if len(files) != 1 || !files[0].IsActive {
		t.Fatalf("expected active local file, got %+v", files)
	}

	// Differing size must NOT auto-link
	lr2, files2, linked2 := dl.AutoLinkMatchingLocalRom("gbc", romDiff, nil)
	if linked2 || lr2 != nil {
		t.Fatalf("must not auto-link mismatched size, got linked=%v lr=%+v", linked2, lr2)
	}
	if len(files2) != 1 {
		t.Fatalf("expected 1 unlinked local file for comparison popup, got %d", len(files2))
	}

	// Missing file must return empty localFiles and not link
	romMissing := store.Rom{
		ID: 272, PlatformID: 1, PlatformSlug: "gbc", Name: "Missing",
		FSName: "missing.gbc", FSSizeBytes: 32768,
		Files: []store.RomFileInfo{{ID: 278, FileName: "missing.gbc", FileSizeBytes: 32768}},
	}
	lr3, files3, linked3 := dl.AutoLinkMatchingLocalRom("gbc", romMissing, nil)
	if linked3 || lr3 != nil || len(files3) != 0 {
		t.Fatalf("expected no link and empty files, got linked=%v lr=%+v files=%d", linked3, lr3, len(files3))
	}
}

func TestScanAndSyncLocalRoms(t *testing.T) {
	dl, st, romsDir := newTestDownloaderEnv(t, http.NotFoundHandler())
	gbcDir := filepath.Join(romsDir, "gbc")
	if err := os.MkdirAll(gbcDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	matchPath := filepath.Join(gbcDir, "031 Pac-Man.gbc")
	if err := os.WriteFile(matchPath, make([]byte, 32768), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	if err := st.UpsertPlatforms([]store.Platform{
		{ID: 1, Slug: "gbc", Name: "GBC"},
		{ID: 2, Slug: "psx", Name: "PSX"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertRoms([]store.Rom{
		{ID: 270, PlatformID: 1, PlatformSlug: "gbc", Name: "Pac-Man", FSName: "031 Pac-Man.gbc", FSSizeBytes: 32768, Files: []store.RomFileInfo{{ID: 1, FileName: "031 Pac-Man.gbc", FileSizeBytes: 32768}}},
		{ID: 271, PlatformID: 1, PlatformSlug: "gbc", Name: "Gone", FSName: "gone.gbc", FSSizeBytes: 32768},
		{ID: 272, PlatformID: 2, PlatformSlug: "psx", Name: "Unmounted", FSName: "unmounted.pbp", FSSizeBytes: 1024},
	}); err != nil {
		t.Fatal(err)
	}
	_ = st.UpsertLocalRom(store.LocalRom{RomID: 271, PlatformDir: "gbc", LocalPath: filepath.Join(gbcDir, "gone.gbc"), RomStem: "gone"})
	_ = st.UpsertLocalRom(store.LocalRom{RomID: 272, PlatformDir: "psx", LocalPath: filepath.Join(romsDir, "psx", "unmounted.pbp"), RomStem: "unmounted"})

	sum := dl.ScanAndSyncLocalRoms(t.Context(), map[int]string{1: "gbc", 2: "psx"}, nil)
	if sum.Linked != 1 || sum.Pruned != 1 || sum.LocalTotal != 2 {
		t.Fatalf("unexpected summary: %+v", sum)
	}
	if lr, _ := st.GetLocalRom(270); lr == nil || lr.LocalPath != matchPath {
		t.Fatalf("expected rom 270 linked, got %+v", lr)
	}
	if lr, _ := st.GetLocalRom(271); lr != nil {
		t.Fatalf("expected stale rom 271 pruned, got %+v", lr)
	}
	if lr, _ := st.GetLocalRom(272); lr == nil {
		t.Fatalf("must not prune rom 272 when platform dir is missing/unmounted")
	}
}
