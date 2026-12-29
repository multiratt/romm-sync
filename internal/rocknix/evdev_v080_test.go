package rocknix

import (
	"encoding/binary"
	"testing"
	"time"
)

func TestDecodeInputEvent24And16(t *testing.T) {
	b64 := make([]byte, 24)
	binary.LittleEndian.PutUint16(b64[16:18], evKey)
	binary.LittleEndian.PutUint16(b64[18:20], btnTR)
	binary.LittleEndian.PutUint32(b64[20:24], 1)
	ev64, ok := DecodeInputEvent24(b64)
	if !ok || ev64.Type != evKey || ev64.Code != btnTR || ev64.Value != 1 {
		t.Fatalf("DecodeInputEvent24 failed: ok=%v ev=%+v", ok, ev64)
	}

	b32 := make([]byte, 16)
	binary.LittleEndian.PutUint16(b32[8:10], evKey)
	binary.LittleEndian.PutUint16(b32[10:12], btnTR)
	binary.LittleEndian.PutUint32(b32[12:16], 1)
	ev32, ok := DecodeInputEvent16(b32)
	if !ok || ev32.Type != evKey || ev32.Code != btnTR || ev32.Value != 1 {
		t.Fatalf("DecodeInputEvent16 failed: ok=%v ev=%+v", ok, ev32)
	}

	if _, ok := DecodeInputEvent16(b32[:10]); ok {
		t.Fatal("expected short 32-bit frame rejected")
	}
}

func TestHotkeyWatcherComboPrecedenceAndLabels(t *testing.T) {
	st := newHotkeyWatcherState(map[string]HotkeyBinding{
		"save_state":   {Modifier: btnSelect, Code: btnTR},
		"fast_forward": {Code: btnTR},
		"open_menu":    {Code: btnMode}, // ignored here (handled by WatchMenuTrigger)
	})
	t0 := time.Now()
	if act := st.feed(evdevEvent{Type: evKey, Code: btnSelect, Value: 1}, t0); act != "" {
		t.Fatalf("modifier down should not fire, got %q", act)
	}
	if act := st.feed(evdevEvent{Type: evKey, Code: btnTR, Value: 1}, t0.Add(10*time.Millisecond)); act != "save_state" {
		t.Fatalf("expected combo save_state to win over bare R1, got %q", act)
	}
	// Debounce repeat
	if act := st.feed(evdevEvent{Type: evKey, Code: btnTR, Value: 1}, t0.Add(50*time.Millisecond)); act != "" {
		t.Fatalf("expected debounce to suppress repeat, got %q", act)
	}
	// Release both, press bare R1 after debounce window -> fast_forward
	st.feed(evdevEvent{Type: evKey, Code: btnTR, Value: 0}, t0.Add(100*time.Millisecond))
	st.feed(evdevEvent{Type: evKey, Code: btnSelect, Value: 0}, t0.Add(120*time.Millisecond))
	if act := st.feed(evdevEvent{Type: evKey, Code: btnTR, Value: 1}, t0.Add(600*time.Millisecond)); act != "fast_forward" {
		t.Fatalf("expected bare R1 -> fast_forward, got %q", act)
	}
	if got := HotkeyBindingLabel(HotkeyBinding{Modifier: btnSelect, Code: btnTR}); got != "Select + R1" {
		t.Fatalf("unexpected combo label: %q", got)
	}
	if got := HotkeyBindingLabel(HotkeyBinding{}); got != "Auto / Off" {
		t.Fatalf("unexpected empty label: %q", got)
	}
}
