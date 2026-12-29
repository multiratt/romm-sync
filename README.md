# RomM-Sync (Multi-CFW Handhelds & Android)

Offline-first [RomM](https://github.com/rommapp/romm) client and RetroArch launcher for **Linux retro handheld CFWs** (`aarch64`) and **Android** (`arm64-v8a` phones, tablets, and handhelds).

## Supported Platforms

| Platform / OS | Package | Status | Default Install Location |
|---|---|---|---|
| **Android** (`arm64-v8a`, 8.0+) | `romm-sync-android.apk` | Verified on hardware | Install APK (`com.rommsync.app`) |
| **ROCKNIX OS** (`aarch64`) | `RomM-Sync-ROCKNIX-aarch64.zip` | Verified on hardware | `/storage/roms/ports/` (or `/games-external/roms/ports/`) |
| **Knulli / Batocera** (`aarch64`) | `RomM-Sync-Knulli-aarch64.zip` | Preview (untested on hardware) | `/userdata/roms/tools/` |
| **ArkOS / dArkOS** (`aarch64`) | `RomM-Sync-ArkOS-aarch64.zip` | Preview (untested on hardware) | `/roms/ports/` or `/roms2/ports/` |
| **muOS / MustardOS** (`aarch64`) | `RomM-Sync-muOS-aarch64.muxapp` | Preview (untested on hardware) | Copy to `ARCHIVE/` and install via Archive Manager |
| **NextUI / TrimUI** (`aarch64`) | `RomM-Sync-NextUI-aarch64.pak.zip` | Preview (untested on hardware) | Extract `RomM-Sync.pak/` into `SD_ROOT/Tools/<platform>/` |
| **Anbernic Stock OS** (`aarch64`) | `RomM-Sync-Anbernic-aarch64.zip` | Preview (untested on hardware) | Extract into `/mnt/mmc/Roms/APPS/` or `/mnt/sdcard/Roms/APPS/` |
| **Onion / Allium / MinUI / spruce / Koriki** (`armv7`) | `RomM-Sync-Onion-armv7.zip` | Preview (untested on hardware) | Extract `RomM-Sync/` into `/mnt/SDCARD/App/` |

> Preview CFW packages share the same Go core and auto-detect CFW paths, dual-SD storage roots, RetroArch binaries/configs, and GitHub Release update assets (`ROMM_PLATFORM` can override detection). Feedback and device testing PRs are welcome!

## Features

- **Offline-First Game Library** — Browse platforms, Recent Play, Search, and Downloads from your RomM server; play downloaded games offline.
- **Cross-Device Save & State Sync** — Sync battery saves (`.srm` / `.sav`), save states (`.state` with live thumbnails and RZIP v1/v2 support), and BIOS/firmware across handhelds, Android, and RomM Web.
- **Live Mid-Game Auto-Sync** — Automatically uploads changed saves/states during play and on exit, with conflict resolution (`Newest` / `Manual`).
- **Automatic CFW & Dual-SD Detection** — Detects ROCKNIX, Knulli/Batocera, ArkOS/dArkOS, and muOS automatically, including secondary SD paths (`/games-external`, `/roms2`, `/mnt/sdcard`).
- **RetroArch Config Manager (Android)** — Edit `user-overrides.cfg`, `retroarch-session.cfg` (user edits preserved across launches), core `.opt`, and override `.cfg` files directly, plus `Import` / `Export` `.zip` config packs and one-click save setup.
- **Periodic In-App Updates** — Automatically checks GitHub Releases on startup, on resume (Android), and every 15 minutes while open (matches your OS package automatically; respects skipped versions).
- **Device Pairing** — QR Code pairing (RomM 5.0+), pairing code, username/password, and API token login.

## Installation

### ROCKNIX OS (`aarch64`)
1. Download `RomM-Sync-ROCKNIX-aarch64.zip` from GitHub Releases.
2. Extract `RomM-Sync.sh` and `RomM-Sync/` into `/storage/roms/ports/`.
3. Run **Update Gamelist** if needed and launch **RomM-Sync** from **Ports**.
4. Connect using the on-screen QR setup, pairing code, or:
   ```bash
   /storage/roms/ports/RomM-Sync/romm-rocknix pair --server http://192.168.1.50:8080
   ```

### Knulli / Batocera (`aarch64` — Preview)
1. Download `RomM-Sync-Knulli-aarch64.zip`.
2. Extract `RomM-Sync.sh` and `RomM-Sync/` into `/userdata/roms/tools/`.
3. Press **Start → Game Settings → Update Gamelist**, then launch **RomM-Sync** from **Tools**.
4. Enable **Search For Local Art** in Frontend Developer Options for downloaded cover art.

### ArkOS / dArkOS (`aarch64` — Preview)
1. Download `RomM-Sync-ArkOS-aarch64.zip`.
2. Extract `RomM-Sync.sh` and `RomM-Sync/` into `/roms/ports/` (or `/roms2/ports/` on dual-SD setups).
3. Press **Start → Game Settings → Update Gamelist**, then launch **RomM-Sync** from **Ports**.

### muOS / MustardOS (`aarch64` — Preview)
1. Download `RomM-Sync-muOS-aarch64.muxapp`.
2. Copy the `.muxapp` file into your SD card `ARCHIVE/` folder (`/mnt/mmc/ARCHIVE/` or `/mnt/sdcard/ARCHIVE/`).
3. Open **Applications → Archive Manager** and install `RomM-Sync`.
4. Launch **RomM-Sync** from **Applications**.

### NextUI / TrimUI (`aarch64` — Preview)
1. Download `RomM-Sync-NextUI-aarch64.pak.zip`.
2. Extract the `RomM-Sync.pak/` folder into `SD_ROOT/Tools/<platform>/` on your SD card.
3. Launch **RomM-Sync** from the **Tools** menu.

### Anbernic Stock OS (`aarch64` — Preview)
1. Download `RomM-Sync-Anbernic-aarch64.zip`.
2. Extract `RomM-Sync.sh` and `RomM-Sync/` into `/mnt/mmc/Roms/APPS/` (or `/mnt/sdcard/Roms/APPS/`).
3. Launch **RomM-Sync** from **App Center / Apps**.

### Onion OS / Allium / MinUI / spruce / Koriki (`armv7` — Preview)
1. Download `RomM-Sync-Onion-armv7.zip`.
2. Extract `RomM-Sync/` into `/mnt/SDCARD/App/` (contains `launch.sh` and `config.json`).
3. Launch **RomM-Sync** from the **Apps** menu.

### Android (`arm64-v8a`)
1. Install `romm-sync-android.apk` (`com.rommsync.app`, Android 8.0+).
2. Install RetroArch (`com.retroarch.aarch64` recommended) and grant All Files Access when prompted.
3. Configure your RomM server URL and sign in.

## Building from Source

```bash
# Run Go unit tests
make test

# Build all handheld CFW packages (ROCKNIX, Knulli, ArkOS, muOS)
UPDATE_REPO=owner/romm-sync make package-handhelds

# Build Android Go core (.aar) & APK
UPDATE_REPO=owner/romm-sync make build-android-core build-android-apk
```

Environment variables supported by `Makefile`:
- `APP_VERSION` (default `0.9.1`)
- `UPDATE_REPO` (`owner/repo` for GitHub Releases in-app updates)
- `ANDROID_HOME` (default `$(HOME)/Android/Sdk`)
- `ANDROID_NDK_HOME` (auto-detected under `$(ANDROID_HOME)/ndk/`)
- `ANDROID_USER_HOME` (default `$(HOME)/.android`)

### Store Manifests & Folder Overrides
- Metadata templates for third-party app catalogs are included under `packaging/nextui/pak.json` (NextUI Pak Store) and `packaging/portmaster/port.json` (PortMaster).
- Custom ROM folder names can be set via `platform_overrides` in `config.json` (takes priority over detected CFW aliases such as `PS`, `MD`, `FC`, and `SFC` on Onion OS / Anbernic Stock OS).
- Check which CFW profile was detected in **Settings → Display & Input → Detected CFW Profile**.

## License & Privacy

No credentials, tokens, or personal server addresses are bundled in this repository. All connection settings are stored locally on your device in `config.json` / app private storage.
