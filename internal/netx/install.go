package netx

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/twisker/tenrein/internal/paths"
)

// FindEasyTierBin looks for easytier-core or easytier-cli in PATH and in
// ~/.tenrein/tools/.
func FindEasyTierBin(name string) (string, error) {
	if runtime.GOOS == "windows" && !strings.HasSuffix(strings.ToLower(name), ".exe") {
		name += ".exe"
	}
	if p, err := exec.LookPath(name); err == nil {
		return p, nil
	}
	local := filepath.Join(paths.ToolsDir(), name)
	if _, err := os.Stat(local); err == nil {
		return local, nil
	}
	return "", fmt.Errorf("%s not found", name)
}

// InstallEasyTierResult reports installed binaries.
type InstallEasyTierResult struct {
	Version   string   `json:"version"`
	Dir       string   `json:"dir"`
	Binaries  []string `json:"binaries"`
	AlreadyOK bool     `json:"already_installed,omitempty"`
}

// InstallEasyTier downloads the official EasyTier release archive for the
// current OS/arch and extracts easytier-core & easytier-cli into ~/.tenrein/tools/
// (plus symlinks into ~/.local/bin when writable on Unix).
func InstallEasyTier(ctx context.Context, version string) (*InstallEasyTierResult, error) {
	if c, e1 := FindEasyTierBin("easytier-core"); e1 == nil {
		if cli, e2 := FindEasyTierBin("easytier-cli"); e2 == nil {
			return &InstallEasyTierResult{
				Dir:       filepath.Dir(c),
				Binaries:  []string{c, cli},
				AlreadyOK: true,
			}, nil
		}
	}

	assetOS, assetArch, err := easyTierPlatform()
	if err != nil {
		return nil, err
	}

	hc := &http.Client{Timeout: 90 * time.Second}
	if version == "" || version == "latest" {
		v, err := fetchLatestEasyTierVersion(ctx, hc)
		if err != nil {
			return nil, fmt.Errorf("resolve latest EasyTier version: %w", err)
		}
		version = v
	}
	version = strings.TrimPrefix(version, "v")
	zipName := fmt.Sprintf("easytier-%s-%s-v%s.zip", assetOS, assetArch, version)
	dlURL := fmt.Sprintf("https://github.com/EasyTier/EasyTier/releases/download/v%s/%s", version, zipName)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, dlURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "tenrein-installer")
	resp, err := hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("download %s: %w", dlURL, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("download %s: HTTP %d", dlURL, resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 128<<20))
	if err != nil {
		return nil, err
	}

	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("open zip: %w", err)
	}
	dir := paths.ToolsDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}

	want := map[string]bool{
		"easytier-core":     true,
		"easytier-cli":      true,
		"easytier-core.exe": true,
		"easytier-cli.exe":  true,
	}
	var installed []string
	for _, f := range zr.File {
		base := filepath.Base(f.Name)
		if !want[strings.ToLower(base)] {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return nil, err
		}
		dst := filepath.Join(dir, base)
		out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
		if err != nil {
			rc.Close()
			return nil, err
		}
		_, cerr := io.Copy(out, rc)
		rc.Close()
		out.Close()
		if cerr != nil {
			return nil, cerr
		}
		installed = append(installed, dst)
	}
	if len(installed) == 0 {
		return nil, fmt.Errorf("no easytier binaries found inside %s", zipName)
	}
	return &InstallEasyTierResult{Version: "v" + version, Dir: dir, Binaries: installed}, nil
}

func easyTierPlatform() (osName, archName string, err error) {
	switch runtime.GOOS {
	case "darwin":
		osName = "macos"
	case "linux":
		osName = "linux"
	case "windows":
		osName = "windows"
	default:
		return "", "", fmt.Errorf("unsupported OS %s", runtime.GOOS)
	}
	switch runtime.GOARCH {
	case "amd64":
		archName = "x86_64"
	case "arm64":
		if runtime.GOOS == "darwin" {
			archName = "aarch64"
		} else {
			archName = "aarch64"
		}
	default:
		return "", "", fmt.Errorf("unsupported arch %s", runtime.GOARCH)
	}
	return osName, archName, nil
}

func fetchLatestEasyTierVersion(ctx context.Context, hc *http.Client) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.github.com/repos/EasyTier/EasyTier/releases/latest", nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "tenrein-installer")
	resp, err := hc.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return "", fmt.Errorf("GitHub API HTTP %d", resp.StatusCode)
	}
	var rel struct {
		TagName string `json:"tag_name"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&rel); err != nil {
		return "", err
	}
	if rel.TagName == "" {
		return "", fmt.Errorf("empty tag_name")
	}
	return rel.TagName, nil
}
