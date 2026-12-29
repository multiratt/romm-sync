package ui

import (
	"context"
	"image"
	"log"
	"strings"
	"time"

	"github.com/skip2/go-qrcode"

	"romm-sync/internal/config"
	"romm-sync/internal/romm"
	"romm-sync/internal/version"
	"romm-sync/internal/ui/gfx"
	"romm-sync/internal/websetup"
)

type setupTab int

const (
	tabQR setupTab = iota
	tabCode
	tabPassword
)

type setupState struct {
	manualMode bool
	tab        setupTab
	serverURL  string
	skipTLS    bool
	pairCode   string
	username   string
	password   string
	cursor     int
	statusMsg  string
	userCode   string
	verifyURL  string
	qrImg      image.Image
	polling    bool
	cancelPoll context.CancelFunc

	// Phone QR Web Setup Server
	webSrv      *websetup.Server
	phoneURL    string
	phoneQR     image.Image
	phoneIP     string
	phoneStatus string
	backOnceAt  time.Time
}

func newSetupState(cfg *config.Config) *setupState {
	url := cfg.ServerURL
	if url == "" {
		url = "http://"
	}
	return &setupState{
		tab:         tabQR,
		serverURL:   url,
		skipTLS:     cfg.InsecureSkipVerify,
		username:    cfg.Username,
		statusMsg:   "Enter your RomM server URL, then Start Pairing.",
		phoneStatus: "Scan the QR code with your phone to configure",
	}
}

func (a *App) openSetup() {
	a.stopSetupServer()
	a.stopSetupPoll()
	a.setup = newSetupState(a.cfg)
	a.startPhoneSetupServer()
	a.pushScreen(ScreenSetup)
}

func (a *App) startPhoneSetupServer() {
	a.stopSetupServer()
	s := a.setup
	srv, err := websetup.Start(
		a.cfg,
		func(msg string) {
			a.mu.Lock()
			s.phoneStatus = msg
			a.dirty = true
			a.mu.Unlock()
		},
		func(res websetup.SavedResult) {
			// Give the phone's HTTP response a moment to finish cleanly before shutting down.
			go func() {
				time.Sleep(1200 * time.Millisecond)
				a.stopSetupServer()
			}()
			a.finishPhoneSetup(res)
		},
	)
	if err != nil {
		log.Printf("ERROR: start websetup server: %v", err)
		a.mu.Lock()
		s.phoneStatus = "Failed to start setup server: " + err.Error()
		s.phoneURL = ""
		s.phoneQR = nil
		a.dirty = true
		a.mu.Unlock()
		return
	}

	url := srv.URL()
	var qr image.Image
	if url != "" {
		if q, qerr := qrcode.New(url, qrcode.Medium); qerr == nil {
			qr = q.Image(220)
		}
	}

	a.mu.Lock()
	s.webSrv = srv
	s.phoneIP = srv.LocalIP()
	s.phoneURL = url
	s.phoneQR = qr
	if url == "" {
		s.phoneStatus = "No Wi-Fi/LAN IP found — connect Wi-Fi and press Y"
	} else {
		s.phoneStatus = "Waiting for phone on same Wi-Fi..."
	}
	a.dirty = true
	a.mu.Unlock()
	log.Printf("Phone web setup started: ip=%q port=%d", srv.LocalIP(), srv.Port())
}

func (a *App) stopSetupServer() {
	a.mu.Lock()
	srv := a.setup.webSrv
	a.setup.webSrv = nil
	a.mu.Unlock()
	if srv != nil {
		srv.Stop()
	}
}

func (a *App) stopSetupPoll() {
	if a.setup.cancelPoll != nil {
		a.setup.cancelPoll()
		a.setup.cancelPoll = nil
	}
	a.setup.polling = false
}

func (a *App) finishPhoneSetup(res websetup.SavedResult) {
	a.cfg.ServerURL = strings.TrimRight(res.ServerURL, "/")
	a.cfg.InsecureSkipVerify = res.InsecureSkipVerify
	if res.DeviceName != "" {
		a.cfg.DeviceName = res.DeviceName
	}
	a.cfg.AuthType = res.AuthType
	a.cfg.Token = res.Token
	a.cfg.Username = res.Username
	a.cfg.Password = res.Password
	a.cfg.DeviceID = res.DeviceID
	a.cfg.AutoSyncOnStartup = res.AutoSyncOnStartup
	a.cfg.AutoSyncOnReconnect = res.AutoSyncOnReconnect
	a.cfg.AutoSyncOnPlay = res.AutoSyncOnPlay
	a.cfg.SyncStates = res.SyncStates
	_ = a.cfg.Save()

	a.client.SetBaseURL(a.cfg.ServerURL)
	if res.AuthType == "basic" {
		a.client.SetBasicAuth(res.Username, res.Password)
	} else {
		a.client.SetBearerToken(res.Token)
	}

	_, _ = a.mgr.CheckOnline(context.Background())
	_ = a.mgr.RefreshCatalog(context.Background(), nil)
	a.reloadHome()

	a.mu.Lock()
	a.stack = nil
	a.screen = ScreenHome
	a.dirty = true
	a.mu.Unlock()
	a.showToast("Connected via phone!", colSuccess, 3*time.Second)
}

