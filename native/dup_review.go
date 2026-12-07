package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

type dupReviewMember struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Booth     string `json:"booth,omitempty"`
	Path      string `json:"path"`
	Base      string `json:"base"`
	Location  string `json:"location"`
	Cover     string `json:"cover"`
	FirstFile string `json:"firstFile,omitempty"`
	Root      int    `json:"root"`
	Size      int64  `json:"size"`
	Added     int64  `json:"added"`
	Count     int    `json:"count"`
	Locked    string `json:"locked,omitempty"`
}

type dupReviewGroup struct {
	Key     string            `json:"key"`
	Kind    string            `json:"kind"`
	Kept    bool              `json:"kept"`
	Size    int64             `json:"size"`
	Members []dupReviewMember `json:"members"`
}

func (lib *library) streamDupGroupVisible(g dupReviewGroup, vis *visibility) bool {
	if vis == nil || !vis.streamer {
		return true
	}
	for _, member := range g.Members {
		if !vis.allows(lib, lib.item(member.ID)) {
			return false
		}
	}
	return true
}

func (lib *library) refreshKeptDupsLocked() {
	lib.keptDups = map[string]bool{}
	if len(lib.settings.KeptDuplicates) == 0 {
		return
	}
	for _, group := range lib.dupReviewGroups() {
		if group.Kept {
			for _, member := range group.Members {
				lib.keptDups[member.ID] = true
			}
		}
	}
}

// 调用方持有读锁。标记绑定成员及文件元数据，新增副本或文件改变后重新核对。
func (lib *library) dupReviewGroups() []dupReviewGroup {
	groups := []dupReviewGroup{}
	for _, ids := range lib.dupMembers {
		items := []*Item{}
		kind, booth := "", ""
		conflictingBooth := false
		for _, id := range ids {
			item, ref := lib.byID[id], lib.dups[id]
			if item != nil && ref != nil && ref.Kind != "merge" && item.Root >= 0 && item.Root < len(lib.rootPaths()) {
				// 重新识别期间也不能对 BOOTH 号已经变化的旧分组执行删除。
				if item.Booth != "" {
					if booth != "" && booth != item.Booth {
						conflictingBooth = true
						break
					}
					booth = item.Booth
				}
				items = append(items, item)
				kind = ref.Kind
			}
		}
		if conflictingBooth || len(items) < 2 {
			continue
		}
		sort.Slice(items, func(i, j int) bool { return items[i].ID < items[j].ID })
		h := sha256.New()
		encoder := json.NewEncoder(h)
		_ = encoder.Encode(kind)
		g := dupReviewGroup{Kind: kind}
		for _, item := range items {
			_ = encoder.Encode(struct {
				ID, Dir, Base, Root string
				Size, MTime         int64
				Count               int
				Files               []FileEntry
			}{item.ID, item.Dir, item.Base, lib.rootPaths()[item.Root], item.Size, item.MTime, item.Count, item.Files})
			title := item.Title
			if info := lib.boothCache[item.Booth]; info != nil && info.Name != "" {
				title = info.Name
			}
			m := dupReviewMember{ID: item.ID, Title: title, Booth: item.Booth, Root: item.Root, Path: treePath(item.Root, item.Dir), Base: treePath(item.Root, item.Base), Cover: item.Cover, Size: item.Size, Added: item.Added, Count: max(item.Count, len(item.Files))}
			if len(item.Files) > 0 {
				m.FirstFile = item.Files[0].Name
			}
			m.Location = filepath.ToSlash(displayPath(lib.rootPaths()[item.Root], item.Base))
			if _, err := itemPaths(item); err != nil {
				m.Locked = err.Error()
			}
			g.Members = append(g.Members, m)
			g.Size += item.Size
		}
		g.Key = hex.EncodeToString(h.Sum(nil))
		g.Kept = lib.settings.KeptDuplicates[g.Key]
		groups = append(groups, g)
	}
	sort.Slice(groups, func(i, j int) bool {
		if groups[i].Size != groups[j].Size {
			return groups[i].Size > groups[j].Size
		}
		return groups[i].Key < groups[j].Key
	})
	return groups
}

