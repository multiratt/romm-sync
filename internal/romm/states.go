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
	"strings"
	"time"
)

type AssetScreenshot struct {
	ID            int    `json:"id"`
	FileName      string `json:"file_name"`
	FileSizeBytes int64  `json:"file_size_bytes"`
	FullPath      string `json:"full_path"`
	DownloadPath  string `json:"download_path"`
}

type StateSchema struct {
	ID             int              `json:"id"`
	RomID          int              `json:"rom_id"`
	UserID         int              `json:"user_id"`
	FileName       string           `json:"file_name"`
	FileNameNoExt  string           `json:"file_name_no_ext"`
	FileExtension  string           `json:"file_extension"`
	FileSizeBytes  int64            `json:"file_size_bytes"`
	FullPath       string           `json:"full_path"`
	DownloadPath   string           `json:"download_path"`
	ContentHash    string           `json:"content_hash"`
	Emulator       string           `json:"emulator"`
	Core           *string          `json:"core"`
	Labels         []string         `json:"labels,omitempty"`
	OriginDeviceID *string          `json:"origin_device_id"`
	Screenshot     *AssetScreenshot `json:"screenshot"`
	CreatedAt      time.Time        `json:"created_at"`
	UpdatedAt      time.Time        `json:"updated_at"`
}

func (s StateSchema) CoreName() string {
	if s.Core != nil {
		if c := strings.TrimSpace(*s.Core); c != "" {
			return c
		}
	}
	emu := strings.TrimSpace(s.Emulator)
	if emu == "" {
		return ""
	}
	switch strings.ToLower(emu) {
	case "retroarch", "libretro", "builtin", "argosy", "retroarch_64":
		return ""
	default:
		return emu
	}
}

func (s StateSchema) DisplayCore() string {
	if c := s.CoreName(); c != "" {
		return c
	}
	return strings.TrimSpace(s.Emulator)
}

func (s StateSchema) OriginDevice() string {
	if s.OriginDeviceID == nil {
		return ""
	}
	return *s.OriginDeviceID
}

type UploadStateParams struct {
	RomID          int
	StatePath      string
	StateFileName  string
	ScreenshotPath string
	Emulator       string
	Core           string
	CoreVersion    string
	DeviceID       string
}

func (c *Client) ListStates(ctx context.Context, romID int) ([]StateSchema, error) {
	q := url.Values{}
	if romID > 0 {
		q.Set("rom_id", strconv.Itoa(romID))
	}
	var states []StateSchema
	if err := c.doJSON(ctx, http.MethodGet, "/api/states", q, nil, &states); err != nil {
		return nil, err
	}
	return states, nil
}

func (c *Client) DownloadState(ctx context.Context, stateID int, destPath string, progress ProgressFunc) (int64, error) {
	u := fmt.Sprintf("%s/api/states/%d/content", c.BaseURL(), stateID)
	return c.downloadToFile(ctx, u, destPath, false, progress)
}

func (c *Client) DownloadStateScreenshot(ctx context.Context, state StateSchema, destPath string) error {
	if state.Screenshot == nil {
		return fmt.Errorf("state %d has no screenshot", state.ID)
	}
	dl := state.Screenshot.DownloadPath
	if dl == "" && state.Screenshot.FullPath != "" {
		dl = "/assets/romm/resources/" + state.Screenshot.FullPath
	}
	rawURL := c.ResolveURL(dl)
	if rawURL == "" {
		return fmt.Errorf("state %d screenshot url empty", state.ID)
	}
	_, err := c.downloadToFile(ctx, rawURL, destPath, false, nil)
	return err
}

func (c *Client) UploadState(ctx context.Context, params UploadStateParams) (*StateSchema, error) {
	q := url.Values{}
	q.Set("rom_id", strconv.Itoa(params.RomID))
	if params.Emulator != "" {
		q.Set("emulator", params.Emulator)
	}
	if params.Core != "" {
		q.Set("core", params.Core)
	}
	if params.CoreVersion != "" {
		q.Set("core_version", params.CoreVersion)
	}
	if params.DeviceID != "" {
		q.Set("device_id", params.DeviceID)
	}
	fileName := params.StateFileName
	if fileName == "" {
		fileName = filepath.Base(params.StatePath)
	}
	out, err := c.sendStateMultipart(ctx, http.MethodPost, "/api/states", q, params.StatePath, fileName, fileName+".png", params.ScreenshotPath)
	if err != nil {
		return nil, err
	}
	if params.ScreenshotPath != "" && out.ID > 0 && out.FileName != "" && out.FileName != fileName {
		if _, statErr := os.Stat(params.ScreenshotPath); statErr == nil {
			if updated, sErr := c.UpdateStateScreenshot(ctx, out.ID, params.DeviceID, out.FileName+".png", params.ScreenshotPath); sErr == nil && updated != nil {
				return updated, nil
			}
		}
	}
	return out, nil
}

