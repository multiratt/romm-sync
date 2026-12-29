package websetup

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"romm-sync/internal/config"
	"romm-sync/internal/romm"
	"romm-sync/internal/version"
)

const DefaultPort = 8765

type SavedResult struct {
	ServerURL           string
	InsecureSkipVerify  bool
	DeviceName          string
	AuthType            string // "bearer" | "basic"
	Token               string
	Username            string
	Password            string
	DeviceID            string
	AutoSyncOnStartup   bool
	AutoSyncOnReconnect bool
	AutoSyncOnPlay      bool
	SyncStates          bool
}

type Server struct {
	cfg      *config.Config
	listener net.Listener
	httpSrv  *http.Server
	localIP  string
	port     int
	token    string

	onStatus func(string)
	onSaved  func(SavedResult)

	mu      sync.Mutex
	stopped bool
}

func DetectLocalIP() string {
	// 1. Preferred: UDP dial trick picks the active outbound LAN interface IP without sending traffic.
	if conn, err := net.DialTimeout("udp4", "1.1.1.1:80", 200*time.Millisecond); err == nil {
		if la, ok := conn.LocalAddr().(*net.UDPAddr); ok && la.IP != nil && !la.IP.IsLoopback() {
			ip := la.IP.To4()
			_ = conn.Close()
			if ip != nil {
				return ip.String()
			}
		}
		_ = conn.Close()
	}

	// 2. Fallback: scan interfaces, preferring wlan* / eth* non-loopback IPv4.
	ifaces, err := net.Interfaces()
	if err != nil {
		return ""
	}
	var fallback string
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			ipNet, ok := addr.(*net.IPNet)
			if !ok || ipNet.IP == nil || ipNet.IP.IsLoopback() {
				continue
			}
			v4 := ipNet.IP.To4()
			if v4 == nil || v4.IsLinkLocalUnicast() {
				continue
			}
			if strings.HasPrefix(iface.Name, "wlan") || strings.HasPrefix(iface.Name, "eth") || strings.HasPrefix(iface.Name, "en") {
				return v4.String()
			}
			if fallback == "" {
				fallback = v4.String()
			}
		}
	}
	return fallback
}

func randomToken() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func Start(cfg *config.Config, onStatus func(msg string), onSaved func(res SavedResult)) (*Server, error) {
	return startWithAddr(cfg, fmt.Sprintf("0.0.0.0:%d", DefaultPort), onStatus, onSaved)
}

