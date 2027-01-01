package romm

import (
	"context"
	"encoding/json"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	_ "golang.org/x/image/webp"
)

type Platform struct {
	ID          int    `json:"id"`
	Slug        string `json:"slug"`
	FSSlug      string `json:"fs_slug"`
	Name        string `json:"name"`
	CustomName  string `json:"custom_name"`
	RomCount    int    `json:"rom_count"`
	DisplayName string `json:"display_name"`
	UpdatedAt   string `json:"updated_at"`
}

func (p Platform) EffectiveName() string {
	if p.CustomName != "" {
		return p.CustomName
	}
	if p.DisplayName != "" {
		return p.DisplayName
	}
	if p.Name != "" {
		return p.Name
	}
	return p.Slug
}

type RomFile struct {
	ID            int    `json:"id"`
	RomID         int    `json:"rom_id"`
	FileName      string `json:"file_name"`
	FilePath      string `json:"file_path"`
	FileSizeBytes int64  `json:"file_size_bytes"`
	FullPath      string `json:"full_path"`
	Category      any    `json:"category"`
}

type Rom struct {
	ID                  int       `json:"id"`
	PlatformID          int       `json:"platform_id"`
	PlatformSlug        string    `json:"platform_slug"`
	PlatformFSSlug      string    `json:"platform_fs_slug"`
	PlatformDisplayName string    `json:"platform_display_name"`
	FSName              string    `json:"fs_name"`
	FSNameNoTags        string    `json:"fs_name_no_tags"`
	FSNameNoExt         string    `json:"fs_name_no_ext"`
	FSExtension         string    `json:"fs_extension"`
	FSSizeBytes         int64     `json:"fs_size_bytes"`
	Name                string    `json:"name"`
	Summary             string    `json:"summary"`
	PathCoverSmall      string    `json:"path_cover_small"`
	PathCoverLarge      string    `json:"path_cover_large"`
	URLCover            string    `json:"url_cover"`
	HasMultipleFiles    bool      `json:"has_multiple_files"`
	Files               []RomFile `json:"files"`
	UpdatedAt           string    `json:"updated_at"`
}

func (r Rom) EffectiveName() string {
	if r.Name != "" {
		return r.Name
	}
	if r.FSNameNoExt != "" {
		return r.FSNameNoExt
	}
	return r.FSName
}

func (r Rom) BestCover() string {
	if r.PathCoverLarge != "" {
		return r.PathCoverLarge
	}
	if r.PathCoverSmall != "" {
		return r.PathCoverSmall
	}
	return r.URLCover
}

type PaginatedRoms struct {
	Items  []Rom `json:"items"`
	Total  int   `json:"total"`
	Limit  int   `json:"limit"`
	Offset int   `json:"offset"`
}

