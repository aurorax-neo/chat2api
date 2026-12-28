package conf

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"gopkg.in/yaml.v3"
)

var persistTokenMu sync.Mutex

// ParseJWTExpiry 从 JWT access_token 解析 exp（秒级时间戳）。
// 解析失败返回 0，由调用方决定回退有效期。
func ParseJWTExpiry(token string) int64 {
	token = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(token), "Bearer "))
	parts := strings.Split(token, ".")
	if len(parts) < 2 || parts[1] == "" {
		return 0
	}
	payload, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "="))
	if err != nil {
		return 0
	}
	var claims struct {
		Exp int64 `json:"exp"`
	}
	if err := json.Unmarshal(payload, &claims); err != nil {
		return 0
	}
	return claims.Exp
}

// UpdateAccountTokens 将刷新后的 token 写回当前配置文件（原子写入，不覆盖 .bak）。
// serverless 环境下 activeConfigPath 为空，返回 ErrAdminConfigUnavailable。
func UpdateAccountTokens(index int, accessToken string, refreshToken string, idToken string, lastRefresh time.Time, expired time.Time) error {
	persistTokenMu.Lock()
	defer persistTokenMu.Unlock()

	path := getActiveConfigPath()
	if strings.TrimSpace(path) == "" {
		return ErrAdminConfigUnavailable
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return err
	}
	root := mappingRoot(&doc)
	accounts := mappingChild(root, "chatgpts")
	if accounts == nil || accounts.Kind != yaml.SequenceNode {
		return fmt.Errorf("chatgpts config section is missing")
	}
	if index < 0 || index >= len(accounts.Content) {
		return fmt.Errorf("chatgpts index %d out of range", index)
	}
	item := accounts.Content[index]
	if item.Kind != yaml.MappingNode {
		return fmt.Errorf("chatgpts[%d] is not a mapping", index)
	}
	setStringChild(item, "access_token", strings.TrimPrefix(strings.TrimSpace(accessToken), "Bearer "))
	if refreshToken = strings.TrimSpace(refreshToken); refreshToken != "" {
		setStringChild(item, "refresh_token", refreshToken)
	}
	if idToken = strings.TrimSpace(idToken); idToken != "" {
		setStringChild(item, "id_token", idToken)
	}
	if !lastRefresh.IsZero() {
		setStringChild(item, "last_refresh", lastRefresh.Format("2006-01-02 15:04:05"))
	}
	if !expired.IsZero() {
		setStringChild(item, "expired", expired.Format("2006-01-02 15:04:05"))
	}
	out, err := yaml.Marshal(&doc)
	if err != nil {
		return err
	}
	return writeFileAtomic(path, out)
}

func writeFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer func() {
		_ = os.Remove(tmpPath)
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(0600); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err == nil {
		return nil
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return os.Rename(tmpPath, path)
}
