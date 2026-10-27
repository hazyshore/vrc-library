package main

import (
	"os"
	"path/filepath"
	"testing"
)

// 版本比较：先比号码，同号时正式版比预览版新
func TestNewerVersion(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"1.10.0", "1.9.9", true},
		{"1.2.0", "1.2.0-beta.1", true},
		{"1.2.0-beta.1", "1.2.0", false},
		{"2.0.0-beta.1", "1.9.0", true},
		{"1.2.0-beta.2", "1.2.0-beta.1", true},
		{"1.0.0", "1.0.0", false},
	} {
		if got := newerVersion(c.a, c.b); got != c.want {
			t.Errorf("newerVersion(%s, %s) = %v，期望 %v", c.a, c.b, got, c.want)
		}
	}
}

// 能做哪种迁移：旧式（有 Assets/VRCSDK、没有 VPM 清单）→ vpm；VPM 的 2019 工程 → unity2022；其余不用迁移
func TestMigrationNeeds(t *testing.T) {
	legacy := t.TempDir()
	_ = os.MkdirAll(filepath.Join(legacy, "Assets", "VRCSDK"), 0o755)
	if got := migrationNeeds(legacy); got != "vpm" {
		t.Errorf("旧式工程：%q", got)
	}
	old := t.TempDir()
	_ = os.MkdirAll(filepath.Join(old, "Packages"), 0o755)
	_ = os.MkdirAll(filepath.Join(old, "ProjectSettings"), 0o755)
	_ = os.WriteFile(filepath.Join(old, "Packages", "vpm-manifest.json"), []byte("{}"), 0o644)
	_ = os.WriteFile(filepath.Join(old, "ProjectSettings", "ProjectVersion.txt"), []byte("m_EditorVersion: 2019.4.31f1\n"), 0o644)
	if got := migrationNeeds(old); got != "unity2022" {
		t.Errorf("2019 的 VPM 工程：%q", got)
	}
	_ = os.WriteFile(filepath.Join(old, "ProjectSettings", "ProjectVersion.txt"), []byte("m_EditorVersion: 2022.3.22f1\n"), 0o644)
	if got := migrationNeeds(old); got != "" {
		t.Errorf("2022 的 VPM 工程：%q", got)
	}
	if got := migrationNeeds(t.TempDir()); got != "" {
		t.Errorf("空文件夹：%q", got)
	}
}