type Firmware struct {
	ID            int       `json:"id"`
	PlatformID    int       `json:"platform_id"`
	FileName      string    `json:"file_name"`
	FileNameNoExt string    `json:"file_name_no_ext"`
	FilePath      string    `json:"file_path"`
	FileSizeBytes int64     `json:"file_size_bytes"`
	FullPath      string    `json:"full_path"`
	CRCHash       string    `json:"crc_hash"`
	MD5Hash       string    `json:"md5_hash"`
	SHA1Hash      string    `json:"sha1_hash"`
	IsVerified    bool      `json:"is_verified"`
	MissingFromFS bool      `json:"missing_from_fs"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

func (c *Client) GetPlatforms(ctx context.Context) ([]Platform, error) {
	var platforms []Platform
	if err := c.doJSON(ctx, http.MethodGet, "/api/platforms", nil, nil, &platforms); err != nil {
		return nil, err
	}
	return platforms, nil
}

func (c *Client) GetRoms(ctx context.Context, platformID, limit, offset int, search string) (*PaginatedRoms, error) {
	q := url.Values{}
	if platformID > 0 {
		q.Add("platform_ids", strconv.Itoa(platformID))
	}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	if offset > 0 {
		q.Set("offset", strconv.Itoa(offset))
	}
	if strings.TrimSpace(search) != "" {
		q.Set("search", strings.TrimSpace(search))
	}
	q.Set("with_files", "true")

	u := c.BaseURL() + "/api/roms?" + q.Encode()
	var body []byte
	err := c.doWithAuthRetry(ctx, func() error {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return err
		}
		if auth := c.AuthHeader(); auth != "" {
			req.Header.Set("Authorization", auth)
		}
		req.Header.Set("Accept", "application/json")
		req.Header.Set("User-Agent", DefaultUserAgent)
		resp, err := c.httpClient.Do(req)
		if err != nil {
			return err
		}
		defer resp.Body.Close()

		data, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
		if err != nil {
			return err
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return &StatusError{StatusCode: resp.StatusCode, Body: strings.TrimSpace(string(data))}
		}
		body = data
		return nil
	})
	if err != nil {
		return nil, err
	}

	// RomM 4+/5+ returns {"items":[...],"total":N,...}; older versions return [...].
	trimmed := bytesTrimLeftSpace(body)
	if len(trimmed) > 0 && trimmed[0] == '[' {
		var items []Rom
		if err := json.Unmarshal(body, &items); err != nil {
			return nil, fmt.Errorf("decode roms array: %w", err)
		}
		return &PaginatedRoms{Items: items, Total: len(items), Limit: len(items), Offset: offset}, nil
	}
	var page PaginatedRoms
	if err := json.Unmarshal(body, &page); err != nil {
		return nil, fmt.Errorf("decode paginated roms: %w", err)
	}
	return &page, nil
}

func (c *Client) GetAllPlatformRoms(ctx context.Context, platformID int) ([]Rom, error) {
	const pageSize = 200
	var all []Rom
	offset := 0
	for {
		page, err := c.GetRoms(ctx, platformID, pageSize, offset, "")
		if err != nil {
			return nil, err
		}
		all = append(all, page.Items...)
		offset += len(page.Items)
		if len(page.Items) == 0 || (page.Total > 0 && offset >= page.Total) || len(page.Items) < pageSize {
			break
		}
	}
	return all, nil
}

// GetPlatformLatestRomProbe performs a lightweight 1-row query (without files)
// to detect whether a platform's ROM count or latest updated_at changed.
func (c *Client) GetPlatformLatestRomProbe(ctx context.Context, platformID int) (total int, latest string, err error) {
	q := url.Values{}
	q.Add("platform_ids", strconv.Itoa(platformID))
	q.Set("limit", "1")
	q.Set("offset", "0")
	q.Set("order_by", "updated_at")
	q.Set("order_dir", "desc")
	u := c.BaseURL() + "/api/roms?" + q.Encode()
	var body []byte
	err = c.doWithAuthRetry(ctx, func() error {
		req, reqErr := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if reqErr != nil {
			return reqErr
		}
		if auth := c.AuthHeader(); auth != "" {
			req.Header.Set("Authorization", auth)
		}
		req.Header.Set("Accept", "application/json")
		req.Header.Set("User-Agent", DefaultUserAgent)
		resp, doErr := c.httpClient.Do(req)
		if doErr != nil {
			return doErr
		}
		defer resp.Body.Close()
		data, rErr := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
		if rErr != nil {
			return rErr
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return &StatusError{StatusCode: resp.StatusCode, Body: strings.TrimSpace(string(data))}
		}
		body = data
		return nil
	})
	if err != nil {
		return 0, "", err
	}
	trimmed := bytesTrimLeftSpace(body)
	if len(trimmed) > 0 && trimmed[0] == '[' {
		var items []Rom
		if jErr := json.Unmarshal(body, &items); jErr != nil {
			return 0, "", jErr
		}
		if len(items) == 0 {
			return 0, "", nil
		}
		if items[0].UpdatedAt != "" {
			return len(items), items[0].UpdatedAt, nil
		}
		return len(items), fmt.Sprintf("id:%d", items[0].ID), nil
	}
	var page PaginatedRoms
	if jErr := json.Unmarshal(body, &page); jErr != nil {
		return 0, "", jErr
	}
	if len(page.Items) > 0 {
		if page.Items[0].UpdatedAt != "" {
			latest = page.Items[0].UpdatedAt
		} else {
			latest = fmt.Sprintf("id:%d", page.Items[0].ID)
		}
	}
	return page.Total, latest, nil
}

func (c *Client) GetRom(ctx context.Context, id int) (*Rom, error) {
	var r Rom
	if err := c.doJSON(ctx, http.MethodGet, fmt.Sprintf("/api/roms/%d", id), nil, nil, &r); err != nil {
		return nil, err
	}
	return &r, nil
}

func (c *Client) DownloadRom(ctx context.Context, romID int, fileName string, fileIDs []int, destPath string, progress ProgressFunc) (int64, error) {
	q := url.Values{}
	if len(fileIDs) > 0 {
		parts := make([]string, len(fileIDs))
		for i, id := range fileIDs {
			parts[i] = strconv.Itoa(id)
		}
		q.Set("file_ids", strings.Join(parts, ","))
	}
	u := fmt.Sprintf("%s/api/roms/%d/content/%s", c.BaseURL(), romID, url.PathEscape(fileName))
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	return c.downloadToFile(ctx, u, destPath, true, progress)
}

func (c *Client) DownloadCover(ctx context.Context, urlOrPath, destPath string) error {
	rawURL := c.ResolveURL(urlOrPath)
	if rawURL == "" {
		return fmt.Errorf("empty cover url")
	}
	_, err := c.downloadToFileOpts(ctx, rawURL, destPath, false, true, nil)
	if err != nil && IsUnauthorized(err) {
		_, err = c.downloadToFileOpts(ctx, rawURL, destPath, false, false, nil)
	}
	if err != nil {
		return err
	}
	fi, err := os.Stat(destPath)
	if err != nil || fi.Size() == 0 {
		_ = os.Remove(destPath)
		return fmt.Errorf("downloaded cover is empty")
	}
	f, err := os.Open(destPath)
	if err != nil {
		_ = os.Remove(destPath)
		return err
	}
	_, _, decErr := image.DecodeConfig(f)
	_ = f.Close()
	if decErr != nil {
		_ = os.Remove(destPath)
		return fmt.Errorf("downloaded cover is not a valid image: %w", decErr)
	}
	return nil
}

func (c *Client) GetFirmware(ctx context.Context, platformID int) ([]Firmware, error) {
	q := url.Values{}
	if platformID > 0 {
		q.Set("platform_id", strconv.Itoa(platformID))
	}
	var fw []Firmware
	if err := c.doJSON(ctx, http.MethodGet, "/api/firmware", q, nil, &fw); err != nil {
		return nil, err
	}
	return fw, nil
}

func (c *Client) DownloadFirmware(ctx context.Context, id int, fileName, destPath string, progress ProgressFunc) (int64, error) {
	u := fmt.Sprintf("%s/api/firmware/%d/content/%s", c.BaseURL(), id, url.PathEscape(fileName))
	return c.downloadToFile(ctx, u, destPath, true, progress)
}

func (c *Client) UploadFirmware(ctx context.Context, platformID int, filePath string) ([]Firmware, error) {
	q := url.Values{}
	q.Set("platform_id", strconv.Itoa(platformID))
	fileName := filepath.Base(filePath)

	var raw json.RawMessage
	err := c.doWithAuthRetry(ctx, func() error {
		pr, pw := io.Pipe()
		mw := multipart.NewWriter(pw)
		contentType := mw.FormDataContentType()

		errCh := make(chan error, 1)
		go func() {
			defer close(errCh)
			f, err := os.Open(filePath)
			if err != nil {
				_ = pw.CloseWithError(err)
				errCh <- err
				return
			}
			defer f.Close()
			part, err := mw.CreateFormFile("files", fileName)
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
			if err := mw.Close(); err != nil {
				_ = pw.CloseWithError(err)
				errCh <- err
				return
			}
			_ = pw.Close()
			errCh <- nil
		}()

		reqErr := c.doMultipart(ctx, http.MethodPost, "/api/firmware", q, pr, contentType, &raw)
		_ = pr.Close()
		if writeErr := <-errCh; writeErr != nil && reqErr == nil {
			return writeErr
		}
		return reqErr
	})
	if err != nil {
		return nil, err
	}
	trimmed := bytesTrimLeftSpace(raw)
	if len(trimmed) == 0 {
		return nil, nil
	}
	if trimmed[0] == '[' {
		var list []Firmware
		if err := json.Unmarshal(raw, &list); err != nil {
			return nil, fmt.Errorf("decode firmware array: %w", err)
		}
		return list, nil
	}
	var single Firmware
	if err := json.Unmarshal(raw, &single); err == nil && single.ID > 0 {
		return []Firmware{single}, nil
	}
	var wrap struct {
		Uploaded []Firmware `json:"uploaded"`
	}
	if err := json.Unmarshal(raw, &wrap); err == nil && len(wrap.Uploaded) > 0 {
		return wrap.Uploaded, nil
	}
	return nil, nil
}

func (c *Client) DeleteFirmware(ctx context.Context, ids []int) error {
	if len(ids) == 0 {
		return nil
	}
	body := map[string]any{
		"firmware":       ids,
		"delete_from_fs": ids,
	}
	return c.doJSON(ctx, http.MethodPost, "/api/firmware/delete", nil, body, nil)
}

func bytesTrimLeftSpace(b []byte) []byte {
	i := 0
	for i < len(b) && (b[i] == ' ' || b[i] == '\t' || b[i] == '\r' || b[i] == '\n') {
		i++
	}
	return b[i:]
}
