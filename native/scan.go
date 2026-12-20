package main

import (
	"crypto/sha1"
	"encoding/hex"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"vrclibrary/productfolder"
)

// 资源库的三种存放方式（2026-10 读取飞牛 VRChat Resource Library 确认）：
//  1. 同名配对：X.zip / X.rar / X.7z 与 X.jpg / X.png / X.webp 放在同一层；
//  2. 素材文件夹：叶子文件夹内放若干压缩包和预览图（RipperStore 扩展按帖子标题建的文件夹也是这种）；
//  3. 分类文件夹：只用来分层，里面是子文件夹或多组同名配对。
// 名称明确带 BOOTH 号的文件夹优先作为一个商品，不受顶层分类和整体识别开关限制。

var (
	// 资源素材文件：压缩包、Unity 安装包，以及 VRChat 的模型 / 世界文件（.vrca / .vrcw）。都按同名配对、素材文件夹识别，可以下载。
	archiveExts = map[string]bool{".zip": true, ".rar": true, ".7z": true, ".unitypackage": true, ".vrca": true, ".vrcw": true,
		".tar": true, ".gz": true, ".tgz": true, ".xz": true}
	imageExts = map[string]bool{".jpg": true, ".jpeg": true, ".png": true, ".webp": true, ".gif": true}
	noteExts  = map[string]bool{".txt": true, ".htm": true, ".html": true, ".md": true, ".url": true}

	chromeCopySuffix = regexp.MustCompile(`\s\(\d+\)$`)
	partSuffix       = regexp.MustCompile(`(?i)\.(part\d+|7z|zip|rar|\d{3})$`)
	volumeExt        = regexp.MustCompile(`(?i)\.(7z|zip|rar)\.\d{3}$`)
	boothURL         = regexp.MustCompile(`booth\.pm/(?:[a-z-]+/)?items/(\d{4,9})`)
	boothOgURL       = regexp.MustCompile(`og:url"\s+content="https://[^"]*booth\.pm/(?:[a-z-]+/)?items/(\d{4,9})`)
	// 名称开头的商品号（"5200038 komino_ToeMotion"、"[5200038]"、"Booth-5200038-01"），或任意位置带 booth 前缀的商品号。
	boothLeading = regexp.MustCompile(`(?i)^[\[【(（#]?(?:booth[-_ #]?)?(\d{5,8})(?:\D|$)`)
	boothMarked  = regexp.MustCompile(`(?i)booth(?:\.pm/(?:[a-z-]+/)?items/|[-_ #]?(?:id)?[-_ #:]?)(\d{4,9})(?:\D|$)`)
)

type FileEntry struct {
	Name string `json:"n"`
	Size int64  `json:"s"`
	Ext  string `json:"e"`
}

type Item struct {
	ID       string           `json:"id"`
	Title    string           `json:"title"`
	Kind     string           `json:"kind"` // pair | folder | image | extracted（解压开的商品文件夹）| pack（图片素材包）
	Root     int              `json:"root"`
	Dir      string           `json:"dir"`  // 所在分类文件夹（树路径）
	Base     string           `json:"base"` // 文件所在目录，相对授权根目录
	Cover    string           `json:"cover,omitempty"`
	Images   []string         `json:"images"`
	Files    []FileEntry      `json:"files"`
	BoothImageIDs []string    `json:"boothImageIds,omitempty"` // BOOTH 原图的下载编号，供已购清单核对
	Notes    []string         `json:"notes,omitempty"`
	Documents []string       `json:"documents,omitempty"` // 可查看的附带文档，不参与商品说明识别或写回
	Size     int64            `json:"size"`
	MTime    int64            `json:"mtime"`
	Added    int64            `json:"added,omitempty"` // 入库时间：应用第一次扫描到它的时间（Unix 秒），「最近入库」按它排序
	Booth    string           `json:"booth,omitempty"`
	Source   *sourceCandidate `json:"source,omitempty"`
	NoSource string           `json:"noSource,omitempty"` // 标为无公开来源的原因（见 settings.NoSource）
	Count    int              `json:"count,omitempty"`    // 解压文件夹 / 图片包里的文件总数
	Parts    []string         `json:"parts,omitempty"`    // 散放工程文件：只包含 Base 下的这些子文件夹（为空串表示 Base 本层的文件）
	Renames  []moveEntry      `json:"renames,omitempty"`  // 名字被截短 / 多出一截的图片和说明，可以改成压缩包的名字（「统一文件名」）

	fileMTime int64 // 压缩包等素材文件本身的修改时间（不含图片和说明），没有入库记录时用它
}

type Index struct {
	uploadFiles map[int64][]uploadIndexedFile
	Version      int               `json:"version"`
	Roots        []string          `json:"roots"`
	Items        []*Item           `json:"items"`
	ScanTime     time.Time         `json:"scanTime"`
	Took         float64           `json:"took"`
	Errors       []string          `json:"errors,omitempty"`
	NoteKeys     map[string]string `json:"noteKeys,omitempty"`  // 下载说明路径+修改时间 → Booth 商品号，避免每次重读
	Watch        map[string]int64  `json:"watch,omitempty"`     // 分类文件夹（树路径）→ 修改时间，用来发现文件管理里的改动
	EmptyDirs    []string          `json:"emptyDirs,omitempty"` // 完全空的分类文件夹（树路径），也显示在分类里
	Preview      *RulePreview      `json:"preview,omitempty"`   // 新旧识别规则的对比
	MergeFolders bool              `json:"mergeFolders,omitempty"`
	AddedTracked bool              `json:"addedTracked,omitempty"` // 已记录入库时间（旧索引没有）
	TempFiles    []tempFile        `json:"tempFiles,omitempty"`    // 浏览器没下载完的临时文件
	ProductDirs  []string          `json:"productDirs,omitempty"`  // 在分类树里、但其实是商品 / 帖子的文件夹（带说明、商品号或工程文件），移动时不作为目标
}

const indexVersion = 2

type dirFile struct {
	name  string
	ext   string
	size  int64
	mtime int64
}

func skipName(name string) bool {
	if name == "" || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "@") || strings.HasPrefix(name, "#") {
		return true
	}
	switch strings.ToLower(name) {
	case "$recycle.bin", "system volume information", "thumbs.db", "desktop.ini":
		return true
	}
	return false
}

// pairStem 把 "X (1).zip"、"X.part1.rar"、"X-下载说明.txt" 归到同一个主体名。
func pairStem(name, ext string) string {
	stem := strings.TrimSuffix(name, filepath.Ext(name))
	if ext == ".gz" || ext == ".xz" {
		stem = strings.TrimSuffix(stem, ".tar")
	}
	stem = strings.TrimSuffix(stem, "-下载说明")
	stem = boothGallerySuffix.ReplaceAllString(stem, "") // 「包名 [BOOTH-02].jpg」归到同一个素材
	stem = chromeCopySuffix.ReplaceAllString(stem, "")
	for i := 0; i < 2; i++ {
		stem = partSuffix.ReplaceAllString(stem, "")
	}
	return strings.TrimSpace(stem)
}

func itemID(root int, kind, key string) string {
	sum := sha1.Sum([]byte(strings.Join([]string{string(rune('0' + root)), kind, key}, "\x00")))
	return hex.EncodeToString(sum[:8])
}

