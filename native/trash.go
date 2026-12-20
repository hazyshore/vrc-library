package main

import (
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
	"time"
)

// 回收站：「删除」就是移进资源库里的隐藏文件夹 .vrc-回收站（以 . 开头，扫描时跳过），可以恢复。
//   - 每次删除是一批：<授权根目录>/.vrc-回收站/<批次号>/<原来的相对路径>，批次文件夹里的 .info.json
//     记录删了什么、原来在哪；回收站列表直接读这些文件，应用数据丢了也能恢复。
//   - 只用 os.Rename，和移动一样瞬间完成，不复制。
//   - 不自动清理。只有在回收站里再次确认「彻底删除」才真正删掉。
//   - 「设置 → 回收站」管理删除开关（settings.AllowDelete）；恢复不受开关限制。

const (
	trashDirName  = ".vrc-回收站"
	trashInfoName = ".info.json"
)

type trashEntry struct {
	From string `json:"from"` // 原位置（相对授权根目录）
	To   string `json:"to"`   // 回收站里的位置（相对授权根目录）
	Size int64  `json:"size"`
	Dir  bool   `json:"dir,omitempty"`
}

type trashRecord struct {
	Title   string       `json:"title"`
	Adult   bool         `json:"adult,omitempty"`
	Cover   string       `json:"cover,omitempty"` // 回收站里的预览图（相对授权根目录）
	Entries []trashEntry `json:"entries"`
}

type trashBatch struct {
	User  string        `json:"user,omitempty"`
	ID    string        `json:"id"`
	Time  time.Time     `json:"time"`
	Root  int           `json:"root"`
	Items []trashRecord `json:"items"`
	Size  int64         `json:"size"`
}

func trashBatchDir(id string) string { return path.Join(trashDirName, id) }

// pathSize：文件大小，或文件夹里所有文件的总大小。
func pathSize(abs string) (int64, bool) {
	info, err := os.Lstat(abs)
	if err != nil {
		return 0, false
	}
	if !info.IsDir() {
		return info.Size(), false
	}
	var total int64
	_ = filepath.WalkDir(abs, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if fi, err := d.Info(); err == nil {
				total += fi.Size()
			}
		}
		return nil
	})
	return total, true
}

func (lib *library) deleteAllowed() bool {
	lib.mu.RLock()
	defer lib.mu.RUnlock()
	return lib.settings.AllowDelete
}

type trashTarget struct {
	title, cover string
	paths        []string // 相对授权根目录
	adult        bool
}

// moveToTrash 把一批路径移进回收站（同一个授权根目录）。调用方持有 fileOpsMu。
func (lib *library) moveToTrash(root int, targets []trashTarget) (*trashBatch, error) {
	return lib.moveToTrashWith(root, targets, true)
}

// moveToTrashWith：rescan 为 false 时不触发重新扫描（合并时由调用方最后统一扫描）。
func (lib *library) moveToTrashWith(root int, targets []trashTarget, rescan bool) (*trashBatch, error) {
	return lib.moveToTrashAs(root, targets, rescan, "")
}

