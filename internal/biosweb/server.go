package biosweb

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"romm-sync/internal/syncer"
	"romm-sync/internal/version"
)

const (
	DefaultPort = 8766
	IdleTimeout = 15 * time.Minute
)

type Server struct {
	mgr        *syncer.Manager
	coresDir   string
	token      string
	url        string
	port       int
	ln         net.Listener
	httpSrv    *http.Server
	onImported func(syncer.BIOSImportResult)

	mu        sync.Mutex
	closed    bool
	lastTouch time.Time
	done      chan struct{}
}

func (s *Server) URL() string   { return s.url }
func (s *Server) Token() string { return s.token }
func (s *Server) Port() int     { return s.port }

func Start(mgr *syncer.Manager, coresDir string, onImported func(syncer.BIOSImportResult)) (*Server, error) {
	if mgr == nil {
		return nil, fmt.Errorf("syncer manager is required")
	}
	var tb [6]byte
	if _, err := rand.Read(tb[:]); err != nil {
		return nil, fmt.Errorf("generate token: %w", err)
	}
	token := hex.EncodeToString(tb[:])

	ln, err := net.Listen("tcp", fmt.Sprintf(":%d", DefaultPort))
	if err != nil {
		ln, err = net.Listen("tcp", ":0")
		if err != nil {
			return nil, fmt.Errorf("listen local port: %w", err)
		}
	}
	port := ln.Addr().(*net.TCPAddr).Port
	host := detectLANIPv4()
	if host == "" {
		host = "127.0.0.1"
	}

	s := &Server{
		mgr:        mgr,
		coresDir:   coresDir,
		token:      token,
		url:        fmt.Sprintf("http://%s:%d/?t=%s", host, port, token),
		port:       port,
		ln:         ln,
		onImported: onImported,
		lastTouch:  time.Now(),
		done:       make(chan struct{}),
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/", s.handleIndex)
	mux.HandleFunc("/api/overview", s.handleOverview)
	mux.HandleFunc("/api/upload", s.handleUpload)

	s.httpSrv = &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 15 * time.Second,
		WriteTimeout:      3 * time.Minute,
		IdleTimeout:       2 * time.Minute,
	}

	go func() {
		_ = s.httpSrv.Serve(ln)
	}()
	go s.watchIdle()
	return s, nil
}

func (s *Server) watchIdle() {
	tk := time.NewTicker(30 * time.Second)
	defer tk.Stop()
	for {
		select {
		case <-s.done:
			return
		case <-tk.C:
			s.mu.Lock()
			expired := !s.closed && time.Since(s.lastTouch) > IdleTimeout
			s.mu.Unlock()
			if expired {
				_ = s.Close()
				return
			}
		}
	}
}

func (s *Server) touch() {
	s.mu.Lock()
	s.lastTouch = time.Now()
	s.mu.Unlock()
}

func (s *Server) Close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	close(s.done)
	s.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	return s.httpSrv.Shutdown(ctx)
}

func (s *Server) checkToken(r *http.Request) bool {
	if q := strings.TrimSpace(r.URL.Query().Get("t")); q != "" && q == s.token {
		return true
	}
	if h := strings.TrimSpace(r.Header.Get("X-RomM-Token")); h != "" && h == s.token {
		return true
	}
	if ck, err := r.Cookie("romm_bios_token"); err == nil && ck.Value == s.token {
		return true
	}
	return false
}

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	if !s.checkToken(r) {
		http.Error(w, "Invalid or expired upload link. Please rescan the QR code on your device.", http.StatusForbidden)
		return
	}
	s.touch()
	http.SetCookie(w, &http.Cookie{
		Name:     "romm_bios_token",
		Value:    s.token,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(strings.ReplaceAll(indexHTML, "__VERSION__", version.AppVersion)))
}

func (s *Server) handleOverview(w http.ResponseWriter, r *http.Request) {
	if !s.checkToken(r) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "invalid token"})
		return
	}
	s.touch()
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	ov, err := s.mgr.BuildBIOSOverview(ctx, s.coresDir, false, s.mgr.IsOnline())
	if ov == nil {
		ov = &syncer.BIOSOverview{}
	}
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"overview": ov, "warning": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"overview": ov})
}

