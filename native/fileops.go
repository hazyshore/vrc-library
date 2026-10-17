package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"
)

// 文件操作：移动（删除见 trash.go，是移进回收站）。
//   - 整件移动：同名配对连同压缩包、图片、说明一起；素材文件夹 / 解压文件夹 / 图片包移动整个文件夹。
//   - 只用 os.Rename（同一存储空间内瞬间完成，内容不复制）；跨存储空间直接拒绝。
//   - 动手前先检查整批：目标有同名文件、移进自己里面、扫描进行中，一个都不移。
//   - 每批记录在 moves.json，可以撤销。

const maxMoveBatches = 200

type moveEntry struct {
	From string `json:"from"` // 相对授权根目录
	To   string `json:"to"`
}

type moveItemRecord struct {
	Title   string      `json:"title"`
	Entries []moveEntry `json:"entries"`
}

type moveBatch struct {
	ID       string           `json:"id"`
	Time     time.Time        `json:"time"`
	Root     int              `json:"root"`
	Target   string           `json:"target"` // 目标文件夹，相对授权根目录
	Items    []moveItemRecord `json:"items"`
	Undone   bool             `json:"undone,omitempty"`
	UndoTime *time.Time       `json:"undoTime,omitempty"`
	Partial  string           `json:"partial,omitempty"` // 中途失败时的说明
	Kind     string           `json:"kind,omitempty"`    // rename：统一文件名（只在原文件夹里改名）
	User     string           `json:"user,omitempty"`    // 谁做的；空的是系统或旧版本记的（成员看不到）
	// 合并补全：新建的商品文件夹（撤销后移空就删掉）、移空后删掉的旧素材文件夹（撤销前先建回来）
	CreatedDir  string   `json:"createdDir,omitempty"`
	RemovedDirs []string `json:"removedDirs,omitempty"`
}

var fileOpsMu sync.Mutex // 同一时间只做一批文件操作

func (lib *library) movesPath() string { return lib.dataPath("moves.json") }

func (lib *library) loadMoves() []*moveBatch {
	var batches []*moveBatch
	if data, err := os.ReadFile(lib.movesPath()); err == nil {
		_ = json.Unmarshal(data, &batches)
	}
	return batches
}

func (lib *library) saveMoves(batches []*moveBatch) error {
	if len(batches) > maxMoveBatches {
		batches = batches[len(batches)-maxMoveBatches:]
	}
	return writeJSONAtomic(lib.movesPath(), batches)
}

// parseTreePath：「0/未整理/xxx」→ 根序号与相对路径；拒绝 ..、空段与越界的根。
func (lib *library) parseTreePath(p string) (int, string, error) {
	p = strings.Trim(p, "/")
	head, rest, _ := strings.Cut(p, "/")
	root, err := strconv.Atoi(head)
	if err != nil || root < 0 || root >= len(lib.roots) {
		return 0, "", errors.New("目标文件夹无效")
	}
	if rest != "" {
		for _, part := range strings.Split(rest, "/") {
			if part == "" || part == "." || part == ".." {
				return 0, "", errors.New("目标文件夹无效")
			}
		}
	}
	return root, rest, nil
}

// validFolderName：新建文件夹的名字，不允许路径分隔符、控制字符和 Windows 不认的字符（便于在电脑上同步打开）。
func validFolderName(name string) error {
	if name == "" || name == "." || name == ".." || len(name) > 200 {
		return errors.New("文件夹名不能为空或过长")
	}
	if strings.HasPrefix(name, ".") || strings.HasPrefix(name, "@") || strings.HasPrefix(name, "#") {
		return errors.New("文件夹名不能以 . @ # 开头（会被当作隐藏文件夹跳过）")
	}
	for _, r := range name {
		if unicode.IsControl(r) || strings.ContainsRune(`/\:*?"<>|`, r) {
			return fmt.Errorf("文件夹名不能包含 %q", r)
		}
	}
	if strings.TrimSpace(name) != name || strings.HasSuffix(name, ".") {
		return errors.New("文件夹名首尾不能有空格，结尾不能是句点")
	}
	return nil
}

func exists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

func isCrossDevice(err error) bool {
	var linkErr *os.LinkError
	if errors.As(err, &linkErr) {
		return errors.Is(linkErr.Err, syscall.EXDEV)
	}
	return false
}

