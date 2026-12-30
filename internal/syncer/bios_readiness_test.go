package syncer

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"romm-sync/internal/config"
	"romm-sync/internal/romm"
	"romm-sync/internal/store"
)

func TestBuildBIOSOverviewAndExpectedCatalog(t *testing.T) {
	dir := t.TempDir()
	cfg := config.Default(dir)
	cfg.BIOSDir = filepath.Join(dir, "bios")
	cfg.RomsDir = filepath.Join(dir, "roms")
	cfg.SaveStatesDir = filepath.Join(dir, "states")
	st, err := store.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()

	_ = st.UpsertPlatforms([]store.Platform{{ID: 1, Name: "PlayStation", Slug: "psx", RocknixDir: "psx"}, {ID: 2, Name: "Game Boy Advance", Slug: "gba", RocknixDir: "gba"}})

	mgr := NewManager(cfg, nil, st)
	cat, err := mgr.BuildBIOSCatalog(context.Background(), false)
	if err != nil {
		t.Fatalf("BuildBIOSCatalog: %v", err)
	}
	if len(cat) == 0 {
		t.Fatalf("expected non-empty catalog from knownBIOSMap even on empty Android device")
	}

	// Place a PS1 BIOS locally and verify overview groups it under PCSX-ReARMed.
	if err := os.MkdirAll(cfg.BIOSDir, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(cfg.BIOSDir, "psxonpsp660.bin"), []byte("dummy"), 0o644)

	ov, err := mgr.BuildBIOSOverview(context.Background(), t.TempDir(), true, false)
	if err != nil {
		t.Fatalf("BuildBIOSOverview: %v", err)
	}
	foundPSX := false
	for _, emuCard := range ov.Emulators {
		if emuCard.CoreName == "pcsx_rearmed" {
			foundPSX = true
			if emuCard.BIOSTotalCount == 0 || emuCard.BIOSReadyCount == 0 {
				t.Fatalf("expected PSX BIOS entries & local ready count, got %+v", emuCard)
			}
			if emuCard.BIOSStatus != "UNVERIFIED" {
				t.Fatalf("expected UNVERIFIED for dummy psxonpsp660.bin, got %s", emuCard.BIOSStatus)
			}
		}
	}
	if !foundPSX {
		t.Fatalf("expected pcsx_rearmed card in overview: %+v", ov.Emulators)
	}
}

func TestImportBIOSStreamValidationAnd403Fallback(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"detail":"Forbidden"}`))
	}))
	defer ts.Close()

	dir := t.TempDir()
	cfg := config.Default(dir)
	cfg.BIOSDir = filepath.Join(dir, "bios")
	cfg.ServerURL = ts.URL
	st, err := store.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	_ = st.UpsertPlatforms([]store.Platform{{ID: 3, Name: "Game Boy Advance", Slug: "gba", RocknixDir: "gba"}})

	client := romm.NewClient(ts.URL, false)
	client.SetBearerToken("tok")
	mgr := NewManager(cfg, client, st)

	// Invalid extension rejected
	if _, err := mgr.ImportBIOSFileFromStream(context.Background(), "bad.exe", bytes.NewReader([]byte("123")), 3, false, false); !errors.Is(err, ErrBIOSInvalidFormat) {
		t.Fatalf("expected ErrBIOSInvalidFormat, got %v", err)
	}
	// Empty rejected
	if _, err := mgr.ImportBIOSFileFromStream(context.Background(), "gba_bios.bin", bytes.NewReader(nil), 3, false, false); !errors.Is(err, ErrBIOSEmpty) {
		t.Fatalf("expected ErrBIOSEmpty, got %v", err)
	}
	// Valid save kept locally even when server returns HTTP 403
	res, err := mgr.ImportBIOSFileFromStream(context.Background(), "gba_bios.bin", bytes.NewReader([]byte("GBA123")), 3, true, true)
	if err != nil {
		t.Fatalf("expected local save success despite 403, got %v", err)
	}
	if res.ServerUploaded || res.ServerWarning == "" {
		t.Fatalf("expected ServerWarning for HTTP 403, got %+v", res)
	}
	if _, err := os.Stat(filepath.Join(cfg.BIOSDir, "gba_bios.bin")); err != nil {
		t.Fatalf("expected local file persisted: %v", err)
	}
}

func TestFilterActivePlatformsAndCustomBIOSSafety(t *testing.T) {
	// Empty 0-ROM platforms are excluded when at least one platform has games.
	filtered := filterActivePlatforms([]store.Platform{
		{ID: 1, Name: "PS1", RocknixDir: "psx", RomCount: 2},
		{ID: 2, Name: "PSP Minis", RocknixDir: "psp", RomCount: 0},
	})
	if len(filtered) != 1 || filtered[0].RocknixDir != "psx" {
		t.Fatalf("expected only psx active, got %+v", filtered)
	}

	// Custom extensions allowed only when allowCustom=true; dangerous/game images always blocked.
	if _, err := ValidateBIOSFileNameAndExtWithOpts("custom.xyz", false); err == nil {
		t.Fatalf("expected rejection for unknown ext when allowCustom=false")
	}
	if got, err := ValidateBIOSFileNameAndExtWithOpts("custom.xyz", true); err != nil || got != "custom.xyz" {
		t.Fatalf("expected accept for custom.xyz when allowCustom=true, got %q err=%v", got, err)
	}
	for _, bad := range []string{"game.iso", "game.chd", "app.apk", "run.exe", "script.sh"} {
		if _, err := ValidateBIOSFileNameAndExtWithOpts(bad, true); err == nil {
			t.Fatalf("expected blocklist rejection for %s even with allowCustom=true", bad)
		}
	}
	if _, err := SanitizeBIOSSubfolder("../escape"); err == nil {
		t.Fatalf("expected subfolder traversal rejection")
	}
	if sub, err := SanitizeBIOSSubfolder("/dc/"); err != nil || sub != "dc" {
		t.Fatalf("expected sanitized dc, got %q err=%v", sub, err)
	}
	// Known archive BIOS allowed without allowCustom.
	if got, err := ValidateBIOSFileNameAndExtWithOpts("neocd.zip", false); err != nil || got != "neocd.zip" {
		t.Fatalf("expected neocd.zip accepted, got %q err=%v", got, err)
	}
}
