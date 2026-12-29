package downloader

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/png"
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

func buildZip(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestDownloadSingleMultiDiscAndArcadeZip(t *testing.T) {
	singleZip := buildZip(t, map[string]string{"Emerald.gba": "GBADATA"})
	multiZip := buildZip(t, map[string]string{
		"FF7 (Disc 1).cue": "FILE1",
		"FF7 (Disc 2).cue": "FILE2",
	})
	arcadeZip := buildZip(t, map[string]string{"mslug.rom": "ROMDATA"})

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/roms/1/content/Emerald.zip", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(singleZip)
	})
	mux.HandleFunc("GET /api/roms/2/content/FF7.zip", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(multiZip)
	})
	mux.HandleFunc("GET /api/roms/3/content/mslug.zip", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(arcadeZip)
	})
	mux.HandleFunc("GET /assets/cover.png", func(w http.ResponseWriter, r *http.Request) {
		img := image.NewRGBA(image.Rect(0, 0, 1, 1))
		img.Set(0, 0, color.RGBA{0, 255, 0, 255})
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			t.Fatal(err)
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(buf.Bytes())
	})
	mux.HandleFunc("GET /api/firmware", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]romm.Firmware{{ID: 9, FileName: "gba_bios.bin"}})
	})
	mux.HandleFunc("GET /api/firmware/9/content/gba_bios.bin", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("BIOS"))
	})

	srv := httptest.NewServer(mux)
	defer srv.Close()

	tmp := t.TempDir()
	st, err := store.Open(filepath.Join(tmp, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	paths := rocknix.Paths{
		RomsDir:       filepath.Join(tmp, "roms"),
		SaveStatesDir: filepath.Join(tmp, "savestates"),
		BIOSDir:       filepath.Join(tmp, "bios"),
	}
	c := romm.NewClient(srv.URL, false)
	dl := New(c, st, Options{ExtractArchives: true, Paths: paths})

	// 1. Single GBA zip extracted to .gba + cover + gamelist + multi-stage progress
	var stagesSeen []int
	r1 := store.Rom{ID: 1, PlatformID: 1, PlatformSlug: "gba", Name: "Pokemon Emerald", FSName: "Emerald.zip", FSNameNoExt: "Emerald", CoverURL: "/assets/cover.png"}
	_ = st.UpsertRoms([]store.Rom{r1})
	res1, err := dl.DownloadRom(context.Background(), r1, "gba", func(p StageProgress) {
		stagesSeen = append(stagesSeen, p.Stage)
	})
	if err != nil {
		t.Fatalf("DownloadRom single: %v", err)
	}
	if len(stagesSeen) < 3 {
		t.Fatalf("expected at least 3 stage progress callbacks, got %v", stagesSeen)
	}
	if filepath.Base(res1.LocalPath) != "Emerald.gba" {
		t.Fatalf("expected extracted Emerald.gba, got %s", res1.LocalPath)
	}
	if _, err := os.Stat(res1.CoverPath); err != nil {
		t.Fatalf("cover missing: %v", err)
	}

	// 1b. Cancelled download cleans up cleanly
	cancelCtx, cancel := context.WithCancel(context.Background())
	cancel()
	_, cerr := dl.DownloadRom(cancelCtx, r1, "gba", nil)
	if !errors.Is(cerr, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", cerr)
	}
	if _, statErr := os.Stat(filepath.Join(paths.PlatformRomDir("gba"), "Emerald.zip.part")); !os.IsNotExist(statErr) {
		t.Fatal("expected cancelled .part file removed")
	}

	// 2. Multi-disc PSX zip extracted + .m3u generated
	r2 := store.Rom{ID: 2, PlatformID: 2, PlatformSlug: "psx", Name: "Final Fantasy VII", FSName: "FF7.zip", FSNameNoExt: "FF7", MultiFile: true}
	_ = st.UpsertRoms([]store.Rom{r2})
	res2, err := dl.DownloadRom(context.Background(), r2, "psx", nil)
	if err != nil {
		t.Fatalf("DownloadRom multi: %v", err)
	}
	if filepath.Ext(res2.LocalPath) != ".m3u" {
		t.Fatalf("expected .m3u playlist, got %s", res2.LocalPath)
	}
	m3u, _ := os.ReadFile(res2.LocalPath)
	if !strings.Contains(string(m3u), "FF7/FF7 (Disc 1).cue") || !strings.Contains(string(m3u), "FF7/FF7 (Disc 2).cue") {
		t.Fatalf("unexpected m3u content:\n%s", string(m3u))
	}

	// 3. Arcade zip stays compressed
	r3 := store.Rom{ID: 3, PlatformID: 3, PlatformSlug: "fbneo", Name: "Metal Slug", FSName: "mslug.zip", FSNameNoExt: "mslug"}
	_ = st.UpsertRoms([]store.Rom{r3})
	res3, err := dl.DownloadRom(context.Background(), r3, "fbneo", nil)
	if err != nil {
		t.Fatalf("DownloadRom arcade: %v", err)
	}
	if filepath.Base(res3.LocalPath) != "mslug.zip" {
		t.Fatalf("expected arcade mslug.zip kept compressed, got %s", res3.LocalPath)
	}

	// 4. BIOS download
	n, err := dl.DownloadMissingBIOS(context.Background(), 1, nil)
	if err != nil || n != 1 {
		t.Fatalf("DownloadMissingBIOS: n=%d err=%v", n, err)
	}

	// 5. Delete local ROM keeps saves safe
	savePath := filepath.Join(paths.PlatformRomDir("gba"), "Emerald.srm")
	_ = os.WriteFile(savePath, []byte("KEEPME"), 0o644)
	if err := dl.DeleteLocalRom(1); err != nil {
		t.Fatalf("DeleteLocalRom: %v", err)
	}
	if _, err := os.Stat(res1.LocalPath); !os.IsNotExist(err) {
		t.Fatalf("expected ROM deleted")
	}
	if _, err := os.Stat(savePath); err != nil {
		t.Fatalf("save file must be preserved: %v", err)
	}

	// 6. Delete local ROM + local saves & states (never touches server)
	res1b, err := dl.DownloadRom(context.Background(), r1, "gba", nil)
	if err != nil {
		t.Fatalf("re-download r1: %v", err)
	}
	stateDir := paths.PlatformSaveStatesDir("gba")
	_ = os.MkdirAll(stateDir, 0o755)
	statePath := filepath.Join(stateDir, "Emerald.state.auto")
	thumbPath := statePath + ".png"
	_ = os.WriteFile(statePath, []byte("ST"), 0o644)
	_ = os.WriteFile(thumbPath, []byte("PNG"), 0o644)
	if err := dl.DeleteLocalRomWithOptions(1, true); err != nil {
		t.Fatalf("DeleteLocalRomWithOptions(true): %v", err)
	}
	for _, p := range []string{res1b.LocalPath, savePath, statePath, thumbPath} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatalf("expected local file deleted: %s", p)
		}
	}
}

