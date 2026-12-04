package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"
	"time"
)

// 批量找 Booth 号：后台逐个搜索「没有 Booth 号」的素材（与其他 BOOTH 访问共用每 3 秒 1 次的节奏），
// 把有候选封面和本地预览图一致的汇总成表；标题也相符的默认勾选，由用户确认后一次绑定。
// 没有预览图的素材比对不了封面，直接跳过。结果和找过的素材存在应用数据目录（batchfind.json），重启、升级后还在。

const (
	batchTitleMin = 0.6 // 标题相符：本地精简标题的字大多出现在商品名里
	batchMaxFails = 3   // 连续这么多次搜索失败就停下
)

type batchHit struct {
	RenameName string         `json:"renameName,omitempty"`
	ID         string         `json:"id"`
	Title      string         `json:"title"`
	Path       string         `json:"path"`
	Cover      string         `json:"cover"`
	Cand       boothCandidate `json:"cand"`
	TitleMatch bool           `json:"titleMatch"`
	TitleOnly  bool           `json:"titleOnly,omitempty"`
	Others     int            `json:"others,omitempty"` // 另外还有几个封面一致的候选
}

type batchFind struct {
	mu       sync.Mutex
	running  bool
	stop     chan struct{}
	queue    []string        // 本次要找的素材 ID
	done     map[string]bool // 本次运行期间已经找过的（再次开始时跳过）
	pos      int
	current  string
	hits     []batchHit
	misses   int
	skipped  int // 没有预览图
	prior    int // 开始时因为以前找过（没找到或待确认）而跳过的素材数；「全部重找」会把它们也找一遍
	errors   int
	message  string // 停下的原因
	started  time.Time
	finished time.Time
	alive    func(id string) bool // 结果里的素材是否还在、还没有商品号（重启或扫描后可能变了）
}

func (b *batchFind) snapshot() map[string]any {
	b.mu.Lock()
	defer b.mu.Unlock()
	hits := []batchHit{}
	for _, h := range b.hits {
		if b.alive == nil || b.alive(h.ID) {
			h.RenameName = boothFileStem(h.Cand.ID, h.Cand.Name, h.Title)
			hits = append(hits, h)
		}
	}
	return map[string]any{
		"running": b.running, "total": len(b.queue), "done": b.pos, "current": b.current,
		"hits": hits, "misses": b.misses, "skipped": b.skipped, "errors": b.errors, "message": b.message, "prior": b.prior,
	}
}

// batchQueue：dir 下（空为全部）有压缩包、没有商品号、还没找过的素材，按最近入库排在前；
// prior 是因为以前找过而跳过的个数（界面上说明，并可「全部重找」）。
func (lib *library) batchQueue(dir string, done map[string]bool, vis *visibility) (ids []string, prior int) {
	lib.mu.RLock()
	defer lib.mu.RUnlock()
	if lib.index == nil {
		return nil, 0
	}
	var items []*Item
	for _, item := range lib.index.Items {
		if !needsBooth(item) || !vis.allows(lib, item) {
			continue
		}
		if dir != "" {
			if p := treePath(item.Root, item.Dir); p != dir && !strings.HasPrefix(p, dir+"/") {
				continue
			}
		}
		if done[item.ID] {
			prior++
			continue
		}
		items = append(items, item)
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].Added > items[j].Added })
	ids = make([]string, len(items))
	for i, item := range items {
		ids[i] = item.ID
	}
	return ids, prior
}

