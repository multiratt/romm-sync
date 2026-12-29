package rocknix

import (
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// ParseSDLMappingVIDPID extracts Linux USB/BT vendor and product IDs from the 32-char
// little-endian SDL2 GUID prefix of a gamecontroller mapping string.
// Example: "0300f5a35e040000120b000011050000,Xbox Series Controller,..." -> (0x045e, 0x0b12, true).
func ParseSDLMappingVIDPID(mapping string) (vid, pid int, ok bool) {
	guid, _, _ := strings.Cut(strings.TrimSpace(mapping), ",")
	guid = strings.ToLower(strings.TrimSpace(guid))
	if len(guid) < 20 {
		return 0, 0, false
	}
	v, err := parseLEHex16(guid[8:12])
	if err != nil {
		return 0, 0, false
	}
	p, err := parseLEHex16(guid[16:20])
	if err != nil {
		return 0, 0, false
	}
	if v == 0 && p == 0 {
		return 0, 0, false
	}
	return v, p, true
}

func parseLEHex16(s string) (int, error) {
	if len(s) != 4 {
		return 0, strconv.ErrSyntax
	}
	lo, err := strconv.ParseUint(s[0:2], 16, 8)
	if err != nil {
		return 0, err
	}
	hi, err := strconv.ParseUint(s[2:4], 16, 8)
	if err != nil {
		return 0, err
	}
	return int(lo) | (int(hi) << 8), nil
}

// HasMatchingJoypadAutoconfig checks whether any udev-compatible .cfg in dirs matches
// deviceName exactly OR matches both vid and pid (decimal input_vendor_id/input_product_id).
func HasMatchingJoypadAutoconfig(dirs []string, deviceName string, vid, pid int) bool {
	wantName := strings.ToLower(strings.TrimSpace(deviceName))
	wantVID := ""
	wantPID := ""
	if vid > 0 && pid > 0 {
		wantVID = strconv.Itoa(vid)
		wantPID = strconv.Itoa(pid)
	}
	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".cfg") {
				continue
			}
			cfgPath := filepath.Join(dir, e.Name())
			drv := strings.ToLower(strings.TrimSpace(readCfgValue(cfgPath, "input_driver")))
			if drv != "" && drv != "udev" && drv != "linuxraw" {
				continue
			}
			if wantName != "" {
				nameVal := strings.ToLower(strings.TrimSpace(readCfgValue(cfgPath, "input_device")))
				if nameVal != "" && nameVal == wantName {
					return true
				}
			}
			if wantVID != "" && wantPID != "" {
				v := strings.TrimSpace(readCfgValue(cfgPath, "input_vendor_id"))
				p := strings.TrimSpace(readCfgValue(cfgPath, "input_product_id"))
				if v == wantVID && p == wantPID {
					return true
				}
			}
		}
	}
	return false
}

type procInputJoy struct {
	eventNum int
	jsNum    int
	vid      int
	pid      int
	name     string
}

// ResolveUdevJoypadIndex resolves RetroArch's udev player joypad index by inspecting
// /proc/bus/input/devices and keeping only joystick entries whose /dev/input node exists
// (handles hidden InputPlumber parent devices and sensor sub-devices).
func ResolveUdevJoypadIndex(fallbackIndex int, deviceName string, vid, pid int) (int, bool) {
	data, err := os.ReadFile("/proc/bus/input/devices")
	if err != nil {
		return fallbackIndex, false
	}
	return resolveUdevJoypadIndexFromProc(string(data), fileExists, fallbackIndex, deviceName, vid, pid)
}

func resolveUdevJoypadIndexFromProc(procText string, exists func(string) bool, fallbackIndex int, deviceName string, vid, pid int) (int, bool) {
	var joys []procInputJoy
	for _, block := range strings.Split(procText, "\n\n") {
		var j procInputJoy
		j.eventNum = -1
		j.jsNum = -1
		hasJS := false
		for _, line := range strings.Split(block, "\n") {
			line = strings.TrimSpace(line)
			switch {
			case strings.HasPrefix(line, "I:"):
				for _, tok := range strings.Fields(line) {
					if strings.HasPrefix(tok, "Vendor=") {
						if v, err := strconv.ParseUint(strings.TrimPrefix(tok, "Vendor="), 16, 16); err == nil {
							j.vid = int(v)
						}
					} else if strings.HasPrefix(tok, "Product=") {
						if p, err := strconv.ParseUint(strings.TrimPrefix(tok, "Product="), 16, 16); err == nil {
							j.pid = int(p)
						}
					}
				}
			case strings.HasPrefix(line, "N: Name="):
				j.name = strings.Trim(strings.TrimPrefix(line, "N: Name="), `"`)
			case strings.HasPrefix(line, "H: Handlers="):
				for _, tok := range strings.Fields(strings.TrimPrefix(line, "H: Handlers=")) {
					if strings.HasPrefix(tok, "js") {
						if n, err := strconv.Atoi(strings.TrimPrefix(tok, "js")); err == nil {
							j.jsNum = n
							hasJS = true
						}
					} else if strings.HasPrefix(tok, "event") {
						if n, err := strconv.Atoi(strings.TrimPrefix(tok, "event")); err == nil {
							j.eventNum = n
						}
					}
				}
			}
		}
		if !hasJS || j.eventNum < 0 {
			continue
		}
		if exists != nil && !exists("/dev/input/event"+strconv.Itoa(j.eventNum)) {
			continue
		}
		// Skip motion/accelerometer sub-devices exposed with js* handlers (e.g. DualSense Motion Sensors).
		lname := strings.ToLower(j.name)
		if strings.Contains(lname, "motion sensor") || strings.Contains(lname, "accelerometer") {
			continue
		}
		joys = append(joys, j)
	}
	if len(joys) == 0 {
		return fallbackIndex, false
	}
	sort.Slice(joys, func(i, j int) bool {
		return joys[i].eventNum < joys[j].eventNum
	})
	if vid > 0 && pid > 0 {
		for idx, j := range joys {
			if j.vid == vid && j.pid == pid {
				return idx, true
			}
		}
	}
	want := strings.ToLower(strings.TrimSpace(deviceName))
	if want != "" {
		for idx, j := range joys {
			lname := strings.ToLower(j.name)
			if lname == want || strings.Contains(lname, want) || strings.Contains(want, lname) {
				return idx, true
			}
		}
	}
	return fallbackIndex, false
}
