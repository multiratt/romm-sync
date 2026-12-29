package updater

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestCompareVersions(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"0.6.0", "0.5.13", 1},
		{"v0.6.0-android", "0.6.0", 0},
		{"0.5.9", "0.5.10", -1},
		{"1.0.0", "0.99.99", 1},
		{"0.6", "0.6.0", 0},
	}
	for _, tc := range cases {
		if got := CompareVersions(tc.a, tc.b); got != tc.want {
			t.Errorf("CompareVersions(%q, %q) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestCheckLatestAndDownloadSHA256(t *testing.T) {
	payload := []byte("fake-apk-bytes")
	sum := sha256.Sum256(payload)
	digest := "sha256:" + hex.EncodeToString(sum[:])

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/example/romm-sync/releases/latest":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"tag_name": "v0.7.0",
				"html_url": "https://example.com/releases/v0.7.0",
				"body":     "Bug fixes",
				"assets": []map[string]any{
					{
						"name":                 AndroidAssetName,
						"browser_download_url": srv.URL + "/dl/apk",
						"size":                 len(payload),
						"digest":               digest,
					},
				},
			})
		case "/dl/apk":
			_, _ = w.Write(payload)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	prev := APIBaseURL
	APIBaseURL = srv.URL
	defer func() { APIBaseURL = prev }()

	info, err := CheckLatest(context.Background(), "example/romm-sync", "0.6.0-android", "android", "0.7.0")
	if err != nil {
		t.Fatalf("CheckLatest: %v", err)
	}
	if !info.HasUpdate || !info.Skipped {
		t.Fatalf("unexpected info: %+v", info)
	}

	dst := filepath.Join(t.TempDir(), AndroidAssetName)
	if err := DownloadAsset(context.Background(), info, dst, nil); err != nil {
		t.Fatalf("DownloadAsset: %v", err)
	}
	got, _ := os.ReadFile(dst)
	if string(got) != string(payload) {
		t.Fatalf("downloaded bytes mismatch")
	}

	// Mismatch digest must fail.
	info.AssetSHA256 = "0000000000000000000000000000000000000000000000000000000000000000"
	if err := DownloadAsset(context.Background(), info, dst+".bad", nil); err == nil {
		t.Fatalf("expected SHA-256 mismatch error")
	}
}

func TestApplyROCKNIXZipPreservesConfigAndValidatesELF(t *testing.T) {
	tmp := t.TempDir()
	appDir := filepath.Join(tmp, "RomM-Sync")
	_ = os.MkdirAll(appDir, 0o755)
	_ = os.WriteFile(filepath.Join(appDir, "config.json"), []byte(`{"server_url":"https://romm.example.com"}`), 0o644)
	_ = os.WriteFile(filepath.Join(appDir, "romm-rocknix"), []byte("old-bin"), 0o755)
	_ = os.WriteFile(filepath.Join(tmp, "RomM-Sync.sh"), []byte("#!/bin/bash\nold\n"), 0o755)

	validELF := make([]byte, 64)
	copy(validELF[:4], []byte{0x7f, 'E', 'L', 'F'})
	validELF[4] = 2
	validELF[5] = 1
	validELF[18] = 0xB7
	validELF[19] = 0x00

	zipPath := filepath.Join(tmp, "update.zip")
	f, _ := os.Create(zipPath)
	zw := zip.NewWriter(f)
	w1, _ := zw.Create("RomM-Sync/romm-rocknix")
	_, _ = w1.Write(validELF)
	w2, _ := zw.Create("RomM-Sync.sh")
	_, _ = w2.Write([]byte("#!/bin/bash\nnew\n"))
	_ = zw.Close()
	_ = f.Close()

	binPath, err := ApplyROCKNIXZip(zipPath, appDir)
	if err != nil {
		t.Fatalf("ApplyROCKNIXZip: %v", err)
	}
	if binPath != filepath.Join(appDir, "romm-rocknix") {
		t.Fatalf("unexpected binPath: %s", binPath)
	}
	cfg, _ := os.ReadFile(filepath.Join(appDir, "config.json"))
	if string(cfg) != `{"server_url":"https://romm.example.com"}` {
		t.Fatalf("config.json was modified: %s", string(cfg))
	}
	gotBin, _ := os.ReadFile(binPath)
	if len(gotBin) != len(validELF) {
		t.Fatalf("installed binary size mismatch: %d", len(gotBin))
	}
	sh, _ := os.ReadFile(filepath.Join(tmp, "RomM-Sync.sh"))
	if string(sh) != "#!/bin/bash\nnew\n" {
		t.Fatalf("launcher script not updated: %q", string(sh))
	}

	// Reject non-ELF binary.
	badZip := filepath.Join(tmp, "bad.zip")
	bf, _ := os.Create(badZip)
	bzw := zip.NewWriter(bf)
	bw, _ := bzw.Create("RomM-Sync/romm-rocknix")
	_, _ = bw.Write([]byte("not-an-elf-executable-at-all"))
	_ = bzw.Close()
	_ = bf.Close()
	if _, err := ApplyROCKNIXZip(badZip, appDir); err == nil {
		t.Fatalf("expected invalid ELF to be rejected")
	}
}

