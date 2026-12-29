package rocknix

import (
	"os"

	"romm-sync/internal/emu"
)

const (
	DefaultESSystemsPath = "/etc/emulationstation/es_systems.cfg"
	UserESSystemsPath    = "/storage/.config/emulationstation/es_systems.cfg"
	SystemCfgPath        = "/storage/.config/system/configs/system.cfg"
	InstalledCoresDir    = "/tmp/cores"
	UserCoresDir         = "/storage/.config/retroarch/cores"
	GameControllerDBPath = "/storage/.config/SDL-GameControllerDB/gamecontrollerdb.txt"
)

type Paths = emu.Paths

func CopyFileAtomic(src, dst string) error {
	return emu.CopyFileAtomic(src, dst)
}

func CopyFileAtomicPreserveTime(src, dst string) error {
	return emu.CopyFileAtomicPreserveTime(src, dst)
}

func WriteFileAtomic(dst string, data []byte, perm os.FileMode) error {
	return emu.WriteFileAtomic(dst, data, perm)
}

func BackupFile(filePath, backupDir string, keepCount int) (string, error) {
	return emu.BackupFile(filePath, backupDir, keepCount)
}
