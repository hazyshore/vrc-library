package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

type importLocation struct{ Root, Path, Kind string }
type importUpload struct{ ID, Path string }
type importProof struct {
	Path, Hash string
	Size       int64
}
type sourceImportRequest struct {
	Metadata                  importMetadata
	Thumbnail                 []byte
	Favorite                  bool
	Title, Booth, Destination string
	Existing                  []importLocation
	Uploads                   []importUpload
	Proofs                    []importProof
}
type sourceImportResult struct {
	Warning string   `json:"warning,omitempty"`
	Copied  int      `json:"copied"`
	Reused  int      `json:"reused"`
	Skipped int      `json:"skipped"`
	Bound   int      `json:"bound"`
	Need    []string `json:"need,omitempty"`
	Folder  string   `json:"folder,omitempty"`
}

func importBindingKey(it *Item) string {
	rel := it.Base
	if !importOwnsDir(it) {
		switch {
		case len(it.Files) > 0:
			rel = path.Join(rel, it.Files[0].Name)
		case len(it.Images) > 0:
			rel = path.Join(rel, it.Images[0])
		default:
			return "id:" + it.ID
		}
	}
	return treePath(it.Root, rel)
}

func (lib *library) importBindingLocked(it *Item) bool {
	return it.Booth != "" && lib.settings.ImportBindings[importBindingKey(it)] == it.Booth
}

func (lib *library) keepImportOriginalLocked(it *Item) bool {
	if len(lib.settings.ImportBindings) == 0 {
		return false
	}
	id, ok := lib.settings.ImportBindings[importBindingKey(it)]
	return ok && (id == "" || id == it.Booth)
}

type importMember struct {
	rel, staged string
	size        int64
	hash        [sha256.Size]byte
}

func importPathOK(p string) bool {
	if !fs.ValidPath(p) || p == "." || strings.ContainsAny(p, "\\:\x00") {
		return false
	}
	for _, s := range strings.Split(p, "/") {
		if skipName(s) || !filepath.IsLocal(s) || validFolderName(s) != nil {
			return false
		}
	}
	return true
}

func importOwnsDir(it *Item) bool {
	return len(it.Parts) == 0 && it.Base != "" && (it.Kind == "folder" || it.Kind == "pack" || it.Kind == "extracted")
}

func importPathKey(s string) string {
	if runtime.GOOS == "windows" {
		return strings.ToLower(s)
	}
	return s
}

func importListed(it *Item, name string) bool {
	key := importPathKey(name)
	equal := func(p string) bool { return importPathKey(p) == key }
	return slices.ContainsFunc(it.Images, equal) || slices.ContainsFunc(it.Notes, equal) || slices.ContainsFunc(it.Documents, equal) ||
		slices.ContainsFunc(it.Files, func(f FileEntry) bool { return equal(f.Name) })
}

func importOwner(items []*Item, root int, rel string) (*Item, error) {
	rel = importPathKey(rel)
	var owner *Item
	for _, it := range items {
		if it.Root != root {
			continue
		}
		base := importPathKey(it.Base)
		inside := importOwnsDir(it) && (rel == base || strings.HasPrefix(rel, base+"/"))
		if !inside {
			prefix := ""
			if it.Base != "" {
				prefix = base + "/"
			}
			if !strings.HasPrefix(rel, prefix) {
				continue
			}
			name := strings.TrimPrefix(rel, prefix)
			if !importListed(it, name) {
				continue
			}
		}
		if owner != nil && owner.ID != it.ID {
			return nil, errors.New("路径对应多张素材卡，请先核对原库")
		}
		owner = it
	}
	return owner, nil
}

func importedFolder(roots []string, root int, rel string) (*Item, error) {
	s := scanner{roots: roots, oldNotes: map[string]string{}, newNotes: map[string]string{}, opts: scanOptions{FolderModes: map[string]string{treePath(root, rel): "item"}}, watch: map[string]int64{}}
	n := s.read(root, displayPath(roots[root], rel), rel, nil, nil)
	if len(s.errors) > 0 {
		return nil, errors.New("无法读取商品目录")
	}
	if n.count == 0 {
		return nil, errors.New("目录中没有可迁入的原件")
	}
	s.classify(root, n)
	if len(s.items) != 1 {
		return nil, errors.New("无法定位商品文件夹")
	}
	return s.items[0], nil
}