func (a *App) handleSetup(act Action) {
	s := a.setup
	if !s.manualMode {
		switch act {
		case ActionX:
			s.manualMode = true
			s.cursor = 0
		case ActionY:
			a.startPhoneSetupServer()
			a.showToast("QR refreshed", colAccent, 1500*time.Millisecond)
		case ActionBack:
			if a.cfg.IsConfigured() {
				a.stopSetupServer()
				a.popScreen()
			} else if time.Since(s.backOnceAt) < 2*time.Second {
				a.stopSetupServer()
				a.running = false
			} else {
				s.backOnceAt = time.Now()
				a.showToast("Press B again to quit", colWarn, 2*time.Second)
			}
		case ActionSelect:
			if a.cfg.IsConfigured() {
				a.stopSetupServer()
				a.popScreen()
			} else {
				a.stopSetupServer()
				a.running = false
			}
		}
		return
	}

	// Manual On-Device Setup mode
	switch act {
	case ActionL1:
		a.stopSetupPoll()
		s.tab = (s.tab + 2) % 3
		s.cursor = 0
	case ActionR1:
		a.stopSetupPoll()
		s.tab = (s.tab + 1) % 3
		s.cursor = 0
	case ActionBack:
		a.stopSetupPoll()
		s.manualMode = false
		if s.webSrv == nil {
			a.startPhoneSetupServer()
		}
	case ActionUp:
		if s.cursor > 0 {
			s.cursor--
		}
	case ActionDown:
		max := a.setupItemCount()
		if s.cursor < max-1 {
			s.cursor++
		}
	case ActionConfirm:
		a.activateSetupItem()
	}
}

func (a *App) setupItemCount() int {
	switch a.setup.tab {
	case tabQR:
		return 3 // URL, TLS, Start QR Pairing
	case tabCode:
		return 4 // URL, TLS, Code, Connect
	case tabPassword:
		return 5 // URL, TLS, User, Pass, Login
	default:
		return 3
	}
}

func (a *App) activateSetupItem() {
	s := a.setup
	switch s.cursor {
	case 0:
		a.openOSK("RomM Server URL", s.serverURL, false, func(v string) {
			s.serverURL = strings.TrimRight(strings.TrimSpace(v), "/")
		})
		return
	case 1:
		s.skipTLS = !s.skipTLS
		return
	}

	switch s.tab {
	case tabQR:
		if s.cursor == 2 {
			a.startQRPairing()
		}
	case tabCode:
		if s.cursor == 2 {
			a.openOSK("Pairing Code", s.pairCode, false, func(v string) { s.pairCode = strings.TrimSpace(v) })
		} else if s.cursor == 3 {
			a.connectWithCode()
		}
	case tabPassword:
		if s.cursor == 2 {
			a.openOSK("Username", s.username, false, func(v string) { s.username = strings.TrimSpace(v) })
		} else if s.cursor == 3 {
			a.openOSK("Password", s.password, true, func(v string) { s.password = v })
		} else if s.cursor == 4 {
			a.connectWithPassword()
		}
	}
}

