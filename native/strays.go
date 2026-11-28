package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"path"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// 残留图片：「仅图片」素材和别的文件夹里的某个压缩包素材是同一个东西，被拆开了——
//   - 移动时只带走了一部分（旧版本扫描和移动同时进行时会发生）：压缩包在新位置、图片留在原位置，或者反过来；
//   - 原来的预览图在素材匹配 Booth 号、换了图之后被单独留下。
// 判断：同一个授权目录里，图片名（宽松比较：不分大小写、空格下划线、版本号）只对得上一个压缩包素材，
// 或图片名里的 Booth 商品号只对得上一个素材，而且两者不在同一个文件夹。
// 只标出来；「并回素材」把落单的一边移到另一边所在的文件夹（记进移动记录，可以撤销），删除走回收站。

type strayRef struct {
	Partner string // 对应的压缩包素材
	Dir     string // 应该放在哪个文件夹（相对授权根目录）
}

const strayMinKey = 4 // 太短的名字（「1」「a」）不比

// computeStraysLocked：调用方持有写锁（install 里）。
func (lib *library) computeStraysLocked(items []*Item) map[string]strayRef {
	byKey, byBooth := map[string][]*Item{}, map[string][]*Item{}
	addKey := func(m map[string][]*Item, key string, item *Item) {
		for _, other := range m[key] {
			if other == item {
				return
			}
		}
		m[key] = append(m[key], item)
	}
	for _, item := range items {
		if item.Kind != "pair" && !(item.Kind == "folder" && len(item.Files) > 0) {
			continue
		}
		if item.Kind == "pair" {
			addKey(byKey, strconv0(item.Root)+looseKey(item.Title), item)
			for _, f := range item.Files {
				addKey(byKey, strconv0(item.Root)+looseKey(pairStem(f.Name, strings.ToLower(filepath.Ext(f.Name)))), item)
			}
		}
		if item.Booth != "" {
			addKey(byBooth, strconv0(item.Root)+item.Booth, item)
		}
	}
	var images []*Item
	for _, item := range items {
		if item.Kind == "image" {
			images = append(images, item)
		}
	}
	if len(images) == 0 {
		return nil
	}
	moved := lib.lastMoveDirs()
	out := map[string]strayRef{}
	for _, img := range images {
		var host *Item
		if key := looseKey(img.Title); utf8.RuneCountInString(strings.ReplaceAll(key, " ", "")) >= strayMinKey {
			if list := byKey[strconv0(img.Root)+key]; len(list) == 1 {
				host = list[0]
			}
		}
		if host == nil {
			if id := boothFromName(img.Title); id != "" {
				if list := byBooth[strconv0(img.Root)+id]; len(list) == 1 {
					host = list[0]
				}
			}
		}
		if host == nil || host.Base == img.Base {
			continue
		}
		out[img.ID] = strayRef{Partner: host.ID, Dir: strayTarget(img, host, moved)}
	}
	return out
}

func strconv0(root int) string { return string(rune('0'+root)) + "\x00" }

// lastMoveDirs：移动记录里每个文件（授权根目录 + 文件名）最后一次被移到的文件夹，用来判断用户本来想放在哪边。
func (lib *library) lastMoveDirs() map[string]string {
	out := map[string]string{}
	for _, b := range lib.loadMoves() { // 按时间顺序，后面的覆盖前面的
		if b.Undone || b.Kind == "rename" {
			continue
		}
		for _, rec := range b.Items {
			for _, e := range rec.Entries {
				out[strconv0(b.Root)+path.Base(e.To)] = path.Dir(e.To)
			}
		}
	}
	return out
}

// strayTarget：两边里最近一次被用户移动到的那个文件夹；没有记录时放到压缩包那边。
func strayTarget(img, host *Item, moved map[string]string) string {
	names := append(fileNames(host), host.Images...)
	names = append(names, img.Images...)
	for _, name := range names {
		dir, ok := moved[strconv0(img.Root)+path.Base(name)]
		if !ok {
			continue
		}
		if dir == "." {
			dir = ""
		}
		if dir == img.Base || dir == host.Base {
			return dir
		}
	}
	return host.Base
}

// strayCount：「质量检查」里的「残留图片」。调用方持有读锁。
func (lib *library) strayCount() int { return len(lib.strays) }

// handleStrays：POST /api/strays {ids}：把这些残留图片和对应的压缩包素材放回同一个文件夹。
func (lib *library) handleStrays(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]string{"error": "需要 POST"})
		return
	}
	var body struct {
		IDs []string `json:"ids"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&body); err != nil || len(body.IDs) == 0 {
		writeJSON(w, 400, map[string]string{"error": "没有要处理的图片"})
		return
	}
	type job struct {
		move   string // 要移动的素材
		target string // 树路径
	}
	var jobs []job
	lib.mu.RLock()
	for _, id := range body.IDs {
		ref, ok := lib.strays[id]
		img, host := lib.item(id), lib.item(ref.Partner)
		if !ok || img == nil || host == nil {
			continue
		}
		if ref.Dir == img.Base {
			jobs = append(jobs, job{host.ID, treePath(host.Root, ref.Dir)})
		} else {
			jobs = append(jobs, job{img.ID, treePath(img.Root, ref.Dir)})
		}
	}
	lib.mu.RUnlock()
	if len(jobs) == 0 {
		writeJSON(w, 409, map[string]string{"error": "这些图片已经不是残留图片了，请刷新后重试"})
		return
	}
	var batches []string
	var errs []string
	joined := 0
	for _, j := range jobs {
		batch, err := lib.moveItemsWith([]string{j.move}, j.target, false, false)
		if batch != nil && len(batch.Items) > 0 {
			batch.User = currentUserName(r)
			lib.tagMoves(r, batch.ID)
			batches = append(batches, batch.ID)
			joined++
		}
		if err != nil {
			errs = append(errs, err.Error())
		}
	}
	if joined > 0 {
		lib.note(r, "move", fmt.Sprintf("并回素材：%d 组残留图片和压缩包放回同一个文件夹", joined))
		lib.rescanSoon()
	}
	writeJSON(w, 200, map[string]any{"ok": len(errs) == 0, "joined": joined, "batches": batches, "errors": errs})
}
