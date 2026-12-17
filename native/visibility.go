package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"golang.org/x/text/unicode/norm"
)

// 访客账号与成人内容：
//   - 成人内容：手动标记优先（「是成人内容」/「不是」）；没标记时，BOOTH 商品标了 R-18，或放在管理员标为成人内容的分类里，就算。
//     所有人看到的卡片上都有「18+」标记；
//   - 访客（role = guest）：只能浏览、搜索、收藏，管理员可以给他开「下载原文件」；看不到成人内容，
//     也看不到管理员给这个访客屏蔽的分类（大分类或其中的小分类）。
//   - 限制在服务器上做：访客只能用 guestAllowed 列出的接口，这些接口返回的素材、分类树、缩略图、原文件都按可见范围过滤；
//     其他接口一律拒绝。页面上的隐藏只是为了好看。

// visibility：一个访客能看到什么。nil = 不限制（管理员、成员）。
type visibility struct {
	blocked  []string // 屏蔽的分类（树路径）
	streamer bool
	guest    bool
	// Used only within one continuous lib.mu read lock on a detail request.
	memo map[*Item]bool
}

func (lib *library) visibilityFor(r *http.Request) *visibility {
	return accountVisibility(currentUser(r))
}

func accountVisibility(a *account) *visibility {
	if a == nil || (!a.Streamer && a.Role != roleGuest) {
		return nil
	}
	v := &visibility{streamer: a.Streamer, guest: a.Role == roleGuest}
	if a.Role == roleGuest {
		v.blocked = a.Blocked
	}
	if a.Streamer {
		v.blocked = append(append([]string(nil), v.blocked...), a.StreamDirs...)
	}
	return v
}

var streamAdultLabel = regexp.MustCompile(`(?i)nsfw|成人向|成人内容|成人限定|18禁|(?:^|[^a-z0-9])(?:r[-_ ]?18g?|18\+)(?:$|[^a-z0-9])`)

func streamAdultText(text string) bool {
	s := norm.NFKC.String(text)
	// Every alternative in streamAdultLabel contains one of these literals.
	return (strings.Contains(s, "18") || strings.Contains(s, "成人") || strings.ContainsAny(s, "fF")) && streamAdultLabel.MatchString(s)
}

func underPath(p, dir string) bool {
	return p == dir || strings.HasPrefix(p, dir+"/")
}

// isAdultLocked：调用方持有读锁。
func (lib *library) isAdultLocked(item *Item) bool {
	switch lib.settings.AdultMarks[bindKey(item)] {
	case "adult":
		return true
	case "safe":
		return false
	}
	if info := lib.boothCache[item.Booth]; info != nil && info.Adult {
		return true
	}
	p := treePath(item.Root, item.Dir)
	for _, d := range lib.settings.AdultDirs {
		if underPath(p, d) {
			return true
		}
	}
	return false
}

// allows：这个访客能不能看到这个素材。调用方持有读锁。
func (v *visibility) allows(lib *library, item *Item) bool {
	if v == nil {
		return true
	}
	if v.memo != nil {
		if ok, found := v.memo[item]; found {
			return ok
		}
		ok := v.itemAllowed(lib, item)
		v.memo[item] = ok
		return ok
	}
	return v.itemAllowed(lib, item)
}

func (v *visibility) itemAllowed(lib *library, item *Item) bool {
	if item == nil || lib.isAdultLocked(item) {
		return false
	}
	if !v.streamPathVisible(lib, treePath(item.Root, item.Dir)) {
		return false
	}
	if v.streamer && lib.settings.AdultMarks[bindKey(item)] != "safe" {
		if streamAdultText(item.Title) || streamAdultText(item.Base) ||
			streamAdultText(lib.settings.ItemNames[bindKey(item)]) {
			return false
		}
		for _, f := range item.Files {
			if streamAdultText(f.Name) {
				return false
			}
		}
		if b := lib.boothCache[item.Booth]; b != nil && (streamAdultText(b.Name) || streamAdultText(strings.Join(b.Tags, " "))) {
			return false
		}
	}
	return !v.blockedPath(treePath(item.Root, item.Dir)) && !v.blockedPath(treePath(item.Root, item.Base))
}