type dupReviewFile struct {
	Name      string `json:"name"`
	Size      int64  `json:"size"`
	Unique    bool   `json:"unique"`
	Different bool   `json:"different"`
	Partial   bool   `json:"partial,omitempty"` // 有同名同大小的副本，但并非每份都有
}
type dupReviewFiles struct {
	ID    string          `json:"id"`
	Files []dupReviewFile `json:"files"`
	Error string          `json:"error,omitempty"`
}

// 与删除使用同一份 itemPaths，读取实体文件清单；不读取压缩包内容，不跟随符号链接。
func (lib *library) dupReviewInventory(ctx context.Context, key string) (any, error) {
	fileOpsMu.Lock()
	defer fileOpsMu.Unlock()
	lib.mu.RLock()
	var items []*Item
	user, _ := ctx.Value(ctxKey{}).(*account)
	vis := accountVisibility(user)
	for _, g := range lib.dupReviewGroups() {
		if g.Key == key && lib.streamDupGroupVisible(g, vis) {
			for _, m := range g.Members {
				copy := *lib.byID[m.ID]
				copy.Files = append([]FileEntry(nil), copy.Files...)
				copy.Images = append([]string(nil), copy.Images...)
				copy.Notes = append([]string(nil), copy.Notes...)
				copy.Parts = append([]string(nil), copy.Parts...)
				items = append(items, &copy)
			}
			break
		}
	}
	roots := append([]string(nil), lib.rootPaths()...)
	lib.mu.RUnlock()
	if len(items) < 2 {
		return nil, errors.New("这组素材已发生变化，请刷新后核对")
	}
	const limit = 10000
	remaining, complete := limit, true
	rows := []dupReviewFiles{}
	for _, item := range items {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		row := dupReviewFiles{ID: item.ID, Files: []dupReviewFile{}}
		sidecars := comparisonSidecars(item)
		paths, err := itemPaths(item)
		seen := map[string]bool{}
		if err == nil {
			for _, rel := range paths {
				err = filepath.WalkDir(displayPath(roots[item.Root], rel), func(p string, d fs.DirEntry, walkErr error) error {
					if err := ctx.Err(); err != nil {
						return err
					}
					if walkErr != nil {
						return walkErr
					}
					if d.Type()&os.ModeSymlink != 0 {
						return errors.New("包含符号链接，未读取链接目标")
					}
					if d.IsDir() {
						return nil
					}
					name, e := filepath.Rel(displayPath(roots[item.Root], item.Base), p)
					if e != nil {
						return e
					}
					name = filepath.ToSlash(name)
					if seen[name] || sidecars[name] {
						return nil
					}
					if remaining == 0 {
						return errors.New("文件清单达到 " + strconv.Itoa(limit) + " 项上限")
					}
					seen[name] = true
					info, e := d.Info()
					if e != nil {
						return e
					}
					row.Files = append(row.Files, dupReviewFile{Name: name, Size: info.Size()})
					remaining--
					return nil
				})
				if err != nil {
					break
				}
			}
		}
		if err != nil {
			row.Error = err.Error()
			complete = false
		} else {
			actual := map[string]int64{}
			for _, file := range row.Files {
				actual[file.Name] = file.Size
			}
			for _, file := range item.Files {
				size, ok := actual[filepath.ToSlash(file.Name)]
				if !ok || size != file.Size {
					row.Error = "素材文件相较索引已变化，请重新扫描后核对"
					complete = false
					break
				}
			}
		}
		rows = append(rows, row)
	}
	if complete {
		owners := map[string]map[int64]map[int]bool{}
		for i, row := range rows {
			for _, file := range row.Files {
				name := strings.ToLower(file.Name)
				if owners[name] == nil {
					owners[name] = map[int64]map[int]bool{}
				}
				if owners[name][file.Size] == nil {
					owners[name][file.Size] = map[int]bool{}
				}
				owners[name][file.Size][i] = true
			}
		}
		for i := range rows {
			for j := range rows[i].Files {
				f := &rows[i].Files[j]
				variants := owners[strings.ToLower(f.Name)]
				copies := len(variants[f.Size])
				f.Unique = copies == 1
				f.Partial = copies > 1 && copies < len(rows)
				for size, members := range variants {
					if size != f.Size && (len(members) > 1 || !members[i]) {
						f.Different = true
					}
				}
			}
		}
	}
	return map[string]any{"members": rows, "complete": complete}, nil
}

type dupReviewChoice struct {
	ID    string `json:"id"`
	Group string `json:"group"`
}

