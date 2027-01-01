package romm

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"romm-sync/internal/version"
)

const (
	DefaultTimeout  = 30 * time.Second
	DownloadTimeout = 30 * time.Minute
	ProbeTimeout    = 8 * time.Second
)

var DefaultUserAgent = "RomM-Sync/" + version.AppVersion

type Client struct {
	baseURL        string
	httpClient     *http.Client
	downloadClient *http.Client
	probeClient    *http.Client
	authMu         sync.RWMutex
	authHeader     string
	refreshMu      sync.Mutex
	authRefresher  func(ctx context.Context) error
	insecureTLS    bool
}

type StatusError struct {
	StatusCode int
	Body       string
}

func (e *StatusError) Error() string {
	if e.Body != "" {
		msg := e.Body
		if len(msg) > 200 {
			msg = msg[:200] + "..."
		}
		return fmt.Sprintf("romm API error (HTTP %d): %s", e.StatusCode, msg)
	}
	return fmt.Sprintf("romm API error (HTTP %d)", e.StatusCode)
}

type ConflictError struct {
	Message string
	RawBody string
}

func (e *ConflictError) Error() string {
	if e.Message != "" {
		return fmt.Sprintf("conflict (HTTP 409): %s", e.Message)
	}
	return "conflict (HTTP 409)"
}

func IsConflict(err error) bool {
	var ce *ConflictError
	if errors.As(err, &ce) {
		return true
	}
	var se *StatusError
	return errors.As(err, &se) && se.StatusCode == http.StatusConflict
}

func IsNotFound(err error) bool {
	var se *StatusError
	return errors.As(err, &se) && se.StatusCode == http.StatusNotFound
}

func IsUnauthorized(err error) bool {
	var se *StatusError
	return errors.As(err, &se) && (se.StatusCode == http.StatusUnauthorized || se.StatusCode == http.StatusForbidden)
}

func IsNetworkError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return true
	}
	var netErr net.Error
	if errors.As(err, &netErr) {
		return true
	}
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		return true
	}
	// If it's an HTTP status error, server responded so network is up.
	var se *StatusError
	var ce *ConflictError
	if errors.As(err, &se) || errors.As(err, &ce) {
		return false
	}
	return false
}

func newTransport(insecure bool) *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	if insecure {
		t.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} //nolint:gosec
	}
	t.DialContext = (&net.Dialer{
		Timeout:   6 * time.Second,
		KeepAlive: 15 * time.Second,
	}).DialContext
	t.TLSHandshakeTimeout = 8 * time.Second
	t.IdleConnTimeout = 30 * time.Second
	t.MaxIdleConnsPerHost = 4
	t.ResponseHeaderTimeout = 30 * time.Second
	return t
}

func NewClient(baseURL string, insecureSkipVerify bool) *Client {
	tr := newTransport(insecureSkipVerify)
	dlTr := newTransport(insecureSkipVerify)
	dlTr.ResponseHeaderTimeout = 60 * time.Second
	return &Client{
		baseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		httpClient: &http.Client{
			Timeout:   DefaultTimeout,
			Transport: tr,
		},
		downloadClient: &http.Client{
			Timeout:   DownloadTimeout,
			Transport: dlTr,
		},
		probeClient: &http.Client{
			Timeout:   ProbeTimeout,
			Transport: tr,
		},
		insecureTLS: insecureSkipVerify,
	}
}

func (c *Client) BaseURL() string {
	c.authMu.RLock()
	defer c.authMu.RUnlock()
	return c.baseURL
}

func (c *Client) SetBaseURL(baseURL string) {
	c.authMu.Lock()
	defer c.authMu.Unlock()
	c.baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
}

func (c *Client) SetBearerToken(token string) {
	c.authMu.Lock()
	defer c.authMu.Unlock()
	if token == "" {
		c.authHeader = ""
		return
	}
	c.authHeader = "Bearer " + token
}

func (c *Client) SetBasicAuth(username, password string) {
	c.authMu.Lock()
	defer c.authMu.Unlock()
	if username == "" {
		c.authHeader = ""
		return
	}
	creds := base64.StdEncoding.EncodeToString([]byte(username + ":" + password))
	c.authHeader = "Basic " + creds
}

func (c *Client) AuthHeader() string {
	c.authMu.RLock()
	defer c.authMu.RUnlock()
	return c.authHeader
}

func (c *Client) SetAuthRefresher(fn func(ctx context.Context) error) {
	c.authMu.Lock()
	defer c.authMu.Unlock()
	c.authRefresher = fn
}

