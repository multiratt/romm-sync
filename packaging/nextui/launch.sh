#!/bin/sh
# RomM-Sync launcher for NextUI / TrimUI (aarch64)

APP_DIR="$(cd "$(dirname "$0")" && pwd)"
mkdir -p "$APP_DIR/logs"

export ROMM_PLATFORM="${ROMM_PLATFORM:-nextui}"
export ROMM_APP_DIR="$APP_DIR"
if [ -f /mnt/SDCARD/Tools/gamecontrollerdb.txt ]; then
  export SDL_GAMECONTROLLERCONFIG_FILE="${SDL_GAMECONTROLLERCONFIG_FILE:-/mnt/SDCARD/Tools/gamecontrollerdb.txt}"
fi

chmod +x "$APP_DIR/romm-rocknix"
cd "$APP_DIR" || exit 1

exec "$APP_DIR/romm-rocknix" >> "$APP_DIR/logs/stdout.log" 2>&1
