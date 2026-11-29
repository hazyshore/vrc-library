package main

// 我们自己的 Unity 插件（unity-plugin/com.hazyshore.vrclib：菜单「VRC 素材库 → 性能检查」，以后还有贴图改色）。
// 插件随桌面版一起带着，「管理」面板里点一下就复制到工程的 Packages 文件夹（Unity 的嵌入式包，不进 vpm-manifest，
// 不用加仓库、不用联网）；升级桌面版后再点一次就是新版本。只动 Packages/com.hazyshore.vrclib 这一个文件夹：
// 先写到旁边的临时文件夹，写完再换上去；删除前先确认里面的 package.json 是我们的包。

import (
	"embed"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

//go:embed all:unity-plugin/com.hazyshore.vrclib
var pluginFiles embed.FS

const (
	pluginName = "com.hazyshore.vrclib"
	pluginRoot = "unity-plugin/" + pluginName
)

// pluginVersion：桌面版带着的插件版本。
func pluginVersion() string {
	data, _ := pluginFiles.ReadFile(pluginRoot + "/package.json")
	return packageJSONVersion(data, pluginName)
}

// installedPluginVersion：工程里装的版本（没装为空）。
func installedPluginVersion(project string) string {
	data, err := os.ReadFile(filepath.Join(project, "Packages", pluginName, "package.json"))
	if err != nil {
		return ""
	}
	return packageJSONVersion(data, pluginName)
}

func packageJSONVersion(data []byte, name string) string {
	var p struct{ Name, Version string }
	if json.Unmarshal(data, &p) != nil || p.Name != name {
		return ""
	}
	return p.Version
}

// installPlugin：把插件复制到工程的 Packages/com.hazyshore.vrclib（已有旧版本就整个换掉）。
func installPlugin(project string) error {
	pkgs := filepath.Join(project, "Packages")
	if info, err := os.Stat(pkgs); err != nil || !info.IsDir() {
		return errors.New("这个工程没有 Packages 文件夹")
	}
	dest := filepath.Join(pkgs, pluginName)
	if _, err := os.Stat(dest); err == nil && installedPluginVersion(project) == "" {
		return errors.New("Packages 里已经有一个叫 " + pluginName + " 的文件夹，但不是我们的插件，没有覆盖")
	}
	tmp, err := os.MkdirTemp(pkgs, "."+pluginName+"-")
	if err != nil {
		return err
	}
	err = fs.WalkDir(pluginFiles, pluginRoot, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel := strings.TrimPrefix(strings.TrimPrefix(p, pluginRoot), "/")
		if rel == "" {
			return nil
		}
		target := filepath.Join(tmp, filepath.FromSlash(rel))
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := pluginFiles.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
	if err == nil {
		if _, statErr := os.Stat(dest); statErr == nil {
			err = os.RemoveAll(dest)
		}
	}
	if err == nil {
		err = os.Rename(tmp, dest)
	}
	if err != nil {
		_ = os.RemoveAll(tmp)
		return errors.New("装插件失败：" + err.Error())
	}
	return nil
}

// removePlugin：从工程里删掉插件（只删确认是我们的那个文件夹）。
func removePlugin(project string) error {
	if installedPluginVersion(project) == "" {
		return errors.New("这个工程没装插件")
	}
	dest := filepath.Join(project, "Packages", pluginName)
	if err := os.RemoveAll(dest); err != nil {
		return err
	}
	_ = os.Remove(dest + ".meta") // Unity 有时给嵌入式包文件夹也建了 .meta
	return nil
}

// handlePluginAPI：GET /api/plugin?path=（装了哪个版本、桌面版带的是哪个版本），POST /api/plugin/install、/api/plugin/remove {path}。
func handlePluginAPI(w http.ResponseWriter, r *http.Request) bool {
	if !strings.HasPrefix(r.URL.Path, "/api/plugin") {
		return false
	}
	var project string
	if r.Method == http.MethodGet {
		project = r.URL.Query().Get("path")
	} else {
		var body struct{ Path string }
		_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&body)
		project = body.Path
	}
	if !knownProject(project) {
		writeJSON(w, 404, map[string]string{"error": "ALCOM / VCC 的工程清单里没有这个工程"})
		return true
	}
	var err error
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/api/plugin":
	case r.Method == http.MethodPost && r.URL.Path == "/api/plugin/install":
		err = installPlugin(project)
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
	writeJSON(w, 200, map[string]any{"installed": installedPluginVersion(project), "latest": pluginVersion(), "name": pluginName, "unityOpen": unityHasProjectOpen(project), "summary": packageNotes[pluginName].summary})
	return true
}
