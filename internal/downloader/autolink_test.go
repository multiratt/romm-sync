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
