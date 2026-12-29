package rocknix

import "romm-sync/internal/emu"

// RomMToRocknixDir maps RomM platform slugs (slug or fs_slug) to ROCKNIX ROM folder names.
var RomMToRocknixDir = emu.RomMToPlatformDir

// ArchiveKeepPlatforms MUST keep .zip ROMs compressed (arcade ROM sets, NeoGeo, FBNeo, etc.).
var ArchiveKeepPlatforms = emu.ArchiveKeepPlatforms

func ResolvePlatformDir(slug, fsSlug string, overrides map[string]string) string {
	return emu.ResolvePlatformDir(slug, fsSlug, overrides)
}

func KeepArchive(platformDir string) bool {
	return emu.KeepArchive(platformDir)
}
