package syncer

import (
	"archive/zip"
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"romm-sync/internal/config"
	"romm-sync/internal/emu"
	"romm-sync/internal/store"
)

func makeFakeELF(class byte, machine uint16, payload string) []byte {
	hdr := make([]byte, 20)
	hdr[0], hdr[1], hdr[2], hdr[3] = 0x7f, 'E', 'L', 'F'
	hdr[4] = class
	hdr[5] = 1 // little endian
	hdr[18] = byte(machine & 0xff)
	hdr[19] = byte(machine >> 8)
	buf := append(hdr, []byte(payload)...)
	if len(buf) < 2048 {
		buf = append(buf, make([]byte, 2048-len(buf))...)
	}
	return buf
}

func zipSingleCore(t *testing.T, soName string, data []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create(soName)
	if err != nil {
		t.Fatalf("zip create: %v", err)
	}
	if _, err := w.Write(data); err != nil {
		t.Fatalf("zip write: %v", err)
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("zip close: %v", err)
	}
	return buf.Bytes()
}

func newAndroidTestManager(t *testing.T) (*Manager, string, string) {
	t.Helper()
	tmp := t.TempDir()
	romsDir := filepath.Join(tmp, "storage", "roms")
	coresDir := filepath.Join(tmp, "storage", "cores")
	raRoot := filepath.Join(tmp, "retroarch")
	appDir := filepath.Join(tmp, "app")
	for _, d := range []string{romsDir, coresDir, filepath.Join(raRoot, "downloads"), appDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", d, err)
		}
	}
	cfg := config.Default(appDir)
	cfg.ServerURL = "http://127.0.0.1:1"
	cfg.RomsDir = romsDir
	cfg.BIOSDir = filepath.Join(tmp, "storage", "bios")
	cfg.SaveStatesDir = filepath.Join(tmp, "storage", "savestates")
	st, err := store.Open(filepath.Join(appDir, "test.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	mgr := NewManager(cfg, nil, st)
	mgr.SetHostRuntime(HostRuntime{Platform: "android"})
	mgr.SetAndroidRetroArchOptions(AndroidRetroArchOptions{AndroidRetroArchRoot: raRoot})
	return mgr, coresDir, raRoot
}

func TestCoreManagerInspectInstallBackupAndRollback(t *testing.T) {
	mgr, coresDir, raRoot := newAndroidTestManager(t)
	soName := emu.AndroidCoreFileName("mgba")

	v1 := makeFakeELF(2, 0x00B7, "mgba-v1-original-android-arm64")
	v2 := makeFakeELF(2, 0x00B7, "mgba-v2-updated-android-arm64")
	badArch := makeFakeELF(1, 0x0028, "mgba-wrong-armv7-elf32")

	var serveBytes []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(serveBytes)
	}))
	defer srv.Close()

	// 1. Fresh install when nothing exists yet.
	serveBytes = zipSingleCore(t, soName, v1)
	insp, err := mgr.InstallCoreWithBackup(context.Background(), "mgba", srv.URL)
	if err != nil {
		t.Fatalf("fresh install: %v", err)
	}
	if !insp.Detected || insp.Backup != nil {
		t.Fatalf("expected detected without backup on fresh install, got %+v", insp)
	}
	installedPath := filepath.Join(coresDir, soName)
	got, _ := os.ReadFile(installedPath)
	if !bytes.Equal(got, v1) {
		t.Fatalf("installed core mismatch after fresh install")
	}

	// 2. ELF architecture mismatch must be rejected WITHOUT touching existing core or creating backup.
	serveBytes = zipSingleCore(t, soName, badArch)
	if _, err := mgr.InstallCoreWithBackup(context.Background(), "mgba", srv.URL); err == nil {
		t.Fatal("expected ELF arch mismatch error")
	}
	got, _ = os.ReadFile(installedPath)
	if !bytes.Equal(got, v1) {
		t.Fatalf("existing core was modified on failed install")
	}
	if after := mgr.InspectCore("mgba"); after.Backup != nil {
		t.Fatalf("unexpected backup created on failed install: %+v", after.Backup)
	}

	// 3. Reinstall preserves backup pointing to exact original path and rollback restores v1.
	serveBytes = zipSingleCore(t, soName, v2)
	insp2, err := mgr.InstallCoreWithBackup(context.Background(), "mgba", srv.URL)
	if err != nil {
		t.Fatalf("reinstall: %v", err)
	}
	if insp2.Backup == nil || filepath.Clean(insp2.Backup.OriginalPath) != filepath.Clean(installedPath) {
		t.Fatalf("unexpected backup manifest: %+v", insp2.Backup)
	}
	got, _ = os.ReadFile(installedPath)
	if !bytes.Equal(got, v2) {
		t.Fatalf("expected v2 after reinstall")
	}

	rb, err := mgr.RollbackCore("mgba")
	if err != nil {
		t.Fatalf("rollback: %v", err)
	}
	if rb.Backup != nil {
		t.Fatalf("expected backup cleared after rollback")
	}
	got, _ = os.ReadFile(installedPath)
	if !bytes.Equal(got, v1) {
		t.Fatalf("expected v1 restored after rollback")
	}

	// 4. Multi-location detection + rollback to exact original RetroArch/downloads path.
	_ = os.Remove(installedPath)
	dlPath := filepath.Join(raRoot, "downloads", soName)
	if err := os.WriteFile(dlPath, v1, 0o644); err != nil {
		t.Fatalf("seed downloads core: %v", err)
	}
	pre := mgr.InspectCore("mgba")
	if !pre.Detected || filepath.Clean(pre.ActivePath) != filepath.Clean(dlPath) {
		t.Fatalf("expected detection in RetroArch downloads, got %+v", pre)
	}
	serveBytes = zipSingleCore(t, soName, v2)
	insp3, err := mgr.InstallCoreWithBackup(context.Background(), "mgba", srv.URL)
	if err != nil {
		t.Fatalf("reinstall downloads core: %v", err)
	}
	if insp3.Backup == nil || filepath.Clean(insp3.Backup.OriginalPath) != filepath.Clean(dlPath) {
		t.Fatalf("expected original path %s, got %+v", dlPath, insp3.Backup)
	}
	if _, err := mgr.RollbackCore("mgba"); err != nil {
		t.Fatalf("rollback downloads core: %v", err)
	}
	got, _ = os.ReadFile(dlPath)
	if !bytes.Equal(got, v1) {
		t.Fatalf("expected v1 restored to RetroArch/downloads")
	}

	// 5. Read-only OS-bundled rollback removes user override (.so/.info) when no PrevUserSoBackup exists.
	overrideSo := filepath.Join(coresDir, soName)
	overrideInfo := filepath.Join(coresDir, emu.AndroidCoreInfoFileName("mgba"))
	if err := os.WriteFile(overrideSo, v2, 0o644); err != nil {
		t.Fatalf("seed override so: %v", err)
	}
	if err := os.WriteFile(overrideInfo, []byte("display_version = \"v2\"\n"), 0o644); err != nil {
		t.Fatalf("seed override info: %v", err)
	}
	roMan := &CoreBackupManifest{
		Core:               "mgba",
		CreatedAt:          "2026-12-28T00:00:00Z",
		OriginalPath:       "/usr/lib/libretro/mgba_libretro.so",
		OriginalLabel:      "OS Bundled",
		OriginalReadOnlyOS: true,
		InstalledPath:      overrideSo,
		InstalledInfoPath:  overrideInfo,
		PreferUserOverride: true,
	}
	if err := mgr.saveCoreBackupManifest("mgba", roMan); err != nil {
		t.Fatalf("save ro manifest: %v", err)
	}
	if _, err := mgr.RollbackCore("mgba"); err != nil {
		t.Fatalf("rollback ro override (remove): %v", err)
	}
	if _, err := os.Stat(overrideSo); !os.IsNotExist(err) {
		t.Fatalf("expected override .so removed on RO OS rollback, err=%v", err)
	}
	if _, err := os.Stat(overrideInfo); !os.IsNotExist(err) {
		t.Fatalf("expected override .info removed on RO OS rollback, err=%v", err)
	}
	if mgr.loadCoreBackupManifest("mgba") != nil {
		t.Fatalf("expected backup manifest cleared after RO OS rollback")
	}

	// 6. Read-only OS-bundled rollback restores PrevUserSoBackup (and PrevUserInfoBackup) when present.
	prevSoBak := filepath.Join(mgr.CoreBackupDir(), "mgba", "prev_user.so.bak")
	prevInfoBak := filepath.Join(mgr.CoreBackupDir(), "mgba", "prev_user.info.bak")
	if err := os.MkdirAll(filepath.Dir(prevSoBak), 0o755); err != nil {
		t.Fatalf("mkdir backup dir: %v", err)
	}
	if err := os.WriteFile(overrideSo, v2, 0o644); err != nil {
		t.Fatalf("seed override so v2: %v", err)
	}
	if err := os.WriteFile(prevSoBak, v1, 0o644); err != nil {
		t.Fatalf("seed prev_user.so.bak: %v", err)
	}
	if err := os.WriteFile(prevInfoBak, []byte("display_version = \"v1\"\n"), 0o644); err != nil {
		t.Fatalf("seed prev_user.info.bak: %v", err)
	}
	roManPrev := &CoreBackupManifest{
		Core:               "mgba",
		CreatedAt:          "2026-12-28T00:00:00Z",
		OriginalPath:       "/usr/lib/libretro/mgba_libretro.so",
		OriginalLabel:      "OS Bundled",
		OriginalReadOnlyOS: true,
		PrevUserSoBackup:   prevSoBak,
		PrevUserInfoBackup: prevInfoBak,
		InstalledPath:      overrideSo,
		InstalledInfoPath:  overrideInfo,
		PreferUserOverride: true,
	}
	if err := mgr.saveCoreBackupManifest("mgba", roManPrev); err != nil {
		t.Fatalf("save ro prev manifest: %v", err)
	}
	if _, err := mgr.RollbackCore("mgba"); err != nil {
		t.Fatalf("rollback ro override (restore prev): %v", err)
	}
	got, _ = os.ReadFile(overrideSo)
	if !bytes.Equal(got, v1) {
		t.Fatalf("expected PrevUserSoBackup v1 restored on RO OS rollback")
	}
	gotInfo, _ := os.ReadFile(overrideInfo)
	if string(gotInfo) != "display_version = \"v1\"\n" {
		t.Fatalf("expected PrevUserInfoBackup restored, got %q", string(gotInfo))
	}
	if mgr.loadCoreBackupManifest("mgba") != nil {
		t.Fatalf("expected backup manifest cleared after RO OS rollback with prev backup")
	}
}
