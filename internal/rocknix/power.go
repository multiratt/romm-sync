package rocknix

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const DefaultPowerSupplyDir = "/sys/class/power_supply"

type BatteryInfo struct {
	Present  bool
	Capacity int
	Status   string
	Charging bool
}

// ReadBattery reads battery status from /sys/class/power_supply across ROCKNIX aarch64 devices.
func ReadBattery() BatteryInfo {
	return ReadBatteryFrom(DefaultPowerSupplyDir)
}

// ReadBatteryFrom scans powerSupplyDir for a battery entry, preferring type=Battery with present!=0.
func ReadBatteryFrom(powerSupplyDir string) BatteryInfo {
	entries, err := os.ReadDir(powerSupplyDir)
	if err != nil {
		return BatteryInfo{}
	}

	var fallback BatteryInfo
	hasFallback := false

	for _, entry := range entries {
		dir := filepath.Join(powerSupplyDir, entry.Name())
		capStr, err := readSysfsString(filepath.Join(dir, "capacity"))
		if err != nil || capStr == "" {
			continue
		}
		capVal, err := strconv.Atoi(capStr)
		if err != nil {
			continue
		}
		if capVal < 0 {
			capVal = 0
		}
		if capVal > 100 {
			capVal = 100
		}
		status, _ := readSysfsString(filepath.Join(dir, "status"))
		presentStr, _ := readSysfsString(filepath.Join(dir, "present"))
		devType, _ := readSysfsString(filepath.Join(dir, "type"))

		info := BatteryInfo{
			Present:  presentStr != "0",
			Capacity: capVal,
			Status:   status,
			Charging: strings.EqualFold(status, "Charging"),
		}

		if strings.EqualFold(devType, "Battery") && info.Present {
			return info
		}
		if !hasFallback {
			fallback = info
			hasFallback = true
		}
	}

	if hasFallback {
		return fallback
	}
	return BatteryInfo{}
}

func readSysfsString(path string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(b)), nil
}

// BatteryMonitor caches ReadBattery results to avoid excessive sysfs I/O during UI rendering.
type BatteryMonitor struct {
	dir         string
	interval    time.Duration
	mu          sync.Mutex
	cached      BatteryInfo
	lastChecked time.Time
}

func NewBatteryMonitor(interval time.Duration) *BatteryMonitor {
	if interval <= 0 {
		interval = 10 * time.Second
	}
	return &BatteryMonitor{
		dir:      DefaultPowerSupplyDir,
		interval: interval,
	}
}

func (m *BatteryMonitor) Read() BatteryInfo {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.lastChecked.IsZero() || time.Since(m.lastChecked) >= m.interval {
		m.cached = ReadBatteryFrom(m.dir)
		m.lastChecked = time.Now()
	}
	return m.cached
}
