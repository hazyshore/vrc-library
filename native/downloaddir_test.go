package main

import (
	"strings"
	"testing"
)

// 下载前预选分类：单模型专用 → 模型下的资源种类；多模型 / 其他 → 按分类名关键词；认不出 → 不推荐
func TestSuggestDownloadDir(t *testing.T) {
	root := t.TempDir()
	touch(t, root,
		"单模型适配 Single/Kumaly/贴图/a.zip", "单模型适配 Single/Kumaly/衣服/b.zip", "单模型适配 Single/Kumaly/c.zip",
		"单模型适配 Single/Airi/贴图/d.zip",
		"多模型适配衣服 FullSet/泳装/e.zip", "多模型适配衣服 FullSet/女仆/f.zip",
		"饰品 Accessories/g.zip", "未整理/h.zip")
	lib := newTestLibrary(t, root)
	if lib.singleDir == "" {
		t.Fatal("测试库应识别出单模型适配")
	}
	cases := []struct {
		title, category, want string
		tags                  []string
	}{
		{"【3日間無料】くまmakeup【クマリ専用】", "3Dテクスチャ", "0/单模型适配 Single/Kumaly/贴图", []string{"VRChat", "3Dテクスチャ"}},
		{"Kumaly専用 ニットワンピ", "3D衣装", "0/单模型适配 Single/Kumaly/衣服", nil},
		{"【無料】水着【3Avatars】", "3D衣装", "0/多模型适配衣服 FullSet/泳装", nil},
		{"【10アバター対応】クマリ メイド服", "3D衣装", "0/多模型适配衣服 FullSet/女仆", nil}, // 多模型：不进单模型
		{"Kumaly 専用ポーズ", "", "0/单模型适配 Single/Kumaly", nil},                    // 认出模型、认不出种类：模型文件夹
		{"Random Gadget", "", "", nil},
	}
	for _, c := range cases {
		got := lib.suggestDownloadDir(c.title, c.tags, c.category)
		path := ""
		if got != nil {
			path = got.Path
		}
		if path != c.want {
			t.Errorf("%s：推荐 %q，期望 %q（%+v）", c.title, path, c.want, got)
		}
	}
}

// 用户反馈：美甲贴图被选进了很深的「…贴图和材质…」文件夹（只因商品名里有テクスチャ）。
// 现在先看库里相似的素材放在哪：美甲都在「饰品 / 美甲 Nail」，新的美甲也去那里。
func TestSuggestDownloadDirFollowsSimilarItems(t *testing.T) {
	root := t.TempDir()
	touch(t, root,
		"饰品 Accessories/美甲 Nail/Halloween Nail ネイルチップ.zip",
		"饰品 Accessories/美甲 Nail/Simple Gel Nail ジェルネイル.zip",
		"饰品 Accessories/美甲 Nail/Magnet Nail マグネットネイル.zip",
		"饰品 Accessories/发卡、头饰/Ribbon Hairpin ヘアピン.zip",
		"Unity素材/U3D材质/游戏环境反射和照明天空贴图和材质Unity游戏素材资源/游戏环境反射和照明天空贴图和材质Unity游戏素材资源/Sky Box Texture Pack.zip",
		"Unity素材/U3D材质/游戏环境反射和照明天空贴图和材质Unity游戏素材资源/游戏环境反射和照明天空贴图和材质Unity游戏素材资源/Water Shader Texture.zip",
		"未整理/Another Gel Nail ネイル.zip")
	lib := newTestLibrary(t, root)
	lib.buildSuggestions()
	got := lib.suggestDownloadDir("【無料/Freeあり】なんとなくハロウィンネイル【シンプルジェルネイル -Simple Gel Nail-用テクスチャ】",
		[]string{"VRChat", "ネイル", "テクスチャ"}, "3Dテクスチャ")
	if got == nil || got.Path != "0/饰品 Accessories/美甲 Nail" {
		t.Fatalf("应跟着相似的美甲素材放进「美甲 Nail」：%+v", got)
	}
	if len(got.Why) == 0 || !strings.Contains(got.Why[0], "相似") {
		t.Fatalf("应说明是按相似素材选的：%+v", got.Why)
	}
	// 发卡和库里的发卡素材相似，去「发卡、头饰」
	if got := lib.suggestDownloadDir("Ribbon ヘアピン セット", nil, ""); got == nil || got.Path != "0/饰品 Accessories/发卡、头饰" {
		t.Fatalf("发卡：%+v", got)
	}
}
