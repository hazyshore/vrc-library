package main

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

// 工程顺序：大小写不同也认；没排过的接在后面，保持原来的先后；已经不在清单里的不影响。
func TestOrderProjects(t *testing.T) {
	list := []unityProject{{Path: `E:\p\a`}, {Path: `E:\p\b`}, {Path: `E:\p\c`}, {Path: `E:\p\d`}}
	orderProjects(list, []string{`e:\P\C`, `E:\p\gone`, `E:\p\a`})
	var got []string
	for _, p := range list {
		got = append(got, p.Path[len(p.Path)-1:])
	}
	if strings.Join(got, "") != "cabd" {
		t.Fatalf("顺序不对：%v", got)
	}
}

// 顺序只写进桌面版自己的设置，不碰 ALCOM / VCC 的 settings.json。
func TestProjectOrderSaved(t *testing.T) {
	vcc := t.TempDir()
	t.Setenv("LOCALAPPDATA", vcc)
	a := &desktopApp{dataDir: t.TempDir()}
	post := func(body string) int {
		w := httptest.NewRecorder()
		if !a.handleUnityAPI(w, httptest.NewRequest("POST", "/api/project/order", strings.NewReader(body))) {
			t.Fatal("没有处理这个请求")
		}
		return w.Code
	}
	if post(`{"paths":["E:\\p\\b","E:\\p\\a"]}`) != 200 {
		t.Fatal("保存失败")
	}
	if post(`{"paths":`) != 400 {
		t.Fatal("坏请求要拒绝")
	}
	data, err := os.ReadFile(a.cfgPath())
	if err != nil {
		t.Fatal(err)
	}
	var cfg config
	if err := json.Unmarshal(data, &cfg); err != nil || len(cfg.ProjectOrder) != 2 || cfg.ProjectOrder[0] != `E:\p\b` {
		t.Fatalf("没存进 desktop.json：%v %+v", err, cfg)
	}
	if entries, _ := os.ReadDir(vcc); len(entries) != 0 {
		t.Fatalf("不能动 VCC 的设置：%v", entries)
	}
}

// 最近打开：取 Library、UserSettings 里几个 Unity 打开 / 关掉工程时会写的文件里最新的时间；一个都没有就是 0
func TestProjectLastOpened(t *testing.T) {
	dir := t.TempDir()
	if projectLastOpened(dir) != 0 {
		t.Fatal("没打开过的工程应该是 0")
	}
	os.MkdirAll(dir+`\Library`, 0o755)
	os.MkdirAll(dir+`\UserSettings`, 0o755)
	old, recent := time.Date(2026, 8, 1, 10, 0, 0, 0, time.Local), time.Date(2026, 11, 7, 16, 25, 0, 0, time.Local)
	for f, at := range map[string]time.Time{`Library\ArtifactDB`: old, `UserSettings\EditorUserSettings.asset`: recent} {
		os.WriteFile(dir+`\`+f, nil, 0o644)
		os.Chtimes(dir+`\`+f, at, at)
	}
	if got := projectLastOpened(dir); got != recent.UnixMilli() {
		t.Fatalf("应该取最新的：%v", time.UnixMilli(got))
	}
}
