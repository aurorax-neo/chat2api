package pluginhost

import (
	"chat2api/app/common"
	"chat2api/app/platform"
	"chat2api/app/store"
	"chat2api/pkg/logx"
	"chat2api/pkg/pluginsdk"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
)

type PluginView struct {
	ID                     string                  `json:"id"`
	Kind                   string                  `json:"kind"`
	DisplayName            string                  `json:"display_name"`
	Version                string                  `json:"version"`
	Description            string                  `json:"description"`
	Author                 string                  `json:"author,omitempty"`
	Homepage               string                  `json:"homepage,omitempty"`
	Repository             string                  `json:"repository,omitempty"`
	License                string                  `json:"license,omitempty"`
	Runtime                string                  `json:"runtime"` // builtin | process | remote
	Source                 string                  `json:"source"`  // builtin | upload | url | store | remote
	EndpointURL            string                  `json:"endpoint_url,omitempty"`
	HasAuthToken           bool                    `json:"has_auth_token,omitempty"`
	BuiltIn                bool                    `json:"built_in"`
	Enabled                bool                    `json:"enabled"`
	Status                 string                  `json:"status"` // active | disabled | error
	LastError              string                  `json:"last_error,omitempty"`
	PID                    int                     `json:"pid,omitempty"`
	UptimeSec              int64                   `json:"uptime_sec,omitempty"`
	BoundGroups            int64                   `json:"bound_groups"`
	BoundAccounts          int64                   `json:"bound_accounts"`
	Capabilities           pluginsdk.Capabilities  `json:"capabilities"`
	ConfigSchema           []pluginsdk.SchemaField `json:"config_schema,omitempty"`
	CredentialSchema       []pluginsdk.SchemaField `json:"credential_schema,omitempty"`
	Config                 map[string]any          `json:"config,omitempty"`
	SecretFieldsConfigured []string                `json:"secret_fields_configured,omitempty"`
	InstalledAt            *time.Time              `json:"installed_at,omitempty"`
	UpdatedAt              *time.Time              `json:"updated_at,omitempty"`
}

type Manager struct {
	st          *store.Store
	pluginsRoot string
	hostVersion string
	httpClient  *http.Client
	storeCache  storeCache

	lifecycleMu  sync.Mutex
	pluginLocks  map[string]*sync.Mutex
	shuttingDown bool

	mu          sync.RWMutex
	supervisors map[string]*processSupervisor
}

func (m *Manager) lockPluginLifecycle(id string) (func(), error) {
	id = strings.ToLower(strings.TrimSpace(id))
	m.lifecycleMu.Lock()
	if m.shuttingDown {
		m.lifecycleMu.Unlock()
		return nil, fmt.Errorf("plugin host manager is shutting down")
	}
	if m.pluginLocks == nil {
		m.pluginLocks = make(map[string]*sync.Mutex)
	}
	lk, ok := m.pluginLocks[id]
	if !ok {
		lk = &sync.Mutex{}
		m.pluginLocks[id] = lk
	}
	m.lifecycleMu.Unlock()

	lk.Lock()
	m.lifecycleMu.Lock()
	closed := m.shuttingDown
	m.lifecycleMu.Unlock()
	if closed {
		lk.Unlock()
		return nil, fmt.Errorf("plugin host manager is shutting down")
	}
	return lk.Unlock, nil
}

var (
	globalMu  sync.RWMutex
	globalMgr *Manager
)

func Get() *Manager {
	globalMu.RLock()
	defer globalMu.RUnlock()
	return globalMgr
}

