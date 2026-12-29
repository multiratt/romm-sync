package websetup

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"romm-sync/internal/config"
)

func TestWebSetupServerFlows(t *testing.T) {
	// Mock RomM server
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/heartbeat", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"SYSTEM": map[string]string{"VERSION": "5.5.2"}})
	})
	mux.HandleFunc("POST /api/token", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]string{"access_token": "tok-from-pass"})
	})
	mux.HandleFunc("GET /api/platforms", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok-raw" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode([]map[string]any{{"id": 1, "slug": "gba"}})
	})
	mux.HandleFunc("POST /api/devices", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]string{"device_id": "dev-77"})
	})
	mux.HandleFunc("GET /api/users/me", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"id": 1, "username": "player1"})
	})
	mockRomM := httptest.NewServer(mux)
	defer mockRomM.Close()

	cfg := config.Default(t.TempDir())
	savedCh := make(chan SavedResult, 2)
	srv, err := startWithAddr(cfg, "127.0.0.1:0", nil, func(res SavedResult) {
		savedCh <- res
	})
	if err != nil {
		t.Fatalf("startWithAddr: %v", err)
	}
	defer srv.Stop()

	base := "http://" + srv.listener.Addr().String()

	// 1. Missing token must return 403
	resp, err := http.Get(base + "/")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 without token, got %d", resp.StatusCode)
	}

	// 2. GET / with token serves HTML setup page
	resp, err = http.Get(base + "/?t=" + srv.Token())
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	_, _ = buf.ReadFrom(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(buf.String(), "RomM-Sync Setup") {
		t.Fatalf("unexpected setup page status=%d len=%d", resp.StatusCode, buf.Len())
	}

	// 3. POST /api/test
	testBody, _ := json.Marshal(map[string]any{"server_url": mockRomM.URL})
	resp, err = http.Post(base+"/api/test?t="+srv.Token(), "application/json", bytes.NewReader(testBody))
	if err != nil {
		t.Fatal(err)
	}
	var testRes map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&testRes)
	_ = resp.Body.Close()
	if testRes["ok"] != true || testRes["version"] != "5.5.2" {
		t.Fatalf("unexpected /api/test result: %+v", testRes)
	}

	// 4. POST /api/save with password auth
	saveBody, _ := json.Marshal(map[string]any{
		"server_url": mockRomM.URL, "device_name": "ROCKNIX Handheld",
		"auth_method": "password", "username": "player1", "password": "secret",
		"auto_sync_on_startup": true, "auto_sync_on_reconnect": true,
		"auto_sync_on_play": true, "sync_states": true,
	})
	resp, err = http.Post(base+"/api/save?t="+srv.Token(), "application/json", bytes.NewReader(saveBody))
	if err != nil {
		t.Fatal(err)
	}
	var saveRes map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&saveRes)
	_ = resp.Body.Close()
	if saveRes["ok"] != true || saveRes["device_id"] != "dev-77" {
		t.Fatalf("unexpected /api/save password result: %+v", saveRes)
	}
	select {
	case got := <-savedCh:
		if got.Token != "tok-from-pass" || got.DeviceID != "dev-77" || got.Username != "player1" {
			t.Fatalf("unexpected SavedResult: %+v", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for onSaved callback")
	}

	// 5. POST /api/save with raw token auth
	saveTokBody, _ := json.Marshal(map[string]any{
		"server_url": mockRomM.URL, "device_name": "ROCKNIX Handheld",
		"auth_method": "token", "token": "tok-raw",
		"auto_sync_on_startup": true, "sync_states": true,
	})
	resp, err = http.Post(base+"/api/save?t="+srv.Token(), "application/json", bytes.NewReader(saveTokBody))
	if err != nil {
		t.Fatal(err)
	}
	var saveTokRes map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&saveTokRes)
	_ = resp.Body.Close()
	if saveTokRes["ok"] != true {
		t.Fatalf("unexpected /api/save token result: %+v", saveTokRes)
	}
	select {
	case got := <-savedCh:
		if got.Token != "tok-raw" || got.AuthType != "bearer" {
			t.Fatalf("unexpected token SavedResult: %+v", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for token onSaved callback")
	}
}