func (c *Client) tryRefreshAuth(ctx context.Context, failedAuthHeader string) bool {
	c.refreshMu.Lock()
	defer c.refreshMu.Unlock()

	if cur := c.AuthHeader(); cur != "" && cur != failedAuthHeader {
		return true
	}
	c.authMu.RLock()
	fn := c.authRefresher
	c.authMu.RUnlock()
	if fn == nil {
		return false
	}
	return fn(ctx) == nil
}

func (c *Client) doWithAuthRetry(ctx context.Context, attempt func() error) error {
	usedAuth := c.AuthHeader()
	err := attempt()
	var se *StatusError
	if errors.As(err, &se) && se.StatusCode == http.StatusUnauthorized {
		if c.tryRefreshAuth(ctx, usedAuth) {
			return attempt()
		}
	}
	return err
}

func (c *Client) ResolveURL(pathOrURL string) string {
	raw := strings.TrimSpace(pathOrURL)
	if raw == "" {
		return ""
	}
	if !strings.HasPrefix(raw, "http://") && !strings.HasPrefix(raw, "https://") {
		if !strings.HasPrefix(raw, "/") {
			raw = "/" + raw
		}
		raw = c.BaseURL() + raw
	}
	raw = strings.ReplaceAll(raw, " ", "%20")
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	var b strings.Builder
	b.WriteString(u.Scheme)
	b.WriteString("://")
	b.WriteString(u.Host)
	b.WriteString(u.EscapedPath())
	if u.RawQuery != "" {
		b.WriteByte('?')
		b.WriteString(strings.ReplaceAll(u.RawQuery, " ", "%20"))
	}
	if u.Fragment != "" {
		b.WriteByte('#')
		b.WriteString(u.EscapedFragment())
	}
	return b.String()
}

func (c *Client) doJSON(ctx context.Context, method, path string, query url.Values, body any, out any) error {
	var bodyBytes []byte
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("marshal request: %w", err)
		}
		bodyBytes = b
	}
	u := c.BaseURL() + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	return c.doWithAuthRetry(ctx, func() error {
		var reader io.Reader
		if bodyBytes != nil {
			reader = bytes.NewReader(bodyBytes)
		}
		req, err := http.NewRequestWithContext(ctx, method, u, reader)
		if err != nil {
			return fmt.Errorf("new request: %w", err)
		}
		if bodyBytes != nil {
			req.Header.Set("Content-Type", "application/json")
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

		if resp.StatusCode == http.StatusConflict {
			data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
			return parseConflict(data)
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
			return &StatusError{StatusCode: resp.StatusCode, Body: strings.TrimSpace(string(data))}
		}
		if out != nil && resp.StatusCode != http.StatusNoContent {
			if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
				return fmt.Errorf("decode response from %s: %w", path, err)
			}
		}
		return nil
	})
}

func (c *Client) doMultipart(ctx context.Context, method, path string, query url.Values, body io.Reader, contentType string, out any) error {
	u := c.BaseURL() + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, u, body)
	if err != nil {
		return fmt.Errorf("new multipart request: %w", err)
	}
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("User-Agent", DefaultUserAgent)
	if auth := c.AuthHeader(); auth != "" {
		req.Header.Set("Authorization", auth)
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusConflict {
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
		return parseConflict(data)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
		return &StatusError{StatusCode: resp.StatusCode, Body: strings.TrimSpace(string(data))}
	}
	if out != nil && resp.StatusCode != http.StatusNoContent {
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			return fmt.Errorf("decode multipart response from %s: %w", path, err)
		}
	}
	return nil
}

