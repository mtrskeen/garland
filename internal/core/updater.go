package core

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/mtrskeen/garland/internal/model"
	"github.com/mtrskeen/garland/internal/store"
)

const (
	DefaultReleaseRepo   = "mtrskeen/garland"
	updateCheckInterval  = 6 * time.Hour
	maxReleaseJSONBytes  = 512 * 1024
	maxSHA256TextBytes   = 4 * 1024
	maxAPKDownloadBytes  = 50 * 1024 * 1024
	releaseAPKAssetName  = "garland-release.apk"
	releaseSHA256Asset   = "garland-release.apk.sha256"
	ErrInstallPermNeeded = "PENDING_PERMISSION"
)

var repoSlugRe = regexp.MustCompile(`^[A-Za-z0-9._-]+/[A-Za-z0-9._-]+$`)

// AppUpdateInfo describes the latest checked GitHub Release relative to the running APK.
type AppUpdateInfo struct {
	Available      bool   `json:"available"`
	CurrentVersion string `json:"currentVersion"`
	LatestVersion  string `json:"latestVersion"`
	ReleaseName    string `json:"releaseName,omitempty"`
	Notes          string `json:"notes,omitempty"`
	ApkURL         string `json:"apkUrl,omitempty"`
	ApkSize        int64  `json:"apkSize,omitempty"`
	SHA256URL      string `json:"sha256Url,omitempty"`
	HTMLURL        string `json:"htmlUrl,omitempty"`
	PublishedAt    string `json:"publishedAt,omitempty"`
	Repo           string `json:"repo"`
	DefaultRepo    string `json:"defaultRepo"`
	CheckedAtMs    int64  `json:"checkedAtMs,omitempty"`
	SilentError    bool   `json:"silentError,omitempty"`
}

// ParseSemver parses a version string like "v1.2.1" or "1.2.1-beta" into [major, minor, patch].
func ParseSemver(raw string) ([3]int, bool) {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(strings.TrimPrefix(s, "v"), "V")
	if idx := strings.IndexAny(s, "-+"); idx >= 0 {
		s = s[:idx]
	}
	parts := strings.Split(s, ".")
	if len(parts) < 2 || len(parts) > 3 {
		return [3]int{}, false
	}
	var out [3]int
	for i := 0; i < len(parts); i++ {
		n, err := strconv.Atoi(parts[i])
		if err != nil || n < 0 {
			return [3]int{}, false
		}
		out[i] = n
	}
	return out, true
}

// IsNewerVersion reports whether candidate is strictly newer than current by semver.
func IsNewerVersion(candidate, current string) bool {
	c, ok1 := ParseSemver(candidate)
	cur, ok2 := ParseSemver(current)
	if !ok1 || !ok2 {
		return false
	}
	for i := 0; i < 3; i++ {
		if c[i] != cur[i] {
			return c[i] > cur[i]
		}
	}
	return false
}

// ResolveReleaseEndpoint converts a repo slug ("owner/repo") or explicit https:// URL
// into (normalizedSetting, releaseAPIURL).
func ResolveReleaseEndpoint(raw string) (string, string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		s = DefaultReleaseRepo
	}
	if strings.Contains(s, "://") {
		u, err := url.Parse(s)
		if err != nil || !strings.EqualFold(u.Scheme, "https") || u.Host == "" || u.User != nil {
			return "", "", model.NewError(model.ErrInvalidParams, "release URL must use https:// without credentials")
		}
		return s, s, nil
	}
	s = strings.Trim(s, "/")
	if !repoSlugRe.MatchString(s) {
		return "", "", model.NewError(model.ErrInvalidParams, "release repository must be owner/repo or https:// URL")
	}
	return s, "https://api.github.com/repos/" + s + "/releases/latest", nil
}

// ValidateGitHubAssetURL ensures an APK or checksum download URL uses https://
// and points strictly to github.com or *.githubusercontent.com.
func ValidateGitHubAssetURL(raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || !strings.EqualFold(u.Scheme, "https") || u.Host == "" || u.User != nil {
		return nil, model.NewError(model.ErrInvalidParams, "release asset URL must use https://")
	}
	host := strings.ToLower(u.Hostname())
	allowed := host == "github.com" ||
		strings.HasSuffix(host, ".github.com") ||
		host == "githubusercontent.com" ||
		strings.HasSuffix(host, ".githubusercontent.com")
	if !allowed {
		return nil, model.NewError(model.ErrInvalidParams, "release asset host must be github.com or githubusercontent.com")
	}
	return u, nil
}

