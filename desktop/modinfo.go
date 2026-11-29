package main

// 改模信息（轮盘「改模信息」→ /modinfo）：读工程里插件写的 Library/VrcLibrary/modinfo.json 和 modinfo-play.json（unity-plugin 的 ModInfo.cs），
// 正在查看的模型信息页面每 2 秒续期并读取最新报告。

import (
	_ "embed"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

//go:embed modinfo.html
var modinfoPage []byte

func modinfoPath(project string) string {
	return filepath.Join(project, "Library", "VrcLibrary", "modinfo.json")
}

var sceneAsset = regexp.MustCompile(`^Assets/[^\x00-\x1f]+\.unity$`) // Assets 里的 .unity，不能有控制字符

// handleModinfoAPI：GET /modinfo（页面）、GET /api/modinfo?path=（不给 path 时用当前改模工程）、
// POST /api/modinfo/open-scene {path, scene}：请开着的 Unity 打开工程里的某个场景（插件每秒看一次 request.json）。
func (a *desktopApp) handleModinfoAPI(w http.ResponseWriter, r *http.Request) bool {
	if r.Method == http.MethodPost && r.URL.Path == "/api/modinfo/open-scene" {
		var body struct{ Path, Scene string }
		_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&body)
		if !knownProject(body.Path) {
			writeJSON(w, 404, map[string]string{"error": "ALCOM / VCC 的工程清单里没有这个工程"})
			return true
		}
		if !sceneAsset.MatchString(body.Scene) || strings.Contains(body.Scene, "..") {
			writeJSON(w, 400, map[string]string{"error": "场景路径不对"})
			return true
		}
		if !unityHasProjectOpen(body.Path) {
			writeJSON(w, 409, map[string]string{"error": "Unity 没开这个工程"})
			return true
		}
		data, _ := json.Marshal(map[string]string{"action": "openScene", "scene": body.Scene})
		file := filepath.Join(filepath.Dir(modinfoPath(body.Path)), "request.json")
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err == nil {
			err = os.WriteFile(file+".tmp", data, 0o644)
			if err == nil {
				err = os.Rename(file+".tmp", file)
			}
			if err != nil {
				writeJSON(w, 500, map[string]string{"error": err.Error()})
				return true
			}
		}
		writeJSON(w, 200, map[string]bool{"ok": true})
		return true
	}
	watch := r.Method == http.MethodPost && r.URL.Path == "/api/modinfo/watch"
	if !watch && (r.Method != http.MethodGet || (r.URL.Path != "/modinfo" && r.URL.Path != "/api/modinfo")) {
		return false
	}
	if r.URL.Path == "/modinfo" {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(modinfoPage)
		return true
	}
	project := r.URL.Query().Get("path")
	if project == "" {
		a.mu.Lock()
		if a.cfg.Current != nil {
			project = a.cfg.Current.Path
		}
		a.mu.Unlock()
	}
	if project == "" {
		writeJSON(w, 200, map[string]any{"project": nil})
		return true
	}
	if !knownProject(project) {
		writeJSON(w, 404, map[string]string{"error": "ALCOM / VCC 的工程清单里没有这个工程"})
		return true
	}
	open := unityHasProjectOpen(project)
	plugin := installedPluginVersion(project)
	if watch && open && plugin != "" {
		if err := renewModinfoWatch(project); err != nil {
			writeJSON(w, 500, map[string]string{"error": "请求 Unity 更新改模信息失败：" + err.Error()})
			return true
		}
	}
	res := map[string]any{
		"project":   map[string]string{"path": project, "name": filepath.Base(project)},
		"unityOpen": open,
		"plugin":    plugin,
		"latest":    pluginVersion(),
	}
	// 两份：场景里的（modinfo.json）和运行后的（modinfo-play.json，NDMF 合并、优化后）。
	// 页面带着上次两份的修改时间来问：都没变就不重发（贴图多时一份有几百 KB）
	scene, play := modinfoPath(project), filepath.Join(filepath.Dir(modinfoPath(project)), "modinfo-play.json")
	var key string
	for _, f := range []string{scene, play} {
		if info, err := os.Stat(f); err == nil {
			key += jsonNumber(info.ModTime().UnixMilli())
		}
		key += "-"
	}
	res["key"] = key
	if since := r.URL.Query().Get("since"); since != "" && since == key {
		res["same"] = true
	} else {
		for name, f := range map[string]string{"report": scene, "play": play} {
			if data, err := os.ReadFile(f); err == nil && json.Valid(data) {
				res[name] = json.RawMessage(data)
			}
		}
	}
	writeJSON(w, 200, res)
	return true
}

func renewModinfoWatch(project string) error {
	dir := filepath.Dir(modinfoPath(project))
	path := filepath.Join(dir, "modinfo-watch")
	now := time.Now()
	if err := os.Chtimes(path, now, now); !os.IsNotExist(err) {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, nil, 0o644)
}

func jsonNumber(n int64) string {
	b, _ := json.Marshal(n)
	return string(b)
}
