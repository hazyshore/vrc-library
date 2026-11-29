package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func reviewCall(lib *library, actor *account, method, query string, body any) *httptest.ResponseRecorder {
	data, _ := json.Marshal(body)
	r := httptest.NewRequest(method, "/api/dup-review"+query, strings.NewReader(string(data)))
	if actor != nil {
		r = r.WithContext(context.WithValue(r.Context(), ctxKey{}, actor))
	}
	w := httptest.NewRecorder()
	lib.handleDupReview(w, r)
	return w
}

func reviewFixture(t *testing.T) (*library, []string) {
	t.Helper()
	roots := []string{t.TempDir(), t.TempDir()}
	for _, root := range roots {
		for _, name := range []string{"Coat", "Hair"} {
			touch(t, root, name+"/"+name+".zip", name+"/"+name+".png")
			if err := os.WriteFile(filepath.Join(root, name, name+".zip"), make([]byte, 80<<10), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	lib := newTestLibrary(t, roots[0])
	lib.roots = roots
	lib.install(scanLibrary(roots, nil, nil))
	lib.buildDups()
	lib.settings.AllowDelete = true
	t.Cleanup(func() { waitIdle(lib) })
	return lib, roots
}

func TestDupReviewKeepAndSnapshot(t *testing.T) {
	lib, _ := reviewFixture(t)
	admin := &account{Name: "boss", Role: roleAdmin}
	if w := reviewCall(lib, &account{Name: "guest", Role: roleGuest}, "GET", "", nil); w.Code != 403 {
		t.Fatal("访客不能使用删除工具")
	}
	if w := reviewCall(lib, &account{Name: "reader", Role: roleMember}, "GET", "", nil); w.Code != 403 {
		t.Fatal("需要删除权限")
	}
	var data struct{ Groups []dupReviewGroup }
	w := reviewCall(lib, admin, "GET", "", nil)
	if err := json.Unmarshal(w.Body.Bytes(), &data); err != nil || len(data.Groups) != 2 {
		t.Fatalf("分组读取：%v %s", err, w.Body.String())
	}
	g := data.Groups[0]
	if w := reviewCall(lib, admin, "POST", "", map[string]any{"action": "keep", "group": g.Key}); w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	var saved settings
	bytes, err := os.ReadFile(lib.dataPath("settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	if json.Unmarshal(bytes, &saved) != nil || !saved.KeptDuplicates[g.Key] {
		t.Fatal("保留标记应持久化")
	}
	if lib.dupView(lib.byID[g.Members[0].ID]) != nil || lib.dupGroupCount() != 1 {
		t.Fatal("保留标记应同步隐藏普通重复提示")
	}
	if w := reviewCall(lib, admin, "POST", "", map[string]any{"action": "delete", "choices": []dupReviewChoice{{g.Members[0].ID, g.Key}}}); w.Code != 409 {
		t.Fatal("保留组应先重新核对")
	}
	if w := reviewCall(lib, admin, "POST", "", map[string]any{"action": "unkeep", "group": g.Key}); w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	if lib.dupView(lib.byID[g.Members[0].ID]) == nil || lib.dupGroupCount() != 2 {
		t.Fatal("重新核对应恢复重复提示")
	}
	if w := reviewCall(lib, admin, "POST", "", map[string]any{"action": "keep", "group": g.Key}); w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	lib.mu.Lock()
	lib.byID[g.Members[0].ID].Size++
	lib.refreshKeptDupsLocked()
	lib.mu.Unlock()
	if lib.dupView(lib.byID[g.Members[0].ID]) == nil {
		t.Fatal("文件元数据改变后应重新核对")
	}
	if w := reviewCall(lib, admin, "POST", "", map[string]any{"action": "delete", "choices": []dupReviewChoice{{g.Members[0].ID, g.Key}}}); w.Code != 409 {
		t.Fatal("过期分组必须拒绝删除")
	}
}

func TestDupReviewKeepSaveFailure(t *testing.T) {
	lib, _ := reviewFixture(t)
	g := lib.dupReviewGroups()[0]
	lib.dataDir = filepath.Join(t.TempDir(), "missing")
	w := reviewCall(lib, &account{Name: "boss", Role: roleAdmin}, "POST", "", map[string]any{"action": "keep", "group": g.Key})
	if w.Code != 500 || lib.settings.KeptDuplicates[g.Key] || lib.keptDups[g.Members[0].ID] {
		t.Fatal("保存失败必须回滚保留标记", w.Body.String())
	}
}

func TestDupReviewRejectsStaleGroupAfterBoothChanges(t *testing.T) {
	lib, _ := reviewFixture(t)
	group := lib.dupReviewGroups()[0]
	lib.byID[group.Members[0].ID].Booth = "6261661"
	lib.byID[group.Members[1].ID].Booth = "5968321"
	admin := &account{Name: "boss", Role: roleAdmin}
	w := reviewCall(lib, admin, "POST", "", map[string]any{"action": "delete", "choices": []dupReviewChoice{{group.Members[0].ID, group.Key}}})
	if w.Code != 409 {
		t.Fatalf("BOOTH 号冲突后的旧分组应拒绝删除：%d %s", w.Code, w.Body.String())
	}
}

func TestDupReviewFiles(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"ProductA", "ProductB", "ProductC"} {
		touch(t, root, "Assets/"+name+"/Shared.zip", "Assets/"+name+"/下载说明.txt", "Assets/"+name+"/cover.png", "Assets/"+name+"/Variant.psd")
		os.WriteFile(filepath.Join(root, "Assets", name, "Shared.zip"), make([]byte, 80<<10), 0o644)
	}
	touch(t, root, "Assets/ProductA/Only.psd")
	touch(t, root, "Assets/ProductA/TwoCopies.psd", "Assets/ProductB/TwoCopies.psd")
	os.WriteFile(filepath.Join(root, "Assets", "ProductA", "Variant.psd"), []byte("different texture"), 0o644)
	os.WriteFile(filepath.Join(root, "Assets", "ProductA", "cover.png"), []byte("larger cover"), 0o644)
	lib := newTestLibrary(t, root)
	lib.buildDups()
	groups := lib.dupReviewGroups()
	if len(groups) != 1 {
		t.Fatalf("应有一组，实际 %v", groups)
	}
	data, err := lib.dupReviewInventory(context.Background(), groups[0].Key)
	if err != nil {
		t.Fatal(err)
	}
	encoded, _ := json.Marshal(data)
	var out struct {
		Members  []dupReviewFiles
		Complete bool
	}
	json.Unmarshal(encoded, &out)
	if !out.Complete || len(out.Members) != 3 {
		t.Fatal(string(encoded))
	}
	foundOnly, foundDifferent := false, false
	partial := 0
	for _, row := range out.Members {
		for _, file := range row.Files {
			if file.Name == "Shared.zip" && file.Unique {
				t.Fatal("同名同大小应可对照")
			}
			if file.Name == "cover.png" || file.Name == "下载说明.txt" {
				t.Fatal("对照清单不应显示预览图和下载说明", file)
			}
			if file.Name == "Only.psd" && file.Unique {
				foundOnly = true
			}
			if file.Name == "Variant.psd" && file.Different {
				foundDifferent = true
			}
			if file.Name == "TwoCopies.psd" && file.Partial && !file.Unique && !file.Different {
				partial++
			}
		}
	}
	if !foundOnly || !foundDifferent || partial != 2 {
		t.Fatal("独有文件和大小差异应展示", string(encoded))
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := lib.dupReviewInventory(ctx, groups[0].Key); err != context.Canceled {
		t.Fatal("关闭清单后应取消读取", err)
	}
	if err := os.Remove(filepath.Join(root, "Assets", "ProductA", "Shared.zip")); err != nil {
		t.Fatal(err)
	}
	data, err = lib.dupReviewInventory(context.Background(), groups[0].Key)
	if err != nil {
		t.Fatal(err)
	}
	encoded, _ = json.Marshal(data)
	out.Members = nil
	json.Unmarshal(encoded, &out)
	if out.Complete {
		t.Fatal("文件缺失时应报告清单不完整")
	}
	for _, row := range out.Members {
		for _, file := range row.Files {
			if file.Unique || file.Different || file.Partial {
				t.Fatal("不完整清单不能推断独有文件")
			}
		}
	}
}

func TestDupReviewDeleteAndRestoreAcrossRoots(t *testing.T) {
	lib, roots := reviewFixture(t)
	actor := &account{Name: "member", Role: roleMember, Perms: map[string]bool{permDelete: true}}
	groups := lib.dupReviewGroups()
	choices := []dupReviewChoice{}
	paths := []string{}
	for i, g := range groups {
		for _, m := range g.Members {
			if m.Root == i {
				choices = append(choices, dupReviewChoice{m.ID, g.Key})
				item := lib.byID[m.ID]
				paths = append(paths, filepath.Join(roots[item.Root], filepath.FromSlash(item.Base), item.Files[0].Name))
				break
			}
		}
	}
	w := reviewCall(lib, actor, "POST", "", map[string]any{"action": "delete", "choices": choices})
	var result struct {
		Batches, Removed, Partial []string
		Error                     string
	}
	if json.Unmarshal(w.Body.Bytes(), &result) != nil || w.Code != 200 || len(result.Batches) != 2 || len(result.Removed) != 2 || result.Error != "" {
		t.Fatal(w.Code, w.Body.String())
	}
	for _, p := range paths {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatal("应移入回收站", p)
		}
	}
	for _, id := range result.Batches {
		batch, _ := lib.findTrash(id)
		if batch == nil || batch.User != actor.Name {
			t.Fatal("应记录批次的执行账号")
		}
	}
	other := &account{Name: "other", Role: roleMember, Perms: map[string]bool{permDelete: true}}
	if w := reviewCall(lib, other, "POST", "", map[string]any{"action": "restore", "batches": result.Batches}); w.Code != 403 {
		t.Fatal("不能恢复其他成员的批次")
	}
	w = reviewCall(lib, actor, "POST", "", map[string]any{"action": "restore", "batches": result.Batches})
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"errors":[]`) {
		t.Fatal(w.Body.String())
	}
	for _, p := range paths {
		if _, err := os.Stat(p); err != nil {
			t.Fatal("恢复失败", p, err)
		}
	}
}

func TestDupReviewPartialRootFailure(t *testing.T) {
	lib, roots := reviewFixture(t)
	admin := &account{Name: "boss", Role: roleAdmin}
	groups := lib.dupReviewGroups()
	g := groups[0]
	choices := []dupReviewChoice{}
	for _, m := range g.Members {
		choices = append(choices, dupReviewChoice{m.ID, g.Key})
	}
	// 第二个授权目录无法建立回收站，第一批仍须返回可恢复的记录。
	if err := os.WriteFile(filepath.Join(roots[1], trashDirName), []byte("blocked"), 0o644); err != nil {
		t.Fatal(err)
	}
	w := reviewCall(lib, admin, "POST", "", map[string]any{"action": "delete", "choices": choices})
	var result struct {
		Batches, Removed []string
		Error            string
	}
	json.Unmarshal(w.Body.Bytes(), &result)
	if w.Code != 200 || len(result.Batches) != 1 || len(result.Removed) != 1 || result.Error == "" {
		t.Fatal("应保留部分成功的回收站记录", w.Body.String())
	}
}

func TestDupReviewOverlappingCopies(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "Product/Sub/Asset.zip")
	lib := newTestLibrary(t, root)
	parent := &Item{ID: "parent", Title: "parent", Root: 0, Base: "Product", Dir: "Product", Kind: "folder"}
	child := &Item{ID: "child", Title: "child", Root: 0, Base: "Product/Sub", Dir: "Product/Sub", Kind: "folder"}
	lib.byID = map[string]*Item{parent.ID: parent, child.ID: child}
	lib.dups = map[string]*dupRef{"parent": {Kind: "file", group: "group"}, "child": {Kind: "file", group: "group"}}
	lib.dupMembers = map[string][]string{"group": {"parent", "child"}}
	lib.settings.AllowDelete = true
	g := lib.dupReviewGroups()[0]
	w := reviewCall(lib, &account{Name: "boss", Role: roleAdmin}, http.MethodPost, "", map[string]any{"action": "delete", "choices": []dupReviewChoice{{parent.ID, g.Key}}})
	if w.Code != 409 || !fileExists(root, "Product/Sub/Asset.zip") {
		t.Fatal("删除不能连带移走另一份", w.Body.String())
	}
}
