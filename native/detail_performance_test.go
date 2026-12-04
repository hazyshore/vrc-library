package main

import (
	"context"
	"fmt"
	"net/http/httptest"
	"testing"
)

// Exercise the detail handler on a populated index without NAS disk or BOOTH network latency.
func BenchmarkCatalogDetail(b *testing.B) {
	const count = 15000
	dir := b.TempDir()
	lib := &library{roots: []string{dir}, dataDir: dir, byID: map[string]*Item{}, boothCache: map[string]*boothInfo{}, tagItems: map[string][]string{}}
	index := &Index{Roots: lib.roots}
	for i := 0; i < count; i++ {
		id := fmt.Sprint(i)
		folder := fmt.Sprintf("多模型适配/分类 %d", i%100)
		item := &Item{ID: id, Title: "测试衣装 " + id, Booth: id, Dir: folder, Base: folder + "/衣装 " + id, Cover: "cover.png", Files: []FileEntry{{Name: "衣装.zip"}}}
		index.Items = append(index.Items, item)
		lib.byID[id] = item
	}
	item := index.Items[0]
	tags := []string{"衣装", "VRChat", "服装", "3Dモデル"}
	for _, tag := range tags {
		for i := 0; i < count; i += 3 {
			lib.tagItems[foldText(tag)] = append(lib.tagItems[foldText(tag)], index.Items[i].ID)
		}
	}
	lib.boothCache[item.Booth] = &boothInfo{Tags: tags}
	lib.suggestions = map[string][]suggestion{item.ID: {{Path: "0/多模型适配/分类 1"}}}
	lib.index, lib.tree = index, buildTree(index)
	for _, stream := range []bool{false, true} {
		b.Run(fmt.Sprintf("streamer=%t", stream), func(b *testing.B) {
			r := httptest.NewRequest("GET", "/api/item?id=0&passive=1", nil)
			r = r.WithContext(context.WithValue(r.Context(), ctxKey{}, &account{Role: roleAdmin, Streamer: stream}))
			for b.Loop() {
				w := httptest.NewRecorder()
				lib.handleItem(w, r)
				if w.Code != 200 {
					b.Fatal(w.Code)
				}
			}
		})
	}
}