func Init(ctx context.Context, st *store.Store, hostVersion string) (*Manager, func(context.Context), error) {
	if st == nil {
		return nil, func(context.Context) {}, fmt.Errorf("store is nil")
	}
	confDir := filepath.Dir(st.Path())
	pluginsRoot := filepath.Join(confDir, "plugins")
	if err := os.MkdirAll(pluginsRoot, 0755); err != nil {
		return nil, func(context.Context) {}, err
	}

	safeHTTP, err := common.NewSafeHTTPClient(60*time.Second, "")
	if err != nil {
		return nil, func(context.Context) {}, err
	}

	mgr := &Manager{
		st:          st,
		pluginsRoot: pluginsRoot,
		hostVersion: strings.TrimSpace(hostVersion),
		httpClient:  safeHTTP,
		supervisors: make(map[string]*processSupervisor),
	}

	globalMu.Lock()
	prev := globalMgr
	globalMgr = mgr
	globalMu.Unlock()
	if prev != nil {
		prev.Shutdown()
	}

	// 启动所有已持久化的插件
	for _, rec := range st.ListPlugins() {
		if rec == nil {
			continue
		}
		if err := mgr.bootStoredPlugin(ctx, rec); err != nil {
			logx.WithContext(ctx).Warnf("boot plugin %s failed: %v", rec.ID, err)
			_ = st.SetPluginStatus(rec.ID, "error", err.Error())
			mgr.syncPlatformDescriptor(st.GetPlugin(rec.ID), nil)
		}
	}

	cleanup := func(context.Context) {
		mgr.Shutdown()
		globalMu.Lock()
		if globalMgr == mgr {
			globalMgr = nil
		}
		globalMu.Unlock()
	}
	return mgr, cleanup, nil
}

func (m *Manager) Shutdown() {
	m.lifecycleMu.Lock()
	m.shuttingDown = true
	locks := make([]*sync.Mutex, 0, len(m.pluginLocks))
	for _, lk := range m.pluginLocks {
		locks = append(locks, lk)
	}
	m.lifecycleMu.Unlock()

	for _, lk := range locks {
		lk.Lock()
	}
	defer func() {
		for _, lk := range locks {
			lk.Unlock()
		}
	}()

	m.mu.Lock()
	sups := make([]*processSupervisor, 0, len(m.supervisors))
	for id, sup := range m.supervisors {
		sups = append(sups, sup)
		delete(m.supervisors, id)
	}
	m.mu.Unlock()

	var wg sync.WaitGroup
	for _, sup := range sups {
		wg.Add(1)
		go func(s *processSupervisor) {
			defer wg.Done()
			s.Stop()
		}(sup)
	}
	wg.Wait()
}

func (m *Manager) ListViews() []PluginView {
	out := make([]PluginView, 0)
	// 1. 内置 ChatGPT
	if cgDesc, ok := platform.GetDescriptor(platform.ChatGPT); ok {
		gCount, aCount := m.st.CountBindingsByPlatform(string(platform.ChatGPT))
		out = append(out, PluginView{
			ID:            string(platform.ChatGPT),
			Kind:          string(platform.ChatGPT),
			DisplayName:   cgDesc.DisplayName,
			Version:       "builtin",
			Description:   cgDesc.Description,
			Author:        "chat2api",
			Runtime:       "builtin",
			Source:        "builtin",
			BuiltIn:       true,
			Enabled:       true,
			Status:        "active",
			BoundGroups:   gCount,
			BoundAccounts: aCount,
			Capabilities:  cgDesc.Capabilities,
		})
	}

	// 2. 外部安装插件
	for _, rec := range m.st.ListPlugins() {
		if rec == nil {
			continue
		}
		out = append(out, m.buildView(rec))
	}
	return out
}

func (m *Manager) GetView(id string) (*PluginView, error) {
	id = strings.ToLower(strings.TrimSpace(id))
	if id == store.PlatformChatGPT {
		views := m.ListViews()
		if len(views) > 0 {
			return &views[0], nil
		}
	}
	rec := m.st.GetPlugin(id)
	if rec == nil {
		return nil, &NotFoundError{Message: fmt.Sprintf("plugin %q not found", id)}
	}
	v := m.buildView(rec)
	return &v, nil
}