// batchSearch 找一个素材：返回封面一致的候选（最接近的排前）；没有预览图时 noCover 为真。
func (lib *library) batchSearch(item *Item) (hits []boothCandidate, noCover bool, err error) {
	local := lib.localCoverHashes(item)
	if len(local) == 0 {
		return nil, true, nil
	}
	queries := lib.searchQueries(item)
	title := item.Title
	if len(queries) > 0 {
		title = queries[0]
	}
	// 文件名里带商品号的先核对这几个商品（省一次搜索，也不怕标题搜不到）
	cands, err := idCandidates(item)
	if err != nil {
		return nil, false, err
	}
	if hits, err = coverHits(local, cands, title); err != nil || len(hits) > 0 {
		return hits, false, err
	}
	// All aliases are ranked against the full local name. A short search term
	// alone must never make a candidate eligible for the title-only fallback.
	exact := map[string]boothCandidate{}
	localKey := batchExactKey(item.Title)
	seen := map[string]bool{}
	found := false
	search := func(q string) ([]boothCandidate, error) {
		page, err := searchBooth(q)
		if err != nil {
			return nil, err
		}
		found = found || len(page) > 0
		for _, c := range page {
			if localKey != "" && batchExactKey(c.Name) == localKey {
				exact[c.ID] = c
			}
		}
		ranked := rankCands(title, page)
		fresh := ranked[:0]
		for _, c := range ranked {
			if !seen[c.ID] {
				fresh = append(fresh, c)
				seen[c.ID] = true
			}
		}
		return coverHits(local, fresh, title)
	}
	for _, q := range queries {
		if hits, err = search(q); err != nil || len(hits) > 0 {
			return hits, false, err
		}
	}
	if !found && len(queries) > 0 {
		if words := strings.Fields(queries[0]); len(words) > 3 {
			if hits, err = search(strings.Join(words[:3], " ")); err != nil || len(hits) > 0 {
				return hits, false, err
			}
		}
	}
	if len(exact) == 1 {
		for _, c := range exact {
			c.TitleScore = 1
			return []boothCandidate{c}, false, nil
		}
	}
	return nil, false, nil
}

// coverHits：封面一致的候选（最接近的排前）。批量时先只比每个候选的第一张商品图，减轻图片服务器的负担；
// 名字像（≥ 0.5）却没对上的，再比卡片上其余几张，名字很像的还翻商品页比更多图（deepCovers）——
// 本地封面常常是某个模型的版本图，不是商品首图。
func coverHits(local []uint64, cands []boothCandidate, title string) ([]boothCandidate, error) {
	full := make([][]string, len(cands))
	for i := range cands {
		full[i] = cands[i].images
		if len(cands[i].images) > 1 {
			cands[i].images = cands[i].images[:1]
		}
	}
	compareCovers(local, cands)
	again := false
	for i := range cands {
		cands[i].images = nil
		if !cands[i].CoverMatch && len(full[i]) > 1 && matchScore(title, cands[i]) >= 0.5 {
			cands[i].images, again = full[i][1:], true
		}
	}
	if again {
		compareCovers(local, cands)
	}
	for i := range cands {
		cands[i].images = full[i]
	}
	if err := deepCovers(local, cands, title); err != nil {
		return nil, err
	}
	var hits []boothCandidate
	for _, c := range cands {
		if c.CoverMatch {
			c.TitleScore = matchScore(title, c)
			hits = append(hits, c)
		}
	}
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].CoverDist != hits[j].CoverDist {
			return hits[i].CoverDist < hits[j].CoverDist
		}
		return hits[i].TitleScore > hits[j].TitleScore
	})
	return hits, nil
}

// Only a full normalized name can produce a review-only suggestion.
func batchExactKey(title string) string {
	name := cleanQuery(title, nil)
	key := titleKey(name)
	if len(key) < 6 || len(strings.Fields(name)) < 2 && len(key) < 10 {
		return ""
	}
	return string(key)
}