// planMove：一个素材要移动的文件 / 文件夹（相对授权根目录）。
func planMove(item *Item, target string) ([]moveEntry, error) {
	if len(item.Parts) > 0 {
		return nil, errors.New("「散放的工程文件」不是独立的素材文件夹，不能整体移动；请到文件管理里处理")
	}
	switch item.Kind {
	case "folder", "extracted", "pack":
		to := path.Join(target, path.Base(item.Base))
		if target == item.Base || strings.HasPrefix(target+"/", item.Base+"/") {
			return nil, fmt.Errorf("不能把「%s」移进它自己里面", item.Title)
		}
		if path.Dir(item.Base) == target || (path.Dir(item.Base) == "." && target == "") {
			return nil, nil // 已经在目标文件夹
		}
		return []moveEntry{{From: item.Base, To: to}}, nil
	default: // pair / image：逐个文件
		if item.Base == target {
			return nil, nil
		}
		paths, err := itemPaths(item)
		if err != nil {
			return nil, err
		}
		var entries []moveEntry
		for _, p := range paths {
			entries = append(entries, moveEntry{From: p, To: path.Join(target, path.Base(p))})
		}
		return entries, nil
	}
}

func (lib *library) handleMove(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]string{"error": "需要 POST"})
		return
	}
	type group struct {
		IDs    []string `json:"ids"`
		Target string   `json:"target"`
	}
	var body struct {
		group
		Groups []group `json:"groups"` // 按建议整理：一次移到多个分类，全部完成后再扫描
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&body); err != nil || (len(body.IDs) == 0 && len(body.Groups) == 0) {
		writeJSON(w, 400, map[string]string{"error": "没有要移动的素材"})
		return
	}
	if len(body.Groups) > 0 {
		var batches []*moveBatch
		var errs []string
		for _, g := range body.Groups {
			batch, err := lib.moveItemsWith(g.IDs, g.Target, false)
			if batch != nil && len(batch.Items) > 0 {
				batches = append(batches, batch)
			}
			if err != nil {
				errs = append(errs, err.Error())
			}
		}
		if len(batches) > 0 {
			moved := 0
			for _, b := range batches {
				lib.tagMoves(r, b.ID)
				b.User = currentUserName(r)
				moved += len(b.Items)
				lib.contrib(r, "organize", "整理："+moveSummary(b), lib.contribs.pts("organize"), batchTitles("move:", b), []string{b.ID})
			}
			lib.note(r, "move", fmt.Sprintf("按建议整理：%d 个素材移到 %d 个分类", moved, len(batches)))
			go lib.rescan()
		}
		writeJSON(w, 200, map[string]any{"ok": len(errs) == 0, "batches": batches, "errors": errs})
		return
	}
	batch, err := lib.moveItems(body.IDs, body.Target)
	if batch != nil && len(batch.Items) > 0 {
		lib.tagMoves(r, batch.ID)
		batch.User = currentUserName(r)
		lib.note(r, "move", moveSummary(batch))
		lib.contrib(r, "organize", "整理："+moveSummary(batch), lib.contribs.pts("organize"), batchTitles("move:", batch), []string{batch.ID})
	}
	if err != nil {
		writeJSON(w, 409, map[string]any{"error": err.Error(), "batch": batch})
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "batch": batch})
}

func (lib *library) moveItems(ids []string, target string) (*moveBatch, error) {
	return lib.moveItemsWith(ids, target, true)
}