// ParseSHA256Text extracts a lowercase 64-hex SHA-256 digest from standard checksum text
// (e.g. "<hex>  garland-release.apk" or plain "<hex>").
func ParseSHA256Text(raw string) (string, error) {
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		cand := strings.ToLower(strings.TrimSpace(fields[0]))
		if len(cand) == 64 {
			if _, err := hex.DecodeString(cand); err == nil {
				return cand, nil
			}
		}
	}
	return "", model.NewError(model.ErrInvalidParams, "invalid SHA-256 checksum file")
}

// ParseGitHubRelease parses a GitHub /releases/latest JSON document into AppUpdateInfo.
func ParseGitHubRelease(raw []byte, currentVer, repoSetting string) (*AppUpdateInfo, error) {
	var doc struct {
		TagName     string `json:"tag_name"`
		Name        string `json:"name"`
		Body        string `json:"body"`
		HTMLURL     string `json:"html_url"`
		PublishedAt string `json:"published_at"`
		Draft       bool   `json:"draft"`
		Prerelease  bool   `json:"prerelease"`
		Assets      []struct {
			Name               string `json:"name"`
			BrowserDownloadURL string `json:"browser_download_url"`
			Size               int64  `json:"size"`
		} `json:"assets"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, model.NewError(model.ErrInvalidParams, "invalid release JSON: "+err.Error())
	}
	if strings.TrimSpace(doc.TagName) == "" {
		return nil, model.NewError(model.ErrInvalidParams, "release missing tag_name")
	}

	info := &AppUpdateInfo{
		CurrentVersion: currentVer,
		LatestVersion:  strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(doc.TagName), "v"), "V"),
		ReleaseName:    strings.TrimSpace(doc.Name),
		Notes:          strings.TrimSpace(doc.Body),
		HTMLURL:        strings.TrimSpace(doc.HTMLURL),
		PublishedAt:    strings.TrimSpace(doc.PublishedAt),
		Repo:           repoSetting,
		DefaultRepo:    DefaultReleaseRepo,
		CheckedAtMs:    time.Now().UnixMilli(),
	}
	if len([]rune(info.Notes)) > 1500 {
		info.Notes = string([]rune(info.Notes)[:1500]) + "…"
	}
	for _, a := range doc.Assets {
		lower := strings.ToLower(strings.TrimSpace(a.Name))
		if lower == releaseAPKAssetName || (info.ApkURL == "" && strings.HasSuffix(lower, ".apk")) {
			info.ApkURL = strings.TrimSpace(a.BrowserDownloadURL)
			info.ApkSize = a.Size
		} else if lower == releaseSHA256Asset || strings.HasSuffix(lower, ".apk.sha256") {
			info.SHA256URL = strings.TrimSpace(a.BrowserDownloadURL)
		}
	}
	if !doc.Draft && !doc.Prerelease && info.ApkURL != "" && info.SHA256URL != "" {
		info.Available = IsNewerVersion(doc.TagName, currentVer)
	}
	return info, nil
}

// CheckAppUpdate checks GitHub Releases for a newer Garland APK.
// When force is false, checks are throttled to once per 6 hours and network errors stay silent.
func (e *Engine) CheckAppUpdate(ctx context.Context, force bool, repoOverride string) (*AppUpdateInfo, error) {
	e.mu.RLock()
	repo := e.releaseRepo
	lastCheckMs := e.lastUpdateCheckMs
	cached := e.cachedUpdate
	e.mu.RUnlock()

	if strings.TrimSpace(repoOverride) != "" {
		normRepo, _, err := ResolveReleaseEndpoint(repoOverride)
		if err != nil {
			return nil, err
		}
		repo = normRepo
		if err := e.store.Update(func(s *store.Snapshot) error {
			s.ReleaseRepo = normRepo
			return nil
		}); err != nil {
			return nil, model.NewError(model.ErrGATTWriteFailed, err.Error())
		}
		e.mu.Lock()
		e.releaseRepo = normRepo
		e.mu.Unlock()
	}

	normRepo, endpoint, err := ResolveReleaseEndpoint(repo)
	if err != nil {
		return nil, err
	}

	if !force && lastCheckMs > 0 && time.Since(time.UnixMilli(lastCheckMs)) < updateCheckInterval {
		if cached != nil {
			cp := *cached
			cp.Repo = normRepo
			return &cp, nil
		}
		return &AppUpdateInfo{
			Available:      false,
			CurrentVersion: appVersion,
			LatestVersion:  appVersion,
			Repo:           normRepo,
			DefaultRepo:    DefaultReleaseRepo,
			CheckedAtMs:    lastCheckMs,
		}, nil
	}

	reqCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, model.NewError(model.ErrInvalidParams, err.Error())
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "Garland/"+appVersion)

	baseClient := e.net.PublicHTTPClient()
	_, isGitHubOrigin := ValidateGitHubAssetURL(endpoint)
	checkClient := &http.Client{
		Transport: baseClient.Transport,
		Timeout:   10 * time.Second,
		CheckRedirect: func(r *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("too many redirects")
			}
			if isGitHubOrigin == nil {
				if _, err := ValidateGitHubAssetURL(r.URL.String()); err != nil {
					return err
				}
				return nil
			}
			if !strings.EqualFold(r.URL.Scheme, "https") || r.URL.Host == "" || r.URL.User != nil {
				return model.NewError(model.ErrInvalidParams, "release check redirect must use https:// without credentials")
			}
			return nil
		},
	}
	resp, err := checkClient.Do(req)
	if err != nil {
		if !force {
			return &AppUpdateInfo{
				Available:      false,
				CurrentVersion: appVersion,
				LatestVersion:  appVersion,
				Repo:           normRepo,
				DefaultRepo:    DefaultReleaseRepo,
				SilentError:    true,
			}, nil
		}
		return nil, model.NewError(model.ErrLANUnavailable, "update check failed: "+err.Error())
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if !force {
			return &AppUpdateInfo{
				Available:      false,
				CurrentVersion: appVersion,
				LatestVersion:  appVersion,
				Repo:           normRepo,
				DefaultRepo:    DefaultReleaseRepo,
				SilentError:    true,
			}, nil
		}
		return nil, model.NewError(model.ErrLANUnavailable, fmt.Sprintf("release server returned HTTP %d", resp.StatusCode))
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxReleaseJSONBytes+1))
	if err != nil || len(body) > maxReleaseJSONBytes {
		if !force {
			return &AppUpdateInfo{
				Available:      false,
				CurrentVersion: appVersion,
				LatestVersion:  appVersion,
				Repo:           normRepo,
				DefaultRepo:    DefaultReleaseRepo,
				SilentError:    true,
			}, nil
		}
		return nil, model.NewError(model.ErrInvalidParams, "release metadata too large or unreadable")
	}

	info, err := ParseGitHubRelease(body, appVersion, normRepo)
	if err != nil {
		if !force {
			return &AppUpdateInfo{
				Available:      false,
				CurrentVersion: appVersion,
				LatestVersion:  appVersion,
				Repo:           normRepo,
				DefaultRepo:    DefaultReleaseRepo,
				SilentError:    true,
			}, nil
		}
		return nil, err
	}

	nowMs := info.CheckedAtMs
	_ = e.store.Update(func(s *store.Snapshot) error {
		s.LastUpdateCheckMs = nowMs
		return nil
	})
	e.mu.Lock()
	e.lastUpdateCheckMs = nowMs
	cp := *info
	e.cachedUpdate = &cp
	e.mu.Unlock()

	return info, nil
}

// InstallAppUpdate downloads garland-release.apk over HTTPS (with optional SHA-256 verification)
// using the validated internet route and hands the verified APK path to Android PackageInstaller.
func (e *Engine) InstallAppUpdate(ctx context.Context, apkURL, sha256URL string) (map[string]any, error) {
	if strings.TrimSpace(apkURL) == "" {
		e.mu.RLock()
		if e.cachedUpdate != nil {
			apkURL = e.cachedUpdate.ApkURL
			if sha256URL == "" {
				sha256URL = e.cachedUpdate.SHA256URL
			}
		}
		e.mu.RUnlock()
	}
	if _, err := ValidateGitHubAssetURL(apkURL); err != nil {
		return nil, err
	}
	if strings.TrimSpace(sha256URL) == "" {
		return nil, model.NewError(model.ErrInvalidParams, "release is missing required SHA-256 checksum asset")
	}
	if _, err := ValidateGitHubAssetURL(sha256URL); err != nil {
		return nil, err
	}

	baseClient := e.net.PublicHTTPClient()
	downloadClient := &http.Client{
		Transport: baseClient.Transport,
		Timeout:   90 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("too many redirects")
			}
			if _, err := ValidateGitHubAssetURL(req.URL.String()); err != nil {
				return err
			}
			return nil
		},
	}

	sctx, scancel := context.WithTimeout(ctx, 10*time.Second)
	defer scancel()
	sreq, err := http.NewRequestWithContext(sctx, http.MethodGet, sha256URL, nil)
	if err != nil {
		return nil, model.NewError(model.ErrInvalidParams, err.Error())
	}
	sreq.Header.Set("User-Agent", "Garland/"+appVersion)
	sresp, err := downloadClient.Do(sreq)
	if err != nil {
		return nil, model.NewError(model.ErrLANUnavailable, "failed to download APK checksum: "+err.Error())
	}
	rawSha, rerr := io.ReadAll(io.LimitReader(sresp.Body, maxSHA256TextBytes))
	_ = sresp.Body.Close()
	scancel()
	if rerr != nil || sresp.StatusCode < 200 || sresp.StatusCode >= 300 {
		return nil, model.NewError(model.ErrLANUnavailable, fmt.Sprintf("checksum download failed (HTTP %d)", sresp.StatusCode))
	}
	expectedSHA, perr := ParseSHA256Text(string(rawSha))
	if perr != nil {
		return nil, perr
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apkURL, nil)
	if err != nil {
		return nil, model.NewError(model.ErrInvalidParams, err.Error())
	}
	req.Header.Set("User-Agent", "Garland/"+appVersion)
	resp, err := downloadClient.Do(req)
	if err != nil {
		return nil, model.NewError(model.ErrLANUnavailable, "failed to download APK: "+err.Error())
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, model.NewError(model.ErrLANUnavailable, fmt.Sprintf("APK download returned HTTP %d", resp.StatusCode))
	}

	cacheDir := filepath.Join(e.dataDir, "update-cache")
	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		return nil, model.NewError(model.ErrGATTWriteFailed, err.Error())
	}
	tmp, err := os.CreateTemp(cacheDir, "garland-update-*.apk.tmp")
	if err != nil {
		return nil, model.NewError(model.ErrGATTWriteFailed, err.Error())
	}
	tmpPath := tmp.Name()
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = os.Remove(tmpPath)
		}
	}()

	hasher := sha256.New()
	written, err := io.Copy(io.MultiWriter(tmp, hasher), io.LimitReader(resp.Body, maxAPKDownloadBytes+1))
	_ = tmp.Close()
	if err != nil {
		return nil, model.NewError(model.ErrLANUnavailable, "APK download interrupted: "+err.Error())
	}
	if written == 0 || written > maxAPKDownloadBytes {
		return nil, model.NewError(model.ErrInvalidParams, "downloaded APK size is invalid")
	}

	actualSHA := hex.EncodeToString(hasher.Sum(nil))
	if expectedSHA == "" || !strings.EqualFold(actualSHA, expectedSHA) {
		return nil, model.NewError(model.ErrInvalidParams, "APK SHA-256 checksum mismatch")
	}

	finalPath := filepath.Join(cacheDir, "garland-update.apk")
	if err := os.Rename(tmpPath, finalPath); err != nil {
		return nil, model.NewError(model.ErrGATTWriteFailed, err.Error())
	}
	cleanupTmp = false

	if err := e.net.InstallAPK(finalPath); err != nil {
		if strings.Contains(err.Error(), ErrInstallPermNeeded) {
			return map[string]any{
				"status":   "permission_required",
				"sha256":   actualSHA,
				"verified": expectedSHA != "",
				"size":     written,
			}, nil
		}
		_ = os.Remove(finalPath)
		return nil, err
	}

	return map[string]any{
		"status":   "installing",
		"sha256":   actualSHA,
		"verified": expectedSHA != "",
		"size":     written,
	}, nil
}