func (lib *library) runBatchFind(b *batchFind, stop chan struct{}) {
	fails := 0
	sinceSave := 0
	finish := func(msg string) {
		b.mu.Lock()
		b.running, b.current, b.message, b.finished = false, "", msg, time.Now()
		b.mu.Unlock()
		lib.saveBatch()
	}
	for {
		select {
		case <-stop:
			finish("已停止")
			return
		default:
		}
		// BOOTH 暂停访问期间（其他 BOOTH 操作被拒绝过）：不停下，等暂停结束自动接着找
		lib.mu.RLock()
		pausedUntil, reason := lib.boothPausedUntil, lib.boothError
		lib.mu.RUnlock()
		if wait := time.Until(pausedUntil); wait > 0 {
			b.mu.Lock()
			b.message = fmt.Sprintf("BOOTH 暂时拒绝访问（%s），约 %d 分钟后自动接着找", strings.TrimSuffix(reason, "。"), int(wait.Minutes())+1)
			b.current = ""
			b.mu.Unlock()
			select {
			case <-stop:
				finish("已停止")
				return
			case <-time.After(min(wait, 15*time.Second)):
			}
			continue
		}
		b.mu.Lock()
		b.message = ""
		if b.pos >= len(b.queue) {
			b.mu.Unlock()
			finish("")
			return
		}
		id := b.queue[b.pos]
		b.mu.Unlock()

		lib.mu.RLock()
		item := lib.item(id)
		lib.mu.RUnlock()
		if item != nil && needsBooth(item) {
			b.mu.Lock()
			b.current = item.Title
			b.mu.Unlock()
			hits, noCover, err := lib.batchSearch(item)
			var fe *boothFetchError
			if errors.As(err, &fe) && fe.pause > 0 {
				// BOOTH 拒绝或连不上：暂停一会儿，这一个之后重试（不算找过）
				lib.mu.Lock()
				if time.Now().After(lib.boothPausedUntil) {
					lib.boothPausedUntil, lib.boothError = time.Now().Add(min(fe.pause, 10*time.Minute)), err.Error()
				}
				lib.mu.Unlock()
				continue
			}
			b.mu.Lock()
			switch {
			case err != nil:
				b.errors++
				fails++
			case noCover:
				b.skipped++
				fails = 0
			case len(hits) == 0:
				b.misses++
				fails = 0
			default:
				fails = 0
				lib.mu.RLock()
				path := treePath(item.Root, item.Dir)
				lib.mu.RUnlock()
				b.hits = append(b.hits, batchHit{ID: item.ID, Title: item.Title, Path: path, Cover: item.Cover,
					Cand: hits[0], TitleOnly: !hits[0].CoverMatch, TitleMatch: hits[0].TitleScore >= batchTitleMin, Others: len(hits) - 1})
			}
			if err == nil {
				b.done[id] = true
			}
			b.mu.Unlock()
			if fails >= batchMaxFails {
				b.mu.Lock()
				b.pos++
				b.mu.Unlock()
				finish("连续几次搜索失败，已停下：" + err.Error())
				return
			}
			if sinceSave++; sinceSave >= 5 {
				sinceSave = 0
				lib.saveBatch()
			}
		}
		b.mu.Lock()
		b.pos++
		b.mu.Unlock()
	}
}

/* ---------- 存盘：结果和找过的素材存在应用数据目录，重启、升级后还在 ---------- */

type batchSaved struct {
	Hits    []batchHit      `json:"hits"`
	Done    map[string]bool `json:"done"`
	Misses  int             `json:"misses"`
	Skipped int             `json:"skipped"`
	Errors  int             `json:"errors"`
	Total   int             `json:"total"`
	Pos     int             `json:"pos"`
	Message string          `json:"message,omitempty"`
	Rules   int             `json:"rules,omitempty"`
	Prior   int             `json:"prior,omitempty"`
}

// batchRules：找法的版本。找法改进后（搜索词、文件名商品号等）加一，旧版「找过没找到」的素材下次会重新找。
// 2：多个搜索词依次试、去版本号和模型名、文件名里的商品号、搜索包含成人商品（0.69.0）
// 3：驼峰拆分、带模型名、最后按作者 / 店铺名搜；每次读满 60 个候选按名称相似度排序再比封面（0.83.3，当时漏了加一）
// 4：双语标题分开检索，唯一同名商品可供人工核对。
const batchRules = 4

func (lib *library) saveBatch() {
	b := &lib.batch
	b.mu.Lock()
	data, err := json.Marshal(batchSaved{Hits: b.hits, Done: b.done, Misses: b.misses, Skipped: b.skipped, Errors: b.errors,
		Total: len(b.queue), Pos: b.pos, Message: b.message, Rules: batchRules, Prior: b.prior})
	b.mu.Unlock()
	if err == nil {
		err = writeBytesAtomic(lib.dataPath("batchfind.json"), data)
	}
	if err != nil {
		log.Printf("批量找 Booth 号：保存进度失败：%v", err)
	}
}