type scanner struct {
	uploadFiles map[int64][]uploadIndexedFile
	roots    []string
	items    []*Item
	errors   []string
	oldNotes map[string]string
	newNotes map[string]string
	walked   int
	opts     scanOptions
	merge    bool // 本轮分类是否启用「解压文件夹 / 图片素材包」整体识别
	collect  bool // 本轮是生效的那套规则：记录分类文件夹修改时间与空文件夹
	watch    map[string]int64
	empty    []string
	products []string
	temps    []tempFile
	cache    *dirCache
	hotAfter int64 // 修改时间晚于此刻的文件夹视为「还在变」，不用缓存
}

// scanOptions：MergeFolders 启用新规则；FolderModes 是用户手动指定的文件夹（树路径 → item | category）；
// Cache 不为空时增量扫描：文件夹自身修改时间没变的，直接用上次读到的文件列表，不再逐个读取文件信息。
type scanOptions struct {
	ImportFiles map[string]string
	BoothTitles map[string]string
	BoothBinds  map[string]string
	BoothImages boothImageCatalog
	MergeFolders bool
	FolderModes  map[string]string
	Cache        *dirCache
}

// 增量扫描的文件夹缓存（只在内存里，应用重启后第一次是完整扫描）。
// 文件夹里新增、删除、改名会改变文件夹自身的修改时间；文件内容在原地变大（正在复制）不会，
// 所以最近 30 分钟内变过的文件夹每次都重新读。
type dirCache struct {
	entries map[string]*dirCacheEntry
	next    map[string]*dirCacheEntry
	full    bool // 这次不用缓存（手动「重新扫描」）
	Reused  int
	Read    int
}

type dirCacheEntry struct {
	mtime      int64
	files      []dirFile
	subdirs    []string
	itemFolder bool
}

const hotWindow = 30 * time.Minute

func scanLibrary(roots []string, previous *Index, progress func(int), opts ...scanOptions) *Index {
	started := time.Now()
	s := &scanner{roots: roots, oldNotes: map[string]string{}, newNotes: map[string]string{}, uploadFiles: map[int64][]uploadIndexedFile{}}
	if len(opts) > 0 {
		s.opts = opts[0]
	}
	if s.cache = s.opts.Cache; s.cache != nil {
		s.cache.next = map[string]*dirCacheEntry{}
		s.cache.Reused, s.cache.Read = 0, 0
		s.hotAfter = time.Now().Add(-hotWindow).UnixNano()
	}
	if previous != nil && previous.NoteKeys != nil {
		s.oldNotes = previous.NoteKeys
	}
	var trees []*dirNode
	for index, root := range roots {
		info, err := os.Stat(root)
		if err != nil || !info.IsDir() {
			s.errors = append(s.errors, "无法读取授权目录："+root)
			trees = append(trees, nil)
			continue
		}
		trees = append(trees, s.read(index, root, "", nil, progress))
	}
	// 新旧两套规则都算一遍：一套生效，另一套只用来生成「规则预览」的对比数据。
	s.watch = map[string]int64{}
	classifyAll := func(merge bool) []*Item {
		s.items, s.merge = nil, merge
		s.collect = merge == s.opts.MergeFolders
		for index, tree := range trees {
			if tree != nil {
				s.classify(index, tree)
			}
		}
		return s.items
	}
	legacy := classifyAll(false)
	merged := classifyAll(true)
	items := legacy
	if s.opts.MergeFolders {
		items = merged
	}
	for _, item := range items {
		if len(s.opts.BoothImages[item.Booth]) == 0 {
			continue
		}
		for _, f := range item.Files {
			if id := s.opts.BoothImages.match(item.Booth, path.Base(f.Name), f.Size); id != "" {
				item.BoothImageIDs = append(item.BoothImageIDs, id)
			}
		}
		if len(item.BoothImageIDs) > 0 {
			// 原来的首个压缩包仍是绑定和入库时间使用的标识。
			sort.SliceStable(item.Files, func(i, j int) bool {
				return !boothImageExt("."+item.Files[i].Ext) && boothImageExt("."+item.Files[j].Ext)
			})
		}
	}
	items = appendImportFiles(items, roots, s.opts.ImportFiles)
	assignAdded(items, previous, started)
	sortByAdded(items)
	linkUploadFiles(s.uploadFiles, items)
	return &Index{Version: indexVersion, Roots: roots, Items: items, ScanTime: time.Now(), Took: time.Since(started).Seconds(),
		Errors: s.errors, NoteKeys: s.newNotes, Preview: buildPreview(legacy, merged), MergeFolders: s.opts.MergeFolders,
		Watch: s.watch, EmptyDirs: s.empty, AddedTracked: true, ProductDirs: s.products, TempFiles: s.temps, uploadFiles: s.uploadFiles}
}

// dirNode：第一遍读出的目录树。只记录分类需要的文件（压缩包、图片、说明、Unity 文件）和子树汇总。
type dirNode struct {
	name     string
	rel      string
	depth    int
	parent   *dirNode
	children []*dirNode
	archives []dirFile
	images   []dirFile
	notes    []dirFile
	pdfs     []dirFile
	unity    []dirFile // .prefab .fbx .mat .meta 等 Unity / 3D 工程文件
	// 子树汇总（含自己）
	sig       bool // 子树里有 Unity 工程文件或 Texture、Prefab 这类内部文件夹：说明是解压开的商品
	subArch   int
	subImages int
	size      int64
	count     int
	mtime     int64
	dirMTime  int64 // 文件夹自身的修改时间（新增、移入、移出、改名时变化）
	imageProduct string // 本目录里有来自该商品下载清单的图片
	imageFileCount int

	itemFolder, containsItemFolder bool
}

func (s *scanner) read(root int, abs, rel string, parent *dirNode, progress func(int)) *dirNode {
	n := &dirNode{name: path.Base(rel), rel: rel, parent: parent}
	if rel == "" {
		n.name = ""
	}
	if parent != nil {
		n.depth = parent.depth + 1
	}
	if info, err := os.Stat(abs); err == nil {
		n.dirMTime = info.ModTime().UnixNano()
	}
	listing := s.listDir(abs, n.dirMTime)
	if listing == nil {
		s.errors = append(s.errors, "无法读取："+displayPath(s.roots[root], rel))
		return n
	}
	n.itemFolder = listing.itemFolder
	s.walked++
	if progress != nil && s.walked%50 == 0 {
		progress(s.walked)
	}
	subdirs := listing.subdirs
	booth := boothFromName(n.name)
	if len(s.opts.BoothImages) > 0 && booth == "" {
		for _, file := range listing.files {
			if file.name == "下载说明.txt" {
				booth = s.findBooth(root, abs, n.name, []dirFile{file})
				break
			}
		}
	}
	for _, file := range listing.files {
		ext := file.ext
		if s.uploadFiles != nil && file.size > 0 && file.size <= uploadMaxSize && (uploadExts[ext] || uploadFolderExts[ext] || unityExts[ext] || volumeExt.MatchString(file.name)) {
			s.uploadFiles[file.size] = append(s.uploadFiles[file.size], uploadIndexedFile{root: root, rel: path.Join(rel, file.name), category: rel})
		}
		if tempDownloadExts[ext] {
			s.temps = append(s.temps, tempFile{Path: treePath(root, path.Join(rel, file.name)), Size: file.size, MTime: file.mtime})
		}
		n.size += file.size
		n.count++
		n.mtime = max(n.mtime, file.mtime)
		switch {
		case s.opts.BoothImages.match(booth, file.name, file.size) != "":
			n.archives = append(n.archives, file)
			n.imageProduct = booth
			n.imageFileCount++
		case archiveExts[ext] || volumeExt.MatchString(file.name):
			n.archives = append(n.archives, file)
		case imageExts[ext]:
			n.images = append(n.images, file)
		case noteExts[ext]:
			n.notes = append(n.notes, file)
		case ext == ".pdf":
			n.pdfs = append(n.pdfs, file)
		case unityExts[ext]:
			n.unity = append(n.unity, file)
		}
	}
	n.subArch, n.subImages = len(n.archives), len(n.images)
	n.sig = len(n.unity) > 0
	for _, name := range subdirs {
		child := s.read(root, filepath.Join(abs, name), path.Join(rel, name), n, progress)
		n.children = append(n.children, child)
		n.size += child.size
		n.count += child.count
		n.mtime = max(n.mtime, child.mtime)
		n.subArch += child.subArch
		n.subImages += child.subImages
		n.sig = n.sig || child.sig || isInternalDir(child.name)
		n.containsItemFolder = n.containsItemFolder || child.itemFolder || child.containsItemFolder
	}
	return n
}

