package main

import (
	"encoding/json"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

// 规范标签：BOOTH 原始标签（日文 / 英文、平假名片假名）对应到中文规范标签并分组；标题关键词也认；
// 模型名、泛用词不进「其他」；按规范标签筛选素材
func TestCanonTags(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "A/Maid.zip", "A/Maid.png", "A/Neko.zip", "A/Neko.png", "A/Plain.zip", "A/【マヌカ対応】ビキニ.zip",
		"A/R1.zip", "A/R2.zip", "A/R3.zip")
	lib := newTestLibrary(t, root)
	set := func(title, booth string, info *boothInfo) {
		findItem(t, lib, title).Booth = booth
		info.Status = "ok"
		lib.boothCache[booth] = info
	}
	set("Maid", "1", &boothInfo{Tags: []string{"メイド", "ホワイト", "VRChat", "マヌカ", "かわいい"}, Desc: "lilToon対応・PhysBone設定済み", Shop: "ShopA"})
	set("Neko", "2", &boothInfo{Tags: []string{"ねこみみ", "white", "3D衣装"}})
	for i, title := range []string{"R1", "R2", "R3"} {
		tags := []string{"謎タグ", "ソルト", "ちゆ", "Haruka", "ピンク♡プリン", "アドコレ", "ブイアールチャット", "ゼーレ", "ミレド", "舞夜專用", "Manukaeyes"}
		if i == 0 {
			tags = append(tags, "もちふぃった〜", "MochiFitter", "NDMF")
		}
		set(title, "9"+string(rune('0'+i)), &boothInfo{Tags: tags})
	}
	lib.avatarNames = []string{"Manuka", "Maya"}
	lib.settings.Aliases = "Manuka|マヌカ"
	lib.buildTagIndex()

	var data struct {
		Groups []tagGroupStat `json:"groups"`
	}
	w := httptest.NewRecorder()
	lib.routes().ServeHTTP(w, httptest.NewRequest("GET", "/api/tags", nil))
	if err := json.Unmarshal(w.Body.Bytes(), &data); err != nil {
		t.Fatal(err)
	}
	count := map[string]int{}
	for _, g := range data.Groups {
		for _, s := range g.Tags {
			count[s.Key] = s.Count
		}
	}
	want := map[string]int{"颜色/白": 2, "风格/女仆": 1, "风格/可爱": 1, "外观/猫耳": 1, "功能/lilToon": 1, "功能/PhysBone": 1, "功能/Mochi Fitter": 1, "服装/比基尼": 1, "其他/謎タグ": 3}
	for k, n := range want {
		if count[k] != n {
			t.Errorf("%s 应有 %d 个，得到 %d（全部：%v）", k, n, count[k], count)
		}
	}
	for k := range count {
		if strings.Contains(k, "マヌカ") || strings.Contains(strings.ToLower(k), "vrchat") || strings.Contains(k, "3D衣装") {
			t.Errorf("模型名和泛用词不应成为标签：%s", k)
		}
	}
	for _, tag := range []string{"ソルト", "ちゆ", "Haruka", "ピンク♡プリン", "アドコレ", "ブイアールチャット", "もちふぃった〜", "ゼーレ", "ミレド", "舞夜專用", "Manukaeyes"} {
		if count["其他/"+tag] != 0 {
			t.Errorf("%s 不应留在其他标签里", tag)
		}
	}
	if data.Groups[0].Name != "风格" || data.Groups[len(data.Groups)-1].Name != "其他" {
		t.Errorf("分组顺序：风格在前、其他在最后：%v", data.Groups)
	}

	w = httptest.NewRecorder()
	lib.routes().ServeHTTP(w, httptest.NewRequest("GET", "/api/items?ctag="+strings.ReplaceAll("颜色/白", "/", "%2F"), nil))
	var items struct {
		Total int `json:"total"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &items)
	if items.Total != 2 {
		t.Fatalf("按规范标签筛选应有 2 个：%s", w.Body.String())
	}

	// 叠加：白 + 猫耳 只剩 Neko；只选白时，常一起出现的标签里有猫耳、女仆，没有白自己
	get := func(q string) (total int, f tagFacets) {
		w := httptest.NewRecorder()
		lib.routes().ServeHTTP(w, httptest.NewRequest("GET", "/api/items?"+q, nil))
		var body struct {
			Total  int       `json:"total"`
			Facets tagFacets `json:"facets"`
		}
		_ = json.Unmarshal(w.Body.Bytes(), &body)
		return body.Total, body.Facets
	}
	if n, _ := get("ctag=功能%2FMochi+Fitter"); n != 1 {
		t.Errorf("两个 Mochi Fitter 写法应只算一个素材，得到 %d", n)
	}
	if n, _ := get("ctag=其他%2FNDMF"); n != 1 {
		t.Errorf("旧的原始标签筛选 NDMF 应找到原始素材，得到 %d", n)
	}
	if n, _ := get("ctag=%E9%A2%9C%E8%89%B2%2F%E7%99%BD&ctag=%E5%A4%96%E8%A7%82%2F%E7%8C%AB%E8%80%B3"); n != 1 {
		t.Errorf("白 + 猫耳 应只有 1 个，得到 %d", n)
	}
	_, f := get("ctag=%E9%A2%9C%E8%89%B2%2F%E7%99%BD")
	paired := map[string]int{}
	for _, p := range f.Paired {
		paired[p.Key] = p.Count
	}
	if paired["外观/猫耳"] != 1 || paired["风格/女仆"] != 1 || paired["颜色/白"] != 0 {
		t.Errorf("常一起出现的标签不对：%v", f.Paired)
	}

	// 搜索也认中文标签名和 BOOTH 原始标签
	if n, _ := get("q=%E7%8C%AB%E8%80%B3"); n != 1 { // 猫耳
		t.Errorf("搜「猫耳」应找到 Neko，得到 %d", n)
	}
	if n, _ := get("q=%E3%83%A1%E3%82%A4%E3%83%89"); n != 1 { // メイド
		t.Errorf("搜原始标签「メイド」应找到 Maid，得到 %d", n)
	}

	// 随机排序：同一个 seed 顺序固定
	order := func(seed string) string {
		w := httptest.NewRecorder()
		lib.routes().ServeHTTP(w, httptest.NewRequest("GET", "/api/items?sort=random&seed="+seed, nil))
		var body struct {
			Items []struct {
				ID string `json:"id"`
			} `json:"items"`
		}
		_ = json.Unmarshal(w.Body.Bytes(), &body)
		var ids []string
		for _, it := range body.Items {
			ids = append(ids, it.ID)
		}
		return strings.Join(ids, ",")
	}
	if a, b := order("7"), order("7"); a != b || a == "" {
		t.Errorf("同一个 seed 顺序应固定：%s / %s", a, b)
	}

	// 店铺栏
	w = httptest.NewRecorder()
	lib.routes().ServeHTTP(w, httptest.NewRequest("GET", "/api/shops", nil))
	var shops struct {
		Shops []shopStat `json:"shops"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &shops)
	if len(shops.Shops) != 1 || shops.Shops[0].Name != "ShopA" || shops.Shops[0].Count != 1 {
		t.Errorf("店铺栏不对：%s", w.Body.String())
	}

	// 模型素材表：没设「我的模型」时取素材最多的模型
	lib.mu.Lock()
	lib.avatarsByID = map[string][]AvatarRef{findItem(t, lib, "Maid").ID: {{Name: "Manuka"}}, findItem(t, lib, "Neko").ID: {{Name: "Manuka"}}}
	lib.avatarCounts = map[string]int{"Manuka": 2}
	lib.mu.Unlock()
	w = httptest.NewRecorder()
	lib.routes().ServeHTTP(w, httptest.NewRequest("GET", "/api/gap", nil))
	var gap struct {
		Avatars []gapRow     `json:"avatars"`
		Cats    []facetCount `json:"cats"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &gap)
	if len(gap.Avatars) != 1 || gap.Avatars[0].Name != "Manuka" || gap.Avatars[0].Total != 2 || len(gap.Cats) != 1 || gap.Avatars[0].Cells[gap.Cats[0].Name] != 2 {
		t.Errorf("模型素材表不对：%s", w.Body.String())
	}
}

func TestCanonTagsGroupCommonBoothSpellings(t *testing.T) {
	for tag, want := range map[string]string{
		"アイテクスチャー": "素材/眼睛贴图", "Eyes Set": "素材/眼睛贴图", "SkinTexture": "素材/皮肤贴图",
		"メイクアップテクスチャ": "素材/妆容贴图", "３Ｄテクスチャ": "素材/贴图材质", "Student": "风格/学院", "私服": "风格/日常",
		"上着": "服装/夹克外套", "Garter Belt": "服装/吊带袜", "pajama": "服装/睡衣", "Glove": "服装/手套", "ジーパン": "服装/牛仔",
		"ジッパー": "服装/拉链", "バニー服": "服装/兔女郎装", "けも耳": "外观/兽耳", "Twin tail": "外观/双马尾", "Horn": "外观/角", "入れ墨": "外观/纹身",
		"もちふぃった〜": "功能/Mochi Fitter", "FacialTracking": "功能/面部追踪", "EyeTracking": "功能/眼动追踪", "UnityEditor拡張": "功能/Unity 编辑器扩展",
		"fbx形式": "功能/含 FBX", "fbxモデル": "功能/含 FBX", "Prefab": "功能/含 Prefab", "表情改変": "功能/表情", "SDK3": "平台/VRChat SDK3",
		"兎": "主题/兔", "wolf": "主题/狼", "牛": "主题/牛", "おばけ": "主题/幽灵", "部屋": "主题/房间", "家": "主题/住宅",
		"NDMF": "功能/NDMF", "VRCFury": "功能/VRCFury", "BlendShare": "功能/BlendShare", "Contact": "功能/接触检测", "表情差分": "功能/表情",
		"SchoolUniform": "服装/校服", "HighHeels": "服装/高跟鞋", "半袖": "服装/短袖", "花柄": "服装/花卉图案", "Cheongsam": "服装/旗袍",
		"animAtions": "素材/动作动画", "Skybox": "素材/天空盒", "撮影": "主题/摄影", "雨の日": "主题/雨", "HalfUp": "外观/半扎发",
	} {
		raw := map[string]map[string]bool{}
		keys, others := itemCanonTags(&Item{}, &boothInfo{Tags: []string{tag}}, nil, raw)
		if !slices.Equal(keys, []string{want}) || len(others) != 0 || !raw[want][tag] {
			t.Errorf("%q 应归到 %s 并保留原始写法，得到 %v，其他 %v，原词 %v", tag, want, keys, others, raw)
		}
	}
	ambiguous := []string{"short", "Band", "Swim", "塩", "レイ"}
	if keys, others := itemCanonTags(&Item{}, &boothInfo{Tags: ambiguous}, nil, nil); len(keys) != 0 || !slices.Equal(others, ambiguous) {
		t.Errorf("多义标签应留在其他：归类 %v，其他 %v", keys, others)
	}
}

// 模型名的各种写法、韩文模型名不当标签；普通标签不受影响
func TestAvatarTagWords(t *testing.T) {
	words := map[string]bool{}
	for _, n := range []string{"Manuka", "マヌカ", "しなの", "Lime", "ライム", "瑞希", "rurune", "森羅", "shinra"} {
		words[foldText(n)] = true
	}
	for _, raw := range []string{"マヌカ用", "Manuka専用", "しなのちゃん", "Limeちゃん専用", "Lime -ライム-", "瑞希{/}rurune用", "Shinra (森羅)", "MANUKA3D", "マヌカ向け"} {
		if !isAvatarTag(foldText(raw), words) {
			t.Errorf("%s 应算模型名", raw)
		}
	}
	for _, raw := range []string{"ニット", "夏用", "ショートヘア", "ねこみみ"} {
		if isAvatarTag(foldText(raw), words) {
			t.Errorf("%s 不应算模型名", raw)
		}
	}
	if !isHangul("마누카") || isHangul("マヌカ") {
		t.Error("韩文判断不对")
	}
}
