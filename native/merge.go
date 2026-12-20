package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"
)

// 合并补全：同一个 BOOTH 商品分几次下载、存成了几个素材（比如先下了 Airi、Manuka，后来又下了 Mizuki、Sio），
// 合并成一个商品文件夹「<商品号> <精简标题>」：
//   - 新文件夹建在最早那份所在的位置；已经有以商品号开头的素材文件夹时直接并进去；
//   - 各份的压缩包、预览图、下载说明全部移进去（素材文件夹是把里面的东西移进去，移空的旧文件夹随后删掉）；
//   - 同名文件由用户逐个选：后来的那个改名（文件名后加入库日期）两个都留，或删掉其中一个（移进回收站，需打开「允许删除」）；
//   - 合并后模型都在别的包里的多余压缩包列出来，可以顺手删掉；
//   - 一批移动记录，可以撤销（连同建的文件夹、删掉的旧文件夹）。

type mergeFile struct {
	Name    string   `json:"name"`
	Size    int64    `json:"size"`
	Kind    string   `json:"kind"` // archive | image | note | folder | file
	Avatars []string `json:"avatars,omitempty"`
	From    string   `json:"from"` // 相对授权根目录
	sidecar bool
}

// comparisonSidecars uses the same preview and note classification as the item detail.
// Images in a picture pack or a standalone image are the material itself.
func comparisonSidecars(item *Item) map[string]bool {
	sidecars := make(map[string]bool, len(item.Images)+len(item.Notes))
	for _, name := range item.Notes {
		sidecars[filepath.ToSlash(name)] = true
	}
	if item.Kind != "pack" && item.Kind != "image" {
		for _, name := range item.Images {
			sidecars[filepath.ToSlash(name)] = true
		}
	}
	for _, file := range item.Files {
		delete(sidecars, filepath.ToSlash(file.Name))
	}
	return sidecars
}

type mergeMember struct {
	ID       string      `json:"id"`
	Title    string      `json:"title"`
	Display  string      `json:"display,omitempty"`
	Path     string      `json:"path"` // 所在文件夹（树路径）
	Added    int64       `json:"added"`
	IsTarget bool        `json:"isTarget,omitempty"`
	Files    []mergeFile `json:"files"`
}

type mergeSide struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Size  int64  `json:"size"`
	From  string `json:"from"`
	Path  string `json:"path"` // 所在文件夹（树路径）
	Added int64  `json:"added,omitempty"`
}

type mergeConflict struct {
	Key     string    `json:"key"` // 后来那份的原位置，作为选择的键
	Name    string    `json:"name"`
	Kind    string    `json:"kind"`
	Older   mergeSide `json:"older"`
	Newer   mergeSide `json:"newer"`
	Same    bool      `json:"same"`    // 同名同大小，多半是同一个文件
	Renamed string    `json:"renamed"` // 选「两个都留」时后来那个的新名字
}

type mergeVariation struct {
	Name    string   `json:"name"`
	Avatars []string `json:"avatars"`
	Have    bool     `json:"have"`
}

type mergeExtra struct {
	From    string   `json:"from"`
	Name    string   `json:"name"`
	Size    int64    `json:"size"`
	Avatars []string `json:"avatars"`
	Member  string   `json:"member"`
}

type mergePlan struct {
	Booth        string           `json:"booth"`
	Title        string           `json:"title"`
	Root         int              `json:"root"`
	Target       string           `json:"target"`     // 相对授权根目录
	TargetPath   string           `json:"targetPath"` // 树路径
	TargetExists bool             `json:"targetExists"`
	Members      []mergeMember    `json:"members"`
	Conflicts    []mergeConflict  `json:"conflicts"`
	Variations   []mergeVariation `json:"variations"`
	Redundant    []mergeExtra     `json:"redundant"` // 合并后多余的压缩包（模型都在别的包里）
	AllowDelete  bool             `json:"allowDelete"`

	moves     []mergeOp // 不含冲突的后来者
	emptyDirs []string  // 合并后会移空、随后删掉的素材文件夹
	rootDir   string
}

var folderNameUnsafe = regexp.MustCompile(`[/\\:*?"<>|]+`)

// trimSymbols：去掉首尾的装饰符号（「++Angelic Melody ++」→「Angelic Melody」）。
func trimSymbols(s string) string {
	keep := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }
	return strings.TrimSpace(strings.TrimRightFunc(strings.TrimLeftFunc(s, func(r rune) bool { return !keep(r) }), func(r rune) bool { return !keep(r) && r != ')' && r != '）' }))
}

