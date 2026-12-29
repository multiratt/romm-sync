#!/bin/sh
# RomM-Sync launcher for muOS / MustardOS (aarch64)

if [ -f /opt/muos/script/var/func.sh ]; then
  . /opt/muos/script/var/func.sh
fi

APP_DIR="$(cd "$(dirname "$0")" && pwd)"
mkdir -p "$APP_DIR/logs"

export ROMM_PLATFORM="${ROMM_PLATFORM:-muos}"
export ROMM_APP_DIR="$APP_DIR"
if [ -f /opt/muos/device/current/control/gamecontrollerdb.txt ]; then
  export SDL_GAMECONTROLLERCONFIG_FILE="${SDL_GAMECONTROLLERCONFIG_FILE:-/opt/muos/device/current/control/gamecontrollerdb.txt}"
fi

chmod +x "$APP_DIR/romm-rocknix"
cd "$APP_DIR" || exit 1

exec "$APP_DIR/romm-rocknix" >> "$APP_DIR/logs/stdout.log" 2>&1
