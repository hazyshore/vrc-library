package main

import (
	"archive/zip"
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"golang.org/x/text/encoding/japanese"
)

var testFolders = []string{"Airi", "Shinano", "Lime", "Chiffon&Lime", "璃々Lili", "Moe", "Mominoki Momi", "ソラハちゃん", "Soraha", "Rusk"}

func TestSplitWords(t *testing.T) {
	cases := map[string][]string{
		"HappyPop_Airi.unitypackage": {"happy", "pop", "airi", "unitypackage"},
		"VRCShinanoVer2":             {"vrc", "shinano", "ver", "2"},
		"ＡＩＲＩ版":                      {"airi"},
		"KURONO-v1.2":                {"kurono", "v", "1", "2"},
	}
	for in, want := range cases {
		if got := splitWords(in, false); !reflect.DeepEqual(got, want) {
			t.Errorf("splitWords(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestMatcherFindsAvatarsWithoutFalsePositives(t *testing.T) {
	m := newMatcher(testFolders, defaultAliases)
	cases := map[string][]string{
		"HappyPop/HappyPop_Airi.unitypackage": {"Airi"},
		"HappyPop_AiriVer2.prefab":            {"Airi"},
		"Airiko_dress.unitypackage":           nil,
		"シナノ対応/Outfit.prefab":                 {"Shinano"},
		"しなの用":                                {"Shinano"},
		"for 愛莉":                              {"Airi"},
		"Sublime_texture":                     nil,
		"Lime/Outfit.prefab":                  {"Lime"},
		"Chiffon/Outfit.prefab":               {"Chiffon&Lime"},
		"Lili用.unitypackage":                  {"璃々Lili"},
		"Mominoki_Momi.unitypackage":          {"Mominoki Momi"},
		"Momi.unitypackage":                   nil,
		"ソラハ.unitypackage":                    {"Soraha"},
		"ソラハちゃん.unitypackage":                 {"Soraha", "ソラハちゃん"},
		"RUSK & Moe.zip":                      {"Moe", "Rusk"},
	}
	for text, want := range cases {
		got := m.findAll([]string{text})
		if len(got) == 0 && len(want) == 0 {
			continue
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("find(%q) = %v, want %v", text, got, want)
		}
	}
}

func TestBoothAvatarEvidenceUsesProductTitleAndCompatibilitySections(t *testing.T) {
	m := newMatcher([]string{"4431242 オリジナル3Dモデル「めいゆん -meiyun-」", "6451274 【ショコラ-Chocolat】 MARU EYES & MAKE UP PACK"}, defaultAliases)
	cases := []struct {
		name string
		info boothInfo
		want []string
	}{
		{"Airi braces", boothInfo{Status: "ok", Name: "〖愛莉(Airi用〗歯列矯正装置 Braces", Tags: []string{"めいゆん"}, Desc: "Base of Avatar\nオリジナル3Dモデル「愛莉」\nhttps://booth.pm/en/items/6082686"}, []string{"Airi"}},
		{"Midaris shapes", boothInfo{Status: "ok", Name: "〖ミダリス専用〗追加シェイプキー〘For MIDARIS〙", Desc: "【クレジット】\nショコラ、めいゆん"}, []string{"Midaris"}},
		{"multi-avatar", boothInfo{Status: "ok", Name: "2 avatars Outfit", Variations: []string{"Airi"}, Desc: "✧〖対応アバター〗\nhttps://booth.pm/ja/items/4431242\n\n【クレジット】\nChocolat のメイク"}, []string{"Airi", "Meiyun"}},
		{"credits only", boothInfo{Status: "ok", Name: "Setup Tool", Desc: "【クレジット】\nオリジナル3Dモデル「愛莉」・めいゆん"}, nil},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			if got := m.boothAvatars(&test.info); !slices.Equal(got, test.want) {
				t.Fatalf("BOOTH 适配 = %v，期望 %v", got, test.want)
			}
		})
	}
}

func TestNumberedProductFoldersAndAvatarViews(t *testing.T) {
	const single = "单模型适配 Single/"
	const meiyun = "4431242 オリジナル3Dモデル「めいゆん -meiyun-」"
	const makeup = "6451274 【ショコラ-Chocolat】 MARU EYES & MAKE UP PACK"
	root := t.TempDir()
	touch(t, root,
		single+"Airi/衣服 Clothes/Dress.zip",
		single+meiyun+"/Base.zip", single+meiyun+"/Base.png",
		single+meiyun+"/衣服 Clothes/Coat.zip",
		single+makeup+"/Eyes.zip", single+makeup+"/Eyes.png",
		"饰品/7745311 Braces_for_Airi_V.0.1.zip",
		"配件/8950174 Shape Key Settings.zip",
	)
	lib := newTestLibrary(t, root)
	lib.settings.MyAvatars = []string{meiyun, "Meiyun", makeup}
	lib.boothCache["7745311"] = &boothInfo{Status: "ok", Name: "〖愛莉(Airi用〗歯列矯正装置 Braces", Desc: "オリジナル3Dモデル「愛莉」"}
	lib.boothCache["8950174"] = &boothInfo{Status: "ok", Name: "〖ミダリス専用〗追加シェイプキー", Desc: "オリジナル3Dモデル 蠱惑のミダリス"}
	braces := findItem(t, lib, "7745311 Braces_for_Airi_V.0.1")
	lib.listings[filepath.Join(root, filepath.FromSlash(braces.Base), braces.Files[0].Name)] = &listing{Paths: []string{"Braces for Airi V.0.1/Braces for Airi 0.1.unitypackage"}}
	lib.rematch()
	if refs := lib.avatarsByID[braces.ID]; !reflect.DeepEqual(refs, []AvatarRef{{Name: "Airi", Src: []string{"name", "archive", "booth"}}}) {
		t.Fatalf("牙套的适配模型与来源 = %+v", refs)
	}
	if refs := lib.avatarsByID[findItem(t, lib, "8950174 Shape Key Settings").ID]; !reflect.DeepEqual(refs, []AvatarRef{{Name: "Midaris", Src: []string{"booth"}}}) {
		t.Fatalf("形态键的适配模型与来源 = %+v", refs)
	}
	for _, test := range []struct{ dir, category, model string }{
		{single + meiyun, "本体", "Meiyun"},
		{single + meiyun + "/衣服 Clothes", "衣服 Clothes", "Meiyun"},
		{single + makeup, "", ""},
	} {
		if category, model := lib.itemCategory(&Item{Dir: test.dir}); category != test.category || model != test.model {
			t.Fatalf("分类 %q → %q / %q，期望 %q / %q", test.dir, category, model, test.category, test.model)
		}
	}
	w := httptest.NewRecorder()
	lib.handleAvatars(w, httptest.NewRequest("GET", "/api/avatars", nil))
	var rows []struct{ Name, Dir string }
	if err := json.Unmarshal(w.Body.Bytes(), &rows); err != nil {
		t.Fatal(err)
	}
	var meiyunPath string
	for _, row := range rows {
		if row.Name == meiyun || row.Name == makeup {
			t.Fatalf("商品名混入模型名单：%+v", row)
		}
		if row.Name == "Meiyun" {
			meiyunPath = row.Dir
		}
	}
	if meiyunPath != "0/"+single+meiyun {
		t.Fatalf("Meiyun 的模型目录 = %q", meiyunPath)
	}
	if mine := lib.myAvatars(httptest.NewRequest("GET", "/api/avatars", nil)); !slices.Equal(mine, []string{"Meiyun"}) {
		t.Fatalf("旧版保存的我的模型 = %v", mine)
	}
	w = httptest.NewRecorder()
	lib.handleItems(w, httptest.NewRequest("GET", "/api/items?avatar="+url.QueryEscape(meiyun), nil))
	var filtered struct{ Total int }
	if err := json.Unmarshal(w.Body.Bytes(), &filtered); err != nil || filtered.Total != 2 {
		t.Fatalf("旧版筛选应找到 Meiyun 本体和衣服：%s，%v", w.Body.String(), err)
	}
}

func TestAvatarFolderName(t *testing.T) {
	for folder, want := range map[string]string{
		"Airi": "Airi",
		"5683308 〖オリジナル3Dモデル〗桃華-Touka-":       "Touka",
		"9999001 オリジナル3Dアバター「Example」Ver.1.2": "Example",
		"9999002 オリジナル3Dアバター「Example」専用衣装":    "",
		"9999003 【Example】 Eye Texture":       "",
	} {
		if got := avatarFolderName(folder); got != want {
			t.Errorf("文件夹 %q：识别为 %q，期望 %q", folder, got, want)
		}
	}
}

func TestCandidatesFromSiblingPackages(t *testing.T) {
	m := newMatcher(testFolders, defaultAliases)
	paths := []string{"Outfit/", "Outfit/Outfit_Airi.unitypackage", "Outfit/Outfit_Shinano.unitypackage", "Outfit/Outfit_Kuuta.unitypackage", "Outfit/Outfit_Material.unitypackage"}
	tally := map[string]*candidate{}
	m.candidatesFrom(paths, tally, "Outfit", nil)
	m.candidatesFrom(paths, tally, "Outfit2", nil)
	if c := tally["kuuta"]; c == nil || c.Count != 2 {
		t.Fatalf("候选名 = %+v", tally)
	}
	if _, ok := tally["material"]; ok {
		t.Fatal("通用词不应成为候选名")
	}
	m.candidatesFrom(paths, map[string]*candidate{}, "x", map[string]bool{"kuuta": true})
}

func TestAddAlias(t *testing.T) {
	got := addAlias("Airi | 愛莉\nRusk\n", "Rusk", "ラスク")
	if got != "Airi | 愛莉\nRusk | ラスク\n" {
		t.Fatalf("got %q", got)
	}
	got = addAlias("Airi\n", "Kuuta", "kuuta")
	if !strings.HasSuffix(got, "Kuuta | kuuta\n") {
		t.Fatalf("got %q", got)
	}
}

func TestListZipWithShiftJISNames(t *testing.T) {
	file := filepath.Join(t.TempDir(), "outfit.zip")
	handle, _ := os.Create(file)
	writer := zip.NewWriter(handle)
	sjis, _ := japanese.ShiftJIS.NewEncoder().String("衣装/シナノ用.unitypackage")
	for _, name := range []string{sjis, "衣装/tex/Lime_color.png", "__MACOSX/._x"} {
		w, err := writer.CreateHeader(&zip.FileHeader{Name: name, NonUTF8: name == sjis})
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte("x"))
	}
	writer.Close()
	handle.Close()
	paths, _, err := listArchive(file)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"衣装/", "衣装/シナノ用.unitypackage", "衣装/tex/"}
	if !reflect.DeepEqual(paths, want) {
		t.Fatalf("paths = %q", paths)
	}
	m := newMatcher(testFolders, defaultAliases)
	if got := m.findAll(paths); !reflect.DeepEqual(got, []string{"Shinano"}) {
		t.Fatalf("贴图名不应参与匹配：%v", got)
	}
}

func TestListableVolumes(t *testing.T) {
	for name, want := range map[string]bool{"a.zip": true, "a.part1.rar": true, "a.part2.rar": false, "a.7z.001": true, "a.7z.002": false, "a.unitypackage": false, "a.rar": true} {
		if listable(name) != want {
			t.Errorf("listable(%q) != %v", name, want)
		}
	}
}

func TestCandidatesFromBoothVariations(t *testing.T) {
	m := newMatcher(testFolders, defaultAliases)
	info := &boothInfo{Status: "ok", Name: "Noir Temptation 【9アバター対応】", Variations: []string{"💖 【Fullpack】 Noir Temptation", "💖 【Shinano】 Noir Temptation", "Kuroki", "[all access]", "VN3"}}
	tally := map[string]*candidate{}
	m.candidatesFromVariations(info, tally, "Noir", nil)
	if len(tally) != 1 || tally["kuroki"] == nil {
		t.Fatalf("候选名 = %v", keysOf(tally))
	}
}

func keysOf(m map[string]*candidate) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}
