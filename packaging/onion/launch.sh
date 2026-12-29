#!/bin/sh
# RomM-Sync launcher for Onion OS / Allium / Koriki / MinUI / spruce (ARMv7)

LAUNCHER_DIR="$(cd "$(dirname "$0")" && pwd)"
APP_DIR="$LAUNCHER_DIR/app"
mkdir -p "$APP_DIR/logs"

export ROMM_PLATFORM="${ROMM_PLATFORM:-onion}"
export ROMM_APP_DIR="$APP_DIR"
if [ -f /mnt/SDCARD/RetroArch/.retroarch/gamecontrollerdb.txt ]; then
  export SDL_GAMECONTROLLERCONFIG_FILE="${SDL_GAMECONTROLLERCONFIG_FILE:-/mnt/SDCARD/RetroArch/.retroarch/gamecontrollerdb.txt}"
fi

chmod +x "$APP_DIR/romm-rocknix"
cd "$APP_DIR" || exit 1

exec "$APP_DIR/romm-rocknix" >> "$APP_DIR/logs/stdout.log" 2>&1
