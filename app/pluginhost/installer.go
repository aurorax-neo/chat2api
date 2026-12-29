package pluginhost

import (
	"archive/zip"
	"bytes"
	"chat2api/app/store"
	"chat2api/pkg/pluginsdk"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

const (
	MaxPluginArchiveBytes   = 64 << 20  // 64 MiB .zip limit
	MaxPluginExtractedBytes = 128 << 20 // 128 MiB extracted limit
	MaxPluginZipEntries     = 500
)

type stagedPlugin struct {
	Manifest   pluginsdk.Manifest
	ManifestJS string
	SHA256     string
	StagingDir string
	EntryRel   string
}

func randomHex(bytesLen int) string {
	buf := make([]byte, bytesLen)
	if _, err := rand.Read(buf); err != nil {
		return "fallback0000"
	}
	return hex.EncodeToString(buf)
}

func ValidateManifest(m *pluginsdk.Manifest, hostVersion string) error {
	if m == nil {
		return &ValidationError{Message: "manifest is empty"}
	}
	if m.SchemaVersion <= 0 {
		m.SchemaVersion = 1
	}
	if m.SchemaVersion != 1 {
		return &ValidationError{Message: fmt.Sprintf("unsupported plugin schema_version %d", m.SchemaVersion)}
	}
	m.ID = strings.ToLower(strings.TrimSpace(m.ID))
	m.Kind = strings.ToLower(strings.TrimSpace(m.Kind))
	if m.Kind == "" {
		m.Kind = m.ID
	}
	if !IsValidPluginID(m.ID) {
		return &ValidationError{Message: fmt.Sprintf("invalid plugin id %q", m.ID)}
	}
	if !IsValidPluginID(m.Kind) {
		return &ValidationError{Message: fmt.Sprintf("invalid plugin kind %q", m.Kind)}
	}
	if m.ID == store.PlatformChatGPT || m.Kind == store.PlatformChatGPT {
		return &ConflictError{Message: "chatgpt is reserved by the built-in platform"}
	}
	if strings.TrimSpace(m.DisplayName) == "" {
		m.DisplayName = m.ID
	}
	if strings.TrimSpace(m.Version) == "" {
		m.Version = "0.1.0"
	}
	m.Runtime = strings.ToLower(strings.TrimSpace(m.Runtime))
	if m.Runtime == "" {
		m.Runtime = "process"
	}
	if m.Runtime != "process" && m.Runtime != "remote" {
		return &ValidationError{Message: fmt.Sprintf("unsupported plugin runtime %q", m.Runtime)}
	}
	if err := CheckMinHostVersion(hostVersion, m.MinHostVersion); err != nil {
		return err
	}
	return nil
}

func stageZipArchive(pluginsRoot string, zipBytes []byte, expectedSHA256, hostVersion string) (*stagedPlugin, error) {
	if len(zipBytes) == 0 {
		return nil, &ValidationError{Message: "plugin zip archive is empty"}
	}
	if len(zipBytes) > MaxPluginArchiveBytes {
		return nil, &ValidationError{Message: fmt.Sprintf("plugin zip exceeds %d MB limit", MaxPluginArchiveBytes>>20)}
	}
	sum := sha256.Sum256(zipBytes)
	actualSHA := hex.EncodeToString(sum[:])
	if exp := strings.ToLower(strings.TrimSpace(expectedSHA256)); exp != "" && exp != actualSHA {
		return nil, &ValidationError{Message: fmt.Sprintf("plugin sha256 mismatch: expected %s, got %s", exp, actualSHA)}
	}

	zr, err := zip.NewReader(bytes.NewReader(zipBytes), int64(len(zipBytes)))
	if err != nil {
		return nil, &ValidationError{Message: fmt.Sprintf("invalid zip archive: %v", err)}
	}
	if len(zr.File) > MaxPluginZipEntries {
		return nil, &ValidationError{Message: fmt.Sprintf("zip contains %d entries (max %d)", len(zr.File), MaxPluginZipEntries)}
	}

	if err := os.MkdirAll(pluginsRoot, 0755); err != nil {
		return nil, err
	}
	stagingDir := filepath.Join(pluginsRoot, ".staging-"+randomHex(8))
	if err := os.MkdirAll(stagingDir, 0755); err != nil {
		return nil, err
	}
	ok := false
	defer func() {
		if !ok {
			_ = os.RemoveAll(stagingDir)
		}
	}()

	cleanStageRoot := filepath.Clean(stagingDir) + string(os.PathSeparator)
	var totalExtracted int64

	// 检测是否所有文件都包在同一个顶层目录（兼容 GitHub Releases 顶层文件夹风格）
	commonPrefix := detectSingleRootDir(zr.File)

	for _, f := range zr.File {
		rawName := strings.ReplaceAll(f.Name, "\\", "/")
		if strings.HasPrefix(rawName, "/") || strings.Contains(rawName, "..") {
			return nil, &ValidationError{Message: fmt.Sprintf("unsafe path in plugin archive: %q", f.Name)}
		}
		if f.Mode()&os.ModeSymlink != 0 {
			return nil, &ValidationError{Message: fmt.Sprintf("symlinks are forbidden in plugin archive: %q", f.Name)}
		}
		relName := strings.TrimPrefix(rawName, commonPrefix)
		relName = strings.TrimPrefix(relName, "/")
		if relName == "" {
			continue
		}
		targetPath := filepath.Join(stagingDir, filepath.FromSlash(relName))
		cleanTarget := filepath.Clean(targetPath)
		if !strings.HasPrefix(cleanTarget, cleanStageRoot) {
			return nil, &ValidationError{Message: fmt.Sprintf("path escapes staging root: %q", f.Name)}
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(cleanTarget, 0755); err != nil {
				return nil, err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(cleanTarget), 0755); err != nil {
			return nil, err
		}
		rc, err := f.Open()
		if err != nil {
			return nil, err
		}
		remain := MaxPluginExtractedBytes - totalExtracted + 1
		outFile, err := os.OpenFile(cleanTarget, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0644)
		if err != nil {
			_ = rc.Close()
			return nil, err
		}
		written, copyErr := io.Copy(outFile, io.LimitReader(rc, remain))
		_ = outFile.Close()
		_ = rc.Close()
		if copyErr != nil {
			return nil, copyErr
		}
		totalExtracted += written
		if totalExtracted > MaxPluginExtractedBytes {
			return nil, &ValidationError{Message: fmt.Sprintf("extracted plugin exceeds %d MB limit", MaxPluginExtractedBytes>>20)}
		}
	}

	manifestPath := filepath.Join(stagingDir, "plugin.json")
	manifestBytes, err := os.ReadFile(manifestPath)
	if err != nil {
		return nil, &ValidationError{Message: "plugin.json is missing from archive root"}
	}
	var manifest pluginsdk.Manifest
	if err := json.Unmarshal(manifestBytes, &manifest); err != nil {
		return nil, &ValidationError{Message: fmt.Sprintf("invalid plugin.json: %v", err)}
	}
	if err := ValidateManifest(&manifest, hostVersion); err != nil {
		return nil, err
	}
	if manifest.Runtime != "process" {
		return nil, &ValidationError{Message: "zip package runtime must be \"process\""}
	}
	entry := strings.TrimSpace(manifest.Entrypoint)
	if entry == "" {
		return nil, &ValidationError{Message: "entrypoint is required for process plugin"}
	}
	entry = strings.TrimPrefix(strings.ReplaceAll(entry, "\\", "/"), "./")
	if strings.Contains(entry, "..") || strings.HasPrefix(entry, "/") {
		return nil, &ValidationError{Message: fmt.Sprintf("unsafe entrypoint %q", manifest.Entrypoint)}
	}
	entryPath := filepath.Join(stagingDir, filepath.FromSlash(entry))
	if !strings.HasPrefix(filepath.Clean(entryPath), cleanStageRoot) {
		return nil, &ValidationError{Message: fmt.Sprintf("entrypoint escapes plugin directory: %q", manifest.Entrypoint)}
	}
	if _, err := os.Stat(entryPath); err != nil && runtime.GOOS == "windows" && !strings.HasSuffix(strings.ToLower(entryPath), ".exe") {
		if _, errExe := os.Stat(entryPath + ".exe"); errExe == nil {
			entry += ".exe"
			entryPath += ".exe"
			err = nil
		}
	}
	info, err := os.Stat(entryPath)
	if err != nil || info.IsDir() {
		return nil, &ValidationError{Message: fmt.Sprintf("plugin entrypoint %q not found in archive", entry)}
	}
	if err := os.Chmod(entryPath, 0755); err != nil {
		return nil, err
	}
	normalizedManifest, _ := json.Marshal(manifest)

	ok = true
	return &stagedPlugin{
		Manifest:   manifest,
		ManifestJS: string(normalizedManifest),
		SHA256:     actualSHA,
		StagingDir: stagingDir,
		EntryRel:   entry,
	}, nil
}

func detectSingleRootDir(files []*zip.File) string {
	for _, f := range files {
		clean := strings.TrimPrefix(strings.ReplaceAll(f.Name, "\\", "/"), "./")
		if clean == "plugin.json" {
			return ""
		}
	}
	prefix := ""
	for _, f := range files {
		clean := strings.Trim(strings.ReplaceAll(f.Name, "\\", "/"), "/")
		if clean == "" {
			continue
		}
		parts := strings.SplitN(clean, "/", 2)
		if len(parts) < 2 {
			return ""
		}
		if prefix == "" {
			prefix = parts[0] + "/"
		} else if parts[0]+"/" != prefix {
			return ""
		}
	}
	return prefix
}
