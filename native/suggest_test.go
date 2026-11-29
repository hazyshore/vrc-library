package main

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSuggestionFolderExclusions(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "未整理/Glitch Shader.zip", "Unity插件/Shader/Glitch Tool.zip", "Unity插件备份/Shader/Spare.zip")
	lib := newTestLibrary(t, root)
	from := findItem(t, lib, "Glitch Shader")
	excluded := findItem(t, lib, "Glitch Tool")
	const branch, child, sibling = "0/Unity插件", "0/Unity插件/Shader", "0/Unity插件备份/Shader"
	primary := suggestion{Path: child, Name: "Shader"}
	alternate := suggestion{Path: sibling, Name: "Backup Shader"}
	lib.suggestions = map[string][]suggestion{from.ID: {primary, alternate}, excluded.ID: {alternate}}
	allowed := map[string]bool{child: true}
	if got := lib.suggestDir("Glitch Shader", nil, "", allowed, nil); got == nil || got.Path != child {
		t.Fatalf("fixture target is available before exclusion: %v", got)
	}
	lib.settings.NoSuggestDirs = []string{branch}
	if got := lib.view(from).Suggest; len(got) != 1 || got[0].Path != sibling || len(lib.view(excluded).Suggest) != 0 {
		t.Fatalf("filter cached source and target suggestions without excluding similarly named folders: %v", got)
	}
	in := lib.suggestInputs()
	if len(in.byPath[child]) != 0 || len(in.byPath[sibling]) != 1 || len(in.vecs[excluded.ID]) != 0 {
		t.Fatal("excluded files must stay out of the training data")
	}
	for _, target := range in.inboxTargets("0/未整理") {
		if underPath(target.Path, branch) {
			t.Fatalf("excluded target appears in automatic and AI candidates: %s", target.Path)
		}
	}
	if got := lib.suggestDir("Glitch Shader", nil, "", allowed, in.model); got != nil {
		t.Fatalf("automatic destination must exclude descendants: %v", got)
	}
	if err := os.WriteFile(lib.dataPath("assistant.json"), []byte(`{"key":"fixture"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := lib.startAISuggest(child, "fixture", nil); err == nil || err.Error() != "这个文件夹已排除在整理建议之外" {
		t.Fatalf("excluded source must not launch AI classification: %v", err)
	}
	rec := httptest.NewRecorder()
	lib.handleSuggestions(rec, httptest.NewRequest("GET", "/api/suggestions?dir="+child, nil))
	var list struct {
		Items   []json.RawMessage
		Pending int
		AI      struct{ Ready bool }
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil || len(list.Items) != 0 || list.Pending != 0 || list.AI.Ready {
		t.Fatalf("exclude folder from batch suggestions and AI counts: %s", rec.Body)
	}
	if _, err := lib.moveItemsWith([]string{from.ID}, child, false, true); err == nil {
		t.Fatal("stale suggested move should be rejected")
	}
	if _, err := lib.moveItemsWith([]string{from.ID}, child, false, false); err != nil || !fileExists(root, "Unity插件/Shader/Glitch Shader.zip") {
		t.Fatalf("manual move remains available: %v", err)
	}

	settingsLib := &library{roots: []string{root}, dataDir: t.TempDir()}
	update := func(body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		settingsLib.handleSettings(w, httptest.NewRequest("POST", "/api/settings", strings.NewReader(body)))
		return w
	}
	if w := update(`{"noSuggestDirs":["0/Unity插件","0/Unity插件"]}`); w.Code != 200 || !strings.Contains(w.Body.String(), `"noSuggestDirs":["0/Unity插件"]`) {
		t.Fatalf("save folder exclusion: %d %s", w.Code, w.Body)
	}
	reloaded := &library{dataDir: settingsLib.dataDir}
	reloaded.loadAnalysisState()
	if !suggestionPathExcluded(child, reloaded.settings.NoSuggestDirs) || suggestionPathExcluded(sibling, reloaded.settings.NoSuggestDirs) {
		t.Fatal("loading persisted settings must restore the same subtree")
	}
	if w := update(`{"noSuggestDirs":["0/../Unity插件"]}`); w.Code != 400 {
		t.Fatalf("malformed path: %d %s", w.Code, w.Body)
	}
	if w := update(`{"noSuggestDirs":[]}`); w.Code != 200 || !strings.Contains(w.Body.String(), `"noSuggestDirs":[]`) {
		t.Fatalf("clear folder exclusions: %d %s", w.Code, w.Body)
	}
}

// 未整理里的模型 / 商品文件夹不是已经分类好的样本。
func TestSuggestionsExcludeInbox(t *testing.T) {
	for _, inbox := range []string{"未整理", "衣服/待整理", "Unsorted"} {
		t.Run(inbox, func(t *testing.T) {
			root := t.TempDir()
			var files []string
			for i := 0; i < 12; i++ {
				files = append(files, fmt.Sprintf("%s/mayo/Soft make up body texture %d.zip", inbox, i))
			}
			for i := 0; i < 3; i++ {
				files = append(files, fmt.Sprintf("%s/Sio/Frill knit long skirt %d.zip", inbox, i))
			}
			files = append(files, inbox+"/Salt Soft make up body texture.zip")
			touch(t, root, files...)
			lib := newTestLibrary(t, root)
			lib.buildSuggestions()
			item := findItem(t, lib, "Salt Soft make up body texture")
			if got := lib.suggestions[item.ID]; len(got) > 0 {
				t.Fatalf("Salt 妆容不应被未整理中的样本推荐到 mayo / Sio：%v", got)
			}
			in := lib.suggestInputs()
			inboxPath := treePath(0, inbox)
			if got := in.targets(findNode(in.tree, inboxPath)); len(got) > 0 {
				t.Fatalf("未整理里的子文件夹不应作为分类：%v", got)
			}
			for _, target := range in.targets(findNode(in.tree, filepath.ToSlash(filepath.Dir(inboxPath)))) {
				if target.Path == inboxPath {
					t.Fatal("未整理不应成为上一级的分类样本或目标")
				}
			}
			// 上层分类包含待整理目录时，其内部素材也不能混进训练集。
			m := newKnnModel(in.tree.Children[0].Children, in.byPath, in.vecs, in.dict)
			if len(m.labeled) != 0 {
				t.Fatalf("待整理素材不应参与上层分类投票：%d", len(m.labeled))
			}
		})
	}
}

func TestInboxSuggestionsUseFormalCategories(t *testing.T) {
	root := t.TempDir()
	touch(t, root,
		"单模型适配 Single/Salt/贴图 Texture/Old Makeup.zip",
		"单模型适配 Single/Salt/衣服 Clothes/Dress.zip",
		"单模型适配 Single/Sio/贴图 Texture/Soft make up body texture.zip",
		"多模型衣服/毛衣 Knit/Frill knit long skirt.zip",
		"多模型衣服/泳装 Swimwear/Bikini.zip",
		"未整理/mayo/Soft make up body texture.zip",
		"未整理/mayo/Soft make up body texture 2.zip",
		"未整理/Salt Soft make up body texture.zip",
		"未整理/10 Avatars Salt Frill knit long skirt.zip",
		"未整理/mayo/Salt Makeup.zip",
		"未整理/Unknown.xyz")
	lib := newTestLibrary(t, root)
	lib.buildSuggestions()
	for title, want := range map[string]string{
		"Salt Soft make up body texture":        "0/单模型适配 Single/Salt/贴图 Texture",
		"Salt Makeup":                           "0/单模型适配 Single/Salt/贴图 Texture",
		"10 Avatars Salt Frill knit long skirt": "0/多模型衣服/毛衣 Knit",
	} {
		item := findItem(t, lib, title)
		got := lib.suggestions[item.ID]
		if len(got) == 0 || got[0].Path != want {
			in := lib.suggestInputs()
			t.Logf("single=%s allowed=%v title=%s", in.single, in.inboxAllowed(item, in.inboxTargets("0/未整理")), in.dict[item.ID].title)
			t.Fatalf("%s 应推荐到 %s，实际 %v", title, want, got)
		}
	}
	// 走批量移动的同一个入口，确认跨目录建议能执行。
	item := findItem(t, lib, "Salt Soft make up body texture")
	if _, err := lib.moveItems([]string{item.ID}, lib.suggestions[item.ID][0].Path); err != nil {
		t.Fatal(err)
	}
	if !fileExists(root, "单模型适配 Single/Salt/贴图 Texture/Salt Soft make up body texture.zip") {
		t.Fatal("建议目标没有收到素材")
	}
}

func TestSuggestions(t *testing.T) {
	root := t.TempDir()
	cat := "多模型适配衣服 FullSet/"
	var files []string
	pair := func(dir, name string) { files = append(files, cat+dir+name+".zip", cat+dir+name+".png") }
	pair("女仆服/", "Classic Maid Dress")
	pair("女仆服/", "クラシックメイド")
	pair("女仆服/", "Victorian Maid")
	pair("女仆服/", "Maid Apron Set")
	pair("泳装、比基尼/", "Summer Bikini")
	pair("泳装、比基尼/", "スク水セット")
	pair("泳装、比基尼/", "Beach Swimwear")
	pair("泳装、比基尼/", "Micro Bikini")
	files = append(files, cat+"护士/.keep")
	pair("", "Elegant メイド服")
	pair("", "【19アバター対応】Tropical Bikini")
	pair("", "Reverie")
	pair("", "Nurse Uniform")
	pair("", "Daily Air")
	touch(t, root, files...)
	lib := newTestLibrary(t, root)
	// Daily Air 的 BOOTH 标签里有メイド服
	for _, item := range lib.index.Items {
		if item.Title == "Daily Air" {
			item.Booth = "1234567"
		}
	}
	lib.boothCache["1234567"] = &boothInfo{Status: "ok", Name: "Daily Air", Tags: []string{"メイド服", "VRChat"}}
	lib.buildSuggestions()

	want := map[string]string{
		"Elegant メイド服":              "女仆服",
		"【19アバター対応】Tropical Bikini": "泳装、比基尼",
		"Nurse Uniform":             "护士",
		"Daily Air":                 "女仆服",
		"Reverie":                   "",
	}
	for _, item := range lib.index.Items {
		expect, ok := want[item.Title]
		if !ok {
			continue
		}
		got := ""
		if s := lib.suggestions[item.ID]; len(s) > 0 {
			got = s[0].Name
		}
		if got != expect {
			t.Errorf("%s：建议 %q，期望 %q（%v）", item.Title, got, expect, lib.suggestions[item.ID])
		}
	}
}

// 单模型适配里不给建议
func TestNoSuggestionsInSingle(t *testing.T) {
	root := t.TempDir()
	cat := "单模型适配 Single/Airi/"
	var files []string
	pair := func(dir, name string) { files = append(files, cat+dir+name+".zip", cat+dir+name+".png") }
	for _, n := range []string{"Classic Maid Dress", "Victorian Maid", "Maid Apron Set", "クラシックメイド"} {
		pair("女仆服/", n)
	}
	for _, n := range []string{"Summer Bikini", "Beach Swimwear", "Micro Bikini", "スク水セット"} {
		pair("泳装/", n)
	}
	pair("", "Elegant メイド服")
	files = append(files, "单模型适配 Single/Manuka/Body.zip")
	touch(t, root, files...)
	lib := newTestLibrary(t, root)
	lib.buildSuggestions()
	if len(lib.suggestions) != 0 {
		t.Fatalf("单模型适配里不应有建议：%v", lib.suggestions)
	}
}

// 按子分类单独定门槛：整体到不了 80%，好认的子分类单独可以
func TestPerTargetThreshold(t *testing.T) {
	confs := []float64{0.9, 0.8, 0.7, 0.6, 0.5, 0.4}
	if th, ok := lowestThreshold(confs, []bool{true, true, true, true, false, false}, 5, 0.8); !ok || th != 0.5 {
		t.Fatalf("threshold = %v %v", th, ok)
	}
	if _, ok := lowestThreshold(confs, []bool{false, true, false, true, false, true}, 5, 0.8); ok {
		t.Fatal("命中率不到 80% 时不应有门槛")
	}
	bt := backtestResult{threshold: 0.9, perTarget: map[int]float64{2: 0.4}}
	if bt.thresholdFor(2) != 0.4 || bt.thresholdFor(1) != 0.9 {
		t.Fatal("thresholdFor")
	}
}

// 压缩包里的文件名参与推荐：标题看不出风格（「Lure Me」）、也没有 Booth 号时靠包里的 Maid_Apron.prefab 认出来；
// 只有一个素材、本身就是素材文件夹的子文件夹不当分类
func TestSuggestFromArchivePaths(t *testing.T) {
	root := t.TempDir()
	cat := "FullSet/"
	var files []string
	pair := func(dir, name string) { files = append(files, cat+dir+name+".zip", cat+dir+name+".png") }
	for _, n := range []string{"Classic Maid Dress", "Victorian Maid", "Maid Apron Set", "クラシックメイド"} {
		pair("女仆服/", n)
	}
	for _, n := range []string{"Summer Bikini", "Beach Swimwear", "Micro Bikini", "スク水セット"} {
		pair("泳装/", n)
	}
	files = append(files, cat+"めいどばにー Fullset/めいどばにー.zip", cat+"めいどばにー Fullset/めいどばにー.png", cat+"めいどばにー Fullset/めいどばにー-下载说明.txt")
	pair("", "Lure Me")
	touch(t, root, files...)
	lib := newTestLibrary(t, root)
	for _, item := range lib.index.Items {
		if item.Title == "Lure Me" {
			lib.listings[filepath.Join(root, "FullSet", "Lure Me.zip")] = &listing{Paths: []string{"LureMe/", "LureMe/Maid_Apron.prefab", "LureMe/Maid Dress.unitypackage"}}
		}
	}
	lib.buildSuggestions()
	for _, item := range lib.index.Items {
		if item.Title != "Lure Me" {
			continue
		}
		s := lib.suggestions[item.ID]
		if len(s) == 0 || s[0].Name != "女仆服" {
			t.Fatalf("应靠包里的文件名推荐到女仆服：%v", s)
		}
		for _, x := range s {
			if x.Name == "めいどばにー Fullset" {
				t.Fatalf("商品文件夹不应当分类：%v", s)
			}
		}
	}
}

func TestProductFolder(t *testing.T) {
	node := func(name string) *treeNode { return &treeNode{Name: name, Path: "0/F/" + name} }
	by := map[string][]*Item{
		"0/F/めいどばにー Fullset": {{Title: "めいどばにー", Kind: "pair"}},
		"0/F/辣妹":             {{Title: "Gal Outfit", Kind: "pair"}},
		"0/F/Some Product":   {{Title: "whatever", Kind: "folder"}},
		"0/F/女仆":             {{Title: "A", Kind: "pair"}, {Title: "B", Kind: "pair"}},
	}
	for name, want := range map[string]bool{"めいどばにー Fullset": true, "辣妹": false, "Some Product": true, "女仆": false} {
		if got := productFolder(node(name), by); got != want {
			t.Errorf("productFolder(%s) = %v", name, got)
		}
	}
}
