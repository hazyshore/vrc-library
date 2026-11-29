package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func touch(t *testing.T, root string, names ...string) {
	t.Helper()
	for _, name := range names {
		full := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		content := []byte("x")
		if filepath.Ext(name) == ".txt" {
			content = []byte("BOOTH：https://booth.pm/ja/items/7819894\n密码：abc")
		}
		if err := os.WriteFile(full, content, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestScanRecognisesLibraryLayouts(t *testing.T) {
	root := t.TempDir()
	touch(t, root,
		// 顶层同名配对 + 说明
		"6904663 - Noir Temptation - Fullset.jpg", "6904663 - Noir Temptation - Fullset.zip",
		"RBS_Tokyo004.webp", "RBS_Tokyo004.zip", "RBS_Tokyo004.htm",
		"上传请放素材暂存库.txt",
		// 模型分类：同名配对与素材文件夹混放
		"Single/Airi/Pla4yg1rl_Airi.jpg", "Single/Airi/Pla4yg1rl_Airi.zip",
		"Single/Airi/衣服 Clothes/Bunny.jpg", "Single/Airi/衣服 Clothes/Bunny.rar",
		"Single/Airi/衣服 Clothes/Airi_Sweats_v.1.00/Airi_Sweats_v.1.00.jpg",
		"Single/Airi/衣服 Clothes/Airi_Sweats_v.1.00/Airi_Sweats_v.1.00.zip",
		"Single/Airi/衣服 Clothes/Airi_Sweats_v.1.00/Sweats_Materialpack_v.1.00.zip",
		"Single/Airi/衣服 Clothes/6100890 Gravity/6100890 Gravity.png",
		"Single/Airi/衣服 Clothes/6100890 Gravity/Airi_Gravity_Ver1.00.zip",
		"Single/Airi/衣服 Clothes/6100890 Gravity/Gravity_PSD_Ver1.00.zip",
		// RipperStore 多包：Booth 图 + 下载说明
		"未整理/FlowerHairpin/Booth-7819894-02.png", "未整理/FlowerHairpin/Booth-7819894-01.png",
		"未整理/FlowerHairpin/A.zip", "未整理/FlowerHairpin/B.7z", "未整理/FlowerHairpin/下载说明.txt",
		// 单包：图与包同名，说明加包名前缀
		"未整理/Tenshi/Tenshi to Akuma.zip", "未整理/Tenshi/Tenshi to Akuma.png", "未整理/Tenshi/Tenshi to Akuma-下载说明.txt",
		// 只有一个压缩包、没有图
		"饰品 Accessories/NoCover.unitypackage",
		// 只放了一件素材的分类文件夹、只有一组配对的模型文件夹
		"多模型适配衣服 FullSet/裤子/Denim Shorts.zip", "多模型适配衣服 FullSet/裤子/Denim Shorts.jpg",
		"单模型适配 Single/Manuka/Manuka base.zip", "单模型适配 Single/Manuka/Manuka base.png",
		"单模型适配 Single/💘 Travel Pillow Yoka 💘 by アバターショップ コトブキヤ/下载说明.txt",
		"单模型适配 Single/💘 Travel Pillow Yoka 💘 by アバターショップ コトブキヤ/a68fb615-7dc5-4c2c-8970-60f0a4fd11bb.png",
		"单模型适配 Single/💘 Travel Pillow Yoka 💘 by アバターショップ コトブキヤ/MUNIMARO_0.6.0.zip",
		"单模型适配 Single/💘 Travel Pillow Yoka 💘 by アバターショップ コトブキヤ/TabimakuraYoka_Assets_0.9.1_PSD-1.zip",
		"单模型适配 Single/💘 Travel Pillow Yoka 💘 by アバターショップ コトブキヤ/TabimakuraYoka_Assets_0.9.1.zip",
		"单模型适配 Single/💘 Travel Pillow Yoka 💘 by アバターショップ コトブキヤ/TabimakuraYoka_Avatar_0.9.1.zip",
		// 模型文件夹里散放两组同名配对（不是本体）：仍按分类逐个列出
		"单模型适配 Single/Rusk/Bikini.zip", "单模型适配 Single/Rusk/Bikini.png", "单模型适配 Single/Rusk/Hat.zip", "单模型适配 Single/Rusk/Hat.png",
		// 仅图片的文件夹
		"Matcap/a.png", "Matcap/b.png",
		// 隐藏目录跳过
		"@eaDir/x.zip", ".git/y.zip",
	)
	index := scanLibrary([]string{root}, nil, nil)
	byTitle := map[string]*Item{}
	for _, item := range index.Items {
		byTitle[item.Title] = item
	}
	expect := func(title, kind, dir, cover string, files int) *Item {
		t.Helper()
		item := byTitle[title]
		if item == nil {
			t.Fatalf("没找到 %q；全部：%v", title, keys(byTitle))
		}
		if item.Kind != kind || item.Dir != dir || item.Cover != cover || len(item.Files) != files {
			t.Fatalf("%q = kind %s dir %q cover %q files %d", title, item.Kind, item.Dir, item.Cover, len(item.Files))
		}
		return item
	}
	if got := expect("6904663 - Noir Temptation - Fullset", "pair", "", "6904663 - Noir Temptation - Fullset.jpg", 1).Booth; got != "6904663" {
		t.Fatalf("booth = %q", got)
	}
	if got := expect("RBS_Tokyo004", "pair", "", "RBS_Tokyo004.webp", 1).Notes; len(got) != 1 {
		t.Fatalf("notes = %v", got)
	}
	expect("Pla4yg1rl_Airi", "pair", "Single/Airi", "Pla4yg1rl_Airi.jpg", 1)
	expect("Bunny", "pair", "Single/Airi/衣服 Clothes", "Bunny.jpg", 1)
	expect("Airi_Sweats_v.1.00", "folder", "Single/Airi/衣服 Clothes", "Airi_Sweats_v.1.00.jpg", 2)
	expect("6100890 Gravity", "folder", "Single/Airi/衣服 Clothes", "6100890 Gravity.png", 2)
	flower := expect("FlowerHairpin", "folder", "未整理", "Booth-7819894-01.png", 2)
	if flower.Booth != "7819894" || len(flower.Images) != 2 {
		t.Fatalf("flower = %+v", flower)
	}
	tenshi := expect("Tenshi", "folder", "未整理", "Tenshi to Akuma.png", 1)
	if tenshi.Booth != "7819894" {
		t.Fatalf("单包说明里的 Booth 没读到：%+v", tenshi)
	}
	expect("Denim Shorts", "pair", "多模型适配衣服 FullSet/裤子", "Denim Shorts.jpg", 1)
	// 模型文件夹直接放本体（旅枕ヨカ：图片名与压缩包无关、多个 zip、下载说明）：整体算一个素材，仍归在该模型分类下
	expect("Manuka", "folder", "单模型适配 Single/Manuka", "Manuka base.png", 1)
	yoka := expect("💘 Travel Pillow Yoka 💘 by アバターショップ コトブキヤ", "folder", "单模型适配 Single/💘 Travel Pillow Yoka 💘 by アバターショップ コトブキヤ", "a68fb615-7dc5-4c2c-8970-60f0a4fd11bb.png", 4)
	if len(yoka.Notes) != 1 {
		t.Fatalf("下载说明应归到本体素材：%+v", yoka)
	}
	expect("Bikini", "pair", "单模型适配 Single/Rusk", "Bikini.png", 1)
	expect("NoCover", "pair", "饰品 Accessories", "", 1)
	expect("a", "image", "Matcap", "a.png", 0)
	if _, ok := byTitle["上传请放素材暂存库"]; ok {
		t.Fatal("单独的说明文件不应成为素材")
	}
	if _, ok := byTitle["x"]; ok {
		t.Fatal("隐藏目录应跳过")
	}
	tree := buildTree(index)
	if node := findNode(tree, "0/Single/Airi/衣服 Clothes"); node == nil || node.Count != 3 {
		t.Fatalf("树计数错误：%+v", node)
	}
	if node := findNode(tree, "0/Single/Airi/衣服 Clothes/Airi_Sweats_v.1.00"); node != nil {
		t.Fatal("素材文件夹不应出现在分类树里")
	}
}

func TestPairStem(t *testing.T) {
	cases := map[string]string{
		"X (1).zip":              "X",
		"X.part1.rar":            "X",
		"X.7z.001":               "X",
		"X-下载说明.txt":             "X",
		"Pack.tar.gz":            "Pack",
		"Ver 1.0.2.unitypackage": "Ver 1.0.2",
	}
	for in, want := range cases {
		if got := pairStem(in, filepath.Ext(in)); got != want {
			t.Errorf("pairStem(%q) = %q, want %q", in, got, want)
		}
	}
}

func keys(m map[string]*Item) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}

func TestBoothFromName(t *testing.T) {
	cases := map[string]string{
		"5200038 komino_ToeMotion - Realistic Toe collision for Vrchat_ToeMotion": "5200038",
		"6904663 - Noir Temptation - Fullset":                                     "6904663",
		"[5200038] ToeMotion":                                                     "5200038",
		"【7819894】Hairpin":                                                        "7819894",
		"Booth-7819894-01.png":                                                    "7819894",
		"ToeMotion_booth_5200038":                                                 "5200038",
		"ToeMotion (booth.pm/ja/items/5200038)":                                   "5200038",
		"RBS_Tokyo004-v1.0.1_20250511":                                            "",
		"20250511 新衣服":                                                            "",
		"Airi_Sweats_v.1.00":                                                      "",
		"2024 Summer Pack":                                                        "",
		"10アバター対応 Bikini":                                                         "",
	}
	for name, want := range cases {
		if got := boothFromName(name); got != want {
			t.Errorf("boothFromName(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestVRChatFilesAreAssets(t *testing.T) {
	root := t.TempDir()
	touch(t, root,
		"VRCA/Airi_Custom.vrca", "VRCA/Airi_Custom.png",
		"VRCA/NoPreview.vrca",
		// 模型下的资源种类文件夹只放了一个配对和一个无图文件：仍是分类
		"单模型适配 Single/Airi/H/H_Outfit.zip", "单模型适配 Single/Airi/H/H_Outfit.png", "单模型适配 Single/Airi/H/extra.unitypackage",
		"VRCW/Neros World/Neros World.vrcw", "VRCW/Neros World/Neros World.jpg", "VRCW/Neros World/下载说明.txt",
		"饰品 Accessories/Ribbon.unitypackage", "饰品 Accessories/Ribbon.png",
	)
	index := scanLibrary([]string{root}, nil, nil)
	byTitle := map[string]*Item{}
	for _, item := range index.Items {
		byTitle[item.Title] = item
	}
	check := func(title, kind, cover, ext string) {
		t.Helper()
		item := byTitle[title]
		if item == nil || item.Kind != kind || item.Cover != cover || len(item.Files) != 1 || item.Files[0].Ext != ext {
			t.Fatalf("%s = %+v；全部 %v", title, item, keys(byTitle))
		}
	}
	check("Airi_Custom", "pair", "Airi_Custom.png", "vrca")
	check("NoPreview", "pair", "", "vrca")
	check("Neros World", "folder", "Neros World.jpg", "vrcw")
	check("Ribbon", "pair", "Ribbon.png", "unitypackage")
	check("H_Outfit", "pair", "H_Outfit.png", "zip")
	check("extra", "pair", "", "unitypackage")
	if byTitle["Airi_Custom"].Size == 0 {
		t.Fatal("体积应计入")
	}
}

func TestTopicFolderWithNoteIsFolderItem(t *testing.T) {
	root := t.TempDir()
	touch(t, root,
		// 插件建的帖子文件夹：名称与包名无关，但有「包名-下载说明.txt」
		"VRCA/Shinano Kisekai (237____)/Shinano FT.unitypackage", "VRCA/Shinano Kisekai (237____)/Shinano FT.png", "VRCA/Shinano Kisekai (237____)/Shinano FT-下载说明.txt",
		"VRCA/Shinano BabyDoll (246____)/Shinano BabyDoll.unitypackage", "VRCA/Shinano BabyDoll (246____)/preview.png", "VRCA/Shinano BabyDoll (246____)/Shinano BabyDoll-下载说明.txt",
		// 没有说明、名字也无关：仍是只放了一件的分类
		"多模型适配衣服 FullSet/裤子/Denim Shorts.zip", "多模型适配衣服 FullSet/裤子/Denim Shorts.jpg",
	)
	index := scanLibrary([]string{root}, nil, nil)
	byTitle := map[string]*Item{}
	for _, item := range index.Items {
		byTitle[item.Kind+":"+item.Title] = item
	}
	for _, want := range []string{"folder:Shinano Kisekai (237____)", "folder:Shinano BabyDoll (246____)", "pair:Denim Shorts"} {
		if byTitle[want] == nil {
			t.Fatalf("缺少 %s；全部 %v", want, keys(byTitle))
		}
	}
	if it := byTitle["folder:Shinano Kisekai (237____)"]; it.Dir != "VRCA" || it.Cover != "Shinano FT.png" || len(it.Notes) != 1 {
		t.Fatalf("帖子文件夹 = %+v", it)
	}
}

func TestWatchAndEmptyCategories(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "FullSet/Loose.zip", "FullSet/Loose.png", "FullSet/泳装/Bikini.zip", "FullSet/泳装/Bikini.png")
	os.MkdirAll(filepath.Join(root, "FullSet", "羽绒服"), 0o755)
	os.MkdirAll(filepath.Join(root, "FullSet", "雨衣", "空的子分类"), 0o755)
	lib := newTestLibrary(t, root)
	for _, p := range []string{"0/FullSet/羽绒服", "0/FullSet/雨衣", "0/FullSet/雨衣/空的子分类"} {
		if node := findNode(lib.tree, p); node == nil || node.Count != 0 {
			t.Fatalf("空分类 %s 应出现在分类树里：%+v", p, node)
		}
	}
	if node := findNode(lib.tree, "0/FullSet"); node == nil || node.Count != 2 {
		t.Fatalf("FullSet 计数 = %+v", node)
	}
	if lib.changedOnDisk() {
		t.Fatal("刚扫描完不应有改动")
	}
	// 在文件管理里新建一个分类：父文件夹修改时间变化
	time.Sleep(20 * time.Millisecond)
	os.Mkdir(filepath.Join(root, "FullSet", "毛衣"), 0o755)
	os.Chtimes(filepath.Join(root, "FullSet"), time.Now(), time.Now().Add(time.Second))
	if !lib.changedOnDisk() {
		t.Fatal("新建分类后应发现改动")
	}
}

func TestSingleItemCategoryWithStemNote(t *testing.T) {
	root := t.TempDir()
	touch(t, root,
		// 只有一件的分类，BOOTH 补充写了「包名-下载说明.txt」：仍是分类
		"多模型适配衣服 FullSet/朋克/MintPunk.zip", "多模型适配衣服 FullSet/朋克/MintPunk.png", "多模型适配衣服 FullSet/朋克/MintPunk-下载说明.txt",
		"多模型适配衣服 FullSet/学院制服、JK风、水手服/Sailor.zip", "多模型适配衣服 FullSet/学院制服、JK风、水手服/Sailor.png", "多模型适配衣服 FullSet/学院制服、JK风、水手服/Sailor-下载说明.txt",
		// 插件的帖子文件夹：名字带数字或括号，仍是素材文件夹
		"VRCA/Shinano Kisekai (237____)/Shinano FT.unitypackage", "VRCA/Shinano Kisekai (237____)/Shinano FT.png", "VRCA/Shinano Kisekai (237____)/Shinano FT-下载说明.txt",
		"未整理/【GIFT】花園の休日/Garden.zip", "未整理/【GIFT】花園の休日/Garden.png", "未整理/【GIFT】花園の休日/Garden-下载说明.txt",
	)
	index := scanLibrary([]string{root}, nil, nil)
	byTitle := map[string]*Item{}
	for _, item := range index.Items {
		byTitle[item.Kind+":"+item.Title] = item
	}
	for _, want := range []string{"pair:MintPunk", "pair:Sailor", "folder:Shinano Kisekai (237____)", "folder:【GIFT】花園の休日"} {
		if byTitle[want] == nil {
			t.Fatalf("缺少 %s；全部 %v", want, keys(byTitle))
		}
	}
	if it := byTitle["pair:MintPunk"]; it.Dir != "多模型适配衣服 FullSet/朋克" {
		t.Fatalf("MintPunk 应留在「朋克」分类里：%+v", it)
	}
}

func TestSuffixedArchivePairsWithImage(t *testing.T) {
	root := t.TempDir()
	stem := "6612858👾ルーズゲーマー👾(↑→LooseGamer↓←)17アバター対応"
	touch(t, root, "衣装/"+stem+" 適配模型.zip", "衣装/"+stem+".jpg", "衣装/"+stem+".txt", "衣装/"+stem+" [BOOTH-02].jpg",
		"衣装/Coat.png", "衣装/Coat_v1.1.zip", "衣装/Other.zip")
	index := scanLibrary([]string{root}, nil, nil)
	var loose *Item
	titles := map[string]*Item{}
	for _, item := range index.Items {
		titles[item.Title] = item
		if item.Title == stem {
			loose = item
		}
	}
	if loose == nil || loose.Kind != "pair" || len(loose.Files) != 1 || len(loose.Images) != 2 || len(loose.Notes) != 1 {
		t.Fatalf("带后缀的压缩包应与同名图片、说明归为一个素材：%+v", titles)
	}
	if loose.Booth != "6612858" || loose.Cover != stem+".jpg" {
		t.Fatalf("商品号后跟 emoji 也应识别，封面取原图：booth=%q cover=%q", loose.Booth, loose.Cover)
	}
	if c := titles["Coat"]; c == nil || len(c.Files) != 1 {
		t.Fatalf("Coat_v1.1.zip 应配 Coat.png：%+v", titles)
	}
	if o := titles["Other"]; o == nil || len(o.Images) != 0 {
		t.Fatal("没有对应图片的压缩包保持独立")
	}
}
