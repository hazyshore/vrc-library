package main

import (
	"encoding/json"
	"net/http/httptest"
	"testing"
)

// 「最近匹配」排序：最近绑定的在最前，其次是较早匹配的，没有来源的排在最后
func TestSortByMatched(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "A/Old.zip", "A/New.zip", "A/None.zip")
	lib := newTestLibrary(t, root)
	old, newer, none := findItem(t, lib, "Old"), findItem(t, lib, "New"), findItem(t, lib, "None")
	old.Added, newer.Added, none.Added = 100, 200, 300

	// 第一次启用：已有来源的按入库时间补
	old.Booth = "1111111"
	lib.mu.Lock()
	lib.matchTimes, lib.matchSeed = nil, false
	lib.loadMatchTimesLocked() // 没有记录文件 → matchSeed
	lib.fillMatchTimesLocked(lib.index.Items)
	seeded := lib.matchTimes[bindKey(old)]
	lib.mu.Unlock()
	if seeded != 100 {
		t.Fatalf("第一次应按入库时间补：%d", seeded)
	}

	// 之后手动绑定 New：记为现在，排在最前
	newer.Booth = "2222222"
	lib.touchMatch(bindKey(newer))

	w := httptest.NewRecorder()
	lib.routes().ServeHTTP(w, httptest.NewRequest("GET", "/api/items?sort=matched", nil))
	var body struct {
		Items []struct {
			Title string `json:"title"`
		} `json:"items"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &body)
	got := []string{}
	for _, it := range body.Items {
		got = append(got, it.Title)
	}
	if len(got) != 3 || got[0] != "New" || got[1] != "Old" || got[2] != "None" {
		t.Fatalf("顺序应是 New、Old、None：%v", got)
	}

	// 解除绑定后，下次扫描清掉记录
	old.Booth = ""
	lib.mu.Lock()
	lib.fillMatchTimesLocked(lib.index.Items)
	_, kept := lib.matchTimes[bindKey(old)]
	lib.mu.Unlock()
	if kept {
		t.Fatal("没有来源了应删掉匹配时间")
	}
}
