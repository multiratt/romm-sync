package romm

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

type SaveSchema struct {
	ID             int       `json:"id"`
	RomID          int       `json:"rom_id"`
	UserID         int       `json:"user_id"`
	FileName       string    `json:"file_name"`
	FileNameNoExt  string    `json:"file_name_no_ext"`
	FileExtension  string    `json:"file_extension"`
	FileSizeBytes  int64     `json:"file_size_bytes"`
	DownloadPath   string    `json:"download_path"`
	ContentHash    string    `json:"content_hash"`
	Emulator       string    `json:"emulator"`
	Slot           *string   `json:"slot"`
	Labels         []string         `json:"labels,omitempty"`
	OriginDeviceID *string          `json:"origin_device_id"`
	Screenshot     *AssetScreenshot `json:"screenshot"`
	UpdatedAt      time.Time        `json:"updated_at"`
	CreatedAt      time.Time `json:"created_at"`
}

func (s SaveSchema) SlotName() string {
	if s.Slot == nil {
		return ""
	}
	return *s.Slot
}

type ClientSaveState struct {
	RomID         int       `json:"rom_id"`
	FileName      string    `json:"file_name"`
	Slot          string    `json:"slot,omitempty"`
	Emulator      string    `json:"emulator,omitempty"`
	ContentHash   string    `json:"content_hash,omitempty"`
	UpdatedAt     time.Time `json:"updated_at"`
	FileSizeBytes int64     `json:"file_size_bytes"`
}

type SyncNegotiatePayload struct {
	DeviceID  string            `json:"device_id,omitempty"`
	Saves     []ClientSaveState `json:"saves"`
	RomIDs    []int             `json:"rom_ids,omitempty"`
	Emulators []string          `json:"emulators,omitempty"`
}

type SyncOperation struct {
	Action            string     `json:"action"` // upload | download | conflict | no_op
	RomID             int        `json:"rom_id"`
	SaveID            *int       `json:"save_id"`
	FileName          string     `json:"file_name"`
	Slot              *string    `json:"slot,omitempty"`
	Emulator          string     `json:"emulator,omitempty"`
	Reason            string     `json:"reason"`
	ServerUpdatedAt   *time.Time `json:"server_updated_at,omitempty"`
	ServerContentHash *string    `json:"server_content_hash,omitempty"`
}

type SyncNegotiateResponse struct {
	SessionID     int             `json:"session_id"`
	Operations    []SyncOperation `json:"operations"`
	TotalUpload   int             `json:"total_upload"`
	TotalDownload int             `json:"total_download"`
	TotalConflict int             `json:"total_conflict"`
	TotalNoOp     int             `json:"total_no_op"`
}

type UploadSaveParams struct {
	RomID           int
	FilePath        string
	FileName        string
	ScreenshotPath  string
	Emulator        string
	Core            string
	Slot            string
	DeviceID        string
	ContentHash     string
	SessionID       int
	Overwrite       bool
	AutoCleanup     bool
	AutoCleanupKeep int
}

