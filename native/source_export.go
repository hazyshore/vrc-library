package main

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

// The browser only supplies item IDs. Paths, covers and metadata are derived
// from a snapshot of the visible index, never from client-supplied paths.
type exportRow struct {
	ID        string `json:"id"`
	Root      int    `json:"root"`
	Name      string `json:"name"`
	Directory string `json:"directory,omitempty"`
	Category  string `json:"category,omitempty"`
	Creator   string `json:"creator,omitempty"`
	Booth     string `json:"booth,omitempty"`
	Favorite  bool   `json:"favorite,omitempty"`
}

type portableFile struct {
	Name     string `json:"name"`
	Size     int64  `json:"size"`
	Hash     string `json:"sha256"`
	modified time.Time
}

type portableAsset struct {
	exportRow
	Folder      string         `json:"folder"`
	Tags        []string       `json:"tags,omitempty"`
	Avatars     []string       `json:"avatars,omitempty"`
	Note        string         `json:"note,omitempty"`
	Added       int64          `json:"added,omitempty"`
	Cover       string         `json:"cover,omitempty"`
	Files       []portableFile `json:"files"`
	base        string
	cachedCover string
}

type portablePlan struct {
	Format                 string          `json:"format"`
	Version                int             `json:"version"`
	Assets                 []portableAsset `json:"assets"`
	roots                  []string
	count, covers, skipped int
	size                   int64
	token                  string
	expires                time.Time
	private                bool
	target                 string
	destination            string
	notice                 string
}

// One short-lived confirmed selection per administrator. No file data or
// open descriptors are retained while the user decides whether to download.
type portableExports struct {
	sync.Mutex
	byUser map[string]*portablePlan
}

func (s *portableExports) remember(user string, plan *portablePlan) {
	s.Lock()
	defer s.Unlock()
	if s.byUser == nil {
		s.byUser = make(map[string]*portablePlan)
	}
	plan.token = randomToken("zip_")
	plan.expires = time.Now().Add(10 * time.Minute)
	s.byUser[user] = plan
	token := plan.token
	time.AfterFunc(10*time.Minute, func() { s.take(user, token) })
}

func (s *portableExports) take(user, token string) *portablePlan {
	s.Lock()
	defer s.Unlock()
	p := s.byUser[user]
	if p == nil || p.token != token {
		return nil
	}
	delete(s.byUser, user)
	if time.Now().After(p.expires) {
		return nil
	}
	return p
}

func (lib *library) exportRowLocked(item *Item, favs map[string]bool) exportRow {
	key := bindKey(item)
	category, _ := lib.itemCategory(item)
	m := lib.imported(item)
	row := exportRow{ID: item.ID, Root: item.Root, Name: firstNonEmpty(lib.settings.ItemNames[key], item.Title), Directory: item.Dir,
		Category: firstNonEmpty(m.Category, category), Creator: m.Creator, Favorite: favs[key]}
	if info := lib.productTagInfo(item); info != nil {
		row.Creator = firstNonEmpty(row.Creator, info.Shop)
	}
	if item.Booth != "" && parseBoothRef(item.Booth) == item.Booth {
		row.Booth = "https://booth.pm/ja/items/" + item.Booth
	}
	return row
}

func exportFolder(index int, title string) string {
	title = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || strings.ContainsRune("/\\:*?\"<>|", r) {
			return '_'
		}
		return r
	}, title)
	title = strings.Trim(title, " .")
	if chars := []rune(title); len(chars) > 36 {
		title = strings.TrimRight(string(chars[:36]), " .")
	}
	return fmt.Sprintf("assets/%05d %s", index+1, firstNonEmpty(title, "未命名素材"))
}

type exportSelection struct {
	IDs         []string `json:"ids"`
	Notes       bool     `json:"notes"`
	Target      string   `json:"target"`
	Destination string   `json:"destination"`
}

