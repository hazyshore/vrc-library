package main

import (
	"encoding/json"
	"log"
	"net/http"
)

// handleBoothRefresh：详情里「从 BOOTH 重新获取」——手动补全单个素材：
//
//	立即重新抓商品资料与介绍（仍遵守每 3 秒最多 1 次）、写回下载说明、没有预览图时补一张，
//	然后在后台下载这个素材的全部商品图（不受「下载全部商品图」开关限制，因为是手动要求的）。
//
// 不受「从 BOOTH 补充」总开关限制；写入仍需要授权目录为「读写」，写回说明仍遵守对应开关。
func (lib *library) handleBoothRefresh(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]string{"error": "需要 POST"})
		return
	}
	var body struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&body); err != nil {
		writeJSON(w, 400, map[string]string{"error": "请求格式错误"})
		return
	}
	lib.mu.RLock()
	item := lib.item(body.ID)
	lib.mu.RUnlock()
	if item == nil {
		writeJSON(w, 404, map[string]string{"error": "素材已不存在，请刷新后重试"})
		return
	}
	if item.Booth == "" {
		writeJSON(w, 400, map[string]string{"error": "这个素材没有 Booth 商品号"})
		return
	}
	result, err := lib.refreshBooth(item)
	if err != nil {
		writeJSON(w, 502, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, 200, result)
}

// refreshBooth：立即抓一个素材的 BOOTH 资料、写回说明、补封面，并在后台补全部商品图。
func (lib *library) refreshBooth(item *Item) (map[string]any, error) {
	if err := lib.fetchAndStore(item.Booth); err != nil {
		return nil, err
	}
	lib.mu.Lock()
	// 手动重新获取：清掉「试过了」的记录，图片列表也重新取
	delete(lib.coverTried, item.ID)
	delete(lib.galleryTried, galleryKey(item))
	info := lib.boothCache[item.Booth]
	if info != nil {
		delete(info.GalleryDone, galleryKey(item))
		info.NoteDone = false
	}
	gone := info != nil && info.Status == "gone"
	if !gone && lib.autoPreviewPausedLocked(item) {
		delete(lib.settings.PausedPreviewBooth, predictID(item))
		if err := writeJSONAtomic(lib.dataPath("settings.json"), lib.settings); err != nil {
			log.Printf("保存恢复自动补图失败：%v", err)
		}
	}
	lib.mu.Unlock()

	result := map[string]any{"ok": true, "gone": gone}
	if !gone {
		lib.writeNotesFor(item.Booth)
		if item.Cover == "" {
			if err := lib.fillCover(item); err != nil {
				result["coverError"] = err.Error()
			}
		}
		go func() {
			_ = lib.fillGallery(item)
			lib.saveBooth()
		}()
		result["gallery"] = true
	}
	lib.saveBooth()
	go lib.rematch()
	return result, nil
}
