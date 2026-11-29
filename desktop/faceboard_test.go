package main

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestFaceGroup(t *testing.T) {
	for name, want := range map[string]string{"目_大きく": "eye", "eye_wide": "eye", "眉_上": "brow", "鼻_小さく": "nose", "口_小": "mouth", "輪郭_細く": "shape", "Chin_Sharp": "shape",
		"耳_エルフ": "ear", "Ear_Long": "ear", "目_笑い": "expression", "まばたき": "expression", "あ": "expression", "Blink": "expression", "胸_大": "other", "Clear": "other"} {
		if got := faceGroup(name); got != want {
			t.Errorf("%s → %s，应是 %s", name, got, want)
		}
	}
}

// 工作台：读滑条带分组和原值；拖滑条、拍一张（记成一轮和当时的数值）、退回某一轮、全部退回
func TestFaceBoard(t *testing.T) {
	project := aiProject(t, map[string]string{"Assets/A.cs": "x"})
	fakeSettings(t, `{"userProjects": [`+jsonQuote(project)+`]}`)
	calls, stop := fakeFaceUnity(t, project)
	defer stop()
	defer func() { faceSessions.Lock(); clear(faceSessions.m); faceSessions.Unlock() }()
	a := &desktopApp{dataDir: t.TempDir()}
	do := func(method, path, body string) map[string]any {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		w := httptest.NewRecorder()
		if !a.handleAIAPI(w, r) {
			t.Fatalf("%s 没有处理", path)
		}
		var out map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		if w.Code != 200 {
			out["code"] = float64(w.Code)
		}
		return out
	}
	q := "?path=" + project
	st := do("GET", "/api/face/state"+q, "")
	shapes, _ := st["shapes"].([]any)
	if st["avatar"] != "Manuka" || len(shapes) != 2 || shapes[0].(map[string]any)["group"] != "eye" || shapes[1].(map[string]any)["before"] != float64(20) {
		t.Fatalf("读滑条：%+v", st)
	}
	path := `"path":` + jsonQuote(project)
	if out := do("POST", "/api/face/set", `{`+path+`,"weights":{"eye_big":60}}`); out["ok"] != true {
		t.Fatal(out)
	}
	last := (*calls)[len(*calls)-1]
	if last["action"] != "set" || last["target"] != "Manuka" {
		t.Fatalf("拖滑条要发给 Unity：%+v", last)
	}
	round := do("POST", "/api/face/capture", `{`+path+`,"angle":"side"}`)
	if round["by"] != "you" || round["image"] != testShot {
		t.Fatalf("拍一张：%+v", round)
	}
	if angle := (*calls)[len(*calls)-2]["angle"]; angle != "side" { // 拍完还会读一次数值
		t.Fatalf("角度要传过去：%v", angle)
	}
	if out := do("POST", "/api/face/round", `{`+path+`,"id":1}`); out["ok"] != true {
		t.Fatal("退回这一轮", out)
	}
	if out := do("POST", "/api/face/round", `{`+path+`,"id":99}`); out["code"] != float64(404) {
		t.Fatal("没有的一轮", out)
	}
	if out := do("POST", "/api/face/reset", `{`+path+`}`); out["ok"] != true {
		t.Fatal("全部退回", out)
	}
	reset := (*calls)[len(*calls)-1]
	if w, _ := reset["weights"].(map[string]any); w["chin"] != float64(20) {
		t.Fatalf("全部退回写回原值：%+v", reset)
	}
	if out := do("POST", "/api/face/reference", `{`+path+`,"image":"http://x/a.png"}`); out["code"] != float64(400) {
		t.Fatal("参考图只收 data URL", out)
	}
	if out := do("POST", "/api/face/ai", `{`+path+`,"provider":"deepseek"}`); out["code"] != float64(400) {
		t.Fatal("没参考图也没说要求时不开始", out)
	}
	if out := do("GET", "/api/face/state?path=D:/nope", ""); out["code"] != float64(404) {
		t.Fatal("不在工程清单里的不处理", out)
	}
	t.Setenv("USERPROFILE", t.TempDir()) // 没有 Unity 连接也能放图，重新打开时仍应能看到。
	if out := do("POST", "/api/face/reference", `{`+path+`,"image":"`+testShot+`"}`); out["ok"] != true {
		t.Fatal(out)
	}
	if out := do("GET", "/api/face/state"+q, ""); out["reference"] != testShot || out["error"] == nil {
		t.Fatal("离线时应带回参考图", out)
	}
}
