package updater

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	AndroidAssetName = "romm-sync-android.apk"
	ROCKNIXAssetName = "RomM-Sync-ROCKNIX-aarch64.zip"
	KnulliAssetName  = "RomM-Sync-Knulli-aarch64.zip"
	ArkOSAssetName   = "RomM-Sync-ArkOS-aarch64.zip"
	MuOSAssetName    = "RomM-Sync-muOS-aarch64.muxapp"
	NextUIAssetName   = "RomM-Sync-NextUI-aarch64.pak.zip"
	AnbernicAssetName = "RomM-Sync-Anbernic-aarch64.zip"
	OnionAssetName    = "RomM-Sync-Onion-armv7.zip"
)

// AssetNameForTarget returns the expected GitHub Release asset filename for a target platform key.
func AssetNameForTarget(target string) string {
	switch strings.ToLower(strings.TrimSpace(target)) {
	case "android":
		return AndroidAssetName
	case "knulli", "batocera":
		return KnulliAssetName
	case "arkos", "darkos":
		return ArkOSAssetName
	case "muos", "mustardos":
		return MuOSAssetName
	case "nextui", "trimui":
		return NextUIAssetName
	case "anbernic", "stock":
		return AnbernicAssetName
	case "onion", "onionos", "allium", "minui", "spruce", "koriki":
		return OnionAssetName
	default:
		return ROCKNIXAssetName
	}
}

// DefaultRepo is injected at build time via:
//
//	-ldflags "-X romm-sync/internal/updater.DefaultRepo=owner/repo"
var DefaultRepo = ""

// APIBaseURL may be overridden in tests.
var APIBaseURL = "https://api.github.com"

// ReleaseInfo describes the latest release discovered on GitHub Releases.
type ReleaseInfo struct {
	Repo           string `json:"repo"`
	CurrentVersion string `json:"current_version"`
	LatestVersion  string `json:"latest_version"`
	TagName        string `json:"tag_name"`
	ReleaseURL     string `json:"release_url"`
	AssetName      string `json:"asset_name"`
	AssetURL       string `json:"asset_url"`
	AssetSize      int64  `json:"asset_size"`
	AssetSHA256    string `json:"asset_sha256,omitempty"`
	Notes          string   `json:"notes"`
	ShortNotes     []string `json:"short_notes,omitempty"`
	PublishedAt    string `json:"published_at,omitempty"`
	HasUpdate      bool   `json:"has_update"`
	Skipped        bool   `json:"skipped"`
	CheckedAt      string `json:"checked_at"`
}

type githubRelease struct {
	TagName     string        `json:"tag_name"`
	HTMLURL     string        `json:"html_url"`
	Body        string        `json:"body"`
	PublishedAt string        `json:"published_at"`
	Draft       bool          `json:"draft"`
	Prerelease  bool          `json:"prerelease"`
	Assets      []githubAsset `json:"assets"`
}

type githubAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
	Size               int64  `json:"size"`
	Digest             string `json:"digest"`
}

// ResolveRepo returns the effective "owner/repo" slug from explicit override, env, or build-time DefaultRepo.
func ResolveRepo(override string) string {
	for _, cand := range []string{override, os.Getenv("ROMM_UPDATE_REPO"), DefaultRepo} {
		s := strings.TrimSpace(cand)
		s = strings.TrimPrefix(s, "https://github.com/")
		s = strings.TrimPrefix(s, "http://github.com/")
		s = strings.TrimSuffix(s, ".git")
		s = strings.Trim(s, "/")
		if s == "" {
			continue
		}
		parts := strings.Split(s, "/")
		if len(parts) == 2 && parts[0] != "" && parts[1] != "" && !strings.Contains(s, "..") && !strings.ContainsAny(s, " \t\r\n") {
			return parts[0] + "/" + parts[1]
		}
	}
	return ""
}

// NormalizeVersion trims a leading "v" and any "-suffix" / "+meta" portion for display or comparison.
func NormalizeVersion(v string) string {
	s := strings.TrimSpace(v)
	s = strings.TrimPrefix(strings.TrimPrefix(s, "v"), "V")
	if idx := strings.IndexAny(s, "-+"); idx > 0 {
		s = s[:idx]
	}
	return strings.TrimSpace(s)
}