func (a *App) startQRPairing() {
	s := a.setup
	if s.serverURL == "" || s.serverURL == "http://" || s.serverURL == "https://" {
		s.statusMsg = "Please enter a valid server URL first."
		return
	}
	a.stopSetupPoll()
	c := romm.NewClient(s.serverURL, s.skipTLS)
	s.statusMsg = "Requesting pairing code from RomM..."
	s.qrImg = nil
	s.userCode = ""
	a.markDirty()

	ctx, cancel := context.WithCancel(context.Background())
	s.cancelPoll = cancel
	s.polling = true

	go func() {
		initResp, err := c.InitDeviceAuth(ctx, romm.DeviceAuthInitRequest{
			ClientDeviceIdentifier: a.cfg.ClientDeviceID,
			Name:                   a.cfg.DeviceName,
			Client:                 "romm-rocknix",
			Platform:               "ROCKNIX",
			ClientVersion:          version.AppVersion,
			RequestedScopes:        romm.DeviceAuthScopes,
		})
		if err != nil {
			a.mu.Lock()
			s.statusMsg = "Init failed: " + err.Error()
			s.polling = false
			a.dirty = true
			a.mu.Unlock()
			return
		}

		verifyURL := strings.TrimRight(s.serverURL, "/") + initResp.VerificationPathComplete
		var qr image.Image
		if q, qerr := qrcode.New(verifyURL, qrcode.Medium); qerr == nil {
			qr = q.Image(176)
		}

		a.mu.Lock()
		s.userCode = initResp.UserCode
		s.verifyURL = verifyURL
		s.qrImg = qr
		s.statusMsg = "Scan QR or visit URL to approve..."
		a.dirty = true
		a.mu.Unlock()

		interval := initResp.Interval
		if interval < 2 {
			interval = 2
		}
		deadline := time.Now().Add(time.Duration(initResp.ExpiresIn) * time.Second)
		for time.Now().Before(deadline) {
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Duration(interval) * time.Second):
			}
			tok, state, perr := c.PollDeviceToken(ctx, initResp.DeviceCode)
			if perr != nil {
				a.mu.Lock()
				s.statusMsg = "Poll error: " + perr.Error()
				a.dirty = true
				a.mu.Unlock()
				continue
			}
			switch state {
			case romm.PollSlowDown:
				interval += 2
			case romm.PollDenied:
				a.mu.Lock()
				s.statusMsg = "Pairing denied on server."
				s.polling = false
				a.dirty = true
				a.mu.Unlock()
				return
			case romm.PollExpired:
				a.mu.Lock()
				s.statusMsg = "Pairing code expired. Try again."
				s.polling = false
				a.dirty = true
				a.mu.Unlock()
				return
			case romm.PollSuccess:
				a.finishPairing(s.serverURL, s.skipTLS, "bearer", tok.AccessToken, "", "", tok.DeviceID)
				return
			}
		}
		a.mu.Lock()
		s.statusMsg = "Timed out waiting for approval."
		s.polling = false
		a.dirty = true
		a.mu.Unlock()
	}()
}

func (a *App) connectWithCode() {
	s := a.setup
	if s.serverURL == "" || s.pairCode == "" {
		s.statusMsg = "Enter both Server URL and Pairing Code."
		return
	}
	a.runTask("Pairing", "Exchanging pairing code...", func(progress func(string, float64)) {
		c := romm.NewClient(s.serverURL, s.skipTLS)
		tok, err := c.ExchangeClientToken(context.Background(), s.pairCode)
		if err != nil {
			a.mu.Lock()
			s.statusMsg = "Failed: " + err.Error()
			a.dirty = true
			a.mu.Unlock()
			return
		}
		c.SetBearerToken(tok.RawToken)
		devID := ""
		if d, err := c.RegisterDevice(context.Background(), romm.DeviceCreatePayload{
			Name: a.cfg.DeviceName, Platform: "ROCKNIX", Client: "romm-rocknix",
			SyncMode: "api", AllowExisting: true,
		}); err == nil {
			devID = d.DeviceID
		}
		a.finishPairing(s.serverURL, s.skipTLS, "bearer", tok.RawToken, "", "", devID)
	})
}

func (a *App) connectWithPassword() {
	s := a.setup
	if s.serverURL == "" || s.username == "" || s.password == "" {
		s.statusMsg = "Enter Server URL, Username, and Password."
		return
	}
	a.runTask("Signing In", "Connecting to RomM...", func(progress func(string, float64)) {
		c := romm.NewClient(s.serverURL, s.skipTLS)
		tok, authType, err := c.LoginPassword(context.Background(), s.username, s.password)
		if err != nil {
			a.mu.Lock()
			s.statusMsg = "Login failed: " + err.Error()
			a.dirty = true
			a.mu.Unlock()
			return
		}
		devID := ""
		if d, err := c.RegisterDevice(context.Background(), romm.DeviceCreatePayload{
			Name: a.cfg.DeviceName, Platform: "ROCKNIX", Client: "romm-rocknix",
			SyncMode: "api", AllowExisting: true,
		}); err == nil {
			devID = d.DeviceID
		}
		a.finishPairing(s.serverURL, s.skipTLS, authType, tok, s.username, s.password, devID)
	})
}