func startWithAddr(cfg *config.Config, addr string, onStatus func(msg string), onSaved func(res SavedResult)) (*Server, error) {
	ln, err := net.Listen("tcp", addr)
	if err != nil && addr != "0.0.0.0:0" {
		ln, err = net.Listen("tcp", "0.0.0.0:0")
	}
	if err != nil {
		return nil, fmt.Errorf("listen web setup: %w", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	s := &Server{
		cfg:      cfg,
		listener: ln,
		localIP:  DetectLocalIP(),
		port:     port,
		token:    randomToken(),
		onStatus: onStatus,
		onSaved:  onSaved,
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /", s.requireToken(s.handleIndex))
	mux.HandleFunc("POST /api/test", s.requireToken(s.handleTest))
	mux.HandleFunc("POST /api/device-auth/init", s.requireToken(s.handleDeviceAuthInit))
	mux.HandleFunc("POST /api/device-auth/poll", s.requireToken(s.handleDeviceAuthPoll))
	mux.HandleFunc("POST /api/save", s.requireToken(s.handleSave))

	s.httpSrv = &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		_ = s.httpSrv.Serve(ln)
	}()
	return s, nil
}

func (s *Server) LocalIP() string { return s.localIP }
func (s *Server) Port() int       { return s.port }
func (s *Server) Token() string   { return s.token }

func (s *Server) URL() string {
	ip := s.localIP
	if ip == "" {
		return ""
	}
	return fmt.Sprintf("http://%s:%d/?t=%s", ip, s.port, s.token)
}

func (s *Server) Stop() {
	s.mu.Lock()
	if s.stopped {
		s.mu.Unlock()
		return
	}
	s.stopped = true
	s.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = s.httpSrv.Shutdown(ctx)
}

func (s *Server) emitStatus(msg string) {
	if s.onStatus != nil {
		s.onStatus(msg)
	}
}

func (s *Server) requireToken(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tok := r.URL.Query().Get("t")
		if tok == "" {
			tok = r.Header.Get("X-Setup-Token")
		}
		if tok != s.token {
			http.Error(w, "Invalid or missing setup token. Please rescan the QR code on your ROCKNIX Handheld.", http.StatusForbidden)
			return
		}
		next(w, r)
	}
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	s.emitStatus("Phone opened setup page...")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	page := strings.ReplaceAll(setupHTMLTemplate, "__SETUP_TOKEN__", s.token)
	page = strings.ReplaceAll(page, "__DEFAULT_SERVER__", htmlEscape(s.cfg.ServerURL))
	page = strings.ReplaceAll(page, "__DEFAULT_DEVICE__", htmlEscape(s.cfg.DeviceName))
	page = strings.ReplaceAll(page, "__DEFAULT_USER__", htmlEscape(s.cfg.Username))
	page = strings.ReplaceAll(page, "__SKIP_TLS__", boolChecked(s.cfg.InsecureSkipVerify))
	page = strings.ReplaceAll(page, "__SYNC_STARTUP__", boolChecked(s.cfg.AutoSyncOnStartup))
	page = strings.ReplaceAll(page, "__SYNC_RECONNECT__", boolChecked(s.cfg.AutoSyncOnReconnect))
	page = strings.ReplaceAll(page, "__SYNC_PLAY__", boolChecked(s.cfg.AutoSyncOnPlay))
	page = strings.ReplaceAll(page, "__SYNC_STATES__", boolChecked(s.cfg.SyncStates))
	_, _ = w.Write([]byte(page))
}

type testReq struct {
	ServerURL          string `json:"server_url"`
	InsecureSkipVerify bool   `json:"insecure_skip_verify"`
}

func (s *Server) handleTest(w http.ResponseWriter, r *http.Request) {
	var req testReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "Invalid JSON"})
		return
	}
	u := strings.TrimRight(strings.TrimSpace(req.ServerURL), "/")
	if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "URL must start with http:// or https://"})
		return
	}
	c := romm.NewClient(u, req.InsecureSkipVerify)
	ver, err := c.Heartbeat(r.Context())
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "version": ver})
}

type deviceAuthInitReq struct {
	ServerURL          string `json:"server_url"`
	InsecureSkipVerify bool   `json:"insecure_skip_verify"`
	DeviceName         string `json:"device_name"`
}

func (s *Server) handleDeviceAuthInit(w http.ResponseWriter, r *http.Request) {
	var req deviceAuthInitReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "Invalid JSON"})
		return
	}
	u := strings.TrimRight(strings.TrimSpace(req.ServerURL), "/")
	devName := strings.TrimSpace(req.DeviceName)
	if devName == "" {
		devName = s.cfg.DeviceName
	}
	c := romm.NewClient(u, req.InsecureSkipVerify)
	resp, err := c.InitDeviceAuth(r.Context(), romm.DeviceAuthInitRequest{
		ClientDeviceIdentifier: s.cfg.ClientDeviceID,
		Name:                   devName,
		Client:                 "romm-rocknix",
		Platform:               "ROCKNIX",
		ClientVersion:          version.AppVersion,
		RequestedScopes:        romm.DeviceAuthScopes,
	})
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":          true,
		"device_code": resp.DeviceCode,
		"user_code":   resp.UserCode,
		"verify_url":  u + resp.VerificationPathComplete,
		"interval":    resp.Interval,
		"expires_in":  resp.ExpiresIn,
	})
}

type deviceAuthPollReq struct {
	ServerURL          string `json:"server_url"`
	InsecureSkipVerify bool   `json:"insecure_skip_verify"`
	DeviceCode         string `json:"device_code"`
}

