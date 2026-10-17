package main

import (
	"encoding/json"
	"log"
	"os"
	"sort"
	"time"
)

// 「最近匹配」排序：素材匹配到 Booth 商品号或已确认商品来源的时间。
//   - 手动绑定、批量绑定、确认来源时记当时的时间（换绑也更新）；
//   - 扫描时自动认出的（文件名、下载说明、压缩包里的说明）记第一次认出来的时间；
//   - 第一次启用时（还没有记录文件）已有来源的素材按入库时间补上，避免全部挤在同一时刻；
//   - 解除绑定、撤销来源后删掉，重新匹配时重新计时。
// 按 bindKey 记（压缩包名 + 大小），移动、改名后仍有效；存在应用数据目录的 match-times.json。

// loadMatchTimes：读记录；文件不存在时返回 nil（install 时据此用入库时间补）。调用方持有 lib.mu。
func (lib *library) loadMatchTimesLocked() {
	if lib.matchTimes != nil {
		return
	}
	data, err := os.ReadFile(lib.dataPath("match-times.json"))
	if err != nil {
		lib.matchSeed = true
		lib.matchTimes = map[string]int64{}
		return
	}
	lib.matchTimes = map[string]int64{}
	if err := json.Unmarshal(data, &lib.matchTimes); err != nil {
		log.Printf("匹配时间记录读取失败：%v", err)
	}
}

func (lib *library) saveMatchTimesLocked() {
	if err := writeJSONAtomic(lib.dataPath("match-times.json"), lib.matchTimes); err != nil {
		log.Printf("匹配时间记录保存失败：%v", err)
	}
}

// fillMatchTimesLocked：install 时给新认出来源的素材补时间，来源没了的删掉。调用方持有 lib.mu。
func (lib *library) fillMatchTimesLocked(items []*Item) {
	lib.loadMatchTimesLocked()
	now := time.Now().Unix()
	changed := false
	live := map[string]bool{}
	for _, item := range items {
		if item.Booth == "" && item.Source == nil {
			continue
		}
		key := bindKey(item)
		live[key] = true
		if lib.matchTimes[key] != 0 {
			continue
		}
		t := now
		if lib.matchSeed { // 第一次：按入库时间补，排序才有意义
			t = item.Added
			if t == 0 {
				t = item.MTime
			}
		}
		lib.matchTimes[key] = t
		changed = true
	}
	// 只在完整扫描结果里清理：这个素材已经没有来源了（解除绑定、撤销来源）
	for key := range lib.matchTimes {
		if !live[key] {
			delete(lib.matchTimes, key)
			changed = true
		}
	}
	lib.matchSeed = false
	if changed {
		lib.saveMatchTimesLocked()
	}
}

// touchMatch：手动绑定 / 确认来源时记为现在（换绑也更新）。不能在持有 lib.mu 时调用。
func (lib *library) touchMatch(keys ...string) {
	if len(keys) == 0 {
		return
	}
	lib.mu.Lock()
	defer lib.mu.Unlock()
	lib.loadMatchTimesLocked()
	now := time.Now().Unix()
	for _, k := range keys {
		lib.matchTimes[k] = now
	}
	lib.saveMatchTimesLocked()
}

// sortByMatched：有来源的按匹配时间从新到旧排在前面，没有来源的按入库时间排在后面。调用方持有读锁。
func (lib *library) sortByMatched(items []*Item) {
	at := make(map[*Item]int64, len(items))
	for _, it := range items {
		if it.Booth != "" || it.Source != nil {
			at[it] = lib.matchTimes[bindKey(it)]
			if at[it] == 0 {
				at[it] = 1 // 有来源但还没记时间（刚绑定、扫描前）：仍排在没有来源的前面
			}
		}
	}
	sort.SliceStable(items, func(i, j int) bool {
		a, b := at[items[i]], at[items[j]]
		if a != b {
			return a > b
		}
		if items[i].Added != items[j].Added {
			return items[i].Added > items[j].Added
		}
		return items[i].MTime > items[j].MTime
	})
}
