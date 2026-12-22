package main

import (
	"compress/gzip"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
)

type settings struct {
	ImportMetadata map[string]importMetadata `json:"importMetadata,omitempty"`
	StoreOffline *bool `json:"storeOffline,omitempty"`
	StoreCacheMiB int `json:"storeCacheMiB,omitempty"`
	ImportBindings map[string]string `json:"importBindings,omitempty"` // 迁入原件的树路径 → 可选商品号，仅保存在应用数据中
	ImportFiles map[string]string `json:"importFiles,omitempty"` // 现有扫描规则未收录的单个原件，树路径 → 标题
	KeptDuplicates map[string]bool         `json:"keptDuplicates,omitempty"`
	SourceReviews  map[string]sourceReview `json:"sourceReviews,omitempty"`
	BoothEnabled   bool                    `json:"boothEnabled"`
	Aliases        string                  `json:"aliases"`               // 空表示使用内置别名
	BodyGroups     string                  `json:"bodyGroups,omitempty"`  // 自己加的共通素体组（bodygroups.go）
	BodyGroupOn    map[string]bool         `json:"bodyGroupOn,omitempty"` // 内置共通素体组的开关，没写的按默认
	Ignored        []string                `json:"ignored,omitempty"`
	MergeFolders   bool                    `json:"mergeFolders,omitempty"` // 启用「解压文件夹 / 图片素材包」整体识别
	BoothGallery   bool                    `json:"boothGallery,omitempty"` // 下载 BOOTH 全部商品图
	// 以下默认开启，用「关闭」字段保存，旧设置文件不受影响
	NoAutoSync     bool                     `json:"noAutoSync,omitempty"`   // 关闭：自动同步文件管理里的改动
	NoCoverFill    bool                     `json:"noCoverFill,omitempty"`  // 关闭：没有预览图时从 BOOTH 补图
	NoNoteWrite    bool                     `json:"noNoteWrite,omitempty"`  // 关闭：把 BOOTH 资料写回下载说明
	MyAvatars      []string                 `json:"myAvatars,omitempty"`    // 我的模型：自己拥有的模型
	NoAutoBackup   bool                     `json:"noAutoBackup,omitempty"` // 关闭：每天把应用数据备份到资源库
	LastBackup     string                   `json:"lastBackup,omitempty"`
	NoRecheck      bool                     `json:"noRecheck,omitempty"`      // 关闭：定期重新查看 BOOTH 商品（发现更新与下架）
	IgnoredUpdates map[string]string        `json:"ignoredUpdates,omitempty"` // 忽略的更新：商品号 → 标识
	FolderModes    map[string]string        `json:"folderModes,omitempty"`    // 手动指定：树路径 → item | category
	Plan           *categoryPlan            `json:"plan,omitempty"`           // 旧版只能存一份的分类方案；新版存在 Plans 里，读的时候两边都看
	Plans          map[string]*categoryPlan `json:"plans,omitempty"`          // 分类方案：父文件夹（树路径）→ 方案，每个文件夹各一份
	PlanParent     string                   `json:"planParent,omitempty"`     // 分类方案页上次看的文件夹
	SubPlan        *subPlan                 `json:"subPlan,omitempty"`        // 模型子分类（单模型适配下各模型的类型文件夹名）
	AllowDelete    bool                     `json:"allowDelete,omitempty"`    // 允许删除（移进回收站）
	BoothBinds     map[string]string        `json:"boothBinds,omitempty"`     // 手动绑定的 BOOTH 商品号：第一个压缩包名 + 大小（或素材 ID）→ 商品号
	NoSource       map[string]string        `json:"noSource,omitempty"`       // 无公开来源（自制 / 未公开发售 / 商店已下架 / 来源未知）：bindKey → 原因 self | private | delisted | unknown
	SuggestLevel   string                   `json:"suggestLevel,omitempty"`
	NoSuggestDirs  []string                 `json:"noSuggestDirs,omitempty"` // 整理建议排除的分类树路径
	AdultDirs      []string                 `json:"adultDirs,omitempty"`     // 整个标为成人内容的分类（树路径）
	AdultMarks     map[string]string        `json:"adultMarks,omitempty"`    // 手动标记：bindKey → adult | safe
	ItemNames      map[string]string        `json:"itemNames,omitempty"`     // bindKey → 素材库显示名称
	PausedPreviewBooth map[string]string    `json:"pausedPreviewBooth,omitempty"` // 素材位置 ID → 暂停自动补图的 BOOTH 商品号

	NoBoothDirs        *[]string `json:"noBoothDirs,omitempty"`        // 旧设置的顶层分类名；nil = 默认 VRCA、VRCW
	NoBoothFolderPaths []string  `json:"noBoothFolderPaths,omitempty"` // 按分类树路径保存的 BOOTH 免检查目录

	CategorySetupPending bool `json:"categorySetupPending,omitempty"`
}

