.PHONY: test build-amd64 build-arm64 package build-android-core build-android-apk build-all clean

BINARY_NAME := romm-rocknix
DIST_DIR := dist
PKG_STAGE := $(DIST_DIR)/RomM-Sync
ZIP_OUT := $(DIST_DIR)/RomM-Sync-ROCKNIX-aarch64.zip
APP_VERSION ?= 0.6.0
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

GOMOBILE_LDFLAGS := -X romm-sync/internal/version.AppVersion=$(APP_VERSION)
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

package: build-arm64
	cp packaging/rocknix/RomM-Sync.sh $(DIST_DIR)/RomM-Sync.sh
	chmod +x $(DIST_DIR)/RomM-Sync.sh $(PKG_STAGE)/$(BINARY_NAME)
	cp packaging/rocknix/config.example.json $(PKG_STAGE)/config.example.json
	cp README.md $(PKG_STAGE)/README.md
	rm -f $(ZIP_OUT)
	cd $(DIST_DIR) && zip -r RomM-Sync-ROCKNIX-aarch64.zip RomM-Sync.sh RomM-Sync

build-android-core:
	mkdir -p android/app/libs
	ANDROID_HOME=$(ANDROID_HOME) ANDROID_NDK_HOME=$(ANDROID_NDK_HOME) PATH="$(GOPATH_BIN):$$PATH" \
		gomobile bind -v -target=android/arm64 -androidapi 26 -ldflags="$(GOMOBILE_LDFLAGS)" -o android/app/libs/rommcore.aar ./mobile/rommcore

build-android-apk:
	mkdir -p $(DIST_DIR)
	cd android && ANDROID_HOME=$(ANDROID_HOME) ANDROID_USER_HOME=$(ANDROID_USER_HOME) ./gradlew testDebugUnitTest assembleDebug
	cp android/app/build/outputs/apk/debug/app-debug.apk $(ANDROID_APK_OUT)

build-all: package build-android-core build-android-apk

clean:
	rm -rf $(DIST_DIR)
