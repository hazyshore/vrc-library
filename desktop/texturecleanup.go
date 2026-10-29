package main

// 桌面版只请 Unity 打开清理窗口；扫描、选择和回收都由 Unity 里的用户操作，不能从网页直接删工程资源。
import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
)

var textureCleanupUnityOpen = unityHasProjectOpen

// textureCleanupMinPlugin：「工程瘦身」窗口要求的最低插件版本（插件改了窗口和请求格式时跟着改）。
const textureCleanupMinPlugin = "0.11.0"

func (a *desktopApp) handleTextureCleanupAPI(w http.ResponseWriter, r *http.Request) bool {
	if r.URL.Path != "/api/modinfo/texture-cleanup" {
		return false
	}
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]string{"error": "需要 POST"})
		return true
	}
	var body struct{ Path string }
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&body) != nil {
		writeJSON(w, 400, map[string]string{"error": "请求内容不对"})
		return true
	}
	if !knownProject(body.Path) {
		writeJSON(w, 404, map[string]string{"error": "ALCOM / VCC 的工程清单里没有这个工程"})
		return true
	}
	installed := installedPluginVersion(body.Path)
	if installed == "" || newerVersion(textureCleanupMinPlugin, installed) {
		writeJSON(w, 409, map[string]string{"error": "请先安装或更新 Unity 插件到 " + textureCleanupMinPlugin + " 以上"})
		return true
	}
	if !textureCleanupUnityOpen(body.Path) {
		writeJSON(w, 409, map[string]string{"error": "请先用 Unity 打开这个工程，再打开工程瘦身"})
		return true
	}
	file := filepath.Join(filepath.Dir(modinfoPath(body.Path)), "request.json")
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		writeJSON(w, 500, map[string]string{"error": "无法创建 Unity 请求目录：" + err.Error()})
		return true
	}
	data := []byte(`{"action":"textureCleanup"}`)
	if err := os.WriteFile(file+".tmp", data, 0o600); err != nil {
		writeJSON(w, 500, map[string]string{"error": "无法写入 Unity 请求"})
		return true
	}
	if err := os.Rename(file+".tmp", file); err != nil {
		_ = os.Remove(file + ".tmp")
		writeJSON(w, 500, map[string]string{"error": "无法提交 Unity 请求"})
		return true
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
	return true
}