type coverageRow struct {
	Dir     string `json:"dir"`
	Path    string `json:"path"`
	Total   int    `json:"total"`
	Matched int    `json:"matched"`
}

func (lib *library) dataPath(name string) string { return filepath.Join(lib.dataDir, name) }

func (lib *library) aliasText() string {
	if strings.TrimSpace(lib.settings.Aliases) == "" {
		return defaultAliases
	}
	return lib.settings.Aliases
}

func (lib *library) loadAnalysisState() {
	lib.listings = map[string]*listing{}
	lib.boothCache = map[string]*boothInfo{}
	if data, err := os.ReadFile(lib.dataPath("settings.json")); err == nil {
		_ = json.Unmarshal(data, &lib.settings)
		lib.settings.collapseProductLinks()
	} else {
		lib.freshInstall = true // 新装或应用数据丢失：可以从资源库里的备份恢复
		if os.IsNotExist(err) {
			lib.initNewLibrarySettings()
		}
	}
	if data, err := os.ReadFile(lib.dataPath("booth.json")); err == nil {
		_ = json.Unmarshal(data, &lib.boothCache)
	}
	if handle, err := os.Open(lib.dataPath("listings.json.gz")); err == nil {
		if reader, err := gzip.NewReader(handle); err == nil {
			_ = json.NewDecoder(reader).Decode(&lib.listings)
		}
		handle.Close()
	}
	if lib.listings == nil {
		lib.listings = map[string]*listing{}
	}
	if lib.boothCache == nil {
		lib.boothCache = map[string]*boothInfo{}
	}
}

func (lib *library) initNewLibrarySettings() {
	// 旧安装即使没有设置文件也可能已有账号、索引、缓存或待恢复的备份。
	previous := []string{lib.dataPath("accounts.json"), lib.indexPath(), lib.dataPath("booth.json"), lib.dataPath("listings.json.gz")}
	if path := lib.libraryBackupPath(); path != "" {
		previous = append(previous, path)
	}
	for _, path := range previous {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			return
		}
	}
	initial := settings{BoothEnabled: true, AllowDelete: true, CategorySetupPending: true}
	if err := writeJSONAtomic(lib.dataPath("settings.json"), initial); err != nil {
		log.Printf("初始化素材库设置失败：%v", err)
		return
	}
	lib.settings = initial
}

func (lib *library) saveListings() {
	lib.mu.RLock()
	data, err := json.Marshal(lib.listings)
	lib.mu.RUnlock()
	if err != nil {
		return
	}
	target := lib.dataPath("listings.json.gz")
	temporary, err := os.CreateTemp(lib.dataDir, ".listings-*.tmp")
	if err != nil {
		return
	}
	name := temporary.Name()
	defer os.Remove(name)
	writer := gzip.NewWriter(temporary)
	_, err = writer.Write(data)
	if closeErr := writer.Close(); err == nil {
		err = closeErr
	}
	if closeErr := temporary.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Rename(name, target)
	}
	if err != nil {
		log.Printf("压缩包目录缓存保存失败：%v", err)
	}
}

func (lib *library) saveSettings() error {
	lib.mu.RLock()
	defer lib.mu.RUnlock()
	lib.catalogRevision.Add(1)
	return writeJSONAtomic(lib.dataPath("settings.json"), lib.settings)
}

// detectSingle 找「单模型适配 Single」这类按模型分的顶层文件夹，返回其子文件夹的原名。
func detectSingle(tree *treeNode) (root int, dir string, names []string) {
	if tree == nil {
		return -1, "", nil
	}
	var best *treeNode
	for _, rootNode := range tree.Children {
		for _, child := range rootNode.Children {
			lower := strings.ToLower(child.Name)
			if child.Name == "单模型适配 Single" || strings.Contains(child.Name, "单模型") || strings.HasSuffix(lower, " single") {
				if best == nil || len(child.Children) > len(best.Children) {
					best = child
				}
			}
		}
	}
	if best == nil {
		return -1, "", nil
	}
	parts := strings.SplitN(best.Path, "/", 2)
	for _, c := range best.Children {
		names = append(names, c.Name)
	}
	r := 0
	for i := range parts[0] {
		r = r*10 + int(parts[0][i]-'0')
	}
	return r, parts[1], names
}

