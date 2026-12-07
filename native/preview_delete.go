package main

import (
	"encoding/json"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path"
	"regexp"
	"strings"
)

var boothNumberedPreview = regexp.MustCompile(`(?i)^booth-\d+-\d+$`)

func isBoothPreview(item *Item, name string) bool {
	file := path.Base(name)
	stem := strings.TrimSuffix(file, path.Ext(file))
	if boothNumberedPreview.MatchString(stem) || galleryMarked.MatchString(strings.ToUpper(file)) {
		return true
	}
	if item.Booth == "" {
		return false
	}
	if stem == item.Booth {
		return true // Scans can attach a cover named only by its product ID.
	}
	// Older BOOTH covers may use an archive basename with no marker. That
	// cover can still be present after a second archive or an original is added.
	for _, archive := range item.Files {
		ext := strings.ToLower(path.Ext(archive.Name))
		if archiveExts[ext] && strings.EqualFold(stem, pairStem(archive.Name, ext)) {
			return true
		}
	}
	return false
}

func isRemovablePreview(item *Item, name string) bool {
	return item.Kind != "image" && fs.ValidPath(name) && !strings.ContainsAny(name, "\\:\x00") &&
		imageExts[strings.ToLower(path.Ext(name))] && containsString(item.Images, name) &&
		!item.isDownloadImage(name)
}

func canDeletePreview(item *Item, name string) bool {
	return isRemovablePreview(item, name) && !isBoothPreview(item, name)
}

// 只有当前头图可以手动确认后移除。素材原件和非头图的 BOOTH 预览图仍按原规则保护。
func confirmablePreviewCover(item *Item) string {
	if isRemovablePreview(item, item.Cover) && isBoothPreview(item, item.Cover) {
		return item.Cover
	}
	return ""
}

// 调用方持有 lib.mu。按实际位置保存，同一压缩包在别处的副本仍可以自动补图。
func (lib *library) autoPreviewPausedLocked(item *Item) bool {
	if lib.keepImportOriginalLocked(item) {
		return true
	}
	return len(lib.settings.PausedPreviewBooth) > 0 && item.Booth != "" &&
		lib.settings.PausedPreviewBooth[predictID(item)] == item.Booth
}

func deletablePreviews(item *Item) []string {
	var out []string
	for _, name := range item.Images {
		if canDeletePreview(item, name) {
			out = append(out, name)
		}
	}
	return out
}

func (lib *library) handleDeletePreview(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]string{"error": "需要 POST"})
		return
	}
	if !lib.canDelete(r) || !lib.deleteAllowed() {
		writeJSON(w, 403, map[string]string{"error": "请在「设置 → 记录与恢复 → 回收站」开启允许删除，并确认账号拥有删除权限"})
		return
	}
	var body struct {
		ID           string `json:"id"`
		Name         string `json:"name"`
		ConfirmCover bool   `json:"confirmCover"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&body); err != nil || body.ID == "" || body.Name == "" {
		writeJSON(w, 400, map[string]string{"error": "缺少素材或预览图名称"})
		return
	}
	fileOpsMu.Lock()
	defer fileOpsMu.Unlock()
	lib.mu.RLock()
	item := lib.item(body.ID)
	if item == nil || !lib.visibilityFor(r).allows(lib, item) || item.Root < 0 || item.Root >= len(lib.rootPaths()) {
		lib.mu.RUnlock()
		writeJSON(w, 404, map[string]string{"error": "素材不存在或不可见"})
		return
	}
	coverOverride := body.ConfirmCover && confirmablePreviewCover(item) == body.Name
	if !canDeletePreview(item, body.Name) && !coverOverride {
		lib.mu.RUnlock()
		writeJSON(w, 400, map[string]string{"error": "只能删除该素材内的普通预览图"})
		return
	}
	root := item.Root
	rel := path.Join(item.Base, body.Name)
	title := item.Title + " · " + path.Base(body.Name)
	abs := displayPath(lib.rootPaths()[root], rel)
	lib.mu.RUnlock()
	st, err := os.Lstat(abs)
	if err != nil || !st.Mode().IsRegular() {
		writeJSON(w, 409, map[string]string{"error": "预览图已变更，请刷新后再试"})
		return
	}
	batch, err := lib.moveToTrashAs(root, []trashTarget{{title: title, cover: rel, paths: []string{rel}}}, false, currentUserName(r))
	if err != nil {
		writeJSON(w, 409, map[string]string{"error": err.Error()})
		return
	}

	lib.mu.Lock()
	pauseAutoPreview := item.Booth != "" && (coverOverride || len(item.Images) == 1)
	images := []string{}
	for _, name := range item.Images {
		if name != body.Name {
			images = append(images, name)
		}
	}
	item.Images = images
	if item.Cover == body.Name {
		item.Cover = ""
		if len(images) > 0 {
			item.Cover = images[0]
		}
	}
	var warning string
	if pauseAutoPreview && !lib.autoPreviewPausedLocked(item) {
		if lib.settings.PausedPreviewBooth == nil {
			lib.settings.PausedPreviewBooth = map[string]string{}
		}
		lib.settings.PausedPreviewBooth[predictID(item)] = item.Booth
		if err := writeJSONAtomic(lib.dataPath("settings.json"), lib.settings); err != nil {
			log.Printf("保存暂停自动补图失败：%v", err)
			warning = "暂时无法保存暂停补图的设置，重启后可能重新补图"
		}
	}
	cover, deletable, confirmable := item.Cover, deletablePreviews(item), confirmablePreviewCover(item)
	lib.catalogRevision.Add(1)
	lib.mu.Unlock()
	lib.note(r, "delete", "删除预览图「"+title+"」（进回收站）")
	go lib.rescan()
	writeJSON(w, 200, map[string]any{"batch": batch, "images": images, "cover": cover, "deletableImages": deletable,
		"confirmableCover": confirmable, "warning": warning})
}
