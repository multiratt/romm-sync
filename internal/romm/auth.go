package romm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

var DeviceAuthScopes = []string{
	"me.read",
	"platforms.read",
	"roms.read",
	"roms.user.read",
	"roms.user.write",
	"collections.read",
	"firmware.read",
	"assets.read",
	"assets.write",
	"devices.read",
	"devices.write",
}

type CurrentUser struct {
	ID       int    `json:"id"`
	Username string `json:"username"`
}

type DeviceAuthInitRequest struct {
	ClientDeviceIdentifier string   `json:"client_device_identifier"`
	Name                   string   `json:"name"`
	Client                 string   `json:"client"`
	Platform               string   `json:"platform,omitempty"`
	ClientVersion          string   `json:"client_version,omitempty"`
	RequestedScopes        []string `json:"requested_scopes"`
}

type DeviceAuthInitResponse struct {
	DeviceCode               string `json:"device_code"`
	UserCode                 string `json:"user_code"`
	VerificationPath         string `json:"verification_path"`
	VerificationPathComplete string `json:"verification_path_complete"`
	ExpiresIn                int    `json:"expires_in"`
	Interval                 int    `json:"interval"`
}

type DeviceAuthTokenResponse struct {
	AccessToken string   `json:"access_token"`
	DeviceID    string   `json:"device_id"`
	Scopes      []string `json:"scopes"`
	ExpiresAt   string   `json:"expires_at"`
}

type PollState int

const (
	PollPending PollState = iota
	PollSlowDown
	PollDenied
	PollExpired
	PollSuccess
)

type TokenExchangeResponse struct {
	RawToken  string   `json:"raw_token"`
	Name      string   `json:"name"`
	Scopes    []string `json:"scopes"`
	ExpiresAt string   `json:"expires_at"`
}

type DeviceCreatePayload struct {
	Name           string `json:"name"`
	Platform       string `json:"platform,omitempty"`
	Client         string `json:"client,omitempty"`
	ClientVersion  string `json:"client_version,omitempty"`
	Hostname       string `json:"hostname,omitempty"`
	SyncMode       string `json:"sync_mode,omitempty"`
	AllowExisting  bool   `json:"allow_existing"`
	AllowDuplicate bool   `json:"allow_duplicate,omitempty"`
}

type DeviceCreateResponse struct {
	DeviceID  string `json:"device_id"`
	Name      string `json:"name"`
	CreatedAt string `json:"created_at"`
}

func (c *Client) GetCurrentUser(ctx context.Context) (*CurrentUser, error) {
	var u CurrentUser
	if err := c.doJSON(ctx, http.MethodGet, "/api/users/me", nil, nil, &u); err != nil {
		return nil, err
	}
	return &u, nil
}

func (c *Client) InitDeviceAuth(ctx context.Context, req DeviceAuthInitRequest) (*DeviceAuthInitResponse, error) {
	if len(req.RequestedScopes) == 0 {
		req.RequestedScopes = DeviceAuthScopes
	}
	var resp DeviceAuthInitResponse
	if err := c.doJSON(ctx, http.MethodPost, "/api/auth/device/init", nil, req, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

func (c *Client) PollDeviceToken(ctx context.Context, deviceCode string) (*DeviceAuthTokenResponse, PollState, error) {
	payload, err := json.Marshal(map[string]string{"device_code": deviceCode})
	if err != nil {
		return nil, PollPending, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL()+"/api/auth/device/token", bytes.NewReader(payload))
	if err != nil {
		return nil, PollPending, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", DefaultUserAgent)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, PollPending, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, PollPending, err
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		var tok DeviceAuthTokenResponse
		if err := json.Unmarshal(body, &tok); err != nil {
			return nil, PollPending, fmt.Errorf("decode device token: %w", err)
		}
		return &tok, PollSuccess, nil
	}
	var detail struct {
		Detail string `json:"detail"`
	}
	_ = json.Unmarshal(body, &detail)
	switch detail.Detail {
	case "authorization_pending":
		return nil, PollPending, nil
	case "slow_down":
		return nil, PollSlowDown, nil
	case "access_denied":
		return nil, PollDenied, nil
	case "expired_token":
		return nil, PollExpired, nil
	}
	return nil, PollPending, &StatusError{StatusCode: resp.StatusCode, Body: strings.TrimSpace(string(body))}
}

func (c *Client) ExchangeClientToken(ctx context.Context, code string) (*TokenExchangeResponse, error) {
	var resp TokenExchangeResponse
	if err := c.doJSON(ctx, http.MethodPost, "/api/client-tokens/exchange", nil, map[string]string{"code": strings.TrimSpace(code)}, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// LoginPassword authenticates via OAuth2 password form (/api/token) and returns
// the access token. If /api/token returns 404 or fails, callers may fall back to
// HTTP Basic Auth against /api/users/me.
func (c *Client) LoginPassword(ctx context.Context, username, password string) (token string, authType string, err error) {
	form := url.Values{}
	form.Set("grant_type", "password")
	form.Set("username", username)
	form.Set("password", password)
	form.Set("scope", strings.Join(DeviceAuthScopes, " "))

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL()+"/api/token", strings.NewReader(form.Encode()))
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", DefaultUserAgent)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		var tr struct {
			AccessToken string `json:"access_token"`
		}
		if err := json.Unmarshal(body, &tr); err == nil && tr.AccessToken != "" {
			c.SetBearerToken(tr.AccessToken)
			return tr.AccessToken, "bearer", nil
		}
	}

	// Fallback: verify HTTP Basic Auth against /api/users/me
	c.SetBasicAuth(username, password)
	if _, err := c.GetCurrentUser(ctx); err != nil {
		c.SetBearerToken("")
		return "", "", err
	}
	return "", "basic", nil
}

func (c *Client) RegisterDevice(ctx context.Context, payload DeviceCreatePayload) (*DeviceCreateResponse, error) {
	var resp DeviceCreateResponse
	if err := c.doJSON(ctx, http.MethodPost, "/api/devices", nil, payload, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}
