package main

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPlanMergeAndUndo(t *testing.T) {
	root := t.TempDir()
	fs := "多模型适配衣服 FullSet/"
	touch(t, root,
		fs+"护士/Nurse A.zip", fs+"护士/Nurse A.png", fs+"护士/Nurse B.zip",
		fs+"警察制服/Police.zip", fs+"警察制服/Police.png",
		fs+"街头 Street/Hoodie.zip",
		fs+"户外、城市/City.zip", fs+"户外、城市/Topic/x.zip", fs+"户外、城市/Topic/x-下载说明.txt",
		fs+"甲/Same.zip", fs+"乙/Same.zip")
	lib := newTestLibrary(t, root)
	lib.settings.Plan = &categoryPlan{Parent: "0/多模型适配衣服 FullSet", Rows: []planRow{
		{Name: "护士、警察", Sources: []string{"护士", "警察制服"}},             // 目标不存在：护士改名，警察并入
		{Name: "街头 Street", Sources: []string{"街头 Street", "户外、城市"}}, // 目标已存在：并入
		{Name: "冲突", Sources: []string{"甲", "乙"}},                    // 同名：整行不动
	}}
	call := func(body string) []mergePlanResult {
		w := httptest.NewRecorder()
		lib.handlePlan(w, httptest.NewRequest("POST", "/api/plan?merge=1", strings.NewReader(body)))
		var out struct{ Results []mergePlanResult }
		json.Unmarshal(w.Body.Bytes(), &out)
		return out.Results
	}
	// 预览不动文件
	pre := call(`{"rows":[0,1,2],"dryRun":true}`)
	if len(pre) != 3 || pre[0].TargetExists || !pre[1].TargetExists || len(pre[2].Conflicts) != 1 {
		t.Fatalf("预览不对：%+v", pre)
	}
	if _, err := os.Stat(filepath.Join(root, fs, "护士")); err != nil {
		t.Fatal("预览不应移动文件")
	}
	res := call(`{"rows":[0,1,2]}`)
	waitScan(lib)
	for _, f := range []string{"护士、警察/Nurse A.zip", "护士、警察/Nurse B.zip", "护士、警察/Police.zip", "街头 Street/City.zip", "街头 Street/Topic/x.zip", "甲/Same.zip", "乙/Same.zip"} {
		if _, err := os.Stat(filepath.Join(root, fs, f)); err != nil {
			t.Fatalf("合并后缺少 %s：%+v", f, res)
		}
	}
	if _, err := os.Stat(filepath.Join(root, fs, "护士")); err == nil {
		t.Fatal("「护士」应改名为目标，不留空文件夹")
	}
	if _, err := os.Stat(filepath.Join(root, fs, "警察制服")); err != nil {
		t.Fatal("移空的旧文件夹保留，不删除")
	}
	if res[2].Error == "" || res[2].Moved != 0 {
		t.Fatalf("有冲突的一行不应移动：%+v", res[2])
	}
	// 撤销两批
	for _, r := range res[:2] {
		if err := lib.undoMove(r.BatchID); err != nil {
			t.Fatalf("撤销失败：%v", err)
		}
		waitScan(lib)
	}
	for _, f := range []string{"护士/Nurse A.zip", "警察制服/Police.zip", "户外、城市/City.zip", "户外、城市/Topic/x.zip", "街头 Street/Hoodie.zip"} {
		if _, err := os.Stat(filepath.Join(root, fs, f)); err != nil {
			t.Fatalf("撤销后缺少 %s", f)
		}
	}
	if _, err := os.Stat(filepath.Join(root, fs, "护士、警察")); err == nil {
		t.Fatal("撤销后目标应改回原名")
	}
}
