package main

import (
	"log"
	"net/http"
	"os"
	"sync/atomic"
	"time"
)

// 发现文件管理里的改动：扫描时记下每个分类文件夹自身的修改时间（新建、移入、移出、改名都会改变它），
// 之后只比对这些文件夹的修改时间，不读素材内容，有变化就重新扫描。
// 每 2 分钟比对一次，最近 30 分钟有人用过应用才比对，免得一直唤醒硬盘；切回应用窗口时前端也会立即请求比对。

const (
	watchInterval = 2 * time.Minute
	watchIdle     = 30 * time.Minute
)

var lastSeen atomic.Int64 // 最近一次网页请求的时间

// ownWrites：应用正在往素材文件夹里写文件（补图、写说明）的数量。写的过程中文件夹修改时间会变，
// 写完才用 touchWatch 记下新时间；这段时间里不比对，免得把自己的写入当成外部改动。
var ownWrites atomic.Int32

func beginOwnWrite() { ownWrites.Add(1) }
func endOwnWrite()   { ownWrites.Add(-1) }

func (lib *library) watchLoop() {
	ticker := time.NewTicker(watchInterval)
	defer ticker.Stop()
	for range ticker.C {
		if time.Since(time.Unix(lastSeen.Load(), 0)) > watchIdle || lib.autoSyncOff() {
			continue
		}
		if lib.changedOnDisk() {
			log.Printf("发现资源库有改动，重新扫描")
			lib.rescan()
		}
	}
}

// changedOnDisk：比对扫描时记下的分类文件夹修改时间。扫描进行中时不比对。
func (lib *library) changedOnDisk() bool {
	if ownWrites.Load() > 0 {
		return false
	}
	lib.mu.RLock()
	if lib.index == nil || lib.scanning || len(lib.index.Watch) == 0 {
		lib.mu.RUnlock()
		return false
	}
	watch := make(map[string]int64, len(lib.index.Watch)) // 复制一份：touchWatch 会在别的协程里改原表
	for k, v := range lib.index.Watch {
		watch[k] = v
	}
	roots := lib.rootPaths()
	lib.mu.RUnlock()
	for key, mtime := range watch {
		root, rel, err := lib.parseTreePath(key)
		if err != nil {
			continue
		}
		info, err := os.Stat(displayPath(roots[root], rel))
		if err != nil || info.ModTime().UnixNano() != mtime {
			return true
		}
	}
	return false
}

func (lib *library) autoSyncOff() bool {
	lib.mu.RLock()
	defer lib.mu.RUnlock()
	return lib.settings.NoAutoSync
}

// touchWatch：应用自己写了文件（补写说明、补预览图）后，更新这个文件夹记下的修改时间，免得被当成外部改动。
func (lib *library) touchWatch(root int, rel string) {
	lib.mu.Lock()
	defer lib.mu.Unlock()
	if lib.index == nil || root >= len(lib.rootPaths()) {
		return
	}
	key := treePath(root, rel)
	if _, ok := lib.index.Watch[key]; !ok {
		return
	}
	if info, err := os.Stat(displayPath(lib.rootPaths()[root], rel)); err == nil {
		lib.index.Watch[key] = info.ModTime().UnixNano()
	}
}

// handleCheck：前端切回窗口时调用；有改动就开始重新扫描。
func (lib *library) handleCheck(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]string{"error": "需要 POST"})
		return
	}
	changed := !lib.autoSyncOff() && lib.changedOnDisk()
	if changed {
		go lib.rescan()
	}
	writeJSON(w, 200, map[string]bool{"changed": changed})
}
