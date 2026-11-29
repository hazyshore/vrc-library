package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDuplicates(t *testing.T) {
	root := t.TempDir()
	big := make([]byte, 100<<10)
	write := func(name string, data []byte) {
		p := filepath.Join(root, filepath.FromSlash(name))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, data, 0o644)
	}
	// 同一个文件放在两个分类里
	write("衣装/女仆/Maid.zip", big)
	write("衣装/女仆/Maid.png", []byte("x"))
	write("衣装/未整理/Maid.zip", big)
	write("衣装/未整理/Maid.png", []byte("x"))
	// 同一个 BOOTH 商品在两个分类（文件不同，如新旧版本）
	write("衣装/女仆/1234567_Coat v1.zip", big[:90<<10])
	write("衣装/泳装/1234567_Coat v2.zip", big[:95<<10])
	// 同一文件夹里按包拆开的同一商品：不算重复
	write("衣装/泳装/7654321_Bikini A.zip", big[:70<<10])
	write("衣装/泳装/7654321_Bikini B.zip", big[:71<<10])
	// 单模型下每个模型各一份：不算重复
	write("单模型适配 Single/Airi/衣服/5555555_Dress.zip", big[:80<<10])
	write("单模型适配 Single/Manuka/衣服/5555555_Dress.zip", big[:81<<10])
	// FullSet 与单模型版：不同购买选项，不算重复
	write("衣装/女仆/6666666_Stockings Full.zip", big[:60<<10])
	write("单模型适配 Single/Selestia/衣服/6666666_Stockings.zip", big[:85<<10])
	// 同一模型下放了两份：算重复
	write("单模型适配 Single/Airi/衣服/7777777_Skirt.zip", big[:86<<10])
	write("单模型适配 Single/Airi/饰品/7777777_Skirt v2.zip", big[:87<<10])
	// 同一个分类下两个素材文件夹、同一个商品号：算重复
	write("着色器/【汎用プリセット】アニメ調影強化マテリアル/a.zip", big[:30<<10])
	write("着色器/【汎用プリセット】アニメ調影強化マテリアル/下载说明.txt", []byte("https://booth.pm/ja/items/8888888"))
	write("着色器/【GIFT】_【Full Pack】【汎用プリセット】アニメ調影強化マテリアル/b.zip", big[:31<<10])
	write("着色器/【GIFT】_【Full Pack】【汎用プリセット】アニメ調影強化マテリアル/下载说明.txt", []byte("https://booth.pm/ja/items/8888888"))
	// 名字一样但没有相同商品号：不算
	write("衣装/女仆/LongNameWithoutBooth.zip", big[:61<<10])
	write("衣装/泳装/LongNameWithoutBooth.zip", big[:62<<10])
	// 同一个压缩包给单模型下不同模型各放一份（多模型都能用的发型）：不算（0.148.17）
	write("单模型适配 Single/Maya/发型 Hair/anaka_fairy.rar", big[:88<<10])
	write("单模型适配 Single/Kikyo/发型 Hair/anaka_fairy.rar", big[:88<<10])
	// 同一个压缩包在同一个模型下放了两份：算
	write("单模型适配 Single/Maya/发型 Hair/Twin.rar", big[:89<<10])
	write("单模型适配 Single/Maya/饰品/Twin.rar", big[:89<<10])
	// 单模型下一份、多模型分类里一份：算
	write("单模型适配 Single/Kikyo/衣服/Coat.rar", big[:91<<10])
	write("衣装/未整理/Coat.rar", big[:91<<10])
	// 小文件同名同大小：不算
	write("衣装/女仆/readme.zip", []byte("tiny"))
	write("衣装/泳装/readme.zip", []byte("tiny"))
	lib := newTestLibrary(t, root)
	lib.rematch()

	kinds := map[string]string{}
	for _, item := range lib.index.Items {
		if d := lib.dups[item.ID]; d != nil {
			kinds[item.Title] = d.Kind
		}
	}
	want := map[string]string{"Maid": "file", "Twin": "file", "Coat": "file", "1234567_Coat v1": "booth", "1234567_Coat v2": "booth", "7777777_Skirt": "booth", "7777777_Skirt v2": "booth", "【汎用プリセット】アニメ調影強化マテリアル": "booth", "【GIFT】_【Full Pack】【汎用プリセット】アニメ調影強化マテリアル": "booth"}
	// 标题一样的（Twin、Coat 各两份）在 kinds 里只占一个键
	if len(kinds) != len(want) {
		t.Fatalf("重复标记不对：%v", kinds)
	}
	for title, kind := range want {
		if kinds[title] != kind {
			t.Fatalf("%s 应为 %s：%v", title, kind, kinds)
		}
	}
}

