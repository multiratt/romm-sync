package emu

import (
	"crypto/md5"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Paths holds the OS-agnostic storage layout for ROMs, save states, BIOS, and launcher.
type Paths struct {
	RomsDir       string
	SaveStatesDir string
	BIOSDir       string
	RunEmuPath    string
}

func (p Paths) PlatformRomDir(platformDir string) string {
	return filepath.Join(p.RomsDir, platformDir)
}

func (p Paths) PlatformSaveStatesDir(platformDir string) string {
	return filepath.Join(p.SaveStatesDir, platformDir)
}

func (p Paths) PlatformImagesDir(platformDir string) string {
	return filepath.Join(p.PlatformRomDir(platformDir), "images")
}

func (p Paths) PlatformGamelistPath(platformDir string) string {
	return filepath.Join(p.PlatformRomDir(platformDir), "gamelist.xml")
}

func (p Paths) SaveBackupDir(platformDir string) string {
	return filepath.Join(p.PlatformRomDir(platformDir), ".backup")
}

func (p Paths) StateBackupDir(platformDir string) string {
	return filepath.Join(p.PlatformSaveStatesDir(platformDir), ".backup")
}

// FileSnapshot represents a point-in-time hash and metadata snapshot of a file.
type FileSnapshot struct {
	Path    string
	MD5     string
	Size    int64
	ModTime time.Time
}

func CopyFileAtomic(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	tmp := dst + ".tmp"
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		_ = os.Remove(tmp)
		return err
	}
	_ = out.Sync()
	if err := out.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dst)
}

// CopyFileAtomicPreserveTime copies src to dst atomically and preserves src's ModTime.
func CopyFileAtomicPreserveTime(src, dst string) error {
	fi, statErr := os.Stat(src)
	if err := CopyFileAtomic(src, dst); err != nil {
		return err
	}
	if statErr == nil {
		_ = os.Chtimes(dst, fi.ModTime(), fi.ModTime())
	}
	return nil
}

func WriteFileAtomic(dst string, data []byte, perm os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	tmp := dst + ".tmp"
	if err := os.WriteFile(tmp, data, perm); err != nil {
		return err
	}
	if f, err := os.Open(tmp); err == nil {
		_ = f.Sync()
		_ = f.Close()
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// BackupFile copies filePath into backupDir with a UTC timestamp prefix and prunes
// older backups matching the same base filename if keepCount > 0.
func BackupFile(filePath, backupDir string, keepCount int) (string, error) {
	if _, err := os.Stat(filePath); err != nil {
		if os.IsNotExist(err) {
			return "", nil
		}
		return "", err
	}
	if err := os.MkdirAll(backupDir, 0o755); err != nil {
		return "", err
	}
	base := filepath.Base(filePath)
	ts := time.Now().UTC().Format("20060102T150405.000000000Z")
	dst := filepath.Join(backupDir, fmt.Sprintf("%s_%s", ts, base))
	if err := CopyFileAtomic(filePath, dst); err != nil {
		return "", fmt.Errorf("backup %s: %w", filePath, err)
	}
	if keepCount > 0 {
		_ = pruneBackups(backupDir, base, keepCount)
	}
	return dst, nil
}

func pruneBackups(backupDir, base string, keepCount int) error {
	entries, err := os.ReadDir(backupDir)
	if err != nil {
		return err
	}
	suffix := "_" + base
	var matches []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), suffix) {
			matches = append(matches, e.Name())
		}
	}
	if len(matches) <= keepCount {
		return nil
	}
	sort.Strings(matches)
	for _, name := range matches[:len(matches)-keepCount] {
		_ = os.Remove(filepath.Join(backupDir, name))
	}
	return nil
}

// SnapshotMatchingFiles captures {path -> FileSnapshot} for files in dir matching predicate.
func SnapshotMatchingFiles(dir string, match func(name string) bool) map[string]FileSnapshot {
	out := map[string]FileSnapshot{}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return out
	}
	for _, e := range entries {
		if e.IsDir() || !match(e.Name()) {
			continue
		}
		p := filepath.Join(dir, e.Name())
		fi, err := e.Info()
		if err != nil {
			continue
		}
		sum, err := fileMD5(p)
		if err != nil {
			continue
		}
		out[p] = FileSnapshot{
			Path:    p,
			MD5:     sum,
			Size:    fi.Size(),
			ModTime: fi.ModTime(),
		}
	}
	return out
}

// DiffSnapshots returns snapshots present in after that were created or changed relative to before.
func DiffSnapshots(before, after map[string]FileSnapshot) []FileSnapshot {
	var changed []FileSnapshot
	for p, aft := range after {
		bef, ok := before[p]
		if !ok || bef.MD5 != aft.MD5 {
			changed = append(changed, aft)
		}
	}
	return changed
}

func fileMD5(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := md5.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