func TestAssetNameForTarget(t *testing.T) {
	cases := map[string]string{
		"android":  AndroidAssetName,
		"rocknix":  ROCKNIXAssetName,
		"knulli":   KnulliAssetName,
		"batocera": KnulliAssetName,
		"arkos":    ArkOSAssetName,
		"muos":     MuOSAssetName,
		"nextui":   NextUIAssetName,
		"trimui":   NextUIAssetName,
		"anbernic": AnbernicAssetName,
		"onion":    OnionAssetName,
		"allium":   OnionAssetName,
		"minui":    OnionAssetName,
		"spruce":   OnionAssetName,
		"koriki":   OnionAssetName,
		"unknown":  ROCKNIXAssetName,
	}
	for k, want := range cases {
		if got := AssetNameForTarget(k); got != want {
			t.Errorf("AssetNameForTarget(%q) = %q, want %q", k, got, want)
		}
	}
}

func TestApplyZipUpdateNestedMuxapp(t *testing.T) {
	tmp := t.TempDir()
	appDir := filepath.Join(tmp, "RomM-Sync")
	_ = os.MkdirAll(appDir, 0o755)
	_ = os.WriteFile(filepath.Join(appDir, "config.json"), []byte(`{"keep":true}`), 0o644)

	validELF := make([]byte, 64)
	copy(validELF[:4], []byte{0x7f, 'E', 'L', 'F'})
	validELF[4] = 2
	validELF[5] = 1
	validELF[18] = 0xB7
	validELF[19] = 0x00

	muxPath := filepath.Join(tmp, "RomM-Sync-muOS-aarch64.muxapp")
	f, _ := os.Create(muxPath)
	zw := zip.NewWriter(f)
	w, _ := zw.Create("mnt/mmc/MUOS/application/RomM-Sync/romm-rocknix")
	_, _ = w.Write(validELF)
	_ = zw.Close()
	_ = f.Close()

	binPath, err := ApplyZipUpdate(muxPath, appDir)
	if err != nil {
		t.Fatalf("ApplyZipUpdate(.muxapp): %v", err)
	}
	if _, err := os.Stat(binPath); err != nil {
		t.Fatalf("expected installed binary: %v", err)
	}
	cfg, _ := os.ReadFile(filepath.Join(appDir, "config.json"))
	if string(cfg) != `{"keep":true}` {
		t.Fatalf("config.json modified: %s", string(cfg))
	}
}

func TestELF32ARMValidation(t *testing.T) {
	arm32 := make([]byte, 32)
	copy(arm32[:4], []byte{0x7f, 'E', 'L', 'F'})
	arm32[4] = 1
	arm32[5] = 1
	arm32[18] = 0x28
	arm32[19] = 0x00

	if !isValidExecutableForArch(arm32, "arm") {
		t.Fatalf("expected valid ELF32 ARM for GOARCH=arm")
	}
	if isValidExecutableForArch(arm32, "arm64") {
		t.Fatalf("expected ELF32 ARM to be rejected on GOARCH=arm64")
	}
	if !isValidExecutableForArch(arm32, "amd64") {
		t.Fatalf("expected ELF32 ARM to be accepted on host test arch amd64")
	}
}
