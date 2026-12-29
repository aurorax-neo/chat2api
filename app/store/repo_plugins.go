package store

import (
	"fmt"
	"strings"
	"time"
)

const pluginSelectCols = `id, kind, display_name, version, runtime, source, endpoint_url, auth_token, binary_path, install_dir, sha256, manifest_json, config_json, enabled, status, last_error, installed_at, updated_at`

func scanPluginRecord(scanner interface{ Scan(...any) error }) (*PluginRecord, error) {
	var r PluginRecord
	var enabledInt int
	var installedUnix, updatedUnix int64
	if err := scanner.Scan(
		&r.ID, &r.Kind, &r.DisplayName, &r.Version, &r.Runtime, &r.Source,
		&r.EndpointURL, &r.AuthToken, &r.BinaryPath, &r.InstallDir, &r.SHA256,
		&r.ManifestJSON, &r.ConfigJSON, &enabledInt, &r.Status, &r.LastError,
		&installedUnix, &updatedUnix,
	); err != nil {
		return nil, err
	}
	r.Enabled = enabledInt != 0
	r.HasAuthToken = strings.TrimSpace(r.AuthToken) != ""
	r.InstalledAt = fromUnix(installedUnix)
	r.UpdatedAt = fromUnix(updatedUnix)
	return &r, nil
}

func (s *Store) GetPlugin(id string) *PluginRecord {
	id = strings.ToLower(strings.TrimSpace(id))
	if id == "" {
		return nil
	}
	row := s.db.QueryRow(`SELECT `+pluginSelectCols+` FROM plugins WHERE id = ?`, id)
	rec, err := scanPluginRecord(row)
	if err != nil {
		return nil
	}
	return rec
}

func (s *Store) GetPluginByKind(kind string) *PluginRecord {
	kind = strings.ToLower(strings.TrimSpace(kind))
	if kind == "" {
		return nil
	}
	row := s.db.QueryRow(`SELECT `+pluginSelectCols+` FROM plugins WHERE kind = ?`, kind)
	rec, err := scanPluginRecord(row)
	if err != nil {
		return nil
	}
	return rec
}

func (s *Store) ListPlugins() []*PluginRecord {
	rows, err := s.db.Query(`SELECT ` + pluginSelectCols + ` FROM plugins ORDER BY id ASC`)
	if err != nil {
		return []*PluginRecord{}
	}
	defer rows.Close()
	out := make([]*PluginRecord, 0)
	for rows.Next() {
		if rec, err := scanPluginRecord(rows); err == nil {
			out = append(out, rec)
		}
	}
	return out
}