func TestDownloadRefreshesMetadataHandlesNoFile404AndPrunesRemoved(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/roms/6", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(romm.Rom{
			ID:          6,
			PlatformID:  1,
			Name:        "Mega Man 64",
			FSName:      "Rockman64.z64",
			FSNameNoExt: "Rockman64",
		})
	})
	mux.HandleFunc("GET /api/roms/6/content/Rockman64.z64", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"detail":"ROM 6 has no file to download"}`))
	})
	mux.HandleFunc("GET /api/roms/7", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(romm.Rom{
			ID:          7,
			PlatformID:  1,
			Name:        "Mario Kart 64",
			FSName:      "Mario Kart 64 (USA).z64",
			FSNameNoExt: "Mario Kart 64 (USA)",
		})
	})
	mux.HandleFunc("GET /api/roms/7/content/Mario%20Kart%2064%20(USA).z64", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("N64ROM"))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	tmp := t.TempDir()
	st, err := store.Open(filepath.Join(tmp, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	paths := rocknix.Paths{
		RomsDir:       filepath.Join(tmp, "roms"),
		SaveStatesDir: filepath.Join(tmp, "savestates"),
		BIOSDir:       filepath.Join(tmp, "bios"),
	}
	dl := New(romm.NewClient(srv.URL, false), st, Options{ExtractArchives: true, Paths: paths})

	// 1. Friendly error for RomM 404 "no file to download"
	r6 := store.Rom{ID: 6, PlatformID: 1, PlatformSlug: "n64", Name: "Mega Man 64", FSName: "Rockman64.z64", FSNameNoExt: "Rockman64"}
	_ = st.UpsertRoms([]store.Rom{r6})
	_, err = dl.DownloadRom(context.Background(), r6, "n64", nil)
	if err == nil || !strings.Contains(err.Error(), "no file for Mega Man 64") {
		t.Fatalf("expected friendly missing-file error, got %v", err)
	}

	// 2. Refresh stale FSName via GetRom before downloading
	r7 := store.Rom{ID: 7, PlatformID: 1, PlatformSlug: "n64", Name: "Mario Kart 64", FSName: "old-name.z64", FSNameNoExt: "old-name"}
	_ = st.UpsertRoms([]store.Rom{r7})
	res7, err := dl.DownloadRom(context.Background(), r7, "n64", nil)
	if err != nil || filepath.Base(res7.LocalPath) != "Mario Kart 64 (USA).z64" {
		t.Fatalf("expected refreshed filename download, got res=%+v err=%v", res7, err)
	}

	// 3. PruneRemovedRomsForPlatform removes stale non-local ROM #6 while keeping downloaded ROM #7
	if err := st.PruneRemovedRomsForPlatform(1, []int{99}); err != nil {
		t.Fatalf("PruneRemovedRomsForPlatform: %v", err)
	}
	if got6, _ := st.GetRom(6); got6 != nil {
		t.Errorf("expected stale non-local ROM #6 to be pruned")
	}
	if got7, _ := st.GetRom(7); got7 == nil {
		t.Errorf("expected locally downloaded ROM #7 to be preserved")
	}
}