func importHash(ctx context.Context, r io.Reader) ([32]byte, error) {
	h := sha256.New()
	buf := make([]byte, 128<<10)
	for {
		if err := ctx.Err(); err != nil {
			return [32]byte{}, err
		}
		n, err := r.Read(buf)
		h.Write(buf[:n])
		if err == io.EOF {
			break
		}
		if err != nil {
			return [32]byte{}, err
		}
	}
	var sum [32]byte
	copy(sum[:], h.Sum(nil))
	return sum, nil
}

func matchesImportMember(ctx context.Context, r *os.Root, rel string, f importMember) bool {
	info, err := r.Stat(filepath.FromSlash(rel))
	if err != nil || !info.Mode().IsRegular() || info.Size() != f.size {
		return false
	}
	in, err := r.Open(filepath.FromSlash(rel))
	if err != nil {
		return false
	}
	defer in.Close()
	sum, err := importHash(ctx, in)
	return err == nil && sum == f.hash
}

// Name and size are only candidate hints. All available members must match
// the same card byte for byte and retain their relative folder layout.
func (lib *library) importDuplicate(ctx context.Context, roots []string, items []*Item, title string, files []importMember) (*Item, error) {
	if len(files) == 0 {
		return nil, nil
	}
	anchor := files[0]
	for _, f := range files {
		if f.size > anchor.size {
			anchor = f
		}
	}
	handles := map[int]*os.Root{}
	defer func() {
		for _, r := range handles {
			r.Close()
		}
	}()
	type candidate struct {
		item  *Item
		names []string
	}
	var candidates []candidate
	lib.mu.RLock()
	for _, it := range items {

		var names []string
		for _, f := range it.Files {
			if f.Size == anchor.size {
				names = append(names, f.Name)
			}
		}
		for _, list := range [][]string{it.Images, it.Documents, it.Notes} {
			for _, n := range list {
				if path.Base(n) == path.Base(anchor.rel) || it.Kind == "image" && it.Size == anchor.size {
					names = append(names, n)
				}
			}
		}
		if len(names) == 0 && importOwnsDir(it) && strings.EqualFold(it.Title, title) {
			names = append(names, anchor.rel)
		}
		if len(names) == 0 {
			continue
		}
		candidates = append(candidates, candidate{it, names})
	}
	lib.mu.RUnlock()
	var found *Item
	for _, c := range candidates {
		it, names := c.item, c.names
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		r := handles[it.Root]
		if r == nil {
			var err error
			r, err = os.OpenRoot(roots[it.Root])
			if err != nil {
				continue
			}
			handles[it.Root] = r
		}
		for _, n := range names {
			if len(files) > 1 && n != anchor.rel && !strings.HasSuffix(n, "/"+anchor.rel) {
				continue
			}
			if !matchesImportMember(ctx, r, path.Join(it.Base, n), anchor) {
				continue
			}
			base := path.Join(it.Base, strings.TrimSuffix(n, anchor.rel))
			ok := true
			for _, f := range files {
				if f.rel == anchor.rel {
					continue
				}
				member := path.Join(base, f.rel)
				if !importOwnsDir(it) {
					lib.mu.RLock()
					owned, _ := importOwner([]*Item{it}, it.Root, member)
					lib.mu.RUnlock()
					if owned == nil {
						ok = false
						break
					}
				}
				if !matchesImportMember(ctx, r, member, f) {
					ok = false
					break
				}
			}
			if !ok {
				continue
			}
			if found != nil && found.ID != it.ID {
				return nil, errors.New("库内有多份相同的原件，请改用授权目录定位具体素材")
			}
			found = it
			break
		}
	}
	return found, ctx.Err()
}

func (lib *library) handleLibraryMigrationImport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]string{"error": "需要 POST"})
		return
	}
	var req sourceImportRequest
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<20)).Decode(&req) != nil || len(req.Existing)+max(len(req.Uploads), len(req.Proofs)) > 50000 || len(req.Title) > 2048 || req.Booth != "" && parseBoothRef(req.Booth) != req.Booth {
		writeJSON(w, 400, map[string]string{"error": "迁入清单或 BOOTH 商品号无效"})
		return
	}
	result, err := lib.importSource(r.Context(), uploadUser(r), req)
	if err != nil {
		writeJSON(w, 409, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, 200, result)
}

