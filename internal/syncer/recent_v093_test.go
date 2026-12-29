package syncer

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"romm-sync/internal/config"
	"romm-sync/internal/romm"
	"romm-sync/internal/store"
)

func TestBuildRecentGamesPlaySessionWinsOverOlderOrEqualSave(t *testing.T) {
	now := time.Date(2026, 12, 30, 0, 5, 0, 0, time.UTC)
	older := now.Add(-10 * time.Minute)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/devices":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"device_id": "dev-sp", "name": "RG35XX SP", "platform": "linux"},
				{"device_id": "dev-tab", "name": "Galaxy Tab", "platform": "android"},
			})
		case "/api/play-sessions":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"id": 1, "rom_id": 414, "device_id": "dev-tab", "start_time": now.Format(time.RFC3339), "end_time": now.Format(time.RFC3339), "duration_ms": 1000},
			})
		case "/api/saves":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"id": 2, "rom_id": 414, "origin_device_id": "dev-sp", "updated_at": now.Format(time.RFC3339), "file_name": "re3.srm"},
			})
		case "/api/states":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"id": 3, "rom_id": 414, "origin_device_id": "dev-sp", "updated_at": older.Format(time.RFC3339), "file_name": "re3.state"},
			})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{})
		}
	}))
	defer srv.Close()

	tmp := t.TempDir()
	cfg := config.Default(tmp)
	cfg.DeviceID = "dev-phone"
	cfg.DeviceName = "Phone"
	st, err := store.Open(cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	_ = st.UpsertRoms([]store.Rom{{ID: 414, PlatformID: 1, PlatformSlug: "psx", Name: "Resident Evil 3"}})

	mgr := NewManager(cfg, romm.NewClient(srv.URL, false), st)
	recent, err := mgr.BuildRecentGames(context.Background(), true, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(recent) != 1 {
		t.Fatalf("expected 1 recent entry, got %d", len(recent))
	}
	if recent[0].SourceDeviceID != "dev-tab" {
		t.Fatalf("expected latest play-session device dev-tab to win on equal timestamp, got %q (%q)", recent[0].SourceDeviceID, recent[0].SourceDevice)
	}
}
