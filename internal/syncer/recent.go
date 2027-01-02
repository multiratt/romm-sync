package syncer

import (
	"context"
	"log"
	"sort"
	"strings"
	"sync"
	"time"

	"romm-sync/internal/romm"
	"romm-sync/internal/version"
	"romm-sync/internal/store"
)

type RecentGameEntry struct {
	Rom               store.Rom
	PlayedAt          time.Time
	SourceDevice      string
	SourceDeviceID    string
	IsFromOtherDevice bool
	IsLocal           bool
	HasServerSave     bool
	HasServerState    bool
	SaveSlot          string
	CachedOffline     bool
}

func parseTimeFlex(s string) time.Time {
	if s == "" {
		return time.Time{}
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02 15:04:05"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t
		}
	}
	return time.Time{}
}

// EnsureDeviceRegistered registers this device with the RomM server when DeviceID is missing
// so play sessions, saves, and states always carry an identifiable device name.
func (m *Manager) EnsureDeviceRegistered(ctx context.Context) {
	if m.client == nil || strings.TrimSpace(m.cfg.DeviceID) != "" {
		return
	}
	plat := strings.TrimSpace(m.HostPlatform())
	if plat == "" {
		plat = "linux"
	}
	rctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	resp, err := m.client.RegisterDevice(rctx, romm.DeviceCreatePayload{
		Name:          m.cfg.DeviceName,
		Platform:      plat,
		Client:        "romm-sync",
		ClientVersion: version.AppVersion,
		AllowExisting: true,
	})
	if err != nil {
		log.Printf("EnsureDeviceRegistered failed: %v", err)
		return
	}
	if resp != nil && strings.TrimSpace(resp.DeviceID) != "" {
		m.mu.Lock()
		m.cfg.DeviceID = strings.TrimSpace(resp.DeviceID)
		_ = m.cfg.Save()
		m.mu.Unlock()
		log.Printf("EnsureDeviceRegistered: registered device_id=%s name=%q", resp.DeviceID, m.cfg.DeviceName)
	}
}

func (m *Manager) RecordPlaySession(ctx context.Context, romID int, saveSlot string, startTime, endTime time.Time, online bool) {
	stUTC := startTime.UTC()
	enUTC := endTime.UTC()
	if !enUTC.Truncate(time.Second).After(stUTC.Truncate(time.Second)) {
		enUTC = stUTC.Add(time.Second)
	}
	durMS := enUTC.Sub(stUTC).Milliseconds()
	if durMS < 0 {
		durMS = 0
	}
	entry := romm.PlaySessionEntry{
		RomID:      romID,
		SaveSlot:   saveSlot,
		StartTime:  stUTC.Format(time.RFC3339),
		EndTime:    enUTC.Format(time.RFC3339),
		DurationMS: durMS,
	}
	if online && m.client != nil {
		m.EnsureDeviceRegistered(ctx)
		pctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		err := m.client.PostPlaySessions(pctx, romm.PlaySessionIngestPayload{
			DeviceID: m.cfg.DeviceID,
			Sessions: []romm.PlaySessionEntry{entry},
		})
		cancel()
		if err == nil {
			log.Printf("RecordPlaySession ok rom=%d dev=%s slot=%q end=%s", romID, m.cfg.DeviceID, saveSlot, entry.EndTime)
			return
		}
		log.Printf("RecordPlaySession failed rom=%d: %v", romID, err)
		if !romm.IsNetworkError(err) {
			// Server rejected (e.g. token missing roms.user.write scope on older setup) — skip infinite retries.
			return
		}
	}
	_ = m.store.EnqueuePlaySession(store.PendingPlaySession{
		RomID:      romID,
		SaveSlot:   saveSlot,
		StartTime:  entry.StartTime,
		EndTime:    entry.EndTime,
		DurationMS: durMS,
	})
}