func (lib *library) exportSnapshot(r *http.Request, sel exportSelection) (*portablePlan, []Item, error) {
	vis, favs := lib.visibilityFor(r), favSet(r)
	lib.mu.RLock()
	defer lib.mu.RUnlock()
	if len(sel.IDs) == 0 || len(sel.IDs) > len(lib.byID) {
		return nil, nil, errors.New("请选择有效的迁出素材")
	}
	plan := &portablePlan{Format: "vrc-library-portable", Version: 1, roots: slices.Clone(lib.rootPaths()), private: sel.Notes}
	if vis != nil && vis.streamer && sel.Notes {
		return nil, nil, errors.New("直播模式下不能迁出私人备注")
	}
	var items []Item
	seen := map[string]bool{}
	for i, id := range sel.IDs {
		it := lib.byID[id]
		if it == nil || seen[id] || !vis.allows(lib, it) || it.Root < 0 || it.Root >= len(plan.roots) {
			return nil, nil, errors.New("选中的素材已更改或不可见，请刷新清单")
		}
		seen[id] = true
		item := *it
		item.Files = slices.Clone(it.Files)
		item.Images = slices.Clone(it.Images)
		item.Notes = slices.Clone(it.Notes)
		item.Documents = slices.Clone(it.Documents)
		item.Parts = slices.Clone(it.Parts)
		items = append(items, item)
		row := lib.exportRowLocked(it, favs)
		a := portableAsset{exportRow: row, Folder: exportFolder(i, row.Name), Added: it.Added, base: it.Base}
		m := lib.imported(it)
		if sel.Notes {
			a.Note = m.Note
		}
		if info := lib.productTagInfo(it); info != nil {
			a.Tags = slices.Clone(info.Tags)
		}
		for _, avatar := range lib.avatarsByID[id] {
			a.Avatars = append(a.Avatars, avatar.Name)
		}
		if it.Cover == "" {
			if _, err := hex.DecodeString(m.Cover); len(m.Cover) == 64 && err == nil {
				a.cachedCover = "import-covers/" + m.Cover + ".jpg"
			} else if ref := lib.packagePreviewFor(it); ref.key != "" {
				a.cachedCover = filepath.ToSlash(packagePreviewPath("package-previews", ref.key, ref.cover))
			}
		}
		plan.Assets = append(plan.Assets, a)
	}
	return plan, items, nil
}

func exportPathOK(name string) bool {
	if name == "." || !fs.ValidPath(name) || strings.ContainsAny(name, "\\:\x00") {
		return false
	}
	for _, part := range strings.Split(name, "/") {
		if skipName(part) || !filepath.IsLocal(part) {
			return false
		}
	}
	return true
}

// os.Root confines reads to a library. Also reject links to siblings inside
// that library, since the sibling may belong to an unselected card.
func exportLstat(root *os.Root, rel string) (fs.FileInfo, error) {
	if !exportPathOK(rel) {
		return nil, fs.ErrInvalid
	}
	var prefix string
	var info fs.FileInfo
	for _, part := range strings.Split(rel, "/") {
		prefix = filepath.Join(prefix, part)
		var err error
		info, err = root.Lstat(prefix)
		if err != nil || info.Mode()&fs.ModeSymlink != 0 {
			return nil, fs.ErrInvalid
		}
	}
	return info, nil
}

