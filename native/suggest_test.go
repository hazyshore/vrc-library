package main

import "testing"

func TestSuggestions(t *testing.T) {
	root := t.TempDir()
	cat := "多模型适配衣服 FullSet/"
	var files []string
	pair := func(dir, name string) { files = append(files, cat+dir+name+".zip", cat+dir+name+".png") }
	pair("女仆服/", "Classic Maid Dress")
	pair("女仆服/", "クラシックメイド")
	pair("女仆服/", "Victorian Maid")
	pair("女仆服/", "Maid Apron Set")
	pair("泳装、比基尼/", "Summer Bikini")
	pair("泳装、比基尼/", "スク水セット")
	pair("泳装、比基尼/", "Beach Swimwear")
	pair("泳装、比基尼/", "Micro Bikini")
	files = append(files, cat+"护士/.keep")
	pair("", "Elegant メイド服")
	pair("", "【19アバター対応】Tropical Bikini")
	pair("", "Reverie")
	pair("", "Nurse Uniform")
	pair("", "Daily Air")
	touch(t, root, files...)
	lib := newTestLibrary(t, root)
	// Daily Air 的 BOOTH 标签里有メイド服
	for _, item := range lib.index.Items {
		if item.Title == "Daily Air" {
			item.Booth = "1234567"
		}
	}
	lib.boothCache["1234567"] = &boothInfo{Status: "ok", Name: "Daily Air", Tags: []string{"メイド服", "VRChat"}}
	lib.buildSuggestions()

	want := map[string]string{
		"Elegant メイド服":              "女仆服",
		"【19アバター対応】Tropical Bikini": "泳装、比基尼",
		"Nurse Uniform":             "护士",
		"Daily Air":                 "女仆服",
		"Reverie":                   "",
	}
	for _, item := range lib.index.Items {
		expect, ok := want[item.Title]
		if !ok {
			continue
		}
		got := ""
		if s := lib.suggestions[item.ID]; len(s) > 0 {
			got = s[0].Name
		}
		if got != expect {
			t.Errorf("%s：建议 %q，期望 %q（%v）", item.Title, got, expect, lib.suggestions[item.ID])
		}
	}
}