// safeFolderTitle：标题做文件夹名用：去掉不能用的字符，压掉空白，限制长度。
func safeFolderTitle(s string) string {
	s = folderNameUnsafe.ReplaceAllString(s, " ")
	s = strings.Join(strings.FieldsFunc(s, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }), " ")
	if r := []rune(s); len(r) > 80 {
		s = string(r[:80])
	}
	return strings.TrimRight(strings.TrimLeft(s, ".@# "), ". ")
}

var multiExt = regexp.MustCompile(`(?i)(\.part\d+\.rar|\.(?:7z|zip|rar)\.\d{3}|\.tar\.(?:gz|xz|bz2)|\.[^.\s]{1,12})$`)

// datedName：「X.zip」→「X (2026-10-27).zip」；分卷、.tar.gz 等把日期插在整段扩展名前面。
func datedName(name string, added int64, taken func(string) bool) string {
	date := time.Unix(added, 0).Format("2006-01-02")
	stem, ext := name, ""
	if m := multiExt.FindStringIndex(name); m != nil && m[0] > 0 {
		stem, ext = name[:m[0]], name[m[0]:]
	}
	out := stem + " (" + date + ")" + ext
	for i := 2; taken(out); i++ {
		out = fmt.Sprintf("%s (%s %d)%s", stem, date, i, ext)
	}
	return out
}

func entryKind(name string, dir bool) string {
	ext := strings.ToLower(filepath.Ext(name))
	switch {
	case dir:
		return "folder"
	case archiveExts[ext]:
		return "archive"
	case imageExts[ext]:
		return "image"
	case noteExts[ext]:
		return "note"
	}
	return "file"
}

