package ui

import (
	"path/filepath"
	"testing"

	"romm-sync/internal/config"
	"romm-sync/internal/romm"
	"romm-sync/internal/store"
	"romm-sync/internal/syncer"
)

func TestInputControlsOverrideInGameToggleSaves(t *testing.T) {
	tmp := t.TempDir()
	cfg := config.Default(tmp)
	cfg.RomsDir = filepath.Join(tmp, "roms")
	cfg.SaveStatesDir = filepath.Join(tmp, "savestates")
	st, err := store.Open(cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	client := romm.NewClient("http://127.0.0.1:1", false)
	mgr := syncer.NewManager(cfg, client, st)
	app, err := NewApp(cfg, st, client, mgr)
	if err != nil {
		t.Fatal(err)
	}

	app.openInputControls()
	app.inputUI.tab = 0
	app.inputUI.cursor = 4 // Override In-Game Controls
	app.handleInputControls(ActionConfirm)
	if !app.inputUI.draft.OverrideInGameControls || !app.inputUI.dirty {
		t.Fatal("expected OverrideInGameControls toggled ON and dirty")
	}
	app.handleInputControls(ActionStart)
	if app.inputUI.dirty {
		t.Fatal("expected dirty cleared after save")
	}
	if !cfg.EffectiveInputProfile(nil).OverrideInGameControls {
		t.Fatal("expected OverrideInGameControls saved into config")
	}
	// Verify Tab 1 with helper note renders cleanly.
	app.inputUI.tab = 1
	app.inputUI.cursor = 0
	app.render()
}