var (
	// Unity / 3D 工程里的文件：出现即说明是解压开的商品。unitypackage 是发布用的安装包，按压缩包处理，不算。
	unityExts = map[string]bool{".prefab": true, ".fbx": true, ".mat": true, ".meta": true, ".unity": true, ".anim": true, ".controller": true,
		".overridecontroller": true, ".shader": true, ".cginc": true, ".hlsl": true, ".shadergraph": true, ".blend": true, ".vrm": true,
		".asset": true, ".physicmaterial": true, ".cs": true, ".dll": true, ".mesh": true}
	// 商品内部常见的文件夹名（完整匹配，不区分大小写）。「贴图 Texture」这种分类名不会命中。
	internalDirs = map[string]bool{"texture": true, "textures": true, "tex": true, "material": true, "materials": true, "mat": true, "mats": true,
		"prefab": true, "prefabs": true, "fbx": true, "psd": true, "animation": true, "animations": true, "anim": true, "anims": true,
		"uv": true, "uvs": true, "mask": true, "masks": true, "shader": true, "shaders": true, "script": true, "scripts": true,
		"editor": true, "runtime": true, "assets": true, "png": true, "mesh": true, "meshes": true, "model": true, "models": true,
		"normal": true, "normals": true, "normalmap": true, "resources": true}
)

func isInternalDir(name string) bool { return internalDirs[strings.ToLower(strings.TrimSpace(name))] }

// fixedCategory：默认分类角色。明确带 BOOTH 号的产品边界在 classify 中优先处理。
func fixedCategory(n *dirNode) bool {
	if n.depth <= 1 {
		return true
	}
	if n.parent != nil && n.parent.depth == 1 && isSingleDirName(n.parent.name) {
		return true // 模型文件夹
	}
	if n.parent != nil && n.parent.parent != nil && n.parent.parent.depth == 1 && isSingleDirName(n.parent.parent.name) {
		// 模型下的资源种类（衣服、贴图、H…）是分类；直接放在模型下的商品文件夹（「Plum Makeup＆…」）不是
		return isResourceTypeName(n.name)
	}
	return false
}

var (
	resourceTypesMu sync.RWMutex
	resourceTypes   = subPlanNames(subPlan{Rows: defaultSubRows()})
)

func subPlanNames(plan subPlan) map[string]bool {
	m := map[string]bool{}
	for _, r := range plan.Rows {
		m[subKey(r.Name)] = true
		for _, a := range r.Aliases {
			m[subKey(a)] = true
		}
	}
	return m
}

// setResourceTypes：模型子分类方案变了以后更新（启动时、保存方案时）。
func setResourceTypes(plan subPlan) {
	m := subPlanNames(plan)
	resourceTypesMu.Lock()
	resourceTypes = m
	resourceTypesMu.Unlock()
}

// isResourceTypeName：模型文件夹下一级是不是资源种类：模型子分类里的标准名 / 别名，或简短的中日文分类名。
func isResourceTypeName(name string) bool {
	resourceTypesMu.RLock()
	known := resourceTypes[subKey(name)]
	resourceTypesMu.RUnlock()
	return known || looksLikeCategoryName(name)
}

// underAvatar：直接放在模型文件夹下的商品文件夹——作为素材时归在它自己名下（分类显示为文件夹名），不算模型本体。
func underAvatar(n *dirNode) bool { return n.parent != nil && isAvatarFolder(n.parent) }

func isAvatarFolder(n *dirNode) bool {
	return n.parent != nil && n.parent.depth == 1 && isSingleDirName(n.parent.name)
}

// productLike：出现在分类树里、但显然不是分类的文件夹：名字里有 Booth 商品号，或是 Texture、Prefab 这类
// 商品内部文件夹（及其子文件夹）。分类里散放的同名配对会带「包名-下载说明.txt」，所以不能按有没有说明判断。
func productLike(n *dirNode) bool {
	if fixedCategory(n) {
		return false
	}
	if boothFromName(n.name) != "" {
		return true
	}
	for p := n; p != nil && p.depth > 1; p = p.parent {
		if isInternalDir(p.name) {
			return true
		}
	}
	return false
}

func hasTextNote(n *dirNode) bool {
	for _, f := range n.notes {
		if f.ext == ".txt" || f.ext == ".htm" || f.ext == ".html" {
			return true
		}
	}
	return false
}

// isContainer：装着多个素材的分类文件夹（如「多模型适配衣服 FullSet/连衣裙」「FullSet/睡衣」）。
// 先看本层装了几个独立素材，这比说明文件、Texture 文件夹更可靠：
//   - 两组以上同名配对（X.zip + X.png）——商品文件夹里几乎不会出现；
//   - 三个以上像商品的子文件夹（里面有压缩包或 Unity 文件）。
//
// 都不满足时，名称带商品号、有下载说明、直接有 Unity 文件或 Texture 这类内部文件夹的，是商品本身。
func isContainer(n *dirNode) bool {
	productChildren := 0
	for _, c := range n.children {
		if !isInternalDir(c.name) && (c.sig || c.subArch > 0) {
			productChildren++
		}
	}
	if loosePairs(n) >= 2 || productChildren >= 3 || independentChildren(n) >= 2 {
		return true
	}
	if boothFromName(n.name) != "" || hasTextNote(n) || len(n.unity) > 0 || anyInternalChild(n) {
		return false
	}
	stems := map[string]bool{}
	for _, f := range n.archives {
		stems[pairStem(f.name, f.ext)] = true
	}
	return len(stems)+productChildren >= 2
}

// independentChildren：自带下载说明或名称带商品号的子文件夹数——各自是独立的商品，上一层一定是分类。
func independentChildren(n *dirNode) int {
	count := 0
	for _, c := range n.children {
		if !isInternalDir(c.name) && (boothFromName(c.name) != "" || hasTextNote(c)) {
			count++
		}
	}
	return count
}

