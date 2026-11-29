package main

import (
	"archive/zip"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"golang.org/x/text/encoding/japanese"
)

var testFolders = []string{"Airi", "Shinano", "Lime", "Chiffon&Lime", "璃々Lili", "Moe", "Mominoki Momi", "ソラハちゃん", "Soraha", "Rusk"}

func TestSplitWords(t *testing.T) {
	cases := map[string][]string{
		"HappyPop_Airi.unitypackage": {"happy", "pop", "airi", "unitypackage"},
		"VRCShinanoVer2":             {"vrc", "shinano", "ver", "2"},
		"ＡＩＲＩ版":                      {"airi"},
		"KURONO-v1.2":                {"kurono", "v", "1", "2"},
	}
	for in, want := range cases {
		if got := splitWords(in, false); !reflect.DeepEqual(got, want) {
			t.Errorf("splitWords(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestMatcherFindsAvatarsWithoutFalsePositives(t *testing.T) {
	m := newMatcher(testFolders, defaultAliases)
	cases := map[string][]string{
		"HappyPop/HappyPop_Airi.unitypackage": {"Airi"},
		"HappyPop_AiriVer2.prefab":            {"Airi"},
		"Airiko_dress.unitypackage":           nil,
		"シナノ対応/Outfit.prefab":                 {"Shinano"},
		"しなの用":                                {"Shinano"},
		"for 愛莉":                              {"Airi"},
		"Sublime_texture":                     nil,
		"Lime/Outfit.prefab":                  {"Lime"},
		"Chiffon/Outfit.prefab":               {"Chiffon&Lime"},
		"Lili用.unitypackage":                  {"璃々Lili"},
		"Mominoki_Momi.unitypackage":          {"Mominoki Momi"},
		"Momi.unitypackage":                   nil,
		"ソラハ.unitypackage":                    {"Soraha"},
		"ソラハちゃん.unitypackage":                 {"Soraha", "ソラハちゃん"},
		"RUSK & Moe.zip":                      {"Moe", "Rusk"},
	}
	for text, want := range cases {
		got := m.findAll([]string{text})
		if len(got) == 0 && len(want) == 0 {
			continue
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("find(%q) = %v, want %v", text, got, want)
		}
	}
}

func TestCandidatesFromSiblingPackages(t *testing.T) {
	m := newMatcher(testFolders, defaultAliases)
	paths := []string{"Outfit/", "Outfit/Outfit_Airi.unitypackage", "Outfit/Outfit_Shinano.unitypackage", "Outfit/Outfit_Kuuta.unitypackage", "Outfit/Outfit_Material.unitypackage"}
	tally := map[string]*candidate{}
	m.candidatesFrom(paths, tally, "Outfit", nil)
	m.candidatesFrom(paths, tally, "Outfit2", nil)
	if c := tally["kuuta"]; c == nil || c.Count != 2 {
		t.Fatalf("候选名 = %+v", tally)
	}
	if _, ok := tally["material"]; ok {
		t.Fatal("通用词不应成为候选名")
	}
	m.candidatesFrom(paths, map[string]*candidate{}, "x", map[string]bool{"kuuta": true})
}

func TestAddAlias(t *testing.T) {
	got := addAlias("Airi | 愛莉\nRusk\n", "Rusk", "ラスク")
	if got != "Airi | 愛莉\nRusk | ラスク\n" {
		t.Fatalf("got %q", got)
	}
	got = addAlias("Airi\n", "Kuuta", "kuuta")
	if !strings.HasSuffix(got, "Kuuta | kuuta\n") {
		t.Fatalf("got %q", got)
	}
}

func TestListZipWithShiftJISNames(t *testing.T) {
	file := filepath.Join(t.TempDir(), "outfit.zip")
	handle, _ := os.Create(file)
	writer := zip.NewWriter(handle)
	sjis, _ := japanese.ShiftJIS.NewEncoder().String("衣装/シナノ用.unitypackage")
	for _, name := range []string{sjis, "衣装/tex/Lime_color.png", "__MACOSX/._x"} {
		w, err := writer.CreateHeader(&zip.FileHeader{Name: name, NonUTF8: name == sjis})
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte("x"))
	}
	writer.Close()
	handle.Close()
	paths, _, err := listArchive(file)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"衣装/", "衣装/シナノ用.unitypackage", "衣装/tex/"}
	if !reflect.DeepEqual(paths, want) {
		t.Fatalf("paths = %q", paths)
	}
	m := newMatcher(testFolders, defaultAliases)
	if got := m.findAll(paths); !reflect.DeepEqual(got, []string{"Shinano"}) {
		t.Fatalf("贴图名不应参与匹配：%v", got)
	}
}

func TestListableVolumes(t *testing.T) {
	for name, want := range map[string]bool{"a.zip": true, "a.part1.rar": true, "a.part2.rar": false, "a.7z.001": true, "a.7z.002": false, "a.unitypackage": false, "a.rar": true} {
		if listable(name) != want {
			t.Errorf("listable(%q) != %v", name, want)
		}
	}
}

func TestCandidatesFromBoothVariations(t *testing.T) {
	m := newMatcher(testFolders, defaultAliases)
	info := &boothInfo{Status: "ok", Name: "Noir Temptation 【9アバター対応】", Variations: []string{"💖 【Fullpack】 Noir Temptation", "💖 【Shinano】 Noir Temptation", "Kuroki", "[all access]", "VN3"}}
	tally := map[string]*candidate{}
	m.candidatesFromVariations(info, tally, "Noir", nil)
	if len(tally) != 1 || tally["kuroki"] == nil {
		t.Fatalf("候选名 = %v", keysOf(tally))
	}
}

func keysOf(m map[string]*candidate) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}