func (lib *library) moveToTrashAs(root int, targets []trashTarget, rescan bool, user string) (*trashBatch, error) {
	lib.mu.RLock()
	scanning := lib.scanning
	rootDir := ""
	if root >= 0 && root < len(lib.rootPaths()) {
		rootDir = lib.rootPaths()[root]
	}
	lib.mu.RUnlock()
	if scanning {
		return nil, errors.New("正在扫描资源库，扫描完成后再删除")
	}
	if rootDir == "" {
		return nil, errors.New("授权目录不存在")
	}
	batch := &trashBatch{ID: newBatchID(), Time: time.Now(), Root: root, User: user}
	base := trashBatchDir(batch.ID)
	// 先检查整批
	for _, t := range targets {
		rec := trashRecord{Title: t.title, Adult: t.adult}
		for _, p := range t.paths {
			if p == "" || p == trashDirName || strings.HasPrefix(p, trashDirName+"/") {
				return nil, fmt.Errorf("「%s」不能删除", t.title)
			}
			size, dir := pathSize(displayPath(rootDir, p))
			if !exists(displayPath(rootDir, p)) {
				return nil, fmt.Errorf("「%s」的 %s 已经不在原位置，请刷新后重试", t.title, path.Base(p))
			}
			rec.Entries = append(rec.Entries, trashEntry{From: p, To: path.Join(base, p), Size: size, Dir: dir})
			batch.Size += size
		}
		if t.cover != "" {
			rec.Cover = path.Join(base, t.cover)
		}
		if len(rec.Entries) > 0 {
			batch.Items = append(batch.Items, rec)
		}
	}
	if len(batch.Items) == 0 {
		return nil, errors.New("没有要删除的内容")
	}
	if err := os.MkdirAll(displayPath(rootDir, base), 0o775); err != nil {
		return nil, describeRenameError(err, "回收站")
	}
	if err := writeTrashInfo(rootDir, batch); err != nil {
		return nil, describeRenameError(err, "回收站")
	}
	// 动手：中途失败就停下，已移进回收站的照样记录，可以恢复
	var done []trashRecord
	var failure error
	for _, rec := range batch.Items {
		var moved []trashEntry
		for _, e := range rec.Entries {
			dst := displayPath(rootDir, e.To)
			if err := os.MkdirAll(filepath.Dir(dst), 0o775); err == nil {
				err = os.Rename(displayPath(rootDir, e.From), dst)
				if err != nil {
					failure = describeRenameError(err, rec.Title)
				}
			} else {
				failure = describeRenameError(err, rec.Title)
			}
			if failure != nil {
				break
			}
			moved = append(moved, e)
		}
		if len(moved) > 0 {
			rec.Entries = moved
			done = append(done, rec)
		}
		if failure != nil {
			break
		}
	}
	batch.Items = done
	batch.Size = 0
	for _, rec := range done {
		for _, e := range rec.Entries {
			batch.Size += e.Size
		}
	}
	if len(done) == 0 {
		_ = os.RemoveAll(displayPath(rootDir, base)) // 只有刚写的 .info.json
		return nil, failure
	}
	if err := writeTrashInfo(rootDir, batch); err != nil {
		log.Printf("回收站记录保存失败：%v", err)
	}
	log.Printf("删除（移进回收站）%d 个：%s", len(done), batch.ID)
	if rescan {
		go lib.rescan()
	}
	if failure != nil {
		return batch, fmt.Errorf("已删除 %d 个，之后出错停止：%v（已删除的可以在回收站恢复）", len(done), failure)
	}
	return batch, nil
}

func writeTrashInfo(rootDir string, batch *trashBatch) error {
	return writeJSONAtomic(filepath.Join(displayPath(rootDir, trashBatchDir(batch.ID)), trashInfoName), batch)
}

// itemPaths：一个素材包含的文件 / 文件夹（相对授权根目录），与移动时相同。
func itemPaths(item *Item) ([]string, error) {
	if len(item.Parts) > 0 {
		return nil, errors.New("「散放的工程文件」不是独立的素材文件夹，请到文件管理里处理")
	}
	switch item.Kind {
	case "folder", "extracted", "pack":
		if item.Base == "" {
			return nil, errors.New("不能删除整个授权目录")
		}
		return []string{item.Base}, nil
	}
	var out []string
	seen := map[string]bool{}
	for _, list := range [][]string{fileNames(item), item.Images, item.Notes} {
		for _, name := range list {
			if name == "" || seen[name] || strings.Contains(name, "/") {
				continue
			}
			seen[name] = true
			out = append(out, path.Join(item.Base, name))
		}
	}
	return out, nil
}

func fileNames(item *Item) []string {
	names := make([]string, len(item.Files))
	for i, f := range item.Files {
		names[i] = f.Name
	}
	return names
}

// itemCoverRel：素材的预览图（相对授权根目录）。
func itemCoverRel(item *Item) string {
	if item.Cover == "" {
		return ""
	}
	return path.Join(item.Base, item.Cover)
}