// loadBatch：启动时读回上次的结果。上次没找完的，点「继续」接着没找过的往下找。
func (lib *library) loadBatch() {
	data, err := os.ReadFile(lib.dataPath("batchfind.json"))
	if err != nil {
		return
	}
	var saved batchSaved
	if json.Unmarshal(data, &saved) != nil {
		return
	}
	b := &lib.batch
	b.mu.Lock()
	defer b.mu.Unlock()
	b.hits, b.done = saved.Hits, saved.Done
	if b.done == nil {
		b.done = map[string]bool{}
	}
	b.misses, b.skipped, b.errors, b.prior = saved.Misses, saved.Skipped, saved.Errors, saved.Prior
	// 进度条：上次的总数和找到的位置；没找完的提示接着找
	b.queue, b.pos = make([]string, saved.Total), min(saved.Pos, saved.Total)
	if saved.Rules < batchRules {
		// 找法改进了：之前找过没找到的都重新找（找到待确认的结果保留）
		b.done = map[string]bool{}
		for _, h := range b.hits { // 已经找到、等确认的不重复找
			b.done[h.ID] = true
		}
		b.queue, b.pos, b.misses, b.skipped, b.errors, b.prior = nil, 0, 0, 0, 0, 0
		b.message = "找法已支持日英分开搜索和同名候选核对：之前没找到的可以点「开始」重新找一遍"
	} else if saved.Pos < saved.Total {
		b.message = "应用重启过，上次没找完：点「继续」接着没找过的往下找"
	} else {
		b.message = saved.Message
	}
}