// loosePairs：本层压缩包与图片同名的组数。
func loosePairs(n *dirNode) int {
	stems := map[string]bool{}
	for _, f := range n.archives {
		stems[pairStem(f.name, f.ext)] = true
	}
	pairs := map[string]bool{}
	for _, f := range n.images {
		if stem := pairStem(f.name, f.ext); stems[stem] {
			pairs[stem] = true
		}
	}
	return len(pairs)
}

func (s *scanner) classify(root int, n *dirNode) {
	mode := ""
	if n.rel != "" {
		mode = s.opts.FolderModes[treePath(root, n.rel)]
	}
	parentDir := path.Dir(n.rel)
	if parentDir == "." {
		parentDir = ""
	}
	if n.rel != "" && mode == "item" && !n.itemFolder {
		dir := parentDir
		if isAvatarFolder(n) {
			dir = n.rel
		}
		kind := productKind(n)
		if (boothFromName(n.name) != "" || n.imageProduct != "") && n.subArch > 0 {
			kind = "folder"
			if n.subArch == n.imageFileCount && !n.sig {
				kind = "pack"
			}
		}
		s.addProduct(root, n, dir, kind)
		if boothFromName(n.name) != "" {
			s.watchProduct(root, n)
		}
		return
	}
	ownDir := parentDir
	if underAvatar(n) {
		ownDir = n.rel
	}
	if n.rel != "" && mode != "category" && n.itemFolder && n.count > 0 {
		if isAvatarFolder(n) {
			ownDir = n.rel
		}
		s.addProduct(root, n, ownDir, attachedFolderKind(n))
		s.watchProduct(root, n)
		return
	}
	productFolder := mode != "category" && !n.containsItemFolder
	// 带 BOOTH 号的文件夹是明确的商品边界：在库顶层、或各版本自带压缩包和预览图时也一样。
	// 两种扫描模式都按这条走，只有手动指定为分类时例外。
	if n.rel != "" && productFolder && (boothBoundary(n) || n.imageProduct != "" && len(n.children) == 0) {
		dir := ownDir
		if isAvatarFolder(n) {
			dir = n.rel
		}
		kind := "folder"
		if n.imageFileCount > 0 && n.subArch == n.imageFileCount && !n.sig {
			kind = "pack"
		} else if n.subArch == 0 && (n.sig || n.subImages > 0) {
			kind = productKind(n) // 解压工程和图片包保持原来的显示方式
		}
		s.addProduct(root, n, dir, kind)
		s.watchProduct(root, n)
		return
	}
	if n.rel != "" && productFolder && s.merge {
		switch {
		case !fixedCategory(n) && n.sig && !isContainer(n) && !passThrough(n):
			s.addProduct(root, n, ownDir, "extracted")
			return
		case !fixedCategory(n) && !n.sig && n.subArch == 0 && n.subImages > 0 && (boothFromName(n.name) != "" || hasTextNote(n)) && independentChildren(n) < 2:
			// 单独出售的贴图 / 图片包：文件夹名带商品号或有下载说明，整个文件夹算一个素材
			s.addProduct(root, n, ownDir, "pack")
			return
		}
	}

	if n.rel != "" && productFolder && !isAvatarFolder(n) && variantProduct(n) {
		s.addProduct(root, n, ownDir, "folder")
		s.watchProduct(root, n)
		return
	}
	archiveStems := map[string]bool{}
	for _, file := range n.archives {
		archiveStems[pairStem(file.name, file.ext)] = true
	}
	pairs := 0
	seen := map[string]bool{}
	for _, file := range n.images {
		stem := pairStem(file.name, file.ext)
		if archiveStems[stem] && !seen[stem] {
			pairs++
			seen[stem] = true
		}
	}
	abs := displayPath(s.roots[root], n.rel)
	// 叶子文件夹里有压缩包、且带预览图或说明时才算一个素材；只放了几个无图压缩包的分类文件夹仍逐个列出。
	if n.rel != "" && productFolder && len(n.children) == 0 && len(n.archives) > 0 && pairs < 2 && len(n.images)+len(n.notes) > 0 {
		// 「单模型适配 Single」下一级是模型文件夹：没有子文件夹、直接放着压缩包和图的，是这个模型的本体，
		// 整个文件夹算一个素材，但仍归在该模型分类下（Dir 取文件夹自己），模型名单与适配筛选不受影响。
		if isAvatarFolder(n) {
			s.addFolderItem(root, abs, n.rel, n.rel, n.archives, n.images, n.notes, n.pdfs)
			return
		}
		// 顶层分类（如 VRCA、VRCW）和模型下的资源种类（如 Airi/H）是分类，即使只放了一两个素材也不合成一张卡片。
		if !fixedCategory(n) && !(pairs == 1 && looksLikeCategoryName(n.name)) &&
			(hasTextNote(n) || !lonePairInCategory(n.name, n.archives, n.images, pairs)) {
			s.addFolderItem(root, abs, n.rel, ownDir, n.archives, n.images, n.notes, n.pdfs)
			return
		}
	}
	start := len(s.items)
	loneProduct := mode != "category" && !fixedCategory(n) && len(n.children) == 0 && len(n.archives) > 0
	s.addPairs(root, abs, n, loneProduct)
	if len(n.archives) > 0 && len(n.images) > 0 {
		local := s.pairNumberedCovers(s.items[start:], n.count == 2 && len(n.children) == 0)
		s.items = s.items[:start+len(local)]
	}
	if n.imageProduct != "" {
		for _, item := range s.items[start:] {
			for _, file := range item.Files {
				if item.Booth == "" && s.opts.BoothImages.match(n.imageProduct, file.Name, file.Size) != "" {
					item.Booth = n.imageProduct
				}
			}
		}
	}
	if s.collect {
		key := treePath(root, n.rel)
		s.watch[key] = n.dirMTime
		if n.rel != "" && n.count == 0 {
			s.empty = append(s.empty, key)
		}
		if productLike(n) {
			s.products = append(s.products, key)
		}
	}
	// 固定分类（模型文件夹、资源种类等）永远不整体合并；本层散放的 Unity 文件和 Texture、Assets 这类
	// 内部文件夹（例如把模型本体直接解压进了模型文件夹）收拢成一个素材，其他子分类照常处理。
	consumed := map[*dirNode]bool{}
	// 走到这里说明本文件夹按分类处理（固定分类，或判定为装着多个素材的分类）。
	if n.rel != "" && mode != "category" && s.merge {
		consumed = s.addLooseProduct(root, n)
	}
	for _, child := range n.children {
		if !consumed[child] {
			s.classify(root, child)
		}
	}
}

// boothBoundary：名称带商品号的文件夹默认整体算一个商品。两种例外仍按分类处理：
// 里面还有带别的商品号的文件夹（合集、用商品号命名的分类），带子文件夹的模型文件夹（下面放着各种适配素材）。
func boothBoundary(n *dirNode) bool {
	id := boothFromName(n.name)
	if id == "" || n.count == 0 || (isAvatarFolder(n) && len(n.children) > 0) {
		return false
	}
	var otherProduct func(*dirNode) bool
	otherProduct = func(c *dirNode) bool {
		for _, child := range c.children {
			if other := boothFromName(child.name); (other != "" && other != id) || otherProduct(child) {
				return true
			}
		}
		return false
	}
	return !otherProduct(n)
}