func (lib *library) singleFolderOf(item *Item) (folder, subdir string) {
	if lib.singleDir == "" || item.Root != lib.singleRoot || !strings.HasPrefix(item.Dir, lib.singleDir+"/") {
		return "", ""
	}
	rest := strings.TrimPrefix(item.Dir, lib.singleDir+"/")
	folder, subdir, _ = strings.Cut(rest, "/")
	return folder, subdir
}

func (lib *library) singleAvatarOf(item *Item) string {
	folder, _ := lib.singleFolderOf(item)
	return avatarFolderName(folder)
}

type archiveJob struct {
	file string
	size int64
}

// analyzeLoop 在每次扫描后读取新压缩包的文件名表，单模型文件夹里的素材已知适配模型，不读。
func (lib *library) analyzeLoop() {
	for range lib.analyzeWake {
		lib.analyzeOnce()
	}
}

func (lib *library) pendingArchives() (jobs []archiveJob, total int) {
	lib.mu.RLock()
	defer lib.mu.RUnlock()
	if lib.index == nil {
		return nil, 0
	}
	for _, item := range lib.order {
		if item.Root >= len(lib.rootPaths()) {
			continue
		}
		base := displayPath(lib.rootPaths()[item.Root], item.Base)
		for _, f := range item.Files {
			if !listable(f.Name) {
				continue
			}
			total++
			file := filepath.Join(base, f.Name)
			if cached := lib.listings[file]; cached != nil && cached.Size == f.Size && (cached.Ver >= listingVer || !readsNotes(f.Name)) {
				continue
			}
			jobs = append(jobs, archiveJob{file: file, size: f.Size})
		}
	}
	return jobs, total
}

func (lib *library) analyzeOnce() {
	lib.importNoteBooth()
	lib.importProductNotes()
	jobs, total := lib.pendingArchives()
	lib.mu.Lock()
	lib.analysisTotal = total
	lib.analysisRunning = len(jobs) > 0
	lib.mu.Unlock()
	if len(jobs) == 0 {
		lib.rematch()
		return
	}
	started := time.Now()
	failed := 0
	for i, job := range jobs {
		if lib.scanBusy() {
			// 又开始扫描了（可能正在导入），先停下，扫描完成后会重新开始。
			lib.saveListings()
			lib.mu.Lock()
			lib.analysisRunning = false
			lib.mu.Unlock()
			return
		}
		entry := &listing{Size: job.size, Ver: listingVer}
		if info, err := os.Stat(job.file); err == nil {
			entry.Size, entry.MTime = info.Size(), info.ModTime().Unix()
			paths, booth, err := listArchive(job.file)
			entry.Paths, entry.Booth = paths, booth
			if err != nil {
				entry.Err = err.Error()
				failed++
			}
		} else {
			entry.Err = "文件无法读取"
			failed++
		}
		lib.mu.Lock()
		lib.listings[job.file] = entry
		lib.mu.Unlock()
		if (i+1)%300 == 0 {
			lib.saveListings()
			lib.applyArchiveBoothLocked()
			lib.rematch()
		}
	}
	lib.saveListings()
	lib.mu.Lock()
	lib.analysisRunning = false
	lib.mu.Unlock()
	lib.applyArchiveBoothLocked()
	lib.rematch()
	log.Printf("压缩包目录读取完成：%d 个，失败 %d 个，用时 %.0f 秒", len(jobs), failed, time.Since(started).Seconds())
}

