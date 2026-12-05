package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path"
	"sort"
	"time"
)

// 统一文件名：落单图片因为名字被截短或多出一截才并进压缩包的（见 attachLooseImages），
// 把图片和它的下载说明改成压缩包的名字，以后在文件管理里也能一眼看出是一组。
// 只在原文件夹里改名，不动压缩包；每个授权目录记一批移动记录，可以撤销。

func (lib *library) renameCount() int {
	n := 0
	for _, item := range lib.index.Items {
		if len(item.Renames) > 0 {
			n++
		}
	}
	return n
}

// handleFixNames：POST /api/fix-names {ids}；ids 为空表示全部。
func (lib *library) handleFixNames(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]string{"error": "需要 POST"})
		return
	}
	var body struct {
		IDs []string `json:"ids"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&body); err != nil {
		writeJSON(w, 400, map[string]string{"error": "请求格式错误"})
		return
	}
	batches, renamed, skipped, err := lib.fixNames(body.IDs)
	if err != nil && renamed == 0 {
		writeJSON(w, 409, map[string]string{"error": err.Error()})
		return
	}
	ids := []string{}
	for _, b := range batches {
		ids = append(ids, b.ID)
	}
	if renamed > 0 {
		lib.tagMoves(r, ids...)
		lib.note(r, "rename", fmt.Sprintf("统一文件名：%d 个素材", renamed))
		for _, b := range batches { // 每批单独记，撤销哪批就扣哪批
			lib.contrib(r, "fix", "统一文件名："+moveSummary(b), lib.contribs.pts("fix"), batchTitles("fix:", b), []string{b.ID})
		}
	}
	result := map[string]any{"ok": err == nil, "renamed": renamed, "skipped": skipped, "batches": ids}
	if err != nil {
		result["error"] = err.Error()
	}
	writeJSON(w, 200, result)
}

func (lib *library) fixNames(ids []string) (batches []*moveBatch, renamed, skipped int, failure error) {
	fileOpsMu.Lock()
	defer fileOpsMu.Unlock()

	lib.mu.RLock()
	scanning := lib.scanning
	roots := lib.rootPaths()
	var items []*Item
	if lib.index != nil {
		if len(ids) == 0 {
			for _, item := range lib.index.Items {
				if len(item.Renames) > 0 {
					items = append(items, item)
				}
			}
		} else {
			for _, id := range ids {
				if item := lib.item(id); item != nil && len(item.Renames) > 0 {
					items = append(items, item)
				}
			}
		}
	}
	lib.mu.RUnlock()
	if scanning {
		return nil, 0, 0, errors.New("正在扫描资源库，扫描完成后再改名")
	}
	if len(items) == 0 {
		return nil, 0, 0, errors.New("没有需要统一文件名的素材（可能已经改过，请刷新）")
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].Root < items[j].Root })

	byRoot := map[int]*moveBatch{}
	for _, item := range items {
		if item.Root >= len(roots) {
			skipped++
			continue
		}
		rootDir := roots[item.Root]
		// 整个素材先检查：原文件都在、新名字都没被占用，否则这个素材跳过
		ok := true
		for _, e := range item.Renames {
			if !exists(displayPath(rootDir, e.From)) || exists(displayPath(rootDir, e.To)) {
				ok = false
				break
			}
		}
		if !ok {
			skipped++
			continue
		}
		var done []moveEntry
		for _, e := range item.Renames {
			if err := os.Rename(displayPath(rootDir, e.From), displayPath(rootDir, e.To)); err != nil {
				failure = describeRenameError(err, item.Title)
				break
			}
			done = append(done, e)
		}
		if len(done) > 0 {
			b := byRoot[item.Root]
			if b == nil {
				b = &moveBatch{ID: newBatchID(), Time: time.Now(), Root: item.Root, Target: path.Dir(done[0].To), Kind: "rename"}
				if b.Target == "." {
					b.Target = ""
				}
				byRoot[item.Root] = b
				batches = append(batches, b)
			}
			b.Items = append(b.Items, moveItemRecord{Title: item.Title, Entries: done})
			renamed++
		}
		if failure != nil {
			break
		}
	}
	if len(batches) > 0 {
		if failure != nil {
			batches[len(batches)-1].Partial = failure.Error()
		}
		if err := lib.saveMoves(append(lib.loadMoves(), batches...)); err != nil {
			log.Printf("移动记录保存失败：%v", err)
		}
		log.Printf("统一文件名：%d 个素材", renamed)
		go lib.rescan()
	}
	if failure != nil {
		failure = fmt.Errorf("改了 %d 个后出错停止：%v（改过的可以撤销）", renamed, failure)
	}
	return batches, renamed, skipped, failure
}
