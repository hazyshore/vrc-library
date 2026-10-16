package main

import (
	"net/http/httptest"
	"os"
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

// 设置里勾选别的顶层分类（如福瑞模型）也不算缺 Booth 号；页面拿得到顶层分类名
func TestNoBoothDirsSetting(t *testing.T) {
	defer setNoBoothDirs(defaultNoBoothDirs)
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