// rematch 根据文件夹、名称、压缩包目录与 BOOTH 资料重新计算每个素材的适配模型。
func (lib *library) rematch() {
	lib.rematchMu.Lock()
	defer lib.rematchMu.Unlock()

	lib.mu.RLock()
	index := lib.index
	if index == nil {
		lib.mu.RUnlock()
		return
	}
	m := newMatcher(lib.singleNames, lib.aliasText())
	ignored := map[string]bool{}
	for _, t := range lib.settings.Ignored {
		ignored[t] = true
	}
	byID := make(map[string][]AvatarRef, len(index.Items))
	fileAv := map[string]map[string][]string{}
	counts := map[string]int{}
	tally := map[string]*candidate{}
	coverage := map[string]*coverageRow{}
	boothSeen := map[string][]string{}
	for _, item := range index.Items {
		sources := map[string][]string{}
		mark := func(names []string, src string) {
			for _, n := range names {
				if !containsString(sources[n], src) {
					sources[n] = append(sources[n], src)
				}
			}
		}
		single := lib.singleAvatarOf(item)
		if single != "" {
			mark([]string{single}, "folder")
		}
		texts := []string{item.Title}
		for _, f := range item.Files {
			texts = append(texts, f.Name)
		}
		mark(m.findAll(texts), "name")
		if single == "" && item.Root < len(lib.rootPaths()) && len(item.Files) > 0 {
			// 每个压缩包各自装了哪些模型：文件名 + 包内路径；只有一个包、又都看不出时用素材名
			per := map[string][]string{}
			base := displayPath(lib.rootPaths()[item.Root], item.Base)
			for _, f := range item.Files {
				texts := []string{f.Name}
				if entry := lib.listings[filepath.Join(base, f.Name)]; entry != nil {
					texts = append(texts, entry.Paths...)
				}
				if found := m.findAll(texts); len(found) > 0 {
					per[f.Name] = found
				}
			}
			if len(per) == 0 && len(item.Files) == 1 {
				if found := m.findAll([]string{item.Title}); len(found) > 0 {
					per[item.Files[0].Name] = found
				}
			}
			if len(per) > 0 {
				fileAv[item.ID] = per
			}
		}
		if single == "" && item.Root < len(lib.rootPaths()) {
			base := displayPath(lib.rootPaths()[item.Root], item.Base)
			for _, f := range item.Files {
				entry := lib.listings[filepath.Join(base, f.Name)]
				if entry == nil || len(entry.Paths) == 0 {
					continue
				}
				mark(m.findAll(entry.Paths), "archive")
				m.candidatesFrom(entry.Paths, tally, item.Title, ignored)
			}
		}
		if item.Booth != "" {
			found, ok := boothSeen[item.Booth]
			if !ok {
				info := lib.boothCache[item.Booth]
				found = m.boothAvatars(info)
				boothSeen[item.Booth] = found
				if single == "" {
					m.candidatesFromVariations(info, tally, item.Title, ignored)
				}
			}
			mark(found, "booth")
		}
		if len(sources) > 0 {
			refs := make([]AvatarRef, 0, len(sources))
			for name, src := range sources {
				refs = append(refs, AvatarRef{Name: name, Src: src})
				counts[name]++
			}
			sort.Slice(refs, func(i, j int) bool { return naturalLess(refs[i].Name, refs[j].Name) })
			byID[item.ID] = refs
		}
		// 覆盖率：按顶层分类统计「多模型」素材里识别到适配模型的比例。
		if single == "" && item.Kind != "image" && item.Dir != "" {
			top := strings.SplitN(item.Dir, "/", 2)[0]
			if lib.singleDir != "" && item.Root == lib.singleRoot && top == lib.singleDir {
				continue
			}
			key := treePath(item.Root, top)
			row := coverage[key]
			if row == nil {
				row = &coverageRow{Dir: top, Path: key}
				coverage[key] = row
			}
			row.Total++
			if len(sources) > 0 {
				row.Matched++
			}
		}
	}
	avatarNames := m.avatars
	lib.mu.RUnlock()

	var candidates []candidate
	for _, c := range tally {
		if c.Count >= 2 || c.Booth {
			candidates = append(candidates, *c)
		}
	}
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].Count != candidates[j].Count {
			return candidates[i].Count > candidates[j].Count
		}
		return candidates[i].Token < candidates[j].Token
	})
	if len(candidates) > 200 {
		candidates = candidates[:200]
	}
	var rows []coverageRow
	for _, r := range coverage {
		rows = append(rows, *r)
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Total > rows[j].Total })

	lib.mu.Lock()
	lib.avatarsByID = byID
	lib.fileAvatars = fileAv
	lib.avatarCounts = counts
	lib.avatarNames = avatarNames
	lib.bodyPeers = buildBodyPeers(lib.activeBodyGroups(), m, avatarNames)
	lib.candidates = candidates
	lib.coverage = rows
	lib.mu.Unlock()
	lib.buildSuggestions()
	lib.buildDups()
	lib.buildTagIndex()
	lib.buildHealth()
	lib.buildUpdates()
	lib.catalogRevision.Add(1)
}