// handleDelete：POST /api/delete
//
//	{ids:[...]}                删除整个素材
//	{id, file}                 只删除素材里的一个压缩包
//	{emptyDirs:["0/a/b", …]}  删除空文件夹（只有系统小文件的也算空，这种移进回收站）
func (lib *library) handleDelete(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]string{"error": "需要 POST"})
		return
	}
	if !lib.deleteAllowed() {
		writeJSON(w, 403, map[string]string{"error": "删除功能没有打开：请在 设置 → 记录与恢复 → 回收站 里打开「允许删除」"})
		return
	}
	var body struct {
		IDs       []string `json:"ids"`
		ID        string   `json:"id"`
		File      string   `json:"file"`
		EmptyDirs []string `json:"emptyDirs"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&body); err != nil {
		writeJSON(w, 400, map[string]string{"error": "请求格式错误"})
		return
	}
	fileOpsMu.Lock()
	defer fileOpsMu.Unlock()
	if len(body.EmptyDirs) > 0 {
		removed, batch, err := lib.deleteEmptyDirs(body.EmptyDirs)
		if err != nil {
			writeJSON(w, 409, map[string]any{"error": err.Error(), "removed": removed, "batch": batch})
			return
		}
		lib.note(r, "delete", fmt.Sprintf("删除 %d 个空文件夹（进回收站）", removed))
		writeJSON(w, 200, map[string]any{"ok": true, "removed": removed, "batch": batch})
		return
	}
	ids := body.IDs
	if body.ID != "" {
		ids = []string{body.ID}
	}
	lib.mu.RLock()
	var items []*Item
	adult := map[string]bool{}
	vis := lib.visibilityFor(r)
	for _, id := range ids {
		if item := lib.item(id); item != nil && vis.allows(lib, item) {
			items = append(items, item)
			adult[id] = lib.isAdultLocked(item)
		}
	}
	lib.mu.RUnlock()
	if len(items) == 0 || len(items) != len(ids) {
		writeJSON(w, 404, map[string]string{"error": "有素材已经不存在（可能刚被移动或改名），请刷新后重试"})
		return
	}
	root := items[0].Root
	var targets []trashTarget
	for _, item := range items {
		if item.Root != root {
			writeJSON(w, 400, map[string]string{"error": "一次只能删除同一个授权目录里的素材"})
			return
		}
		if body.File != "" {
			// 只删一个压缩包：必须是这个素材登记过的文件
			if !containsString(fileNames(item), body.File) || strings.Contains(body.File, "..") {
				writeJSON(w, 400, map[string]string{"error": "这个文件不属于该素材"})
				return
			}
			if len(item.Files) < 2 {
				writeJSON(w, 400, map[string]string{"error": "这个素材只有这一个压缩包，请删除整个素材"})
				return
			}
			targets = append(targets, trashTarget{title: item.Title + " · " + path.Base(body.File), paths: []string{path.Join(item.Base, body.File)}, adult: adult[item.ID]})
			continue
		}
		paths, err := itemPaths(item)
		if err != nil {
			writeJSON(w, 400, map[string]string{"error": err.Error()})
			return
		}
		if folder := archiveCompanion(lib.rootPaths()[root], item); folder != "" {
			paths = append(paths, folder)
		}
		targets = append(targets, trashTarget{title: item.Title, cover: itemCoverRel(item), paths: paths, adult: adult[item.ID]})
	}
	batch, err := lib.moveToTrash(root, targets)
	if batch != nil && len(batch.Items) > 0 {
		what := fmt.Sprintf("%d 个素材", len(batch.Items))
		if len(targets) == 1 {
			what = "「" + targets[0].title + "」"
		}
		lib.note(r, "delete", "删除"+what+"（进回收站）")
	}
	if err != nil {
		writeJSON(w, 409, map[string]any{"error": err.Error(), "batch": batch})
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "batch": batch})
}

// deleteEmptyDirs：真正空的直接删掉；只剩 Thumbs.db、.DS_Store 这类系统小文件的移进回收站；里面有东西的不动。
func (lib *library) deleteEmptyDirs(treePaths []string) (int, *trashBatch, error) {
	byRoot := map[int][]string{}
	removed := 0
	var skipped []string
	for _, p := range treePaths {
		lib.mu.RLock()
		root, rel, err := lib.parseTreePath(p)
		rootDir := ""
		if err == nil {
			rootDir = lib.rootPaths()[root]
		}
		lib.mu.RUnlock()
		if err != nil || rel == "" || rel == trashDirName || strings.HasPrefix(rel, trashDirName+"/") {
			skipped = append(skipped, p)
			continue
		}
		entries, err := os.ReadDir(displayPath(rootDir, rel))
		if err != nil {
			skipped = append(skipped, path.Base(rel))
			continue
		}
		junkOnly := true
		for _, e := range entries {
			if e.IsDir() || !skipName(e.Name()) {
				junkOnly = false
				break
			}
		}
		switch {
		case !junkOnly:
			skipped = append(skipped, path.Base(rel))
		case len(entries) == 0:
			if err := os.Remove(displayPath(rootDir, rel)); err != nil {
				skipped = append(skipped, path.Base(rel))
			} else {
				removed++
			}
		default:
			byRoot[root] = append(byRoot[root], rel)
		}
	}
	var batch *trashBatch
	for root, rels := range byRoot {
		var targets []trashTarget
		for _, rel := range rels {
			targets = append(targets, trashTarget{title: "空文件夹 " + path.Base(rel), paths: []string{rel}})
		}
		b, err := lib.moveToTrash(root, targets)
		if b != nil {
			batch = b
			for _, rec := range b.Items {
				removed += len(rec.Entries)
			}
		}
		if err != nil {
			return removed, batch, err
		}
	}
	if removed > 0 && batch == nil {
		go lib.rescan()
	}
	if len(skipped) > 0 {
		return removed, batch, fmt.Errorf("已删除 %d 个；%d 个不是空的或读不到，没有动：%s", removed, len(skipped), strings.Join(skipped, "、"))
	}
	return removed, batch, nil
}

// listTrash 读各授权目录回收站里的批次（新的在前）。
func (lib *library) listTrash() []*trashBatch {
	return lib.readTrash().batches
}

type trashSnapshot struct {
	roots     []string
	batches   []*trashBatch
	leftovers []*trashBatch // 旧版清理中途失败时可能已删掉了批次记录
	err       error
}

func (lib *library) readTrash() trashSnapshot {
	s := trashSnapshot{roots: lib.rootPaths()}
	for root, rootDir := range s.roots {
		dir := displayPath(rootDir, trashDirName)
		info, err := os.Lstat(dir)
		if errors.Is(err, fs.ErrNotExist) {
			if rootInfo, rootErr := os.Stat(rootDir); rootErr != nil || !rootInfo.IsDir() {
				s.err = fmt.Errorf("第 %d 个授权目录当前不可用，无法检查回收站", root+1)
			}
			continue
		}
		if err != nil || !info.IsDir() {
			s.err = fmt.Errorf("无法检查第 %d 个授权目录的回收站", root+1)
			continue
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			s.err = fmt.Errorf("无法读取第 %d 个授权目录的回收站：%w", root+1, err)
			continue
		}
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			id := e.Name()
			data, err := os.ReadFile(filepath.Join(dir, id, trashInfoName))
			if errors.Is(err, fs.ErrNotExist) && managedTrashID(id) {
				s.leftovers = append(s.leftovers, &trashBatch{ID: id, Root: root})
				continue
			}
			if err != nil {
				if !errors.Is(err, fs.ErrNotExist) {
					s.err = fmt.Errorf("无法读取回收站批次 %s 的记录：%w", id, err)
				}
				continue
			}
			var b trashBatch
			if json.Unmarshal(data, &b) != nil || b.ID != id {
				s.err = fmt.Errorf("回收站批次 %s 的记录有误", id)
				continue
			}
			b.Root = root
			if b.Items == nil {
				b.Items = []trashRecord{}
			}
			s.batches = append(s.batches, &b)
		}
	}
	sort.Slice(s.batches, func(i, j int) bool { return s.batches[i].Time.After(s.batches[j].Time) })
	return s
}

func managedTrashID(id string) bool {
	if len(id) != len("20060102-150405-123456789abc") || id[15] != '-' {
		return false
	}
	_, dateErr := time.Parse("20060102-150405", id[:15])
	_, suffixErr := hex.DecodeString(id[16:])
	return dateErr == nil && suffixErr == nil
}

func (lib *library) findTrash(id string) (*trashBatch, string) {
	for _, b := range lib.listTrash() {
		if b.ID == id {
			lib.mu.RLock()
			defer lib.mu.RUnlock()
			return b, lib.rootPaths()[b.Root]
		}
	}
	return nil, ""
}

// restoreTrash 把一批搬回原位置；原位置已被占用的跳过并报告，剩下的留在回收站。
func (lib *library) restoreTrash(id string) (int, error) {
	batch, rootDir := lib.findTrash(id)
	if batch == nil {
		return 0, errors.New("回收站里没有这一批（可能已恢复或彻底删除）")
	}
	restored := 0
	var conflicts []string
	var failure error
	var left []trashRecord
	for _, rec := range batch.Items {
		var keep []trashEntry
		for _, e := range rec.Entries {
			if failure != nil {
				keep = append(keep, e)
				continue
			}
			from, to := displayPath(rootDir, e.To), displayPath(rootDir, e.From)
			if !exists(from) {
				continue // 已经不在回收站里
			}
			if exists(to) {
				conflicts = append(conflicts, path.Base(e.From))
				keep = append(keep, e)
				continue
			}
			if err := os.MkdirAll(filepath.Dir(to), 0o775); err != nil {
				failure = describeRenameError(err, rec.Title)
				keep = append(keep, e)
				continue
			}
			if err := os.Rename(from, to); err != nil {
				failure = describeRenameError(err, rec.Title)
				keep = append(keep, e)
				continue
			}
			restored++
		}
		if len(keep) > 0 {
			rec.Entries = keep
			left = append(left, rec)
		}
	}
	dir := displayPath(rootDir, trashBatchDir(id))
	if len(left) == 0 {
		_ = os.RemoveAll(dir) // 只剩空文件夹和 .info.json
	} else {
		batch.Items = left
		batch.Size = 0
		for _, rec := range left {
			for _, e := range rec.Entries {
				batch.Size += e.Size
			}
		}
		_ = writeTrashInfo(rootDir, batch)
	}
	if restored > 0 {
		go lib.rescan()
	}
	switch {
	case failure != nil:
		return restored, failure
	case len(conflicts) > 0:
		return restored, fmt.Errorf("原位置已经有同名的，没有恢复：%s（仍在回收站里）", strings.Join(conflicts, "、"))
	}
	return restored, nil
}

// Keep the manifest until every payload has been deleted. RemoveAll on the
// whole batch can erase .info.json even when a locked file survives.
func purgeTrashDirectory(dir string) error {
	info, err := os.Lstat(dir)
	if err != nil {
		return ignoreMissing(err)
	}
	if !info.IsDir() {
		return errors.New("回收批次已不再是文件夹")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ignoreMissing(err)
	}
	var failure error
	for _, e := range entries {
		if e.Name() != trashInfoName {
			if err := os.RemoveAll(filepath.Join(dir, e.Name())); err != nil && failure == nil {
				failure = err
			}
		}
	}
	if failure != nil {
		return failure
	}
	if err := ignoreMissing(os.Remove(filepath.Join(dir, trashInfoName))); err != nil {
		return err
	}
	return ignoreMissing(os.Remove(dir))
}

func ignoreMissing(err error) error {
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// A failed batch can still have lost some of its files. Keep the still present
// entries visible and restorable, including any paths we could not inspect.
func refreshFailedTrashBatch(root string, batch *trashBatch) {
	base := trashBatchDir(batch.ID)
	if len(batch.Items) == 0 || !exists(filepath.Join(displayPath(root, base), trashInfoName)) {
		return
	}
	missing := func(name string) bool {
		if !strings.HasPrefix(name, base+"/") || path.Clean(name) != name || strings.Contains(name, "\\") || !filepath.IsLocal(filepath.FromSlash(name)) {
			return false
		}
		_, err := os.Lstat(displayPath(root, name))
		return errors.Is(err, fs.ErrNotExist)
	}
	remaining := make([]trashRecord, 0, len(batch.Items))
	var size int64
	changed := false
	for _, item := range batch.Items {
		var entries []trashEntry
		for _, entry := range item.Entries {
			if missing(entry.To) {
				changed = true
				continue
			}
			entries = append(entries, entry)
			size += entry.Size
		}
		if len(entries) > 0 {
			item.Entries = entries
			if missing(item.Cover) {
				item.Cover = ""
				changed = true
			}
			remaining = append(remaining, item)
		}
	}
	if changed {
		batch.Items, batch.Size = remaining, size
		if err := writeTrashInfo(root, batch); err != nil {
			log.Printf("保存回收站剩余文件失败（%s）：%v", batch.ID, err)
		}
	}
}

// Clear every batch before retrying failures. A busy NAS/Windows file can be
// released by the time we finish the other batches, without stalling each one.
func purgeTrashBatches(roots []string, batches []*trashBatch) (int, error) {
	purged := 0
	for attempt := 0; ; attempt++ {
		var failed []*trashBatch
		var firstErr error
		for _, b := range batches {
			if err := purgeTrashDirectory(displayPath(roots[b.Root], trashBatchDir(b.ID))); err != nil {
				failed = append(failed, b)
				if firstErr == nil {
					firstErr = err
				}
				continue
			}
			purged++
			log.Printf("彻底删除回收站批次 %s（%d 个，%d 字节）", b.ID, len(b.Items), b.Size)
		}
		if len(failed) == 0 {
			return purged, nil
		}
		if attempt == 2 {
			for _, b := range failed {
				refreshFailedTrashBatch(roots[b.Root], b)
			}
			return purged, fmt.Errorf("已清理 %d 批，仍有 %d 批未清理：%w", purged, len(failed), describeRenameError(firstErr, "回收站"))
		}
		batches = failed
		time.Sleep(time.Duration(attempt+1) * 100 * time.Millisecond)
	}
}

func (lib *library) visibleTrash(vis *visibility) []*trashBatch {
	return lib.filterTrash(lib.listTrash(), vis)
}

func (lib *library) filterTrash(batches []*trashBatch, vis *visibility) []*trashBatch {
	if vis == nil || !vis.streamer {
		return batches
	}
	lib.mu.RLock()
	defer lib.mu.RUnlock()
	visible := batches[:0]
	for _, batch := range batches {
		show := len(batch.Items) > 0
		for _, item := range batch.Items {
			show = show && !item.Adult && !streamAdultText(item.Title)
			for _, entry := range item.Entries {
				show = show && vis.streamPathVisible(lib, treePath(batch.Root, entry.From))
			}
		}
		if show {
			visible = append(visible, batch)
		}
	}
	return visible
}

// handleTrash：GET 列表；POST {action: restore | purge | purgeAll, id}
func (lib *library) handleTrash(w http.ResponseWriter, r *http.Request) {
	vis := lib.visibilityFor(r)
	if r.Method == http.MethodGet {
		if lib.trashPurging.Load() {
			writeJSON(w, 200, map[string]any{"batches": []*trashBatch{}, "purging": true, "allowDelete": lib.deleteAllowed()})
			return
		}
		s := lib.readTrash()
		batches := lib.filterTrash(s.batches, vis)
		var total int64
		for _, b := range batches {
			total += b.Size
		}
		if batches == nil {
			batches = []*trashBatch{}
		}
		data := map[string]any{"batches": batches, "size": total, "allowDelete": lib.deleteAllowed(), "purging": lib.trashPurging.Load()}
		if vis == nil || !vis.streamer {
			data["leftovers"] = len(s.leftovers)
			if s.err != nil {
				data["readWarning"] = s.err.Error()
			}
		}
		writeJSON(w, 200, data)
		return
	}
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]string{"error": "不支持"})
		return
	}
	var body struct {
		Action string `json:"action"`
		ID     string `json:"id"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&body); err != nil {
		writeJSON(w, 400, map[string]string{"error": "请求格式错误"})
		return
	}
	fileOpsMu.Lock()
	defer fileOpsMu.Unlock()
	var batches []*trashBatch
	if vis != nil && vis.streamer && body.Action == "restore" {
		batches = lib.visibleTrash(vis)
		visible := false
		for _, batch := range batches {
			visible = visible || batch.ID == body.ID
		}
		if !visible {
			writeJSON(w, 404, map[string]string{"error": "这个回收批次当前不可见"})
			return
		}
	}
	switch body.Action {
	case "restore":
		n, err := lib.restoreTrash(body.ID)
		if err != nil {
			writeJSON(w, 409, map[string]any{"error": err.Error(), "restored": n})
			return
		}
		lib.note(r, "delete", fmt.Sprintf("从回收站还原 %d 项", n))
		writeJSON(w, 200, map[string]any{"ok": true, "restored": n})
	case "purge", "purgeAll":
		if !lib.deleteAllowed() {
			writeJSON(w, 403, map[string]string{"error": "删除功能没有打开：请先打开「允许删除」"})
			return
		}
		if body.Action == "purge" && body.ID == "" {
			writeJSON(w, 400, map[string]string{"error": "缺少批次"})
			return
		}
		lib.trashPurging.Store(true)
		defer lib.trashPurging.Store(false)
		s := lib.readTrash()
		batches = lib.filterTrash(s.batches, vis)
		if body.Action == "purge" {
			var selected []*trashBatch
			for _, b := range batches {
				if b.ID == body.ID {
					selected = []*trashBatch{b}
					break
				}
			}
			if len(selected) == 0 {
				writeJSON(w, 404, map[string]string{"error": "找不到这个回收批次，请刷新后重试"})
				return
			}
			batches = selected
		} else if vis == nil || !vis.streamer {
			batches = append(batches, s.leftovers...)
		}
		n, err := purgeTrashBatches(s.roots, batches)
		if body.Action == "purgeAll" && (vis == nil || !vis.streamer) && s.err != nil {
			err = errors.Join(err, s.err)
		}
		if n > 0 {
			lib.note(r, "delete", fmt.Sprintf("彻底删除回收站里的 %d 批", n))
		}
		if err != nil {
			writeJSON(w, 500, map[string]any{"error": err.Error(), "purged": n})
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "purged": n})
	default:
		writeJSON(w, 400, map[string]string{"error": "未知操作"})
	}
}

