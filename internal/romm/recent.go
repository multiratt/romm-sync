package romm

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type PlaySessionEntry struct {
	RomID      int    `json:"rom_id"`
	SaveSlot   string `json:"save_slot,omitempty"`
	StartTime  string `json:"start_time"`
	EndTime    string `json:"end_time"`
	DurationMS int64  `json:"duration_ms"`
}

type PlaySessionIngestPayload struct {
	DeviceID string             `json:"device_id,omitempty"`
	Sessions []PlaySessionEntry `json:"sessions"`
}

type PlaySessionSchema struct {
	ID         int       `json:"id"`
	UserID     int       `json:"user_id"`
	DeviceID   *string   `json:"device_id"`
	RomID      *int      `json:"rom_id"`
	SaveSlot   *string   `json:"save_slot"`
	StartTime  time.Time `json:"start_time"`
	EndTime    time.Time `json:"end_time"`
	DurationMS int64     `json:"duration_ms"`
	CreatedAt  time.Time `json:"created_at"`
}

func parseFlexUTC(s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, nil
	}
	for _, layout := range []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02T15:04:05.999999999",
		"2006-01-02T15:04:05",
		"2006-01-02 15:04:05.999999999",
		"2006-01-02 15:04:05",
	} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC(), nil
		}
	}
	return time.Time{}, fmt.Errorf("cannot parse play session timestamp %q", s)
}

func (p *PlaySessionSchema) UnmarshalJSON(data []byte) error {
	var raw struct {
		ID         int     `json:"id"`
		UserID     int     `json:"user_id"`
		DeviceID   *string `json:"device_id"`
		RomID      *int    `json:"rom_id"`
		SaveSlot   *string `json:"save_slot"`
		StartTime  *string `json:"start_time"`
		EndTime    *string `json:"end_time"`
		DurationMS int64   `json:"duration_ms"`
		CreatedAt  *string `json:"created_at"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	p.ID = raw.ID
	p.UserID = raw.UserID
	p.DeviceID = raw.DeviceID
	p.RomID = raw.RomID
	p.SaveSlot = raw.SaveSlot
	p.DurationMS = raw.DurationMS
	if raw.StartTime != nil {
		t, err := parseFlexUTC(*raw.StartTime)
		if err != nil {
			return err
		}
		p.StartTime = t
	}
	if raw.EndTime != nil {
		t, err := parseFlexUTC(*raw.EndTime)
		if err != nil {
			return err
		}
		p.EndTime = t
	}
	if raw.CreatedAt != nil {
		t, err := parseFlexUTC(*raw.CreatedAt)
		if err != nil {
			return err
		}
		p.CreatedAt = t
	}
	return nil
}

type DeviceSchema struct {
	ID       string `json:"id"`
	DeviceID string `json:"device_id"`
	Name     string `json:"name"`
	Platform string `json:"platform"`
	Client   string `json:"client"`
}

func (d DeviceSchema) EffectiveID() string {
	if d.DeviceID != "" {
		return d.DeviceID
	}
	return d.ID
}

func decodeArrayOrItems[T any](raw json.RawMessage) ([]T, error) {
	trimmed := bytesTrimLeftSpace(raw)
	if len(trimmed) == 0 {
		return nil, nil
	}
	if trimmed[0] == '[' {
		var list []T
		if err := json.Unmarshal(trimmed, &list); err != nil {
			return nil, err
		}
		return list, nil
	}
	var page struct {
		Items []T `json:"items"`
	}
	if err := json.Unmarshal(trimmed, &page); err != nil {
		return nil, err
	}
	return page.Items, nil
}

func (c *Client) GetPlaySessions(ctx context.Context, limit int) ([]PlaySessionSchema, error) {
	q := url.Values{}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	var raw json.RawMessage
	if err := c.doJSON(ctx, http.MethodGet, "/api/play-sessions", q, nil, &raw); err != nil {
		return nil, err
	}
	out, err := decodeArrayOrItems[PlaySessionSchema](raw)
	if err != nil {
		return nil, fmt.Errorf("decode play sessions: %w", err)
	}
	return out, nil
}

func (c *Client) PostPlaySessions(ctx context.Context, payload PlaySessionIngestPayload) error {
	if len(payload.Sessions) == 0 {
		return nil
	}
	return c.doJSON(ctx, http.MethodPost, "/api/play-sessions", nil, payload, nil)
}

func (c *Client) ListAllSaves(ctx context.Context) ([]SaveSchema, error) {
	var raw json.RawMessage
	if err := c.doJSON(ctx, http.MethodGet, "/api/saves", nil, nil, &raw); err != nil {
		return nil, err
	}
	out, err := decodeArrayOrItems[SaveSchema](raw)
	if err != nil {
		return nil, fmt.Errorf("decode saves: %w", err)
	}
	return out, nil
}

func (c *Client) ListAllStates(ctx context.Context) ([]StateSchema, error) {
	var raw json.RawMessage
	if err := c.doJSON(ctx, http.MethodGet, "/api/states", nil, nil, &raw); err != nil {
		return nil, err
	}
	out, err := decodeArrayOrItems[StateSchema](raw)
	if err != nil {
		return nil, fmt.Errorf("decode states: %w", err)
	}
	return out, nil
}

func (c *Client) ListDevices(ctx context.Context) ([]DeviceSchema, error) {
	var raw json.RawMessage
	if err := c.doJSON(ctx, http.MethodGet, "/api/devices", nil, nil, &raw); err != nil {
		return nil, err
	}
	out, err := decodeArrayOrItems[DeviceSchema](raw)
	if err != nil {
		return nil, fmt.Errorf("decode devices: %w", err)
	}
	return out, nil
}