// handleBoothBatch：
//
//	GET  /api/booth-batch                      进度与结果
//	POST /api/booth-batch {action:"start", dir} 开始（dir 为空表示全部）；以前找过的跳过
//	POST /api/booth-batch {action:"restart", dir} 全部重找：忘掉以前「找过没找到」的记录（待确认的结果保留），从头找
//	POST /api/booth-batch {action:"stop"}
//	POST /api/booth-batch {action:"bind", ids}  绑定所选结果，随后在后台逐个补资料和商品图
func (lib *library) handleBoothBatch(w http.ResponseWriter, r *http.Request) {
	b := &lib.batch
	vis := lib.visibilityFor(r)
	snapshot := func() map[string]any {
		out := b.snapshot()
		if vis == nil || !vis.streamer {
			return out
		}
		lib.mu.RLock()
		defer lib.mu.RUnlock()
		hits := []batchHit{}
		for _, hit := range out["hits"].([]batchHit) {
			if vis.allows(lib, lib.item(hit.ID)) && vis.streamBoothVisible(lib, hit.Cand.ID, hit.Cand.Name) {
				hits = append(hits, hit)
			}
		}
		out["hits"], out["current"], out["message"] = hits, "", ""
		return out
	}
	if r.Method == http.MethodGet {
		writeJSON(w, 200, snapshot())
		return
	}
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]string{"error": "需要 GET 或 POST"})
		return
	}
	var body struct {
		Action string   `json:"action"`
		Dir    string   `json:"dir"`
		IDs    []string `json:"ids"`
		Rename bool     `json:"rename"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&body); err != nil {
		writeJSON(w, 400, map[string]string{"error": "请求格式错误"})
		return
	}
	switch body.Action {
	case "start", "restart":
		b.mu.Lock()
		if b.running {
			b.mu.Unlock()
			writeJSON(w, 200, snapshot())
			return
		}
		if b.done == nil || body.Action == "restart" {
			b.done = map[string]bool{}
			for _, h := range b.hits { // 已经找到、等确认的不重复找
				b.done[h.ID] = true
			}
		}
		done := b.done
		b.mu.Unlock()
		queue, prior := lib.batchQueue(strings.Trim(body.Dir, "/"), done, vis)
		b.mu.Lock()
		b.queue, b.pos, b.misses, b.skipped, b.errors, b.message, b.prior = queue, 0, 0, 0, 0, "", prior
		b.running, b.started = true, time.Now()
		b.stop = make(chan struct{})
		stop := b.stop
		b.mu.Unlock()
		go lib.runBatchFind(b, stop)
		writeJSON(w, 200, snapshot())
	case "stop":
		b.mu.Lock()
		if b.running && b.stop != nil {
			close(b.stop)
			b.stop = nil
		}
		b.mu.Unlock()
		writeJSON(w, 200, snapshot())
	case "bind":
		lib.batchBind(w, r, body.IDs, body.Rename && lib.canOrganize(r))
	default:
		writeJSON(w, 400, map[string]string{"error": "未知操作"})
	}
}

func (lib *library) batchBind(w http.ResponseWriter, r *http.Request, ids []string, rename bool) {
	b := &lib.batch
	want := map[string]bool{}
	for _, id := range ids {
		want[id] = true
	}
	b.mu.Lock()
	var chosen []batchHit
	kept := b.hits[:0:0]
	for _, h := range b.hits {
		if want[h.ID] {
			chosen = append(chosen, h)
		} else {
			kept = append(kept, h)
		}
	}
	b.mu.Unlock()

	var bound []*Item
	lib.mu.Lock()
	if lib.settings.BoothBinds == nil {
		lib.settings.BoothBinds = map[string]string{}
	}
	for _, h := range chosen {
		item := lib.item(h.ID)
		if item == nil || item.Booth != "" {
			continue
		}
		lib.settings.BoothBinds[bindKey(item)] = h.Cand.ID
		if rename {
			lib.holdForRenameLocked(item.ID) // 改名前后台别按旧文件名补说明和图
		}
		item.Booth = h.Cand.ID
		bound = append(bound, item)
	}
	lib.mu.Unlock()
	if len(bound) > 0 {
		if err := lib.saveSettings(); err != nil {
			writeJSON(w, 500, map[string]string{"error": "保存失败：" + err.Error()})
			return
		}
	}
	b.mu.Lock()
	b.hits = kept
	b.mu.Unlock()
	lib.saveBatch()
	if len(bound) > 0 {
		lib.note(r, "bind", fmt.Sprintf("批量绑定 Booth 号：%d 个素材", len(bound)))
		keys := make([]string, 0, len(bound))
		for _, item := range bound {
			keys = append(keys, "bind:"+bindKey(item))
		}
		lib.contrib(r, "bind", fmt.Sprintf("批量绑定 Booth 号：%d 个素材", len(bound)), lib.contribs.pts("bind"), keys, nil)
		matched := make([]string, 0, len(bound))
		for _, item := range bound {
			matched = append(matched, bindKey(item))
		}
		lib.touchMatch(matched...)
	}
	result := map[string]any{"ok": true, "bound": len(bound)}
	if rename && len(bound) > 0 {
		// 顺便改名：用搜索结果里的商品名；改好的扫描后按新名字补资料，没改成的照常补
		names := map[string]string{}
		for _, h := range chosen {
			names[h.ID] = h.Cand.Name
		}
		var reqs []boothRenameReq
		booths := map[string]string{}
		for _, item := range bound {
			reqs = append(reqs, boothRenameReq{item: item, booth: item.Booth, name: names[item.ID]})
			booths[item.ID] = item.Booth
		}
		done, skipped, err := lib.renameForBooth(reqs)
		if err != nil {
			result["renameError"] = err.Error()
		}
		if len(skipped) > 0 {
			result["renameSkipped"] = skipped
		}
		if len(done) > 0 {
			lib.tagMoves(r, renameBatchIDs(done)...)
			lib.note(r, "rename", fmt.Sprintf("按 BOOTH 商品名改名：%d 个素材", len(done)))
			lib.carryKeys(done, booths)
			renamed := map[string]bool{}
			for _, d := range done {
				renamed[d.ID] = true
				lib.queueRefresh(d.newKey, booths[d.ID])
			}
			kept := bound[:0:0]
			for _, item := range bound {
				if !renamed[item.ID] {
					kept = append(kept, item)
				}
			}
			bound = kept
			lib.scheduleUploadRescan()
		}
		result["renamed"] = len(done)
	}
	for _, item := range bound {
		lib.releaseRename(item.ID) // 没改成（或没要求改名）的放开，按原名补
	}
	go lib.fillBound(bound)
	writeJSON(w, 200, result)
}

// fillBound：批量绑定后逐个抓商品资料、写回下载说明、下载商品图（都按平常的节奏），最后重新匹配一次。
func (lib *library) fillBound(items []*Item) {
	if len(items) == 0 {
		return
	}
	for _, item := range items {
		if err := lib.fetchAndStore(item.Booth); err != nil {
			continue // 后台会照常重试
		}
		lib.mu.Lock()
		delete(lib.coverTried, item.ID)
		delete(lib.galleryTried, galleryKey(item))
		info := lib.boothCache[item.Booth]
		gone := info != nil && info.Status == "gone"
		if info != nil {
			delete(info.GalleryDone, galleryKey(item))
			info.NoteDone = false
		}
		lib.mu.Unlock()
		if !gone {
			lib.writeNotesFor(item.Booth)
			_ = lib.fillGallery(item)
		}
	}
	lib.saveBooth()
	lib.rematch()
}

// batchAlive：结果里的素材还在、还没有商品号。
func (lib *library) batchAlive(id string) bool {
	lib.mu.RLock()
	defer lib.mu.RUnlock()
	item := lib.item(id)
	return item != nil && needsBooth(item)
}
