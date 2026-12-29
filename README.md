# RomM-Sync (ROCKNIX & Android)

Offline-first [RomM](https://github.com/rommapp/romm) client and RetroArch launcher for **ROCKNIX OS** (`aarch64` handhelds) and **Android** (`arm64-v8a` phones, tablets, and handhelds).

## Features

- **Offline-First Game Library** — Browse platforms, Recent Play, Search, and Downloads from your RomM server; play downloaded games offline.
- **Cross-Device Save & State Sync** — Sync battery saves (`.srm` / `.sav`), save states (`.state` with live thumbnails and RZIP v1/v2 support), and BIOS/firmware across ROCKNIX, Android, and RomM Web.
- **Live Mid-Game Auto-Sync** — Automatically uploads changed saves/states during play and on exit, with conflict resolution (`Newest` / `Manual`).
- **RetroArch Config Manager (Android)** — Edit `user-overrides.cfg`, `retroarch-session.cfg` (user edits preserved across launches), core `.opt`, and override `.cfg` files directly, plus `Import .zip` / `Export .zip` config packs.
- **Diagnostic Logs** — Compact, Compact + RetroArch Config, and Full log export.
- **In-App Updates** — Check GitHub Releases automatically on startup (with `Update Now` / `Skip`) or manually from Settings on both Android and ROCKNIX.
- **Device Pairing** — QR Code pairing (RomM 5.0+), pairing code, username/password, and API token login.

## Installation

### ROCKNIX OS (`aarch64`)
1. Download `RomM-Sync-ROCKNIX-aarch64.zip` from GitHub Releases.
2. Extract `RomM-Sync.sh` and `RomM-Sync/` into `/storage/roms/ports/`.
3. Launch **RomM-Sync** from the **Ports** menu.
4. Connect using the on-screen QR setup, pairing code, or:
   ```bash
   /storage/roms/ports/RomM-Sync/romm-rocknix pair --server http://192.168.1.50:8080
   ```

### Android (`arm64-v8a`)
1. Install `romm-sync-android.apk` (`com.rommsync.app`, Android 8.0+).
2. Install RetroArch (`com.retroarch.aarch64` recommended) and grant All Files Access when prompted.
3. Configure your RomM server URL and sign in.

## Building from Source

```bash
# Run Go unit tests
make test

# Build ROCKNIX aarch64 package
UPDATE_REPO=owner/romm-sync make package

# Build Android Go core (.aar) & APK
UPDATE_REPO=owner/romm-sync make build-android-core build-android-apk
```

Environment variables supported by `Makefile`:
- `APP_VERSION` (default `0.6.0`)
- `UPDATE_REPO` (`owner/repo` for GitHub Releases in-app updates)
- `ANDROID_HOME` (default `$(HOME)/Android/Sdk`)
- `ANDROID_NDK_HOME` (auto-detected under `$(ANDROID_HOME)/ndk/`)
- `ANDROID_USER_HOME` (default `$(HOME)/.android`)

## License & Privacy

No credentials, tokens, or personal server addresses are bundled in this repository. All connection settings are stored locally on your device in `config.json` / app private storage.