// moveItemsWith：rescan 为 false 时不触发重新扫描（一次移动多组时由调用方最后统一扫描）。
func (lib *library) moveItemsWith(ids []string, target string, rescan bool) (*moveBatch, error) {
	fileOpsMu.Lock()
	defer fileOpsMu.Unlock()

	lib.mu.RLock()
	scanning := lib.scanning
	root, targetRel, err := lib.parseTreePath(target)
	var items []*Item
	for _, id := range ids {
		if item := lib.byID[id]; item != nil {
			items = append(items, item)
		}
	}
	rootDir := ""
	if err == nil {
		rootDir = lib.roots[root]
	}
	lib.mu.RUnlock()
	if scanning {
		return nil, errors.New("正在扫描资源库，扫描完成后再移动")
	}
	if err != nil {
		return nil, err
	}
	if len(items) != len(ids) {
		return nil, errors.New("有素材已经不存在（可能刚被移动或改名），请刷新后重试")
	}
	if info, err := os.Stat(displayPath(rootDir, targetRel)); err != nil || !info.IsDir() {
		return nil, errors.New("目标文件夹不存在")
	}

	// 先完整检查整批，再动手
	batch := &moveBatch{ID: newBatchID(), Time: time.Now(), Root: root, Target: targetRel}
	claimed := map[string]string{}
	for _, item := range items {
		if item.Root != root {
			return nil, fmt.Errorf("「%s」在另一个授权目录里，不能跨授权目录移动", item.Title)
		}
		entries, err := planMove(item, targetRel)
		if err != nil {
			return nil, err
		}
		for _, e := range entries {
			if !exists(displayPath(rootDir, e.From)) {
				return nil, fmt.Errorf("「%s」的文件 %s 已经不在原位置，请刷新后重试", item.Title, path.Base(e.From))
			}
			if exists(displayPath(rootDir, e.To)) {
				return nil, fmt.Errorf("目标文件夹里已经有「%s」，为避免覆盖，这一批都没有移动", path.Base(e.To))
			}
			if other, ok := claimed[e.To]; ok {
				return nil, fmt.Errorf("「%s」和「%s」里有同名文件「%s」，不能移到同一个文件夹", other, item.Title, path.Base(e.To))
			}
			claimed[e.To] = item.Title
		}
		if len(entries) > 0 {
			batch.Items = append(batch.Items, moveItemRecord{Title: item.Title, Entries: entries})
		}
	}
	if len(batch.Items) == 0 {
		return nil, errors.New("选中的素材已经在这个文件夹里")
	}

	// 动手：逐项改名；中途失败就停下，已移动的部分照样记录，可以撤销
	var done []moveItemRecord
	var failure error
	for _, rec := range batch.Items {
		var moved []moveEntry
		for _, e := range rec.Entries {
			if err := os.Rename(displayPath(rootDir, e.From), displayPath(rootDir, e.To)); err != nil {
				failure = describeRenameError(err, rec.Title)
				break
			}
			moved = append(moved, e)
		}
		if len(moved) > 0 {
			done = append(done, moveItemRecord{Title: rec.Title, Entries: moved})
		}
		if failure != nil {
			break
		}
	}
	batch.Items = done
	if failure != nil {
		batch.Partial = failure.Error()
	}
	if len(done) > 0 {
		batches := append(lib.loadMoves(), batch)
		if err := lib.saveMoves(batches); err != nil {
			log.Printf("移动记录保存失败：%v", err)
		}
		lib.migrateListings(rootDir, done, false)
		log.Printf("移动 %d 个素材到 %s", len(done), displayPath(rootDir, targetRel))
		if rescan {
			go lib.rescan()
		}
	}
	if failure != nil {
		if len(done) == 0 {
			return nil, failure
		}
		return batch, fmt.Errorf("已移动 %d 个，之后出错停止：%v（已移动的可以撤销）", len(done), failure)
	}
	return batch, nil
}

func describeRenameError(err error, title string) error {
	switch {
	case isCrossDevice(err):
		return fmt.Errorf("「%s」与目标文件夹不在同一个存储空间，暂不支持跨存储空间移动", title)
	case errors.Is(err, fs.ErrPermission):
		return errors.New("没有写入权限：请在应用设置的「授权目录」里把资源库改为「读写」，然后重启应用")
	default:
		return fmt.Errorf("移动「%s」失败：%v", title, err)
	}
}

// migrateListings：压缩包目录缓存按绝对路径记录，移动后改到新路径，免得重读。
func (lib *library) migrateListings(rootDir string, records []moveItemRecord, reverse bool) {
	lib.mu.Lock()
	defer lib.mu.Unlock()
	for _, rec := range records {
		for _, e := range rec.Entries {
			from, to := displayPath(rootDir, e.From), displayPath(rootDir, e.To)
			if reverse {
				from, to = to, from
			}
			prefix := from + string(filepath.Separator)
			for key, value := range lib.listings {
				switch {
				case key == from:
					delete(lib.listings, key)
					lib.listings[to] = value
				case strings.HasPrefix(key, prefix):
					delete(lib.listings, key)
					lib.listings[to+key[len(from):]] = value
				}
			}
		}
	}
}

func newBatchID() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return time.Now().Format("20060102-150405") + "-" + hex.EncodeToString(b[:])
}