func (s *Server) handleDeviceAuthPoll(w http.ResponseWriter, r *http.Request) {
	var req deviceAuthPollReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "Invalid JSON"})
		return
	}
	u := strings.TrimRight(strings.TrimSpace(req.ServerURL), "/")
	c := romm.NewClient(u, req.InsecureSkipVerify)
	tok, state, err := c.PollDeviceToken(r.Context(), req.DeviceCode)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "state": "error", "error": err.Error()})
		return
	}
	switch state {
	case romm.PollPending:
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "state": "pending"})
	case romm.PollSlowDown:
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "state": "slow_down"})
	case romm.PollDenied:
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "state": "denied", "error": "Pairing denied on RomM"})
	case romm.PollExpired:
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "state": "expired", "error": "Pairing code expired"})
	case romm.PollSuccess:
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":           true,
			"state":        "approved",
			"access_token": tok.AccessToken,
			"device_id":    tok.DeviceID,
		})
	}
}

type saveReq struct {
	ServerURL           string `json:"server_url"`
	InsecureSkipVerify  bool   `json:"insecure_skip_verify"`
	DeviceName          string `json:"device_name"`
	AuthMethod          string `json:"auth_method"` // "password" | "code" | "token" | "device"
	Username            string `json:"username"`
	Password            string `json:"password"`
	PairCode            string `json:"pair_code"`
	Token               string `json:"token"`
	DeviceID            string `json:"device_id"`
	AutoSyncOnStartup   bool   `json:"auto_sync_on_startup"`
	AutoSyncOnReconnect bool   `json:"auto_sync_on_reconnect"`
	AutoSyncOnPlay      bool   `json:"auto_sync_on_play"`
	SyncStates          bool   `json:"sync_states"`
}

func (s *Server) handleSave(w http.ResponseWriter, r *http.Request) {
	var req saveReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "Invalid JSON"})
		return
	}
	serverURL := strings.TrimRight(strings.TrimSpace(req.ServerURL), "/")
	if !strings.HasPrefix(serverURL, "http://") && !strings.HasPrefix(serverURL, "https://") {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": "Server URL must start with http:// or https://"})
		return
	}
	devName := strings.TrimSpace(req.DeviceName)
	if devName == "" {
		devName = config.DefaultDeviceName
	}

	s.emitStatus("Connecting from ROCKNIX Handheld to RomM...")
	c := romm.NewClient(serverURL, req.InsecureSkipVerify)

	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()

	res := SavedResult{
		ServerURL:           serverURL,
		InsecureSkipVerify:  req.InsecureSkipVerify,
		DeviceName:          devName,
		DeviceID:            strings.TrimSpace(req.DeviceID),
		AutoSyncOnStartup:   req.AutoSyncOnStartup,
		AutoSyncOnReconnect: req.AutoSyncOnReconnect,
		AutoSyncOnPlay:      req.AutoSyncOnPlay,
		SyncStates:          req.SyncStates,
	}

	switch req.AuthMethod {
	case "password":
		if strings.TrimSpace(req.Username) == "" || req.Password == "" {
			writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": "Please enter both Username and Password"})
			return
		}
		tok, authType, err := c.LoginPassword(ctx, strings.TrimSpace(req.Username), req.Password)
		if err != nil {
			s.emitStatus("Login failed: " + err.Error())
			writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": "Login failed: " + err.Error()})
			return
		}
		res.AuthType = authType
		res.Token = tok
		res.Username = strings.TrimSpace(req.Username)
		res.Password = req.Password

	case "code":
		if strings.TrimSpace(req.PairCode) == "" {
			writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": "Please enter a Pairing Code"})
			return
		}
		tok, err := c.ExchangeClientToken(ctx, req.PairCode)
		if err != nil {
			s.emitStatus("Code exchange failed: " + err.Error())
			writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": "Invalid pairing code: " + err.Error()})
			return
		}
		c.SetBearerToken(tok.RawToken)
		res.AuthType = "bearer"
		res.Token = tok.RawToken

	case "token", "device":
		tok := strings.TrimSpace(req.Token)
		if tok == "" {
			writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": "Please paste an API / Client Token"})
			return
		}
		c.SetBearerToken(tok)
		if _, err := c.GetPlatforms(ctx); err != nil {
			s.emitStatus("Token check failed: " + err.Error())
			writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": "Token rejected: " + err.Error()})
			return
		}
		res.AuthType = "bearer"
		res.Token = tok

	default:
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": "Unknown auth method"})
		return
	}

	if res.DeviceID == "" {
		if d, err := c.RegisterDevice(ctx, romm.DeviceCreatePayload{
			Name:          devName,
			Platform:      "ROCKNIX",
			Client:        "romm-rocknix",
			ClientVersion: version.AppVersion,
			SyncMode:      "api",
			AllowExisting: true,
		}); err == nil {
			res.DeviceID = d.DeviceID
		}
	}

	userName := res.Username
	if u, err := c.GetCurrentUser(ctx); err == nil && u.Username != "" {
		userName = u.Username
	}

	s.emitStatus("Saved! Loading library from RomM...")
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":        true,
		"device_id": res.DeviceID,
		"username":  userName,
	})

	if s.onSaved != nil {
		go s.onSaved(res)
	}
}

