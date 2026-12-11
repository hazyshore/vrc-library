package main

// 随桌面版分发的 Unity 嵌入式包。安装时不修改 VPM 清单，Avatar 构建仅在兼容的工程中安装。

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

//go:embed all:unity-plugin/com.hazyshore.vrclib all:unity-plugin/com.hazyshore.avatar-builder
var pluginFiles embed.FS

const (
	pluginName            = "com.hazyshore.vrclib"
	pluginRoot            = "unity-plugin/" + pluginName
	avatarBuilderName     = "com.hazyshore.avatar-builder"
	avatarBuilderSDK      = "com.vrchat.avatars"
	avatarBuilderMinSDK   = "3.10.6"
	avatarBuilderNextSDK  = "3.11.0"
	avatarBuilderMinUnity = "2022.3"
)

var pluginMu sync.Mutex

func pluginVersion() string {
	return bundledPluginVersion(pluginName)
}

func installedPluginVersion(project string) string {
	return pluginVersionAt(filepath.Join(project, "Packages", pluginName), pluginName)
}

func bundledPluginVersion(name string) string {
	data, _ := pluginFiles.ReadFile("unity-plugin/" + name + "/package.json")
	return packageJSONVersion(data, name)
}

func pluginVersionAt(dir, name string) string {
	data, err := os.ReadFile(filepath.Join(dir, "package.json"))
	if err != nil {
		return ""
	}
	return packageJSONVersion(data, name)
}

func packageJSONVersion(data []byte, name string) string {
	var p struct{ Name, Version string }
	if json.Unmarshal(data, &p) != nil || p.Name != name {
		return ""
	}
	return p.Version
}

type avatarBuilderStatus struct {
	Installed string `json:"installed"`
	Latest    string `json:"latest"`
	Reason    string `json:"reason,omitempty"`
	CanUpdate bool   `json:"canUpdate"`
}

func avatarBuilderProjectStatus(project string) avatarBuilderStatus {
	pkgs := filepath.Join(project, "Packages")
	status := avatarBuilderStatus{
		Installed: pluginVersionAt(filepath.Join(pkgs, avatarBuilderName), avatarBuilderName),
		Latest:    bundledPluginVersion(avatarBuilderName),
	}
	sdk := pluginVersionAt(filepath.Join(pkgs, avatarBuilderSDK), avatarBuilderSDK)
	unity, _ := projectUnityVersion(project)
	switch {
	case sdk == "":
		status.Reason = "需先安装 VRChat Avatars SDK 3.10.6 至 3.10.x 的正式版本"
	case isPrerelease(sdk) || newerVersion(avatarBuilderMinSDK, sdk) || !newerVersion(avatarBuilderNextSDK, sdk):
		status.Reason = "已装 SDK " + sdk + "，需 3.10.6 至 3.10.x 的正式版本"
	case unity == "" || newerVersion(avatarBuilderMinUnity, unity):
		status.Reason = "需 Unity 2022.3 或更新版本"
	default:
		status.CanUpdate = status.Installed == "" || newerVersion(status.Latest, status.Installed)
	}
	return status
}

func installPlugin(project string) error {
	return installProjectPlugins(project, false)
}

func installProjectPlugins(project string, toolsOnly bool) error {
	pluginMu.Lock()
	defer pluginMu.Unlock()
	names := []string{pluginName}
	if !toolsOnly && avatarBuilderProjectStatus(project).CanUpdate {
		names = append(names, avatarBuilderName)
	}
	return replaceProjectPlugins(project, names, true)
}