func (lib *library) requestAnalyze() {
	select {
	case lib.analyzeWake <- struct{}{}:
	default:
	}
}

/* ---------- 接口 ---------- */

func (lib *library) handleAvatars(w http.ResponseWriter, r *http.Request) {
	mine := lib.myAvatars(r)
	lib.mu.RLock()
	defer lib.mu.RUnlock()
	single := avatarFoldersByName(lib.singleNames)
	type row struct {
		Name    string       `json:"name"`
		Count   int          `json:"count"`
		Folder  bool         `json:"folder"`
		Mine    bool         `json:"mine,omitempty"`
		Ja      string       `json:"ja,omitempty"`      // 日文名（显示用）
		Dir     string       `json:"dir,omitempty"`     // 「单模型适配」里这个模型的文件夹（树路径），分类树和子分类卡片配头像用
		CoverID string       `json:"coverId,omitempty"` // 头像：本体的封面
		Cover   string       `json:"cover,omitempty"`
		Types   []facetCount `json:"types,omitempty"` // 素材构成：衣服 812 · 头发 120 …
	}
	rows := []row{}
	configured := parseAliasText(lib.aliasText())
	vis := lib.visibilityFor(r)
	portraits, types, counts := lib.avatarOverview(vis)
	for _, name := range lib.avatarNames {
		count := lib.avatarCounts[name]
		if vis != nil {
			count = counts[name]
			if count == 0 {
				continue
			}
		}
		rw := row{Name: name, Count: count, Folder: single[name] != "", Mine: containsString(mine, name),
			Ja: japaneseName(name, configured), Types: types[name]}
		if folder := single[name]; folder != "" && lib.singleDir != "" && !vis.blockedPath(treePath(lib.singleRoot, lib.singleDir+"/"+folder)) {
			rw.Dir = treePath(lib.singleRoot, lib.singleDir+"/"+folder)
		}
		if p, ok := portraits[name]; ok && (vis == nil || vis.allows(lib, lib.item(p.ID))) {
			rw.CoverID, rw.Cover = p.ID, p.Cover
		}
		rows = append(rows, rw)
	}
	writeJSON(w, 200, rows)
}

