package main

import (
	"os"
	"path/filepath"
	"testing"
)

func mergedScan(t *testing.T, root string, modes map[string]string) map[string]*Item {
	t.Helper()
	index := scanLibrary([]string{root}, nil, nil, scanOptions{MergeFolders: true, FolderModes: modes})
	byTitle := map[string]*Item{}
	for _, item := range index.Items {
		byTitle[item.Kind+":"+item.Title] = item
	}
	return byTitle
}

func countKind(items map[string]*Item, kind string) int {
	n := 0
	for _, it := range items {
		if it.Kind == kind {
			n++
		}
	}
	return n
}

func TestMergeExtractedProductFolder(t *testing.T) {
	root := t.TempDir()
	base := "单模型适配 Single/Kipfel/衣服 Clothes/4897805 Fluffy long hair/MofuMofuLong/MofuMofuLong/"
	touch(t, root,
		base+"Texture/PNG/shinra.png", base+"Texture/PNG/weil.png", base+"Texture/UV/hair_UV.png", base+"Texture/MASK/AlphaMask.png",
		base+"FBX/MofuMofuLong.fbx", base+"Prefab/MofuMofuLong_Kipfel.prefab", base+"Prefab/MofuMofuLong_Kipfel.prefab.meta",
		// 同一分类里还有普通的同名配对，不能被吞掉
		"单模型适配 Single/Kipfel/衣服 Clothes/Bikini.zip", "单模型适配 Single/Kipfel/衣服 Clothes/Bikini.png",
		// 模型文件夹（分类）
		"单模型适配 Single/Kipfel/Kipfel base.zip", "单模型适配 Single/Kipfel/Kipfel base.png",
	)
	items := mergedScan(t, root, nil)
	// 不带商品号的外层只是过道：商品根落到里面那层
	product := items["extracted:4897805 Fluffy long hair"]
	if product == nil {
		t.Fatalf("没有识别出解压商品：%v", keys(items))
	}
	if product.Dir != "单模型适配 Single/Kipfel/衣服 Clothes" || product.Booth != "4897805" || product.Count != 7 {
		t.Fatalf("product = %+v", product)
	}
	if product.Cover != "" || len(product.Images) != 0 {
		t.Fatalf("贴图不应做封面：cover=%q images=%v", product.Cover, product.Images)
	}
	if len(product.Files) != 2 || product.Files[0].Name != "MofuMofuLong/MofuMofuLong/FBX/MofuMofuLong.fbx" {
		t.Fatalf("files = %+v", product.Files)
	}
	if n := countKind(items, "image"); n != 0 {
		t.Fatalf("贴图不应再成为「仅图片」素材，得到 %d 个", n)
	}
	if items["pair:Bikini"] == nil {
		t.Fatal("同分类里的普通配对不能被合并")
	}
}

func TestMergeContainerAndProductBoundaries(t *testing.T) {
	root := t.TempDir()
	touch(t, root,
		// 睡衣分类：一个解压商品 + 一个普通配对 → 睡衣是分类
		"FullSet/睡衣/Night Wear/Texture/a.png", "FullSet/睡衣/Night Wear/Night Wear.prefab", "FullSet/睡衣/Night Wear/preview.png",
		"FullSet/睡衣/Pajama.zip", "FullSet/睡衣/Pajama.png",
		// 一个商品里有两个 unitypackage 加 Texture 文件夹 → 仍是一个商品
		"FullSet/朋克/MintPunk/MintPunk_Airi.unitypackage", "FullSet/朋克/MintPunk/MintPunk_Shinano.unitypackage", "FullSet/朋克/MintPunk/Texture/b.png",
		"FullSet/朋克/MintPunk/MintPunk.png",
		// 图片素材包：有下载说明 → 整体；Matcap 没有 → 仍逐张
		"饰品 Accessories/Lovable Eye Texture/下载说明.txt", "饰品 Accessories/Lovable Eye Texture/For_Airi/eye1.png", "饰品 Accessories/Lovable Eye Texture/For_Shinano/eye2.png",
		"Matcap/m1.png", "Matcap/m2.png",
		// 旧规则的素材文件夹不受影响
		"FullSet/运动/Airi_Sweats/Airi_Sweats.zip", "FullSet/运动/Airi_Sweats/Airi_Sweats.jpg",
	)
	items := mergedScan(t, root, nil)
	night := items["extracted:Night Wear"]
	if night == nil || night.Dir != "FullSet/睡衣" || night.Cover != "preview.png" {
		t.Fatalf("Night Wear = %+v；全部 %v", night, keys(items))
	}
	if items["pair:Pajama"] == nil {
		t.Fatal("睡衣里的配对应保留")
	}
	mint := items["extracted:MintPunk"]
	if mint == nil || len(mint.Files) != 2 || mint.Cover != "MintPunk.png" {
		t.Fatalf("MintPunk = %+v", mint)
	}
	pack := items["pack:Lovable Eye Texture"]
	if pack == nil || len(pack.Images) != 2 || pack.Images[0] != "For_Airi/eye1.png" {
		t.Fatalf("图片素材包 = %+v", pack)
	}
	if items["image:m1"] == nil || items["image:m2"] == nil {
		t.Fatal("Matcap 里的图应仍是独立素材")
	}
	if items["folder:Airi_Sweats"] == nil {
		t.Fatal("旧规则的素材文件夹应保留")
	}
}

