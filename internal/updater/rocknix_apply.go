package updater

import (
	"archive/zip"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
)

func isELF64AArch64(data []byte) bool {
	if len(data) < 20 {
		return false
	}
	// ELF magic, 64-bit class (2), little-endian (1), e_machine EM_AARCH64 (183 = 0x00B7)
	return data[0] == 0x7f && data[1] == 'E' && data[2] == 'L' && data[3] == 'F' &&
		data[4] == 2 && data[5] == 1 && data[18] == 0xB7 && data[19] == 0x00
}

func isELF32ARM(data []byte) bool {
	if len(data) < 20 {
		return false
	}
	// ELF magic, 32-bit class (1), little-endian (1), e_machine EM_ARM (40 = 0x0028)
	return data[0] == 0x7f && data[1] == 'E' && data[2] == 'L' && data[3] == 'F' &&
		data[4] == 1 && data[5] == 1 && data[18] == 0x28 && data[19] == 0x00
}

func isValidExecutableForArch(data []byte, goarch string) bool {
	switch goarch {
	case "arm64":
		return isELF64AArch64(data)
	case "arm":
		return isELF32ARM(data)
	default:
		return isELF64AArch64(data) || isELF32ARM(data)
	}
}

// ApplyROCKNIXZip safely installs the updated handheld binary from a CFW .zip or .muxapp archive.
func ApplyROCKNIXZip(zipPath, appDir string) (string, error) {
	return ApplyZipUpdate(zipPath, appDir)
}

// ApplyZipUpdate safely installs the updated romm-rocknix binary (and launcher script if present)
// from a .zip or .muxapp archive into appDir without touching config.json, romm-sync.db, ROMs, saves, states, or BIOS.
// Returns the installed binary path so the caller can relaunch cleanly via syscall.Exec.
func ApplyZipUpdate(zipPath, appDir string) (string, error) {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return "", fmt.Errorf("open update zip: %w", err)
	}
	defer zr.Close()

	var binFile *zip.File
	var shFile *zip.File
	for _, zf := range zr.File {
		if zf.FileInfo().IsDir() {
			continue
		}
		clean := strings.TrimPrefix(path.Clean(strings.ReplaceAll(zf.Name, "\\", "/")), "/")
		if strings.HasPrefix(clean, "../") || clean == ".." {
			continue
		}
		base := path.Base(clean)
		if base == "romm-rocknix" && (clean == "romm-rocknix" || clean == "RomM-Sync/romm-rocknix" || clean == "RomM-Sync/app/romm-rocknix" || clean == "RomM-Sync.pak/romm-rocknix" || strings.HasSuffix(clean, "/RomM-Sync/romm-rocknix") || strings.HasSuffix(clean, "/RomM-Sync/app/romm-rocknix") || strings.HasSuffix(clean, "/RomM-Sync.pak/romm-rocknix")) {
			binFile = zf
		} else if base == "RomM-Sync.sh" && (clean == "RomM-Sync.sh" || strings.HasSuffix(clean, "/RomM-Sync.sh")) {
			shFile = zf
		}
	}
	if binFile == nil {
		return "", fmt.Errorf("update archive does not contain romm-rocknix binary")
	}

	if err := os.MkdirAll(appDir, 0o755); err != nil {
		return "", fmt.Errorf("mkdir app dir: %w", err)
	}

	newBin := filepath.Join(appDir, "romm-rocknix.new")
	curBin := filepath.Join(appDir, "romm-rocknix")
	oldBin := filepath.Join(appDir, "romm-rocknix.old")

	rc, err := binFile.Open()
	if err != nil {
		return "", fmt.Errorf("open binary in zip: %w", err)
	}
	out, err := os.OpenFile(newBin, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		_ = rc.Close()
		return "", fmt.Errorf("create staged binary: %w", err)
	}
	var hdr [20]byte
	hn, _ := io.ReadFull(rc, hdr[:])
	if !isValidExecutableForArch(hdr[:hn], runtime.GOARCH) {
		_ = out.Close()
		_ = rc.Close()
		_ = os.Remove(newBin)
		return "", fmt.Errorf("update binary is not a valid Linux ARM executable for %s", runtime.GOARCH)
	}
	if _, err := out.Write(hdr[:hn]); err != nil {
		_ = out.Close()
		_ = rc.Close()
		_ = os.Remove(newBin)
		return "", err
	}
	if _, err := io.Copy(out, io.LimitReader(rc, 128*1024*1024)); err != nil {
		_ = out.Close()
		_ = rc.Close()
		_ = os.Remove(newBin)
		return "", fmt.Errorf("extract binary: %w", err)
	}
	_ = rc.Close()
	if err := out.Sync(); err != nil {
		_ = out.Close()
		_ = os.Remove(newBin)
		return "", err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(newBin)
		return "", err
	}
	_ = os.Chmod(newBin, 0o755)

	// Atomic swap with rollback on failure.
	hadOld := false
	if _, err := os.Stat(curBin); err == nil {
		_ = os.Remove(oldBin)
		if err := os.Rename(curBin, oldBin); err != nil {
			_ = os.Remove(newBin)
			return "", fmt.Errorf("backup current binary: %w", err)
		}
		hadOld = true
	}
	if err := os.Rename(newBin, curBin); err != nil {
		if hadOld {
			_ = os.Rename(oldBin, curBin)
		}
		_ = os.Remove(newBin)
		return "", fmt.Errorf("install new binary: %w", err)
	}

	// Update launcher script in parent folder if present (best-effort).
	if shFile != nil {
		parentSh := filepath.Join(filepath.Dir(appDir), "RomM-Sync.sh")
		if _, err := os.Stat(parentSh); err == nil {
			if src, oErr := shFile.Open(); oErr == nil {
				data, rErr := io.ReadAll(io.LimitReader(src, 128*1024))
				_ = src.Close()
				if rErr == nil && len(data) > 0 {
					tmpSh := parentSh + ".tmp"
					if os.WriteFile(tmpSh, data, 0o755) == nil {
						_ = os.Rename(tmpSh, parentSh)
					}
				}
			}
		}
	}

	return curBin, nil
}
