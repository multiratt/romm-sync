package version

// AppVersion is the unified release version shared across ROCKNIX and Android.
// It may be overridden at build time with:
//
//	-ldflags "-X romm-sync/internal/version.AppVersion=0.6.0"
var AppVersion = "0.10.11"