func migrationFileItem(root int, rel, title string, st fs.FileInfo) *Item {
	base := path.Dir(rel)
	if base == "." {
		base = ""
	}
	if title == "" {
		title = path.Base(rel)
	}
	return &Item{ID: itemID(root, "migration-file", rel), Root: root, Kind: "pair", Base: base, Dir: base, Title: title, Size: st.Size(), MTime: st.ModTime().Unix(), Files: []FileEntry{{path.Base(rel), st.Size(), strings.TrimPrefix(path.Ext(rel), ".")}}}
}

func appendImportFiles(items []*Item, roots []string, paths map[string]string) []*Item {
	for _, key := range slices.Sorted(maps.Keys(paths)) {
		title := paths[key]
		head, rel, ok := strings.Cut(key, "/")
		if !ok || !importPathOK(rel) {
			continue
		}
		root, err := strconv.Atoi(head)
		if err != nil || root < 0 || root >= len(roots) {
			continue
		}
		owner, err := importOwner(items, root, rel)
		if err != nil {
			continue
		}
		name := rel
		if owner != nil {
			local, err := filepath.Rel(filepath.FromSlash(owner.Base), filepath.FromSlash(rel))
			if err != nil {
				continue
			}
			name = filepath.ToSlash(local)
		}
		if owner != nil && importListed(owner, name) {
			continue
		}
		r, err := os.OpenRoot(roots[root])
		if err != nil {
			continue
		}
		st, err := r.Stat(filepath.FromSlash(rel))
		r.Close()
		if err == nil && st.Mode().IsRegular() {
			if owner == nil {
				items = append(items, migrationFileItem(root, rel, title, st))
			} else {
				owner.Files = append(owner.Files, FileEntry{name, st.Size(), strings.TrimPrefix(path.Ext(name), ".")})
			}
		}
	}
	return items
}

// Validate complete, user-owned staging sessions before taking the scan/move lock.
func (lib *library) readImportMembers(ctx context.Context, user string, dest int, req sourceImportRequest) ([]importMember, func(), error) {
	var locks []func()
	release := func() {
		for _, unlock := range locks {
			unlock()
		}
	}
	var files []importMember
	seen := map[string]bool{}
	for _, u := range req.Uploads {
		if !importPathOK(u.Path) || seen[strings.ToLower(u.Path)] {
			return nil, release, errors.New("素材成员路径重复或无效")
		}
		seen[strings.ToLower(u.Path)] = true
		dir, m, err := lib.findUpload(u.ID, user)
		if err != nil || !m.Migration || m.Root != dest || m.Name != path.Base(u.Path) {
			return nil, release, errors.New("暂存会话已失效，请重新迁入")
		}
		unlock, ok := lockUpload(dir, false)
		if !ok {
			return nil, release, errors.New("暂存文件正在写入，请重试")
		}
		locks = append(locks, unlock)
		filename := filepath.Join(dir, "data")
		in, err := os.Open(filename)
		if err != nil {
			return nil, release, err
		}
		st, err := in.Stat()
		if err != nil || st.Size() != m.Size {
			in.Close()
			return nil, release, errors.New("暂存文件未传完")
		}
		sum, err := importHash(ctx, in)
		in.Close()
		if err != nil {
			return nil, release, err
		}
		files = append(files, importMember{u.Path, filename, m.Size, sum})
	}
	if len(req.Proofs) > 0 {
		staged := map[string]importMember{}
		for _, f := range files {
			staged[f.rel] = f
		}
		files = nil
		seen = map[string]bool{}
		for _, p := range req.Proofs {
			key := strings.ToLower(p.Path)
			digest, err := hex.DecodeString(p.Hash)
			if !importPathOK(p.Path) || seen[key] || err != nil || len(digest) != sha256.Size || p.Size < 0 || p.Size > uploadMaxSize {
				return nil, release, errors.New("文件校验清单无效")
			}
			seen[key] = true
			f := importMember{rel: p.Path, size: p.Size, hash: [32]byte(digest)}
			if actual, ok := staged[p.Path]; ok {
				if actual.hash != f.hash || actual.size != p.Size {
					return nil, release, errors.New("确认后原文件已变化，请重新核对")
				}
				f.staged = actual.staged
				delete(staged, p.Path)
			}
			files = append(files, f)
		}
		if len(staged) > 0 {
			return nil, release, errors.New("暂存文件未在确认清单中")
		}
	}
	return files, release, nil
}

