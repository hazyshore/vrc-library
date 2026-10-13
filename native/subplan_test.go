package main

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSubPlanUnify(t *testing.T) {
	root := t.TempDir()
	s := "单模型适配 Single/"
	touch(t, root,
		s+"Airi/衣服 Clothes/Coat.zip", s+"Airi/衣服/Dress.zip", s+"Airi/clothes/Skirt.zip",
		s+"Airi/贴图/Eye.zip", s+"Airi/动画/A1.zip", s+"Airi/动画   Animation/A2.zip",
		s+"Airi/KUMALY PACK/pack.zip", s+"Airi/KUMALY PACK/pack.png",
		s+"Manuka/衣服 Clothes/Same.zip", s+"Manuka/衣服/Same.zip", // 同名文件：冲突，不动
		s+"Manuka/hair/H1.zip")
	lib := newTestLibrary(t, root)
	call := func(dry bool) []subResult {
		body := `{"dryRun":false}`
		if dry {
			body = `{"dryRun":true}`
		}
		w := httptest.NewRecorder()
		lib.handleSubPlan(w, httptest.NewRequest("POST", "/api/subplan?apply=1", strings.NewReader(body)))
		var out struct{ Results []subResult }
		json.Unmarshal(w.Body.Bytes(), &out)
		return out.Results
	}
	pre := call(true)
	if len(pre) != 2 {
		t.Fatalf("预览应列出两个模型：%+v", pre)
	}
	if _, err := os.Stat(filepath.Join(root, s, "Airi/clothes/Skirt.zip")); err != nil {
		t.Fatal("预览不应移动文件")
	}
	res := call(false)
	waitScan(lib)
	for _, f := range []string{"Airi/衣服 Clothes/Coat.zip", "Airi/衣服 Clothes/Dress.zip", "Airi/衣服 Clothes/Skirt.zip",
		"Airi/贴图 Texture/Eye.zip", "Airi/动画 Animation/A1.zip", "Airi/动画 Animation/A2.zip",
		"Airi/KUMALY PACK/pack.zip", "Manuka/发型 Hair/H1.zip", "Manuka/衣服/Same.zip", "Manuka/衣服 Clothes/Same.zip"} {
		if _, err := os.Stat(filepath.Join(root, s, f)); err != nil {
			t.Fatalf("统一后缺少 %s：%+v", f, res)
		}
	}
	var airi subResult
	for _, r := range res {
		if r.Model == "Airi" {
			airi = r
		}
	}
	if len(airi.Unknown) != 1 || airi.Unknown[0] != "KUMALY PACK" {
		t.Fatalf("认不出的子文件夹应列出：%+v", airi)
	}
	// 撤销
	for _, r := range res {
		if r.BatchID != "" {
			if err := lib.undoMove(r.BatchID); err != nil {
				t.Fatalf("撤销失败：%v", err)
			}
			waitScan(lib)
		}
	}
	for _, f := range []string{"Airi/clothes/Skirt.zip", "Airi/衣服/Dress.zip", "Airi/贴图/Eye.zip", "Airi/动画   Animation/A2.zip", "Manuka/hair/H1.zip"} {
		if _, err := os.Stat(filepath.Join(root, s, f)); err != nil {
			t.Fatalf("撤销后缺少 %s", f)
		}
	}
}
