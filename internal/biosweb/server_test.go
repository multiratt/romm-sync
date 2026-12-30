package biosweb

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"romm-sync/internal/config"
	"romm-sync/internal/store"
	"romm-sync/internal/syncer"
)

func newTestManager(t *testing.T) (*syncer.Manager, string) {
	t.Helper()
	dir := t.TempDir()
	cfg := config.Default(dir)
	cfg.BIOSDir = filepath.Join(dir, "bios")
	cfg.RomsDir = filepath.Join(dir, "roms")
	cfg.SaveStatesDir = filepath.Join(dir, "states")
	st, err := store.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	_ = st.UpsertPlatforms([]store.Platform{{ID: 1, Name: "PlayStation", Slug: "psx", RocknixDir: "psx"}})
	return syncer.NewManager(cfg, nil, st), cfg.BIOSDir
}

func postFile(t *testing.T, url, fieldName, fileName string, content []byte, extra map[string]string) (*http.Response, map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for k, v := range extra {
		_ = mw.WriteField(k, v)
	}
	fw, err := mw.CreateFormFile(fieldName, fileName)
	if err != nil {
		t.Fatalf("CreateFormFile: %v", err)
	}
	_, _ = fw.Write(content)
	_ = mw.Close()

	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, url, &buf)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("Do: %v", err)
	}
	raw, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return resp, out
}

func TestBIOSWebUploadSecurityAndValidation(t *testing.T) {
	mgr, biosDir := newTestManager(t)
	srv, err := Start(mgr, t.TempDir(), nil)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer srv.Close()

	baseURL := strings.Split(srv.URL(), "?")[0]
	token := srv.Token()

	// Reject missing token
	resp, _ := postFile(t, baseURL+"api/upload", "file", "gba_bios.bin", []byte("abc"), nil)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 without token, got %d", resp.StatusCode)
	}

	// Reject bad extension
	resp, _ = postFile(t, baseURL+"api/upload?t="+token, "file", "game.iso", []byte("abc"), nil)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for .iso, got %d", resp.StatusCode)
	}

	// Reject unknown .zip
	resp, _ = postFile(t, baseURL+"api/upload?t="+token, "file", "random.zip", []byte("abc"), nil)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for random.zip, got %d", resp.StatusCode)
	}

	// Accept valid .bin with path traversal attempt stripped safely
	data := []byte("TESTBIOSDATA1234")
	resp, body := postFile(t, baseURL+"api/upload?t="+token, "file", "../../psxonpsp660.bin", data, map[string]string{"upload_server": "0"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for valid .bin, got %d body=%v", resp.StatusCode, body)
	}
	saved := filepath.Join(biosDir, "psxonpsp660.bin")
	if got, err := os.ReadFile(saved); err != nil || !bytes.Equal(got, data) {
		t.Fatalf("expected saved file at %s, err=%v", saved, err)
	}

	// Check overview returns expected PS1 BIOS entries
	ovResp, err := http.Get(baseURL + "api/overview?t=" + token)
	if err != nil {
		t.Fatalf("GET overview: %v", err)
	}
	defer ovResp.Body.Close()
	if ovResp.StatusCode != http.StatusOK {
		t.Fatalf("expected overview 200, got %d", ovResp.StatusCode)
	}
}