// buildMergePlan：计算 id 所在那组的合并方案（不改动任何文件）。
func (lib *library) buildMergePlan(id string) (*mergePlan, error) {
	lib.mu.RLock()
	item := lib.item(id)
	d := lib.dups[id]
	if item == nil {
		lib.mu.RUnlock()
		return nil, errors.New("素材已不存在，请刷新后重试")
	}
	if d == nil || item.Booth == "" {
		lib.mu.RUnlock()
		return nil, errors.New("没有找到同一个 BOOTH 商品的其他几份")
	}
	var members []*Item
	for _, mid := range lib.dupMembers[d.group] {
		if m := lib.item(mid); m != nil {
			members = append(members, m)
		}
	}
	info := lib.boothCache[item.Booth]
	fileAv := lib.fileAvatars
	m := newMatcher(lib.singleNames, lib.aliasText())
	plan := &mergePlan{Booth: item.Booth, Root: item.Root, AllowDelete: lib.settings.AllowDelete,
		Conflicts: []mergeConflict{}, Variations: []mergeVariation{}, Redundant: []mergeExtra{}}
	if item.Root < len(lib.rootPaths()) {
		plan.rootDir = lib.rootPaths()[item.Root]
	}
	lib.mu.RUnlock()

	if len(members) < 2 {
		return nil, errors.New("这一组只剩一个素材了，请刷新后重试")
	}
	for _, mem := range members {
		switch {
		case mem.Booth != item.Booth:
			return nil, errors.New("这一组里有不是同一个 BOOTH 商品的素材，不能合并（可能是同名同大小的文件）")
		case mem.Root != item.Root:
			return nil, errors.New("这几份在不同的授权目录里，不能合并")
		case len(mem.Parts) > 0:
			return nil, fmt.Errorf("「%s」是散放的工程文件，不能合并", mem.Title)
		}
	}
	if plan.rootDir == "" {
		return nil, errors.New("授权目录不存在")
	}
	sort.SliceStable(members, func(i, j int) bool { return members[i].Added < members[j].Added })

	// 标题与目标文件夹：优先用自己存的素材名（精简后），不行再用 BOOTH 商品名
	var names []string
	for _, mem := range members {
		names = append(names, mem.Title)
	}
	if info != nil && info.Status == "ok" && info.Name != "" {
		names = append(names, info.Name)
	}
	title := ""
	for _, n := range names {
		if t := safeFolderTitle(trimSymbols(cleanTitle(n))); len([]rune(t)) >= 2 && boothFromName(t) == "" {
			title = t
			break
		}
	}
	plan.Title = title
	targetIdx := -1
	for i, mem := range members {
		if (mem.Kind == "folder" || mem.Kind == "extracted" || mem.Kind == "pack") && boothFromName(path.Base(mem.Base)) == item.Booth {
			targetIdx = i
			break
		}
	}
	if targetIdx >= 0 {
		plan.Target, plan.TargetExists = members[targetIdx].Base, true
	} else {
		first := members[0]
		parent := first.Base
		if first.Kind == "folder" || first.Kind == "extracted" || first.Kind == "pack" {
			parent = path.Dir(first.Base)
			if parent == "." {
				parent = ""
			}
		}
		name := strings.TrimSpace(item.Booth + " " + title)
		if err := validFolderName(name); err != nil {
			name = item.Booth
		}
		plan.Target = path.Join(parent, name)
		if st, err := os.Stat(displayPath(plan.rootDir, plan.Target)); err == nil {
			if !st.IsDir() {
				return nil, fmt.Errorf("「%s」已经是一个文件，不能建同名文件夹", name)
			}
			plan.TargetExists = true
		}
	}
	plan.TargetPath = treePath(item.Root, plan.Target)

	// 目标里已有的东西先占名
	type claim struct {
		side   mergeSide
		kind   string
		member int
	}
	claims := map[string]*claim{}
	if plan.TargetExists {
		entries, _ := os.ReadDir(displayPath(plan.rootDir, plan.Target))
		for _, e := range entries {
			if skipName(e.Name()) {
				continue
			}
			rel := path.Join(plan.Target, e.Name())
			size, _ := pathSize(displayPath(plan.rootDir, rel))
			owner := mergeSide{Title: "目标文件夹里已有", Size: size, From: rel, Path: treePath(item.Root, plan.Target)}
			if targetIdx >= 0 {
				owner.ID, owner.Title, owner.Added = members[targetIdx].ID, members[targetIdx].Title, members[targetIdx].Added
			}
			claims[e.Name()] = &claim{side: owner, kind: entryKind(e.Name(), e.IsDir()), member: targetIdx}
		}
	}

	for i, mem := range members {
		mm := mergeMember{ID: mem.ID, Title: mem.Title, Path: treePath(mem.Root, mem.Dir), Added: mem.Added, IsTarget: i == targetIdx, Files: []mergeFile{}}
		sidecars := comparisonSidecars(mem)
		if clean := cleanTitle(mem.Title); clean != mem.Title {
			mm.Display = clean
		}
		var sources []string
		folder := mem.Kind == "folder" || mem.Kind == "extracted" || mem.Kind == "pack"
		if folder {
			entries, err := os.ReadDir(displayPath(plan.rootDir, mem.Base))
			if err != nil {
				return nil, fmt.Errorf("读不到「%s」：%v", mem.Title, err)
			}
			for _, e := range entries {
				if !skipName(e.Name()) {
					sources = append(sources, path.Join(mem.Base, e.Name()))
				}
			}
			if i != targetIdx {
				plan.emptyDirs = append(plan.emptyDirs, mem.Base)
			}
		} else {
			paths, err := itemPaths(mem)
			if err != nil {
				return nil, err
			}
			sources = paths
		}
		for _, from := range sources {
			name := path.Base(from)
			abs := displayPath(plan.rootDir, from)
			size, dir := pathSize(abs)
			f := mergeFile{Name: name, Size: size, Kind: entryKind(name, dir), From: from}
			f.sidecar = !dir && sidecars[strings.TrimPrefix(from, mem.Base+"/")]
			if folder {
				f.Avatars = fileAv[mem.ID][strings.TrimPrefix(from, mem.Base+"/")]
			} else {
				f.Avatars = fileAv[mem.ID][name]
			}
			mm.Files = append(mm.Files, f)
			if i == targetIdx {
				continue // 已经在目标文件夹里
			}
			if c := claims[name]; c != nil {
				plan.Conflicts = append(plan.Conflicts, mergeConflict{
					Key: from, Name: name, Kind: f.Kind, Older: c.side,
					Newer: mergeSide{ID: mem.ID, Title: mem.Title, Size: size, From: from, Path: mm.Path, Added: mem.Added},
					Same:  !dir && c.kind != "folder" && c.side.Size == size,
				})
				continue
			}
			claims[name] = &claim{side: mergeSide{ID: mem.ID, Title: mem.Title, Size: size, From: from, Path: mm.Path, Added: mem.Added}, kind: f.Kind, member: i}
			plan.moves = append(plan.moves, mergeOp{From: from, To: path.Join(plan.Target, name)})
		}
		plan.Members = append(plan.Members, mm)
	}
	taken := func(n string) bool {
		_, ok := claims[n]
		return ok
	}
	for i := range plan.Conflicts {
		c := &plan.Conflicts[i]
		added := int64(0)
		for _, mem := range members {
			if mem.ID == c.Newer.ID {
				added = mem.Added
			}
		}
		c.Renamed = datedName(c.Name, added, taken)
		claims[c.Renamed] = &claim{}
	}

	// BOOTH 款式对照：哪些款式（按模型）合并后有了
	have := map[string]bool{}
	for _, mm := range plan.Members {
		for _, f := range mm.Files {
			for _, a := range f.Avatars {
				have[a] = true
			}
		}
	}
	if info != nil && info.Status == "ok" {
		for _, v := range info.Variations {
			names := m.findAll([]string{v})
			if len(names) == 0 {
				continue // fullset、单买的小物件等
			}
			mv := mergeVariation{Name: v, Avatars: names}
			for _, n := range names {
				mv.Have = mv.Have || have[n]
			}
			plan.Variations = append(plan.Variations, mv)
		}
	}

	// 多余的压缩包：从后往前看，模型全在其余（还没判为多余的）压缩包里
	type arch struct {
		f      mergeFile
		member string
	}
	var archives []arch
	for _, mm := range plan.Members {
		for _, f := range mm.Files {
			if f.Kind == "archive" {
				archives = append(archives, arch{f, mm.ID})
			}
		}
	}
	dropped := map[int]bool{}
	for i := len(archives) - 1; i >= 0; i-- {
		a := archives[i]
		if len(a.f.Avatars) == 0 {
			continue
		}
		covered := true
		for _, name := range a.f.Avatars {
			found := false
			for j, b := range archives {
				if j != i && !dropped[j] && containsString(b.f.Avatars, name) {
					found = true
					break
				}
			}
			if !found {
				covered = false
				break
			}
		}
		if covered {
			dropped[i] = true
			plan.Redundant = append(plan.Redundant, mergeExtra{From: a.f.From, Name: a.f.Name, Size: a.f.Size, Avatars: a.f.Avatars, Member: a.member})
		}
	}
	return plan, nil
}