func (s *Store) UpsertPlugin(in PluginUpsertInput) (*PluginRecord, error) {
	id := strings.ToLower(strings.TrimSpace(in.ID))
	kind := strings.ToLower(strings.TrimSpace(in.Kind))
	if id == "" || kind == "" {
		return nil, fmt.Errorf("%w: plugin id and kind are required", ErrInvalidInput)
	}
	if id == PlatformChatGPT || kind == PlatformChatGPT {
		return nil, fmt.Errorf("%w: %s is reserved by built-in platform", ErrConflict, PlatformChatGPT)
	}
	if existingByKind := s.GetPluginByKind(kind); existingByKind != nil && existingByKind.ID != id {
		return nil, fmt.Errorf("%w: platform kind %q is already registered by plugin %q", ErrConflict, kind, existingByKind.ID)
	}

	existing := s.GetPlugin(id)
	now := time.Now().Unix()
	installedAt := now
	configJSON := strings.TrimSpace(in.ConfigJSON)
	authTok := ""
	if existing != nil {
		installedAt = existing.InstalledAt.Unix()
		if configJSON == "" {
			configJSON = existing.ConfigJSON
		}
		authTok = existing.AuthToken
	}
	if configJSON == "" {
		configJSON = "{}"
	}
	if in.AuthToken != nil {
		authTok = strings.TrimSpace(*in.AuthToken)
	}
	manifestJSON := strings.TrimSpace(in.ManifestJSON)
	if manifestJSON == "" {
		manifestJSON = "{}"
	}
	runtimeType := strings.ToLower(strings.TrimSpace(in.Runtime))
	if runtimeType == "" {
		runtimeType = "process"
	}
	source := strings.ToLower(strings.TrimSpace(in.Source))
	if source == "" {
		source = "upload"
	}
	status := strings.ToLower(strings.TrimSpace(in.Status))
	if status == "" {
		if in.Enabled {
			status = "active"
		} else {
			status = "disabled"
		}
	}
	enabledInt := 0
	if in.Enabled {
		enabledInt = 1
	}

	if _, err := s.db.Exec(
		`INSERT INTO plugins(id, kind, display_name, version, runtime, source, endpoint_url, auth_token, binary_path, install_dir, sha256, manifest_json, config_json, enabled, status, last_error, installed_at, updated_at)
		 VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(id) DO UPDATE SET
		   kind=excluded.kind,
		   display_name=excluded.display_name,
		   version=excluded.version,
		   runtime=excluded.runtime,
		   source=excluded.source,
		   endpoint_url=excluded.endpoint_url,
		   auth_token=excluded.auth_token,
		   binary_path=excluded.binary_path,
		   install_dir=excluded.install_dir,
		   sha256=excluded.sha256,
		   manifest_json=excluded.manifest_json,
		   config_json=excluded.config_json,
		   enabled=excluded.enabled,
		   status=excluded.status,
		   last_error=excluded.last_error,
		   updated_at=excluded.updated_at`,
		id, kind, strings.TrimSpace(in.DisplayName), strings.TrimSpace(in.Version),
		runtimeType, source, strings.TrimSpace(in.EndpointURL), authTok,
		strings.TrimSpace(in.BinaryPath), strings.TrimSpace(in.InstallDir), strings.TrimSpace(in.SHA256),
		manifestJSON, configJSON, enabledInt, status, strings.TrimSpace(in.LastError),
		installedAt, now,
	); err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return nil, fmt.Errorf("%w: plugin kind %q already exists", ErrConflict, kind)
		}
		return nil, err
	}
	return s.GetPlugin(id), nil
}

func (s *Store) SetPluginEnabled(id string, enabled bool, status, lastErr string) (*PluginRecord, error) {
	id = strings.ToLower(strings.TrimSpace(id))
	if s.GetPlugin(id) == nil {
		return nil, fmt.Errorf("%w: plugin %s", ErrNotFound, id)
	}
	en := 0
	if enabled {
		en = 1
	}
	if status == "" {
		if enabled {
			status = "active"
		} else {
			status = "disabled"
		}
	}
	if _, err := s.db.Exec(
		`UPDATE plugins SET enabled = ?, status = ?, last_error = ?, updated_at = ? WHERE id = ?`,
		en, status, strings.TrimSpace(lastErr), time.Now().Unix(), id,
	); err != nil {
		return nil, err
	}
	return s.GetPlugin(id), nil
}

func (s *Store) SetPluginStatus(id, status, lastErr string) error {
	id = strings.ToLower(strings.TrimSpace(id))
	_, err := s.db.Exec(
		`UPDATE plugins SET status = ?, last_error = ?, updated_at = ? WHERE id = ?`,
		strings.TrimSpace(status), strings.TrimSpace(lastErr), time.Now().Unix(), id,
	)
	return err
}

func (s *Store) UpdatePluginConfig(id, configJSON string) (*PluginRecord, error) {
	id = strings.ToLower(strings.TrimSpace(id))
	if s.GetPlugin(id) == nil {
		return nil, fmt.Errorf("%w: plugin %s", ErrNotFound, id)
	}
	if strings.TrimSpace(configJSON) == "" {
		configJSON = "{}"
	}
	if _, err := s.db.Exec(
		`UPDATE plugins SET config_json = ?, updated_at = ? WHERE id = ?`,
		configJSON, time.Now().Unix(), id,
	); err != nil {
		return nil, err
	}
	return s.GetPlugin(id), nil
}

func (s *Store) DeletePlugin(id string) error {
	id = strings.ToLower(strings.TrimSpace(id))
	res, err := s.db.Exec(`DELETE FROM plugins WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("%w: plugin %s", ErrNotFound, id)
	}
	return nil
}

func (s *Store) CountBindingsByPlatform(kind string) (groups int64, accounts int64) {
	plat := strings.ToLower(strings.TrimSpace(kind))
	if plat == "" {
		return 0, 0
	}
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM groups WHERE lower(platform) = ?`, plat).Scan(&groups)
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM accounts WHERE lower(platform) = ?`, plat).Scan(&accounts)
	return groups, accounts
}
