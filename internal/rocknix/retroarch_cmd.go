package rocknix

import (
	"fmt"
	"net"
	"os"
	"strings"
	"syscall"
	"time"
)

const DefaultRetroArchUDPAddr = "127.0.0.1:55355"

type RetroArchUDP struct {
	Addr string
}

func NewRetroArchUDP(addr string) *RetroArchUDP {
	if addr == "" {
		addr = DefaultRetroArchUDPAddr
	}
	return &RetroArchUDP{Addr: addr}
}

func (r *RetroArchUDP) Send(cmd string) error {
	conn, err := net.DialTimeout("udp4", r.Addr, 300*time.Millisecond)
	if err != nil {
		return err
	}
	defer conn.Close()
	_ = conn.SetWriteDeadline(time.Now().Add(300 * time.Millisecond))
	_, err = fmt.Fprintf(conn, "%s\n", strings.TrimSpace(cmd))
	return err
}

func (r *RetroArchUDP) Query(cmd string, timeout time.Duration) (string, error) {
	if timeout <= 0 {
		timeout = 300 * time.Millisecond
	}
	conn, err := net.DialTimeout("udp4", r.Addr, timeout)
	if err != nil {
		return "", err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(timeout))
	if _, err := fmt.Fprintf(conn, "%s\n", strings.TrimSpace(cmd)); err != nil {
		return "", err
	}
	buf := make([]byte, 1024)
	n, err := conn.Read(buf)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(buf[:n])), nil
}

func (r *RetroArchUDP) GetStatus() (string, error) {
	return r.Query("GET_STATUS", 250*time.Millisecond)
}

func (r *RetroArchUDP) WaitForStatus(wantSubstr string, timeout time.Duration) bool {
	want := strings.ToUpper(wantSubstr)
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		st, err := r.GetStatus()
		if err == nil && strings.Contains(strings.ToUpper(st), want) {
			return true
		}
		time.Sleep(40 * time.Millisecond)
	}
	return false
}

func (r *RetroArchUDP) EnsurePaused() error {
	st, err := r.GetStatus()
	if err == nil && strings.Contains(strings.ToUpper(st), "PAUSED") {
		return nil
	}
	if err := r.Send("PAUSE_TOGGLE"); err != nil {
		return err
	}
	r.WaitForStatus("PAUSED", 200*time.Millisecond)
	return nil
}

func (r *RetroArchUDP) EnsurePlaying() error {
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		st, err := r.GetStatus()
		if err != nil {
			lastErr = err
			time.Sleep(50 * time.Millisecond)
			continue
		}
		upper := strings.ToUpper(st)
		if strings.Contains(upper, "PLAYING") {
			return nil
		}
		if strings.Contains(upper, "PAUSED") {
			if err := r.Send("PAUSE_TOGGLE"); err != nil {
				return err
			}
			if r.WaitForStatus("PLAYING", 300*time.Millisecond) {
				return nil
			}
			lastErr = fmt.Errorf("retroarch still paused after PAUSE_TOGGLE")
			continue
		}
		return nil
	}
	return lastErr
}

func (r *RetroArchUDP) SaveStateAndWait(targetPath string, prevMod time.Time, prevSize int64, timeout time.Duration) bool {
	prevPngMod, prevPngSize := statModAndSize(targetPath + ".png")
	if err := r.SaveState(); err != nil {
		return false
	}
	if timeout <= 0 {
		timeout = 2500 * time.Millisecond
	}
	deadline := time.Now().Add(timeout)
	stateSaved := false
	for time.Now().Before(deadline) {
		if fi, err := os.Stat(targetPath); err == nil && fi.Size() > 0 {
			if prevMod.IsZero() || fi.ModTime().After(prevMod) || fi.Size() != prevSize {
				stateSaved = true
				break
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !stateSaved {
		return false
	}
	// Wait for RetroArch to finish writing the matching .png thumbnail at save time.
	pngPath := targetPath + ".png"
	pngDeadline := time.Now().Add(1500 * time.Millisecond)
	for time.Now().Before(pngDeadline) {
		if pfi, err := os.Stat(pngPath); err == nil && pfi.Size() > 0 {
			if prevPngMod.IsZero() || pfi.ModTime().After(prevPngMod) || pfi.Size() != prevPngSize {
				time.Sleep(50 * time.Millisecond)
				return true
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	return true
}

func (r *RetroArchUDP) GracefulQuit(pid int, doneCh <-chan error, timeout time.Duration) error {
	_ = r.EnsurePlaying()
	_ = r.Quit()
	firstWait := 600 * time.Millisecond
	if timeout < firstWait {
		firstWait = timeout
	}
	select {
	case err := <-doneCh:
		return err
	case <-time.After(firstWait):
	}
	// Send QUIT a second time in case quit_press_twice or brief menu state swallowed the first.
	_ = r.Quit()
	rem := timeout - firstWait
	if rem < 500*time.Millisecond {
		rem = 500 * time.Millisecond
	}
	select {
	case err := <-doneCh:
		return err
	case <-time.After(rem):
		_ = syscall.Kill(pid, syscall.SIGTERM)
		select {
		case err := <-doneCh:
			return err
		case <-time.After(2 * time.Second):
			_ = syscall.Kill(pid, syscall.SIGKILL)
			return <-doneCh
		}
	}
}

func (r *RetroArchUDP) StepStateSlot(current, target int) error {
	if current == target || target < 0 {
		return nil
	}
	cmd := "STATE_SLOT_PLUS"
	steps := target - current
	if steps < 0 {
		cmd = "STATE_SLOT_MINUS"
		steps = -steps
	}
	if steps > 15 {
		steps = 15
	}
	for i := 0; i < steps; i++ {
		if err := r.Send(cmd); err != nil {
			return err
		}
		time.Sleep(25 * time.Millisecond)
	}
	return nil
}

func (r *RetroArchUDP) SaveState() error  { return r.Send("SAVE_STATE") }
func (r *RetroArchUDP) LoadState() error  { return r.Send("LOAD_STATE") }
func (r *RetroArchUDP) MenuToggle() error { return r.Send("MENU_TOGGLE") }
func (r *RetroArchUDP) Quit() error       { return r.Send("QUIT") }

func (r *RetroArchUDP) FastForwardToggle() error { return r.Send("FAST_FORWARD") }
func (r *RetroArchUDP) Screenshot() error        { return r.Send("SCREENSHOT") }
func (r *RetroArchUDP) Rewind() error            { return r.Send("REWIND") }
