package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"
)

type productArchiveJob struct {
	booth                       string
	check, coverOnly, automatic bool
	id, source                  string
	force                       bool
}
type productJobs struct {
	retries       map[string]productRetry
	coverChecks   map[string]string
	checked       int
	lastCheck     time.Time
	mu            sync.Mutex
	wake          chan struct{}
	prune         chan struct{}
	jobs          []productArchiveJob
	cancel        context.CancelFunc
	active        string
	saved, failed int
	lastError     string
	cacheBytes    int64
	cleanMu       sync.Mutex
}

func (s *settings) productOffline() bool {
	// 其他商店默认保存离线资料，独立于 BOOTH 的下载说明写回选项。
	return s.StoreOffline == nil || *s.StoreOffline
}

func (s *settings) productLimit() int {
	if s.StoreCacheMiB <= 0 {
		return 1024
	}
	return s.StoreCacheMiB
}

func (lib *library) startProductJobs(ctx context.Context) {
	q := &lib.products
	q.wake = make(chan struct{}, 1)
	q.prune = make(chan struct{}, 1)
	go func() {
		maintenance := time.NewTicker(recheckSpace)
		defer maintenance.Stop()
		tick := time.NewTicker(6 * time.Hour)
		defer tick.Stop()
		lib.cleanProductCache(false)
		var clean <-chan time.Time
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-maintenance.C:
				lib.nextProductMaintenance(now)
			case <-tick.C:
				lib.cleanProductCache(false)
			case <-q.prune:
				if clean == nil {
					clean = time.After(3 * time.Second)
				}
			case <-clean:
				clean = nil
				lib.cleanProductCache(false)
			case <-q.wake:
				lib.nextProductJob(ctx)
			}
		}
	}()
}

func (q *productJobs) scheduleClean() {
	select {
	case q.prune <- struct{}{}:
	default:
	}
}
func (q *productJobs) signal() {
	select {
	case q.wake <- struct{}{}:
	default:
	}
}
func (q *productJobs) stop() {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.jobs = nil
	if q.cancel != nil {
		q.cancel()
	}
}

func (lib *library) queueProduct(id string, force bool) {
	if lib.products.wake == nil {
		return
	}
	lib.mu.RLock()
	defer lib.mu.RUnlock()
	if !lib.settings.productOffline() && !lib.coverNeededLocked(lib.item(id)) {
		return
	}
	t, ok := lib.archiveTargetLocked(lib.item(id))
	if !ok || t.source.Details == nil {
		return
	}
	q := &lib.products
	q.mu.Lock()
	defer q.mu.Unlock()
	for i, j := range q.jobs {
		if j.id == id {
			q.jobs[i] = productArchiveJob{id: id, source: t.source.ID, force: force || j.force}
			return
		}
	}
	q.jobs = append(q.jobs, productArchiveJob{id: id, source: t.source.ID, force: force})
	q.signal()
}

func (lib *library) fillProductArchives() error {
	lib.mu.RLock()
	defer lib.mu.RUnlock()
	if !lib.settings.productOffline() {
		return errors.New("请先开启其他商店离线保存")
	}
	if lib.index == nil || lib.scanning {
		return errors.New("请等素材扫描结束再补齐")
	}
	q := &lib.products
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.jobs) > 0 || q.cancel != nil {
		return errors.New("已有任务正在运行")
	}
	q.saved, q.checked, q.failed, q.lastError = 0, 0, 0, ""
	for _, it := range lib.index.Items {
		if t, ok := lib.archiveTargetLocked(it); ok {
			q.jobs = append(q.jobs, productArchiveJob{id: it.ID, source: t.source.ID})
		}
	}
	if len(q.jobs) == 0 {
		return errors.New("没有可补齐的已绑定商品")
	}
	q.signal()
	return nil
}

type productRetry struct {
	job productArchiveJob
	at  time.Time
}

func (lib *library) coverNeededLocked(item *Item) bool {
	return item != nil && item.Booth == "" && item.Source != nil && item.Cover == "" && len(item.Images) == 0 &&
		lib.settings.BoothEnabled && !lib.settings.NoCoverFill && productCover(*item.Source) != ""
}