func (c *Client) UpdateState(ctx context.Context, stateID int, deviceID, statePath, screenshotPath string) (*StateSchema, error) {
	return c.UpdateStateWithFileName(ctx, stateID, deviceID, statePath, "", screenshotPath)
}

// UpdateStateWithFileName updates a server state and names the uploaded screenshot
// to match the server state's exact file_name so RomM binds the new thumbnail.
func (c *Client) UpdateStateWithFileName(ctx context.Context, stateID int, deviceID, statePath, serverFileName, screenshotPath string) (*StateSchema, error) {
	q := url.Values{}
	if deviceID != "" {
		q.Set("device_id", deviceID)
	}
	shotStem := strings.TrimSpace(serverFileName)
	if shotStem == "" {
		shotStem = filepath.Base(statePath)
	}
	out, err := c.sendStateMultipart(ctx, http.MethodPut, fmt.Sprintf("/api/states/%d", stateID), q, statePath, filepath.Base(statePath), shotStem+".png", screenshotPath)
	if err != nil {
		return nil, err
	}
	if screenshotPath != "" && out.ID > 0 && out.FileName != "" && out.FileName != shotStem {
		if _, statErr := os.Stat(screenshotPath); statErr == nil {
			if updated, sErr := c.UpdateStateScreenshot(ctx, out.ID, deviceID, out.FileName+".png", screenshotPath); sErr == nil && updated != nil {
				return updated, nil
			}
		}
	}
	return out, nil
}

// UpdateStateScreenshot updates only the screenshot attached to a state using the exact
// server state filename stem.
func (c *Client) UpdateStateScreenshot(ctx context.Context, stateID int, deviceID, screenshotFileName, screenshotPath string) (*StateSchema, error) {
	if screenshotFileName == "" || screenshotPath == "" {
		return nil, fmt.Errorf("missing screenshot filename or path")
	}
	q := url.Values{}
	if deviceID != "" {
		q.Set("device_id", deviceID)
	}
	var out StateSchema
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
		reqErr := c.doMultipart(ctx, http.MethodPut, fmt.Sprintf("/api/states/%d", stateID), q, pr, contentType, &out)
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

func (c *Client) DeleteState(ctx context.Context, stateID int) error {
	body := map[string][]int{"states": {stateID}}
	var deleted []int
	err := c.doJSON(ctx, http.MethodPost, "/api/states/delete", nil, body, &deleted)
	if err == nil {
		return nil
	}
	var se *StatusError
	if errors.As(err, &se) && (se.StatusCode == http.StatusNotFound || se.StatusCode == http.StatusMethodNotAllowed) {
		return c.doJSON(ctx, http.MethodDelete, fmt.Sprintf("/api/states/%d", stateID), nil, nil, nil)
	}
	return err
}

func (c *Client) UpdateStateLabels(ctx context.Context, stateID int, labels []string) error {
	if labels == nil {
		labels = []string{}
	}
	body := map[string][]string{"labels": labels}
	return c.doJSON(ctx, http.MethodPut, fmt.Sprintf("/api/states/%d/labels", stateID), nil, body, nil)
}

func (c *Client) sendStateMultipart(ctx context.Context, method, path string, query url.Values, statePath, stateFileName, screenshotFileName, screenshotPath string) (*StateSchema, error) {
	var out StateSchema
	err := c.doWithAuthRetry(ctx, func() error {
		pr, pw := io.Pipe()
		mw := multipart.NewWriter(pw)
		contentType := mw.FormDataContentType()

		errCh := make(chan error, 1)
		go func() {
			defer close(errCh)
			if err := addFormFile(mw, "stateFile", statePath, stateFileName); err != nil {
				_ = pw.CloseWithError(err)
				errCh <- err
				return
			}
			if screenshotPath != "" {
				if _, err := os.Stat(screenshotPath); err == nil {
					shotName := screenshotFileName
					if shotName == "" {
						shotName = stateFileName + ".png"
					}
					if err := addFormFile(mw, "screenshotFile", screenshotPath, shotName); err != nil {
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

		reqErr := c.doMultipart(ctx, method, path, query, pr, contentType, &out)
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

func addFormFile(mw *multipart.Writer, field, path, fileName string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	part, err := mw.CreateFormFile(field, fileName)
	if err != nil {
		return err
	}
	_, err = io.Copy(part, f)
	return err
}
