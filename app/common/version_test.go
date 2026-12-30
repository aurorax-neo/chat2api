package common

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAppVersionReadsVersionFileAndFallsBackToV2(t *testing.T) {
	// 1. Reads local version.txt from working directory
	tmpDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(tmpDir, "version.txt"), []byte("release-v2.0.0\n"), 0644); err != nil {
		t.Fatalf("write version.txt: %v", err)
	}
	wd, _ := os.Getwd()
	t.Cleanup(func() { _ = os.Chdir(wd) })
	if err := os.Chdir(tmpDir); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	if got := AppVersion(); got != "release-v2.0.0" {
		t.Fatalf("expected AppVersion() == %q, got %q", "release-v2.0.0", got)
	}

	// 2. Falls back to DefaultAppVersion (release-v2.0.0) when version.txt is absent
	emptyDir := t.TempDir()
	if err := os.Chdir(emptyDir); err != nil {
		t.Fatalf("chdir empty: %v", err)
	}
	if DefaultAppVersion != "release-v2.0.0" {
		t.Fatalf("expected DefaultAppVersion == release-v2.0.0, got %q", DefaultAppVersion)
	}
	if got := AppVersion(); got != DefaultAppVersion {
		t.Fatalf("expected fallback AppVersion() == %q, got %q", DefaultAppVersion, got)
	}
}
