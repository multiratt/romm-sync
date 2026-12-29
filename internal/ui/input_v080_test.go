package ui

import (
	"path/filepath"
	"testing"

	"romm-sync/internal/config"
	"romm-sync/internal/romm"
	"romm-sync/internal/store"
	"romm-sync/internal/syncer"
	"romm-sync/internal/ui/sdl2"
)

func TestInputMapperCustomNavMapAndTriggers(t *testing.T) {
	m := InputMapper{
		NavMap: map[string]string{
			"confirm": "x",
			"x":       "r2",
		},
	}
	evX := sdl2.Event{Type: sdl2.CONTROLLERBUTTONDOWN, Button: sdl2.CONTROLLER_BUTTON_X}
	if act := m.MapEvent(evX, 100, true); act != ActionConfirm {
		t.Fatalf("expected custom confirm on X, got %v", act)
	}

	evR2 := sdl2.Event{Type: sdl2.CONTROLLERAXISMOTION, Axis: sdl2.CONTROLLER_AXIS_TRIGGERRIGHT, Value: 25000}
	if act := m.MapEvent(evR2, 120, true); act != ActionX {
		t.Fatalf("expected custom X on R2 trigger, got %v", act)
	}
	m.MapEvent(sdl2.Event{Type: sdl2.CONTROLLERAXISMOTION, Axis: sdl2.CONTROLLER_AXIS_TRIGGERRIGHT, Value: 0}, 150, true)
	evL2 := sdl2.Event{Type: sdl2.CONTROLLERAXISMOTION, Axis: sdl2.CONTROLLER_AXIS_TRIGGERLEFT, Value: 25000}
	if act := m.MapEvent(evL2, 180, true); act != ActionL2 {
		t.Fatalf("expected default ActionL2 on L2 trigger, got %v", act)
	}
}

func TestInputControlsScreenRenderAndCustomMenuReorder(t *testing.T) {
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
	if app.screen != ScreenInputControls {
		t.Fatalf("expected ScreenInputControls, got %v", app.screen)
	}
	for tab := 0; tab < len(inputTabNames); tab++ {
		app.inputUI.tab = tab
		app.inputUI.cursor = 0
		app.render()
	}

	// Tab 3: Game Menu toggle fast_forward ON, move left (earlier), verify resume locked, then reset.
	app.inputUI.tab = 3
	_, prof := app.editingInputProfile()
	ordered, _ := app.orderedCustomMenuIDs(prof)
	ffIdx := -1
	for i, id := range ordered {
		if id == "fast_forward" {
			ffIdx = i
			break
		}
	}
	if ffIdx < 0 {
		t.Fatalf("fast_forward not found in ordered menu IDs: %v", ordered)
	}
	app.inputUI.cursor = ffIdx
	app.handleInputControls(ActionConfirm)
	if !app.inputUI.dirty {
		t.Fatal("expected draft dirty flag after toggle")
	}
	_, prof2 := app.editingInputProfile()
	found := false
	for _, id := range prof2.CustomMenuItems {
		if id == "fast_forward" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected fast_forward enabled, got %v", prof2.CustomMenuItems)
	}
	app.inputUI.cursor = 0
	app.handleInputControls(ActionConfirm) // resume stays locked ON
	_, profResume := app.editingInputProfile()
	if profResume.CustomMenuItems[0] != "resume" {
		t.Fatalf("expected resume locked on, got %v", profResume.CustomMenuItems)
	}
	app.handleInputControls(ActionX)
	_, prof3 := app.editingInputProfile()
	if len(prof3.CustomMenuItems) != len(config.DefaultCustomMenuItems) {
		t.Fatalf("expected menu reset to defaults, got %v", prof3.CustomMenuItems)
	}
	// Unsaved exit opens confirmation modal; Start saves cleanly and clears dirty.
	app.handleInputControls(ActionBack)
	if !app.inputUI.confirmExitModal {
		t.Fatal("expected unsaved exit modal on Back while dirty")
	}
	app.handleInputControls(ActionBack) // cancel modal
	app.handleInputControls(ActionStart)
	if app.inputUI.dirty {
		t.Fatal("expected dirty cleared after Start Save")
	}
}
