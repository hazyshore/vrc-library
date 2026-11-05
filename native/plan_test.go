package main

import (
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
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

// 每个文件夹各一份方案：发型文件夹有内置方案；保存发型的不影响衣服的；旧版只存一份的 Plan 会挪进 Plans；
// 整理建议的关键词把所有方案合在一起
func TestPlansPerFolder(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "多模型适配衣服 FullSet/护士/Nurse.zip", "发型(多模型适配) Hair/双马尾/Twin.zip", "发型(多模型适配) Hair/散发/Long.zip", "饰品/光环/Halo.zip")
	lib := newTestLibrary(t, root)
	fullset, hair := "0/多模型适配衣服 FullSet", "0/发型(多模型适配) Hair"
	lib.settings.Plan = &categoryPlan{Parent: fullset, Rows: []planRow{{Name: "护士、警察", Keywords: []string{"ナース"}, Sources: []string{"护士"}}}}
	get := func(parent string) (out struct {
		Plan  categoryPlan
		Saved bool
		Rules map[string]string
	}) {
		w := httptest.NewRecorder()
		lib.handlePlan(w, httptest.NewRequest("GET", "/api/plan?parent="+url.QueryEscape(parent), nil))
		json.Unmarshal(w.Body.Bytes(), &out)
		return
	}
	h := get(hair)
	if h.Saved || len(h.Plan.Rows) != 10 || h.Plan.Rows[0].Name != "双马尾 Twintail" || h.Plan.Rows[5].Sources[0] != "散发" || h.Rules["短发 Short"] == "" {
		t.Fatalf("发型文件夹用内置方案：%+v", h)
	}
	if f := get(fullset); !f.Saved || len(f.Plan.Rows) != 1 {
		t.Fatalf("旧版存的衣服方案还在：%+v", f)
	}
	if g := get("0/饰品"); len(g.Plan.Rows) != 0 {
		t.Fatalf("认不出的文件夹没有内置方案：%+v", g.Plan)
	}
	h.Plan.Rows = h.Plan.Rows[:2]
	body, _ := json.Marshal(h.Plan)
	w := httptest.NewRecorder()
	lib.handlePlan(w, httptest.NewRequest("POST", "/api/plan", strings.NewReader(string(body))))
	if w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	if lib.settings.Plan != nil || len(lib.settings.Plans) != 2 || len(lib.settings.Plans[fullset].Rows) != 1 || len(lib.settings.Plans[hair].Rows) != 2 || lib.settings.PlanParent != hair {
		t.Fatalf("保存发型方案后两份都在：%+v %+v", lib.settings.Plan, lib.settings.Plans)
	}
	lib.mu.RLock()
	current := lib.currentPlan()
	lib.mu.RUnlock()
	if current.Parent != hair {
		t.Fatalf("方案页默认打开上次保存的文件夹：%s", current.Parent)
	}
	if !strings.Contains(strings.Join(planTermsFor("双马尾 Twintail"), " "), "ツインテール") || len(planTermsFor("护士、警察")) == 0 {
		t.Fatal("两份方案的关键词都给整理建议用")
	}
}

// 着色器、模型插件有内置方案（「地图插件」不算模型插件）；「单模型适配」告诉页面它是哪个文件夹
func TestPlanDefaultsShaderPlugin(t *testing.T) {
	if rows := planDefaults("着色器 Shader"); len(rows) != 7 || rows[0].Name != "lilToon" {
		t.Fatalf("着色器：%+v", rows)
	}
	rows := planDefaults("模型插件 AvatarPlugins")
	if len(rows) != 13 || rows[0].Sources[0] != "改模必备" {
		t.Fatalf("模型插件：%+v", rows)
	}
	if planDefaults("地图插件 MapPlugins") != nil {
		t.Fatal("地图插件不是模型插件")
	}
	seen := map[string]bool{}
	for _, list := range [][]planRow{defaultShaderPlanRows(), defaultPluginPlanRows()} {
		for _, r := range list {
			if seen[r.Name] || r.Rule == "" || len(r.Keywords) == 0 {
				t.Fatalf("名字不重复，都有说明和关键词：%+v", r)
			}
			seen[r.Name] = true
		}
	}
	root := t.TempDir()
	touch(t, root, "单模型适配 Single/Manuka/衣服 Clothes/A.zip", "着色器 Shader/lilToon_1.3.7.zip")
	lib := newTestLibrary(t, root)
	w := httptest.NewRecorder()
	lib.handlePlan(w, httptest.NewRequest("GET", "/api/plan?parent="+url.QueryEscape("0/单模型适配 Single"), nil))
	var out struct{ Single string }
	json.Unmarshal(w.Body.Bytes(), &out)
	if out.Single != "0/单模型适配 Single" {
		t.Fatalf("页面要知道单模型适配是哪个：%s", w.Body.String())
	}
}

// 按方案建出缺的分类文件夹：已有的不动，单模型适配不建，分类树马上有
func TestPlanCreateFolders(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "着色器 Shader/lilToon/lilToon_1.3.7.zip", "着色器 Shader/poi.zip", "单模型适配 Single/Manuka/A.zip")
	lib := newTestLibrary(t, root)
	call := func(parent string) (int, string) {
		w := httptest.NewRecorder()
		lib.handlePlan(w, httptest.NewRequest("POST", "/api/plan?create=1", strings.NewReader(`{"parent":`+strconv.Quote(parent)+`}`)))
		return w.Code, w.Body.String()
	}
	code, body := call("0/着色器 Shader")
	if code != 200 || strings.Contains(body, `"lilToon"`) || !strings.Contains(body, "光影、阴影 Lighting") {
		t.Fatalf("已有的 lilToon 不建，其余建出来：%d %s", code, body)
	}
	if !exists(filepath.Join(root, "着色器 Shader", "特效、工具 Effects & Tools")) || findNode(lib.tree, "0/着色器 Shader/皮肤材质 Skin") == nil {
		t.Fatal("文件夹建了，分类树里也有")
	}
	if code, body = call("0/着色器 Shader"); code != 200 || !strings.Contains(body, `"created":[]`) {
		t.Fatalf("再点一次什么都不建：%s", body)
	}
	if code, _ = call("0/单模型适配 Single"); code != 409 {
		t.Fatal("单模型适配不按方案建文件夹")
	}
}