func variantProduct(n *dirNode) bool {
	if n.subArch < 2 {
		return false
	}
	var names []string
	var collect func(*dirNode, string)
	collect = func(node *dirNode, prefix string) {
		for _, f := range node.archives {
			names = append(names, path.Join(prefix, f.name))
		}
		for _, c := range node.children {
			if c.subArch > 0 {
				collect(c, path.Join(prefix, c.name))
			}
		}
	}
	for _, c := range n.children {
		if c.subArch > 0 && !productfolder.ComponentDir(c.name) {
			return false
		}
	}
	collect(n, "")
	return productfolder.Match(names)
}

func (s *scanner) watchProduct(root int, n *dirNode) {
	if !s.collect {
		return
	}
	s.watch[treePath(root, n.rel)] = n.dirMTime
	for _, child := range n.children {
		s.watchProduct(root, child)
	}
}

// addLooseProduct：把分类文件夹本层散放的工程文件收拢成一个「解压」素材，返回被收拢的子文件夹。
func (s *scanner) addLooseProduct(root int, n *dirNode) map[*dirNode]bool {
	consumed := map[*dirNode]bool{}
	var parts []string
	if len(n.unity) > 0 {
		parts = append(parts, "")
	}
	for _, c := range n.children {
		if isInternalDir(c.name) && !c.itemFolder && !c.containsItemFolder {
			consumed[c] = true
			parts = append(parts, c.name)
		}
	}
	if len(parts) == 0 {
		return consumed
	}
	title := n.name + " · 散放的工程文件"
	if isAvatarFolder(n) {
		title = n.name + " 本体（解压）"
	}
	item := &Item{Kind: "extracted", Root: root, Dir: n.rel, Base: n.rel, Title: title, Parts: parts}
	item.ID = itemID(root, "loose", n.rel)
	var files []dirFile
	for _, f := range n.unity {
		item.Size += f.size
		item.Count++
		item.MTime = max(item.MTime, f.mtime)
		if f.ext == ".prefab" || f.ext == ".fbx" || f.ext == ".vrm" || f.ext == ".blend" {
			files = append(files, f)
		}
	}
	var walk func(c *dirNode, sub string)
	walk = func(c *dirNode, sub string) {
		for _, f := range append(append([]dirFile{}, c.archives...), c.unity...) {
			if f.ext == ".prefab" || f.ext == ".fbx" || f.ext == ".vrm" || f.ext == ".blend" || archiveExts[f.ext] {
				f.name = sub + "/" + f.name
				files = append(files, f)
			}
		}
		for _, child := range c.children {
			walk(child, sub+"/"+child.name)
		}
	}
	for c := range consumed {
		item.Size += c.size
		item.Count += c.count
		item.MTime = max(item.MTime, c.mtime)
		walk(c, c.name)
	}
	sortFiles(files)
	for _, f := range files {
		if len(item.Files) >= maxProductFiles {
			break
		}
		item.Files = append(item.Files, FileEntry{f.name, f.size, strings.TrimPrefix(f.ext, ".")})
	}
	s.items = append(s.items, item)
	return consumed
}

// passThrough：本层没有任何文件、说明、商品号，下面只有一个商品样的子文件夹——只是一层过道
// （如只放了一个商品的子分类「FullSet/朋克/MintPunk」），继续往下找商品根。
// 「4897805 Fluffy long hair/MofuMofuLong/…」名称带商品号，不算过道。
func passThrough(n *dirNode) bool {
	if boothFromName(n.name) != "" || len(n.notes) > 0 || len(n.archives) > 0 || len(n.unity) > 0 || len(n.images) > 0 || anyInternalChild(n) {
		return false
	}
	productLike := 0
	for _, c := range n.children {
		if c.sig || c.subArch > 0 {
			productLike++
		}
	}
	return productLike == 1
}

func anyInternalChild(n *dirNode) bool {
	for _, c := range n.children {
		if isInternalDir(c.name) {
			return true
		}
	}
	return false
}

func productKind(n *dirNode) string {
	if n.sig || n.subArch > 0 {
		return "extracted"
	}
	return "pack"
}

const (
	maxProductFiles  = 60
	maxProductImages = 60
)

// addProduct：把整个文件夹（解压开的商品或图片素材包）作为一个素材。
// 解压商品的封面只取本层和非内部子文件夹里的图，不从 Texture 这类文件夹里挑贴图。
func (s *scanner) addProduct(root int, n *dirNode, dir, kind string) {
	item := &Item{Kind: kind, Root: root, Dir: dir, Base: n.rel, Title: n.name, Size: n.size, Count: n.count, MTime: n.mtime}
	item.ID = itemID(root, kind, n.rel)
	var archives, unity, coverImages, allImages []dirFile
	var collect func(c *dirNode, sub string, coverLevel bool)
	collect = func(c *dirNode, sub string, coverLevel bool) {
		prefix := func(f dirFile) dirFile {
			if sub != "" {
				f.name = sub + "/" + f.name
			}
			return f
		}
		for _, f := range c.archives {
			archives = append(archives, prefix(f))
		}
		for _, f := range c.unity {
			if f.ext == ".prefab" || f.ext == ".fbx" || f.ext == ".vrm" || f.ext == ".blend" {
				unity = append(unity, prefix(f))
			}
		}
		for _, f := range c.images {
			allImages = append(allImages, prefix(f))
			if coverLevel {
				coverImages = append(coverImages, prefix(f))
			}
		}
		for _, f := range c.pdfs {
			item.Documents = append(item.Documents, prefix(f).name)
		}
		if sub != "" {
			for _, f := range c.notes {
				if f.ext == ".txt" {
					item.Documents = append(item.Documents, prefix(f).name)
				}
			}
		}
		for _, child := range c.children {
			childSub := child.name
			if sub != "" {
				childSub = sub + "/" + child.name
			}
			// 本层（sub 为空）的非内部子文件夹里的图也可以做封面
			collect(child, childSub, sub == "" && !isInternalDir(child.name))
		}
	}
	collect(n, "", true)
	sort.Strings(item.Documents)
	sortFiles(archives)
	sortFiles(unity)
	sortFiles(allImages)
	sortByDepth(coverImages)
	images := coverImages
	if kind == "pack" {
		images = allImages
	}
	// 文件夹型商品的压缩包要全部能下载；工程文件和图片只用来展示，照常限量。
	for i, f := range append(archives, unity...) {
		if len(item.Files) >= maxProductFiles && (kind != "folder" || i >= len(archives)) && !boothImageExt(f.ext) {
			continue
		}
		item.Files = append(item.Files, FileEntry{f.name, f.size, strings.TrimPrefix(f.ext, ".")})
		item.fileMTime = max(item.fileMTime, f.mtime)
	}
	for _, f := range images {
		if len(item.Images) >= maxProductImages {
			break
		}
		item.Images = append(item.Images, f.name)
	}
	if len(item.Images) > 0 {
		item.Cover = chooseCover(n.name, n.archives, images[:min(len(images), maxProductImages)])
		if n.itemFolder {
			item.Images = coverFirst(item.Images, item.Cover)
		}
	}
	for _, f := range n.notes {
		item.Notes = append(item.Notes, f.name)
	}
	item.Booth = s.findBooth(root, displayPath(s.roots[root], n.rel), n.name, n.notes)
	for _, list := range [][]dirFile{archives, images} {
		for _, f := range list {
			if item.Booth == "" {
				item.Booth = boothFromName(path.Base(f.name))
			}
		}
	}
	s.items = append(s.items, item)
}