// 空闲时每轮只派一项。BOOTH 保留原有抓取队列、站点节流和下载说明回写。
func (lib *library) nextProductMaintenance(now time.Time) {
	lib.mu.RLock()
	defer lib.mu.RUnlock()
	if lib.scanning || lib.settling || lib.index == nil || !lib.settings.BoothEnabled {
		return
	}
	q := &lib.products
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.cancel != nil || len(q.jobs) > 0 {
		return
	}
	enqueue := func(j productArchiveJob) { q.jobs = append(q.jobs, j); q.signal() }
	for id, failure := range q.retries {
		if !now.Before(failure.at) {
			delete(q.retries, id)
			enqueue(failure.job)
			return
		}
	}
	if q.coverChecks == nil {
		q.coverChecks = map[string]string{}
	}
	for _, item := range lib.order {
		if item.Source == nil || item.Booth != "" {
			continue
		}
		if _, skip := q.retries[item.ID]; skip {
			continue
		}
		t, ok := lib.archiveTargetLocked(item)
		if !ok {
			continue
		}
		d := t.source.Details
		j := productArchiveJob{id: item.ID, source: t.source.ID, automatic: true}
		if d == nil || (d.Fetched <= now.Add(-recheckAge).Unix() && !lib.settings.NoRecheck) {
			j.check = true
			enqueue(j)
			return
		}
		if !d.Gone && lib.coverNeededLocked(item) && q.coverChecks[item.ID] != t.source.ID {
			q.coverChecks[item.ID] = t.source.ID
			j.coverOnly = true
			enqueue(j)
			return
		}
	}
}

func (lib *library) queueProductChecks(retry bool) error {
	lib.mu.Lock()
	defer lib.mu.Unlock()
	if lib.index == nil || lib.scanning {
		return errors.New("请等扫描结束再检查商品")
	}
	q := &lib.products
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.jobs) > 0 || q.cancel != nil {
		return errors.New("已有商品任务正在运行")
	}
	q.saved, q.checked, q.failed, q.lastError = 0, 0, 0, ""
	if retry {
		for id, issue := range lib.boothWriteIssues {
			issue.retryAt = time.Time{}
			lib.boothWriteIssues[id] = issue
			delete(lib.coverTried, id.item)
			delete(lib.galleryTried, id.item)
		}
		for _, job := range q.retries {
			q.jobs = append(q.jobs, job.job)
		}
		q.retries = nil
		select {
		case lib.boothWake <- struct{}{}:
		default:
		}
	} else {
		seen := map[string]bool{}
		for _, it := range lib.index.Items {
			if it.Booth != "" {
				if !seen[it.Booth] {
					seen[it.Booth] = true
					q.jobs = append(q.jobs, productArchiveJob{id: it.ID, booth: it.Booth, check: true})
				}
			} else if t, ok := lib.archiveTargetLocked(it); ok {
				q.jobs = append(q.jobs, productArchiveJob{id: it.ID, source: t.source.ID, check: true})
			}
		}
		if len(q.jobs) == 0 {
			return errors.New("尚无已绑定的商品")
		}
	}
	q.signal()
	return nil
}

func (lib *library) nextProductJob(parent context.Context) {
	q := &lib.products
	q.mu.Lock()
	if len(q.jobs) == 0 || parent.Err() != nil {
		q.mu.Unlock()
		return
	}
	j := q.jobs[0]
	q.jobs = q.jobs[1:]
	ctx, cancel := context.WithCancel(parent)
	q.cancel = cancel
	q.mu.Unlock()
	saved, checked, err := lib.runProductJob(ctx, j)
	q.mu.Lock()
	if ctx.Err() == nil && !errors.Is(err, errSourceSkip) {
		if checked {
			q.checked++
		}
		if saved {
			q.saved++
		}
		if err != nil {
			q.failed++
			delay := 10 * time.Minute
			if isPermissionError(err) {
				delay = 30 * time.Minute
				err = errors.New("无法写入，请检查授权目录及文件的读写权限")
			}
			q.lastError = fmt.Sprintf("%s · %v", q.active, err)
			if q.retries == nil {
				q.retries = map[string]productRetry{}
			}
			q.retries[j.id] = productRetry{j, time.Now().Add(delay)}
		} else {
			delete(q.retries, j.id)
			if len(q.retries) == 0 {
				q.failed = 0
				q.lastError = ""
			}
		}
	}
	cancel()
	q.cancel = nil
	q.active = ""
	flushBooth := j.booth != "" && (len(q.jobs) == 0 || q.jobs[0].booth == "")
	if saved || checked {
		lib.catalogRevision.Add(1)
	}
	if len(q.jobs) > 0 {
		q.signal()
	} else {
		q.scheduleClean()
	}
	q.mu.Unlock()
	if flushBooth {
		lib.flushProductBooth(true)
	}
}