func (p *portablePlan) collect(ctx context.Context, root *os.Root, a *portableAsset, item *Item) error {
	base := item.Base
	if base != "" {
		if info, err := exportLstat(root, base); err != nil || !info.IsDir() {
			return errors.New("素材目录无效或已移动")
		}
	}
	seen := map[string]bool{}
	add := func(name string, info fs.FileInfo) error {
		if seen[name] {
			return nil
		}
		if !exportPathOK(name) || !info.Mode().IsRegular() || tempDownloadExts[strings.ToLower(path.Ext(name))] {
			p.skipped++
			return nil
		}
		if len(a.Files) >= 50000 || p.count >= 500000 {
			return errors.New("文件数量过多，请分批迁出")
		}
		seen[name] = true
		a.Files = append(a.Files, portableFile{Name: name, Size: info.Size(), modified: info.ModTime()})
		p.count++
		p.size += info.Size()
		if name == item.Cover {
			a.Cover = a.Folder + "/files/" + name
		}
		return nil
	}
	// A product directory can contain files that aren't listed on the card
	// (Unity dependencies, .meta, textures). Never walk a shared pair's parent.
	walk := func(start string) error {
		if info, err := exportLstat(root, start); err != nil || !info.IsDir() {
			return errors.New("无法核对素材文件夹")
		}
		return fs.WalkDir(root.FS(), start, func(file string, d fs.DirEntry, err error) error {
			if err != nil {
				return errors.New("无法读取素材目录，请检查磁盘和权限")
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if d.Type()&fs.ModeSymlink != 0 || skipName(d.Name()) {
				p.skipped++
				if d.IsDir() {
					return fs.SkipDir
				}
				return nil
			}
			if d.IsDir() {
				return nil
			}
			info, err := d.Info()
			if err != nil {
				return errors.New("无法核对文件信息")
			}
			return add(strings.TrimPrefix(file, base+"/"), info)
		})
	}
	if importOwnsDir(item) {
		if err := walk(base); err != nil {
			return err
		}
	}
	for _, part := range item.Parts {
		if part != "" {
			if !exportPathOK(part) || strings.Contains(part, "/") {
				return errors.New("工程目录无效")
			}
			if err := walk(path.Join(base, part)); err != nil {
				return err
			}
			continue
		}
		entries, err := fs.ReadDir(root.FS(), firstNonEmpty(base, "."))
		if err != nil {
			return errors.New("无法读取工程目录")
		}
		for _, e := range entries {
			if !e.IsDir() && unityExts[strings.ToLower(path.Ext(e.Name()))] {
				info, err := e.Info()
				if err != nil {
					return errors.New("无法读取工程文件")
				}
				if err = add(e.Name(), info); err != nil {
					return err
				}
			}
		}
	}
	for _, names := range [][]string{fileNames(item), item.Images, item.Notes, item.Documents, {item.Cover}} {
		for _, name := range names {
			if name == "" || seen[name] {
				continue
			}
			if !exportPathOK(name) {
				return errors.New("素材包含无效的相对路径")
			}
			info, err := exportLstat(root, path.Join(base, name))
			if err != nil || !info.Mode().IsRegular() {
				return fmt.Errorf("文件已缺失或不可用：%s，请重新扫描", name)
			}
			if err = add(name, info); err != nil {
				return err
			}
		}
	}
	if len(a.Files) == 0 {
		return errors.New("没有可迁出的原件")
	}
	return nil
}

func (lib *library) preparePortable(r *http.Request, sel exportSelection) (*portablePlan, error) {
	p, items, err := lib.exportSnapshot(r, sel)
	if err != nil {
		return nil, err
	}
	if err := p.chooseTarget(sel); err != nil {
		return nil, err
	}
	opened := map[int]*os.Root{}
	defer func() {
		for _, root := range opened {
			root.Close()
		}
	}()
	for i, item := range items {
		if r.Context().Err() != nil {
			return nil, r.Context().Err()
		}
		root := opened[item.Root]
		if root == nil {
			root, err = os.OpenRoot(p.roots[item.Root])
			if err != nil {
				return nil, errors.New("无法读取授权目录，请检查连接")
			}
			opened[item.Root] = root
		}
		a := &p.Assets[i]
		if err = p.collect(r.Context(), root, a, &item); err != nil {
			return nil, fmt.Errorf("%s · %w", a.Name, err)
		}
		if a.cachedCover != "" {
			f, err := os.Open(lib.dataPath(a.cachedCover))
			if err == nil {
				var header [512]byte
				n, _ := io.ReadFull(f, header[:])
				info, statErr := f.Stat()
				f.Close()
				ext := map[string]string{"image/png": "png", "image/jpeg": "jpg", "image/webp": "webp", "image/gif": "gif"}[http.DetectContentType(header[:n])]
				if ext != "" && statErr == nil && info.Mode().IsRegular() {
					a.Cover = a.Folder + "/cover." + ext
					p.size += info.Size()
				}
			}
			if a.Cover == "" {
				a.cachedCover = ""
				p.skipped++
			}
		}
		if a.Cover != "" {
			p.covers++
		}
	}
	if err := p.checkTarget(); err != nil {
		return nil, err
	}
	return p, nil
}

// CSV readers may interpret user-provided names or notes as formulas.
func exportCell(s string) string {
	if t := strings.TrimSpace(s); t != "" && strings.ContainsAny(t[:1], "=+-@") {
		return "'" + s
	}
	return s
}

func writePortableCatalog(z *zip.Writer, p *portablePlan) error {
	dst, err := z.Create("素材清单.csv")
	if err != nil {
		return err
	}
	if _, err = io.WriteString(dst, "\ufeff"); err != nil {
		return err
	}
	c := csv.NewWriter(dst)
	c.UseCRLF = true
	if err = c.Write([]string{"名称", "原分类目录", "分类", "作者 / 店铺", "标签", "适配模型", "收藏", "BOOTH 链接", "原件目录", "封面", "文件数", "旧库备注"}); err != nil {
		return err
	}
	for _, a := range p.Assets {
		fav := "否"
		if a.Favorite {
			fav = "是"
		}
		row := []string{a.Name, a.Directory, a.Category, a.Creator, strings.Join(a.Tags, "、"), strings.Join(a.Avatars, "、"), fav, a.Booth, a.Folder + "/files", a.Cover, strconv.Itoa(len(a.Files)), a.Note}
		for i, v := range row {
			row[i] = exportCell(v)
		}
		if err = c.Write(row); err != nil {
			return err
		}
	}
	c.Flush()
	if err = c.Error(); err != nil {
		return err
	}
	dst, err = z.Create("manifest.json")
	if err != nil {
		return err
	}
	return json.NewEncoder(dst).Encode(p)
}

func (lib *library) streamPortable(ctx context.Context, w io.Writer, p *portablePlan) error {
	z := zip.NewWriter(w)
	roots := map[int]*os.Root{}
	defer func() {
		for _, root := range roots {
			root.Close()
		}
	}()
	write := func(archive *zip.Writer, index int, rel, dest string, meta *portableFile) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		root := roots[index]
		if root == nil {
			dir := lib.dataDir
			if index >= 0 {
				dir = p.roots[index]
			}
			var err error
			root, err = os.OpenRoot(dir)
			if err != nil {
				return err
			}
			roots[index] = root
		}
		if info, err := exportLstat(root, rel); err != nil || !info.Mode().IsRegular() {
			return errors.New("文件已移动或不再可用")
		}
		f, err := root.Open(filepath.FromSlash(rel))
		if err != nil {
			return err
		}
		defer f.Close()
		info, err := f.Stat()
		if err != nil || !info.Mode().IsRegular() || meta != nil && (info.Size() != meta.Size || !info.ModTime().Equal(meta.modified)) {
			return errors.New("原件已更改")
		}
		out, err := archive.CreateHeader(&zip.FileHeader{Name: dest, Method: zip.Store, Modified: info.ModTime()})
		if err != nil {
			return err
		}
		h := sha256.New()
		if meta != nil {
			out = io.MultiWriter(out, h)
		}
		src := bulkDownloadReader{ctx, &lib.downloadPriority, io.LimitReader(f, info.Size())}
		n, err := io.Copy(out, src)
		if err != nil {
			return err
		}
		after, err := f.Stat()
		if err != nil || n != info.Size() || after.Size() != n || !after.ModTime().Equal(info.ModTime()) {
			return errors.New("读取期间原件已更改")
		}
		if meta != nil {
			meta.Hash = hex.EncodeToString(h.Sum(nil))
		}
		return nil
	}
	if p.target != "" && p.target != "portable" {
		target := targetWriter{ctx: ctx, z: z, plan: p, dataDir: lib.dataDir, write: write}
		if err := target.generate(); err != nil {
			return err
		}
		return z.Close()
	}
	for i := range p.Assets {
		a := &p.Assets[i]
		for j := range a.Files {
			file := &a.Files[j]
			if err := write(z, a.Root, path.Join(a.base, file.Name), a.Folder+"/files/"+file.Name, file); err != nil {
				return err
			}
		}
		if a.cachedCover != "" {
			if err := write(z, -1, a.cachedCover, a.Cover, nil); err != nil {
				return err
			}
		}
	}
	if err := writePortableCatalog(z, p); err != nil {
		return err
	}
	return z.Close()
}

