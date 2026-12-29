package romm

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestGetPlaySessionsDecodesNaiveAndRFC3339Timestamps(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[
			{
				"id": 1,
				"rom_id": 323,
				"device_id": "dev-s26",
				"save_slot": "autosave",
				"start_time": "2026-12-28T03:12:00",
				"end_time": "2026-12-28T03:12:05.123456",
				"created_at": "2026-12-28T03:12:06Z",
				"duration_ms": 5123
			},
			{
				"id": 2,
				"rom_id": 41,
				"device_id": "dev-handheld-a",
				"start_time": "2026-12-28 04:00:00",
				"end_time": "",
				"created_at": "2026-12-28T04:00:01Z"
			}
		]`))
	}))
	defer srv.Close()

	c := NewClient(srv.URL, false)
	sessions, err := c.GetPlaySessions(context.Background(), 10)
	if err != nil {
		t.Fatalf("GetPlaySessions failed: %v", err)
	}
	if len(sessions) != 2 {
		t.Fatalf("expected 2 sessions, got %d", len(sessions))
	}
	wantStart := time.Date(2026, 12, 28, 3, 12, 0, 0, time.UTC)
	if !sessions[0].StartTime.Equal(wantStart) {
		t.Fatalf("session[0].StartTime = %v, want %v", sessions[0].StartTime, wantStart)
	}
	wantEnd := time.Date(2026, 12, 28, 3, 12, 5, 123456000, time.UTC)
	if !sessions[0].EndTime.Equal(wantEnd) {
		t.Fatalf("session[0].EndTime = %v, want %v", sessions[0].EndTime, wantEnd)
	}
	if !sessions[1].EndTime.IsZero() {
		t.Fatalf("expected empty end_time to decode as zero time, got %v", sessions[1].EndTime)
	}
	wantStart2 := time.Date(2026, 12, 28, 4, 0, 0, 0, time.UTC)
	if !sessions[1].StartTime.Equal(wantStart2) {
		t.Fatalf("session[1].StartTime = %v, want %v", sessions[1].StartTime, wantStart2)
	}
}
