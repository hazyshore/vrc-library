package main

import (
	"fmt"
	"log"
	"os"
	"time"
)

// 扫描流程：一次「扫描」可能连扫几轮，直到资源库不再变化才算完成。
//   - 导入大量素材时文件还在陆续写入：每轮扫完都和上一轮比对素材数、文件数与总大小，
//     还在变就等一会儿（8 秒起，逐轮加长到 30 秒）再扫，直到两轮结果一致。
//   - 扫描进行中又有扫描请求（移动、切回窗口发现改动等）时不丢弃，记下来，本轮结束后立即再扫一轮。
//   - 每轮扫描时持有 fileOpsMu，移动、删除等文件操作排在这一轮之后，索引不会读到搬了一半的素材。
//   - 扫描期间（含两轮之间的等待）后台的压缩包读取与 BOOTH 补充都暂停，避免抢硬盘、读到写了一半的文件；
//     全部扫完后再开始，并且优先处理这次新增的素材。

const maxScanRounds = 60

var (
	settleFirst = 8 * time.Second
	settleMax   = 30 * time.Second
)

// scanSummary：最近一次完成的扫描（可能包含多轮）。
type scanSummary struct {
	Added   int       `json:"added"`
	Removed int       `json:"removed"`
	Rounds  int       `json:"rounds"`
	Took    float64   `json:"took"`
	At      time.Time `json:"at"`
}

// indexSig：素材数、压缩包数、压缩包总大小。文件还在复制时大小会变，用来判断导入是否已经结束。
// 不算图片和说明：应用自己补的图、写的说明不应被当成还在导入。
func indexSig(index *Index) [3]int64 {
	var sig [3]int64
	if index == nil {
		return sig
	}
	sig[0] = int64(len(index.Items))
	for _, item := range index.Items {
		sig[1] += int64(len(item.Files))
		for _, f := range item.Files {
			sig[2] += f.Size
		}
	}
	return sig
}

// moveRescanDelay：移动后等这么久没有新的移动再扫描。连续整理一批时只扫一次，中途也不会撞上扫描要排队等；
// 这段时间里索引已经按移动结果改好了（fileops.go patchMovedLocked），列表、再次移动都按新位置来。
var moveRescanDelay = 3 * time.Second

func (lib *library) rescanSoon() {
	lib.mu.Lock()
	defer lib.mu.Unlock()
	if lib.rescanTimer != nil {
		lib.rescanTimer.Stop()
	}
	lib.rescanWait = true
	var timer *time.Timer
	timer = time.AfterFunc(moveRescanDelay, func() {
		lib.mu.Lock()
		current := lib.rescanTimer == timer
		lib.mu.Unlock()
		if current {
			lib.rescan()
		}
	})
	lib.rescanTimer = timer
}