// coverFirst：封面排在图片列表最前面（详情里第一张就是封面）。
func coverFirst(images []string, cover string) []string {
	for i, name := range images {
		if name == cover && i > 0 {
			out := append([]string{cover}, images[:i]...)
			return append(out, images[i+1:]...)
		}
	}
	return images
}

// sortByDepth：本层的图排在子文件夹里的图前面，同层按名称。
func sortByDepth(files []dirFile) {
	sort.SliceStable(files, func(i, j int) bool {
		di, dj := strings.Count(files[i].name, "/"), strings.Count(files[j].name, "/")
		if di != dj {
			return di < dj
		}
		return naturalLess(files[i].name, files[j].name)
	})
}

func (s *scanner) addFolderItem(root int, abs, rel, dir string, archives, images, notes, pdfs []dirFile) {
	title := path.Base(rel)
	item := &Item{Kind: "folder", Root: root, Dir: dir, Base: rel, Title: title}
	if item.Dir == "." {
		item.Dir = ""
	}
	item.ID = itemID(root, "folder", rel)
	sortFiles(images)
	sortFiles(archives)
	for _, f := range archives {
		item.Files = append(item.Files, FileEntry{f.name, f.size, strings.TrimPrefix(f.ext, ".")})
		item.Size += f.size
		item.MTime = max(item.MTime, f.mtime)
		item.fileMTime = max(item.fileMTime, f.mtime)
	}
	for _, f := range images {
		item.Images = append(item.Images, f.name)
		item.MTime = max(item.MTime, f.mtime)
	}
	item.Cover = chooseCover(title, archives, images)
	item.Images = coverFirst(item.Images, item.Cover)
	for _, f := range notes {
		item.Notes = append(item.Notes, f.name)
	}
	for _, f := range pdfs {
		item.Documents = append(item.Documents, f.name)
	}
	item.Booth = s.findBooth(root, abs, title, notes)
	// 文件夹名没有商品号时，再看里面的图片和压缩包名（如 Booth-7819894-01.png）。
	for _, list := range [][]dirFile{images, archives} {
		for _, f := range list {
			if item.Booth == "" {
				item.Booth = boothFromName(f.name)
			}
		}
	}
	s.items = append(s.items, item)
}

// chooseCover：与文件夹同名的图 > 与某个压缩包同名的图 > 按名称排第一的图（Booth-xxx-01、preview-01 自然靠前）。
func chooseCover(title string, archives, images []dirFile) string {
	if len(images) == 0 {
		return ""
	}
	// 先找文件名完全一致的（「X.jpg」排在「X [BOOTH-02].jpg」前面），再按归一后的名字找
	plain := func(f dirFile) string { return strings.TrimSuffix(path.Base(f.name), filepath.Ext(f.name)) }
	for _, f := range images {
		if plain(f) == title {
			return f.name
		}
	}
	for _, a := range archives {
		stem := pairStem(a.name, a.ext)
		for _, f := range images {
			if plain(f) == stem {
				return f.name
			}
		}
	}
	for _, f := range images {
		if pairStem(f.name, f.ext) == title {
			return f.name
		}
	}
	for _, a := range archives {
		stem := pairStem(a.name, a.ext)
		for _, f := range images {
			if pairStem(f.name, f.ext) == stem {
				return f.name
			}
		}
	}
	return images[0].name
}

func (s *scanner) addPairs(root int, abs string, n *dirNode, loneProduct bool) {
	rel, archives, images, notes := n.rel, n.archives, n.images, n.notes
	type group struct {
		archives, images, notes []dirFile
		documents              []string
	}
	groups := map[string]*group{}
	get := func(stem string) *group {
		if groups[stem] == nil {
			groups[stem] = &group{}
		}
		return groups[stem]
	}
	for _, f := range archives {
		g := get(pairStem(f.name, f.ext))
		g.archives = append(g.archives, f)
	}
	for _, f := range images {
		g := get(pairStem(f.name, f.ext))
		g.images = append(g.images, f)
	}
	mergeSuffixedArchives(groups, func(g *group) (int, int) { return len(g.archives), len(g.images) }, func(dst, src *group) {
		dst.archives = append(dst.archives, src.archives...)
	})
	redirect, fixes := attachLooseImages(groups, func(g *group) (int, int) { return len(g.archives), len(g.images) }, func(dst, src *group) {
		dst.images = append(dst.images, src.images...)
	})
	renames := planNameFixes(rel, fixes, archives, images, notes)
	for _, f := range notes {
		stem := pairStem(f.name, f.ext)
		if to, ok := redirect[stem]; ok {
			stem = to
		}
		if g, ok := groups[stem]; ok {
			g.notes = append(g.notes, f)
		}
	}
	for _, f := range n.pdfs {
		stem := pairStem(f.name, f.ext)
		if to, ok := redirect[stem]; ok {
			stem = to
		}
		if g := groups[stem]; g != nil {
			g.documents = append(g.documents, f.name)
		} else if loneProduct && len(groups) == 1 {
			for _, only := range groups {
				only.documents = append(only.documents, f.name)
			}
		}
	}
	for stem, g := range groups {
		kind := "pair"
		if len(g.archives) == 0 {
			kind = "image"
		}
		item := &Item{Kind: kind, Root: root, Dir: rel, Base: rel, Title: stem, Documents: g.documents}
		item.ID = itemID(root, kind, path.Join(rel, stem))
		sortFiles(g.archives)
		sortFiles(g.images)
		for _, f := range g.archives {
			item.Files = append(item.Files, FileEntry{f.name, f.size, strings.TrimPrefix(f.ext, ".")})
			item.Size += f.size
			item.MTime = max(item.MTime, f.mtime)
			item.fileMTime = max(item.fileMTime, f.mtime)
		}
		for _, f := range g.images {
			item.Images = append(item.Images, f.name)
			item.MTime = max(item.MTime, f.mtime)
			if kind == "image" {
				item.Size += f.size
			}
		}
		if len(g.images) > 0 {
			// 封面优先取与包同名的图，其余（如「包名 [BOOTH-02].jpg」）排在后面
			item.Cover = g.images[0].name
			for i, f := range g.images {
				if strings.TrimSuffix(f.name, filepath.Ext(f.name)) == stem {
					item.Cover = f.name
					item.Images = append([]string{f.name}, append(item.Images[:i:i], item.Images[i+1:]...)...)
					break
				}
			}
		}
		for _, f := range g.notes {
			item.Notes = append(item.Notes, f.name)
		}
		item.Booth = s.findBooth(root, abs, stem, g.notes)
		item.Renames = renames[stem]
		s.items = append(s.items, item)
	}
}

