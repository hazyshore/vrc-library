package main

import (
	"os"
	"path/filepath"
	"testing"
)

// 插件：装进 Packages/com.hazyshore.vrclib，再装一次整个换掉（旧文件不留）；
// 同名但不是我们的文件夹不覆盖；卸载只删我们的
func TestPluginInstall(t *testing.T) {
	project := t.TempDir()
	if err := installPlugin(project); err == nil {
		t.Fatal("没有 Packages 文件夹时不该装")
	}
	pkgs := filepath.Join(project, "Packages")
	_ = os.MkdirAll(pkgs, 0o755)
	if err := installPlugin(project); err != nil {
		t.Fatal(err)
	}
	if v := installedPluginVersion(project); v == "" || v != pluginVersion() {
		t.Fatalf("装上的版本应该是桌面版带的：%q %q", v, pluginVersion())
	}
	for _, f := range []string{"package.json", "package.json.meta", "Editor.meta", "Editor/PerformanceWindow.cs", "Editor/PerformanceWindow.cs.meta", "Editor/AvatarTextureUsage.cs", "Editor/AvatarTextureUsage.cs.meta", "Editor/CleanupDependencyGraph.cs", "Editor/CleanupDependencyGraph.cs.meta", "Editor/CleanupGroupRecycle.cs", "Editor/CleanupGroupRecycle.cs.meta", "Editor/TextureCleanup.cs", "Editor/TextureCleanup.cs.meta", "Editor/TextureCleanupWindow.cs", "Editor/TextureCleanupWindow.cs.meta", "Editor/Hazyshore.VrcLibrary.Editor.asmdef"} {
		if _, err := os.Stat(filepath.Join(pkgs, pluginName, filepath.FromSlash(f))); err != nil {
			t.Fatalf("缺文件 %s", f)
		}
	}
	stale := filepath.Join(pkgs, pluginName, "Editor", "Old.cs")
	_ = os.WriteFile(stale, []byte("//"), 0o644)
	if err := installPlugin(project); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(stale); err == nil {
		t.Fatal("再装一次应整个换掉，旧版本的文件不留")
	}
	entries, _ := os.ReadDir(pkgs)
	if len(entries) != 1 {
		t.Fatalf("临时文件夹应该清掉：%v", entries)
	}
	if err := removePlugin(project); err != nil || installedPluginVersion(project) != "" {
		t.Fatalf("卸载失败：%v", err)
	}

	// 同名但不是我们的包：不覆盖、不删
	other := filepath.Join(pkgs, pluginName)
	_ = os.MkdirAll(other, 0o755)
	_ = os.WriteFile(filepath.Join(other, "package.json"), []byte(`{"name":"someone.else","version":"9"}`), 0o644)
	if err := installPlugin(project); err == nil {
		t.Fatal("别人的同名文件夹不该覆盖")
	}
	if err := removePlugin(project); err == nil {
		t.Fatal("别人的同名文件夹不该删")
	}
	if _, err := os.Stat(filepath.Join(other, "package.json")); err != nil {
		t.Fatal("别人的文件被动了")
	}
}