func (a *App) finishPairing(serverURL string, skipTLS bool, authType, token, user, pass, deviceID string) {
	a.stopSetupServer()
	a.cfg.ServerURL = strings.TrimRight(serverURL, "/")
	a.cfg.InsecureSkipVerify = skipTLS
	a.cfg.AuthType = authType
	a.cfg.Token = token
	a.cfg.Username = user
	a.cfg.Password = pass
	a.cfg.DeviceID = deviceID
	_ = a.cfg.Save()

	a.client.SetBaseURL(a.cfg.ServerURL)
	if authType == "basic" {
		a.client.SetBasicAuth(user, pass)
	} else {
		a.client.SetBearerToken(token)
	}
	a.setup.polling = false

	_, _ = a.mgr.CheckOnline(context.Background())
	_ = a.mgr.RefreshCatalog(context.Background(), nil)
	a.reloadHome()

	a.mu.Lock()
	a.stack = nil
	a.screen = ScreenHome
	a.dirty = true
	a.mu.Unlock()
	a.showToast("Connected to RomM!", colSuccess, 3*time.Second)
}

func (a *App) renderSetup(c *gfx.Canvas) {
	s := a.setup
	if !s.manualMode {
		a.drawHeader("RomM-Sync — Phone QR Setup")

		pad := 18
		availH := c.H - 46 - 34 - 24
		cardH := minInt(340, availH)
		cardY := 46 + (c.H-46-34-cardH)/2

		qrBoxW := minInt(252, (c.W-pad*3)*45/100)
		if qrBoxW < 190 {
			qrBoxW = 190
		}
		rightX := pad + qrBoxW + pad
		rightW := c.W - rightX - pad

		// Left card: Big high-contrast QR Code
		c.FillRoundRect(pad, cardY, qrBoxW, cardH, 12, colPanel)
		c.StrokeRoundRect(pad, cardY, qrBoxW, cardH, 12, colAccent)
		qrInner := minInt(qrBoxW-24, cardH-82)
		qrX := pad + (qrBoxW-qrInner)/2
		if s.phoneQR != nil {
			c.FillRoundRect(qrX, cardY+12, qrInner, qrInner, 8, colText)
			c.BlitImageFit(s.phoneQR, qrX+4, cardY+16, qrInner-8, qrInner-8)
			t1 := "Scan with phone camera"
			tw := a.fonts.MeasureWidth(t1, 13, true)
			c.DrawText(pad+(qrBoxW-tw)/2, cardY+qrInner+38, t1, 13, true, colAccent)
			t2 := "Same Wi-Fi required"
			tw2 := a.fonts.MeasureWidth(t2, 11, false)
			c.DrawText(pad+(qrBoxW-tw2)/2, cardY+qrInner+56, t2, 11, false, colMuted)
		} else {
			c.FillRoundRect(qrX, cardY+12, qrInner, qrInner, 8, colCard)
			t1 := "NO WI-FI IP"
			tw := a.fonts.MeasureWidth(t1, 15, true)
			c.DrawText(pad+(qrBoxW-tw)/2, cardY+12+qrInner/2, t1, 15, true, colWarn)
			t2 := "Connect Wi-Fi & press Y"
			tw2 := a.fonts.MeasureWidth(t2, 11, false)
			c.DrawText(pad+(qrBoxW-tw2)/2, cardY+qrInner+44, t2, 11, false, colMuted)
		}

		// Right panel: Step-by-step instructions + URL + live status
		c.FillRoundRect(rightX, cardY, rightW, cardH, 12, colPanel)
		c.StrokeRoundRect(rightX, cardY, rightW, cardH, 12, colBorder)
		c.DrawTextClipped(rightX+18, cardY+34, rightW-36, "Set up from your phone", 18, true, colText)
		c.DrawTextClipped(rightX+18, cardY+66, rightW-36, "1. Connect phone to same Wi-Fi", 12.5, false, colMuted)
		c.DrawTextClipped(rightX+18, cardY+90, rightW-36, "2. Scan QR code or open URL:", 12.5, false, colMuted)

		urlBox := s.phoneURL
		if urlBox == "" {
			urlBox = "(Waiting for Wi-Fi / LAN IP...)"
		}
		c.FillRoundRect(rightX+16, cardY+104, rightW-32, 48, 8, colBg)
		c.StrokeRoundRect(rightX+16, cardY+104, rightW-32, 48, 8, colBorder)
		c.DrawWrappedText(rightX+26, cardY+124, rightW-52, 2, urlBox, 11, true, colAccent)

		c.DrawTextClipped(rightX+18, cardY+176, rightW-36, "3. Enter RomM Server URL & Login", 12.5, false, colMuted)
		c.DrawTextClipped(rightX+18, cardY+200, rightW-36, "4. Tap Save & Connect — library", 12.5, false, colMuted)
		c.DrawTextClipped(rightX+18, cardY+220, rightW-36, "    opens automatically", 12.5, false, colMuted)

		c.FillRoundRect(rightX+16, cardY+cardH-68, rightW-32, 52, 8, colCard)
		c.DrawText(rightX+28, cardY+cardH-48, "Status:", 11.5, true, colMuted)
		c.DrawTextClipped(rightX+28, cardY+cardH-28, rightW-56, s.phoneStatus, 12, true, colSuccess)

		footer := "X: Manual Setup  Y: Refresh QR  B(x2): Quit"
		if a.cfg.IsConfigured() {
			footer = "X: Manual Setup  Y: Refresh QR  B: Back"
		}
		a.drawFooter(footer)
		return
	}

	a.drawHeader("RomM-Sync Manual Setup")

	// Tabs
	tabs := []string{"QR Pair (5.x)", "Pairing Code", "Password"}
	tabW := minInt(150, (c.W-52)/3)
	for i, name := range tabs {
		x := 18 + i*(tabW+8)
		bg := colCard
		fg := colMuted
		if int(s.tab) == i {
			bg = colAccent
			fg = colBg
		}
		c.FillRoundRect(x, 58, tabW, 30, 6, bg)
		tw := a.fonts.MeasureWidth(name, 11.5, true)
		c.DrawText(x+(tabW-tw)/2, 78, name, 11.5, true, fg)
	}

	rightW := clampRightPane(c.W)
	leftW := c.W - rightW - 50
	tlsText := "OFF"
	if s.skipTLS {
		tlsText = "ON (Self-Signed)"
	}

	type row struct{ label, val string }
	rows := []row{
		{"Server URL", s.serverURL},
		{"Skip TLS Verify", tlsText},
	}
	switch s.tab {
	case tabQR:
		rows = append(rows, row{"Action", "Start QR Pairing"})
	case tabCode:
		codeDisp := s.pairCode
		if codeDisp == "" {
			codeDisp = "(press A to type)"
		}
		rows = append(rows, row{"Pairing Code", codeDisp}, row{"Action", "Connect"})
	case tabPassword:
		uDisp := s.username
		if uDisp == "" {
			uDisp = "(press A to type)"
		}
		pDisp := strings.Repeat("*", len(s.password))
		if pDisp == "" {
			pDisp = "(press A to type)"
		}
		rows = append(rows, row{"Username", uDisp}, row{"Password", pDisp}, row{"Action", "Sign In"})
	}

	for i, r := range rows {
		y := 104 + i*52
		if y+46 > c.H-60 {
			break
		}
		bg := colCard
		border := colBorder
		if i == s.cursor {
			bg = colCardSel
			border = colAccent
		}
		c.FillRoundRect(18, y, leftW, 44, 8, bg)
		if i == s.cursor {
			c.StrokeRoundRect(18, y, leftW, 44, 8, border)
		}
		c.DrawText(32, y+17, r.label, 11, true, colMuted)
		c.DrawTextClipped(32, y+35, leftW-28, r.val, 13.5, false, colText)
	}

	// Right pane: QR Code & instructions
	rx := 18 + leftW + 14
	c.FillRoundRect(rx, 104, rightW, c.H-170, 10, colPanel)
	c.StrokeRoundRect(rx, 104, rightW, c.H-170, 10, colBorder)
	if s.qrImg != nil {
		qi := minInt(rightW-28, 180)
		qx := rx + (rightW-qi)/2
		c.FillRoundRect(qx, 118, qi, qi, 6, colText)
		c.BlitImageFit(s.qrImg, qx+2, 120, qi-4, qi-4)
		c.DrawText(rx+14, 144+qi, "Code:", 12, false, colMuted)
		c.DrawText(rx+56, 144+qi, s.userCode, 17, true, colAccent)
		c.DrawWrappedText(rx+14, 166+qi, rightW-28, 2, s.verifyURL, 10, false, colMuted)
	} else {
		c.DrawTextClipped(rx+16, 138, rightW-32, "Connect to RomM", 15, true, colText)
		c.DrawWrappedText(rx+16, 166, rightW-32, 8, "1. Set Server URL.\n2. Press Start QR Pairing.\n3. Or press B to return to Phone QR Setup.", 12, false, colMuted)
	}

	c.DrawTextClipped(18, c.H-50, c.W-36, s.statusMsg, 12, false, colAccent)
	a.drawFooter("L1/R1: Switch Tab  A: Edit/Start  B: Back to Phone QR")
}