// handleUndo：把一批移动按原路搬回。原位置已经有同名文件时整批不动。
func (lib *library) handleUndo(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]string{"error": "需要 POST"})
		return
	}
	var body struct {
		ID  string   `json:"id"`
		IDs []string `json:"ids"` // 撤销多批：按给出的顺序逐批撤销，最后统一扫描
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&body); err != nil || (body.ID == "" && len(body.IDs) == 0) {
		writeJSON(w, 400, map[string]string{"error": "缺少移动记录"})
		return
	}
	if isMember(r) {
		// 成员只能撤销自己做的
		mine := map[string]bool{}
		for _, b := range lib.loadMoves() {
			if b.User != "" && b.User == currentUserName(r) {
				mine[b.ID] = true
			}
		}
		for _, id := range append([]string{body.ID}, body.IDs...) {
			if id != "" && !mine[id] {
				writeJSON(w, 403, map[string]string{"error": "只能撤销自己做的移动"})
				return
			}
		}
	}
	if len(body.IDs) > 0 {
		undone := 0
		var failure error
		for _, id := range body.IDs {
			if failure = lib.undoMoveWith(id, false); failure != nil {
				break
			}
			lib.contribs.revoke(id) // 撤销的那批得分作废
			undone++
		}
		if undone > 0 {
			lib.note(r, "undo", fmt.Sprintf("撤销了 %d 批移动", undone))
			go lib.rescan()
		}
		if failure != nil {
			writeJSON(w, 409, map[string]any{"error": failure.Error(), "undone": undone})
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "undone": undone})
		return
	}
	if err := lib.undoMove(body.ID); err != nil {
		writeJSON(w, 409, map[string]string{"error": err.Error()})
		return
	}
	lib.contribs.revoke(body.ID)
	lib.note(r, "undo", "撤销了 1 批移动")
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (lib *library) undoMove(id string) error {
	return lib.undoMoveWith(id, true)
}

func (lib *library) undoMoveWith(id string, rescan bool) error {
	fileOpsMu.Lock()
	defer fileOpsMu.Unlock()
	lib.mu.RLock()
	scanning := lib.scanning
	roots := lib.roots
	lib.mu.RUnlock()
	if scanning {
		return errors.New("正在扫描资源库，扫描完成后再撤销")
	}
	batches := lib.loadMoves()
	var batch *moveBatch
	for _, b := range batches {
		if b.ID == id {
			batch = b
		}
	}
	if batch == nil {
		return errors.New("找不到这条移动记录")
	}
	if batch.Undone {
		return errors.New("这一批已经撤销过了")
	}
	if batch.Root >= len(roots) {
		return errors.New("授权目录已变化，无法撤销")
	}
	rootDir := roots[batch.Root]
	for _, dir := range batch.RemovedDirs {
		if err := os.MkdirAll(displayPath(rootDir, dir), 0o775); err != nil {
			return describeRenameError(err, path.Base(dir))
		}
	}
	for _, rec := range batch.Items {
		for _, e := range rec.Entries {
			if !exists(displayPath(rootDir, e.To)) {
				return fmt.Errorf("「%s」已经不在移动后的位置（可能又被移动过），无法撤销", path.Base(e.To))
			}
			if exists(displayPath(rootDir, e.From)) {
				return fmt.Errorf("原位置已经有「%s」，为避免覆盖没有撤销", path.Base(e.From))
			}
			if _, err := os.Stat(displayPath(rootDir, path.Dir(e.From))); err != nil {
				return fmt.Errorf("原来的文件夹「%s」已经不存在，无法撤销", path.Dir(e.From))
			}
		}
	}
	var undone []moveItemRecord
	for _, rec := range batch.Items {
		var back []moveEntry
		for _, e := range rec.Entries {
			if err := os.Rename(displayPath(rootDir, e.To), displayPath(rootDir, e.From)); err != nil {
				lib.migrateListings(rootDir, append(undone, moveItemRecord{Entries: back}), true)
				if rescan {
					go lib.rescan()
				}
				return fmt.Errorf("撤销中途出错：%v（部分已搬回）", describeRenameError(err, rec.Title))
			}
			back = append(back, e)
		}
		undone = append(undone, moveItemRecord{Title: rec.Title, Entries: back})
	}
	if batch.CreatedDir != "" {
		_ = os.Remove(displayPath(rootDir, batch.CreatedDir)) // 只有移空了才删得掉
	}
	now := time.Now()
	batch.Undone, batch.UndoTime = true, &now
	if err := lib.saveMoves(batches); err != nil {
		log.Printf("移动记录保存失败：%v", err)
	}
	lib.migrateListings(rootDir, undone, true)
	if rescan {
		go lib.rescan()
	}
	return nil
}