// streamPathVisible covers filesystem paths which do not have an indexed item.
// The caller holds lib.mu.
func (v *visibility) streamPathVisible(lib *library, p string) bool {
	if v == nil || !v.streamer {
		return true
	}
	return !v.blockedPath(p) && !streamAdultText(p) &&
		!slices.ContainsFunc(lib.settings.AdultDirs, func(dir string) bool { return underPath(p, dir) })
}

// streamBoothVisible also checks products with cached adult metadata or matching local materials.
// The caller holds lib.mu.
func (v *visibility) streamBoothVisible(lib *library, id, title string) bool {
	if v == nil || !v.streamer {
		return true
	}
	if streamAdultText(title) {
		return false
	}
	if info := lib.boothCache[id]; info != nil && (info.Adult || streamAdultText(info.Name) || streamAdultText(strings.Join(info.Tags, " "))) {
		return false
	}
	if id == "" || lib.index == nil {
		return true
	}
	linked := false
	for _, item := range lib.index.Items {
		if item.Booth == id {
			if v.allows(lib, item) {
				return true
			}
			linked = true
		}
	}
	return !linked
}

func (v *visibility) blockedPath(p string) bool {
	if v == nil {
		return false
	}
	for _, b := range v.blocked {
		if underPath(p, b) {
			return true
		}
	}
	return false
}

// guestTree：只用访客能看到的素材建分类树（数量、封面都只算这些），屏蔽的分类整个不出现。调用方持有读锁。
func (lib *library) guestTree(v *visibility) *treeNode {
	if lib.index == nil {
		return &treeNode{Name: "全部素材"}
	}
	view := &Index{Roots: lib.index.Roots}
	for _, p := range lib.index.EmptyDirs {
		if v.blockedPath(p) || !v.streamPathVisible(lib, p) {
			continue
		}
		if !slices.ContainsFunc(lib.settings.AdultDirs, func(dir string) bool { return underPath(p, dir) }) {
			view.EmptyDirs = append(view.EmptyDirs, p)
		}
	}
	for _, item := range lib.index.Items {
		if v.allows(lib, item) {
			view.Items = append(view.Items, item)
		}
	}
	tree := buildTree(view)
	kept := tree.Children[:0]
	for _, child := range tree.Children {
		if !v.blockedPath(child.Path) {
			kept = append(kept, child)
		} else {
			delete(tree.childMap, child.Path)
		}
	}
	tree.Children = kept
	return tree
}

// The settings picker can uncheck previously hidden folders without loading artwork.
func pickerTree(n *treeNode, exclude map[string]bool, counts bool) *treeNode {
	out := &treeNode{Name: n.Name, Path: n.Path}
	if counts {
		out.Count = n.Count
	}
	for _, c := range n.Children {
		if !exclude[c.Path] {
			out.Children = append(out.Children, pickerTree(c, exclude, counts))
		}
	}
	return out
}

func streamSuggestions(options []suggestion, vis *visibility, tree *treeNode) []suggestion {
	if vis == nil || !vis.streamer {
		return options
	}
	return visibleSuggestions(options, func(p string) bool { return findNode(tree, p) != nil })
}

func visibleSuggestions(options []suggestion, exists func(string) bool) []suggestion {
	var visible []suggestion
	for _, option := range options {
		if exists(option.Path) {
			// The evidence can name other training examples, including hidden materials.
			option.Why = nil
			visible = append(visible, option)
		}
	}
	return visible
}

