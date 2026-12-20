package main

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// BOOTH 有更新 / 已下架：
//   - BOOTH 商品资料里没有「更新时间」，所以用两种信号：
//     1. 版本号：商品名、介绍里的更新记录写着 v1.2，而本地文件名是 v1.1；
//     2. 定期重新查看（每个商品约 30 天一次）时发现新增了购买选项、或介绍里出现了更新的版本号。
//   - 重新查看时商品页 404 → 已下架，保留之前抓到的资料。
// 本地重新下载（文件名版本号跟上、或入库时间晚于发现变化的时间）后提示自动消失；也可以手动忽略。

const (
	recheckAge   = 30 * 24 * time.Hour
	recheckSpace = 10 * time.Second // 重新查看比首次抓取更慢，每 10 秒最多 1 个
)

var (
	versionToken = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])v(?:er(?:sion)?)?[._ ]?(\d{1,3}(?:\.\d{1,3}){1,3})\b`)
	// 介绍里提到这些工具的行，版本号多半是工具的（如 lilToon v1.7.3 以上），不算商品版本
	toolLine = regexp.MustCompile(`(?i)liltoon|poiyomi|sdk|unity|modular|vrcfury|blender|vcc|vpm|aao|ma\b|shader|シェーダー|unitypackage`)
	// 对应模型清单里的行（「〇【オリジナル3Dモデル】 Sio / しお / ver.2.00」），版本号是模型的，不算商品版本
	modelLine = regexp.MustCompile(`(?i)モデル|model|素体|模型`)
	// 更新记录的标题：有这一段时只认这一段之后的版本号
	historyHead = regexp.MustCompile(`(?i)更新履歴|更新記録|更新记录|更新日志|アップデート履歴|update\s*(history|log|note)|change\s*log|release\s*notes?`)
)

// versionRule：版本号的认法改了就加一，缓存里的商品版本号会按新规则重新提取。
const versionRule = 2

type updateRef struct {
	Note   string `json:"note"`
	Remote string `json:"remote,omitempty"` // BOOTH 上的版本
	Local  string `json:"local,omitempty"`  // 本地文件的版本
	Sig    string `json:"sig"`              // 忽略时记下的标识
}

// maxVersion：一段段文字里最大的版本号。跳过提到工具、模型的行；一段文字里有「更新履歴」之类的标题，
// 并且标题之后有版本号时，只认标题之后的（前面的多半是对应模型、工具的版本）。
func maxVersion(texts ...string) string {
	best := ""
	for _, text := range texts {
		var all, history []string
		inHistory := false
		lines := strings.Split(text, "\n")
		for _, line := range lines {
			if historyHead.MatchString(line) {
				inHistory = true
			}
			// 模型行只在介绍（多行）里跳过：商品名、文件名本身就是模型（「オリジナル3Dモデル マヌカ ver1.02」）时版本号是它自己的
			if toolLine.MatchString(line) || (len(lines) > 1 && modelLine.MatchString(line)) {
				continue
			}
			for _, m := range versionToken.FindAllStringSubmatch(line, -1) {
				all = append(all, m[1])
				if inHistory {
					history = append(history, m[1])
				}
			}
		}
		if len(history) > 0 {
			all = history
		}
		for _, v := range all {
			if best == "" || compareVersions(v, best) > 0 {
				best = v
			}
		}
	}
	return best
}

func compareVersions(a, b string) int {
	pa, pb := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(pa) || i < len(pb); i++ {
		var x, y int
		if i < len(pa) {
			x, _ = strconv.Atoi(pa[i])
		}
		if i < len(pb) {
			y, _ = strconv.Atoi(pb[i])
		}
		if x != y {
			if x > y {
				return 1
			}
			return -1
		}
	}
	return 0
}

// noteChanges：重新查看时和上次的资料比，记下变化。新资料已有 Version。
func noteChanges(old, info *boothInfo) {
	if old == nil || old.Status != "ok" {
		return
	}
	info.ChangeNote, info.ChangedAt = old.ChangeNote, old.ChangedAt // 沿用之前发现的变化
	var notes []string
	if old.Name != "" && info.Name != "" && old.Name != info.Name {
		notes = append(notes, "商品名变化")
	}
	if old.Price != "" && info.Price != "" && old.Price != info.Price {
		notes = append(notes, "价格变化")
	}
	if old.Desc != "" && info.Desc != "" && old.Desc != info.Desc {
		notes = append(notes, "介绍变化")
	}
	if len(old.Images) > 0 && len(info.Images) > 0 && !slices.Equal(old.Images, info.Images) {
		notes = append(notes, "图片变化")
	}
	if info.Version != "" && old.Version != "" && compareVersions(info.Version, old.Version) > 0 {
		notes = append(notes, "版本 v"+old.Version+" → v"+info.Version)
	}
	var added []string
	for _, v := range info.Variations {
		if !containsString(old.Variations, v) {
			added = append(added, v)
		}
	}
	if len(added) > 0 && len(old.Variations) > 0 {
		if len(added) > 3 {
			added = append(added[:3], "…")
		}
		notes = append(notes, "新增购买选项："+strings.Join(added, "、"))
	}
	if len(notes) > 0 {
		info.ChangeNote = strings.Join(notes, "；")
		info.ChangedAt = max(time.Now().Unix(), old.ChangedAt+1)
	}
}

// dropStaleVersionNote：按新规则重新提取版本号后，之前记下的「版本 vX → vY」对不上新版本号的去掉（多半是误认）。
func dropStaleVersionNote(note, version string) string {
	var keep []string
	for _, part := range strings.Split(note, "；") {
		if part != "" && (!strings.HasPrefix(part, "版本 v") || strings.HasSuffix(part, "→ v"+version)) {
			keep = append(keep, part)
		}
	}
	return strings.Join(keep, "；")
}

// itemUpdate：这个素材是否可能有新版本。调用方需持有读锁。
func (lib *library) itemUpdate(item *Item) *updateRef {
	if item.Booth == "" {
		return lib.externalUpdate(item)
	}
	info := lib.boothCache[item.Booth]
	if info == nil || info.Status != "ok" {
		return nil
	}
	var u *updateRef
	names := []string{item.Title}
	for _, f := range item.Files {
		names = append(names, f.Name)
	}
	local := maxVersion(names...)
	if info.Version != "" && local != "" && compareVersions(info.Version, local) > 0 {
		u = &updateRef{Note: "BOOTH 上是 v" + info.Version + "，本地是 v" + local, Remote: info.Version, Local: local, Sig: "v" + info.Version}
	} else if info.ChangeNote != "" && info.ChangedAt > item.Added && (strings.Contains(info.ChangeNote, "变化") || local == "" || info.Version == "" || compareVersions(info.Version, local) > 0) {
		u = &updateRef{Note: "BOOTH 商品页有变化：" + info.ChangeNote + "（" + time.Unix(info.ChangedAt, 0).Format("2006-01-02") + " 发现）",
			Remote: info.Version, Local: local, Sig: "c" + strconv.FormatInt(info.ChangedAt, 10)}
	}
	if u != nil && lib.settings.IgnoredUpdates[item.Booth] == u.Sig {
		return nil
	}
	return u
}

func (lib *library) isGone(item *Item) bool {
	if item.Booth == "" {
		return item.Source != nil && item.Source.Details != nil && item.Source.Details.Gone
	}
	info := lib.boothCache[item.Booth]
	return info != nil && info.Status == "gone"
}

// nextRecheckID：最久没看过、超过 30 天的商品。调用方不持锁。
func (lib *library) nextRecheckID() string {
	lib.mu.RLock()
	defer lib.mu.RUnlock()
	if lib.index == nil || lib.settings.NoRecheck {
		return ""
	}
	cutoff := time.Now().Add(-recheckAge).Unix()
	best, bestAt := "", int64(0)
	seen := map[string]bool{}
	for _, item := range lib.order {
		if item.Booth == "" || seen[item.Booth] {
			continue
		}
		seen[item.Booth] = true
		info := lib.boothCache[item.Booth]
		if info == nil || (info.Status != "ok" && info.Status != "gone") || info.Fetched > cutoff {
			continue
		}
		if best == "" || info.Fetched < bestAt {
			best, bestAt = item.Booth, info.Fetched
		}
	}
	return best
}

// buildUpdates：重新计算「有更新」「已下架」。在重新匹配之后、以及忽略更新后调用。
// 旧缓存里没有版本号的商品，第一次在这里从商品名、介绍里补上。
func (lib *library) buildUpdates() {
	lib.mu.RLock()
	if lib.index == nil {
		lib.mu.RUnlock()
		return
	}
	var missing []string
	for id, info := range lib.boothCache {
		if info.Status == "ok" && (!info.VerDone || info.VerRule < versionRule) {
			missing = append(missing, id)
		}
	}
	lib.mu.RUnlock()
	for _, id := range missing {
		intro := lib.readBoothIntro(id)
		lib.mu.Lock()
		if info := lib.boothCache[id]; info != nil {
			info.Version, info.VerDone, info.VerRule = maxVersion(info.Name, info.Desc, intro), true, versionRule
			info.ChangeNote = dropStaleVersionNote(info.ChangeNote, info.Version)
		}
		lib.mu.Unlock()
	}
	if len(missing) > 0 {
		lib.mu.Lock()
		lib.boothSinceSave++
		lib.mu.Unlock()
	}

	lib.mu.RLock()
	updates := map[string]*updateRef{}
	gone := map[string]bool{}
	for _, item := range lib.index.Items {
		if item.Booth == "" && item.Source == nil {
			continue
		}
		if lib.isGone(item) {
			gone[item.ID] = true
		} else if u := lib.itemUpdate(item); u != nil {
			updates[item.ID] = u
		}
	}
	lib.mu.RUnlock()
	lib.mu.Lock()
	lib.updates, lib.gone = updates, gone
	lib.mu.Unlock()
}