func (lib *library) runProductJob(ctx context.Context, j productArchiveJob) (bool, bool, error) {
	q := &lib.products
	resolve := func() (archiveTarget, bool) {
		lib.mu.RLock()
		defer lib.mu.RUnlock()
		it := lib.item(j.id)
		t, ok := lib.archiveTargetLocked(it)
		if !ok || t.source.ID != j.source || (j.automatic && !lib.settings.BoothEnabled) {
			return archiveTarget{}, false
		}
		t.coverOnly = j.coverOnly || !t.enabled
		return t, true
	}
	t, ok := resolve()
	if !ok && j.booth == "" {
		return false, false, errSourceSkip
	}
	q.mu.Lock()
	q.active = firstNonEmpty(t.source.Name, t.source.URL, "BOOTH #"+j.booth)
	q.mu.Unlock()
	if j.check || t.source.Details == nil {
		if wait := time.Until(q.lastCheck.Add(3 * time.Second)); wait > 0 {
			select {
			case <-ctx.Done():
				return false, false, ctx.Err()
			case <-time.After(wait):
			}
		}
		q.lastCheck = time.Now()
		if j.booth != "" {
			lib.mu.RLock()
			it := lib.item(j.id)
			valid := it != nil && it.Booth == j.booth
			paused := time.Now().Before(lib.boothPausedUntil)
			lib.mu.RUnlock()
			if !valid {
				return false, false, errSourceSkip
			}
			if paused {
				return false, false, errors.New("BOOTH 访问暂停，稍后重试")
			}
			if err := lib.fetchAndStore(j.booth); err != nil {
				return false, false, err
			}
			lib.buildUpdates()
			lib.flushProductBooth(false)
			lib.writeNotesFor(j.booth)
			select {
			case lib.boothWake <- struct{}{}:
			default:
			}
			return false, true, nil
		}
		if err := lib.checkExternalProduct(ctx, t); err != nil {
			return false, false, err
		}
		t, ok = resolve()
		if !ok {
			return false, false, errSourceSkip
		}
	}
	if t.source.Details == nil || t.source.Details.Gone {
		return false, true, nil
	}
	if t.coverOnly {
		lib.mu.RLock()
		need := lib.coverNeededLocked(lib.item(t.id))
		lib.mu.RUnlock()
		if !need {
			return false, j.check, nil
		}
		if !j.force && !j.check && t.checkBase() == nil {
			if m, err := readProductManifest(t.dir()); err == nil && m.Source == t.source.ID && archiveImage(t.dir(), m.Files[productCover(t.source)]) != "" {
				return false, false, nil
			}
		}
	}
	err := lib.archiveProduct(ctx, t, j.force)
	return err == nil, j.check, err
}

func (lib *library) handleProductArchive(w http.ResponseWriter, r *http.Request) {
	q := &lib.products
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == http.MethodPost {
		var b struct{ Action string }
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&b) != nil {
			writeJSON(w, 400, map[string]string{"error": "需要有效操作"})
			return
		}
		switch b.Action {
		case "check", "retry":
			if err := lib.queueProductChecks(b.Action == "retry"); err != nil {
				writeJSON(w, 409, map[string]string{"error": err.Error()})
				return
			}
		case "fill":
			if err := lib.fillProductArchives(); err != nil {
				writeJSON(w, 409, map[string]string{"error": err.Error()})
				return
			}
		case "stop":
			q.stop()
		case "clean":
			lib.cleanProductCache(true)
		default:
			writeJSON(w, 400, map[string]string{"error": "未知操作"})
			return
		}
	} else if r.Method != http.MethodGet {
		http.Error(w, "GET or POST", 405)
		return
	}
	q.mu.Lock()
	state := map[string]any{"pending": len(q.jobs), "checked": q.checked, "retry": len(q.retries), "active": q.active, "running": q.cancel != nil || len(q.jobs) > 0, "saved": q.saved, "failed": q.failed, "error": q.lastError, "bytes": q.cacheBytes}
	q.mu.Unlock()
	writeJSON(w, 200, state)
}

func (lib *library) flushProductBooth(last bool) {
	lib.mu.Lock()
	save := lib.boothSinceSave >= 20 || (last && lib.boothSinceSave > 0)
	if save {
		lib.boothSinceSave = 0
	}
	lib.mu.Unlock()
	if save {
		lib.saveBooth()
	}
}
