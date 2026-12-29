package romm

import (
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestRomMClientEndpoints(t *testing.T) {
	pollCalls := 0
	var lastStateMethod, lastStateCore, lastStateFile string
	var gotScreenshot bool
	mux := http.NewServeMux()

	mux.HandleFunc("GET /api/heartbeat", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"SYSTEM": map[string]string{"VERSION": "5.5.2"}})
	})
	mux.HandleFunc("POST /api/auth/device/init", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(DeviceAuthInitResponse{
			DeviceCode:               "devcode-xyz",
			UserCode:                 "ABCD-1234",
			VerificationPath:         "/pair/device",
			VerificationPathComplete: "/pair/device?user_code=ABCD-1234",
			ExpiresIn:                600,
			Interval:                 1,
		})
	})
	mux.HandleFunc("POST /api/auth/device/token", func(w http.ResponseWriter, r *http.Request) {
		pollCalls++
		if pollCalls == 1 {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{"detail": "authorization_pending"})
			return
		}
		_ = json.NewEncoder(w).Encode(DeviceAuthTokenResponse{
			AccessToken: "tok-secret",
			DeviceID:    "device-99",
			Scopes:      DeviceAuthScopes,
		})
	})
	mux.HandleFunc("GET /api/platforms", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok-secret" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode([]Platform{{ID: 1, Slug: "gba", FSSlug: "gba", Name: "GBA", RomCount: 1}})
	})
	mux.HandleFunc("GET /api/roms", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(PaginatedRoms{
			Items: []Rom{{ID: 10, PlatformID: 1, PlatformSlug: "gba", Name: "Emerald", FSName: "Emerald.gba", FSNameNoExt: "Emerald", FSSizeBytes: 8}},
			Total: 1, Limit: 200, Offset: 0,
		})
	})
	mux.HandleFunc("GET /api/roms/10/content/Emerald.gba", func(w http.ResponseWriter, r *http.Request) {
		if rng := r.Header.Get("Range"); rng == "bytes=3-" {
			w.Header().Set("Content-Range", "bytes 3-7/8")
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write([]byte("45678"))
			return
		}
		_, _ = w.Write([]byte("12345678"))
	})
	mux.HandleFunc("POST /api/sync/negotiate", func(w http.ResponseWriter, r *http.Request) {
		var raw map[string]any
		if err := json.NewDecoder(r.Body).Decode(&raw); err != nil {
			t.Fatalf("decode negotiate body: %v", err)
		}
		if _, ok := raw["saves"].([]any); !ok {
			t.Fatalf("expected saves to be a JSON array, got %#v", raw["saves"])
		}
		_ = json.NewEncoder(w).Encode(SyncNegotiateResponse{
			SessionID: 55,
			Operations: []SyncOperation{
				{Action: "upload", RomID: 10, FileName: "Emerald.srm", Reason: "new"},
			},
			TotalUpload: 1,
		})
	})
	mux.HandleFunc("POST /api/saves", func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Fatalf("parse save multipart: %v", err)
		}
		f, hdr, err := r.FormFile("saveFile")
		if err != nil {
			t.Fatalf("missing saveFile: %v", err)
		}
		_ = f.Close()
		_ = json.NewEncoder(w).Encode(SaveSchema{ID: 7, RomID: 10, FileName: hdr.Filename, ContentHash: "abc"})
	})
	mux.HandleFunc("POST /api/states", func(w http.ResponseWriter, r *http.Request) {
		lastStateMethod = r.Method
		lastStateCore = r.URL.Query().Get("core")
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Fatalf("parse state multipart: %v", err)
		}
		f, hdr, err := r.FormFile("stateFile")
		if err != nil {
			t.Fatalf("missing stateFile: %v", err)
		}
		_, _ = io.ReadAll(f)
		_ = f.Close()
		lastStateFile = hdr.Filename
		if sf, _, err := r.FormFile("screenshotFile"); err == nil {
			gotScreenshot = true
			_ = sf.Close()
		}
		core := lastStateCore
		_ = json.NewEncoder(w).Encode(StateSchema{ID: 91, RomID: 10, FileName: hdr.Filename, Core: &core, ContentHash: "sthash"})
	})
	mux.HandleFunc("PUT /api/states/91", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusConflict)
		_ = json.NewEncoder(w).Encode(map[string]string{"detail": "The state belongs to a sync channel."})
	})

	srv := httptest.NewServer(mux)
	defer srv.Close()

	c := NewClient(srv.URL, false)
	ctx := context.Background()

	ver, err := c.Heartbeat(ctx)
	if err != nil || ver != "5.5.2" {
		t.Fatalf("Heartbeat: ver=%q err=%v", ver, err)
	}

	initResp, err := c.InitDeviceAuth(ctx, DeviceAuthInitRequest{ClientDeviceIdentifier: "u1", Name: "Handheld B", Client: "romm-rocknix"})
	if err != nil || initResp.UserCode != "ABCD-1234" {
		t.Fatalf("InitDeviceAuth: %+v err=%v", initResp, err)
	}

	_, state, err := c.PollDeviceToken(ctx, initResp.DeviceCode)
	if err != nil || state != PollPending {
		t.Fatalf("expected PollPending, got state=%v err=%v", state, err)
	}
	tok, state, err := c.PollDeviceToken(ctx, initResp.DeviceCode)
	if err != nil || state != PollSuccess || tok.AccessToken != "tok-secret" {
		t.Fatalf("expected PollSuccess, got tok=%+v state=%v err=%v", tok, state, err)
	}
	c.SetBearerToken(tok.AccessToken)

	plats, err := c.GetPlatforms(ctx)
	if err != nil || len(plats) != 1 {
		t.Fatalf("GetPlatforms: %+v err=%v", plats, err)
	}
	roms, err := c.GetAllPlatformRoms(ctx, 1)
	if err != nil || len(roms) != 1 {
		t.Fatalf("GetAllPlatformRoms: %+v err=%v", roms, err)
	}

	// Resume download test
	tmp := t.TempDir()
	dest := filepath.Join(tmp, "Emerald.gba")
	if err := os.WriteFile(dest+".part", []byte("123"), 0o644); err != nil {
		t.Fatal(err)
	}
	n, err := c.DownloadRom(ctx, 10, "Emerald.gba", nil, dest, nil)
	if err != nil || n != 8 {
		t.Fatalf("DownloadRom resume: n=%d err=%v", n, err)
	}
	got, _ := os.ReadFile(dest)
	if string(got) != "12345678" {
		t.Fatalf("expected resumed content 12345678, got %q", string(got))
	}

	// Save sync negotiate + upload
	neg, err := c.NegotiateSync(ctx, SyncNegotiatePayload{DeviceID: "device-99", RomIDs: []int{10}})
	if err != nil || neg.SessionID != 55 || len(neg.Operations) != 1 {
		t.Fatalf("NegotiateSync: %+v err=%v", neg, err)
	}
	saveFile := filepath.Join(tmp, "Emerald.srm")
	_ = os.WriteFile(saveFile, []byte("SAVEDATA"), 0o644)
	sv, err := c.UploadSave(ctx, UploadSaveParams{RomID: 10, FilePath: saveFile, Emulator: "retroarch", Core: "mgba", Slot: "autosave", DeviceID: "device-99"})
	if err != nil || sv.ID != 7 {
		t.Fatalf("UploadSave: %+v err=%v", sv, err)
	}

	// State upload with screenshot
	stateFile := filepath.Join(tmp, "Emerald.state.auto")
	thumbFile := stateFile + ".png"
	_ = os.WriteFile(stateFile, []byte("STATEDATA"), 0o644)
	_ = os.WriteFile(thumbFile, []byte("PNG"), 0o644)
	st, err := c.UploadState(ctx, UploadStateParams{
		RomID: 10, StatePath: stateFile, ScreenshotPath: thumbFile,
		Emulator: "retroarch", Core: "mgba", DeviceID: "device-99",
	})
	if err != nil || st.ID != 91 {
		t.Fatalf("UploadState: %+v err=%v", st, err)
	}
	if lastStateMethod != "POST" || lastStateCore != "mgba" || lastStateFile != "Emerald.state.auto" || !gotScreenshot {
		t.Fatalf("unexpected state upload: method=%s core=%s file=%s shot=%v", lastStateMethod, lastStateCore, lastStateFile, gotScreenshot)
	}

	// PUT 409 conflict classification
	_, err = c.UpdateState(ctx, 91, "device-99", stateFile, "")
	if !IsConflict(err) || IsNetworkError(err) || !strings.Contains(err.Error(), "sync channel") {
		t.Fatalf("expected conflict error, got: %v", err)
	}
}