func (lib *library) filterStreamLinks(view *itemView, vis *visibility, exists func(string) bool) {
	if vis == nil || !vis.streamer {
		return
	}
	view.Suggest = visibleSuggestions(view.Suggest, exists)
	if view.Stray != nil && !vis.allows(lib, lib.item(lib.strays[view.ID].Partner)) {
		view.Stray = nil
	}
	if view.Dup != nil {
		view.Dup.Others = slices.DeleteFunc(view.Dup.Others, func(other dupOther) bool {
			return !vis.allows(lib, lib.item(other.ID))
		})
		view.Dup.Count = 1 + len(view.Dup.Others)
		if len(view.Dup.Others) == 0 {
			view.Dup = nil
		}
	}
}

// For a detail response only the suggested category paths need a visibility check.
func (lib *library) detailPathVisible(v *visibility, p string) bool {
	node := findNode(lib.tree, p)
	if node == nil || !v.streamPathVisible(lib, p) {
		return false
	}
	if p == "" || !strings.Contains(p, "/") {
		return true
	}
	if it := lib.byID[node.CoverID]; it != nil && underPath(treePath(it.Root, it.Dir), p) && v.allows(lib, it) {
		return true
	}
	for _, dir := range lib.index.EmptyDirs {
		if underPath(dir, p) && v.streamPathVisible(lib, dir) {
			return true
		}
	}
	for _, it := range lib.index.Items {
		if underPath(treePath(it.Root, it.Dir), p) && v.allows(lib, it) {
			return true
		}
	}
	return false
}

// treeFor：当前账号看到的分类树。调用方持有读锁。
func (lib *library) treeFor(v *visibility) *treeNode {
	if v == nil {
		return lib.tree
	}
	return lib.guestTree(v)
}

// guestAllowed：访客能用的接口（其余一律拒绝）。
func guestAllowed(method, path string) bool {
	switch path {
	case "/api/desktop-ticket":
		return method == http.MethodPost // 文件范围与咒语授权由 handler 检查
	case "/api/storage":
		return method == http.MethodGet // 仅返回全库按类型汇总的大小和数量
	case "/api/extension/info", "/api/extension/lookup":
		return method == http.MethodGet
	case "/api/extension/lookup-batch":
		return method == http.MethodPost
	case "/api/me", "/api/logout", "/api/ping", "/api/state", "/api/tree", "/api/items", "/api/item",
		"/thumb", "/raw", "/api/download-check", "/api/favorite", "/api/spell/cast",
		"/api/assistant/status", "/api/assistant/chat", "/api/assistant/job", "/api/assistant/stop", "/api/assistant/reset": // AI 助手：开没开放给访客由 handler 看设置
		return true
	case "/api/avatars", "/api/settings", "/api/about/releases", "/api/plan", "/api/subplan", "/api/tags", "/api/shops", "/api/gap", // 标签页（按可见范围统计）
		"/api/shop", "/api/shop/image", "/api/contrib", // 贡献排行和趋势（只给分数，不给记录）
		"/api/notices",                         // 公告板：能看，发布只有管理员
		"/api/board-booth", "/api/board-image": // 搭配图贴 BOOTH 链接：查商品名和商品图（库里的素材按可见范围过滤）；保存搭配 /api/boards 不开放
		return method == http.MethodGet || method == http.MethodHead
	}
	return !strings.HasPrefix(path, "/api/") && path != "/diag"
}

// guestState：访客的状态只给页面要用的几项，不带 NAS 路径和各项检查统计。调用方持有读锁。
func (lib *library) guestState(v *visibility) map[string]any {
	state := map[string]any{"version": version, "scanning": lib.scanning, "settling": lib.settling, "pending": lib.rescanWait,
		"ready": lib.index != nil, "roots": []string{}, "allowDelete": false, "noticeAt": lib.noticeLatest()}
	if lib.index != nil {
		n := 0
		var totalSize int64
		for _, item := range lib.index.Items {
			if v.allows(lib, item) {
				n++
				totalSize += item.Size
			}
		}
		state["count"] = n
		state["totalSize"] = totalSize
		state["scanTime"] = lib.index.ScanTime
	}
	return state
}

