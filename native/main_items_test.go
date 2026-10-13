package main

import (
	"encoding/json"
	"net/http/httptest"
	"testing"
)

func TestItemsDirectFilter(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "FullSet/Loose.zip", "FullSet/Loose.png", "FullSet/泳装/Bikini.zip", "FullSet/泳装/Bikini.png")
	lib := newTestLibrary(t, root)
	get := func(query string) []string {
		rec := httptest.NewRecorder()
		lib.handleItems(rec, httptest.NewRequest("GET", "/api/items?"+query, nil))
		var data struct {
			Items []struct {
				Title string `json:"title"`
			} `json:"items"`
		}
		json.Unmarshal(rec.Body.Bytes(), &data)
		var titles []string
		for _, i := range data.Items {
			titles = append(titles, i.Title)
		}
		return titles
	}
	if got := get("dir=0/FullSet"); len(got) != 2 {
		t.Fatalf("默认含子分类：%v", got)
	}
	if got := get("dir=0/FullSet&direct=1"); len(got) != 1 || got[0] != "Loose" {
		t.Fatalf("只看本层：%v", got)
	}
}