func parseConflict(body []byte) *ConflictError {
	var wrapper struct {
		Detail  any    `json:"detail"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(body, &wrapper); err == nil {
		switch d := wrapper.Detail.(type) {
		case string:
			if d != "" {
				return &ConflictError{Message: d, RawBody: string(body)}
			}
		case map[string]any:
			if m, ok := d["message"].(string); ok && m != "" {
				return &ConflictError{Message: m, RawBody: string(body)}
			}
		}
		if wrapper.Message != "" {
			return &ConflictError{Message: wrapper.Message, RawBody: string(body)}
		}
	}
	return &ConflictError{Message: strings.TrimSpace(string(body)), RawBody: string(body)}
}

type HeartbeatResponse struct {
	System struct {
		Version string `json:"VERSION"`
	} `json:"SYSTEM"`
}

func (c *Client) Heartbeat(ctx context.Context) (string, error) {
	baseURL := c.BaseURL()
	if baseURL == "" {
		return "", errors.New("server URL is empty")
	}
	doOnce := func() (string, error) {
		pctx, cancel := context.WithTimeout(ctx, ProbeTimeout)
		defer cancel()

		var hb HeartbeatResponse
		req, err := http.NewRequestWithContext(pctx, http.MethodGet, baseURL+"/api/heartbeat", nil)
		if err != nil {
			return "", err
		}
		req.Header.Set("User-Agent", DefaultUserAgent)
		resp, err := c.probeClient.Do(req)
		if err != nil {
			return "", err
		}
		defer resp.Body.Close()

		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return "", &StatusError{StatusCode: resp.StatusCode}
		}
		_ = json.NewDecoder(io.LimitReader(resp.Body, 1<<16)).Decode(&hb)
		return hb.System.Version, nil
	}

	ver, err := doOnce()
	if err != nil && ctx.Err() == nil && IsNetworkError(err) {
		// Drop stale keep-alive sockets (common after Android Doze / Wi-Fi <-> 5G handoff) and retry once.
		c.httpClient.CloseIdleConnections()
		ver, err = doOnce()
	}
	return ver, err
}

type ProgressFunc func(done, total int64)

func (c *Client) downloadToFile(ctx context.Context, rawURL, destPath string, resume bool, progress ProgressFunc) (int64, error) {
	return c.downloadToFileOpts(ctx, rawURL, destPath, resume, true, progress)
}

func (c *Client) downloadToFileOpts(ctx context.Context, rawURL, destPath string, resume, sendAuth bool, progress ProgressFunc) (int64, error) {
	var written int64
	useResume := resume
	attempt := func() error {
		n, err := c.downloadToFileOnce(ctx, rawURL, destPath, useResume, sendAuth, progress)
		if err != nil && useResume {
			var se *StatusError
			if errors.As(err, &se) && se.StatusCode == http.StatusRequestedRangeNotSatisfiable {
				_ = os.Remove(destPath + ".part")
				useResume = false
				n, err = c.downloadToFileOnce(ctx, rawURL, destPath, false, sendAuth, progress)
			}
		}
		written = n
		return err
	}
	var err error
	if sendAuth {
		err = c.doWithAuthRetry(ctx, attempt)
	} else {
		err = attempt()
	}
	return written, err
}

func (c *Client) downloadToFileOnce(ctx context.Context, rawURL, destPath string, resume, sendAuth bool, progress ProgressFunc) (int64, error) {
	if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
		return 0, fmt.Errorf("mkdir %s: %w", filepath.Dir(destPath), err)
	}
	partPath := destPath + ".part"
	var existing int64
	if resume {
		if fi, err := os.Stat(partPath); err == nil {
			existing = fi.Size()
		}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("User-Agent", DefaultUserAgent)
	if sendAuth {
		if auth := c.AuthHeader(); auth != "" {
			req.Header.Set("Authorization", auth)
		}
	}
	if existing > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", existing))
	}

	resp, err := c.downloadClient.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()

	var out *os.File
	var total int64
	switch resp.StatusCode {
	case http.StatusPartialContent:
		if existing <= 0 {
			existing = 0
		}
		out, err = os.OpenFile(partPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
		if err != nil {
			return 0, err
		}
		total = existing + resp.ContentLength
		if cr := resp.Header.Get("Content-Range"); cr != "" {
			if idx := strings.LastIndex(cr, "/"); idx != -1 {
				if parsed, perr := strconv.ParseInt(cr[idx+1:], 10, 64); perr == nil {
					total = parsed
				}
			}
		}
	case http.StatusOK:
		existing = 0
		out, err = os.Create(partPath)
		if err != nil {
			return 0, err
		}
		total = resp.ContentLength
	case http.StatusRequestedRangeNotSatisfiable:
		// Never blindly promote a stale .part file to destPath — let caller wipe .part and retry cleanly.
		return 0, &StatusError{StatusCode: resp.StatusCode, Body: "stale partial download range mismatch"}
	default:
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return 0, &StatusError{StatusCode: resp.StatusCode, Body: strings.TrimSpace(string(data))}
	}

	buf := make([]byte, 64*1024)
	written := existing
	lastReport := time.Time{}
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			wn, werr := out.Write(buf[:n])
			if werr != nil {
				_ = out.Close()
				return written, werr
			}
			written += int64(wn)
			if progress != nil && (time.Since(lastReport) > 80*time.Millisecond || rerr == io.EOF) {
				progress(written, total)
				lastReport = time.Now()
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			_ = out.Close()
			return written, rerr
		}
	}
	_ = out.Sync()
	if err := out.Close(); err != nil {
		return written, err
	}
	if fi, sErr := os.Stat(destPath); sErr == nil && fi.IsDir() {
		_ = os.Remove(partPath)
		return written, fmt.Errorf("destination %q is an existing directory", destPath)
	}
	if err := os.Rename(partPath, destPath); err != nil {
		return written, err
	}
	if progress != nil {
		progress(written, total)
	}
	return written, nil
}
