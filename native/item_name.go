package main

import (
	"encoding/json"
	"log"
	"maps"
	"net/http"
	"strings"
	"unicode"
	"unicode/utf8"
)

// itemSortName 在标题排序中优先使用自定义名称。调用方持有读锁。
func (lib *library) itemSortName(item *Item) string {
	if name := lib.settings.ItemNames[bindKey(item)]; name != "" {
		return name
	}
	return item.Title
}

func (lib *library) handleItemName(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]string{"error": "需要 POST"})
		return
	}
	if !lib.canOrganize(r) {
		writeJSON(w, 403, map[string]string{"error": "这个账号没有「整理」权限"})
		return
	}
	var body struct {
		ID   string  `json:"id"`
		Name *string `json:"name"` // 空字符串恢复自动名称
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body); err != nil || body.ID == "" || body.Name == nil {
		writeJSON(w, 400, map[string]string{"error": "需要素材和名称"})
		return
	}
	name := strings.TrimSpace(*body.Name)
	if (*body.Name != "" && name == "") || utf8.RuneCountInString(name) > 200 || strings.ContainsFunc(name, func(c rune) bool {
		return unicode.IsControl(c) || c == '\u2028' || c == '\u2029'
	}) {
		writeJSON(w, 400, map[string]string{"error": "请输入 1 到 200 个字符的单行名称"})
		return
	}

	lib.mu.Lock()
	item := lib.item(body.ID)
	if item == nil || !lib.visibilityFor(r).allows(lib, item) {
		lib.mu.Unlock()
		writeJSON(w, 404, map[string]string{"error": "素材不存在或不可见"})
		return
	}
	key, title := bindKey(item), item.Title
	if lib.settings.ItemNames[key] == name {
		lib.mu.Unlock()
		writeJSON(w, 200, map[string]string{"customName": name})
		return
	}
	next := lib.settings
	next.ItemNames = maps.Clone(next.ItemNames)
	if name == "" {
		delete(next.ItemNames, key)
	} else {
		if next.ItemNames == nil {
			next.ItemNames = make(map[string]string)
		}
		next.ItemNames[key] = name
	}
	err := writeJSONAtomic(lib.dataPath("settings.json"), next)
	if err == nil {
		lib.settings = next
		lib.catalogRevision.Add(1)
	}
	lib.mu.Unlock()
	if err != nil {
		log.Printf("保存素材名称失败：%v", err)
		writeJSON(w, 500, map[string]string{"error": "保存素材名称失败，请检查应用数据目录"})
		return
	}
	if name == "" {
		lib.note(r, "rename", "恢复「"+title+"」的自动名称")
	} else {
		lib.note(r, "rename", "为「"+title+"」设置显示名称「"+name+"」")
	}
	writeJSON(w, 200, map[string]string{"customName": name})
}