// handleTrashFile：GET /api/trash-file?root=0&p=<回收站里的图片>，回收站列表显示预览图用。
func (lib *library) handleTrashFile(w http.ResponseWriter, r *http.Request) {
	root, err := strconv.Atoi(r.URL.Query().Get("root"))
	p := r.URL.Query().Get("p")
	lib.mu.RLock()
	ok := err == nil && root >= 0 && root < len(lib.rootPaths())
	rootDir := ""
	if ok {
		rootDir = lib.rootPaths()[root]
	}
	lib.mu.RUnlock()
	if !ok || !strings.HasPrefix(p, trashDirName+"/") || strings.Contains(p, "\\") {
		http.NotFound(w, r)
		return
	}
	for _, part := range strings.Split(p, "/") {
		if part == "" || part == "." || part == ".." {
			http.NotFound(w, r)
			return
		}
	}
	if !imageExts[strings.ToLower(path.Ext(p))] {
		http.NotFound(w, r)
		return
	}
	if vis := lib.visibilityFor(r); vis != nil && vis.streamer {
		visible := false
		for _, batch := range lib.visibleTrash(vis) {
			if batch.Root != root {
				continue
			}
			for _, item := range batch.Items {
				visible = visible || item.Cover == p
			}
		}
		if !visible {
			http.NotFound(w, r)
			return
		}
	}
	w.Header().Set("Cache-Control", "private, max-age=3600")
	http.ServeFile(w, r, displayPath(rootDir, p))
}