// applyMerge 按用户的选择执行。choices：冲突的 Key → rename | delete-new | delete-old；extra：顺手删掉的多余压缩包（原位置）。
func (lib *library) applyMerge(id string, choices map[string]string, extra []string) (map[string]any, error) {
	fileOpsMu.Lock()
	defer fileOpsMu.Unlock()
	lib.mu.RLock()
	scanning := lib.scanning
	lib.mu.RUnlock()
	if scanning {
		return nil, errors.New("正在扫描资源库，扫描完成后再合并")
	}
	plan, err := lib.buildMergePlan(id)
	if err != nil {
		return nil, err
	}
	moves := append([]mergeOp(nil), plan.moves...)
	var trash []trashTarget
	cancel := map[string]bool{} // 不再移动的（被删掉的旧文件）
	for _, c := range plan.Conflicts {
		switch choices[c.Key] {
		case "rename":
			moves = append(moves, mergeOp{From: c.Newer.From, To: path.Join(plan.Target, c.Renamed)})
		case "delete-new":
			trash = append(trash, trashTarget{title: c.Newer.Title + " · " + c.Name, paths: []string{c.Newer.From}})
		case "delete-old":
			trash = append(trash, trashTarget{title: c.Older.Title + " · " + c.Name, paths: []string{c.Older.From}})
			cancel[c.Older.From] = true
			moves = append(moves, mergeOp{From: c.Newer.From, To: path.Join(plan.Target, c.Name)})
		default:
			return nil, fmt.Errorf("同名文件「%s」还没选怎么处理", c.Name)
		}
		if strings.HasPrefix(choices[c.Key], "delete") && !plan.AllowDelete {
			return nil, errors.New("删除功能没有打开：请在 设置 → 记录与恢复 → 回收站 里打开「允许删除」，或者选「两个都留」")
		}
	}
	if len(extra) > 0 {
		if !plan.AllowDelete {
			return nil, errors.New("删除功能没有打开，不能删除多余的压缩包")
		}
		allowed := map[string]string{}
		for _, r := range plan.Redundant {
			allowed[r.From] = r.Name
		}
		for _, from := range extra {
			name, ok := allowed[from]
			if !ok {
				return nil, errors.New("要删除的压缩包不在多余列表里，请刷新后重试")
			}
			if cancel[from] {
				continue
			}
			trash = append(trash, trashTarget{title: "多余的压缩包 · " + name, paths: []string{from}})
			cancel[from] = true
		}
	}
	var final []mergeOp
	for _, op := range moves {
		if !cancel[op.From] {
			final = append(final, op)
		}
	}

	result := map[string]any{"ok": true, "target": plan.TargetPath}
	// 先删（把同名的位置腾出来），再建文件夹、移动
	if len(trash) > 0 {
		batch, err := lib.moveToTrashWith(plan.Root, trash, false)
		if err != nil {
			return nil, err
		}
		result["trashBatch"] = batch.ID
		result["trashed"] = len(batch.Items)
	}
	rootDir := plan.rootDir
	batch := &moveBatch{ID: newBatchID(), Time: time.Now(), Root: plan.Root, Target: plan.Target}
	if !plan.TargetExists {
		if err := os.Mkdir(displayPath(rootDir, plan.Target), 0o775); err != nil {
			go lib.rescan()
			return nil, describeRenameError(err, plan.Title)
		}
		batch.CreatedDir = plan.Target
	}
	byMember := map[string]*moveItemRecord{}
	var order []string
	var failure error
	for _, op := range final {
		if exists(displayPath(rootDir, op.To)) {
			failure = fmt.Errorf("目标文件夹里已经有「%s」，停止合并（已移动的可以撤销）", path.Base(op.To))
			break
		}
		if err := os.Rename(displayPath(rootDir, op.From), displayPath(rootDir, op.To)); err != nil {
			failure = describeRenameError(err, path.Base(op.From))
			break
		}
		owner := path.Dir(op.From)
		rec := byMember[owner]
		if rec == nil {
			rec = &moveItemRecord{Title: "合并：" + path.Base(owner)}
			for _, mm := range plan.Members {
				for _, f := range mm.Files {
					if f.From == op.From {
						rec.Title = "合并：" + mm.Title
					}
				}
			}
			byMember[owner] = rec
			order = append(order, owner)
		}
		rec.Entries = append(rec.Entries, moveEntry{From: op.From, To: op.To})
	}
	for _, owner := range order {
		batch.Items = append(batch.Items, *byMember[owner])
	}
	if failure == nil {
		for _, dir := range plan.emptyDirs {
			if os.Remove(displayPath(rootDir, dir)) == nil { // 只删真正移空的
				batch.RemovedDirs = append(batch.RemovedDirs, dir)
			}
		}
	} else {
		batch.Partial = failure.Error()
	}
	if len(batch.Items) > 0 || batch.CreatedDir != "" {
		if err := lib.saveMoves(append(lib.loadMoves(), batch)); err != nil {
			log.Printf("移动记录保存失败：%v", err)
		}
		lib.migrateListings(rootDir, batch.Items, false)
		result["batch"] = batch.ID
	}
	moved := 0
	for _, rec := range batch.Items {
		moved += len(rec.Entries)
	}
	result["moved"] = moved
	result["title"] = plan.Title
	log.Printf("合并 %s：移动 %d 项到 %s", plan.Booth, moved, plan.Target)
	go lib.rescan()
	if failure != nil {
		return result, failure
	}
	return result, nil
}

