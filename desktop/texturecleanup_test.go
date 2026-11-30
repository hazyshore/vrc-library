package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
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

// 桌面版里的工程瘦身：扫描、回收只写请求给插件（回收要用户在 Unity 里确认），状态从插件写的 cleanup.json 读
func TestCleanupBridge(t *testing.T) {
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
	call := func(method, path, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("X-VRC-Desktop", "1")
		w := httptest.NewRecorder()
		a.ServeHTTP(w, r)
		return w
	}
	pathJSON, _ := json.Marshal(project)
	if w := call("POST", "/api/cleanup/scan", `{"path":`+string(pathJSON)+`}`); w.Code != 409 || !strings.Contains(w.Body.String(), cleanupBridgeMinPlugin) {
		t.Fatalf("没装插件时应提示装 %s：%d %s", cleanupBridgeMinPlugin, w.Code, w.Body.String())
	}
	if err := installPlugin(project); err != nil {
		t.Fatal(err)
	}
	w := call("POST", "/api/cleanup/scan", `{"path":`+string(pathJSON)+`}`)
	var scan struct{ ID string }
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &scan) != nil || len(scan.ID) != 24 {
		t.Fatalf("扫描请求失败：%d %s", w.Code, w.Body.String())
	}
	request := filepath.Join(project, "Library", "VrcLibrary", "request.json")
	if data, _ := os.ReadFile(request); !strings.Contains(string(data), `"cleanupScan"`) || !strings.Contains(string(data), scan.ID) {
		t.Fatalf("应写扫描请求：%s", data)
	}
	guid := strings.Repeat("a", 32)
	if w := call("POST", "/api/cleanup/preview", `{"path":`+string(pathJSON)+`,"guids":[]}`); w.Code != 200 {
		t.Fatalf("关闭预览时应接受空视口：%d %s", w.Code, w.Body.String())
	}
	preview := filepath.Join(filepath.Dir(request), "preview-request.json")
	if data, err := os.ReadFile(preview); err != nil || string(data) != `{"guids":[]}` {
		t.Fatalf("空视口应通知 Unity 停止生成预览：%s %v", data, err)
	}
	for _, bad := range []string{`{"path":` + string(pathJSON) + `,"id":"x","guids":[]}`, `{"path":` + string(pathJSON) + `,"id":"x","guids":["../../x"]}`} {
		if w := call("POST", "/api/cleanup/recycle", bad); w.Code != 400 {
			t.Fatalf("空选择、不认识的编号要拒绝：%d", w.Code)
		}
	}
	if w := call("POST", "/api/cleanup/recycle", `{"path":`+string(pathJSON)+`,"id":"`+scan.ID+`","guids":["`+guid+`"]}`); w.Code != 200 {
		t.Fatalf("回收请求失败：%d %s", w.Code, w.Body.String())
	}
	if data, _ := os.ReadFile(request); !strings.Contains(string(data), `"cleanupRecycle"`) || !strings.Contains(string(data), guid) {
		t.Fatalf("应写回收请求：%s", data)
	}
	// 插件写的状态：rows=0 时不带清单
	_ = os.WriteFile(filepath.Join(project, "Library", "VrcLibrary", "cleanup.json"), []byte(`{"id":"`+scan.ID+`","state":"done","rows":[{"path":"Assets/a.png"}]}`), 0o600)
	w = call("GET", "/api/cleanup/state?rows=0&path="+url.QueryEscape(project), "")
	if w.Code != 200 || strings.Contains(w.Body.String(), "Assets/a.png") || !strings.Contains(w.Body.String(), `"state":"done"`) || !strings.Contains(w.Body.String(), `"unityOpen":true`) {
		t.Fatalf("状态不对：%s", w.Body.String())
	}
	if w = call("GET", "/api/cleanup/state?path="+url.QueryEscape(project), ""); !strings.Contains(w.Body.String(), "Assets/a.png") {
		t.Fatalf("应带清单：%s", w.Body.String())
	}
	// 外站来源不能发起
	r := httptest.NewRequest("POST", "/api/cleanup/scan", strings.NewReader(`{"path":`+string(pathJSON)+`}`))
	r.Header.Set("Origin", "https://evil.example")
	r.Header.Set("X-VRC-Desktop", "1")
	rec := httptest.NewRecorder()
	a.ServeHTTP(rec, r)
	if rec.Code != 403 {
		t.Fatalf("外站不能发起扫描：%d", rec.Code)
	}
}

// 工程瘦身的图：缩略图从插件的缓存读；原图只给扫描清单里的 png / jpg，页面给不了别的路径
func TestCleanupImages(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())
	project := t.TempDir()
	_ = os.MkdirAll(filepath.Join(project, "Packages"), 0o755)
	_ = os.MkdirAll(filepath.Dir(vccSettingsPath()), 0o755)
	settings, _ := json.Marshal(map[string]any{"userProjects": []string{project}})
	_ = os.WriteFile(vccSettingsPath(), settings, 0o600)
	lib := filepath.Join(project, "Library", "VrcLibrary")
	_ = os.MkdirAll(filepath.Join(lib, "previews"), 0o755)
	_ = os.MkdirAll(filepath.Join(project, "Assets", "Tex"), 0o755)
	g := func(c string) string { return strings.Repeat(c, 32) }
	_ = os.WriteFile(filepath.Join(project, "Assets", "Tex", "a.png"), []byte("PNG-A"), 0o644)
	_ = os.WriteFile(filepath.Join(project, "Assets", "Tex", "b.psd"), []byte("PSD"), 0o644)
	_ = os.WriteFile(filepath.Join(project, "secret.png"), []byte("SECRET"), 0o644)
	_ = os.WriteFile(filepath.Join(lib, "previews", g("a")+".png"), []byte("THUMB-A"), 0o644)
	state, _ := json.Marshal(map[string]any{"id": "s", "state": "done", "rows": []map[string]string{
		{"path": "Assets/Tex/a.png", "guid": g("a")}, {"path": "Assets/Tex/b.psd", "guid": g("b")}, {"path": "Assets/../secret.png", "guid": g("c")}}})
	_ = os.WriteFile(filepath.Join(lib, "cleanup.json"), state, 0o600)
	a := &desktopApp{}
	get := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		a.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		return w
	}
	q := "?path=" + url.QueryEscape(project) + "&guid="
	if w := get("/api/cleanup/thumb" + q + g("a")); w.Code != 200 || w.Body.String() != "THUMB-A" {
		t.Fatalf("缩略图：%d %q", w.Code, w.Body.String())
	}
	if w := get("/api/cleanup/thumb" + q + g("b")); w.Code != 404 {
		t.Fatalf("还没生成的缩略图应 404：%d", w.Code)
	}
	if w := get("/api/cleanup/file" + q + g("a")); w.Code != 200 || w.Body.String() != "PNG-A" {
		t.Fatalf("原图：%d %q", w.Code, w.Body.String())
	}
	for _, bad := range []string{g("b"), g("c"), g("d"), "../../secret"} {
		if w := get("/api/cleanup/file" + q + url.QueryEscape(bad)); w.Code != 404 {
			t.Fatalf("不是清单里的 png / jpg 不给：%s %d", bad, w.Code)
		}
	}
	if w := get("/api/cleanup/thumb?path=" + url.QueryEscape(t.TempDir()) + "&guid=" + g("a")); w.Code != 404 {
		t.Fatalf("不在工程清单里的路径不给：%d", w.Code)
	}
}
