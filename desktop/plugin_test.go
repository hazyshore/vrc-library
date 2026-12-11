package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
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
	for _, f := range []string{"package.json", "package.json.meta", "Editor.meta", "Editor/PerformanceWindow.cs", "Editor/PerformanceWindow.cs.meta", "Editor/AvatarTextureUsage.cs", "Editor/AvatarTextureUsage.cs.meta", "Editor/CleanupDependencyGraph.cs", "Editor/CleanupDependencyGraph.cs.meta", "Editor/CleanupGroupRecycle.cs", "Editor/CleanupGroupRecycle.cs.meta", "Editor/TextureCleanup.cs", "Editor/TextureCleanup.cs.meta", "Editor/TextureCleanupWindow.cs", "Editor/TextureCleanupWindow.cs.meta", "Editor/WorkspaceAppearance.cs", "Editor/WorkspaceAppearance.cs.meta", "Editor/WorkspaceAppearanceData.cs", "Editor/WorkspaceAppearanceData.cs.meta", "Editor/WorkspaceNavigator.cs", "Editor/WorkspaceNavigator.cs.meta", "Editor/WorkspacePalette.cs", "Editor/WorkspacePalette.cs.meta", "Editor/WorkspaceTreeCommands.cs", "Editor/WorkspaceTreeCommands.cs.meta", "Editor/Hazyshore.VrcLibrary.Editor.asmdef"} {
		if _, err := os.Stat(filepath.Join(pkgs, pluginName, filepath.FromSlash(f))); err != nil {
			t.Fatalf("缺文件 %s", f)
		}
	}
	// 工作区增强的全部编辑器脚本和稳定 GUID 一起嵌入；测试探针不能混进发布包。
	entriesEditor, err := pluginFiles.ReadDir(pluginRoot + "/Editor")
	if err != nil {
		t.Fatal(err)
	}
	workspaceScripts := 0
	for _, entry := range entriesEditor {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".cs" {
			continue
		}
		if _, err := pluginFiles.ReadFile(pluginRoot + "/Editor/" + entry.Name() + ".meta"); err != nil {
			t.Fatalf("发布脚本缺少 meta：%s", entry.Name())
		}
		if len(entry.Name()) >= len("Workspace") && entry.Name()[:len("Workspace")] == "Workspace" {
			workspaceScripts++
		}
	}
	if workspaceScripts < 20 {
		t.Fatalf("完整工作区模块缺失：%d", workspaceScripts)
	}
	if _, err := pluginFiles.ReadFile(pluginRoot + "/Editor/WorkspaceParityProbe.cs"); err == nil {
		t.Fatal("测试探针不能发布")
	}
	for _, name := range []string{"WorkspaceAnimatorData.cs", "WorkspaceAnimatorWindow.cs", "WorkspaceAnimatorOverlay.cs", "WorkspaceAnimatorRatsDisplay.cs"} {
		for _, suffix := range []string{"", ".meta"} {
			if _, err := pluginFiles.ReadFile(pluginRoot + "/Editor/" + name + suffix); err != nil {
				t.Fatalf("Animator 模块未完整嵌入：%s%s", name, suffix)
			}
		}
	}
	if _, err := pluginFiles.ReadFile(pluginRoot + "/Editor/AnimatorInfoProbe.cs"); err == nil {
		t.Fatal("Animator 测试探针不能发布")
	}
	if _, err := pluginFiles.ReadFile(pluginRoot + "/ThirdParty-RATS-LICENSE.txt"); err != nil {
		t.Fatal("RATS 原始 MIT 许可必须随插件发布")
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

func TestOneClickAvatarBuilderInstall(t *testing.T) {
	for _, tc := range []struct {
		name, unity, sdk      string
		toolsOnly, wantAvatar bool
	}{
		{name: "compatible avatar", unity: "2022.3.22f1", sdk: "3.10.6", wantAvatar: true},
		{name: "newer SDK patch", unity: "2022.3.22f1", sdk: "3.10.12", wantAvatar: true},
		{name: "no installed SDK", unity: "2022.3.22f1"},
		{name: "older SDK", unity: "2022.3.22f1", sdk: "3.10.5"},
		{name: "next SDK minor", unity: "2022.3.22f1", sdk: "3.11.0"},
		{name: "SDK prerelease", unity: "2022.3.22f1", sdk: "3.10.7-beta.1"},
		{name: "older Unity", unity: "2019.4.31f1", sdk: "3.10.6"},
		{name: "automatic tools only", unity: "2022.3.22f1", sdk: "3.10.6", toolsOnly: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			project := t.TempDir()
			t.Setenv("LOCALAPPDATA", t.TempDir())
			put := func(path, content string) {
				t.Helper()
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			settings, _ := json.Marshal(map[string]any{"userProjects": []string{project}})
			put(vccSettingsPath(), string(settings))
			put(filepath.Join(project, "ProjectSettings", "ProjectVersion.txt"), "m_EditorVersion: "+tc.unity)
			pkgs := filepath.Join(project, "Packages")
			put(filepath.Join(pkgs, "vpm-manifest.json"), `{"locked":{"com.vrchat.avatars":{"version":"3.10.6"}}}`)
			if tc.sdk != "" {
				put(filepath.Join(pkgs, avatarBuilderSDK, "package.json"), `{"name":"com.vrchat.avatars","version":"`+tc.sdk+`"}`)
			}
			request := func(op string, toolsOnly bool) *httptest.ResponseRecorder {
				t.Helper()
				body, _ := json.Marshal(map[string]any{"path": project, "toolsOnly": toolsOnly})
				w := httptest.NewRecorder()
				handlePluginAPI(w, httptest.NewRequest(http.MethodPost, "/api/plugin/"+op, bytes.NewReader(body)))
				return w
			}
			// A project can already have the current base plugin and still need the Avatar add-on.
			if w := request("install", true); w.Code != 200 {
				t.Fatal(w.Body.String())
			}
			w := request("install", tc.toolsOnly)
			var result struct{ AvatarBuilder avatarBuilderStatus }
			if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil {
				t.Fatal(w.Body.String())
			}
			if installedPluginVersion(project) != pluginVersion() || (result.AvatarBuilder.Installed != "") != tc.wantAvatar {
				t.Fatalf("unexpected installed versions: %s", w.Body.String())
			}
			if tc.wantAvatar {
				addon := filepath.Join(pkgs, avatarBuilderName)
				if _, err := os.Stat(filepath.Join(addon, "Editor", "AvatarBuildMenu.cs.meta")); err != nil {
					t.Fatal(err)
				}
				metadata := filepath.Join(addon, "package.json")
				put(metadata, `{"name":"com.hazyshore.avatar-builder","version":"0.1.0"}`)
				if w := request("install", false); w.Code != 200 || pluginVersionAt(addon, avatarBuilderName) != bundledPluginVersion(avatarBuilderName) {
					t.Fatalf("could not update an older addon: %s", w.Body.String())
				}
				put(metadata, `{"name":"com.hazyshore.avatar-builder","version":"99.0.0"}`)
				if w := request("install", false); w.Code != 200 || pluginVersionAt(addon, avatarBuilderName) != "99.0.0" {
					t.Fatalf("newer addon was overwritten: %s", w.Body.String())
				}
				put(metadata, `{"name":"other.package","version":"1.0.0"}`)
				stale := filepath.Join(pkgs, pluginName, "keep-until-update")
				put(stale, "keep")
				if w := request("install", false); w.Code == 200 {
					t.Fatal("a conflicting addon should block the grouped install")
				}
				if _, err := os.Stat(stale); err != nil {
					t.Fatal("existing tools changed before the conflict was checked", err)
				}
				put(metadata, `{"name":"com.hazyshore.avatar-builder","version":"0.1.0"}`)
			}
			if w := request("remove", false); w.Code != 200 {
				t.Fatal(w.Body.String())
			}
			if installedPluginVersion(project) != "" || avatarBuilderProjectStatus(project).Installed != "" {
				t.Fatal("both managed packages should be removed")
			}
			if tc.sdk != "" && pluginVersionAt(filepath.Join(pkgs, avatarBuilderSDK), avatarBuilderSDK) != tc.sdk {
				t.Fatal("SDK installation changed")
			}
		})
	}
}
