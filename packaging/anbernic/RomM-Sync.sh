#!/bin/bash
# RomM-Sync launcher for Anbernic Stock OS (aarch64)

if [ -f /etc/profile ]; then
  . /etc/profile
fi

CUR_DIR="$(cd "$(dirname "$0")" && pwd)"
APP_DIR="$CUR_DIR/RomM-Sync"
mkdir -p "$APP_DIR/logs"

export ROMM_PLATFORM="${ROMM_PLATFORM:-anbernic}"
export ROMM_APP_DIR="$APP_DIR"

chmod +x "$APP_DIR/romm-rocknix"
cd "$APP_DIR" || exit 1

exec "$APP_DIR/romm-rocknix" >> "$APP_DIR/logs/stdout.log" 2>&1
