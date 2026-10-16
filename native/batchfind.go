package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
)

// 批量找 Booth 号：后台逐个搜索「没有 Booth 号」的素材（与其他 BOOTH 访问共用每 3 秒 1 次的节奏），
// 把有候选封面和本地预览图一致的汇总成表；标题也相符的默认勾选，由用户确认后一次绑定。
// 没有预览图的素材比对不了封面，直接跳过。结果只存在内存里，应用重启后重新找。

const (
	batchTitleMin = 0.6 // 标题相符：本地精简标题的字大多出现在商品名里
	batchMaxFails = 3   // 连续这么多次搜索失败就停下
)

type batchHit struct {
	ID         string         `json:"id"`
	Title      string         `json:"title"`
	Path       string         `json:"path"`
	Cover      string         `json:"cover"`
	Cand       boothCandidate `json:"cand"`
	TitleMatch bool           `json:"titleMatch"`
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
	errors   int
	message  string // 停下的原因
	started  time.Time
	finished time.Time
}

func (b *batchFind) snapshot() map[string]any {
	b.mu.Lock()
	defer b.mu.Unlock()
	hits := b.hits
	if hits == nil {
		hits = []batchHit{}
	}
	return map[string]any{
		"running": b.running, "total": len(b.queue), "done": b.pos, "current": b.current,
		"hits": hits, "misses": b.misses, "skipped": b.skipped, "errors": b.errors, "message": b.message,
	}
}

// batchQueue：dir 下（空为全部）有压缩包、没有商品号、本次还没找过的素材，按最近入库排在前。
func (lib *library) batchQueue(dir string, done map[string]bool) []string {
	lib.mu.RLock()
	defer lib.mu.RUnlock()
	if lib.index == nil {
		return nil
	}
	var items []*Item
	for _, item := range lib.index.Items {
		if !needsBooth(item) || done[item.ID] {
			continue
		}
		if dir != "" {
			if p := treePath(item.Root, item.Dir); p != dir && !strings.HasPrefix(p, dir+"/") {
				continue
			}
		}
		items = append(items, item)
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].Added > items[j].Added })
	ids := make([]string, len(items))
	for i, item := range items {
		ids[i] = item.ID
	}
	return ids
}

// batchSearch 找一个素材：返回封面一致的候选（最接近的排前）；没有预览图时 noCover 为真。
func (lib *library) batchSearch(item *Item) (hits []boothCandidate, noCover bool, err error) {
	local := lib.localCoverHashes(item)
	if len(local) == 0 {
		return nil, true, nil
	}
	query := searchQuery(item)
	if query == "" {
		return nil, false, nil
	}
	cands, err := searchBooth(query)
	if err == nil && len(cands) == 0 {
		if words := strings.Fields(query); len(words) > 3 {
			cands, err = searchBooth(strings.Join(words[:3], " "))
		}
	}
	if err != nil {
		return nil, false, err
	}
	// 批量时每个候选只比第一张商品图，减轻图片服务器的负担
	for i := range cands {
		if len(cands[i].images) > 1 {
			cands[i].images = cands[i].images[:1]
		}
	}
	compareCovers(local, cands)
	for _, c := range cands {
		if c.CoverMatch {
			c.TitleScore = titleScore(query, c.Name)
			hits = append(hits, c)
		}
	}
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].CoverDist != hits[j].CoverDist {
			return hits[i].CoverDist < hits[j].CoverDist
		}
		return hits[i].TitleScore > hits[j].TitleScore
	})
	return hits, false, nil
}

func (lib *library) runBatchFind(b *batchFind, stop chan struct{}) {
	fails := 0
	finish := func(msg string) {
		b.mu.Lock()
		b.running, b.current, b.message, b.finished = false, "", msg, time.Now()
		b.mu.Unlock()
	}
	for {
		select {
		case <-stop:
			finish("已停止")
			return
		default:
		}
		lib.mu.RLock()
		paused := time.Now().Before(lib.boothPausedUntil)
		lib.mu.RUnlock()
		if paused {
			finish("BOOTH 暂时拒绝访问，已停下，过一会儿再继续")
			return
		}
		b.mu.Lock()
		if b.pos >= len(b.queue) {
			b.mu.Unlock()
			finish("")
			return
		}
		id := b.queue[b.pos]
		b.mu.Unlock()

		lib.mu.RLock()
		item := lib.byID[id]
		lib.mu.RUnlock()
		if item != nil && needsBooth(item) {
			b.mu.Lock()
			b.current = item.Title
			b.mu.Unlock()
			hits, noCover, err := lib.batchSearch(item)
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
					Cand: hits[0], TitleMatch: hits[0].TitleScore >= batchTitleMin, Others: len(hits) - 1})
			}
			if err == nil {
				b.done[id] = true
			}
			b.mu.Unlock()
			var fe *boothFetchError
			refused := errors.As(err, &fe) && fe.pause >= 30*time.Minute // 429 / 403：BOOTH 拒绝请求，立即停下
			if fails >= batchMaxFails || refused {
				msg := "连续几次搜索失败，已停下：" + err.Error()
				if refused {
					msg = err.Error() + "；已停下，之后点「继续」接着找"
				}
				if fe != nil && fe.pause > 0 {
					lib.mu.Lock()
					lib.boothPausedUntil = time.Now().Add(fe.pause)
					lib.boothError = err.Error()
					lib.mu.Unlock()
				}
				b.mu.Lock()
				b.pos++
				b.mu.Unlock()
				finish(msg)
				return
			}
		}
		b.mu.Lock()
		b.pos++
		b.mu.Unlock()
	}
}

// handleBoothBatch：
//
//	GET  /api/booth-batch                      进度与结果
//	POST /api/booth-batch {action:"start", dir} 开始（dir 为空表示全部）；本次已找过的跳过
//	POST /api/booth-batch {action:"stop"}
//	POST /api/booth-batch {action:"bind", ids}  绑定所选结果，随后在后台逐个补资料和商品图
func (lib *library) handleBoothBatch(w http.ResponseWriter, r *http.Request) {
	b := &lib.batch
	if r.Method == http.MethodGet {
		writeJSON(w, 200, b.snapshot())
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
	case "start":
		b.mu.Lock()
		if b.running {
			b.mu.Unlock()
			writeJSON(w, 200, b.snapshot())
			return
		}
		if b.done == nil {
			b.done = map[string]bool{}
		}
		done := b.done
		b.mu.Unlock()
		queue := lib.batchQueue(strings.Trim(body.Dir, "/"), done)
		b.mu.Lock()
		b.queue, b.pos, b.misses, b.skipped, b.errors, b.message = queue, 0, 0, 0, 0, ""
		b.running, b.started = true, time.Now()
		b.stop = make(chan struct{})
		stop := b.stop
		b.mu.Unlock()
		go lib.runBatchFind(b, stop)
		writeJSON(w, 200, b.snapshot())
	case "stop":
		b.mu.Lock()
		if b.running && b.stop != nil {
			close(b.stop)
			b.stop = nil
		}
		b.mu.Unlock()
		writeJSON(w, 200, b.snapshot())
	case "bind":
		lib.batchBind(w, body.IDs, body.Rename && lib.canOrganize(r))
	default:
		writeJSON(w, 400, map[string]string{"error": "未知操作"})
	}
}

func (lib *library) batchBind(w http.ResponseWriter, ids []string, rename bool) {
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
		item := lib.byID[h.ID]
		if item == nil || item.Booth != "" {
			continue
		}
		lib.settings.BoothBinds[bindKey(item)] = h.Cand.ID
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