func TestAuthAutoRefreshOn401(t *testing.T) {
	mux := http.NewServeMux()
	requireFresh := func(w http.ResponseWriter, r *http.Request) bool {
		if r.Header.Get("User-Agent") != DefaultUserAgent {
			t.Errorf("expected User-Agent %q, got %q", DefaultUserAgent, r.Header.Get("User-Agent"))
		}
		if r.Header.Get("Authorization") != "Bearer fresh" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"detail":"token expired"}`))
			return false
		}
		return true
	}

	mux.HandleFunc("GET /api/platforms", func(w http.ResponseWriter, r *http.Request) {
		if !requireFresh(w, r) {
			return
		}
		_ = json.NewEncoder(w).Encode([]Platform{{ID: 1, Slug: "gba"}})
	})
	mux.HandleFunc("GET /api/roms", func(w http.ResponseWriter, r *http.Request) {
		if !requireFresh(w, r) {
			return
		}
		_ = json.NewEncoder(w).Encode(PaginatedRoms{Items: []Rom{{ID: 10, Name: "Emerald"}}, Total: 1})
	})
	mux.HandleFunc("POST /api/saves", func(w http.ResponseWriter, r *http.Request) {
		if !requireFresh(w, r) {
			return
		}
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Fatalf("parse save multipart: %v", err)
		}
		f, hdr, err := r.FormFile("saveFile")
		if err != nil {
			t.Fatalf("missing saveFile: %v", err)
		}
		data, _ := io.ReadAll(f)
		_ = f.Close()
		if string(data) != "SAVEDATA" {
			t.Fatalf("unexpected save content after retry: %q", string(data))
		}
		_ = json.NewEncoder(w).Encode(SaveSchema{ID: 7, RomID: 10, FileName: hdr.Filename})
	})
	mux.HandleFunc("POST /api/states", func(w http.ResponseWriter, r *http.Request) {
		if !requireFresh(w, r) {
			return
		}
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Fatalf("parse state multipart: %v", err)
		}
		f, hdr, err := r.FormFile("stateFile")
		if err != nil {
			t.Fatalf("missing stateFile: %v", err)
		}
		data, _ := io.ReadAll(f)
		_ = f.Close()
		if string(data) != "STATEDATA" {
			t.Fatalf("unexpected state content after retry: %q", string(data))
		}
		_ = json.NewEncoder(w).Encode(StateSchema{ID: 91, RomID: 10, FileName: hdr.Filename})
	})
	mux.HandleFunc("GET /api/saves/7/content", func(w http.ResponseWriter, r *http.Request) {
		if !requireFresh(w, r) {
			return
		}
		_, _ = w.Write([]byte("SAVEDATA"))
	})

	srv := httptest.NewServer(mux)
	defer srv.Close()

	tmp := t.TempDir()
	saveFile := filepath.Join(tmp, "Emerald.srm")
	stateFile := filepath.Join(tmp, "Emerald.state.auto")
	_ = os.WriteFile(saveFile, []byte("SAVEDATA"), 0o644)
	_ = os.WriteFile(stateFile, []byte("STATEDATA"), 0o644)

	ctx := context.Background()
	cases := []struct {
		name string
		fn   func(c *Client) error
	}{
		{"GetPlatforms", func(c *Client) error { _, err := c.GetPlatforms(ctx); return err }},
		{"GetRoms", func(c *Client) error { _, err := c.GetRoms(ctx, 1, 50, 0, ""); return err }},
		{"UploadSave", func(c *Client) error {
			_, err := c.UploadSave(ctx, UploadSaveParams{RomID: 10, FilePath: saveFile})
			return err
		}},
		{"UploadState", func(c *Client) error {
			_, err := c.UploadState(ctx, UploadStateParams{RomID: 10, StatePath: stateFile})
			return err
		}},
		{"DownloadSave", func(c *Client) error {
			_, err := c.DownloadSave(ctx, 7, "dev-1", "mgba", filepath.Join(tmp, "dl.srm"))
			return err
		}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var refreshes atomic.Int32
			c := NewClient(srv.URL, false)
			c.SetBearerToken("expired")
			c.SetAuthRefresher(func(ctx context.Context) error {
				refreshes.Add(1)
				c.SetBearerToken("fresh")
				return nil
			})
			if err := tc.fn(c); err != nil {
				t.Fatalf("%s failed: %v", tc.name, err)
			}
			if got := refreshes.Load(); got != 1 {
				t.Fatalf("%s expected 1 auth refresh, got %d", tc.name, got)
			}
		})
	}
}

func TestResolveURLAndDownloadCoverWithSpaces(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 1, 1))
	img.Set(0, 0, color.RGBA{255, 0, 0, 255})
	var pngBuf strings.Builder
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatal(err)
	}
	validPNG := []byte(pngBuf.String())

	mux := http.NewServeMux()
	mux.HandleFunc("GET /assets/romm/resources/roms/1/2/cover/big.png", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") != DefaultUserAgent {
			t.Errorf("expected User-Agent %q, got %q", DefaultUserAgent, r.Header.Get("User-Agent"))
		}
		if r.URL.RawQuery != "ts=2026-02-13%2006:38:17" {
			t.Errorf("expected encoded query, got %q", r.URL.RawQuery)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if r.Header.Get("Authorization") != "" {
			// Simulate static endpoint rejecting stale Authorization header.
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(validPNG)
	})
	mux.HandleFunc("GET /assets/bad.png", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("<html>error</html>"))
	})

	srv := httptest.NewServer(mux)
	defer srv.Close()

	c := NewClient(srv.URL, false)
	c.SetBearerToken("stale-token")

	raw := "/assets/romm/resources/roms/1/2/cover/big.png?ts=2026-02-13 06:38:17"
	resolved := c.ResolveURL(raw)
	want := srv.URL + "/assets/romm/resources/roms/1/2/cover/big.png?ts=2026-02-13%2006:38:17"
	if resolved != want {
		t.Fatalf("ResolveURL mismatch:\n got: %s\nwant: %s", resolved, want)
	}

	tmp := t.TempDir()
	goodDest := filepath.Join(tmp, "good.png")
	if err := c.DownloadCover(context.Background(), raw, goodDest); err != nil {
		t.Fatalf("DownloadCover valid png failed: %v", err)
	}
	fi, err := os.Stat(goodDest)
	if err != nil || fi.Size() != int64(len(validPNG)) {
		t.Fatalf("unexpected downloaded cover: size=%v err=%v", fi, err)
	}

	badDest := filepath.Join(tmp, "bad.png")
	if err := c.DownloadCover(context.Background(), "/assets/bad.png", badDest); err == nil {
		t.Fatalf("expected error for non-image HTML cover body")
	}
	if _, err := os.Stat(badDest); !os.IsNotExist(err) {
		t.Fatalf("expected invalid cover file to be removed, stat err=%v", err)
	}
}

func TestDeleteSaveAndStateWithFallback(t *testing.T) {
	t.Run("RomM 5.x POST delete", func(t *testing.T) {
		var gotSaveIDs, gotStateIDs []int
		mux := http.NewServeMux()
		mux.HandleFunc("POST /api/saves/delete", func(w http.ResponseWriter, r *http.Request) {
			var body struct {
				Saves []int `json:"saves"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			gotSaveIDs = body.Saves
			_ = json.NewEncoder(w).Encode(body.Saves)
		})
		mux.HandleFunc("POST /api/states/delete", func(w http.ResponseWriter, r *http.Request) {
			var body struct {
				States []int `json:"states"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			gotStateIDs = body.States
			_ = json.NewEncoder(w).Encode(body.States)
		})
		srv := httptest.NewServer(mux)
		defer srv.Close()

		c := NewClient(srv.URL, false)
		if err := c.DeleteSave(context.Background(), 42); err != nil {
			t.Fatalf("DeleteSave: %v", err)
		}
		if err := c.DeleteState(context.Background(), 99); err != nil {
			t.Fatalf("DeleteState: %v", err)
		}
		if len(gotSaveIDs) != 1 || gotSaveIDs[0] != 42 {
			t.Fatalf("expected saves=[42], got %v", gotSaveIDs)
		}
		if len(gotStateIDs) != 1 || gotStateIDs[0] != 99 {
			t.Fatalf("expected states=[99], got %v", gotStateIDs)
		}
	})

	t.Run("Older RomM DELETE fallback on 404", func(t *testing.T) {
		var deletedSave, deletedState bool
		mux := http.NewServeMux()
		mux.HandleFunc("POST /api/saves/delete", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNotFound)
		})
		mux.HandleFunc("DELETE /api/saves/42", func(w http.ResponseWriter, r *http.Request) {
			deletedSave = true
			w.WriteHeader(http.StatusNoContent)
		})
		mux.HandleFunc("POST /api/states/delete", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusMethodNotAllowed)
		})
		mux.HandleFunc("DELETE /api/states/99", func(w http.ResponseWriter, r *http.Request) {
			deletedState = true
			w.WriteHeader(http.StatusNoContent)
		})
		srv := httptest.NewServer(mux)
		defer srv.Close()

		c := NewClient(srv.URL, false)
		if err := c.DeleteSave(context.Background(), 42); err != nil {
			t.Fatalf("DeleteSave fallback: %v", err)
		}
		if err := c.DeleteState(context.Background(), 99); err != nil {
			t.Fatalf("DeleteState fallback: %v", err)
		}
		if !deletedSave || !deletedState {
			t.Fatalf("expected both DELETE fallbacks hit: save=%v state=%v", deletedSave, deletedState)
		}
	})
}

func TestRecentPlayAndDevicesEndpoints(t *testing.T) {
	var postedCount int
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/play-sessions", func(w http.ResponseWriter, r *http.Request) {
		romID := 10
		devID := "dev-2"
		_ = json.NewEncoder(w).Encode(map[string]any{
			"items": []PlaySessionSchema{{ID: 1, RomID: &romID, DeviceID: &devID, DurationMS: 60000}},
		})
	})
	mux.HandleFunc("POST /api/play-sessions", func(w http.ResponseWriter, r *http.Request) {
		var p PlaySessionIngestPayload
		_ = json.NewDecoder(r.Body).Decode(&p)
		postedCount = len(p.Sessions)
		w.WriteHeader(http.StatusCreated)
	})
	mux.HandleFunc("GET /api/devices", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]DeviceSchema{{DeviceID: "dev-2", Name: "Handheld A"}})
	})
	mux.HandleFunc("GET /api/saves", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]SaveSchema{{ID: 5, RomID: 10, FileName: "Emerald.srm"}})
	})
	mux.HandleFunc("GET /api/states", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]StateSchema{{ID: 6, RomID: 10, FileName: "Emerald.state.auto"}})
	})

	srv := httptest.NewServer(mux)
	defer srv.Close()

	c := NewClient(srv.URL, false)
	ctx := context.Background()
	sessions, err := c.GetPlaySessions(ctx, 20)
	if err != nil || len(sessions) != 1 || *sessions[0].RomID != 10 {
		t.Fatalf("GetPlaySessions: %+v err=%v", sessions, err)
	}
	if err := c.PostPlaySessions(ctx, PlaySessionIngestPayload{
		DeviceID: "dev-1",
		Sessions: []PlaySessionEntry{{RomID: 10, StartTime: "2026-12-27T00:00:00Z", EndTime: "2026-12-27T00:01:00Z", DurationMS: 60000}},
	}); err != nil || postedCount != 1 {
		t.Fatalf("PostPlaySessions: count=%d err=%v", postedCount, err)
	}
	devs, err := c.ListDevices(ctx)
	if err != nil || len(devs) != 1 || devs[0].Name != "Handheld A" {
		t.Fatalf("ListDevices: %+v err=%v", devs, err)
	}
	saves, err := c.ListAllSaves(ctx)
	if err != nil || len(saves) != 1 {
		t.Fatalf("ListAllSaves: %+v err=%v", saves, err)
	}
	states, err := c.ListAllStates(ctx)
	if err != nil || len(states) != 1 {
		t.Fatalf("ListAllStates: %+v err=%v", states, err)
	}
}

func TestFirmwareUploadDeleteAndTimestamps(t *testing.T) {
	var deletedIDs []int
	var deletedFS []int
	mux := http.NewServeMux()
	mux.HandleFunc("/api/firmware", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{
					"id":              7,
					"platform_id":     3,
					"file_name":       "gba_bios.bin",
					"file_size_bytes": 16384,
					"crc_hash":        "B6FA50C5",
					"md5_hash":        "a860e8c0b6d573d191e4ec7db1b1e4f6",
					"is_verified":     true,
					"created_at":      "2026-12-20T10:00:00Z",
					"updated_at":      "2026-12-26T15:30:00Z",
				},
			})
		case http.MethodPost:
			if r.URL.Query().Get("platform_id") != "3" {
				t.Fatalf("expected platform_id=3, got %q", r.URL.Query().Get("platform_id"))
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"uploaded": []map[string]any{
					{
						"id":              9,
						"platform_id":     3,
						"file_name":       "gba_bios.bin",
						"file_size_bytes": 5,
					},
				},
			})
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	})
	mux.HandleFunc("/api/firmware/delete", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		var body struct {
			Firmware     []int `json:"firmware"`
			DeleteFromFS []int `json:"delete_from_fs"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode delete body: %v", err)
		}
		deletedIDs = body.Firmware
		deletedFS = body.DeleteFromFS
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "ok"})
	})

	srv := httptest.NewServer(mux)
	defer srv.Close()
	c := NewClient(srv.URL, false)
	c.SetBearerToken("tok")
	ctx := context.Background()

	list, err := c.GetFirmware(ctx, 0)
	if err != nil || len(list) != 1 {
		t.Fatalf("GetFirmware: %+v err=%v", list, err)
	}
	if list[0].UpdatedAt.IsZero() || list[0].CreatedAt.IsZero() {
		t.Fatalf("expected timestamps parsed, got created=%v updated=%v", list[0].CreatedAt, list[0].UpdatedAt)
	}
	if !list[0].IsVerified || list[0].CRCHash != "B6FA50C5" {
		t.Fatalf("unexpected firmware metadata: %+v", list[0])
	}

	tmp := filepath.Join(t.TempDir(), "gba_bios.bin")
	if err := os.WriteFile(tmp, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	uploaded, err := c.UploadFirmware(ctx, 3, tmp)
	if err != nil || len(uploaded) != 1 || uploaded[0].ID != 9 {
		t.Fatalf("UploadFirmware: %+v err=%v", uploaded, err)
	}

	if err := c.DeleteFirmware(ctx, []int{7}); err != nil {
		t.Fatalf("DeleteFirmware: %v", err)
	}
	if len(deletedIDs) != 1 || deletedIDs[0] != 7 || len(deletedFS) != 1 || deletedFS[0] != 7 {
		t.Fatalf("unexpected delete payload: fw=%v fs=%v", deletedIDs, deletedFS)
	}
}