// planNameFixes：名字被截短或多出一截的图片（及其下载说明）改成压缩包的名字；
// 同名文件已存在时加「 (2)」（配对时会忽略）。返回 压缩包名 → 改名列表（相对授权根目录）。
func planNameFixes(rel string, fixes map[string]string, lists ...[]dirFile) map[string][]moveEntry {
	if len(fixes) == 0 {
		return nil
	}
	taken := map[string]bool{}
	for _, list := range lists {
		for _, f := range list {
			taken[f.name] = true
		}
	}
	out := map[string][]moveEntry{}
	for _, list := range lists[1:] { // 只改图片和说明，不动压缩包
		for _, f := range list {
			from := pairStem(f.name, f.ext)
			to, ok := fixes[from]
			if !ok || !strings.HasPrefix(f.name, from) {
				continue
			}
			rest := f.name[len(from):]
			name := to + rest
			for n := 2; taken[name]; n++ {
				name = to + " (" + strconv.Itoa(n) + ")" + rest
			}
			taken[name] = true
			out[to] = append(out[to], moveEntry{From: path.Join(rel, f.name), To: path.Join(rel, name)})
		}
	}
	return out
}

func sortFiles(files []dirFile) {
	sort.Slice(files, func(i, j int) bool { return naturalLess(files[i].name, files[j].name) })
}

// findBooth 从标题开头的商品号或下载说明里的 BOOTH 链接取商品号；说明文件按路径+修改时间缓存。
func (s *scanner) findBooth(root int, abs, title string, notes []dirFile) string {
	if id := boothFromName(title); id != "" {
		return id
	}
	for _, note := range notes {
		key := filepath.Join(abs, note.name) + "\x00" + itoa(note.mtime)
		if id, ok := s.newNotes[key]; ok { // 两轮分类共用
			if id != "" {
				return id
			}
			continue
		}
		if id, ok := s.oldNotes[key]; ok {
			s.newNotes[key] = id
			if id != "" {
				return id
			}
			continue
		}
		id := readBoothFromNote(filepath.Join(abs, note.name), note.ext)
		s.newNotes[key] = id
		if id != "" {
			return id
		}
	}
	return ""
}

// boothFromName 从文件或文件夹名里取 Booth 商品号；排除 20250511 这类日期。
func boothFromName(name string) string {
	for _, pattern := range []*regexp.Regexp{boothLeading, boothMarked} {
		if m := pattern.FindStringSubmatch(name); m != nil && !looksLikeDate(m[1]) {
			return m[1]
		}
	}
	return ""
}

func looksLikeDate(digits string) bool {
	if len(digits) != 8 || (digits[:2] != "19" && digits[:2] != "20") {
		return false
	}
	month, day := (digits[4]-'0')*10+digits[5]-'0', (digits[6]-'0')*10+digits[7]-'0'
	return month >= 1 && month <= 12 && day >= 1 && day <= 31
}

func readBoothFromNote(file, ext string) string {
	handle, err := os.Open(file)
	if err != nil {
		return ""
	}
	defer handle.Close()
	data, _ := io.ReadAll(io.LimitReader(handle, 512*1024))
	if ext == ".htm" || ext == ".html" {
		if m := boothOgURL.FindSubmatch(data); m != nil {
			return string(m[1])
		}
	}
	if m := boothURL.FindSubmatch(data); m != nil {
		return string(m[1])
	}
	return ""
}

func displayPath(root, rel string) string {
	if rel == "" {
		return root
	}
	return filepath.Join(root, filepath.FromSlash(rel))
}

func itoa(v int64) string {
	if v == 0 {
		return "0"
	}
	negative := v < 0
	if negative {
		v = -v
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	if negative {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

// naturalLess 让 preview-2 排在 preview-10 之前。
func naturalLess(a, b string) bool {
	a, b = strings.ToLower(a), strings.ToLower(b)
	for a != "" && b != "" {
		da, db := digitPrefix(a), digitPrefix(b)
		if da != "" && db != "" {
			na, nb := strings.TrimLeft(da, "0"), strings.TrimLeft(db, "0")
			if len(na) != len(nb) {
				return len(na) < len(nb)
			}
			if na != nb {
				return na < nb
			}
			a, b = a[len(da):], b[len(db):]
			continue
		}
		if a[0] != b[0] {
			return a[0] < b[0]
		}
		a, b = a[1:], b[1:]
	}
	return len(a) < len(b)
}

func digitPrefix(s string) string {
	i := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	return s[:i]
}

// looksLikeCategoryName：你自己起的分类名（「朋克」「雨衣」「学院制服、JK风、水手服」）——不超过 16 个字、含中日文、
// 不带数字和括号。插件按论坛标题建的帖子文件夹（「Shinano Kisekai (237…)」「【GIFT】…」）几乎都带数字或括号。
// 只放了一组配对的叶子文件夹靠它区分「只有一件的分类」和「帖子文件夹」：两者都可能有「包名-下载说明.txt」。
func looksLikeCategoryName(name string) bool {
	runes := []rune(name)
	if len(runes) == 0 || len(runes) > 16 {
		return false
	}
	hasCJK := false
	for _, r := range runes {
		switch {
		case unicode.IsDigit(r) || strings.ContainsRune("()（）[]【】「」『』{}<>《》", r):
			return false
		case unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r):
			hasCJK = true
		}
	}
	return hasCJK
}

// isSingleDirName：「单模型适配 Single」这类按模型分的顶层文件夹，它的下一级是模型文件夹。
func isSingleDirName(name string) bool {
	return strings.Contains(name, "单模型") || strings.HasSuffix(strings.ToLower(name), " single")
}

// lonePairInCategory：叶子文件夹里只有一组同名配对、没有别的压缩包、也没有下载说明，而且配对名与文件夹名无关时，
// 这是只放了一个素材的分类文件夹（如「裤子」里只有一件），不是素材文件夹。
// RipperStore 单包文件夹（「Tenshi」里的「Tenshi to Akuma.zip」）名称相关，仍算素材文件夹。
func lonePairInCategory(folder string, archives, images []dirFile, pairs int) bool {
	if pairs != 1 || len(archives) != 1 {
		return false
	}
	stem := pairStem(archives[0].name, archives[0].ext)
	for _, f := range images {
		if pairStem(f.name, f.ext) != stem {
			return false
		}
	}
	a, b := foldText(folder), foldText(stem)
	return !strings.Contains(a, b) && !strings.Contains(b, a)
}

// assignAdded 给每个素材定入库时间：
//   - 上次索引里有的（按 ID，或移动 / 改名后按第一个压缩包的文件名 + 大小认出来的）沿用原来的时间；
//   - 新出现的记为这次扫描的时间；
//   - 旧版索引没有入库时间，或第一次扫描时，用压缩包本身的修改时间，不受应用补图、写说明影响。
func assignAdded(items []*Item, previous *Index, now time.Time) {
	byID := map[string]int64{}
	byFile := map[string]int64{}
	tracked := previous != nil && previous.AddedTracked
	if tracked {
		for _, item := range previous.Items {
			if item.Added == 0 {
				continue
			}
			byID[item.ID] = item.Added
			if key := contentKey(item); key != "" {
				byFile[key] = item.Added
			}
		}
	}
	for _, item := range items {
		switch {
		case byID[item.ID] != 0:
			item.Added = byID[item.ID]
		case byFile[contentKey(item)] != 0 && contentKey(item) != "":
			item.Added = byFile[contentKey(item)]
		case byFile[renameAlias(contentKey(item))] != 0 && contentKey(item) != "": // 刚按 BOOTH 商品名改过名
			item.Added = byFile[renameAlias(contentKey(item))]
		case tracked:
			item.Added = now.Unix()
		case item.fileMTime > 0:
			item.Added = item.fileMTime
		default:
			item.Added = item.MTime
		}
	}
}

func contentKey(item *Item) string {
	if len(item.Files) == 0 || boothImageExt("."+item.Files[0].Ext) {
		return ""
	}
	return strings.ToLower(item.Files[0].Name) + "\x00" + strconv.FormatInt(item.Files[0].Size, 10)
}

// sortByAdded：最近入库在前；同一批入库的按文件修改时间。
func sortByAdded(items []*Item) {
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].Added != items[j].Added {
			return items[i].Added > items[j].Added
		}
		return items[i].MTime > items[j].MTime
	})
}

