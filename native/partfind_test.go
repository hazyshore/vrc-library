package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

func partTestPNG(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 8, 8))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// 照图找件：先建部位档案（只建发型、衣服），再拆参考图、按档案找、让 AI 看封面挑；结果按部位分开，标出分件
func TestPartFind(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "发型 Hair/Twin A.zip", "发型 Hair/Pony B.zip", "衣服/Sailor.zip", "道具/Lamp.zip")
	pic := partTestPNG(t)
	for _, name := range []string{"发型 Hair/Twin A.png", "发型 Hair/Pony B.png", "衣服/Sailor.png"} {
		os.WriteFile(filepath.Join(root, filepath.FromSlash(name)), pic, 0o644)
	}
	lib := newTestLibrary(t, root)
	defer func() {
		partProfiles.Lock()
		partProfiles.loaded, partProfiles.m, partProfiles.job = false, nil, nil
		partProfiles.Unlock()
	}()
	partProfiles.Lock()
	partProfiles.loaded, partProfiles.m, partProfiles.job = false, nil, nil
	partProfiles.Unlock()

	title := regexp.MustCompile(`\[(\d+)\] 标题：([A-Za-z ]+)`)
	var asked []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		sent := string(data)
		asked = append(asked, sent)
		var reply string
		switch {
		case strings.Contains(sent, "建档案"):
			var rows []string
			for _, m := range title.FindAllStringSubmatch(sent, -1) {
				switch strings.TrimSpace(m[2]) {
				case "Twin A":
					rows = append(rows, fmt.Sprintf(`{"id":%s,"kind":"hair","parts":{"马尾":["双马尾","高马尾"],"上衣":["水手服"]},"colors":["银"],"split":["前发","马尾"],"summary":"银色高双马尾"}`, m[1]))
				case "Pony B":
					rows = append(rows, fmt.Sprintf(`{"id":%s,"kind":"hair","parts":{"马尾":["单马尾"]},"summary":"单马尾"}`, m[1]))
				case "Sailor":
					rows = append(rows, fmt.Sprintf(`{"id":"%s","kind":"clothes","parts":{"上衣":["水手服"],"马尾":["双马尾"]},"summary":"水手服"}`, m[1]))
				}
			}
			reply = `{"results":[` + strings.Join(rows, ",") + `]}`
		case strings.Contains(sent, "拆成部位"):
			reply = `{"parts":[{"part":"马尾","tags":["双马尾","高马尾"],"desc":"高双马尾","search":"ツインテール ヘア"},{"part":"上衣","tags":["水手服"],"desc":"水手服上衣","search":"セーラー服"},{"part":"尾巴尖","tags":["x"]}],"colors":["银"],"style":["可爱"],"summary":"银发双马尾水手服"}`
		case strings.Contains(sent, "只看一个部位"):
			reply = `{"results":[{"n":1,"score":0.9,"reason":"也是高双马尾"}]}`
		default:
			t.Errorf("没想到的请求：%s", sent)
		}
		json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": reply}}}})
	}))
	defer server.Close()
	old := assistantBase
	assistantBase = server.URL
	defer func() { assistantBase = old }()

	if _, err := lib.startPartProfiles("boss"); err == nil || !strings.Contains(err.Error(), "Key") {
		t.Fatalf("没填 Key 时不能用：%v", err)
	}
	os.WriteFile(lib.dataPath("assistant.json"), []byte(`{"key":"sk-test"}`), 0o600)
	lib.assistant.Lock()
	lib.assistant.loaded = false
	lib.assistant.Unlock()

	if st := lib.partProfileStatus(); st["total"] != 3 || st["done"] != 0 {
		t.Fatalf("发型两个、衣服一个可以建档案，道具不算：%v", st)
	}
	job, err := lib.startPartProfiles("boss")
	if err != nil || job.Total != 3 {
		t.Fatalf("%+v %v", job, err)
	}
	for i := 0; i < 300 && lib.partProfileStatus()["job"].(*partProfileJob).Running; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	if st := lib.partProfileStatus(); st["done"] != 3 || st["job"].(*partProfileJob).Error != "" {
		t.Fatalf("档案做完了：%v %+v", st, st["job"])
	}
	if !strings.Contains(asked[0], `"model":"deepseek-flash"`) || !strings.Contains(asked[0], "image_url") || strings.Contains(asked[0], "Lamp") {
		t.Fatal("建档案用能看图的模型、附封面、不看道具")
	}
	partProfiles.Lock()
	twin := partProfiles.m[bindKey(findItem(t, lib, "Twin A"))]
	partProfiles.Unlock()
	if twin == nil || twin.Parts["上衣"] != nil || !containsString(twin.Split, "马尾") {
		t.Fatalf("发型的档案不收衣服部位，记下分件：%+v", twin)
	}
	if _, err := os.Stat(lib.dataPath("part-profiles.json")); err != nil {
		t.Fatal("档案要存下来", err)
	}
	if _, err := lib.startPartProfiles("boss"); err == nil {
		t.Fatal("都有档案了就不用再建")
	}

	if _, err := lib.startPartFind(partFindRequest{Image: "not an image"}, "boss", false); err == nil {
		t.Fatal("没有图不能找")
	}
	ref := "data:image/png;base64," + base64.StdEncoding.EncodeToString(pic)
	found, err := lib.startPartFind(partFindRequest{Image: ref, Note: "双马尾要高的"}, "boss", false)
	if err != nil {
		t.Fatal(err)
	}
	var got *partFindJob
	for i := 0; i < 300; i++ {
		if got = partFindGet(found.ID, "boss"); got.Status == "done" || got.Status == "error" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if partFindGet(found.ID, "someone") != nil {
		t.Fatal("别人看不到这次找件")
	}
	if got.Status != "done" || len(got.Results) != 2 || got.Summary == "" || got.Profiles != 3 {
		t.Fatalf("两个部位（认不出的部位不要）：%+v", got)
	}
	tail, top := got.Results[0], got.Results[1]
	if tail.Part != "马尾" || len(tail.Items) != 1 || tail.Items[0].Title != "Twin A" || !tail.Items[0].Split || tail.Items[0].Reason != "也是高双马尾" || tail.Items[0].Score <= 0.5 {
		t.Fatalf("马尾只找发型：Twin A 对上，单马尾和衣服（模特的头发）都不算：%+v", tail)
	}
	if top.Part != "上衣" || len(top.Items) != 1 || top.Items[0].Title != "Sailor" {
		t.Fatalf("上衣找衣服：%+v", top)
	}
	var describe string
	for _, s := range asked {
		if strings.Contains(s, "拆成部位") {
			describe = s
		}
	}
	if !strings.Contains(describe, "双马尾要高的") || !strings.Contains(describe, "data:image/jpeg;base64,") {
		t.Fatal("补充说明和缩过的参考图要发给 AI")
	}
}

func TestPartSplitFromPaths(t *testing.T) {
	got := partSplitFromPaths([]string{"Hair/Prefabs/Hair_Front.prefab", "Hair/FBX/TwinTail.fbx", "Hair/Textures/back_hair.png", "Hair/readme.txt"})
	if strings.Join(got, ",") != "前发,马尾" {
		t.Fatalf("只看 prefab / fbx 名：%v", got)
	}
	if partSplitFromPaths([]string{"Hair/Hair_Front.prefab"}) != nil {
		t.Fatal("只认出一个部位不算分件")
	}
	if k := partKindOfPart("双马尾"); k != "" {
		t.Fatal("词不是部位", k)
	}
}
