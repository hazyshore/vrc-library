package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// 穿衣服流程：全身照也当截图发给 AI；add_prefab / setup_outfit 算改动、capture 不算；recent_imports 列最近导入的（最近的在前）
func TestOutfitFlow(t *testing.T) {
	result := `{"status":"success","result":{"success":true,"data":{"image":"` + testShot + `","angle":"back","body":true}}}`
	if r, shot := faceShot("vrc_avatar", map[string]any{"action": "capture"}, result); shot != testShot || strings.Contains(r, "base64") {
		t.Fatalf("全身照要取出来单独发：%s %s", r, shot)
	}
	if _, shot := faceShot("vrc_avatar", map[string]any{"action": "info"}, result); shot != "" {
		t.Fatal("别的动作不算截图")
	}
	for action, ro := range map[string]bool{"capture": true, "menu": true, "add_prefab": false, "setup_outfit": false, "add_toggle": false} {
		if readOnlyCall("vrc_avatar", map[string]any{"action": action}) != ro {
			t.Fatalf("%s 只读应是 %v", action, ro)
		}
	}
	if classifyTool("vrc_avatar", map[string]any{"action": "setup_outfit"}) != "auto" || classifyTool("vrc_avatar", map[string]any{"action": "set_wd"}) != "confirm" {
		t.Fatal("setup_outfit 自动、set_wd 要确认")
	}
	if bodyAngleName("back") != "背面" || bodyAngleName("") != "正面" {
		t.Fatal("角度名")
	}

	a := &desktopApp{dataDir: t.TempDir()}
	project := filepath.Join(t.TempDir(), "White Lily")
	a.addHistory(project, importRecord{Item: "old", Title: "旧裙子", File: "Skirt.unitypackage", Time: time.Now().Add(-time.Hour).Unix(), How: "launch"})
	a.addHistory(project, importRecord{Item: "new", Title: "女仆装", File: "Maid.unitypackage", Time: time.Now().Unix(), How: "dialog"})
	var got struct {
		Imports []struct{ Title, Item, How string }
	}
	if json.Unmarshal([]byte(a.recentImports(project)), &got) != nil || len(got.Imports) != 2 || got.Imports[0].Title != "女仆装" || !strings.Contains(got.Imports[0].How, "导入窗口") {
		t.Fatalf("最近导入：%s", a.recentImports(project))
	}

	// AI 回复里的素材链接：只问素材库地址
	nas := httptest.NewServer(http.NotFoundHandler())
	defer nas.Close()
	base := nas.URL + "/lib/"
	a.cfg = config{Mode: "server", Server: base, MatchTokens: map[string]*matchCred{base: {Token: "vm_x", Expires: time.Now().Add(time.Hour).Unix()}}}
	a.current = base
	w := httptest.NewRecorder()
	a.ServeHTTP(w, httptest.NewRequest("GET", "/api/ai/booth-items?ids=", nil))
	if !strings.Contains(w.Body.String(), `"server":"`+base+`"`) {
		t.Fatalf("要回素材库地址：%s", w.Body.String())
	}
}