func (lib *library) handleDupReview(w http.ResponseWriter, r *http.Request) {
	user := currentUser(r)
	if user == nil || user.Role == roleGuest || !user.can(permDelete) {
		writeJSON(w, 403, map[string]string{"error": "需要删除权限"})
		return
	}
	if r.Method == http.MethodGet {
		if key := r.URL.Query().Get("group"); key != "" {
			data, err := lib.dupReviewInventory(r.Context(), key)
			if err != nil {
				writeJSON(w, 409, map[string]string{"error": err.Error()})
				return
			}
			writeJSON(w, 200, data)
			return
		}
		lib.mu.RLock()
		groups := lib.dupReviewGroups()
		vis := lib.visibilityFor(r)
		visible := groups[:0]
		for _, group := range groups {
			if lib.streamDupGroupVisible(group, vis) {
				visible = append(visible, group)
			}
		}
		allowed := lib.settings.AllowDelete
		lib.mu.RUnlock()
		writeJSON(w, 200, map[string]any{"groups": visible, "allowDelete": allowed})
		return
	}
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]string{"error": "不支持"})
		return
	}
	var body struct {
		Action  string            `json:"action"`
		Group   string            `json:"group"`
		Choices []dupReviewChoice `json:"choices"`
		Batches []string          `json:"batches"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&body) != nil {
		writeJSON(w, 400, map[string]string{"error": "请求格式错误"})
		return
	}
	fileOpsMu.Lock()
	defer fileOpsMu.Unlock()
	if body.Action == "restore" {
		for _, id := range body.Batches {
			batch, _ := lib.findTrash(id)
			if batch != nil && !isAdmin(r) && !strings.EqualFold(batch.User, user.Name) {
				writeJSON(w, 403, map[string]string{"error": "只能恢复自己删除的批次"})
				return
			}
		}
		done, failed := []string{}, []string{}
		restoredBatches := 0
		for _, id := range body.Batches {
			if batch, _ := lib.findTrash(id); batch == nil {
				done = append(done, id)
				failed = append(failed, "批次 "+id+" 已不存在或已处理，请核对原位置")
				continue
			}
			if _, err := lib.restoreTrash(id); err != nil {
				failed = append(failed, err.Error())
			} else {
				done = append(done, id)
				restoredBatches++
			}
		}
		lib.note(r, "delete", fmt.Sprintf("恢复重复整理批次 %d 个", restoredBatches))
		writeJSON(w, 200, map[string]any{"restored": done, "errors": failed})
		return
	}
	lib.mu.Lock()
	groups := lib.dupReviewGroups()
	byKey := map[string]dupReviewGroup{}
	for _, g := range groups {
		byKey[g.Key] = g
	}
	if body.Action == "keep" || body.Action == "unkeep" {
		if group, ok := byKey[body.Group]; !ok || !lib.streamDupGroupVisible(group, lib.visibilityFor(r)) {
			lib.mu.Unlock()
			writeJSON(w, 409, map[string]string{"error": "分组已变化，请刷新后核对"})
			return
		}
		previous := lib.settings.KeptDuplicates
		next := map[string]bool{}
		for key, kept := range previous {
			if _, ok := byKey[key]; ok && kept {
				next[key] = true
			}
		}
		if body.Action == "keep" {
			next[body.Group] = true
		} else {
			delete(next, body.Group)
		}
		lib.settings.KeptDuplicates = next
		err := writeJSONAtomic(lib.dataPath("settings.json"), lib.settings)
		if err != nil {
			lib.settings.KeptDuplicates = previous
		}
		lib.refreshKeptDupsLocked()
		lib.mu.Unlock()
		if err != nil {
			writeJSON(w, 500, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]bool{"ok": true})
		return
	}
	if body.Action != "delete" || len(body.Choices) == 0 {
		lib.mu.Unlock()
		writeJSON(w, 400, map[string]string{"error": "请选择待删除的素材"})
		return
	}
	if !lib.settings.AllowDelete {
		lib.mu.Unlock()
		writeJSON(w, 403, map[string]string{"error": "请先在设置 → 记录与恢复 → 回收站开启允许删除"})
		return
	}
	byRoot := map[int][]trashTarget{}
	idsByRoot := map[int][]string{}
	seen := map[string]bool{}
	touched := map[string]bool{}
	var validation error
	for _, choice := range body.Choices {
		if seen[choice.ID] {
			continue
		}
		seen[choice.ID] = true
		g, ok := byKey[choice.Group]
		touched[choice.Group] = true
		member := false
		for _, m := range g.Members {
			if m.ID == choice.ID {
				member = true
				break
			}
		}
		item := lib.byID[choice.ID]
		if !ok || !member || item == nil || g.Kept || !lib.streamDupGroupVisible(g, lib.visibilityFor(r)) {
			validation = errors.New("已选分组发生变化或被标记保留，请刷新后重新核对")
			break
		}
		paths, err := itemPaths(item)
		if err != nil {
			validation = err
			break
		}
		if len(paths) == 0 {
			validation = errors.New("素材没有可删除的文件，请刷新后重新核对")
			break
		}
		byRoot[item.Root] = append(byRoot[item.Root], trashTarget{title: item.Title, cover: itemCoverRel(item), paths: paths, adult: lib.isAdultLocked(item)})
		idsByRoot[item.Root] = append(idsByRoot[item.Root], item.ID)
	}
	type ownedPath struct {
		name, id string
		selected bool
	}
	var diskPaths []ownedPath
	type fileCheck struct {
		path, title string
		size        int64
	}
	var checks []fileCheck
	if validation == nil {
		for key := range touched {
			for _, member := range byKey[key].Members {
				item := lib.byID[member.ID]
				for _, file := range item.Files {
					checks = append(checks, fileCheck{
						path:  filepath.Join(displayPath(lib.rootPaths()[item.Root], item.Base), filepath.FromSlash(file.Name)),
						title: item.Title, size: file.Size,
					})
				}
				paths, _ := itemPaths(item)
				for _, relative := range paths {
					absolute := filepath.ToSlash(filepath.Clean(displayPath(lib.rootPaths()[item.Root], relative)))
					if filepath.Separator == '\\' {
						absolute = strings.ToLower(absolute)
					}
					diskPaths = append(diskPaths, ownedPath{absolute, item.ID, seen[item.ID]})
				}
			}
		}
	}
	lib.mu.Unlock()
	if validation != nil {
		writeJSON(w, 409, map[string]string{"error": validation.Error()})
		return
	}
	for _, check := range checks {
		info, err := os.Lstat(check.path)
		if err != nil || !info.Mode().IsRegular() || info.Size() != check.size {
			writeJSON(w, 409, map[string]string{"error": "「" + check.title + "」的素材文件已变化，请重新扫描后核对"})
			return
		}
	}
	// 拒绝跨素材重叠的目录 / 文件，避免一份的删除顺带带走另一份。
	for i := range diskPaths {
		if resolved, err := filepath.EvalSymlinks(filepath.FromSlash(diskPaths[i].name)); err == nil {
			diskPaths[i].name = filepath.ToSlash(resolved)
			if filepath.Separator == '\\' {
				diskPaths[i].name = strings.ToLower(diskPaths[i].name)
			}
		}
	}
	for i, a := range diskPaths {
		for _, b := range diskPaths[:i] {
			if a.id != b.id && (a.selected || b.selected) &&
				(a.name == b.name || strings.HasPrefix(a.name, b.name+"/") || strings.HasPrefix(b.name, a.name+"/")) {
				writeJSON(w, 409, map[string]string{"error": "所选素材与其他副本的文件路径重叠，请分开核对"})
				return
			}
		}
	}
	roots := []int{}
	for root := range byRoot {
		roots = append(roots, root)
	}
	sort.Ints(roots)
	batches, removed, partial := []string{}, []string{}, []string{}
	message := ""
	for _, root := range roots {
		targets := byRoot[root]
		batch, err := lib.moveToTrashAs(root, targets, false, user.Name)
		if batch != nil {
			batches = append(batches, batch.ID)
			for i, record := range batch.Items {
				if len(record.Entries) == len(targets[i].paths) {
					removed = append(removed, idsByRoot[root][i])
				} else {
					partial = append(partial, idsByRoot[root][i])
				}
			}
		}
		if err != nil {
			message = err.Error()
			break
		}
	}
	if len(batches) > 0 {
		lib.note(r, "delete", fmt.Sprintf("重复整理：完整移入回收站 %d 项，部分处理 %d 项", len(removed), len(partial)))
		go lib.rescan()
	}
	writeJSON(w, 200, map[string]any{"batches": batches, "removed": removed, "partial": partial, "error": message})
}