func (lib *library) importSource(ctx context.Context, user string, req sourceImportRequest) (sourceImportResult, error) {
	var result sourceImportResult
	if err := req.Metadata.validate(); err != nil {
		return result, err
	}
	roots := lib.rootPaths()
	dest := slices.Index(roots, req.Destination)
	if dest < 0 {
		return result, errors.New("请选择已授权的目标素材库目录")
	}
	files, release, err := lib.readImportMembers(ctx, user, dest, req)
	defer release()
	if err != nil {
		return result, err
	}
	fileOpsMu.Lock()
	defer fileOpsMu.Unlock()
	lib.mu.RLock()
	index := lib.index
	if index == nil {
		lib.mu.RUnlock()
		return result, errors.New("请等素材库完成首次扫描")
	}
	items := index.Items
	lib.mu.RUnlock()
	targets := map[string]*Item{}
	var additions []*Item
	modes := map[string]string{}
	explicit := map[string]string{}
	for _, ref := range req.Existing {
		root := slices.Index(roots, ref.Root)
		if root < 0 || !importPathOK(ref.Path) {
			return result, errors.New("来源必须位于已授权的素材目录内")
		}
		r, err := os.OpenRoot(ref.Root)
		if err != nil {
			return result, errors.New("素材目录无法访问")
		}
		st, err := r.Stat(filepath.FromSlash(ref.Path))
		r.Close()
		if os.IsNotExist(err) {
			result.Skipped++
			continue
		}
		if err != nil {
			return result, fmt.Errorf("无法核对 %s", ref.Path)
		}
		if ref.Kind == "file" && !st.Mode().IsRegular() || ref.Kind == "dir" && !st.IsDir() {
			result.Skipped++
			continue
		}
		lib.mu.RLock()
		it, err := importOwner(items, root, ref.Path)
		lib.mu.RUnlock()
		if err != nil {
			return result, err
		}
		if it == nil {
			it, err = importOwner(additions, root, ref.Path)
			if err != nil {
				return result, err
			}
		}
		if it == nil {
			if st.IsDir() {
				var nested []*Item
				for _, other := range items {
					if other.Root == root && (other.Base == ref.Path || strings.HasPrefix(other.Base, ref.Path+"/")) {
						nested = append(nested, other)
					}
				}
				if len(nested) == 1 {
					targets[nested[0].ID] = nested[0]
					continue
				}
				if len(nested) > 1 {
					if slices.ContainsFunc(req.Existing, func(child importLocation) bool {
						return child.Root == ref.Root && strings.HasPrefix(child.Path, ref.Path+"/")
					}) {
						continue
					}
					if req.Booth == "" {
						for _, card := range nested {
							targets[card.ID] = card
						}
						continue
					}
					return result, errors.New("这个目录包含多张素材卡，缺少能定位 BOOTH 绑定的文件记录")
				}
				it, err = importedFolder(roots, root, ref.Path)
				if err != nil {
					return result, err
				}
				modes[treePath(root, ref.Path)] = "item"
			} else if st.Mode().IsRegular() {
				it = migrationFileItem(root, ref.Path, req.Title, st)
				explicit[treePath(root, ref.Path)] = it.Title
			} else {
				result.Skipped++
				continue
			}
			additions = append(additions, it)
		}
		targets[it.ID] = it
	}
	dup, err := lib.importDuplicate(ctx, roots, items, req.Title, files)
	if err != nil {
		return result, err
	}
	if dup != nil {
		targets[dup.ID] = dup
		files = nil
	} else if len(files) > 1 && !slices.ContainsFunc(files, func(f importMember) bool { return !listableOrArchive(f.rel) }) {
		// Independent variant packages can already live on separate cards.
		// Keep dependencies of unpacked projects together as a single unit.
		var remaining []importMember
		for _, f := range files {
			it, err := lib.importDuplicate(ctx, roots, items, req.Title, []importMember{f})
			if err != nil {
				return result, err
			}
			if it == nil {
				remaining = append(remaining, f)
			} else {
				targets[it.ID] = it
			}
		}
		files = remaining
	}
	for _, f := range files {
		if f.staged == "" {
			result.Need = append(result.Need, f.rel)
		}
	}
	if len(result.Need) > 0 {
		return result, nil
	}
	result.Reused = len(targets)
	if err := ctx.Err(); err != nil {
		return result, err
	}
	var undo func()
	if len(files) > 0 {
		lib.mu.RLock()
		parentOwner, parentErr := importOwner(items, dest, "迁入素材")
		lib.mu.RUnlock()
		if parentErr != nil || parentOwner != nil {
			return result, errors.New("目标库的「迁入素材」已经是一件商品，请选择其他授权目录")
		}
		card, rollback, err := publishImportFolder(roots, dest, req.Title, files)
		if err != nil {
			return result, err
		}
		undo = rollback
		targets[card.ID] = card
		additions = append(additions, card)
		modes[treePath(dest, "迁入素材")] = "category"
		modes[treePath(dest, card.Base)] = "item"
		result.Copied = len(files)
		result.Folder = card.Base
		for _, f := range files {
			if !importListed(card, f.rel) {
				explicit[treePath(dest, path.Join(card.Base, f.rel))] = card.Title
				card.Files = append(card.Files, FileEntry{f.rel, f.size, strings.TrimPrefix(path.Ext(f.rel), ".")})
			}
		}
	}
	if len(targets) == 0 {
		return result, nil
	}
	if len(req.Thumbnail) > 0 {
		if key, coverErr := lib.saveImportCover(req.Thumbnail); coverErr == nil {
			req.Metadata.Cover = key
		} else {
			result.Warning = "旧库封面保存失败。"
		}
	}
	if req.Booth != "" || len(additions) > 0 || !req.Metadata.empty() {
		err = lib.updateSources(func(_ map[string]sourceReview, s *settings) error {
			s.addImportMetadata(targets, req.Metadata)
			s.FolderModes = mergeImportMap(s.FolderModes, modes)
			s.ImportFiles = mergeImportMap(s.ImportFiles, explicit)
			bindings := map[string]string{}
			for _, it := range additions {
				bindings[importBindingKey(it)] = req.Booth
			}
			if req.Booth == "" {
				s.ImportBindings = mergeImportMap(s.ImportBindings, bindings)
				return nil
			}
			for id, it := range targets {
				if live := lib.byID[id]; live != nil {
					it = live
				}
				if prior := lib.confirmedSource(it); prior != nil && (prior.Platform != "booth" || parseBoothRef(prior.URL) != req.Booth) {
					return errors.New("库内已有其他已确认来源，已保留原绑定")
				}
				key := importBindingKey(it)
				if old := s.ImportBindings[key]; old != "" && old != req.Booth {
					return errors.New("库内已有其他迁入绑定，已保留原绑定")
				}
				if old := s.BoothBinds[bindKey(it)]; old != "" && old != req.Booth {
					return errors.New("库内已有其他 BOOTH 绑定，已保留原绑定")
				}
				if lib.byID[id] != nil && it.Booth != "" && it.Booth != req.Booth {
					return errors.New("原件已关联其他 BOOTH 商品，已保留原绑定")
				}
				bindings[key] = req.Booth
				result.Bound++
			}
			s.ImportBindings = mergeImportMap(s.ImportBindings, bindings)
			return nil
		})
		if err != nil {
			if undo != nil {
				undo()
			}
			return sourceImportResult{}, err
		}
	}
	if len(additions) > 0 {
		lib.mu.RLock()
		next := *lib.index
		next.Items = append(slices.Clone(lib.index.Items), additions...)
		lib.mu.RUnlock()
		lib.install(&next)
		lib.rescanSoon()
	}
	if req.Favorite && lib.importFavorites(user, targets) != nil {
		result.Warning += "当前账号的收藏保存失败。"
	}
	if !req.Metadata.empty() {
		lib.buildTagIndex()
	}
	return result, nil
}