// handleAdult：POST /api/adult
//
//	{ids, mark: "adult" | "safe" | ""}  手动标记素材（"" = 恢复自动判断）；要「整理」权限
//	{dirs: [...]}                        整个标为成人内容的分类；只有管理员
func (lib *library) handleAdult(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		lib.mu.RLock()
		dirs := append([]string{}, lib.settings.AdultDirs...)
		lib.mu.RUnlock()
		writeJSON(w, 200, map[string]any{"dirs": dirs})
		return
	}
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]string{"error": "需要 POST"})
		return
	}
	var body struct {
		IDs  []string  `json:"ids"`
		Mark *string   `json:"mark"`
		Dirs *[]string `json:"dirs"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&body); err != nil {
		writeJSON(w, 400, map[string]string{"error": "请求格式错误"})
		return
	}
	if body.Dirs != nil {
		if !isAdmin(r) {
			writeJSON(w, 403, map[string]string{"error": "只有管理员能设置成人内容的分类"})
			return
		}
		dirs, err := lib.cleanTreePaths(*body.Dirs)
		if err != nil {
			writeJSON(w, 400, map[string]string{"error": err.Error()})
			return
		}
		lib.mu.Lock()
		lib.settings.AdultDirs = dirs
		lib.mu.Unlock()
		if err := lib.saveSettings(); err != nil {
			writeJSON(w, 500, map[string]string{"error": "保存失败：" + err.Error()})
			return
		}
		lib.note(r, "settings", fmt.Sprintf("成人内容的分类：%d 个", len(dirs)))
		writeJSON(w, 200, map[string]any{"ok": true, "dirs": dirs})
		return
	}
	if body.Mark == nil || len(body.IDs) == 0 {
		writeJSON(w, 400, map[string]string{"error": "没有要标记的素材"})
		return
	}
	mark := *body.Mark
	if mark != "adult" && mark != "safe" && mark != "" {
		writeJSON(w, 400, map[string]string{"error": "标记只能是 adult、safe 或空"})
		return
	}
	if a := currentUser(r); a == nil || !a.can(permOrganize) {
		writeJSON(w, 403, map[string]string{"error": "这个账号没有「整理」权限"})
		return
	}
	lib.mu.Lock()
	if lib.settings.AdultMarks == nil {
		lib.settings.AdultMarks = map[string]string{}
	}
	n := 0
	for _, id := range body.IDs {
		item := lib.item(id)
		if item == nil {
			continue
		}
		if mark == "" {
			delete(lib.settings.AdultMarks, bindKey(item))
		} else {
			lib.settings.AdultMarks[bindKey(item)] = mark
		}
		n++
	}
	lib.mu.Unlock()
	if err := lib.saveSettings(); err != nil {
		writeJSON(w, 500, map[string]string{"error": "保存失败：" + err.Error()})
		return
	}
	label := map[string]string{"adult": "标为成人内容", "safe": "标为非成人内容", "": "恢复自动判断成人内容"}[mark]
	lib.note(r, "settings", label+"："+strconv.Itoa(n)+" 个素材")
	writeJSON(w, 200, map[string]any{"ok": true, "count": n})
}

// cleanTreePaths：分类树路径（「0/多模型适配衣服 FullSet/泳装」），去重排序，拒绝不合法的。
func (lib *library) cleanTreePaths(list []string) ([]string, error) {
	seen := map[string]bool{}
	out := []string{}
	for _, p := range list {
		p = strings.Trim(strings.TrimSpace(p), "/")
		if p == "" || seen[p] {
			continue
		}
		lib.mu.RLock()
		_, _, err := lib.parseTreePath(p)
		lib.mu.RUnlock()
		if err != nil {
			return nil, fmt.Errorf("分类「%s」不对", p)
		}
		seen[p] = true
		out = append(out, p)
	}
	if len(out) > 500 {
		return nil, fmt.Errorf("分类太多（最多 500 个）")
	}
	sort.Strings(out)
	return out, nil
}