func (s *Server) handleUpload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "POST required"})
		return
	}
	if !s.checkToken(r) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "invalid or expired token"})
		return
	}
	s.touch()

	// Allow multipart overhead (1 MiB) beyond the 64 MiB BIOS file cap.
	r.Body = http.MaxBytesReader(w, r.Body, syncer.MaxBIOSUploadBytes+1024*1024)
	mr, err := r.MultipartReader()
	if err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "Upload exceeds 64 MB limit"})
			return
		}
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid multipart upload: " + err.Error()})
		return
	}

	uploadToServer := true
	allowOverwrite := false
	allowCustom := false
	subDir := ""
	platformID := 0
	var result *syncer.BIOSImportResult
	var importErr error
	gotFile := false

	for {
		part, pErr := mr.NextPart()
		if pErr != nil {
			if pErr.Error() == "EOF" {
				break
			}
			var mbe *http.MaxBytesError
			if errors.As(pErr, &mbe) {
				writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "Upload exceeds 64 MB limit"})
				return
			}
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Read upload stream: " + pErr.Error()})
			return
		}
		name := part.FormName()
		if name == "file" && part.FileName() != "" {
			gotFile = true
			ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
			result, importErr = s.mgr.ImportBIOSFileFromStreamWithOpts(ctx, part.FileName(), part, platformID, subDir, uploadToServer, allowOverwrite, allowCustom)
			cancel()
			_ = part.Close()
			continue
		}
		buf := make([]byte, 256)
		n, _ := part.Read(buf)
		val := strings.TrimSpace(string(buf[:n]))
		_ = part.Close()
		switch name {
		case "upload_server":
			uploadToServer = val == "1" || strings.EqualFold(val, "true") || strings.EqualFold(val, "on")
		case "allow_overwrite":
			allowOverwrite = val == "1" || strings.EqualFold(val, "true") || strings.EqualFold(val, "on")
		case "allow_custom":
			allowCustom = val == "1" || strings.EqualFold(val, "true") || strings.EqualFold(val, "on")
		case "sub_dir":
			subDir = val
		case "platform_id":
			if v, err := strconv.Atoi(val); err == nil && v > 0 {
				platformID = v
			}
		}
	}

	if !gotFile {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "No BIOS file received"})
		return
	}
	if importErr != nil {
		status := http.StatusBadRequest
		switch {
		case errors.Is(importErr, syncer.ErrBIOSTooLarge):
			status = http.StatusRequestEntityTooLarge
		case errors.Is(importErr, syncer.ErrBIOSOverwriteVerified):
			status = http.StatusConflict
		case errors.Is(importErr, syncer.ErrBIOSInvalidFormat), errors.Is(importErr, syncer.ErrBIOSEmpty):
			status = http.StatusBadRequest
		default:
			status = http.StatusInternalServerError
		}
		writeJSON(w, status, map[string]any{"error": importErr.Error(), "result": result})
		return
	}
	if s.onImported != nil && result != nil {
		s.onImported(*result)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "result": result})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func detectLANIPv4() string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return ""
	}
	var fallback string
	for _, ifc := range ifaces {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := ifc.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			var ip net.IP
			switch v := a.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}
			ip4 := ip.To4()
			if ip4 == nil || ip4.IsLoopback() {
				continue
			}
			if ip4.IsPrivate() {
				return ip4.String()
			}
			if fallback == "" {
				fallback = ip4.String()
			}
		}
	}
	return fallback
}

