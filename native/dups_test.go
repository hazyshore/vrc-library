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
	want := map[string]string{"Maid": "file", "1234567_Coat v1": "booth", "1234567_Coat v2": "booth", "7777777_Skirt": "booth", "7777777_Skirt v2": "booth", "【汎用プリセット】アニメ調影強化マテリアル": "booth", "【GIFT】_【Full Pack】【汎用プリセット】アニメ調影強化マテリアル": "booth"}
	if len(kinds) != len(want) {
		t.Fatalf("重复标记不对：%v", kinds)
	}
	for title, kind := range want {
		if kinds[title] != kind {
			t.Fatalf("%s 应为 %s：%v", title, kind, kinds)
		}
	}
}
