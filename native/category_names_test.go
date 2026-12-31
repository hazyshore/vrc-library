package main

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestCategoryTemplateNames(t *testing.T) {
	original := categoryTemplate("zh-CN")
	for _, lang := range []string{"zh-CN", "en-US", "ja-JP"} {
		groups := categoryTemplate(lang)
		if len(groups) != len(original) {
			t.Fatal(lang)
		}
		seen := map[string]bool{}
		for i, group := range groups {
			base := original[i]
			if identifyCategory(group.Name).key != base.Name || seen[group.Name] || len(group.Children) != len(base.Children) {
				t.Fatalf("%s: wrong category %s", lang, group.Name)
			}
			seen[group.Name] = true
			if group.Single != (base.Name == "单模型适配 Single") {
				t.Fatalf("bad single-avatar role: %s", group.Name)
			}
			for j, child := range group.Children {
				if identifyCategory(child.Name).key != base.Children[j].Name || !slices.Equal(child.Keywords, base.Children[j].Keywords) {
					t.Fatalf("%s changed plan for %s", lang, child.Name)
				}
				key := group.Name + "/" + child.Name
				if seen[key] {
					t.Fatalf("duplicate path %s", key)
				}
				seen[key] = true
			}
		}
		if len(seen) != 76 {
			t.Fatalf("%s: got %d paths", lang, len(seen))
		}
		for _, row := range localizedSubRows(lang) {
			if !isResourceTypeName(row.Name) {
				t.Fatalf("unknown model folder %s", row.Name)
			}
		}
	}
}

func TestCategoryTemplateLocalizedCreation(t *testing.T) {
	for _, tc := range []struct{ language, parent, child, single, base, plugin, world string }{
		{"en-US", "Multi-avatar outfits", "Maid outfits & aprons", "Single-avatar assets", "Avatar base", "Avatar plugins", "World plugins"},
		{"ja-JP", "複数アバター対応衣装", "メイド服・エプロン", "アバター別素材", "アバター本体", "アバター用プラグイン", "ワールド用プラグイン"},
	} {
		t.Run(tc.language, func(t *testing.T) {
			root := t.TempDir()
			lib := newTestLibrary(t, root)
			t.Cleanup(func() {
				lib.mu.Lock()
				defer lib.mu.Unlock()
				if lib.rescanTimer != nil {
					lib.rescanTimer.Stop()
				}
			})
			call := func(method, url, body string) *httptest.ResponseRecorder {
				r := httptest.NewRequest(method, url, strings.NewReader(body))
				r = r.WithContext(context.WithValue(r.Context(), ctxKey{}, &account{Role: roleAdmin}))
				w := httptest.NewRecorder()
				lib.handleCategoryTemplate(w, r)
				return w
			}
			post := func(lang string, paths ...string) *httptest.ResponseRecorder {
				data, _ := json.Marshal(map[string]any{"root": 0, "language": lang, "paths": paths})
				return call("POST", "/api/category-template", string(data))
			}
			w := call("GET", "/api/category-template?language="+tc.language, "")
			var result struct {
				Groups       []categoryTemplateGroup
				ModelFolders []subRow
				Roots        []categoryTemplateRoot
			}
			if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil || result.Groups[1].Name != tc.parent || result.Groups[1].Children[0].Name != tc.child || result.ModelFolders[0].Name != tc.base {
				t.Fatalf("bad localized preview: %v", err)
			}
			if post(tc.language, tc.parent+"/../bad").Code != 400 || post(tc.language, tc.parent+"/女仆、围裙").Code != 400 {
				t.Fatal("accepted paths outside template")
			}
			target := tc.parent + "/" + tc.child
			if w = post(tc.language, target, tc.single); w.Code != 200 || !fileExists(root, target) || !fileExists(root, tc.single) || fileExists(root, "多模型适配衣服 FullSet") {
				t.Fatalf("bad localized creation: %s", w.Body.String())
			}
			if got := lib.currentPlan(); got.Parent != "0/"+tc.parent || got.Rows[0].Name != tc.child {
				t.Fatalf("wrong default plan for %s", tc.parent)
			}
			if _, dir, _ := detectSingle(lib.tree); dir != tc.single || !slices.Contains(dictTerms(tc.child), "maid") || pluginCategoryKind(tc.plugin) != "avatars" || pluginCategoryKind(tc.world) != "worlds" {
				t.Fatal("localized folder recognition failed")
			}
			if err := os.WriteFile(filepath.Join(root, target, "keep.txt"), []byte("ok"), 0600); err != nil {
				t.Fatal(err)
			}
			w = call("GET", "/api/category-template?language=zh-CN", "")
			if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
			reused := result.Roots[0].Reused
			if reused["多模型适配衣服 FullSet"] != tc.parent || reused["多模型适配衣服 FullSet/女仆、围裙"] != tc.child {
				t.Fatalf("missing cross-language preview: %v", reused)
			}
			if post("zh-CN", "多模型适配衣服 FullSet/女仆、围裙").Code != 400 {
				t.Fatal("stale selection should not duplicate existing folders")
			}
			if w = post("zh-CN", target, tc.parent+"/连衣裙"); w.Code != 200 || !fileExists(root, tc.parent+"/连衣裙") || !fileExists(root, target+"/keep.txt") || fileExists(root, "多模型适配衣服 FullSet") {
				t.Fatalf("failed to reuse folders: %s", w.Body.String())
			}
			plan := lib.currentPlan()
			if !slices.ContainsFunc(plan.Rows, func(row planRow) bool { return row.Name == "连衣裙" }) {
				t.Fatal("mixed-language subfolder not recognized")
			}
		})
	}
}
