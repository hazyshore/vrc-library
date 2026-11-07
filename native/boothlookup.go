package main

import (
	"net/http"
	"regexp"
)

// boothHit：BOOTH 商品号对应的库里素材（只给卡片要的几项）。
type boothHit struct {
	Booth   string   `json:"booth"`
	ID      string   `json:"id"`
	Title   string   `json:"title"`
	Cover   string   `json:"cover,omitempty"`
	Avatars []string `json:"avatars,omitempty"`
}

var boothNumRe = regexp.MustCompile(`^\d{4,9}$`)

const (
	boothLookupMax     = 60 // 一次最多问几个商品号
	boothLookupPerItem = 4  // 每个商品号最多回几个素材（同一个包放在几个模型下面时）
)

// boothLookup：按 BOOTH 商品号找库里的素材（绑定的商品号，或已确认的来源链接），只回这个账号看得到的。
func (lib *library) boothLookup(r *http.Request, ids []string) []boothHit {
	want := map[string]bool{}
	for _, id := range ids {
		if boothNumRe.MatchString(id) && len(want) < boothLookupMax {
			want[id] = true
		}
	}
	out := []boothHit{}
	if len(want) == 0 {
		return out
	}
	lib.mu.RLock()
	defer lib.mu.RUnlock()
	if lib.index == nil {
		return out
	}
	vis := lib.visibilityFor(r)
	count := map[string]int{}
	for _, item := range lib.index.Items {
		booth := item.Booth
		if booth == "" || !want[booth] {
			if src := lib.confirmedSource(item); src != nil {
				booth = parseBoothRef(src.URL)
			}
		}
		if !want[booth] || count[booth] >= boothLookupPerItem || !vis.allows(lib, item) {
			continue
		}
		count[booth]++
		v := lib.view(item)
		h := boothHit{Booth: booth, ID: item.ID, Title: item.Title, Cover: item.Cover}
		if v.Display != "" {
			h.Title = v.Display
		}
		for _, a := range v.Avatars {
			h.Avatars = append(h.Avatars, a.Name)
		}
		out = append(out, h)
	}
	return out
}
