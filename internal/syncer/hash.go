package syncer

import (
	"crypto/md5"
	"encoding/hex"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type cachedHashEntry struct {
	size        int64
	modTimeNano int64
	md5         string
	crc32       string
}

var (
	hashCacheMu sync.RWMutex
	hashCache   = map[string]cachedHashEntry{}
)

const maxHashCacheEntries = 2048

// ResetHashCache clears the in-memory file hash stat cache.
func ResetHashCache() {
	hashCacheMu.Lock()
	hashCache = map[string]cachedHashEntry{}
	hashCacheMu.Unlock()
}

func hashCacheLookup(cleanPath string, fi os.FileInfo) (cachedHashEntry, bool) {
	hashCacheMu.RLock()
	entry, ok := hashCache[cleanPath]
	hashCacheMu.RUnlock()
	if !ok || entry.size != fi.Size() || entry.modTimeNano != fi.ModTime().UnixNano() {
		return cachedHashEntry{}, false
	}
	return entry, true
}

func hashCacheStore(cleanPath string, fi os.FileInfo, md5Hex, crcHex string) {
	hashCacheMu.Lock()
	if len(hashCache) >= maxHashCacheEntries {
		hashCache = map[string]cachedHashEntry{}
	}
	cur := hashCache[cleanPath]
	if cur.size != fi.Size() || cur.modTimeNano != fi.ModTime().UnixNano() {
		cur = cachedHashEntry{size: fi.Size(), modTimeNano: fi.ModTime().UnixNano()}
	}
	if md5Hex != "" {
		cur.md5 = md5Hex
	}
	if crcHex != "" {
		cur.crc32 = crcHex
	}
	hashCache[cleanPath] = cur
	hashCacheMu.Unlock()
}

// HashFileMD5AndCRC32 computes both MD5 (lowercase hex) and CRC32 (uppercase hex)
// in a single file read pass, reusing the mtime+size stat cache when possible.
func HashFileMD5AndCRC32(path string) (string, string, error) {
	clean := filepath.Clean(path)
	fi, err := os.Stat(clean)
	if err != nil {
		return "", "", err
	}
	if entry, ok := hashCacheLookup(clean, fi); ok && entry.md5 != "" && entry.crc32 != "" {
		return entry.md5, entry.crc32, nil
	}
	f, err := os.Open(clean)
	if err != nil {
		return "", "", err
	}
	defer f.Close()
	mh := md5.New()
	ch := crc32.NewIEEE()
	if _, err := io.Copy(io.MultiWriter(mh, ch), f); err != nil {
		return "", "", err
	}
	md5Hex := hex.EncodeToString(mh.Sum(nil))
	crcHex := strings.ToUpper(hex.EncodeToString(ch.Sum(nil)))
	hashCacheStore(clean, fi, md5Hex, crcHex)
	return md5Hex, crcHex, nil
}

var SaveExtensions = []string{
	".srm", ".sav", ".dsv", ".mcr", ".mcd", ".brm",
	".eep", ".sra", ".fla", ".mpk", ".nv", ".a1.bin",
}

var (
	stateSlotRegex      = regexp.MustCompile(`\.state(\d+)?$`)
	canonicalSlotRegex  = regexp.MustCompile(`^slot\d+$`)
	remoteSlotNumRegex  = regexp.MustCompile(`\.state(\d+)(?:\D|$)`)
	remoteSlot0TsRegex  = regexp.MustCompile(`\.state\s*\[`)
)

type LocalSave struct {
	Path     string
	FileName string
	MD5      string
	Size     int64
	ModTime  time.Time
}

type LocalState struct {
	Path      string
	FileName  string
	SlotKey   string // "auto", "slot0", "slot1".."slot9", ...
	SlotNum   int    // -1 for auto, 0..N for numbered
	ThumbPath string
	MD5       string
	Size      int64
	ModTime   time.Time
}

func MD5File(path string) (string, error) {
	clean := filepath.Clean(path)
	fi, err := os.Stat(clean)
	if err != nil {
		return "", err
	}
	if entry, ok := hashCacheLookup(clean, fi); ok && entry.md5 != "" {
		return entry.md5, nil
	}
	f, err := os.Open(clean)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := md5.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	sum := hex.EncodeToString(h.Sum(nil))
	hashCacheStore(clean, fi, sum, "")
	return sum, nil
}

func IsSaveFileForStem(fileName, romStem string) bool {
	lower := strings.ToLower(fileName)
	stemLower := strings.ToLower(romStem)
	for _, ext := range SaveExtensions {
		if lower == stemLower+ext {
			return true
		}
	}
	return false
}

// IsStateFileForStem matches RetroArch save states:
// <romStem>.state.auto, <romStem>.state, <romStem>.state1..N (excluding .png / .bak).
func IsStateFileForStem(fileName, romStem string) (slotKey string, slotNum int, ok bool) {
	lower := strings.ToLower(fileName)
	stemLower := strings.ToLower(romStem)
	if strings.HasSuffix(lower, ".png") || strings.HasSuffix(lower, ".bak") || strings.HasSuffix(lower, ".tmp") {
		return "", 0, false
	}
	if lower == stemLower+".state.auto" {
		return "auto", -1, true
	}
	if strings.HasPrefix(lower, stemLower+".state") {
		rest := lower[len(stemLower):]
		m := stateSlotRegex.FindStringSubmatch(rest)
		if m != nil {
			if m[1] == "" {
				return "slot0", 0, true
			}
			n, err := strconv.Atoi(m[1])
			if err == nil {
				return fmt.Sprintf("slot%d", n), n, true
			}
		}
	}
	return "", 0, false
}

// IsCanonicalSlotKey returns true only for "auto" or "slot<N>".
func IsCanonicalSlotKey(slotKey string) bool {
	return slotKey == "auto" || canonicalSlotRegex.MatchString(slotKey)
}

// SlotKeyFromNum maps StateSlotAuto (-1) to "auto" and 0..N to "slot<N>".
func SlotKeyFromNum(slot int) string {
	if slot < 0 {
		return "auto"
	}
	return fmt.Sprintf("slot%d", slot)
}

// LocalStateFileName builds the ROCKNIX RetroArch state filename for a canonical slotKey.
// Returns "" for non-canonical (custom/historical) slot keys so callers never clobber Slot 0.
func LocalStateFileName(romStem, slotKey string) string {
	switch {
	case slotKey == "auto":
		return romStem + ".state.auto"
	case slotKey == "slot0":
		return romStem + ".state"
	case canonicalSlotRegex.MatchString(slotKey):
		n := strings.TrimPrefix(slotKey, "slot")
		if n == "0" || n == "" {
			return romStem + ".state"
		}
		return romStem + ".state" + n
	default:
		return ""
	}
}

func SlotKeyDisplayName(slotKey string) string {
	switch {
	case slotKey == "auto":
		return "Auto State"
	case strings.HasPrefix(slotKey, "slot"):
		return "Slot " + strings.TrimPrefix(slotKey, "slot")
	case strings.HasPrefix(slotKey, "custom:"):
		return strings.TrimPrefix(slotKey, "custom:")
	default:
		return slotKey
	}
}

func SlotNumFromKey(slotKey string) *int {
	if slotKey == "auto" {
		return nil
	}
	if strings.HasPrefix(slotKey, "slot") {
		if n, err := strconv.Atoi(strings.TrimPrefix(slotKey, "slot")); err == nil {
			return &n
		}
	}
	return nil
}

// NormalizeRemoteSlotKey maps a RomM server state filename to a canonical local slotKey.
func NormalizeRemoteSlotKey(romStem, remoteFileName string) (slotKey string, slotNum int) {
	if sk, sn, ok := IsStateFileForStem(remoteFileName, romStem); ok {
		return sk, sn
	}
	lower := strings.ToLower(remoteFileName)
	if strings.Contains(lower, ".state.auto") || (strings.Contains(lower, ".state") && strings.HasSuffix(lower, ".auto")) {
		return "auto", -1
	}
	if m := remoteSlotNumRegex.FindStringSubmatch(lower); m != nil {
		if n, err := strconv.Atoi(m[1]); err == nil {
			return fmt.Sprintf("slot%d", n), n
		}
	}
	if strings.HasSuffix(lower, ".state") || remoteSlot0TsRegex.MatchString(lower) {
		return "slot0", 0
	}
	base := strings.TrimSuffix(remoteFileName, filepath.Ext(remoteFileName))
	return "custom:" + base, 0
}

func ScanLocalSaves(platformRomDir, romStem string) []LocalSave {
	entries, err := os.ReadDir(platformRomDir)
	if err != nil {
		return nil
	}
	var out []LocalSave
	for _, e := range entries {
		if e.IsDir() || !IsSaveFileForStem(e.Name(), romStem) {
			continue
		}
		p := filepath.Join(platformRomDir, e.Name())
		fi, err := e.Info()
		if err != nil {
			continue
		}
		sum, err := MD5File(p)
		if err != nil {
			continue
		}
		out = append(out, LocalSave{
			Path:     p,
			FileName: e.Name(),
			MD5:      sum,
			Size:     fi.Size(),
			ModTime:  fi.ModTime(),
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].FileName < out[j].FileName })
	return out
}

func ScanLocalStates(savestatesPlatformDir, romStem string) []LocalState {
	entries, err := os.ReadDir(savestatesPlatformDir)
	if err != nil {
		return nil
	}
	var out []LocalState
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		slotKey, slotNum, ok := IsStateFileForStem(e.Name(), romStem)
		if !ok {
			continue
		}
		p := filepath.Join(savestatesPlatformDir, e.Name())
		fi, err := e.Info()
		if err != nil {
			continue
		}
		sum, err := MD5File(p)
		if err != nil {
			continue
		}
		thumb := ""
		if _, err := os.Stat(p + ".png"); err == nil {
			thumb = p + ".png"
		}
		out = append(out, LocalState{
			Path:      p,
			FileName:  e.Name(),
			SlotKey:   slotKey,
			SlotNum:   slotNum,
			ThumbPath: thumb,
			MD5:       sum,
			Size:      fi.Size(),
			ModTime:   fi.ModTime(),
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].SlotNum != out[j].SlotNum {
			return out[i].SlotNum < out[j].SlotNum
		}
		return out[i].SlotKey < out[j].SlotKey
	})
	return out
}