func parseVersionParts(v string) []int {
	norm := NormalizeVersion(v)
	if norm == "" {
		return []int{0, 0, 0}
	}
	raw := strings.Split(norm, ".")
	out := make([]int, 0, max(3, len(raw)))
	for _, p := range raw {
		n, err := strconv.Atoi(strings.TrimSpace(p))
		if err != nil || n < 0 {
			n = 0
		}
		out = append(out, n)
	}
	for len(out) < 3 {
		out = append(out, 0)
	}
	return out
}

// CompareVersions compares two SemVer-like strings, returning -1 if a<b, 0 if a==b, 1 if a>b.
func CompareVersions(a, b string) int {
	pa := parseVersionParts(a)
	pb := parseVersionParts(b)
	maxLen := len(pa)
	if len(pb) > maxLen {
		maxLen = len(pb)
	}
	for i := 0; i < maxLen; i++ {
		va, vb := 0, 0
		if i < len(pa) {
			va = pa[i]
		}
		if i < len(pb) {
			vb = pb[i]
		}
		if va < vb {
			return -1
		}
		if va > vb {
			return 1
		}
	}
	return 0
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// CheckLatest fetches the latest GitHub Release for repo and matches the asset for target ("android" or "rocknix").
func CheckLatest(ctx context.Context, repo, currentVersion, target, skippedVersion string) (*ReleaseInfo, error) {
	repo = ResolveRepo(repo)
	if repo == "" {
		return nil, fmt.Errorf("update repository is not configured (set Update Repo or build with UPDATE_REPO)")
	}
	wantAsset := AssetNameForTarget(target)

	url := strings.TrimRight(APIBaseURL, "/") + "/repos/" + repo + "/releases/latest"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "RomM-Sync/"+NormalizeVersion(currentVersion))

	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("check update failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return nil, fmt.Errorf("no published release found at %s", repo)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GitHub API returned HTTP %d", resp.StatusCode)
	}

	var rel githubRelease
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4*1024*1024)).Decode(&rel); err != nil {
		return nil, fmt.Errorf("decode release metadata: %w", err)
	}

	latestNorm := NormalizeVersion(rel.TagName)
	info := &ReleaseInfo{
		Repo:           repo,
		CurrentVersion: NormalizeVersion(currentVersion),
		LatestVersion:  latestNorm,
		TagName:        rel.TagName,
		ReleaseURL:     rel.HTMLURL,
		Notes:          strings.TrimSpace(rel.Body),
		ShortNotes:     ExtractShortNotes(rel.Body),
		PublishedAt:    rel.PublishedAt,
		CheckedAt:      time.Now().Format(time.RFC3339),
	}

	for _, a := range rel.Assets {
		if strings.EqualFold(a.Name, wantAsset) {
			info.AssetName = a.Name
			info.AssetURL = a.BrowserDownloadURL
			info.AssetSize = a.Size
			if strings.HasPrefix(strings.ToLower(a.Digest), "sha256:") {
				info.AssetSHA256 = strings.ToLower(strings.TrimPrefix(a.Digest[len("sha256:"):], ""))
			}
			break
		}
	}

	info.HasUpdate = info.LatestVersion != "" && CompareVersions(info.LatestVersion, info.CurrentVersion) > 0 && info.AssetURL != ""
	if strings.TrimSpace(skippedVersion) != "" && CompareVersions(info.LatestVersion, skippedVersion) == 0 {
		info.Skipped = true
	}
	return info, nil
}

