package main

import (
	"strings"
	"testing"
)

func TestBuildSearchQueries(t *testing.T) {
	m := newMatcher([]string{"Kikyo", "Airi", "Rindo", "Kaguya", "Mizuki"}, "")
	for title, want := range map[string]string{
		"AK-105_VRChat_Prefab_Ver1.06":        "AK-105 Prefab",
		"Kipfel_1.0.3":                        "Kipfel",
		"goronnnyapunk_1_0":                   "goronnnyapunk",
		"Rosi_Matilda_v1.1":                   "Rosi Matilda",
		"foiv_Maya_Maya SimpleRoomWear(V1.0)": "foiv Maya Maya SimpleRoomWear",
		"WatchPack V2":                        "WatchPack",
		"Cute Dress_Kikyo":                    "Cute Dress",
		"Cute Dress for Airi":                 "Cute Dress",
		"Kaguya,Mizuki_Summer Hoodie":         "Summer Hoodie",
		"Airi Dress":                          "Airi Dress", // 单个开头的模型名可能就是商品名的一部分
		"【16アバター対応】Reverie 【3D衣装モデル】": "Reverie",
		"VRChat向け髪形 ふんわりサイドポニー":       "向け髪形 ふんわりサイドポニー",
	} {
		got := buildSearchQueries(title, m)
		if len(got) == 0 || got[0] != want {
			t.Errorf("%q：第一个搜索词得到 %q，期望 %q", title, got, want)
		}
	}

	// @店铺：先带店铺搜，再只搜商品名
	if got := buildSearchQueries("Hoodie_v2@NekoShop_1.2", m); strings.Join(got, "|") != "Hoodie NekoShop|Hoodie" {
		t.Errorf("@店铺：%q", got)
	}
	// 作者_商品名：第二个搜索词去掉前半的作者名，最后只搜作者名
	if got := buildSearchQueries("mochiyama_Winter Coat", m); strings.Join(got, "|") != "mochiyama Winter Coat|Winter Coat|mochiyama" {
		t.Errorf("作者前缀：%q", got)
	}
	// 驼峰词拆开；后半只是模型名的不单独搜
	sm := newMatcher([]string{"Shinano"}, "")
	if got := buildSearchQueries("RoomMe_Shinano", sm); strings.Join(got, "|") != "RoomMe|Room Me|Room Me Shinano" {
		t.Errorf("驼峰 + 模型名后缀：%q", got)
	}
	if got := buildSearchQueries("WishList_Cosmi_v1.0.0", m); got[len(got)-1] != "WishList" {
		t.Errorf("最后只搜店铺名：%q", got)
	}
	// 带数字的前缀是型号，不拆成作者
	if got := buildSearchQueries("AK-105_Prefab Rifle", m); len(got) != 1 {
		t.Errorf("型号前缀：%q", got)
	}
	// 材质包：最后再去掉后缀搜本体
	if got := buildSearchQueries("Summer Hoodie Material Pack", m); got[len(got)-1] != "Summer Hoodie" {
		t.Errorf("材质包：%q", got)
	}
	// 模型名本身不当作者
	if got := buildSearchQueries("Kikyo_Winter Coat", m); len(got) != 1 {
		t.Errorf("模型名前缀不当作者：%q", got)
	}
}

func TestFilenameBoothIDs(t *testing.T) {
	item := func(title string, files ...string) *Item {
		it := &Item{Title: title}
		for _, f := range files {
			ext := f[strings.LastIndex(f, "."):]
			it.Files = append(it.Files, FileEntry{Name: f, Ext: ext})
		}
		return it
	}
	for _, tc := range []struct {
		it   *Item
		want string
	}{
		{item("Hoodie", "booth_1234567_Hoodie.zip"), "1234567"},
		{item("Hoodie item 98765"), "98765"}, // 写明的允许短号
		{item("商品番号:4567890 Coat"), "4567890"},
		{item("Coat 5512345"), "5512345"},                    // 没写明的 6–8 位
		{item("Coat_20241212"), ""},                          // 日期
		{item("Coat_202412.zip"), ""},                        // 年月
		{item("Coat v1.123456"), ""},                         // 版本号后面的数字
		{item("Pack-20251108T173323Z-1-001"), ""},            // Google Drive 打包名
		{item("Coat12345678"), ""},                           // 和字母连着的不算
		{item("Coat", "Coat.png", "readme_7654321.txt"), ""}, // 只看压缩包
	} {
		if got := strings.Join(filenameBoothIDs(tc.it), ","); got != tc.want {
			t.Errorf("%q %v：得到 %q，期望 %q", tc.it.Title, tc.it.Files, got, tc.want)
		}
	}
}

// 翻商品页比封面时用 300px 缩略图；已经是缩略图的、别的站的不动
func TestSmallBoothImage(t *testing.T) {
	for in, want := range map[string]string{
		"https://booth.pximg.net/a/i/1/x_base_resized.jpg":                 "https://booth.pximg.net/c/300x300_a2_g5/a/i/1/x_base_resized.jpg",
		"https://booth.pximg.net/c/300x300_a2_g5/a/i/1/x_base_resized.jpg": "https://booth.pximg.net/c/300x300_a2_g5/a/i/1/x_base_resized.jpg",
		"https://example.com/x.jpg":                                        "https://example.com/x.jpg",
	} {
		if got := smallBoothImage(in); got != want {
			t.Errorf("%s → %s，期望 %s", in, got, want)
		}
	}
}
