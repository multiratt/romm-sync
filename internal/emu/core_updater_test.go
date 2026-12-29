package emu

import (
	"archive/zip"
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func buildSingleFileZip(t *testing.T, name string, content []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(content); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestDownloadLibretroCoreLinuxAndAndroid(t *testing.T) {
	payload := bytes.Repeat([]byte("ELF_FAKE_CORE_"), 200)
	linuxZip := buildSingleFileZip(t, "mgba_libretro.so", payload)
	androidZip := buildSingleFileZip(t, "mupen64plus_next_gles3_libretro_android.so", payload)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/mgba_libretro.so.zip":
			_, _ = w.Write(linuxZip)
		case "/mupen64plus_next_gles3_libretro_android.so.zip":
			_, _ = w.Write(androidZip)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	linPath, err := DownloadLibretroCore(context.Background(), srv.URL, "linux_aarch64", "mgba", dir)
	if err != nil {
		t.Fatalf("linux DownloadLibretroCore: %v", err)
	}
	if filepath.Base(linPath) != "mgba_libretro.so" {
		t.Fatalf("unexpected linux core filename: %s", linPath)
	}
	got, err := os.ReadFile(linPath)
	if err != nil || !bytes.Equal(got, payload) {
		t.Fatalf("linux core payload mismatch: err=%v len=%d", err, len(got))
	}

	andDir := t.TempDir()
	t.Setenv("TMPDIR", "/nonexistent-romm-tmp-dir")
	andPath, err := DownloadLibretroCore(context.Background(), srv.URL, "android_arm64", "mupen64plus_next", andDir)
	if err != nil {
		t.Fatalf("android DownloadLibretroCore: %v", err)
	}
	if filepath.Base(andPath) != "mupen64plus_next_gles3_libretro_android.so" {
		t.Fatalf("unexpected android core filename: %s", andPath)
	}
	if fi, err := os.Stat(andPath); err != nil || fi.Size() != int64(len(payload)) {
		t.Fatalf("android core stat mismatch: err=%v fi=%v", err, fi)
	}
	entries, err := os.ReadDir(andDir)
	if err != nil {
		t.Fatalf("ReadDir %s: %v", andDir, err)
	}
	for _, e := range entries {
		if strings.Contains(e.Name(), ".zip.tmp") || strings.HasPrefix(e.Name(), ".romm-core-") {
			t.Errorf("leftover temp file in destDir: %s", e.Name())
		}
	}
}