func (lib *library) handleSourceExport(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	fail := func(status int, msg string) { writeJSON(w, status, map[string]string{"error": msg}) }
	user := uploadUser(r)
	switch r.Method {
	case http.MethodPost:
		var sel exportSelection
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<20)).Decode(&sel); err != nil {
			fail(400, "迁出清单无效，请分批选择")
			return
		}
		p, err := lib.preparePortable(r, sel)
		if err != nil {
			fail(409, err.Error())
			return
		}
		lib.portableExports.remember(user, p)
		writeJSON(w, 200, map[string]any{"token": p.token, "items": len(p.Assets), "files": p.count, "bytes": p.size, "covers": p.covers, "skipped": p.skipped, "notice": p.notice})
	case http.MethodGet:
		vis := lib.visibilityFor(r)
		if !r.URL.Query().Has("token") {
			favs := favSet(r)
			rows := []exportRow{}
			lib.mu.RLock()
			if lib.index != nil {
				for _, it := range lib.index.Items {
					if vis.allows(lib, it) {
						rows = append(rows, lib.exportRowLocked(it, favs))
					}
				}
			}
			lib.mu.RUnlock()
			writeJSON(w, 200, map[string]any{"items": rows, "allowNotes": vis == nil, "targets": exportTargets})
			return
		}
		p := lib.portableExports.take(user, r.URL.Query().Get("token"))
		if p == nil {
			fail(410, "下载清单已过期或已使用，请重新核对")
			return
		}
		lib.mu.RLock()
		valid := slices.Equal(p.roots, lib.rootPaths()) && (!p.private || vis == nil)
		for _, a := range p.Assets {
			it := lib.byID[a.ID]
			if it == nil || it.Root != a.Root || it.Base != a.base || !vis.allows(lib, it) {
				valid = false
				break
			}
		}
		lib.mu.RUnlock()
		if !valid {
			fail(409, "素材或目录已更改，请重新核对")
			return
		}
		w.Header().Set("Content-Type", "application/zip")
		prefix := "vrc-library-assets"
		if p.target != "portable" {
			prefix = "vrc-to-" + p.target
		}
		w.Header().Set("Content-Disposition", `attachment; filename="`+prefix+"-"+time.Now().Format("20060102-150405")+`.zip"`)
		w.Header().Set("X-Accel-Buffering", "no")
		if err := lib.streamPortable(r.Context(), w, p); err != nil {
			// Never finalize an incomplete ZIP or make a partial response look successful.
			panic(http.ErrAbortHandler)
		}
	default:
		fail(405, "请使用 GET 或 POST")
	}
}
