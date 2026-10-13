package main

import "testing"

func TestAttachLooseImages(t *testing.T) {
	root := t.TempDir()
	touch(t, root,
		"泳装/Lovely Neco Bikini.jpg", "泳装/Lovely_Neco_Bikini.zip",
		"泳装/4007888 【49アバター対応】Re旧型スクール水着_Ver1.90 [BOOTH-02].jpg",
		"泳装/4007888 【49アバター対応】Re旧型スクール水着_Ver1.90-下载说明.txt",
		"泳装/4007888 【49アバター対応】Re旧型スクール水着_Ver1.90.jpg",
		"泳装/4007888 【49アバター対応】Re旧型スクール水着_Ver1.90.zip",
		"泳装/4007888 【49アバター対応】Re旧型スクール水着.png",
		"泳装/4007888 【49アバター対応】Re旧型スクール水着-下载说明.txt",
		// 名字被截短的图片
		"泳装/Zettai Yakanai Ful.jpg", "泳装/Zettai Yakanai Full.jpg", "泳装/Zettai Yakanai Full.zip",
		// 截短后对得上两个的不并
		"泳装/Summer Bikini Se.jpg", "泳装/Summer Bikini Set A.zip", "泳装/Summer Bikini Set B.zip",
		// 对不上的照旧单独显示
		"泳装/Other Swimsuit.jpg", "泳装/Different.zip",
	)
	lib := newTestLibrary(t, root)
	if len(lib.index.Items) != 8 {
		for _, it := range lib.index.Items {
			t.Logf("%q %s %v %v", it.Title, it.Kind, fileNames(it), it.Images)
		}
		t.Fatalf("应有 8 个素材，得到 %d", len(lib.index.Items))
	}
	neco := findItem(t, lib, "Lovely_Neco_Bikini")
	if neco.Kind != "pair" || neco.Cover != "Lovely Neco Bikini.jpg" {
		t.Fatalf("Lovely Neco Bikini 应配上图片：%+v", neco)
	}
	school := findItem(t, lib, "4007888 【49アバター対応】Re旧型スクール水着_Ver1.90")
	if len(school.Images) != 3 || len(school.Notes) != 2 {
		t.Fatalf("不带版本号的原图和说明应并进来：images=%v notes=%v", school.Images, school.Notes)
	}
	if zettai := findItem(t, lib, "Zettai Yakanai Full"); len(zettai.Images) != 2 {
		t.Fatalf("截短名字的图片应并进来：%v", zettai.Images)
	}
	if findItem(t, lib, "Summer Bikini Se").Kind != "image" {
		t.Fatal("对得上两个压缩包时不应并")
	}
	if findItem(t, lib, "Other Swimsuit").Kind != "image" {
		t.Fatal("对不上的图片应保持仅图片")
	}
}

func TestProductFolderUnderAvatar(t *testing.T) {
	root := t.TempDir()
	touch(t, root,
		"单模型适配 Single/Plum/Plum Makeup＆eyetexture＆body＆blendshape/Plum Makeup.zip",
		"单模型适配 Single/Plum/Plum Makeup＆eyetexture＆body＆blendshape/Booth-8607515-01.jpg",
		"单模型适配 Single/Plum/Plum Makeup＆eyetexture＆body＆blendshape/Booth-8607515-02.jpg",
		"单模型适配 Single/Plum/衣服 Clothes/Dress.zip", "单模型适配 Single/Plum/衣服 Clothes/Dress.jpg",
		"单模型适配 Single/Plum/衣服 Clothes/Coat.zip", "单模型适配 Single/Plum/衣服 Clothes/Other.jpg",
		"单模型适配 Single/Plum/Hair/A.zip", "单模型适配 Single/Plum/Hair/A.jpg",
	)
	lib := newTestLibrary(t, root)
	makeup := findItem(t, lib, "Plum Makeup＆eyetexture＆body＆blendshape")
	if makeup.Kind != "folder" || len(makeup.Images) != 2 {
		t.Fatalf("模型下的商品文件夹应合成一个素材：%+v", makeup)
	}
	lib.mu.RLock()
	cat, model := lib.itemCategory(makeup)
	lib.mu.RUnlock()
	if model != "Plum" || cat != "Plum Makeup＆eyetexture＆body＆blendshape" {
		t.Fatalf("归类不对：%s / %s", model, cat)
	}
	// 衣服 Clothes、Hair 仍是分类，里面逐个列出
	findItem(t, lib, "Dress")
	findItem(t, lib, "Coat")
	if findItem(t, lib, "A").Kind != "pair" {
		t.Fatal("Hair 是资源种类，里面的配对应照旧")
	}
}

func TestFixNames(t *testing.T) {
	root := t.TempDir()
	touch(t, root,
		// 图片名多出一截
		"A/(kikyo,maya.selestia)Cat under the moonlight.zip",
		"A/(kikyo,maya.selestia)Cat under the moonlightCat under the moonlight.png",
		"A/(kikyo,maya.selestia)Cat under the moonlightCat under the moonlight-下载说明.txt",
		// 图片名被截短，且压缩包已经有同名图
		"A/Zettai Yakanai Ful.jpg", "A/Zettai Yakanai Full.jpg", "A/Zettai Yakanai Full.zip",
		// 只差下划线的不改名
		"A/Lovely Neco Bikini.jpg", "A/Lovely_Neco_Bikini.zip",
	)
	lib := newTestLibrary(t, root)
	cat := findItem(t, lib, "(kikyo,maya.selestia)Cat under the moonlight")
	if len(cat.Images) != 1 || len(cat.Notes) != 1 || len(cat.Renames) != 2 {
		t.Fatalf("多出一截的图片和说明应并进来并可改名：%+v", cat)
	}
	zettai := findItem(t, lib, "Zettai Yakanai Full")
	if len(zettai.Renames) != 1 || zettai.Renames[0].To != "A/Zettai Yakanai Full (2).jpg" {
		t.Fatalf("同名已存在时应加 (2)：%+v", zettai.Renames)
	}
	if len(findItem(t, lib, "Lovely_Neco_Bikini").Renames) != 0 {
		t.Fatal("只差分隔符的不需要改名")
	}
	if n := lib.renameCount(); n != 2 {
		t.Fatalf("renameCount = %d", n)
	}
	batches, renamed, skipped, err := lib.fixNames(nil)
	if err != nil || renamed != 2 || skipped != 0 || len(batches) != 1 {
		t.Fatalf("fixNames: %v %d %d %d", err, renamed, skipped, len(batches))
	}
	for _, rel := range []string{"A/(kikyo,maya.selestia)Cat under the moonlight.png", "A/(kikyo,maya.selestia)Cat under the moonlight-下载说明.txt", "A/Zettai Yakanai Full (2).jpg"} {
		if !fileExists(root, rel) {
			t.Fatalf("改名后缺少 %s", rel)
		}
	}
	// 改名后重新扫描：仍是同一个素材，不再需要改名
	waitScan(lib)
	lib.install(scanLibrary([]string{root}, nil, nil))
	if z := findItem(t, lib, "Zettai Yakanai Full"); len(z.Images) != 2 || len(z.Renames) != 0 {
		t.Fatalf("改名后应正常配对：%+v", z)
	}
	if err := lib.undoMoveWith(batches[0].ID, false); err != nil {
		t.Fatal(err)
	}
	if !fileExists(root, "A/Zettai Yakanai Ful.jpg") || fileExists(root, "A/Zettai Yakanai Full (2).jpg") {
		t.Fatal("撤销后应改回原名")
	}
}