func (m *Manager) FlushPendingPlaySessions(ctx context.Context) {
	if m.client == nil {
		return
	}
	queued, err := m.store.ListPendingPlaySessions()
	if err != nil || len(queued) == 0 {
		return
	}
	m.EnsureDeviceRegistered(ctx)
	for _, ps := range queued {
		pctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		err := m.client.PostPlaySessions(pctx, romm.PlaySessionIngestPayload{
			DeviceID: m.cfg.DeviceID,
			Sessions: []romm.PlaySessionEntry{{
				RomID:      ps.RomID,
				SaveSlot:   ps.SaveSlot,
				StartTime:  ps.StartTime,
				EndTime:    ps.EndTime,
				DurationMS: ps.DurationMS,
			}},
		})
		cancel()
		if err == nil || !romm.IsNetworkError(err) {
			_ = m.store.DeletePendingPlaySession(ps.ID)
		}
	}
}

func (m *Manager) resolveRomForRecent(ctx context.Context, online bool, romID int) (*store.Rom, bool) {
	r, err := m.store.GetRom(romID)
	if err == nil && r != nil {
		return r, true
	}
	if !online || m.client == nil {
		return nil, false
	}
	srvRom, err := m.client.GetRom(ctx, romID)
	if err != nil || srvRom == nil {
		return nil, false
	}
	var files []store.RomFileInfo
	for _, f := range srvRom.Files {
		files = append(files, store.RomFileInfo{
			ID:            f.ID,
			FileName:      f.FileName,
			FilePath:      f.FilePath,
			FileSizeBytes: f.FileSizeBytes,
		})
	}
	sr := store.Rom{
		ID:           srvRom.ID,
		PlatformID:   srvRom.PlatformID,
		PlatformSlug: srvRom.PlatformSlug,
		Name:         srvRom.EffectiveName(),
		FSName:       srvRom.FSName,
		FSNameNoExt:  srvRom.FSNameNoExt,
		FSSizeBytes:  srvRom.FSSizeBytes,
		CoverURL:     srvRom.BestCover(),
		MultiFile:    srvRom.HasMultipleFiles,
		Files:        files,
		Summary:      srvRom.Summary,
		UpdatedAt:    srvRom.UpdatedAt,
	}
	_ = m.store.UpsertRoms([]store.Rom{sr})
	fetched, _ := m.store.GetRom(romID)
	if fetched != nil {
		return fetched, true
	}
	return &sr, true
}