func (lib *library) handleSettings(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		var body struct {
			BoothEnabled *bool   `json:"boothEnabled"`
			Aliases      *string `json:"aliases"`
			BodyGroups   *string `json:"bodyGroups"`
			BodyGroupOn  *struct {
				ID string `json:"id"`
				On bool   `json:"on"`
			} `json:"bodyGroupOn"`
			MergeFolders  *bool     `json:"mergeFolders"`
			StoreOffline *bool `json:"storeOffline"`
			StoreCacheMiB *int `json:"storeCacheMiB"`
			BoothGallery  *bool     `json:"boothGallery"`
			AutoSync      *bool     `json:"autoSync"`
			CoverFill     *bool     `json:"coverFill"`
			NoteWrite     *bool     `json:"noteWrite"`
			MyAvatars     *[]string `json:"myAvatars"`
			AutoBackup    *bool     `json:"autoBackup"`
			Recheck       *bool     `json:"recheck"`
			AllowDelete   *bool     `json:"allowDelete"`
			SuggestLevel  *string   `json:"suggestLevel"`
			NoBoothDirs   *[]string `json:"noBoothDirs"`
			NoSuggestDirs *[]string `json:"noSuggestDirs"`
			IgnoreUpdate  *struct {
				Source string `json:"source"`
				Booth string `json:"booth"`
				Sig   string `json:"sig"`
			} `json:"ignoreUpdate"`

			NoBoothFolderPaths *[]string `json:"noBoothFolderPaths"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&body); err != nil {
			writeJSON(w, 400, map[string]string{"error": "设置格式错误"})
			return
		}
		if body.StoreCacheMiB != nil && (*body.StoreCacheMiB < 64 || *body.StoreCacheMiB > 65536) {
			writeJSON(w, 400, map[string]string{"error":"临时图片缓存上限应为 64 至 65536 MiB"})
			return
		}
		var noSuggestDirs []string
		if body.NoSuggestDirs != nil {
			var err error
			noSuggestDirs, err = lib.cleanTreePaths(*body.NoSuggestDirs)
			if err != nil {
				writeJSON(w, 400, map[string]string{"error": err.Error()})
				return
			}
		}
		var noBoothPaths []string
		if body.NoBoothFolderPaths != nil {
			var err error
			noBoothPaths, err = lib.cleanTreePaths(*body.NoBoothFolderPaths)
			if err != nil {
				writeJSON(w, 400, map[string]string{"error": err.Error()})
				return
			}
		}
		lib.mu.Lock()
		prevStoreOffline, prevStoreLimit := lib.settings.StoreOffline, lib.settings.StoreCacheMiB
		if body.StoreOffline != nil {
			lib.settings.StoreOffline = body.StoreOffline
		}
		if body.StoreCacheMiB != nil {
			lib.settings.StoreCacheMiB = *body.StoreCacheMiB
		}
		prevAllowDelete, prevBoothEnabled, prevBoothPause := lib.settings.AllowDelete, lib.settings.BoothEnabled, lib.boothPausedUntil
		if body.AutoBackup != nil {
			lib.settings.NoAutoBackup = !*body.AutoBackup
		}
		if body.MyAvatars != nil && lib.accounts == nil {
			lib.settings.MyAvatars = *body.MyAvatars // 有账号时「我的模型」每人一份，走 /api/me
		}
		if body.AllowDelete != nil {
			lib.settings.AllowDelete = *body.AllowDelete
		}
		if body.Recheck != nil {
			lib.settings.NoRecheck = !*body.Recheck
		}
		levelChanged := false
		if body.SuggestLevel != nil {
			level := *body.SuggestLevel
			if level != "balanced" && level != "bold" {
				level = ""
			}
			levelChanged = level != lib.settings.SuggestLevel
			lib.settings.SuggestLevel = level
			if levelChanged {
				lib.suggestStats.At = 0 // 马上重算，不等一分钟
			}
		}
		if body.IgnoreUpdate != nil && body.IgnoreUpdate.Source != "" {
			body.IgnoreUpdate.Booth = "store:" + body.IgnoreUpdate.Source
		}
		if body.IgnoreUpdate != nil && body.IgnoreUpdate.Booth != "" {
			if lib.settings.IgnoredUpdates == nil {
				lib.settings.IgnoredUpdates = map[string]string{}
			}
			lib.settings.IgnoredUpdates[body.IgnoreUpdate.Booth] = body.IgnoreUpdate.Sig
		}
		if body.BoothEnabled != nil {
			lib.settings.BoothEnabled = *body.BoothEnabled
			lib.boothPausedUntil = time.Time{}
		}
		if body.BoothGallery != nil {
			lib.settings.BoothGallery = *body.BoothGallery
		}
		prevNoBoothDirs, prevNoBoothPaths := lib.settings.NoBoothDirs, lib.settings.NoBoothFolderPaths
		if body.NoBoothFolderPaths != nil {
			_, unmatched := lib.noBoothFolderSelections()
			lib.settings.NoBoothDirs = &unmatched
			lib.settings.NoBoothFolderPaths = noBoothPaths
		} else if body.NoBoothDirs != nil {
			dirs := append([]string{}, *body.NoBoothDirs...)
			lib.settings.NoBoothDirs = &dirs
			lib.settings.NoBoothFolderPaths = nil
		}
		if body.AutoSync != nil {
			lib.settings.NoAutoSync = !*body.AutoSync
		}
		if body.CoverFill != nil {
			lib.settings.NoCoverFill = !*body.CoverFill
		}
		if body.NoteWrite != nil {
			lib.settings.NoNoteWrite = !*body.NoteWrite
		}
		mergeChanged := false
		if body.MergeFolders != nil && *body.MergeFolders != lib.settings.MergeFolders {
			lib.settings.MergeFolders = *body.MergeFolders
			mergeChanged = true
		}
		aliasesChanged := false
		if body.Aliases != nil {
			text := strings.ReplaceAll(*body.Aliases, "\r\n", "\n")
			if strings.TrimSpace(text) == strings.TrimSpace(defaultAliases) {
				text = ""
			}
			aliasesChanged = text != lib.settings.Aliases
			lib.settings.Aliases = text
		}
		if body.BodyGroups != nil {
			text := strings.ReplaceAll(*body.BodyGroups, "\r\n", "\n")
			if strings.TrimSpace(text) == strings.TrimSpace(bodyGroupHelp) {
				text = ""
			}
			aliasesChanged = aliasesChanged || text != lib.settings.BodyGroups
			lib.settings.BodyGroups = text
		}
		if turn := body.BodyGroupOn; turn != nil {
			for _, group := range builtinBodyGroups {
				if group.ID == turn.ID {
					if lib.settings.BodyGroupOn == nil {
						lib.settings.BodyGroupOn = map[string]bool{}
					}
					lib.settings.BodyGroupOn[group.ID] = turn.On
					aliasesChanged = true
				}
			}
		}
		prevSuggestDirs := lib.settings.NoSuggestDirs
		dirsChanged := body.NoSuggestDirs != nil && !slices.Equal(prevSuggestDirs, noSuggestDirs)
		if dirsChanged {
			lib.settings.NoSuggestDirs = noSuggestDirs
		}
		if err := writeJSONAtomic(lib.dataPath("settings.json"), lib.settings); err != nil {
			lib.settings.StoreOffline, lib.settings.StoreCacheMiB = prevStoreOffline, prevStoreLimit
			lib.settings.AllowDelete, lib.settings.BoothEnabled, lib.boothPausedUntil = prevAllowDelete, prevBoothEnabled, prevBoothPause
			lib.settings.NoSuggestDirs = prevSuggestDirs
			lib.settings.NoBoothDirs, lib.settings.NoBoothFolderPaths = prevNoBoothDirs, prevNoBoothPaths
			lib.mu.Unlock()
			writeJSON(w, 500, map[string]string{"error": "设置保存失败：" + err.Error()})
			return
		}
		if body.NoBoothDirs != nil || body.NoBoothFolderPaths != nil {
			setNoBoothDirs(lib.currentNoBoothDirs(), lib.settings.NoBoothFolderPaths)
		}
		if dirsChanged {
			lib.suggestStats.At = 0
		}
		lib.catalogRevision.Add(1)
		offline := lib.settings.productOffline()
		lib.mu.Unlock()
		if !offline && body.StoreOffline != nil {
			lib.products.stop()
		}
		if body.StoreCacheMiB != nil {
			lib.products.scheduleClean()
		}
		select {
		case lib.boothWake <- struct{}{}:
		default:
		}
		if body.IgnoreUpdate != nil {
			lib.buildUpdates()
		}
		if mergeChanged {
			go lib.rescan()
		}
		if aliasesChanged {
			lib.rematch()
		}
		if levelChanged || dirsChanged {
			go lib.buildSuggestions()
		}
	}
	lib.mu.RLock()
	defer lib.mu.RUnlock()
	noBoothPaths, noBoothUnmatched := lib.noBoothFolderSelections()
	out := map[string]any{
		"boothEnabled":  lib.settings.BoothEnabled,
		"aliases":       lib.aliasText(),
		"bodyGroups":    lib.bodyGroupText(),
		"bodyTable":     lib.bodyTable(),
		"isDefault":     strings.TrimSpace(lib.settings.Aliases) == "",
		"singleDir":     lib.singleDir,
		"avatarCount":   len(lib.avatarNames),
		"dataDir":       lib.dataDir,
		"mergeFolders":  lib.settings.MergeFolders,
		"storeOffline": lib.settings.productOffline(), "storeCacheMiB": lib.settings.productLimit(),
		"boothGallery":  lib.settings.BoothGallery,
		"autoSync":      !lib.settings.NoAutoSync,
		"coverFill":     !lib.settings.NoCoverFill,
		"noteWrite":     !lib.settings.NoNoteWrite,
		"recheck":       !lib.settings.NoRecheck,
		"allowDelete":   lib.settings.AllowDelete,
		"suggestLevel":  lib.settings.SuggestLevel,
		"noBoothDirs":   lib.currentNoBoothDirs(),
		"noSuggestDirs": nonNil(lib.settings.NoSuggestDirs),
		"topDirs":       lib.topDirs(),
		"version":       version,
		"roots":         lib.rootPaths(),
		"desktopRootPicker": lib.rootPickerKey != "" && r.Host == lib.listen && isAdmin(r),
	}
	out["noBoothFolderPaths"] = noBoothPaths
	out["noBoothUnmatched"] = noBoothUnmatched
	if lib.accounts != nil && !isAdmin(r) {
		// 成员用不到 NAS 上的内部路径和别名表（只在管理员的设置页里显示）
		delete(out, "dataDir")
		delete(out, "roots")
		delete(out, "aliases")
		delete(out, "bodyGroups")
		delete(out, "bodyTable")
	}
	writeJSON(w, 200, out)
}

func (lib *library) handleInsights(w http.ResponseWriter, r *http.Request) {
	lib.mu.RLock()
	defer lib.mu.RUnlock()
	writeJSON(w, 200, map[string]any{"candidates": nonNil(lib.candidates), "coverage": nonNil(lib.coverage), "avatars": lib.avatarNames})
}

func nonNil[T any](v []T) []T {
	if v == nil {
		return []T{}
	}
	return v
}

// handleCandidate 把候选名归入某个模型（写进别名）或忽略。
func (lib *library) handleCandidate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]string{"error": "需要 POST"})
		return
	}
	var body struct {
		Token  string `json:"token"`
		Avatar string `json:"avatar"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&body); err != nil || strings.TrimSpace(body.Token) == "" {
		writeJSON(w, 400, map[string]string{"error": "缺少候选名"})
		return
	}
	token := strings.TrimSpace(body.Token)
	avatar := strings.TrimSpace(body.Avatar)
	lib.mu.Lock()
	if avatar == "" {
		lib.settings.Ignored = append(lib.settings.Ignored, token)
	} else {
		lib.settings.Aliases = addAlias(lib.aliasText(), avatar, token)
	}
	lib.mu.Unlock()
	if err := lib.saveSettings(); err != nil {
		writeJSON(w, 500, map[string]string{"error": "设置保存失败：" + err.Error()})
		return
	}
	lib.rematch()
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func addAlias(text, avatar, alias string) string {
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	for i, line := range lines {
		if strings.TrimSpace(strings.Split(line, "|")[0]) == avatar {
			lines[i] = strings.TrimRight(line, " ") + " | " + alias
			return strings.Join(lines, "\n") + "\n"
		}
	}
	return strings.Join(append(lines, avatar+" | "+alias), "\n") + "\n"
}

func (lib *library) analysisState() map[string]any {
	listed := 0
	if lib.index != nil {
		for _, item := range lib.index.Items {
			if item.Root >= len(lib.rootPaths()) {
				continue
			}
			for _, f := range item.Files {
				if listable(f.Name) && lib.listings[filepath.Join(displayPath(lib.rootPaths()[item.Root], item.Base), f.Name)] != nil {
					listed++
				}
			}
		}
	}
	state := map[string]any{"listed": listed, "total": lib.analysisTotal, "running": lib.analysisRunning}
	if lib.index != nil {
		done, total := lib.boothProgress()
		writeError, writeFailures := lib.boothWriteStatusLocked()
		state["booth"] = map[string]any{
			"enabled": lib.settings.BoothEnabled, "done": done, "total": total, "running": lib.boothRunning,
			"error": lib.boothError, "pausedUntil": lib.boothPausedUntil,
			"noteError": writeError, "noteWritten": lib.noteWritten, "notePending": lib.notePendingCount(),
			"noteRetry": writeFailures[boothWriteNote], "coverRetry": writeFailures[boothWriteCover],
			"previewWriteRevision": lib.previewWriteRevision,
			"galleryRetry":         writeFailures[boothWriteGallery], "imagePaused": time.Now().Before(lib.imagePausedUntil),
			"coversAdded": lib.coversAdded, "coverPending": lib.coverPendingCount(),
			"gallery": lib.settings.BoothGallery, "galleryAdded": lib.galleryAdded, "galleryPending": lib.galleryPendingCount(),
		}
	}
	return state
}

func containsString(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// topDirs：各授权目录下的顶层分类名（设置里勾「不需要 Booth 号」用）。调用方持有读锁。
func (lib *library) topDirs() []string {
	out := []string{}
	seen := map[string]bool{}
	if lib.tree == nil {
		return out
	}
	for _, root := range lib.tree.Children {
		for _, c := range root.Children {
			if key := strings.ToLower(c.Name); !seen[key] {
				seen[key] = true
				out = append(out, c.Name)
			}
		}
	}
	return out
}