func (m *Manager) InstallFromZip(ctx context.Context, zipBytes []byte, source, expectedSHA256 string, enable bool) (*PluginView, error) {
	staged, err := stageZipArchive(m.pluginsRoot, zipBytes, expectedSHA256, m.hostVersion)
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(staged.StagingDir) }()

	manifest := staged.Manifest
	unlock, lerr := m.lockPluginLifecycle(manifest.ID)
	if lerr != nil {
		return nil, lerr
	}
	defer unlock()
	if existingByKind := m.st.GetPluginByKind(manifest.Kind); existingByKind != nil && existingByKind.ID != manifest.ID {
		return nil, &ConflictError{
			Message: fmt.Sprintf("platform kind %q is already registered by plugin %q", manifest.Kind, existingByKind.ID),
		}
	}

	// 若同 ID 已运行，先停止旧子进程再原子替换目录
	m.stopSupervisor(manifest.ID)

	finalDir := filepath.Join(m.pluginsRoot, manifest.ID)
	backupDir := filepath.Join(m.pluginsRoot, "."+manifest.ID+".old-"+randomHex(4))
	hadOld := false
	if _, statErr := os.Stat(finalDir); statErr == nil {
		if err := os.Rename(finalDir, backupDir); err != nil {
			return nil, fmt.Errorf("backup existing plugin directory failed: %w", err)
		}
		hadOld = true
	}
	if err := os.Rename(staged.StagingDir, finalDir); err != nil {
		if hadOld {
			_ = os.Rename(backupDir, finalDir)
		}
		return nil, fmt.Errorf("activate plugin directory failed: %w", err)
	}
	if hadOld {
		_ = os.RemoveAll(backupDir)
	}

	binPath := filepath.Join(finalDir, filepath.FromSlash(staged.EntryRel))
	initialCfg := m.mergeDefaultConfig(manifest, m.st.GetPlugin(manifest.ID))
	status := "disabled"
	if enable {
		status = "active"
	}
	rec, err := m.st.UpsertPlugin(store.PluginUpsertInput{
		ID:           manifest.ID,
		Kind:         manifest.Kind,
		DisplayName:  manifest.DisplayName,
		Version:      manifest.Version,
		Runtime:      "process",
		Source:       source,
		BinaryPath:   binPath,
		InstallDir:   finalDir,
		SHA256:       staged.SHA256,
		ManifestJSON: staged.ManifestJS,
		ConfigJSON:   initialCfg,
		Enabled:      enable,
		Status:       status,
	})
	if err != nil {
		return nil, err
	}

	if enable {
		if err := m.bootStoredPlugin(ctx, rec); err != nil {
			_, _ = m.st.SetPluginEnabled(rec.ID, true, "error", err.Error())
			m.syncPlatformDescriptor(m.st.GetPlugin(rec.ID), nil)
			return nil, fmt.Errorf("plugin installed but failed to start: %w", err)
		}
	} else {
		m.syncPlatformDescriptor(rec, nil)
	}
	return m.GetView(rec.ID)
}

func (m *Manager) InstallFromURL(ctx context.Context, rawURL, expectedSHA256 string, enable bool) (*PluginView, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, &ValidationError{Message: "valid http/https download URL is required"}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	resp, err := m.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("download plugin archive failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download plugin archive returned status %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, MaxPluginArchiveBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > MaxPluginArchiveBytes {
		return nil, &ValidationError{Message: fmt.Sprintf("plugin archive exceeds %d MB limit", MaxPluginArchiveBytes>>20)}
	}
	return m.InstallFromZip(ctx, data, "url", expectedSHA256, enable)
}

