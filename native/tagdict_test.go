package main

import (
	"encoding/json"
	"net/http/httptest"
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
	set("Maid", "1", &boothInfo{Tags: []string{"メイド", "ホワイト", "VRChat", "マヌカ", "かわいい"}, Desc: "lilToon対応・PhysBone設定済み"})
	set("Neko", "2", &boothInfo{Tags: []string{"ねこみみ", "white", "3D衣装"}})
	for i, title := range []string{"R1", "R2", "R3"} {
		set(title, "9"+string(rune('0'+i)), &boothInfo{Tags: []string{"謎タグ"}})
	}
	lib.avatarNames = []string{"Manuka"}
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
	want := map[string]int{"颜色/白": 2, "风格/女仆": 1, "风格/可爱": 1, "外观/猫耳": 1, "功能/lilToon": 1, "功能/PhysBone": 1, "服装/比基尼": 1, "其他/謎タグ": 3}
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
}
