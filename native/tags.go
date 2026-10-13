package main

import "sort"

// 详情里的「标签」和「同店铺」：都只用本地资源库里的素材。
//   - 每个 BOOTH 标签显示本地带这个标签的素材数和一张封面，点一下筛出全部；
//   - 同一个店铺的其他素材（不含同一个商品拆开的几个包）。

type tagCard struct {
	Tag     string `json:"tag"`
	Count   int    `json:"count"`             // 本地带这个标签的其他素材数
	CoverID string `json:"coverId,omitempty"` // 用哪个素材的封面
	Cover   string `json:"cover,omitempty"`
}

// buildTagIndex：标签 / 店铺 → 素材 ID（按入库顺序，新的在前）。在重新匹配之后调用。
func (lib *library) buildTagIndex() {
	lib.mu.RLock()
	if lib.index == nil {
		lib.mu.RUnlock()
		return
	}
	tags := map[string][]string{}
	shops := map[string][]string{}
	for _, item := range lib.index.Items {
		info := lib.boothCache[item.Booth]
		if info == nil || info.Status != "ok" {
			continue
		}
		seen := map[string]bool{}
		for _, t := range info.Tags {
			k := foldText(t)
			if k != "" && !seen[k] {
				seen[k] = true
				tags[k] = append(tags[k], item.ID)
			}
		}
		if info.Shop != "" {
			shops[info.Shop] = append(shops[info.Shop], item.ID)
		}
	}
	lib.mu.RUnlock()
	lib.mu.Lock()
	lib.tagItems, lib.shopItems = tags, shops
	lib.mu.Unlock()
}

// tagCards：这个素材每个标签的本地情况。调用方需持有读锁。
func (lib *library) tagCards(item *Item, tags []string) []tagCard {
	cards := []tagCard{}
	for _, t := range tags {
		c := tagCard{Tag: t}
		for _, id := range lib.tagItems[foldText(t)] {
			other := lib.byID[id]
			if other == nil || id == item.ID || other.Booth == item.Booth {
				continue
			}
			c.Count++
			if c.CoverID == "" && other.Cover != "" {
				c.CoverID, c.Cover = id, other.Cover
			}
		}
		cards = append(cards, c)
	}
	// 本地有同标签素材的排在前面，其余保持 BOOTH 上的顺序
	sort.SliceStable(cards, func(i, j int) bool { return cards[i].Count > 0 && cards[j].Count == 0 })
	return cards
}

// shopOthers：同一店铺的其他商品，每个商品取一个素材，最多 12 个。调用方需持有读锁。
func (lib *library) shopOthers(item *Item, shop string) (views []itemView, total int) {
	views = []itemView{}
	seen := map[string]bool{item.Booth: true}
	for _, id := range lib.shopItems[shop] {
		other := lib.byID[id]
		if other == nil || seen[other.Booth] {
			continue
		}
		seen[other.Booth] = true
		total++
		if len(views) < 12 {
			views = append(views, lib.view(other))
		}
	}
	return views, total
}

func hasTag(info *boothInfo, folded string) bool {
	if info == nil {
		return false
	}
	for _, t := range info.Tags {
		if foldText(t) == folded {
			return true
		}
	}
	return false
}
