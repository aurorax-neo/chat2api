package pluginhost

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"runtime"
	"strings"
	"sync"
	"time"
)

func sanitizeExternalHTTPURL(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	u, err := url.Parse(trimmed)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return ""
	}
	return u.String()
}

const storeCacheTTL = 5 * time.Minute

type StoreAsset struct {
	URL    string `json:"url"`
	SHA256 string `json:"sha256,omitempty"`
}

type StoreRegistryItem struct {
	ID          string                `json:"id"`
	Name        string                `json:"name"`
	Version     string                `json:"version"`
	Description string                `json:"description"`
	Author      string                `json:"author"`
	Repository  string                `json:"repository,omitempty"`
	Homepage    string                `json:"homepage,omitempty"`
	License     string                `json:"license,omitempty"`
	Tags        []string              `json:"tags,omitempty"`
	DownloadURL string                `json:"download_url,omitempty"`
	SHA256      string                `json:"sha256,omitempty"`
	Assets      map[string]StoreAsset `json:"assets,omitempty"`
}

type StoreRegistry struct {
	SchemaVersion int                 `json:"schema_version"`
	Plugins       []StoreRegistryItem `json:"plugins"`
}

type StorePluginView struct {
	ID               string   `json:"id"`
	Name             string   `json:"name"`
	Version          string   `json:"version"`
	Description      string   `json:"description"`
	Author           string   `json:"author"`
	Repository       string   `json:"repository,omitempty"`
	Homepage         string   `json:"homepage,omitempty"`
	License          string   `json:"license,omitempty"`
	Tags             []string `json:"tags"`
	Installed        bool     `json:"installed"`
	InstalledVersion string   `json:"installed_version,omitempty"`
	HasUpdate        bool     `json:"has_update"`
	AssetAvailable   bool     `json:"asset_available"`
}

type storeCache struct {
	mu        sync.Mutex
	sourceURL string
	fetchedAt time.Time
	items     []StoreRegistryItem
}

func (c *storeCache) Fetch(ctx context.Context, client *http.Client, rawURL string, force bool) ([]StoreRegistryItem, error) {
	u := strings.TrimSpace(rawURL)
	if u == "" {
		return []StoreRegistryItem{}, nil
	}
	c.mu.Lock()
	if !force && c.sourceURL == u && time.Since(c.fetchedAt) < storeCacheTTL && c.items != nil {
		cp := make([]StoreRegistryItem, len(c.items))
		copy(cp, c.items)
		c.mu.Unlock()
		return cp, nil
	}
	c.mu.Unlock()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, &ValidationError{Message: fmt.Sprintf("invalid plugin_store_url: %v", err)}
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch plugin store failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("plugin store returned status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	var reg StoreRegistry
	if err := json.Unmarshal(body, &reg); err != nil {
		return nil, fmt.Errorf("invalid store registry.json: %w", err)
	}
	if reg.Plugins == nil {
		reg.Plugins = []StoreRegistryItem{}
	}

	c.mu.Lock()
	c.sourceURL = u
	c.fetchedAt = time.Now()
	c.items = reg.Plugins
	c.mu.Unlock()
	return reg.Plugins, nil
}

func resolveStoreAsset(ctx context.Context, client *http.Client, item StoreRegistryItem) (downloadURL string, sha256Hex string, err error) {
	osArch := runtime.GOOS + "_" + runtime.GOARCH
	if asset, ok := item.Assets[osArch]; ok && strings.TrimSpace(asset.URL) != "" {
		return strings.TrimSpace(asset.URL), strings.ToLower(strings.TrimSpace(asset.SHA256)), nil
	}
	if strings.TrimSpace(item.DownloadURL) != "" {
		return strings.TrimSpace(item.DownloadURL), strings.ToLower(strings.TrimSpace(item.SHA256)), nil
	}
	repo := strings.TrimRight(strings.TrimSpace(item.Repository), "/")
	repo = strings.TrimSuffix(repo, ".git")
	if strings.HasPrefix(repo, "https://github.com/") && strings.TrimSpace(item.Version) != "" {
		ver := strings.TrimPrefix(strings.TrimSpace(item.Version), "v")
		tag := "v" + ver
		zipName := fmt.Sprintf("%s_%s_%s_%s.zip", item.ID, ver, runtime.GOOS, runtime.GOARCH)
		baseReleaseURL := fmt.Sprintf("%s/releases/download/%s", repo, tag)
		checksumURL := baseReleaseURL + "/checksums.txt"
		sha, cerr := fetchChecksumForFile(ctx, client, checksumURL, zipName)
		if cerr != nil {
			return "", "", fmt.Errorf("verify store release checksums.txt failed: %w", cerr)
		}
		return baseReleaseURL + "/" + zipName, sha, nil
	}
	return "", "", &ValidationError{
		Message: fmt.Sprintf("plugin %q has no package asset for %s/%s", item.ID, runtime.GOOS, runtime.GOARCH),
	}
}

func fetchChecksumForFile(ctx context.Context, client *http.Client, checksumURL, fileName string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, checksumURL, nil)
	if err != nil {
		return "", err
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("checksums.txt status %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(string(raw), "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) >= 2 {
			target := strings.TrimPrefix(fields[1], "*")
			if target == fileName && len(fields[0]) == 64 {
				return strings.ToLower(fields[0]), nil
			}
		}
	}
	return "", fmt.Errorf("checksum for %s not found in checksums.txt", fileName)
}