func TestMergeAvatarBodyAndOverrides(t *testing.T) {
	root := t.TempDir()
	touch(t, root,
		"单模型适配 Single/Yoka/Assets/Yoka.prefab", "单模型适配 Single/Yoka/Assets/Texture/body.png", "单模型适配 Single/Yoka/preview.png",
		"贴图 Texture/Eyes Pack/a.png", "贴图 Texture/Eyes Pack/b.png",
		"FullSet/Thing/Texture/c.png", "FullSet/Thing/Thing.prefab",
	)
	items := mergedScan(t, root, map[string]string{
		"0/贴图 Texture/Eyes Pack": "item",
		"0/FullSet/Thing":        "category",
	})
	yoka := items["extracted:Yoka 本体（解压）"]
	if yoka == nil || yoka.Dir != "单模型适配 Single/Yoka" || len(yoka.Parts) != 1 || yoka.Count != 2 {
		t.Fatalf("模型本体 = %+v；全部 %v", yoka, keys(items))
	}
	if items["image:preview"] == nil {
		t.Fatal("模型文件夹本层的图不属于散放工程文件，应照常显示")
	}
	if pack := items["pack:Eyes Pack"]; pack == nil || len(pack.Images) != 2 {
		t.Fatalf("手动指定整体的图片文件夹 = %+v", pack)
	}
	if items["extracted:Thing"] != nil {
		t.Fatal("手动指定为分类的文件夹不应合并")
	}
}

func TestPreviewComparesRules(t *testing.T) {
	root := t.TempDir()
	// Unnumbered products still use the opt-in unpacked-folder preview. An explicit
	// BOOTH directory is now a product boundary in both modes.
	base := "FullSet/Hair/Fluffy/"
	touch(t, root, base+"Texture/a.png", base+"Texture/b.png", base+"Texture/c.png", base+"x.fbx", "Matcap/m.png")
	index := scanLibrary([]string{root}, nil, nil)
	p := index.Preview
	if p == nil || p.Extracted != 1 || p.MergedItems != 3 || p.ImagesBefore != 4 || p.ImagesAfter != 1 || len(p.Samples) != 1 || p.Samples[0].Merged != 3 {
		t.Fatalf("preview = %+v", p)
	}
	if len(index.Items) != 4 {
		t.Fatalf("未启用新规则时应仍按旧规则显示：%d", len(index.Items))
	}
}

func TestResolveFileRejectsTraversal(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "P", "Texture"), 0o755)
	os.WriteFile(filepath.Join(dir, "P", "Texture", "a.png"), []byte("x"), 0o644)
	item := &Item{ID: "x", Kind: "pack", Base: "P", Images: []string{"Texture/a.png", "../secret.png", "Texture/../../secret.png"}}
	lib := &library{roots: []string{dir}, byID: map[string]*Item{"x": item}}
	if file, _, ok := lib.resolveFile("x", "Texture/a.png"); !ok || file != filepath.Join(dir, "P", "Texture", "a.png") {
		t.Fatalf("子路径应允许：%v %v", file, ok)
	}
	for _, bad := range []string{"../secret.png", "Texture/../../secret.png", "/etc/passwd", "Texture\a.png"} {
		if _, _, ok := lib.resolveFile("x", bad); ok {
			t.Fatalf("%q 不应允许", bad)
		}
	}
}

func TestMergeWrapperWithoutBoothID(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "FullSet/Hair/Fluffy long hair/MofuMofuLong/Texture/a.png", "FullSet/Hair/Fluffy long hair/MofuMofuLong/x.fbx")
	items := mergedScan(t, root, nil)
	if it := items["extracted:MofuMofuLong"]; it == nil || it.Dir != "FullSet/Hair/Fluffy long hair" {
		t.Fatalf("外层没有任何文件时商品根落到里层：%v", keys(items))
	}
}