func removePlugin(project string) error {
	pluginMu.Lock()
	defer pluginMu.Unlock()
	pkgs := filepath.Join(project, "Packages")
	var names []string
	for _, name := range []string{pluginName, avatarBuilderName} {
		if pluginVersionAt(filepath.Join(pkgs, name), name) != "" {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return errors.New("这个工程没装插件")
	}
	return replaceProjectPlugins(project, names, false)
}

// Stage both packages before replacing either one. Existing copies remain
// available for rollback until all of the requested changes succeed.
func replaceProjectPlugins(project string, names []string, install bool) error {
	pkgs := filepath.Join(project, "Packages")
	if info, err := os.Stat(pkgs); err != nil || !info.IsDir() {
		return errors.New("这个工程没有 Packages 文件夹")
	}
	type change struct {
		name, dest               string
		exists, saved, published bool
	}
	changes := make([]change, 0, len(names))
	for _, name := range names {
		dest := filepath.Join(pkgs, name)
		info, err := os.Lstat(dest)
		if err == nil && (!info.IsDir() || info.Mode()&os.ModeSymlink != 0 || pluginVersionAt(dest, name) == "") {
			return fmt.Errorf("Packages 里的 %s 与插件目录冲突", name)
		}
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		changes = append(changes, change{name: name, dest: dest, exists: err == nil})
	}

	tmp, err := os.MkdirTemp(pkgs, ".vrclib-plugins-")
	if err != nil {
		return err
	}
	preserve := false
	defer func() {
		if !preserve {
			_ = os.RemoveAll(tmp)
		}
	}()
	old := func(c change) string { return filepath.Join(tmp, c.name+".old") }
	staged := func(c change) string { return filepath.Join(tmp, c.name) }
	if install {
		for _, c := range changes {
			if err := stageBundledPlugin(c.name, staged(c)); err != nil {
				return err
			}
		}
	}
	for i := range changes {
		c := &changes[i]
		if c.exists {
			err = os.Rename(c.dest, old(*c))
			c.saved = err == nil
		}
		if err == nil && install {
			err = os.Rename(staged(*c), c.dest)
			c.published = err == nil
		}
		if err == nil {
			continue
		}
		var rollback error
		for j := i; j >= 0; j-- {
			prev := changes[j]
			if prev.published {
				rollback = errors.Join(rollback, os.Rename(prev.dest, staged(prev)))
			}
			if prev.saved {
				rollback = errors.Join(rollback, os.Rename(old(prev), prev.dest))
			}
		}
		if rollback != nil {
			preserve = true
			return fmt.Errorf("插件变更失败，原包备份保存在 %s：%w", tmp, errors.Join(err, rollback))
		}
		return fmt.Errorf("插件变更失败：%w", err)
	}
	if !install {
		for _, c := range changes {
			_ = os.Remove(c.dest + ".meta")
		}
	}
	return nil
}

func stageBundledPlugin(name, targetDir string) error {
	root := "unity-plugin/" + name
	return fs.WalkDir(pluginFiles, root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel := strings.TrimPrefix(strings.TrimPrefix(p, root), "/")
		target := filepath.Join(targetDir, filepath.FromSlash(rel))
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := pluginFiles.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
}

// handlePluginAPI：GET /api/plugin?path=，POST /api/plugin/install、/api/plugin/remove {path}。
func handlePluginAPI(w http.ResponseWriter, r *http.Request) bool {
	if !strings.HasPrefix(r.URL.Path, "/api/plugin") {
		return false
	}
	var project string
	var toolsOnly bool
	if r.Method == http.MethodGet {
		project = r.URL.Query().Get("path")
	} else {
		var body struct {
			Path      string
			ToolsOnly bool
		}
		_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&body)
		project = body.Path
		toolsOnly = body.ToolsOnly
	}
	if !knownProject(project) {
		writeJSON(w, 404, map[string]string{"error": "ALCOM / VCC 的工程清单里没有这个工程"})
		return true
	}
	var err error
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/api/plugin":
	case r.Method == http.MethodPost && r.URL.Path == "/api/plugin/install":
		if toolsOnly {
			err = installProjectPlugins(project, true)
		} else {
			err = installPlugin(project)
		}
	case r.Method == http.MethodPost && r.URL.Path == "/api/plugin/remove":
		err = removePlugin(project)
	default:
		http.NotFound(w, r)
		return true
	}
	if err != nil {
		writeJSON(w, 500, map[string]string{"error": err.Error()})
		return true
	}
	writeJSON(w, 200, map[string]any{
		"installed": installedPluginVersion(project), "latest": pluginVersion(), "name": pluginName,
		"unityOpen": unityHasProjectOpen(project), "summary": packageNotes[pluginName].summary,
		"avatarBuilder": avatarBuilderProjectStatus(project),
	})
	return true
}
