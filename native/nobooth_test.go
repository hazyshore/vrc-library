package main

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
)

// VRCA / VRCW 分类里的素材、文件全是 .vrca / .vrcw 的素材不算缺 Booth 号
func TestNoBoothNeededForVRCA(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "VRCA/Moe/Moe.vrca", "VRCA/Moe/Moe.png", "VRCA/Sugar.unitypackage", "VRCA/Sugar.vrca", "vrcw/World.vrcw",
		"衣装/Lost.vrca", "衣装/Dress.zip")
	lib := newTestLibrary(t, root)
	for title, want := range map[string]bool{"Moe": false, "Sugar": false, "World": false, "Lost": false, "Dress": true} {
		if got := needsBooth(findItem(t, lib, title)); got != want {
			t.Errorf("%s：needsBooth=%v，应为 %v", title, got, want)
		}
	}
}

func TestNoBoothFolderSelectionsMigrateAndMatchSubtrees(t *testing.T) {
	defer setNoBoothDirs(defaultNoBoothDirs, nil)
	first, second := t.TempDir(), t.TempDir()
	touch(t, first, "VRCA/插件/Nested.zip", "VRCA/插件备份/Nearby.zip", "VRCW/World.zip")
	touch(t, second, "VRCA/插件/OtherRoot.zip")
	lib := newTestLibrary(t, first)
	lib.roots = []string{first, second}
	lib.install(scanLibrary(lib.roots, nil, nil))
	post := func(body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		lib.handleSettings(w, httptest.NewRequest("POST", "/api/settings", strings.NewReader(body)))
		return w
	}
	choices := func(w *httptest.ResponseRecorder, want []string) {
		t.Helper()
		var out struct{ NoBoothFolderPaths []string }
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil || !slices.Equal(out.NoBoothFolderPaths, want) {
			t.Fatalf("expected %v: %d %s", want, w.Code, w.Body)
		}
	}
	choices(post(`{"noBoothDirs":["vrca","VRCW","尚未挂载"]}`), []string{"0/VRCA", "0/VRCW", "1/VRCA"})
	choices(post(`{"noBoothFolderPaths":["0/VRCA/插件"]}`), []string{"0/VRCA/插件"})
	for title, want := range map[string]bool{"Nested": false, "Nearby": true, "OtherRoot": true, "World": true} {
		if got := needsBooth(findItem(t, lib, title)); got != want {
			t.Errorf("%s: needs BOOTH=%t, want %t", title, got, want)
		}
	}
	reloaded := &library{dataDir: lib.dataDir}
	reloaded.loadAnalysisState()
	if !slices.Equal(reloaded.settings.NoBoothFolderPaths, []string{"0/VRCA/插件"}) ||
		!slices.Equal(reloaded.currentNoBoothDirs(), []string{"尚未挂载"}) {
		t.Fatal("migration should preserve unavailable legacy choices and the selected path")
	}
	// Clearing visible defaults persists an empty legacy list and must not reapply VRCA/VRCW after a restart.
	choices(post(`{"noBoothDirs":["VRCA","VRCW"]}`), []string{"0/VRCA", "0/VRCW", "1/VRCA"})
	choices(post(`{"noBoothFolderPaths":[]}`), nil)
	reloaded.settings = settings{}
	reloaded.loadAnalysisState()
	if reloaded.settings.NoBoothDirs == nil || len(reloaded.currentNoBoothDirs()) != 0 || !needsBooth(findItem(t, lib, "Nested")) {
		t.Fatal("cleared defaults must stay cleared")
	}
}

// 设置里勾选别的顶层分类（如福瑞模型）也不算缺 Booth 号；页面拿得到顶层分类名
func TestNoBoothDirsSetting(t *testing.T) {
	defer setNoBoothDirs(defaultNoBoothDirs, nil)
	root := t.TempDir()
	touch(t, root, "福瑞模型 FurryAvatars/Wolf/Wolf.zip", "欧韩模型 EN、KR Avatars/Kim.zip", "衣装/Dress.zip")
	lib := newTestLibrary(t, root)
	h := lib.routes()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("POST", "/api/settings", strings.NewReader(`{"noBoothDirs":["VRCA","福瑞模型 FurryAvatars","欧韩模型 EN、KR Avatars"]}`)))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"topDirs":[`) || !strings.Contains(w.Body.String(), "衣装") {
		t.Fatalf("保存设置并返回顶层分类：%d %s", w.Code, w.Body.String())
	}
	for title, want := range map[string]bool{"Wolf": false, "Kim": false, "Dress": true} {
		if got := needsBooth(findItem(t, lib, title)); got != want {
			t.Errorf("%s：needsBooth=%v，应为 %v", title, got, want)
		}
	}
	if !strings.Contains(string(mustRead(t, lib.dataPath("settings.json"))), "福瑞模型") {
		t.Fatal("应存进设置")
	}
}

func mustRead(t *testing.T, file string) []byte {
	t.Helper()
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