func (m *Manager) BuildRecentGames(ctx context.Context, online bool, limit int) ([]RecentGameEntry, error) {
	if limit <= 0 {
		limit = 30
	}

	type acc struct {
		romID          int
		playedAt       time.Time
		sourceDevice   string
		sourceDeviceID string
		hasServerSave  bool
		hasServerState bool
		saveSlot        string
		cachedOffline   bool
		fromPlaySession bool
	}
	byRom := map[int]*acc{}
	merge := func(romID int, ts time.Time, devName, devID, slot string, hasSave, hasState, cachedOff, fromSession bool) {
		if romID <= 0 {
			return
		}
		cur, ok := byRom[romID]
		if !ok {
			cur = &acc{romID: romID}
			byRom[romID] = cur
		}
		if hasSave {
			cur.hasServerSave = true
		}
		if hasState {
			cur.hasServerState = true
		}
		if ts.After(cur.playedAt) || cur.playedAt.IsZero() || (fromSession && !cur.fromPlaySession && ts.Equal(cur.playedAt)) {
			cur.playedAt = ts
			cur.sourceDevice = devName
			cur.sourceDeviceID = devID
			if slot != "" {
				cur.saveSlot = slot
			}
			cur.cachedOffline = cachedOff
			cur.fromPlaySession = fromSession
		} else {
			if cur.sourceDevice == "" && devName != "" {
				cur.sourceDevice = devName
			}
			if cur.sourceDeviceID == "" && devID != "" {
				cur.sourceDeviceID = devID
			}
			if cur.saveSlot == "" && slot != "" {
				cur.saveSlot = slot
			}
		}
	}

	myDevName := strings.TrimSpace(m.cfg.DeviceName)
	myDevFormatted := FormatDeviceLabel(myDevName, "", "")
	selfDisplay := myDevName
	if selfDisplay == "" {
		selfDisplay = "This Device"
	}

	// 1. Always merge locally played games on this device.
	locals, _ := m.store.ListLocalRomsByLastPlayed(limit)
	for _, lr := range locals {
		ts := parseTimeFlex(lr.LastPlayedAt)
		slot := lr.SaveSlot
		if slot == "" {
			slot = m.cfg.DefaultSaveSlot
		}
		merge(lr.RomID, ts, selfDisplay, m.cfg.DeviceID, slot, false, false, false, false)
	}

	if online && m.client != nil {
		m.EnsureDeviceRegistered(ctx)
		m.FlushPendingPlaySessions(ctx)

		pctx, cancel := context.WithTimeout(ctx, 18*time.Second)
		var (
			wg          sync.WaitGroup
			devs        []romm.DeviceSchema
			devsErr     error
			sessions    []romm.PlaySessionSchema
			sessionsErr error
			saves       []romm.SaveSchema
			savesErr    error
			states      []romm.StateSchema
			statesErr   error
		)
		wg.Add(4)
		go func() {
			defer wg.Done()
			devs, devsErr = m.client.ListDevices(pctx)
		}()
		go func() {
			defer wg.Done()
			sessions, sessionsErr = m.client.GetPlaySessions(pctx, 200)
		}()
		go func() {
			defer wg.Done()
			saves, savesErr = m.client.ListAllSaves(pctx)
		}()
		go func() {
			defer wg.Done()
			states, statesErr = m.client.ListAllStates(pctx)
		}()
		wg.Wait()
		cancel()
		if savesErr != nil {
			log.Printf("BuildRecentGames: ListAllSaves failed: %v", savesErr)
		}
		if statesErr != nil {
			log.Printf("BuildRecentGames: ListAllStates failed: %v", statesErr)
		}

		deviceNames := map[string]string{}
		if devsErr == nil {
			for _, d := range devs {
				id := d.EffectiveID()
				if id != "" && d.Name != "" {
					deviceNames[id] = d.Name
				}
			}
		} else {
			log.Printf("BuildRecentGames: ListDevices failed: %v", devsErr)
		}
		labelDevice := func(devID string, labels []string, isBrowser bool) string {
			if devID != "" && devID == m.cfg.DeviceID {
				return selfDisplay
			}
			if len(labels) > 0 {
				if lbl := ParseCompatLabels(labels).DeviceName; lbl != "" {
					return lbl
				}
			}
			if devID != "" {
				if name, ok := deviceNames[devID]; ok {
					if formatted := FormatDeviceLabel(name, "", ""); formatted != "" {
						return formatted
					}
					return name
				}
				return "Other Device"
			}
			if isBrowser {
				return "Web"
			}
			return "RomM Server"
		}

		var cacheList []store.RecentCacheEntry
		serverMap := map[int]*acc{}
		recordServer := func(romID int, ts time.Time, devID string, labels []string, isBrowser bool, slot string, hasSave, hasState, fromSession bool) {
			if romID <= 0 {
				return
			}
			dName := labelDevice(devID, labels, isBrowser)
			merge(romID, ts, dName, devID, slot, hasSave, hasState, false, fromSession)

			sc, ok := serverMap[romID]
			if !ok {
				sc = &acc{romID: romID}
				serverMap[romID] = sc
			}
			if hasSave {
				sc.hasServerSave = true
			}
			if hasState {
				sc.hasServerState = true
			}
			if ts.After(sc.playedAt) || sc.playedAt.IsZero() || (fromSession && !sc.fromPlaySession && ts.Equal(sc.playedAt)) {
				sc.playedAt = ts
				sc.sourceDevice = dName
				sc.sourceDeviceID = devID
				sc.fromPlaySession = fromSession
				if slot != "" {
					sc.saveSlot = slot
				}
			}
		}

		if sessionsErr == nil {
			for _, ps := range sessions {
				if ps.RomID == nil || *ps.RomID <= 0 {
					continue
				}
				devID := ""
				if ps.DeviceID != nil {
					devID = *ps.DeviceID
				}
				slot := ""
				if ps.SaveSlot != nil {
					slot = *ps.SaveSlot
				}
				ts := ps.EndTime
				if ts.IsZero() {
					ts = ps.StartTime
				}
				if ts.IsZero() {
					ts = ps.CreatedAt
				}
				if devID == "" {
					if cur, ok := byRom[*ps.RomID]; ok && cur.sourceDevice != "" && cur.sourceDevice != "RomM Server" && !ts.After(cur.playedAt) {
						continue
					}
				}
				recordServer(*ps.RomID, ts, devID, nil, false, slot, false, false, true)
			}
		} else {
			log.Printf("BuildRecentGames: GetPlaySessions failed: %v", sessionsErr)
		}
		for _, sv := range saves {
			devID := ""
			if sv.OriginDeviceID != nil {
				devID = *sv.OriginDeviceID
			}
			recordServer(sv.RomID, sv.UpdatedAt, devID, sv.Labels, sv.SlotName() == "", sv.SlotName(), true, false, false)
		}
		for _, st := range states {
			isBrowser := st.OriginDevice() == "" && ParseCompatLabels(st.Labels).DeviceName == ""
			recordServer(st.RomID, st.UpdatedAt, st.OriginDevice(), st.Labels, isBrowser, "", false, true, false)
		}

		for _, sc := range serverMap {
			cacheList = append(cacheList, store.RecentCacheEntry{
				RomID:          sc.romID,
				PlayedAt:       sc.playedAt.UTC().Format(time.RFC3339),
				SourceDevice:   sc.sourceDevice,
				SourceDeviceID: sc.sourceDeviceID,
				HasServerSave:  sc.hasServerSave,
				HasServerState: sc.hasServerState,
				SaveSlot:       sc.saveSlot,
			})
		}
		if len(cacheList) > 0 {
			_ = m.store.ReplaceRecentCache(cacheList)
		}
	} else {
		// Offline: enrich with cached server recent entries so user sees cross-device activity.
		cached, _ := m.store.ListRecentCache(limit)
		for _, ce := range cached {
			ts := parseTimeFlex(ce.PlayedAt)
			merge(ce.RomID, ts, ce.SourceDevice, ce.SourceDeviceID, ce.SaveSlot, ce.HasServerSave, ce.HasServerState, true, false)
		}
	}

	var list []*acc
	for _, a := range byRom {
		list = append(list, a)
	}
	sort.Slice(list, func(i, j int) bool {
		if !list[i].playedAt.Equal(list[j].playedAt) {
			return list[i].playedAt.After(list[j].playedAt)
		}
		return list[i].romID < list[j].romID
	})
	if len(list) > limit {
		list = list[:limit]
	}

	isSelfDevice := func(devID, devName string) bool {
		if devID != "" && devID == m.cfg.DeviceID {
			return true
		}
		d := strings.TrimSpace(devName)
		if d == "" {
			return false
		}
		if d == "This Device" {
			return true
		}
		if myDevName != "" && strings.EqualFold(d, myDevName) {
			return true
		}
		if myDevFormatted != "" && strings.EqualFold(d, myDevFormatted) {
			return true
		}
		return false
	}
	out := make([]RecentGameEntry, 0, len(list))
	for _, a := range list {
		romObj, ok := m.resolveRomForRecent(ctx, online, a.romID)
		if !ok || romObj == nil {
			continue
		}
		isSelf := isSelfDevice(a.sourceDeviceID, a.sourceDevice)
		other := !isSelf && (a.sourceDeviceID != "" || a.sourceDevice != "" || (!romObj.IsLocal && (a.hasServerSave || a.hasServerState)))
		dev := a.sourceDevice
		if isSelf {
			dev = selfDisplay
		} else if dev == "" {
			if romObj.IsLocal {
				dev = selfDisplay
			} else {
				dev = "Other Device"
			}
		}
		out = append(out, RecentGameEntry{
			Rom:               *romObj,
			PlayedAt:          a.playedAt,
			SourceDevice:      dev,
			SourceDeviceID:    a.sourceDeviceID,
			IsFromOtherDevice: other,
			IsLocal:           romObj.IsLocal,
			HasServerSave:     a.hasServerSave,
			HasServerState:    a.hasServerState,
			SaveSlot:          a.saveSlot,
			CachedOffline:     !online && !romObj.IsLocal,
		})
	}
	return out, nil
}