// handleMerge：GET ?id= 合并方案；POST {id, choices, extra} 执行。
func (lib *library) handleMerge(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		plan, err := lib.buildMergePlan(r.URL.Query().Get("id"))
		if err != nil {
			writeJSON(w, 400, map[string]string{"error": err.Error()})
			return
		}
		plan.AllowDelete = plan.AllowDelete && lib.canDelete(r)
		for i := range plan.Members {
			member := &plan.Members[i]
			member.Files = slices.DeleteFunc(member.Files, func(file mergeFile) bool { return file.sidecar })
		}
		writeJSON(w, 200, plan)
		return
	}
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]string{"error": "不支持"})
		return
	}
	var body struct {
		ID      string            `json:"id"`
		Choices map[string]string `json:"choices"`
		Extra   []string          `json:"extra"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&body); err != nil {
		writeJSON(w, 400, map[string]string{"error": "请求格式错误"})
		return
	}
	if !lib.canDelete(r) {
		deletes := len(body.Extra) > 0
		for _, c := range body.Choices {
			deletes = deletes || strings.HasPrefix(c, "delete")
		}
		if deletes {
			writeJSON(w, 403, map[string]string{"error": "这个账号没有「删除」权限：同名文件请选「两个都留」，不要勾选顺手删掉的压缩包"})
			return
		}
	}
	result, err := lib.applyMerge(body.ID, body.Choices, body.Extra)
	if id, ok := result["batch"].(string); ok {
		lib.tagMoves(r, id)
		title, _ := result["title"].(string)
		lib.note(r, "merge", "合并补全「"+title+"」")
		lib.contrib(r, "fix", "合并补全「"+title+"」", lib.contribs.pts("merge"), []string{"merge:" + title}, []string{id})
	}
	if err != nil {
		if result == nil {
			result = map[string]any{}
		}
		result["error"] = err.Error()
		writeJSON(w, 409, result)
		return
	}
	writeJSON(w, 200, result)
}