func TestSaveScreenshotUploadAndDownload(t *testing.T) {
	var gotShotName string
	pngBytes := []byte("\x89PNG\r\n\x1a\nFAKEPNG")
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/saves", func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Fatalf("ParseMultipartForm: %v", err)
		}
		_, hdr, err := r.FormFile("screenshotFile")
		if err != nil {
			t.Fatalf("expected screenshotFile in multipart upload: %v", err)
		}
		gotShotName = hdr.Filename
		_ = json.NewEncoder(w).Encode(SaveSchema{
			ID:       55,
			RomID:    44,
			FileName: "Game.srm",
			Screenshot: &AssetScreenshot{
				ID:            157,
				FileName:      "Game.png",
				FileSizeBytes: int64(len(pngBytes)),
				DownloadPath:  "/api/screenshots/157/content",
			},
		})
	})
	mux.HandleFunc("GET /api/screenshots/157/content", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(pngBytes)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	tmp := t.TempDir()
	srm := filepath.Join(tmp, "Game.srm")
	shot := filepath.Join(tmp, "Game.state.auto.png")
	_ = os.WriteFile(srm, []byte("SRM"), 0o644)
	_ = os.WriteFile(shot, pngBytes, 0o644)

	c := NewClient(srv.URL, false)
	saved, err := c.UploadSave(context.Background(), UploadSaveParams{
		RomID: 44, FilePath: srm, FileName: "Game.srm", ScreenshotPath: shot,
	})
	if err != nil {
		t.Fatalf("UploadSave: %v", err)
	}
	if gotShotName != "Game.srm.png" {
		t.Fatalf("expected screenshotFile named Game.srm.png, got %q", gotShotName)
	}
	dest := filepath.Join(tmp, "dl.png")
	if err := c.DownloadSaveScreenshot(context.Background(), *saved, dest); err != nil {
		t.Fatalf("DownloadSaveScreenshot: %v", err)
	}
	got, _ := os.ReadFile(dest)
	if string(got) != string(pngBytes) {
		t.Fatalf("unexpected downloaded screenshot bytes: %q", string(got))
	}
}