func htmlEscape(s string) string {
	r := strings.NewReplacer(`&`, `&amp;`, `"`, `&quot;`, `<`, `&lt;`, `>`, `&gt;`)
	return r.Replace(s)
}

func boolChecked(b bool) string {
	if b {
		return "checked"
	}
	return ""
}

const setupHTMLTemplate = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1,maximum-scale=1">
<title>RomM-Sync Setup (ROCKNIX Handheld)</title>
<style>
  :root { --bg:#0d1117; --card:#161b24; --in:#0b0f16; --bd:#2f3a4f; --ac:#58c4dd; --ok:#2ea066; --err:#da4f49; --tx:#ebf0f6; --mu:#8e9bae; }
  * { box-sizing:border-box; }
  body { margin:0; padding:16px; background:var(--bg); color:var(--tx); font-family:-apple-system,BlinkMacSystemFont,"Segoe UI",Roboto,sans-serif; }
  .wrap { max-width:460px; margin:0 auto; }
  h1 { font-size:20px; margin:4px 0 4px; color:var(--ac); }
  p.sub { margin:0 0 16px; font-size:13px; color:var(--mu); }
  .card { background:var(--card); border:1px solid var(--bd); border-radius:12px; padding:14px; margin-bottom:12px; }
  label { display:block; font-size:12px; color:var(--mu); margin:8px 0 4px; font-weight:600; }
  input[type=text], input[type=url], input[type=password] {
    width:100%; padding:11px 12px; border-radius:8px; border:1px solid var(--bd);
    background:var(--in); color:var(--tx); font-size:15px; outline:none;
  }
  input:focus { border-color:var(--ac); }
  .row { display:flex; gap:8px; align-items:center; }
  .check { display:flex; align-items:center; gap:8px; margin:8px 0; font-size:14px; color:var(--tx); }
  .check input { width:18px; height:18px; accent-color:var(--ac); }
  .tabs { display:grid; grid-template-columns:1fr 1fr; gap:6px; margin-bottom:10px; }
  .tab { padding:9px; border-radius:8px; border:1px solid var(--bd); background:var(--in); color:var(--mu); font-size:13px; font-weight:600; cursor:pointer; text-align:center; }
  .tab.active { background:var(--ac); color:#0b0f16; border-color:var(--ac); }
  button.btn {
    width:100%; padding:13px; border:0; border-radius:10px; font-size:15px; font-weight:700; cursor:pointer;
    background:var(--ac); color:#0b0f16; margin-top:8px;
  }
  button.btn.sec { background:#273244; color:var(--tx); padding:10px; font-size:13px; margin-top:8px; }
  button.btn:disabled { opacity:.55; }
  .msg { padding:10px 12px; border-radius:8px; font-size:13px; margin-top:10px; display:none; word-break:break-word; }
  .msg.ok { display:block; background:#143826; color:#7de2ad; border:1px solid var(--ok); }
  .msg.err { display:block; background:#3d1d1c; color:#f79a96; border:1px solid var(--err); }
  .msg.info { display:block; background:#162d3a; color:#9de0f0; border:1px solid var(--ac); }
  .hidden { display:none; }
  a.approve { display:block; margin:8px 0; padding:11px; text-align:center; background:var(--ok); color:#fff; border-radius:8px; text-decoration:none; font-weight:700; }
</style>
</head>
<body>
<div class="wrap">
  <h1>RomM-Sync Setup</h1>
  <p class="sub">Configure your RomM server &amp; login for ROCKNIX Handheld</p>

  <div class="card">
    <label>RomM Server URL</label>
    <input id="server_url" type="url" placeholder="http://192.168.1.50:8080" value="__DEFAULT_SERVER__" autocapitalize="none" autocorrect="off">
    <label>Device Name</label>
    <input id="device_name" type="text" value="__DEFAULT_DEVICE__">
    <label class="check"><input id="skip_tls" type="checkbox" __SKIP_TLS__> Skip SSL/TLS Verification (Self-Signed HTTPS)</label>
    <button class="btn sec" id="btn_test" type="button">Test Connection</button>
    <div id="test_msg" class="msg"></div>
  </div>

  <div class="card">
    <label style="margin-top:0">Login Method</label>
    <div class="tabs">
      <button class="tab active" type="button" data-m="password">Username / Pass</button>
      <button class="tab" type="button" data-m="device">RomM Web Approve (5.x)</button>
      <button class="tab" type="button" data-m="code">Pairing Code</button>
      <button class="tab" type="button" data-m="token">API Token</button>
    </div>

    <div id="pane_password">
      <label>Username</label>
      <input id="username" type="text" value="__DEFAULT_USER__" autocapitalize="none" autocorrect="off">
      <label>Password</label>
      <input id="password" type="password" placeholder="RomM password">
    </div>

    <div id="pane_device" class="hidden">
      <p class="sub" style="margin-bottom:8px">For RomM 5.0+: generate a one-click approval link for your RomM web UI</p>
      <button class="btn sec" id="btn_dev_init" type="button">Generate Approval Link</button>
      <div id="dev_box" class="msg"></div>
    </div>

    <div id="pane_code" class="hidden">
      <label>Pairing Code (from RomM Web UI)</label>
      <input id="pair_code" type="text" placeholder="ABCD-1234" autocapitalize="characters">
    </div>

    <div id="pane_token" class="hidden">
      <label>Bearer / Client Token</label>
      <input id="token" type="text" placeholder="Paste token here" autocapitalize="none" autocorrect="off">
    </div>
  </div>

  <div class="card">
    <label style="margin-top:0">Sync Options</label>
    <label class="check"><input id="sync_startup" type="checkbox" __SYNC_STARTUP__> Auto-Sync on Startup</label>
    <label class="check"><input id="sync_reconnect" type="checkbox" __SYNC_RECONNECT__> Auto-Sync on Reconnect (Offline -&gt; Online)</label>
    <label class="check"><input id="sync_play" type="checkbox" __SYNC_PLAY__> Auto-Sync Before &amp; After Play</label>
    <label class="check"><input id="sync_states" type="checkbox" __SYNC_STATES__> Sync Save States (+ Thumbnails)</label>
    <button class="btn" id="btn_save" type="button">Save &amp; Connect</button>
    <div id="save_msg" class="msg"></div>
  </div>
</div>

<script>
const TOKEN = "__SETUP_TOKEN__";
let authMethod = "password";
let pollTimer = null;
let approvedToken = "";
let approvedDeviceID = "";

function qs(id){ return document.getElementById(id); }
function show(el, cls, txt){ el.className = "msg " + cls; el.innerHTML = txt; }
async function post(path, body){
  const r = await fetch(path + "?t=" + encodeURIComponent(TOKEN), {
    method: "POST",
    headers: { "Content-Type": "application/json", "X-Setup-Token": TOKEN },
    body: JSON.stringify(body)
  });
  return await r.json();
}

document.querySelectorAll(".tab").forEach(btn => {
  btn.onclick = () => {
    authMethod = btn.dataset.m;
    document.querySelectorAll(".tab").forEach(b => b.classList.toggle("active", b === btn));
    ["password","device","code","token"].forEach(m => qs("pane_"+m).classList.toggle("hidden", m !== authMethod));
  };
});

qs("btn_test").onclick = async () => {
  const el = qs("test_msg");
  show(el, "info", "Testing connection from ROCKNIX Handheld...");
  try {
    const res = await post("/api/test", {
      server_url: qs("server_url").value.trim(),
      insecure_skip_verify: qs("skip_tls").checked
    });
    if (res.ok) show(el, "ok", "Connection OK! RomM v" + (res.version || "?"));
    else show(el, "err", "Connection failed: " + (res.error || "Unknown error"));
  } catch (e) { show(el, "err", "Error: " + e); }
};

qs("btn_dev_init").onclick = async () => {
  if (pollTimer) clearInterval(pollTimer);
  const box = qs("dev_box");
  show(box, "info", "Requesting pairing code from RomM...");
  try {
    const res = await post("/api/device-auth/init", {
      server_url: qs("server_url").value.trim(),
      insecure_skip_verify: qs("skip_tls").checked,
      device_name: qs("device_name").value.trim()
    });
    if (!res.ok) { show(box, "err", "Failed: " + res.error); return; }
    show(box, "info", 'Code: <b>' + res.user_code + '</b><a class="approve" target="_blank" href="' + res.verify_url + '">Open Approval Page on RomM</a>Waiting for approval...');
    const interval = Math.max(2, res.interval || 2) * 1000;
    pollTimer = setInterval(async () => {
      try {
        const pr = await post("/api/device-auth/poll", {
          server_url: qs("server_url").value.trim(),
          insecure_skip_verify: qs("skip_tls").checked,
          device_code: res.device_code
        });
        if (pr.state === "approved") {
          clearInterval(pollTimer);
          approvedToken = pr.access_token;
          approvedDeviceID = pr.device_id;
          show(box, "ok", "Approved! Saving to ROCKNIX Handheld...");
          await doSave();
        } else if (pr.state === "denied" || pr.state === "expired" || pr.state === "error") {
          clearInterval(pollTimer);
          show(box, "err", pr.error || pr.state);
        }
      } catch (e) {}
    }, interval);
  } catch (e) { show(box, "err", "Error: " + e); }
};

async function doSave() {
  const el = qs("save_msg");
  const btn = qs("btn_save");
  btn.disabled = true;
  show(el, "info", "Verifying and saving to ROCKNIX Handheld...");
  try {
    const payload = {
      server_url: qs("server_url").value.trim(),
      insecure_skip_verify: qs("skip_tls").checked,
      device_name: qs("device_name").value.trim(),
      auth_method: authMethod,
      username: qs("username").value.trim(),
      password: qs("password").value,
      pair_code: qs("pair_code").value.trim(),
      token: authMethod === "device" ? approvedToken : qs("token").value.trim(),
      device_id: authMethod === "device" ? approvedDeviceID : "",
      auto_sync_on_startup: qs("sync_startup").checked,
      auto_sync_on_reconnect: qs("sync_reconnect").checked,
      auto_sync_on_play: qs("sync_play").checked,
      sync_states: qs("sync_states").checked
    };
    const res = await post("/api/save", payload);
    if (res.ok) {
      show(el, "ok", "Saved! Connected as <b>" + (res.username || "user") + "</b> — you can close this page and play on your ROCKNIX Handheld.");
    } else {
      show(el, "err", res.error || "Failed to save settings");
      btn.disabled = false;
    }
  } catch (e) {
    show(el, "err", "Error: " + e);
    btn.disabled = false;
  }
}

qs("btn_save").onclick = doSave;
</script>
</body>
</html>
`