// 压缩包和它解压出来的文件夹：名字一样（去掉商品号、版本号、符号）、大小差不多，互相标「已解压」
func TestUnzippedDup(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "日模/Maya/4349917 GG_Maya.zip", "日模/Maya/4349917 GG_Maya.jpg",
		"衣服/GG_Maya/GG_Maya.unitypackage", "衣服/GG_Maya/Texture/a.png",
		"衣服/Other/Other.unitypackage", "衣服/Small.zip", "衣服/Small.jpg")
	big := func(rel string, n int) {
		if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(rel)), make([]byte, n), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	big("日模/Maya/4349917 GG_Maya.zip", 200<<10)
	big("衣服/GG_Maya/GG_Maya.unitypackage", 210<<10)
	big("衣服/Other/Other.unitypackage", 210<<10)
	lib := newTestLibrary(t, root)
	lib.install(scanLibrary([]string{root}, nil, nil, scanOptions{MergeFolders: true}))
	lib.buildDups()
	zip, folder := findItem(t, lib, "Maya"), findItem(t, lib, "GG_Maya") // 压缩包所在的文件夹整体算一个素材「Maya」
	if folder.Kind != "extracted" {
		t.Fatalf("前提：GG_Maya 应是解压文件夹，得到 %s", folder.Kind)
	}
	for _, it := range []*Item{zip, folder} {
		if d := lib.dups[it.ID]; d == nil || d.Kind != "unzip" || d.Count != 2 {
			t.Fatalf("%s 应标为已解压的另一份：%+v", it.Title, d)
		}
	}
	if lib.dups[findItem(t, lib, "Other").ID] != nil {
		t.Fatal("名字对不上的不应标")
	}
	if unzipKey("Maya_Disorder_1.00") != unzipKey("Maya Disorder v1.0") || unzipKey("abc") != "" {
		t.Fatal("unzipKey：版本号、符号不影响；太短的不比")
	}
}

func TestDupGroupsRespectBoothIdentity(t *testing.T) {
	item := func(id, booth string, names ...string) *Item {
		it := &Item{ID: id, Title: id, Kind: "folder", Dir: id, Base: id, Booth: booth}
		for _, name := range names {
			it.Files = append(it.Files, FileEntry{Name: name, Size: 100 << 10, Ext: "zip"})
		}
		return it
	}
	a := item("LoveTrack", "6261661", "LoveTrack_Manuka.zip", "shared-template.zip")
	b := item("TodayStandard", "5968321", "TodayStandard_MANUKA.zip", "shared-template.zip")
	bridgeA := item("unknown-a", "", "LoveTrack_Manuka.zip", "related.zip")
	bridgeB := item("unknown-b", "", "TodayStandard_MANUKA.zip", "related.zip")
	copyA := item("LoveTrack-v2", a.Booth, "LoveTrack-v2.zip")
	copyB := item("TodayStandard-v2", b.Booth, "TodayStandard-v2.zip")
	lib := newTestLibrary(t, t.TempDir())
	lib.install(&Index{Items: []*Item{a, b, bridgeA, bridgeB, copyA, copyB}})
	lib.buildDups()
	if len(lib.dupMembers) != 3 {
		t.Fatalf("预期两组已绑定和一组未绑定：%v", lib.dupMembers)
	}
	for _, pair := range [][2]*Item{{a, copyA}, {b, copyB}, {bridgeA, bridgeB}} {
		first, second := lib.dups[pair[0].ID], lib.dups[pair[1].ID]
		if first == nil || second == nil || first.group != second.group || first.Count != 2 {
			t.Fatalf("不同 BOOTH 号或未绑定桥接误归组：%v", lib.dupMembers)
		}
	}
	if lib.dups[a.ID].Kind != "booth" || lib.dups[b.ID].Kind != "booth" || lib.dups[bridgeA.ID].Kind != "file" {
		t.Fatal("判重依据应只使用实际合组的匹配")
	}
	lib.install(&Index{Items: []*Item{a, bridgeA, bridgeB, copyA}})
	lib.buildDups()
	if d := lib.dups[a.ID]; d == nil || d.Kind != "file" || d.Count != 4 {
		t.Fatalf("仅匹配一个 BOOTH 号的未绑定素材应参与判重：%+v", d)
	}
}

func TestUnzippedDupRejectsDifferentBooth(t *testing.T) {
	lib := newTestLibrary(t, t.TempDir())
	lib.install(&Index{Items: []*Item{
		{ID: "zip", Kind: "pair", Booth: "6261661", Files: []FileEntry{{Name: "Common Outfit.zip", Size: 200 << 10}}},
		{ID: "folder", Kind: "extracted", Booth: "5968321", Title: "Common Outfit", Size: 210 << 10},
	}})
	lib.buildDups()
	if len(lib.dupMembers) != 0 {
		t.Fatalf("不同 BOOTH 号不得按解压匹配合组：%v", lib.dupMembers)
	}
}