// DownloadAsset streams the release asset to destPath atomically and verifies SHA-256 when provided.
func DownloadAsset(ctx context.Context, info *ReleaseInfo, destPath string, progress func(downloaded, total int64)) error {
	if info == nil || strings.TrimSpace(info.AssetURL) == "" {
		return fmt.Errorf("no downloadable asset URL")
	}
	if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
		return fmt.Errorf("mkdir update dir: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, info.AssetURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "RomM-Sync/"+info.CurrentVersion)

	client := &http.Client{Timeout: 10 * time.Minute}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("download update: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download update HTTP %d", resp.StatusCode)
	}

	total := info.AssetSize
	if resp.ContentLength > 0 {
		total = resp.ContentLength
	}

	tmpPath := destPath + ".part"
	f, err := os.Create(tmpPath)
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	cleanup := func() {
		_ = f.Close()
		_ = os.Remove(tmpPath)
	}

	h := sha256.New()
	buf := make([]byte, 64*1024)
	var done int64
	var lastReport int64
	for {
		n, rErr := resp.Body.Read(buf)
		if n > 0 {
			if _, wErr := f.Write(buf[:n]); wErr != nil {
				cleanup()
				return fmt.Errorf("write update: %w", wErr)
			}
			_, _ = h.Write(buf[:n])
			done += int64(n)
			if progress != nil && (done-lastReport >= 128*1024 || rErr == io.EOF) {
				lastReport = done
				progress(done, total)
			}
		}
		if rErr == io.EOF {
			break
		}
		if rErr != nil {
			cleanup()
			return fmt.Errorf("read update stream: %w", rErr)
		}
	}
	if done == 0 {
		cleanup()
		return fmt.Errorf("downloaded update file is empty")
	}
	if err := f.Sync(); err != nil {
		cleanup()
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}

	if want := strings.ToLower(strings.TrimSpace(info.AssetSHA256)); want != "" {
		got := hex.EncodeToString(h.Sum(nil))
		if got != want {
			_ = os.Remove(tmpPath)
			return fmt.Errorf("SHA-256 mismatch (got %s, want %s)", got[:12], want[:12])
		}
	}

	if err := os.Rename(tmpPath, destPath); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("finalize update file: %w", err)
	}
	if progress != nil {
		progress(done, total)
	}
	return nil
}

// ExtractShortNotes extracts concise plain-text bullet points for in-app display and update popups.
// It prefers a "## Highlights" / "## Summary" section when present; otherwise it extracts the first
// concise bullet items from markdown release notes, preserving the full body in ReleaseInfo.Notes.
func ExtractShortNotes(body string) []string {
	lines := strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n")
	var highlights []string
	var fallback []string
	inHighlights := false
	for _, raw := range lines {
		t := strings.TrimSpace(raw)
		if t == "" {
			continue
		}
		if strings.HasPrefix(t, "#") {
			head := strings.ToLower(strings.TrimSpace(strings.TrimLeft(t, "#")))
			if strings.HasPrefix(head, "highlight") || strings.HasPrefix(head, "summary") || strings.HasPrefix(head, "quick summary") {
				inHighlights = true
				continue
			}
			if inHighlights {
				break
			}
			continue
		}
		if strings.HasPrefix(t, "- ") || strings.HasPrefix(t, "* ") {
			cleaned := cleanMarkdownBullet(strings.TrimSpace(t[2:]))
			if cleaned == "" {
				continue
			}
			if inHighlights {
				if len(highlights) < 6 {
					highlights = append(highlights, cleaned)
				}
			} else if len(fallback) < 5 {
				fallback = append(fallback, cleaned)
			}
		}
	}
	if len(highlights) > 0 {
		return highlights
	}
	return fallback
}

func cleanMarkdownBullet(s string) string {
	s = strings.ReplaceAll(s, "**", "")
	s = strings.ReplaceAll(s, "__", "")
	s = strings.ReplaceAll(s, "`", "")
	for {
		openB := strings.Index(s, "[")
		mid := -1
		if openB >= 0 {
			mid = strings.Index(s[openB:], "](")
		}
		if openB < 0 || mid < 0 {
			break
		}
		mid += openB
		closeP := strings.Index(s[mid+2:], ")")
		if closeP < 0 {
			break
		}
		closeP += mid + 2
		s = s[:openB] + s[openB+1:mid] + s[closeP+1:]
	}
	s = strings.Join(strings.Fields(s), " ")
	runes := []rune(s)
	if len(runes) > 120 {
		s = strings.TrimSpace(string(runes[:117])) + "..."
	}
	return s
}
