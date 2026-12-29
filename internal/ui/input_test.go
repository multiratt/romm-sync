package ui

import (
	"testing"

	"romm-sync/internal/ui/sdl2"
)

func TestResolveSwapAB(t *testing.T) {
	hhAName := []string{"InputPlumber GameController"}
	hhAMap := []string{"0300fd574c050000e60c000011810000,InputPlumber GameController,platform:Linux,x:b3,a:b0,b:b1,y:b2,"}

	hhBName := []string{"H700 Gamepad"}
	hhBMap := []string{"1900f6a24b480000df14000000010000,H700 Gamepad,platform:Linux,x:b3,a:b1,b:b0,y:b2,"}

	// Auto mode matches physical Nintendo A(East)=Confirm, B(South)=Back on both Anbernic handhelds.
	if !ResolveSwapAB("auto", "ROCKNIX Handheld A", hhAName, hhAMap) {
		t.Fatalf("expected Handheld A InputPlumber in auto mode to swap A/B")
	}
	if ResolveSwapAB("auto", "ROCKNIX Handheld B", hhBName, hhBMap) {
		t.Fatalf("expected Handheld B H700 in auto mode NOT to swap A/B")
	}

	// Steam Deck / PC handheld stays positional in auto mode.
	if ResolveSwapAB("auto", "Valve Steam Deck", []string{"Steam Deck"}, []string{"0300,Steam Deck,a:b0,b:b1,x:b2,y:b3,"}) {
		t.Fatalf("expected Steam Deck in auto mode NOT to swap A/B")
	}

	// Manual overrides.
	if !ResolveSwapAB("nintendo", "Unknown Device", hhAName, hhAMap) {
		t.Fatalf("expected nintendo override on positional controller to swap A/B")
	}
	if ResolveSwapAB("nintendo", "Unknown Device", hhBName, hhBMap) {
		t.Fatalf("expected nintendo override on H700 controller NOT to swap A/B")
	}
	if ResolveSwapAB("xbox", "ROCKNIX Handheld A", hhAName, hhAMap) {
		t.Fatalf("expected xbox override on positional controller NOT to swap A/B")
	}
	if !ResolveSwapAB("xbox", "ROCKNIX Handheld B", hhBName, hhBMap) {
		t.Fatalf("expected xbox override on H700 controller to swap A/B")
	}
}

func TestInputMapperSwapAB(t *testing.T) {
	m := &InputMapper{SwapAB: true}
	if got := m.MapEvent(sdl2.Event{Type: sdl2.CONTROLLERBUTTONDOWN, Button: sdl2.CONTROLLER_BUTTON_A}, 100, true); got != ActionBack {
		t.Fatalf("swapped A expected ActionBack, got %v", got)
	}
	if got := m.MapEvent(sdl2.Event{Type: sdl2.CONTROLLERBUTTONDOWN, Button: sdl2.CONTROLLER_BUTTON_B}, 100, true); got != ActionConfirm {
		t.Fatalf("swapped B expected ActionConfirm, got %v", got)
	}
	// X and Y must remain unchanged.
	if got := m.MapEvent(sdl2.Event{Type: sdl2.CONTROLLERBUTTONDOWN, Button: sdl2.CONTROLLER_BUTTON_X}, 100, true); got != ActionX {
		t.Fatalf("swapped X expected ActionX, got %v", got)
	}
	if got := m.MapEvent(sdl2.Event{Type: sdl2.CONTROLLERBUTTONDOWN, Button: sdl2.CONTROLLER_BUTTON_Y}, 100, true); got != ActionY {
		t.Fatalf("swapped Y expected ActionY, got %v", got)
	}
}

func TestInGameMenuHandheldASwapAB(t *testing.T) {
	swap := ResolveSwapAB(
		"auto",
		"ROCKNIX Handheld A",
		[]string{"InputPlumber GameController"},
		[]string{"0300fd574c050000e60c000011810000,InputPlumber GameController,platform:Linux,x:b3,a:b0,b:b1,y:b2,"},
	)
	m := InputMapper{SwapAB: swap}
	if got := m.MapEvent(sdl2.Event{Type: sdl2.CONTROLLERBUTTONDOWN, Button: sdl2.CONTROLLER_BUTTON_B}, 100, true); got != ActionConfirm {
		t.Fatalf("Handheld A in-game menu SDL B expected ActionConfirm, got %v", got)
	}
	if got := m.MapEvent(sdl2.Event{Type: sdl2.CONTROLLERBUTTONDOWN, Button: sdl2.CONTROLLER_BUTTON_A}, 100, true); got != ActionBack {
		t.Fatalf("Handheld A in-game menu SDL A expected ActionBack, got %v", got)
	}
}
