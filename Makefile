.PHONY: test build-amd64 build-arm64 build-armv7 package package-rocknix package-knulli package-arkos package-muos package-nextui package-anbernic package-onion package-handhelds build-android-core build-android-apk build-all clean

BINARY_NAME := romm-rocknix
DIST_DIR := dist
PKG_STAGE := $(DIST_DIR)/RomM-Sync
ZIP_ROCKNIX := $(DIST_DIR)/RomM-Sync-ROCKNIX-aarch64.zip
ZIP_KNULLI := $(DIST_DIR)/RomM-Sync-Knulli-aarch64.zip
ZIP_ARKOS := $(DIST_DIR)/RomM-Sync-ArkOS-aarch64.zip
MUXAPP_MUOS := $(DIST_DIR)/RomM-Sync-muOS-aarch64.muxapp
PAK_NEXTUI := $(DIST_DIR)/RomM-Sync-NextUI-aarch64.pak.zip
ZIP_ANBERNIC := $(DIST_DIR)/RomM-Sync-Anbernic-aarch64.zip
ZIP_ONION := $(DIST_DIR)/RomM-Sync-Onion-armv7.zip
MUOS_STAGE := $(DIST_DIR)/muos-stage
MUOS_APP_DIR := $(MUOS_STAGE)/mnt/mmc/MUOS/application/RomM-Sync
NEXTUI_STAGE := $(DIST_DIR)/nextui-stage
NEXTUI_PAK_DIR := $(NEXTUI_STAGE)/RomM-Sync.pak
ONION_STAGE := $(DIST_DIR)/onion-stage
ONION_APP_DIR := $(ONION_STAGE)/RomM-Sync
APP_VERSION ?= 0.10.11
UPDATE_REPO ?=
ANDROID_HOME ?= $(HOME)/Android/Sdk
ANDROID_NDK_HOME ?= $(shell ls -d $(ANDROID_HOME)/ndk/* 2>/dev/null | sort -V | tail -n 1)
ANDROID_USER_HOME ?= $(HOME)/.android
GOPATH_BIN := $(shell go env GOPATH)/bin
ANDROID_APK_OUT := $(DIST_DIR)/romm-sync-android.apk

LDFLAGS := -s -w -X romm-sync/internal/version.AppVersion=$(APP_VERSION)
ifneq ($(UPDATE_REPO),)
LDFLAGS += -X romm-sync/internal/updater.DefaultRepo=$(UPDATE_REPO)
endif

GOMOBILE_LDFLAGS := -s -w -X romm-sync/internal/version.AppVersion=$(APP_VERSION)
ifneq ($(UPDATE_REPO),)
GOMOBILE_LDFLAGS += -X romm-sync/internal/updater.DefaultRepo=$(UPDATE_REPO)
endif

test:
	CGO_ENABLED=0 SDL_VIDEODRIVER=dummy go test -v ./...

build-amd64:
	mkdir -p $(DIST_DIR)
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="$(LDFLAGS)" -o $(DIST_DIR)/$(BINARY_NAME)-amd64 ./cmd/romm-rocknix

build-arm64:
	mkdir -p $(PKG_STAGE)
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -ldflags="$(LDFLAGS)" -o $(PKG_STAGE)/$(BINARY_NAME) ./cmd/romm-rocknix
	chmod +x $(PKG_STAGE)/$(BINARY_NAME)
	cp packaging/rocknix/config.example.json $(PKG_STAGE)/config.example.json
	cp README.md $(PKG_STAGE)/README.md

build-armv7:
	mkdir -p $(ONION_APP_DIR)/app
	CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=7 go build -trimpath -ldflags="$(LDFLAGS)" -o $(ONION_APP_DIR)/app/$(BINARY_NAME) ./cmd/romm-rocknix
	chmod +x $(ONION_APP_DIR)/app/$(BINARY_NAME)

package-rocknix: build-arm64
	cp packaging/rocknix/RomM-Sync.sh $(DIST_DIR)/RomM-Sync.sh
	chmod +x $(DIST_DIR)/RomM-Sync.sh
	rm -f $(ZIP_ROCKNIX)
	cd $(DIST_DIR) && zip -r RomM-Sync-ROCKNIX-aarch64.zip RomM-Sync.sh RomM-Sync

package-knulli: build-arm64
	cp packaging/knulli/RomM-Sync.sh $(DIST_DIR)/RomM-Sync.sh
	chmod +x $(DIST_DIR)/RomM-Sync.sh
	rm -f $(ZIP_KNULLI)
	cd $(DIST_DIR) && zip -r RomM-Sync-Knulli-aarch64.zip RomM-Sync.sh RomM-Sync

package-arkos: build-arm64
	cp packaging/arkos/RomM-Sync.sh $(DIST_DIR)/RomM-Sync.sh
	chmod +x $(DIST_DIR)/RomM-Sync.sh
	rm -f $(ZIP_ARKOS)
	cd $(DIST_DIR) && zip -r RomM-Sync-ArkOS-aarch64.zip RomM-Sync.sh RomM-Sync

package-anbernic: build-arm64
	cp packaging/anbernic/RomM-Sync.sh $(DIST_DIR)/RomM-Sync.sh
	chmod +x $(DIST_DIR)/RomM-Sync.sh
	rm -f $(ZIP_ANBERNIC)
	cd $(DIST_DIR) && zip -r RomM-Sync-Anbernic-aarch64.zip RomM-Sync.sh RomM-Sync

package-muos: build-arm64
	rm -rf $(MUOS_STAGE) $(MUXAPP_MUOS)
	mkdir -p $(MUOS_APP_DIR)/glyph
	cp $(PKG_STAGE)/$(BINARY_NAME) $(MUOS_APP_DIR)/$(BINARY_NAME)
	cp packaging/muos/mux_launch.sh $(MUOS_APP_DIR)/mux_launch.sh
	cp packaging/muos/mux_launch.ini $(MUOS_APP_DIR)/mux_launch.ini
	cp packaging/muos/glyph/app_icon.png $(MUOS_APP_DIR)/glyph/app_icon.png
	cp packaging/rocknix/config.example.json $(MUOS_APP_DIR)/config.example.json
	cp README.md $(MUOS_APP_DIR)/README.md
	chmod +x $(MUOS_APP_DIR)/$(BINARY_NAME) $(MUOS_APP_DIR)/mux_launch.sh
	cd $(MUOS_STAGE) && zip -r ../RomM-Sync-muOS-aarch64.muxapp mnt

package-nextui: build-arm64
	rm -rf $(NEXTUI_STAGE) $(PAK_NEXTUI)
	mkdir -p $(NEXTUI_PAK_DIR)
	cp $(PKG_STAGE)/$(BINARY_NAME) $(NEXTUI_PAK_DIR)/$(BINARY_NAME)
	cp packaging/nextui/launch.sh $(NEXTUI_PAK_DIR)/launch.sh
	cp packaging/rocknix/config.example.json $(NEXTUI_PAK_DIR)/config.example.json
	cp README.md $(NEXTUI_PAK_DIR)/README.md
	chmod +x $(NEXTUI_PAK_DIR)/$(BINARY_NAME) $(NEXTUI_PAK_DIR)/launch.sh
	cd $(NEXTUI_STAGE) && zip -r ../RomM-Sync-NextUI-aarch64.pak.zip RomM-Sync.pak

package-onion: build-armv7
	rm -f $(ZIP_ONION)
	cp packaging/onion/launch.sh $(ONION_APP_DIR)/launch.sh
	cp packaging/onion/onion-app.json $(ONION_APP_DIR)/config.json
	cp packaging/rocknix/config.example.json $(ONION_APP_DIR)/app/config.example.json
	cp README.md $(ONION_APP_DIR)/README.md
	chmod +x $(ONION_APP_DIR)/launch.sh
	cd $(ONION_STAGE) && zip -r ../RomM-Sync-Onion-armv7.zip RomM-Sync

package: package-rocknix

package-handhelds: package-rocknix package-knulli package-arkos package-muos package-nextui package-anbernic package-onion

build-android-core:
	mkdir -p android/app/libs
	ANDROID_HOME=$(ANDROID_HOME) ANDROID_NDK_HOME=$(ANDROID_NDK_HOME) PATH="$(GOPATH_BIN):$$PATH" \
		gomobile bind -v -trimpath -target=android/arm64 -androidapi 26 -ldflags="$(GOMOBILE_LDFLAGS)" -o android/app/libs/rommcore.aar ./mobile/rommcore

build-android-apk:
	mkdir -p $(DIST_DIR)
	cd android && ANDROID_HOME=$(ANDROID_HOME) ANDROID_USER_HOME=$(ANDROID_USER_HOME) ./gradlew testDebugUnitTest assembleRelease
	cp android/app/build/outputs/apk/release/app-release.apk $(ANDROID_APK_OUT)

build-all: package-handhelds build-android-core build-android-apk

clean:
	rm -rf $(DIST_DIR)