func (lib *library) handleMoves(w http.ResponseWriter, r *http.Request) {
	batches := lib.loadMoves()
	if isMember(r) {
		// 成员只看自己做的移动，不看别人和系统的
		me := currentUserName(r)
		mine := batches[:0]
		for _, b := range batches {
			if b.User != "" && b.User == me {
				mine = append(mine, b)
			}
		}
		batches = mine
	}
	sort.Slice(batches, func(i, j int) bool { return batches[i].Time.After(batches[j].Time) })
	if len(batches) > 50 {
		batches = batches[:50]
	}
	if batches == nil {
		batches = []*moveBatch{}
	}
	writeJSON(w, 200, batches)
}

// handleDirs：按 NAS 上的真实文件夹浏览（空文件夹也显示），供选择移动目标。
func (lib *library) handleDirs(w http.ResponseWriter, r *http.Request) {
	p := strings.Trim(r.URL.Query().Get("path"), "/")
	onlyCategories := r.URL.Query().Get("only") == "category" // 只列分类文件夹，不列素材自己的文件夹
	lib.mu.RLock()
	roots := lib.roots
	tree := lib.tree
	products := map[string]bool{}
	if lib.index != nil {
		for _, p := range lib.index.ProductDirs {
			products[p] = true
		}
	}
	lib.mu.RUnlock()
	type dirRow struct {
		Name  string `json:"name"`
		Path  string `json:"path"`
		Count int    `json:"count"`
	}
	if p == "" {
		rows := []dirRow{}
		for i, root := range roots {
			rows = append(rows, dirRow{Name: filepath.Base(root), Path: strconv.Itoa(i)})
		}
		writeJSON(w, 200, map[string]any{"path": "", "dirs": rows, "single": len(roots) == 1})
		return
	}
	root, rel, err := lib.parseTreePath(p)
	if err != nil {
		writeJSON(w, 400, map[string]string{"error": err.Error()})
		return
	}
	entries, err := os.ReadDir(displayPath(roots[root], rel))
	if err != nil {
		writeJSON(w, 404, map[string]string{"error": "文件夹无法读取"})
		return
	}
	rows := []dirRow{}
	hidden := 0
	for _, e := range entries {
		if !e.IsDir() || skipName(e.Name()) {
			continue
		}
		child := treePath(root, path.Join(rel, e.Name()))
		row := dirRow{Name: e.Name(), Path: child}
		lib.mu.RLock()
		// 分类树里有、且不是被拆开的商品 / 帖子文件夹，才算分类文件夹
		node := findNode(tree, child)
		if node != nil {
			row.Count = node.Count
		}
		lib.mu.RUnlock()
		if onlyCategories && (node == nil || products[child]) {
			hidden++
			continue
		}
		rows = append(rows, row)
	}
	sort.Slice(rows, func(i, j int) bool { return naturalLess(rows[i].Name, rows[j].Name) })
	writeJSON(w, 200, map[string]any{"path": treePath(root, rel), "name": path.Base("/" + rel), "dirs": rows, "hidden": hidden})
}

func (lib *library) handleMkdir(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]string{"error": "需要 POST"})
		return
	}
	var body struct {
		Parent string `json:"parent"`
		Name   string `json:"name"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&body); err != nil {
		writeJSON(w, 400, map[string]string{"error": "请求格式错误"})
		return
	}
	name := strings.TrimSpace(body.Name)
	if err := validFolderName(name); err != nil {
		writeJSON(w, 400, map[string]string{"error": err.Error()})
		return
	}
	lib.mu.RLock()
	root, rel, err := lib.parseTreePath(body.Parent)
	rootDir := ""
	if err == nil {
		rootDir = lib.roots[root]
	}
	lib.mu.RUnlock()
	if err != nil {
		writeJSON(w, 400, map[string]string{"error": err.Error()})
		return
	}
	target := displayPath(rootDir, path.Join(rel, name))
	if exists(target) {
		writeJSON(w, 409, map[string]string{"error": "已经有同名的文件或文件夹"})
		return
	}
	if err := os.Mkdir(target, 0o775); err != nil {
		if errors.Is(err, fs.ErrPermission) {
			writeJSON(w, 403, map[string]string{"error": "没有写入权限：请在应用设置的「授权目录」里把资源库改为「读写」"})
			return
		}
		writeJSON(w, 500, map[string]string{"error": "新建文件夹失败：" + err.Error()})
		return
	}
	writeJSON(w, 200, map[string]string{"path": treePath(root, path.Join(rel, name))})
}