const indexHTML = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>RomM-Sync BIOS Upload</title>
<style>
  :root { color-scheme: dark; --bg:#0e121a; --card:#171d29; --border:#2a3448; --text:#eef2f8; --muted:#9aa6bd; --accent:#5f8cff; --ok:#2ea043; --warn:#d29922; --err:#e5534b; }
  * { box-sizing:border-box; }
  body { margin:0; font-family:system-ui,-apple-system,Segoe UI,Roboto,sans-serif; background:var(--bg); color:var(--text); padding:16px; }
  .wrap { max-width:640px; margin:0 auto; }
  h1 { font-size:20px; margin:0 0 4px; }
  .sub { color:var(--muted); font-size:13px; margin-bottom:16px; }
  .card { background:var(--card); border:1px solid var(--border); border-radius:12px; padding:14px; margin-bottom:12px; }
  .drop { border:2px dashed var(--border); border-radius:10px; padding:18px; text-align:center; cursor:pointer; }
  .drop.drag { border-color:var(--accent); background:rgba(95,140,255,.08); }
  input[type=file] { width:100%; margin-top:10px; color:var(--text); }
  label.opt { display:flex; gap:8px; align-items:center; font-size:13px; color:var(--muted); margin-top:10px; }
  button { width:100%; margin-top:12px; padding:11px 14px; border:0; border-radius:8px; background:var(--accent); color:#fff; font-weight:600; font-size:14px; cursor:pointer; }
  button:disabled { opacity:.5; cursor:not-allowed; }
  .bar { height:8px; background:#0b0e14; border-radius:99px; overflow:hidden; margin-top:10px; display:none; }
  .bar > div { height:100%; width:0%; background:var(--accent); transition:width .1s; }
  .msg { font-size:13px; margin-top:10px; padding:10px; border-radius:8px; display:none; }
  .msg.ok { display:block; background:rgba(46,160,67,.16); color:#7ee787; border:1px solid rgba(46,160,67,.4); }
  .msg.warn { display:block; background:rgba(210,153,34,.16); color:#f2cc60; border:1px solid rgba(210,153,34,.4); }
  .msg.err { display:block; background:rgba(229,83,75,.16); color:#ff9492; border:1px solid rgba(229,83,75,.4); }
  .emu { border-top:1px solid var(--border); padding-top:10px; margin-top:10px; }
  .emu:first-child { border-top:0; padding-top:0; margin-top:0; }
  .row { display:flex; justify-content:space-between; align-items:center; gap:8px; }
  .pill { font-size:11px; font-weight:700; padding:2px 8px; border-radius:99px; background:#243046; color:var(--text); white-space:nowrap; }
  .pill.ok { background:rgba(46,160,67,.25); color:#7ee787; }
  .pill.warn { background:rgba(210,153,34,.25); color:#f2cc60; }
  .pill.err { background:rgba(229,83,75,.25); color:#ff9492; }
  .meta { font-size:12px; color:var(--muted); margin-top:4px; }
</style>
</head>
<body>
<div class="wrap">
  <h1>RomM-Sync BIOS Upload</h1>
  <div class="sub">v__VERSION__ · Local LAN transfer · Max 64 MB per file (.bin, .rom, .bios, .img, .pce, .sms, .gg, neogeo.zip)</div>

  <div class="card">
    <div id="drop" class="drop">
      <div>Select or drop your own BIOS file here</div>
      <input id="file" type="file">
    </div>
    <label class="opt"><input id="upSrv" type="checkbox" checked> Also upload to RomM server (for syncing to other devices)</label>
    <label class="opt"><input id="allowOv" type="checkbox"> Allow replacing a verified official BIOS with a mismatched file</label>
    <label class="opt"><input id="allowCu" type="checkbox"> Allow custom / unknown BIOS file</label>
    <label class="opt">Subfolder: <select id="subDir" style="margin-left:6px;background:#0e121a;color:#eef2f8;border:1px solid #2a3448;border-radius:6px;padding:4px 8px"><option value="">Root (bios/)</option><option value="dc">dc/</option><option value="fbneo">fbneo/</option><option value="neocd">neocd/</option><option value="pcsx2">pcsx2/</option><option value="PPSSPP">PPSSPP/</option></select></label>
    <button id="btn">Upload BIOS</button>
    <div id="bar" class="bar"><div id="fill"></div></div>
    <div id="msg" class="msg"></div>
  </div>

  <div class="card">
    <div class="row" style="margin-bottom:6px"><strong>Emulators &amp; BIOS Status</strong><span id="sum" class="meta">Loading...</span></div>
    <div id="list" class="meta">Scanning device...</div>
  </div>
</div>
<script>
const msgEl = document.getElementById('msg');
const barEl = document.getElementById('bar');
const fillEl = document.getElementById('fill');
const btn = document.getElementById('btn');
const fileEl = document.getElementById('file');
const drop = document.getElementById('drop');

function showMsg(kind, text) { msgEl.className = 'msg ' + kind; msgEl.textContent = text; }
function pillClass(st) {
  st = (st || '').toUpperCase();
  if (st === 'READY' || st === 'MATCH' || st === 'IN RETROARCH' || st === 'NOT REQUIRED') return 'pill ok';
  if (st === 'MISSING' || st === 'BIOS DIFF' || st === 'CORE MISSING') return 'pill err';
  return 'pill warn';
}
async function loadOverview() {
  try {
    const r = await fetch('/api/overview', { credentials: 'same-origin' });
    const d = await r.json();
    const ov = d.overview || {};
    document.getElementById('sum').textContent = 'Cores ' + (ov.cores_ready||0) + '/' + (ov.cores_total||0) + ' · BIOS ' + (ov.bios_ready||0) + '/' + (ov.bios_total||0);
    const list = document.getElementById('list');
    const emus = ov.emulators || [];
    if (!emus.length) { list.textContent = 'No platforms synced yet.'; return; }
    list.innerHTML = emus.map(e => {
      const files = (e.bios_entries || []).map(b => b.file_name + (b.has_local ? (b.local_verified ? ' (verified)' : ' (local)') : ' (missing)')).join(', ');
      return '<div class="emu"><div class="row"><strong>' + e.display_name + '</strong><span class="' + pillClass(e.overall_status) + '">' + e.overall_status + '</span></div>' +
             '<div class="meta">Core: ' + (e.core_status||'-') + ' · BIOS: ' + (e.bios_status||'-') + '</div>' +
             (files ? '<div class="meta">' + files + '</div>' : '') + '</div>';
    }).join('');
  } catch (e) {
    document.getElementById('list').textContent = 'Failed to load status: ' + e;
  }
}

['dragenter','dragover'].forEach(ev => drop.addEventListener(ev, e => { e.preventDefault(); drop.classList.add('drag'); }));
['dragleave','drop'].forEach(ev => drop.addEventListener(ev, e => { e.preventDefault(); drop.classList.remove('drag'); }));
drop.addEventListener('drop', e => { if (e.dataTransfer.files.length) fileEl.files = e.dataTransfer.files; });

btn.addEventListener('click', () => {
  const f = fileEl.files[0];
  if (!f) { showMsg('err', 'Please choose a BIOS file first.'); return; }
  if (f.size === 0) { showMsg('err', 'Selected file is empty (0 bytes).'); return; }
  if (f.size > 64 * 1024 * 1024) { showMsg('err', 'File exceeds the 64 MB limit.'); return; }

  const fd = new FormData();
  fd.append('upload_server', document.getElementById('upSrv').checked ? '1' : '0');
  fd.append('allow_overwrite', document.getElementById('allowOv').checked ? '1' : '0');
  fd.append('allow_custom', document.getElementById('allowCu').checked ? '1' : '0');
  fd.append('sub_dir', document.getElementById('subDir').value || '');
  fd.append('file', f);

  btn.disabled = true;
  barEl.style.display = 'block';
  fillEl.style.width = '0%';
  showMsg('warn', 'Uploading ' + f.name + '...');

  const xhr = new XMLHttpRequest();
  xhr.open('POST', '/api/upload');
  xhr.upload.onprogress = e => { if (e.lengthComputable) fillEl.style.width = Math.round(e.loaded * 100 / e.total) + '%'; };
  xhr.onload = () => {
    btn.disabled = false;
    let body = {};
    try { body = JSON.parse(xhr.responseText || '{}'); } catch {}
    if (xhr.status >= 200 && xhr.status < 300) {
      const res = body.result || {};
      const lines = ['Saved ' + (res.file_name || f.name) + ' (' + (res.verified ? 'verified official' : (res.is_known_bios ? 'unverified dump' : 'saved')) + ')'];
      if (res.warning) lines.push(res.warning);
      if (res.server_uploaded) lines.push('Uploaded to RomM server.');
      if (res.server_warning) lines.push(res.server_warning);
      showMsg((res.warning || res.server_warning) ? 'warn' : 'ok', lines.join(' '));
      fileEl.value = '';
      loadOverview();
    } else {
      showMsg('err', body.error || ('Upload failed (HTTP ' + xhr.status + ')'));
    }
  };
  xhr.onerror = () => { btn.disabled = false; showMsg('err', 'Network error during upload.'); };
  xhr.send(fd);
});

loadOverview();
</script>
</body>
</html>`
