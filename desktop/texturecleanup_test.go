package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTextureCleanupRequest(t *testing.T) {
	// 只写临时 VCC 配置，不运行 vrc-get，也不碰用户真实的工程或仓库缓存。
	t.Setenv("LOCALAPPDATA", t.TempDir())
	project := t.TempDir()
	_ = os.MkdirAll(filepath.Join(project, "Packages"), 0o755)
	_ = os.MkdirAll(filepath.Dir(vccSettingsPath()), 0o755)
	settings, _ := json.Marshal(map[string]any{"userProjects": []string{project}})
	_ = os.WriteFile(vccSettingsPath(), settings, 0o600)
	a := &desktopApp{}
	open := textureCleanupUnityOpen
	defer func() { textureCleanupUnityOpen = open }()
	textureCleanupUnityOpen = func(string) bool { return true }
	call := func(method, body, origin, header string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "/api/modinfo/texture-cleanup", strings.NewReader(body))
		r.Header.Set("Origin", origin)
		r.Header.Set("X-VRC-Desktop", header)
		w := httptest.NewRecorder()
		a.ServeHTTP(w, r)
		return w
	}
	body, _ := json.Marshal(map[string]string{"path": project})
	for _, args := range [][3]string{{"https://evil.example", "1", string(body)}, {"", "", string(body)}} {
		if w := call("POST", args[2], args[0], args[1]); w.Code != 403 {
			t.Fatalf("不能从外站或缺少请求头时打开 Unity 窗口：%d", w.Code)
		}
	}
	if w := call("GET", "", "", ""); w.Code != 405 {
		t.Fatal(w.Code)
	}
	if w := call("POST", "invalid", "", "1"); w.Code != 400 {
		t.Fatal(w.Code)
	}
	if w := call("POST", `{"path":"C:/not-a-project"}`, "", "1"); w.Code != 404 {
		t.Fatal(w.Code)
	}
	if w := call("POST", string(body), "", "1"); w.Code != 409 {
		t.Fatalf("未安装插件应提示更新：%d", w.Code)
	}
	if err := installPlugin(project); err != nil {
		t.Fatal(err)
	}
	packageFile := filepath.Join(project, "Packages", pluginName, "package.json")
	installed, _ := os.ReadFile(packageFile)
	_ = os.WriteFile(packageFile, []byte(`{"name":"com.hazyshore.vrclib","version":"0.10.0"}`), 0o600)
	if w := call("POST", string(body), "", "1"); w.Code != 409 {
		t.Fatal("旧插件不能声称支持场景根关联组回收", w.Code)
	}
	_ = os.WriteFile(packageFile, installed, 0o600)
	textureCleanupUnityOpen = func(string) bool { return false }
	if w := call("POST", string(body), "", "1"); w.Code != 409 {
		t.Fatalf("Unity 未打开应拒绝：%d", w.Code)
	}
	request := filepath.Join(project, "Library", "VrcLibrary", "request.json")
	if _, err := os.Stat(request); !os.IsNotExist(err) {
		t.Fatal("拒绝操作时不能写 Unity 请求")
	}
	textureCleanupUnityOpen = func(string) bool { return true }
	if w := call("POST", string(body), "", "1"); w.Code != http.StatusOK {
		t.Fatal(w.Code, w.Body.String())
	}
	data, err := os.ReadFile(request)
	if err != nil || string(data) != `{"action":"textureCleanup"}` {
		t.Fatal(string(data), err)
	}
}