func (m *Manager) InstallRemote(ctx context.Context, endpointURL, authToken string, enable bool) (*PluginView, error) {
	u, err := url.Parse(strings.TrimSpace(endpointURL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, &ValidationError{Message: "valid http/https endpoint_url is required"}
	}
	cleanURL := strings.TrimRight(u.String(), "/")
	manifest, err := m.fetchRemoteManifest(ctx, cleanURL, strings.TrimSpace(authToken))
	if err != nil {
		return nil, err
	}
	manifest.Runtime = "remote"
	if err := ValidateManifest(&manifest, m.hostVersion); err != nil {
		return nil, err
	}
	unlock, lerr := m.lockPluginLifecycle(manifest.ID)
	if lerr != nil {
		return nil, lerr
	}
	defer unlock()
	if existingByKind := m.st.GetPluginByKind(manifest.Kind); existingByKind != nil && existingByKind.ID != manifest.ID {
		return nil, &ConflictError{
			Message: fmt.Sprintf("platform kind %q is already registered by plugin %q", manifest.Kind, existingByKind.ID),
		}
	}
	m.stopSupervisor(manifest.ID)
	manifestJS, _ := json.Marshal(manifest)
	initialCfg := m.mergeDefaultConfig(manifest, m.st.GetPlugin(manifest.ID))
	tokCopy := strings.TrimSpace(authToken)
	status := "disabled"
	if enable {
		status = "active"
	}
	rec, err := m.st.UpsertPlugin(store.PluginUpsertInput{
		ID:           manifest.ID,
		Kind:         manifest.Kind,
		DisplayName:  manifest.DisplayName,
		Version:      manifest.Version,
		Runtime:      "remote",
		Source:       "remote",
		EndpointURL:  cleanURL,
		AuthToken:    &tokCopy,
		ManifestJSON: string(manifestJS),
		ConfigJSON:   initialCfg,
		Enabled:      enable,
		Status:       status,
	})
	if err != nil {
		return nil, err
	}
	if enable {
		if err := m.bootStoredPlugin(ctx, rec); err != nil {
			_, _ = m.st.SetPluginEnabled(rec.ID, true, "error", err.Error())
			m.syncPlatformDescriptor(m.st.GetPlugin(rec.ID), nil)
			return nil, err
		}
	} else {
		m.syncPlatformDescriptor(rec, nil)
	}
	return m.GetView(rec.ID)
}

func (m *Manager) Enable(ctx context.Context, id string) (*PluginView, error) {
	id = strings.ToLower(strings.TrimSpace(id))
	if id == store.PlatformChatGPT {
		return m.GetView(id)
	}
	unlock, lerr := m.lockPluginLifecycle(id)
	if lerr != nil {
		return nil, lerr
	}
	defer unlock()
	rec := m.st.GetPlugin(id)
	if rec == nil {
		return nil, &NotFoundError{Message: fmt.Sprintf("plugin %q not found", id)}
	}
	rec, err := m.st.SetPluginEnabled(id, true, "active", "")
	if err != nil {
		return nil, err
	}
	if err := m.bootStoredPlugin(ctx, rec); err != nil {
		_, _ = m.st.SetPluginEnabled(id, true, "error", err.Error())
		m.syncPlatformDescriptor(m.st.GetPlugin(id), nil)
		return nil, err
	}
	return m.GetView(id)
}

func (m *Manager) Disable(_ context.Context, id string) (*PluginView, error) {
	id = strings.ToLower(strings.TrimSpace(id))
	if id == store.PlatformChatGPT {
		return nil, &ValidationError{Message: "built-in chatgpt platform cannot be disabled"}
	}
	unlock, lerr := m.lockPluginLifecycle(id)
	if lerr != nil {
		return nil, lerr
	}
	defer unlock()
	rec := m.st.GetPlugin(id)
	if rec == nil {
		return nil, &NotFoundError{Message: fmt.Sprintf("plugin %q not found", id)}
	}
	m.stopSupervisor(id)
	updated, err := m.st.SetPluginEnabled(id, false, "disabled", "")
	if err != nil {
		return nil, err
	}
	m.syncPlatformDescriptor(updated, nil)
	return m.GetView(id)
}

func (m *Manager) Reload(ctx context.Context, id string) (*PluginView, error) {
	id = strings.ToLower(strings.TrimSpace(id))
	if id == store.PlatformChatGPT {
		return m.GetView(id)
	}
	unlock, lerr := m.lockPluginLifecycle(id)
	if lerr != nil {
		return nil, lerr
	}
	defer unlock()
	return m.reloadLocked(ctx, id)
}

func (m *Manager) reloadLocked(ctx context.Context, id string) (*PluginView, error) {
	rec := m.st.GetPlugin(id)
	if rec == nil {
		return nil, &NotFoundError{Message: fmt.Sprintf("plugin %q not found", id)}
	}
	m.stopSupervisor(id)
	if rec.Runtime == "remote" {
		if manifest, err := m.fetchRemoteManifest(ctx, rec.EndpointURL, rec.AuthToken); err == nil {
			manifest.Runtime = "remote"
			if ValidateManifest(&manifest, m.hostVersion) == nil {
				if js, jerr := json.Marshal(manifest); jerr == nil {
					rec, _ = m.st.UpsertPlugin(store.PluginUpsertInput{
						ID:           rec.ID,
						Kind:         rec.Kind,
						DisplayName:  manifest.DisplayName,
						Version:      manifest.Version,
						Runtime:      "remote",
						Source:       rec.Source,
						EndpointURL:  rec.EndpointURL,
						ManifestJSON: string(js),
						ConfigJSON:   rec.ConfigJSON,
						Enabled:      rec.Enabled,
						Status:       rec.Status,
					})
				}
			}
		}
	}
	if !rec.Enabled {
		m.syncPlatformDescriptor(rec, nil)
		return m.GetView(id)
	}
	if err := m.bootStoredPlugin(ctx, rec); err != nil {
		_, _ = m.st.SetPluginEnabled(id, true, "error", err.Error())
		m.syncPlatformDescriptor(m.st.GetPlugin(id), nil)
		return nil, err
	}
	_, _ = m.st.SetPluginEnabled(id, true, "active", "")
	return m.GetView(id)
}

func (m *Manager) UpdateConfig(ctx context.Context, id string, updates map[string]any) (*PluginView, error) {
	id = strings.ToLower(strings.TrimSpace(id))
	if id == store.PlatformChatGPT {
		return nil, &ValidationError{Message: "built-in chatgpt platform has no external plugin config"}
	}
	unlock, lerr := m.lockPluginLifecycle(id)
	if lerr != nil {
		return nil, lerr
	}
	defer unlock()
	rec := m.st.GetPlugin(id)
	if rec == nil {
		return nil, &NotFoundError{Message: fmt.Sprintf("plugin %q not found", id)}
	}
	manifest := parseStoredManifest(rec)
	current := parseStoredConfig(rec.ConfigJSON)

	secretKeys := map[string]bool{}
	for _, f := range manifest.ConfigSchema {
		if f.Secret || f.Type == "password" {
			secretKeys[f.Key] = true
		}
	}
	for k, v := range updates {
		if secretKeys[k] {
			if s, ok := v.(string); ok && strings.TrimSpace(s) == "" {
				continue // 密文字段留空保留原值
			}
		}
		current[k] = v
	}
	for _, f := range manifest.ConfigSchema {
		if f.Required {
			val, exists := current[f.Key]
			if !exists || val == nil || strings.TrimSpace(fmt.Sprint(val)) == "" {
				return nil, &ValidationError{Message: fmt.Sprintf("config field %q (%s) is required", f.Label, f.Key)}
			}
		}
	}
	cfgBytes, err := json.Marshal(current)
	if err != nil {
		return nil, err
	}
	if _, err := m.st.UpdatePluginConfig(id, string(cfgBytes)); err != nil {
		return nil, err
	}
	if rec.Enabled {
		return m.reloadLocked(ctx, id)
	}
	return m.GetView(id)
}

func (m *Manager) Logs(id string) ([]string, error) {
	id = strings.ToLower(strings.TrimSpace(id))
	if id == store.PlatformChatGPT {
		return []string{"[builtin] ChatGPT (Web) runs in-process inside host binary."}, nil
	}
	rec := m.st.GetPlugin(id)
	if rec == nil {
		return nil, &NotFoundError{Message: fmt.Sprintf("plugin %q not found", id)}
	}
	m.mu.RLock()
	sup := m.supervisors[id]
	m.mu.RUnlock()
	if sup == nil {
		if rec.Runtime == "remote" {
			return []string{fmt.Sprintf("[remote] connected to external plugin service %s", rec.EndpointURL)}, nil
		}
		return []string{}, nil
	}
	return sup.Logs(), nil
}

func (m *Manager) Uninstall(_ context.Context, id string) error {
	id = strings.ToLower(strings.TrimSpace(id))
	if id == store.PlatformChatGPT {
		return &ValidationError{Message: "built-in chatgpt platform cannot be uninstalled"}
	}
	unlock, lerr := m.lockPluginLifecycle(id)
	if lerr != nil {
		return lerr
	}
	defer unlock()
	rec := m.st.GetPlugin(id)
	if rec == nil {
		return &NotFoundError{Message: fmt.Sprintf("plugin %q not found", id)}
	}
	gCount, aCount := m.st.CountBindingsByPlatform(rec.Kind)
	if gCount > 0 || aCount > 0 {
		return &ConflictError{
			Message: fmt.Sprintf("cannot uninstall plugin %q: still referenced by %d group(s) and %d account(s)", rec.DisplayName, gCount, aCount),
		}
	}
	m.stopSupervisor(id)
	platform.UnregisterPlugin(platform.Kind(rec.Kind))
	if rec.InstallDir != "" && strings.HasPrefix(filepath.Clean(rec.InstallDir), filepath.Clean(m.pluginsRoot)+string(os.PathSeparator)) {
		_ = os.RemoveAll(rec.InstallDir)
	}
	_ = os.RemoveAll(filepath.Join(m.pluginsRoot, "."+id+".data"))
	return m.st.DeletePlugin(id)
}

func (m *Manager) ListStore(ctx context.Context, forceRefresh bool) ([]StorePluginView, string, error) {
	storeURL := strings.TrimSpace(m.st.GetSystemSettings().PluginStoreURL)
	if storeURL == "" {
		return []StorePluginView{}, "", nil
	}
	items, err := m.storeCache.Fetch(ctx, m.httpClient, storeURL, forceRefresh)
	if err != nil {
		return nil, storeURL, err
	}
	installedByID := map[string]*store.PluginRecord{}
	for _, rec := range m.st.ListPlugins() {
		if rec != nil {
			installedByID[rec.ID] = rec
		}
	}
	osArch := runtime.GOOS + "_" + runtime.GOARCH
	out := make([]StorePluginView, 0, len(items))
	for _, it := range items {
		id := strings.ToLower(strings.TrimSpace(it.ID))
		rec := installedByID[id]
		installed := rec != nil
		instVer := ""
		hasUpdate := false
		if rec != nil {
			instVer = rec.Version
			if cmp, ok := CompareSemver(rec.Version, it.Version); ok && cmp < 0 {
				hasUpdate = true
			} else if !ok && rec.Version != "" && it.Version != "" && rec.Version != it.Version {
				hasUpdate = true
			}
		}
		_, hasDirectAsset := it.Assets[osArch]
		hasAsset := hasDirectAsset || strings.TrimSpace(it.DownloadURL) != "" || strings.HasPrefix(strings.TrimSpace(it.Repository), "https://github.com/")
		tags := it.Tags
		if tags == nil {
			tags = []string{}
		}
		name := strings.TrimSpace(it.Name)
		if name == "" {
			name = id
		}
		out = append(out, StorePluginView{
			ID:               id,
			Name:             name,
			Version:          it.Version,
			Description:      it.Description,
			Author:           it.Author,
			Repository:       sanitizeExternalHTTPURL(it.Repository),
			Homepage:         sanitizeExternalHTTPURL(it.Homepage),
			License:          it.License,
			Tags:             tags,
			Installed:        installed,
			InstalledVersion: instVer,
			HasUpdate:        hasUpdate,
			AssetAvailable:   hasAsset,
		})
	}
	return out, storeURL, nil
}

func (m *Manager) InstallFromStore(ctx context.Context, pluginID string) (*PluginView, error) {
	pluginID = strings.ToLower(strings.TrimSpace(pluginID))
	storeURL := strings.TrimSpace(m.st.GetSystemSettings().PluginStoreURL)
	if storeURL == "" {
		return nil, &ValidationError{Message: "plugin_store_url is not configured"}
	}
	items, err := m.storeCache.Fetch(ctx, m.httpClient, storeURL, false)
	if err != nil {
		return nil, err
	}
	var target *StoreRegistryItem
	for i := range items {
		if strings.ToLower(strings.TrimSpace(items[i].ID)) == pluginID {
			target = &items[i]
			break
		}
	}
	if target == nil {
		return nil, &NotFoundError{Message: fmt.Sprintf("plugin %q not found in store registry", pluginID)}
	}
	dlURL, shaHex, err := resolveStoreAsset(ctx, m.httpClient, *target)
	if err != nil {
		return nil, err
	}
	wasEnabled := true
	if existing := m.st.GetPlugin(pluginID); existing != nil {
		wasEnabled = existing.Enabled
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, dlURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := m.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("download store package failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download store package status %d", resp.StatusCode)
	}
	zipBytes, err := io.ReadAll(io.LimitReader(resp.Body, MaxPluginArchiveBytes+1))
	if err != nil {
		return nil, err
	}
	if len(zipBytes) > MaxPluginArchiveBytes {
		return nil, &ValidationError{Message: "store plugin archive exceeds 64 MB limit"}
	}
	return m.InstallFromZip(ctx, zipBytes, "store", shaHex, wasEnabled)
}

func (m *Manager) bootStoredPlugin(ctx context.Context, rec *store.PluginRecord) error {
	if rec == nil {
		return nil
	}
	if !rec.Enabled {
		m.syncPlatformDescriptor(rec, nil)
		return nil
	}
	kind := platform.Kind(rec.Kind)

	if rec.Runtime == "remote" {
		if err := checkPluginHealthWithClient(m.httpClient, rec.EndpointURL, rec.AuthToken); err != nil {
			return err
		}
		adapter := newRemoteHTTPAdapter(kind, func() (string, string, map[string]any, error) {
			cur := m.st.GetPlugin(rec.ID)
			if cur == nil || !cur.Enabled {
				return "", "", nil, fmt.Errorf("remote plugin %s is disabled", rec.ID)
			}
			return cur.EndpointURL, cur.AuthToken, parseStoredConfig(cur.ConfigJSON), nil
		})
		m.syncPlatformDescriptor(rec, adapter)
		return nil
	}

	m.stopSupervisor(rec.ID)
	dataDir := filepath.Join(m.pluginsRoot, "."+rec.ID+".data")
	sup := newProcessSupervisor(rec.ID, rec.BinaryPath, rec.InstallDir, dataDir, rec.ConfigJSON, m.hostVersion, func(crashMsg string) {
		_ = m.st.SetPluginStatus(rec.ID, "error", crashMsg)
		platform.UnregisterAdapter(kind)
		if cur := m.st.GetPlugin(rec.ID); cur != nil {
			m.syncPlatformDescriptor(cur, nil)
		}
	})
	startCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if err := sup.Start(startCtx); err != nil {
		return err
	}

	m.mu.Lock()
	m.supervisors[rec.ID] = sup
	m.mu.Unlock()

	adapter := newHTTPAdapter(kind, func() (string, string, map[string]any, error) {
		m.mu.RLock()
		curSup := m.supervisors[rec.ID]
		m.mu.RUnlock()
		if curSup == nil {
			return "", "", nil, fmt.Errorf("plugin %s process is not running", rec.ID)
		}
		baseURL, tok, ok := curSup.Endpoint()
		if !ok {
			return "", "", nil, fmt.Errorf("plugin %s process is starting or unhealthy", rec.ID)
		}
		curRec := m.st.GetPlugin(rec.ID)
		cfg := map[string]any{}
		if curRec != nil {
			cfg = parseStoredConfig(curRec.ConfigJSON)
		}
		return baseURL, tok, cfg, nil
	})
	_, _ = m.st.SetPluginEnabled(rec.ID, true, "active", "")
	m.syncPlatformDescriptor(m.st.GetPlugin(rec.ID), adapter)
	return nil
}

func (m *Manager) stopSupervisor(id string) {
	m.mu.Lock()
	sup := m.supervisors[id]
	delete(m.supervisors, id)
	m.mu.Unlock()
	if sup != nil {
		sup.Stop()
	}
}

func (m *Manager) syncPlatformDescriptor(rec *store.PluginRecord, adapter platform.Adapter) {
	if rec == nil {
		return
	}
	manifest := parseStoredManifest(rec)
	status := rec.Status
	if adapter != nil {
		status = "active"
	} else if status == "" || status == "active" {
		status = "disabled"
	}
	desc := platform.Descriptor{
		ID:               rec.ID,
		Kind:             platform.Kind(rec.Kind),
		DisplayName:      rec.DisplayName,
		Version:          rec.Version,
		Author:           manifest.Author,
		Homepage:         manifest.Homepage,
		Repository:       manifest.Repository,
		Runtime:          rec.Runtime,
		Enabled:          adapter != nil,
		BuiltIn:          false,
		Status:           status,
		Description:      manifest.Description,
		Capabilities:     manifest.Capabilities,
		ConfigSchema:     manifest.ConfigSchema,
		CredentialSchema: manifest.CredentialSchema,
	}
	if adapter != nil {
		platform.RegisterPlugin(desc, adapter)
	} else {
		platform.UpdatePluginDescriptor(desc)
	}
}

func (m *Manager) buildView(rec *store.PluginRecord) PluginView {
	manifest := parseStoredManifest(rec)
	rawCfg := parseStoredConfig(rec.ConfigJSON)
	redactedCfg := make(map[string]any, len(rawCfg))
	secretConfigured := make([]string, 0)
	secretSet := map[string]bool{}
	for _, f := range manifest.ConfigSchema {
		if f.Secret || f.Type == "password" {
			secretSet[f.Key] = true
		}
	}
	for k, v := range rawCfg {
		if secretSet[k] {
			if v != nil && strings.TrimSpace(fmt.Sprint(v)) != "" {
				secretConfigured = append(secretConfigured, k)
			}
			redactedCfg[k] = ""
		} else {
			redactedCfg[k] = v
		}
	}
	sort.Strings(secretConfigured)

	var pid int
	var uptimeSec int64
	status := rec.Status
	lastErr := rec.LastError
	m.mu.RLock()
	sup := m.supervisors[rec.ID]
	m.mu.RUnlock()
	if sup != nil {
		sPid, startedAt, running, sErr := sup.RuntimeStats()
		if running {
			pid = sPid
			uptimeSec = int64(time.Since(startedAt).Seconds())
			if uptimeSec < 0 {
				uptimeSec = 0
			}
			status = "active"
		} else if rec.Enabled {
			status = "error"
			if sErr != "" {
				lastErr = sErr
			}
		}
	}
	if !rec.Enabled {
		status = "disabled"
	}

	gCount, aCount := m.st.CountBindingsByPlatform(rec.Kind)
	instAt := rec.InstalledAt
	updAt := rec.UpdatedAt
	return PluginView{
		ID:                     rec.ID,
		Kind:                   rec.Kind,
		DisplayName:            rec.DisplayName,
		Version:                rec.Version,
		Description:            manifest.Description,
		Author:                 manifest.Author,
		Homepage:               sanitizeExternalHTTPURL(manifest.Homepage),
		Repository:             sanitizeExternalHTTPURL(manifest.Repository),
		License:                manifest.License,
		Runtime:                rec.Runtime,
		Source:                 rec.Source,
		EndpointURL:            rec.EndpointURL,
		HasAuthToken:           rec.HasAuthToken,
		BuiltIn:                false,
		Enabled:                rec.Enabled,
		Status:                 status,
		LastError:              lastErr,
		PID:                    pid,
		UptimeSec:              uptimeSec,
		BoundGroups:            gCount,
		BoundAccounts:          aCount,
		Capabilities:           manifest.Capabilities,
		ConfigSchema:           manifest.ConfigSchema,
		CredentialSchema:       manifest.CredentialSchema,
		Config:                 redactedCfg,
		SecretFieldsConfigured: secretConfigured,
		InstalledAt:            &instAt,
		UpdatedAt:              &updAt,
	}
}

func (m *Manager) mergeDefaultConfig(manifest pluginsdk.Manifest, existing *store.PluginRecord) string {
	cfg := map[string]any{}
	if existing != nil {
		cfg = parseStoredConfig(existing.ConfigJSON)
	}
	for _, f := range manifest.ConfigSchema {
		if _, ok := cfg[f.Key]; !ok && f.Default != nil {
			cfg[f.Key] = f.Default
		}
	}
	b, err := json.Marshal(cfg)
	if err != nil {
		return "{}"
	}
	return string(b)
}

func (m *Manager) fetchRemoteManifest(ctx context.Context, baseURL, token string) (pluginsdk.Manifest, error) {
	var out pluginsdk.Manifest
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(baseURL, "/")+"/v1/plugin/manifest", nil)
	if err != nil {
		return out, err
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := m.httpClient.Do(req)
	if err != nil {
		return out, fmt.Errorf("connect remote plugin failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return out, fmt.Errorf("remote plugin /v1/plugin/manifest returned status %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return out, err
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return out, fmt.Errorf("invalid remote plugin manifest: %w", err)
	}
	return out, nil
}

func parseStoredManifest(rec *store.PluginRecord) pluginsdk.Manifest {
	var m pluginsdk.Manifest
	if rec != nil && rec.ManifestJSON != "" {
		_ = json.Unmarshal([]byte(rec.ManifestJSON), &m)
	}
	if m.ID == "" && rec != nil {
		m.ID = rec.ID
	}
	if m.Kind == "" && rec != nil {
		m.Kind = rec.Kind
	}
	if m.DisplayName == "" && rec != nil {
		m.DisplayName = rec.DisplayName
	}
	return m
}

func parseStoredConfig(raw string) map[string]any {
	out := map[string]any{}
	if strings.TrimSpace(raw) != "" {
		_ = json.Unmarshal([]byte(raw), &out)
	}
	if out == nil {
		out = map[string]any{}
	}
	return out
}