func mergeImportMap(old, added map[string]string) map[string]string {
	if len(added) == 0 {
		return old
	}
	next := make(map[string]string, len(old)+len(added))
	maps.Copy(next, old)
	maps.Copy(next, added)
	return next
}

// The existing move, undo and rename flows all report paths relative to one
// authorized root. Carry location-scoped metadata with the originals.
func (lib *library) moveImportLocationsLocked(rootDir string, records []moveItemRecord, reverse bool) error {
	root := slices.Index(lib.rootPaths(), rootDir)
	if root < 0 || len(lib.settings.ImportBindings)+len(lib.settings.ImportFiles)+len(lib.settings.FolderModes)+len(lib.settings.ImportMetadata) == 0 {
		return nil
	}
	next := lib.settings
	next.ImportBindings = maps.Clone(next.ImportBindings)
	next.ImportMetadata = maps.Clone(next.ImportMetadata)
	next.ImportFiles = maps.Clone(next.ImportFiles)
	next.FolderModes = maps.Clone(next.FolderModes)
	changed := false
	for _, rec := range records {
		for _, entry := range rec.Entries {
			from, to := treePath(root, entry.From), treePath(root, entry.To)
			if reverse {
				from, to = to, from
			}
			if from == to {
				continue
			}
			// 手动合并的素材也要跟随文件夹移动，撤销后才能在原位置还原下载说明。
			for key, mode := range next.FolderModes {
				if key == from || strings.HasPrefix(key, from+"/") {
					next.FolderModes[to+key[len(from):]] = mode
					delete(next.FolderModes, key)
					changed = true
				}
			}
			for key, val := range next.ImportBindings {
				if key != from && !strings.HasPrefix(key, from+"/") {
					continue
				}
				dest := to + key[len(from):]
				next.ImportBindings[dest] = val
				delete(next.ImportBindings, key)
				changed = true
			}
			for key, val := range next.ImportMetadata {
				if key == from || strings.HasPrefix(key, from+"/") {
					next.ImportMetadata[to+key[len(from):]] = val
					delete(next.ImportMetadata, key)
					changed = true
				}
			}
			for key, val := range next.ImportFiles {
				if key != from && !strings.HasPrefix(key, from+"/") {
					continue
				}
				next.ImportFiles[to+key[len(from):]] = val
				delete(next.ImportFiles, key)
				changed = true
			}
		}
	}
	if changed {
		if err := writeJSONAtomic(lib.dataPath("settings.json"), next); err != nil {
			return err
		}
		lib.settings = next
	}
	return nil
}