func TestSaveAndStateScreenshotFollowupOnRenamedServerFile(t *testing.T) {
	pngBytes := []byte("\x89PNG\r\n\x1a\nFRESH_SHOT")
	var savePutShot, statePutShot, stateDirectShot string
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/saves", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(SaveSchema{ID: 70, RomID: 10, FileName: "Game [2026-12-27_20-00-00].srm"})
	})
	mux.HandleFunc("PUT /api/saves/70", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseMultipartForm(1 << 20)
		if _, hdr, err := r.FormFile("screenshotFile"); err == nil {
			savePutShot = hdr.Filename
		}
		_ = json.NewEncoder(w).Encode(SaveSchema{ID: 70, RomID: 10, FileName: "Game [2026-12-27_20-00-00].srm"})
	})
	mux.HandleFunc("PUT /api/states/80", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseMultipartForm(1 << 20)
		if _, hdr, err := r.FormFile("screenshotFile"); err == nil {
			stateDirectShot = hdr.Filename
		}
		_ = json.NewEncoder(w).Encode(StateSchema{ID: 80, RomID: 10, FileName: "Game [2026-12-27_20-00-00].state"})
	})
	mux.HandleFunc("PUT /api/states/81", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseMultipartForm(1 << 20)
		if _, hdr, err := r.FormFile("screenshotFile"); err == nil {
			statePutShot = hdr.Filename
		}
		_ = json.NewEncoder(w).Encode(StateSchema{ID: 81, RomID: 10, FileName: "Game_renamed.state"})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	tmp := t.TempDir()
	srm := filepath.Join(tmp, "Game.srm")
	st := filepath.Join(tmp, "Game.state")
	shot := filepath.Join(tmp, "Game.state.png")
	_ = os.WriteFile(srm, []byte("SRM"), 0o644)
	_ = os.WriteFile(st, []byte("STATE"), 0o644)
	_ = os.WriteFile(shot, pngBytes, 0o644)

	c := NewClient(srv.URL, false)
	ctx := context.Background()
	if _, err := c.UploadSave(ctx, UploadSaveParams{RomID: 10, FilePath: srm, FileName: "Game.srm", ScreenshotPath: shot}); err != nil {
		t.Fatalf("UploadSave: %v", err)
	}
	if savePutShot != "Game [2026-12-27_20-00-00].srm.png" {
		t.Fatalf("expected save screenshot follow-up named after server filename, got %q", savePutShot)
	}
	if _, err := c.UpdateStateWithFileName(ctx, 80, "dev-1", st, "Game [2026-12-27_20-00-00].state", shot); err != nil {
		t.Fatalf("UpdateStateWithFileName: %v", err)
	}
	if stateDirectShot != "Game [2026-12-27_20-00-00].state.png" {
		t.Fatalf("expected state screenshot named after server filename, got %q", stateDirectShot)
	}
	if _, err := c.UpdateState(ctx, 81, "dev-1", st, shot); err != nil {
		t.Fatalf("UpdateState: %v", err)
	}
	if statePutShot != "Game_renamed.state.png" {
		t.Fatalf("expected state screenshot follow-up named Game_renamed.state.png, got %q", statePutShot)
	}
}

func TestHeartbeatRetriesAfterBrokenConnection(t *testing.T) {
	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := attempts.Add(1)
		if n == 1 {
			// Simulate stale socket / proxy reset on first probe.
			hj, ok := w.(http.Hijacker)
			if !ok {
				t.Fatalf("server does not support hijack")
			}
			conn, _, err := hj.Hijack()
			if err != nil {
				t.Fatalf("hijack: %v", err)
			}
			_ = conn.Close()
			return
		}
		_, _ = w.Write([]byte(`{"SYSTEM":{"VERSION":"5.5.2"}}`))
	}))
	defer srv.Close()

	c := NewClient(srv.URL, false)
	ver, err := c.Heartbeat(context.Background())
	if err != nil {
		t.Fatalf("expected retry to succeed, got err=%v", err)
	}
	if ver != "5.5.2" {
		t.Fatalf("version = %q, want 5.5.2", ver)
	}
	if attempts.Load() != 2 {
		t.Fatalf("attempts = %d, want 2", attempts.Load())
	}
}