// listDir 读一个文件夹的文件与子文件夹；增量扫描时，修改时间没变、且不是最近才变过的文件夹直接用缓存。
func (s *scanner) listDir(abs string, mtime int64) *dirCacheEntry {
	c := s.cache
	if c != nil && !c.full && mtime != 0 && mtime < s.hotAfter {
		if e := c.entries[abs]; e != nil && e.mtime == mtime {
			c.next[abs] = e
			c.Reused++
			return e
		}
	}
	entries, err := os.ReadDir(abs)
	if err != nil {
		return nil
	}
	e := &dirCacheEntry{mtime: mtime}
	for _, entry := range entries {
		name := entry.Name()
		if name == attachedFolderMarker && entry.Type().IsRegular() {
			e.itemFolder = true
		}
		if skipName(name) {
			continue
		}
		if entry.IsDir() {
			e.subdirs = append(e.subdirs, name)
			continue
		}
		if !entry.Type().IsRegular() {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		e.files = append(e.files, dirFile{name: name, ext: strings.ToLower(filepath.Ext(name)), size: info.Size(), mtime: info.ModTime().Unix()})
	}
	sort.Strings(e.subdirs)
	if c != nil {
		c.next[abs] = e
		c.Read++
	}
	return e
}

// mergeSuffixedArchives：压缩包名比图片名多了一段后缀时归到同一组，例如
// 「X 適配模型.zip」「X_v1.1.zip」配「X.jpg」。只合并「只有压缩包」的组到「只有图片」的组，
// 后缀前必须是空格、下划线、连字符或括号，取最长的匹配。
func mergeSuffixedArchives[G any](groups map[string]*G, counts func(*G) (archives, images int), merge func(dst, src *G)) {
	var archiveOnly, imageOnly []string
	for stem, g := range groups {
		a, i := counts(g)
		switch {
		case a > 0 && i == 0:
			archiveOnly = append(archiveOnly, stem)
		case a == 0 && i > 0:
			imageOnly = append(imageOnly, stem)
		}
	}
	sort.Strings(archiveOnly)
	for _, stem := range archiveOnly {
		best := ""
		for _, img := range imageOnly {
			if len(img) > len(best) && len(stem) > len(img) && strings.HasPrefix(stem, img) && suffixSeparator(stem[len(img):]) {
				best = img
			}
		}
		if best != "" {
			merge(groups[best], groups[stem])
			delete(groups, stem)
		}
	}
}

var (
	looseSeparators = regexp.MustCompile(`[_\-　・\s]+`)
	looseVersion    = regexp.MustCompile(`(?i)\s*v(?:er(?:sion)?)?\.?\s*\d+(?:\.\d+)*$`)
)

// looseKey：比较落单图片和压缩包名用——不分大小写、全半角，空格 / 下划线 / 连字符算一样，去掉末尾的版本号和「(1)」。
func looseKey(stem string) string {
	s := chromeCopySuffix.ReplaceAllString(foldText(stem), "")
	s = strings.TrimSpace(looseSeparators.ReplaceAllString(s, " "))
	return strings.TrimSpace(looseVersion.ReplaceAllString(s, ""))
}

// attachLooseImages：同一文件夹里落单的图片（没有同名压缩包）并进对应的压缩包——
//   - 名字只差空格 / 下划线、大小写、版本号（「Lovely Neco Bikini.jpg」↔「Lovely_Neco_Bikini.zip」，
//     「X.png」↔「X_Ver1.90.zip」），且只对得上一个；
//   - 或者名字开头的 Booth 商品号相同，且这个文件夹里只有一个压缩包是这个商品号；
//   - 或者图片名被截短了、或多出一截（「Zettai Yakanai Ful.jpg」↔「Zettai Yakanai Full.zip」，
//     「X Cat under the moonlightCat under the moonlight.png」↔「X Cat under the moonlight.zip」）：
//     一个是另一个的开头，短的不少于 8 个字，且只对得上一个。这类另外返回在 fixes 里，可以改成压缩包的名字。
//
// 返回被并掉的图片名 → 并入的压缩包名，下载说明跟着走。
func attachLooseImages[G any](groups map[string]*G, counts func(*G) (archives, images int), merge func(dst, src *G)) (redirect, fixes map[string]string) {
	var imageOnly, withArchive []string
	for stem, g := range groups {
		if a, i := counts(g); a == 0 && i > 0 {
			imageOnly = append(imageOnly, stem)
		} else if a > 0 {
			withArchive = append(withArchive, stem)
		}
	}
	if len(imageOnly) == 0 || len(withArchive) == 0 {
		return nil, nil
	}
	sort.Strings(imageOnly)
	byKey, byBooth := map[string][]string{}, map[string][]string{}
	for _, stem := range withArchive {
		byKey[looseKey(stem)] = append(byKey[looseKey(stem)], stem)
		if id := boothFromName(stem); id != "" {
			byBooth[id] = append(byBooth[id], stem)
		}
	}
	redirect, fixes = map[string]string{}, map[string]string{}
	for _, img := range imageOnly {
		target := ""
		if list := byKey[looseKey(img)]; len(list) == 1 {
			target = list[0]
		} else if id := boothFromName(img); id != "" && len(byBooth[id]) == 1 {
			target = byBooth[id][0]
		} else if target = prefixMatch(looseKey(img), withArchive); target != "" {
			fixes[img] = target
		}
		if target != "" {
			merge(groups[target], groups[img])
			delete(groups, img)
			redirect[img] = target
		}
	}
	return redirect, fixes
}

// prefixMatch：图片名（looseKey）和哪个压缩包名一个是另一个的开头（名字被截短，或多出一截）；
// 短的那个不少于 8 个字，且只对得上一个时返回它。
func prefixMatch(key string, archives []string) string {
	long := func(s string) bool { return len([]rune(strings.ReplaceAll(s, " ", ""))) >= 8 }
	found := ""
	for _, stem := range archives {
		k := looseKey(stem)
		if k != key && (strings.HasPrefix(k, key) && long(key) || strings.HasPrefix(key, k) && long(k)) {
			if found != "" {
				return ""
			}
			found = stem
		}
	}
	return found
}

func suffixSeparator(rest string) bool {
	for _, r := range rest {
		return r == ' ' || r == '_' || r == '-' || r == '　' || r == '(' || r == '（' || r == '[' || r == '【' || r == '・'
	}
	return false
}
