package rocknix

import (
	"romm-sync/internal/emu"
	"romm-sync/internal/platform"
)

// RomMToRocknixDir maps RomM platform slugs (slug or fs_slug) to default ROM folder names.
var RomMToRocknixDir = emu.RomMToPlatformDir

// ArchiveKeepPlatforms MUST keep .zip ROMs compressed (arcade ROM sets, NeoGeo, FBNeo, etc.).
var ArchiveKeepPlatforms = emu.ArchiveKeepPlatforms

// ResolvePlatformDir resolves the ROM directory for slug/fsSlug using explicit user overrides,
// then detected CFW profile aliases (e.g. PS/MD/FC/SFC on Onion or Anbernic Stock), then defaults.
func ResolvePlatformDir(slug, fsSlug string, overrides map[string]string) string {
	return emu.ResolvePlatformDirWithProfile(slug, fsSlug, overrides, platform.Detect().PlatformAliases)
}

func KeepArchive(platformDir string) bool {
	return emu.KeepArchive(platformDir)
}