func (lib *library) rescan() {
	lib.mu.Lock()
	if lib.rescanTimer != nil { // 等着的延迟扫描由这一次代替
		lib.rescanTimer.Stop()
		lib.rescanTimer, lib.rescanWait = nil, false
	}
	if lib.scanning || lib.settling {
		lib.rescanQueued = true
		lib.mu.Unlock()
		select { // 正在等待下一轮时，立即开始
		case lib.settleWake <- struct{}{}:
		default:
		}
		return
	}
	lib.scanning, lib.scanErr = true, ""
	lib.scanStarted = time.Now()
	start := lib.index
	full := lib.fullNext
	lib.fullNext = false
	if lib.dirCache == nil {
		lib.dirCache = &dirCache{entries: map[string]*dirCacheEntry{}}
	}
	cache := lib.dirCache
	lib.mu.Unlock()

	startIDs := map[string]bool{}
	if start != nil {
		for _, item := range start.Items {
			startIDs[item.ID] = true
		}
	}
	delay := settleFirst
	round := 0
	reused, read := 0, 0
	var index *Index
	for {
		round++
		// 扫描这一轮期间不做文件操作：移动到一半时读文件夹，会把同一个素材读成两半
		// （压缩包已在新位置、图片还在原位置），再按这份索引移动就会落下文件。
		fileOpsMu.Lock()
		lib.mu.Lock()
		lib.scanning, lib.settling = true, false
		lib.walked, lib.scanRound, lib.rescanQueued = 0, round, false
		previous := lib.index
		lib.mu.Unlock()

		opts := lib.scanOptions()
		opts.BoothImages = lib.boothImageCatalog()
		cache.full = full && round == 1
		opts.Cache = cache
		index = scanLibrary(lib.rootPaths(), previous, func(n int) {
			lib.mu.Lock()
			lib.walked = n
			lib.mu.Unlock()
		}, opts)
		cache.entries, cache.next = cache.next, nil
		reused, read = reused+cache.Reused, read+cache.Read
		fresh := map[string]bool{}
		if start != nil {
			for _, item := range index.Items {
				if !startIDs[item.ID] {
					fresh[item.ID] = true
				}
			}
		}
		lib.mu.Lock()
		lib.fresh = fresh
		lib.mu.Unlock()
		migratedDates := restoreMigrationDates(lib.dataDir, index)
		lib.install(index)
		if err := writeJSONAtomic(lib.indexPath(), index); err != nil {
			lib.mu.Lock()
			lib.scanErr = "索引保存失败：" + err.Error()
			lib.mu.Unlock()
		} else if migratedDates {
			_ = os.Remove(lib.dataPath("migration-dates.json"))
		}

		lib.mu.Lock()
		queued := lib.rescanQueued
		lib.scanning, lib.settling = false, true // 两轮之间允许移动等操作
		lib.mu.Unlock()
		fileOpsMu.Unlock()
		if queued {
			continue
		}
		if round >= maxScanRounds || lib.autoSyncOff() {
			break
		}
		stable := previous == nil || indexSig(previous) == indexSig(index)
		if stable && !lib.changedOnDisk() {
			break
		}
		lib.mu.Lock()
		lib.settleUntil = time.Now().Add(delay)
		lib.mu.Unlock()
		log.Printf("资源库还在变化，%.0f 秒后再扫一轮（第 %d 轮）", delay.Seconds(), round+1)
		select {
		case <-lib.settleWake:
		case <-time.After(delay):
		}
		if delay *= 2; delay > settleMax {
			delay = settleMax
		}
	}

	summary := scanSummary{Rounds: round, Took: time.Since(lib.scanStarted).Seconds(), At: time.Now()}
	if start != nil {
		present := map[string]bool{}
		for _, item := range index.Items {
			present[item.ID] = true
			if !startIDs[item.ID] {
				summary.Added++
			}
		}
		for id := range startIDs {
			if !present[id] {
				summary.Removed++
			}
		}
	}
	lib.mu.Lock()
	lib.scanning, lib.settling = false, false
	lib.lastScan = &summary
	// An append during the last settling check can arrive after the scan
	// decided to finish. Pick it up even with automatic scanning disabled.
	rootsChanged := !sameRoots(index.Roots, lib.rootPaths())
	lib.mu.Unlock()
	if rootsChanged {
		go lib.rescan()
	}
	lib.requestAnalyze()
	select {
	case lib.packagePreviewWake <- struct{}{}:
	default:
	}
	select { // 扫描完成后开始后台补充
	case lib.boothWake <- struct{}{}:
	default:
	}
	lib.support.record(fmt.Sprintf("扫描完成 · %d 项 · %d 个读取错误 · %.1f 秒", len(index.Items), len(index.Errors), summary.Took))
	log.Printf("扫描完成：%d 项，新增 %d、移除 %d，共 %d 轮，用时 %.1f 秒（重新读取 %d 个文件夹，%d 个未变直接复用）",
		len(index.Items), summary.Added, summary.Removed, round, summary.Took, read, reused)
}

// scanBusy：扫描中或两轮之间的等待中，后台任务暂停。
func (lib *library) scanBusy() bool {
	lib.mu.RLock()
	defer lib.mu.RUnlock()
	return lib.scanning || lib.settling
}

// workOrder：后台任务处理素材的顺序，本次新增的排在前面。调用方需持有锁。
func workOrder(items []*Item, fresh map[string]bool) []*Item {
	if len(fresh) == 0 {
		return items
	}
	order := make([]*Item, 0, len(items))
	for _, item := range items {
		if fresh[item.ID] {
			order = append(order, item)
		}
	}
	for _, item := range items {
		if !fresh[item.ID] {
			order = append(order, item)
		}
	}
	return order
}

// freshState：新增素材的后台补充进度。调用方需持有读锁。
func (lib *library) freshState() map[string]any {
	if len(lib.fresh) == 0 || lib.index == nil {
		return nil
	}
	total, booth, boothDoneN := 0, 0, 0
	for _, item := range lib.order {
		if !lib.fresh[item.ID] {
			break
		}
		total++
		if item.Booth != "" {
			booth++
			if boothDone(lib.boothCache[item.Booth]) {
				boothDoneN++
			}
		}
	}
	return map[string]any{"total": total, "booth": booth, "boothDone": boothDoneN}
}