func TestAvatarFolderNeverMergedWhole(t *testing.T) {
	root := t.TempDir()
	touch(t, root,
		"单模型适配 Single/Selestia/衣服 Clothes/Bikini.zip", "单模型适配 Single/Selestia/衣服 Clothes/Bikini.png",
		"单模型适配 Single/Selestia/衣服 Clothes/Coat.zip", "单模型适配 Single/Selestia/衣服 Clothes/Coat.png",
		"单模型适配 Single/Selestia/发型 Hair/Bob/Bob.zip", "单模型适配 Single/Selestia/发型 Hair/Bob/Bob.png",
		// 模型本体直接解压进了模型文件夹
		"单模型适配 Single/Selestia/Selestia.fbx", "单模型适配 Single/Selestia/Texture/body.png", "单模型适配 Single/Selestia/Texture/face.png",
		// 资源种类文件夹里也散放了内部文件夹
		"单模型适配 Single/Selestia/贴图 Texture/Materials/x.mat", "单模型适配 Single/Selestia/贴图 Texture/Eye.zip", "单模型适配 Single/Selestia/贴图 Texture/Eye.png",
	)
	index := scanLibrary([]string{root}, nil, nil, scanOptions{MergeFolders: true})
	byTitle := map[string]*Item{}
	for _, item := range index.Items {
		byTitle[item.Kind+":"+item.Title] = item
	}
	for _, want := range []string{"pair:Bikini", "pair:Coat", "folder:Bob", "pair:Eye", "extracted:Selestia 本体（解压）", "extracted:贴图 Texture · 散放的工程文件"} {
		if byTitle[want] == nil {
			t.Fatalf("缺少 %s；全部 %v", want, keys(byTitle))
		}
	}
	if byTitle["image:body"] != nil || byTitle["image:face"] != nil {
		t.Fatal("模型文件夹里 Texture 的贴图应收进本体，不单独显示")
	}
	if len(index.Items) != 6 {
		t.Fatalf("素材数 = %d：%v", len(index.Items), keys(byTitle))
	}
	p := index.Preview
	for _, s := range p.Samples {
		if s.Merged > 2 {
			t.Fatalf("预览不应把整个模型文件夹算成合并：%+v", s)
		}
	}
}

func TestTypeSubcategoryNeverMerged(t *testing.T) {
	root := t.TempDir()
	touch(t, root,
		// 连衣裙：多组同名配对 + 一份说明 + 一个散放的 Texture 文件夹
		"多模型适配衣服 FullSet/连衣裙/A.zip", "多模型适配衣服 FullSet/连衣裙/A.png",
		"多模型适配衣服 FullSet/连衣裙/B.zip", "多模型适配衣服 FullSet/连衣裙/B.png",
		"多模型适配衣服 FullSet/连衣裙/上传说明.txt", "多模型适配衣服 FullSet/连衣裙/Texture/stray.png",
		// 外套：只有商品文件夹，没有散放的配对，但有一份说明
		"多模型适配衣服 FullSet/外套/Coat1/Coat1.zip", "多模型适配衣服 FullSet/外套/Coat1/Coat1.png",
		"多模型适配衣服 FullSet/外套/Coat2/Coat2.zip", "多模型适配衣服 FullSet/外套/Coat2/Coat2.png",
		"多模型适配衣服 FullSet/外套/Coat3/Texture/c.png", "多模型适配衣服 FullSet/外套/Coat3/Coat3.prefab",
		"多模型适配衣服 FullSet/外套/说明.txt",
	)
	items := mergedScan(t, root, nil)
	for _, want := range []string{"pair:A", "pair:B", "extracted:连衣裙 · 散放的工程文件", "folder:Coat1", "folder:Coat2", "extracted:Coat3"} {
		if items[want] == nil {
			t.Fatalf("缺少 %s；全部 %v", want, keys(items))
		}
	}
	if items["extracted:连衣裙"] != nil || items["extracted:外套"] != nil || items["pack:外套"] != nil {
		t.Fatalf("类型分类不应整体合并：%v", keys(items))
	}
}

func TestTwoIndependentProductsMakeCategory(t *testing.T) {
	root := t.TempDir()
	touch(t, root,
		"FullSet/礼服/说明.txt",
		"FullSet/礼服/6100890 Gravity/Texture/a.png", "FullSet/礼服/6100890 Gravity/Gravity.prefab",
		"FullSet/礼服/Rose Dress/下载说明.txt", "FullSet/礼服/Rose Dress/Texture/b.png", "FullSet/礼服/Rose Dress/Rose.fbx",
		// 图片：两个独立的眼睛贴图包放在同一个带说明的分类里
		"贴图/眼睛/说明.txt", "贴图/眼睛/5200038 Eye A/a.png", "贴图/眼睛/Eye B/下载说明.txt", "贴图/眼睛/Eye B/b.png",
	)
	items := mergedScan(t, root, nil)
	for _, want := range []string{"extracted:6100890 Gravity", "extracted:Rose Dress", "pack:5200038 Eye A", "pack:Eye B"} {
		if items[want] == nil {
			t.Fatalf("缺少 %s；全部 %v", want, keys(items))
		}
	}
}