func (c *Client) NegotiateSync(ctx context.Context, payload SyncNegotiatePayload) (*SyncNegotiateResponse, error) {
	if payload.Saves == nil {
		payload.Saves = []ClientSaveState{}
	}
	var resp SyncNegotiateResponse
	if err := c.doJSON(ctx, http.MethodPost, "/api/sync/negotiate", nil, payload, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

func (c *Client) CompleteSyncSession(ctx context.Context, sessionID, completed, failed int) error {
	if sessionID <= 0 {
		return nil
	}
	body := map[string]int{
		"operations_completed": completed,
		"operations_failed":    failed,
	}
	return c.doJSON(ctx, http.MethodPost, fmt.Sprintf("/api/sync/sessions/%d/complete", sessionID), nil, body, nil)
}

func (c *Client) ListSaves(ctx context.Context, romID int, deviceID string) ([]SaveSchema, error) {
	q := url.Values{}
	if romID > 0 {
		q.Set("rom_id", strconv.Itoa(romID))
	}
	if deviceID != "" {
		q.Set("device_id", deviceID)
	}
	var saves []SaveSchema
	if err := c.doJSON(ctx, http.MethodGet, "/api/saves", q, nil, &saves); err != nil {
		return nil, err
	}
	return saves, nil
}

func (c *Client) UploadSave(ctx context.Context, params UploadSaveParams) (*SaveSchema, error) {
	q := url.Values{}
	q.Set("rom_id", strconv.Itoa(params.RomID))
	if params.Emulator != "" {
		q.Set("emulator", params.Emulator)
	}
	if params.Core != "" {
		q.Set("core", params.Core)
	}
	if params.Slot != "" {
		q.Set("slot", params.Slot)
	}
	if params.DeviceID != "" {
		q.Set("device_id", params.DeviceID)
	}
	if params.ContentHash != "" {
		q.Set("content_hash", params.ContentHash)
	}
	if params.SessionID > 0 {
		q.Set("session_id", strconv.Itoa(params.SessionID))
	}
	if params.Overwrite {
		q.Set("overwrite", "true")
	}
	if params.AutoCleanup && params.AutoCleanupKeep > 0 {
		q.Set("autocleanup", "true")
		q.Set("autocleanup_limit", strconv.Itoa(params.AutoCleanupKeep))
	}

	fileName := params.FileName
	if fileName == "" {
		fileName = filepath.Base(params.FilePath)
	}

	var saved SaveSchema
	err := c.doWithAuthRetry(ctx, func() error {
		pr, pw := io.Pipe()
		mw := multipart.NewWriter(pw)
		contentType := mw.FormDataContentType()

		errCh := make(chan error, 1)
		go func() {
			defer close(errCh)
			f, err := os.Open(params.FilePath)
			if err != nil {
				_ = pw.CloseWithError(err)
				errCh <- err
				return
			}
			defer f.Close()
			part, err := mw.CreateFormFile("saveFile", fileName)
			if err != nil {
				_ = pw.CloseWithError(err)
				errCh <- err
				return
			}
			if _, err := io.Copy(part, f); err != nil {
				_ = pw.CloseWithError(err)
				errCh <- err
				return
			}
			if params.ScreenshotPath != "" {
				if _, err := os.Stat(params.ScreenshotPath); err == nil {
					// Match RomM's Save.screenshot binding: screenshot.file_name_no_ext == save.file_name
					shotName := fileName + ".png"
					if err := addFormFile(mw, "screenshotFile", params.ScreenshotPath, shotName); err != nil {
						_ = pw.CloseWithError(err)
						errCh <- err
						return
					}
				}
			}
			if err := mw.Close(); err != nil {
				_ = pw.CloseWithError(err)
				errCh <- err
				return
			}
			_ = pw.Close()
			errCh <- nil
		}()

		reqErr := c.doMultipart(ctx, http.MethodPost, "/api/saves", q, pr, contentType, &saved)
		_ = pr.Close()
		if writeErr := <-errCh; writeErr != nil && reqErr == nil {
			return writeErr
		}
		return reqErr
	})
	if err != nil {
		return nil, err
	}
	if params.ScreenshotPath != "" && saved.ID > 0 && saved.FileName != "" && saved.FileName != fileName {
		if _, statErr := os.Stat(params.ScreenshotPath); statErr == nil {
			if updated, sErr := c.UpdateSaveScreenshot(ctx, saved.ID, params.DeviceID, saved.FileName+".png", params.ScreenshotPath); sErr == nil && updated != nil {
				return updated, nil
			}
		}
	}
	return &saved, nil
}

// UpdateSaveScreenshot updates only the screenshot attached to a save using the exact
// server save filename stem so RomM binds it to that version.
func (c *Client) UpdateSaveScreenshot(ctx context.Context, saveID int, deviceID, screenshotFileName, screenshotPath string) (*SaveSchema, error) {
	if screenshotFileName == "" || screenshotPath == "" {
		return nil, fmt.Errorf("missing screenshot filename or path")
	}
	q := url.Values{}
	if deviceID != "" {
		q.Set("device_id", deviceID)
	}
	var out SaveSchema
	err := c.doWithAuthRetry(ctx, func() error {
		pr, pw := io.Pipe()
		mw := multipart.NewWriter(pw)
		contentType := mw.FormDataContentType()
		errCh := make(chan error, 1)
		go func() {
			defer close(errCh)
			if err := addFormFile(mw, "screenshotFile", screenshotPath, screenshotFileName); err != nil {
				_ = pw.CloseWithError(err)
				errCh <- err
				return
			}
			if err := mw.Close(); err != nil {
				_ = pw.CloseWithError(err)
				errCh <- err
				return
			}
			_ = pw.Close()
			errCh <- nil
		}()
		reqErr := c.doMultipart(ctx, http.MethodPut, fmt.Sprintf("/api/saves/%d", saveID), q, pr, contentType, &out)
		_ = pr.Close()
		if writeErr := <-errCh; writeErr != nil && reqErr == nil {
			return writeErr
		}
		return reqErr
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) DownloadSave(ctx context.Context, saveID int, deviceID, core, destPath string) (int64, error) {
	q := url.Values{}
	if deviceID != "" {
		q.Set("device_id", deviceID)
		q.Set("optimistic", "false")
	}
	if core != "" {
		q.Set("core", core)
	}
	u := fmt.Sprintf("%s/api/saves/%d/content", c.BaseURL(), saveID)
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	return c.downloadToFile(ctx, u, destPath, false, nil)
}

func (c *Client) DownloadSaveScreenshot(ctx context.Context, save SaveSchema, destPath string) error {
	if save.Screenshot == nil {
		return fmt.Errorf("save %d has no screenshot", save.ID)
	}
	dl := save.Screenshot.DownloadPath
	if dl == "" && save.Screenshot.FullPath != "" {
		dl = "/assets/romm/resources/" + save.Screenshot.FullPath
	}
	rawURL := c.ResolveURL(dl)
	if rawURL == "" {
		return fmt.Errorf("save %d screenshot url empty", save.ID)
	}
	_, err := c.downloadToFile(ctx, rawURL, destPath, false, nil)
	return err
}

func (c *Client) MarkSaveDownloaded(ctx context.Context, saveID int, deviceID, contentHash string) error {
	q := url.Values{}
	if deviceID != "" {
		q.Set("device_id", deviceID)
	}
	if contentHash != "" {
		q.Set("content_hash", contentHash)
	}
	return c.doJSON(ctx, http.MethodPost, fmt.Sprintf("/api/saves/%d/downloaded", saveID), q, nil, nil)
}

func (c *Client) DeleteSave(ctx context.Context, saveID int) error {
	body := map[string][]int{"saves": {saveID}}
	var deleted []int
	err := c.doJSON(ctx, http.MethodPost, "/api/saves/delete", nil, body, &deleted)
	if err == nil {
		return nil
	}
	var se *StatusError
	if errors.As(err, &se) && (se.StatusCode == http.StatusNotFound || se.StatusCode == http.StatusMethodNotAllowed) {
		return c.doJSON(ctx, http.MethodDelete, fmt.Sprintf("/api/saves/%d", saveID), nil, nil, nil)
	}
	return err
}

func (c *Client) UpdateSaveLabels(ctx context.Context, saveID int, labels []string) error {
	if labels == nil {
		labels = []string{}
	}
	body := map[string][]string{"labels": labels}
	return c.doJSON(ctx, http.MethodPut, fmt.Sprintf("/api/saves/%d/labels", saveID), nil, body, nil)
}
