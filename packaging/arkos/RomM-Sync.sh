#!/bin/bash
# RomM-Sync launcher for ArkOS / dArkOS (aarch64)

if [ -f /etc/profile ]; then
  . /etc/profile
fi

CUR_DIR="$(cd "$(dirname "$0")" && pwd)"
APP_DIR="$CUR_DIR/RomM-Sync"
mkdir -p "$APP_DIR/logs"

export ROMM_PLATFORM="${ROMM_PLATFORM:-arkos}"
export ROMM_APP_DIR="$APP_DIR"
export SDL_GAMECONTROLLERCONFIG_FILE="${SDL_GAMECONTROLLERCONFIG_FILE:-$CUR_DIR/PortMaster/gamecontrollerdb.txt}"

chmod +x "$APP_DIR/romm-rocknix"
cd "$APP_DIR" || exit 1

exec "$APP_DIR/romm-rocknix" >> "$APP_DIR/logs/stdout.log" 2>&1