// Publish a new directory as one unit. The hidden staging folder and the final
// directory are on the same volume; input files are never renamed or removed.
func publishImportFolder(roots []string, root int, title string, files []importMember) (*Item, func(), error) {
	title = strings.Map(func(r rune) rune {
		if r < 32 || strings.ContainsRune("/\\:*?\"<>|", r) {
			return '_'
		}
		return r
	}, title)
	title = strings.Trim(title, " .@#")
	for len(title) > 150 {
		_, n := utf8.DecodeLastRuneInString(title)
		title = title[:len(title)-n]
	}
	if title == "" || validFolderName(title) != nil || !filepath.IsLocal(title) {
		title = "迁入商品"
	}
	parent := filepath.Join(roots[root], "迁入素材")
	if err := os.Mkdir(parent, 0755); err != nil && !os.IsExist(err) {
		return nil, nil, err
	}
	st, err := os.Lstat(parent)
	if err != nil || !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
		return nil, nil, errors.New("迁入素材目录不可用")
	}
	tmp, err := os.MkdirTemp(parent, ".import-")
	if err != nil {
		return nil, nil, err
	}
	defer os.RemoveAll(tmp)
	for _, f := range files {
		dst := filepath.Join(tmp, filepath.FromSlash(f.rel))
		if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
			return nil, nil, err
		}
		if err := os.Link(f.staged, dst); err != nil {
			if err := copyImportFile(f.staged, dst); err != nil {
				return nil, nil, err
			}
		}
	}
	name, err := freeName(parent, title)
	if err != nil {
		return nil, nil, err
	}
	final := filepath.Join(parent, name)
	if err = os.Rename(tmp, final); err != nil {
		return nil, nil, err
	}
	// Rollback removes only our members and empty directories. An unrelated
	// file added by another client during publication must survive.
	undo := func() {
		r, e := os.OpenRoot(final)
		if e != nil {
			return
		}
		defer r.Close()
		for _, f := range files {
			rel := filepath.FromSlash(f.rel)
			if matchesImportMember(context.Background(), r, f.rel, f) {
				_ = r.Remove(rel)
				for d := filepath.Dir(rel); d != "."; d = filepath.Dir(d) {
					if r.Remove(d) != nil {
						break
					}
				}
			}
		}
		_ = os.Remove(final)
	}
	card, err := importedFolder(roots, root, path.Join("迁入素材", name))
	if err != nil {
		undo()
		return nil, nil, err
	}
	return card, undo, nil
}

func copyImportFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	return errors.Join(err, out.Close())
}
