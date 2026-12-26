package main

import (
	"bufio"
	"context"
	"embed"
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

var version = "dev"
var catalogEpoch = time.Now().UnixNano()

// Embed the runtime and its licenses without bundling any model directories.
//
//go:embed static/index.html static/styles.css static/icon.svg static/store-icons static/js static/login static/docs static/pdfjs static/live2d/*.js static/live2d/*.md static/live2d/*.html static/live2d/*.txt
var staticFiles embed.FS

type library struct {
	products productJobs
	youtube youtubeLeases
	catalogMedia catalogMedia
	assists productAssists
	storeFileJobs sync.Map // 平台及账号 → *storeFileJob
	uploadChecks uploadCheckJobs
	boothAccelerator *boothAccelerator
	support *supportJournal
	netdisk *netdiskQueue
	catalogRevision atomic.Uint64
	trashPurging    atomic.Bool
	packagePreviewWake chan struct{}
	packagePreviews map[string]packagePreviewRef // 受 mu 保护，磁盘缓存不进素材索引
	downloadPriority downloadPriority
	portableExports portableExports
	sourceSearch sourceSearchJob
	batch        batchFind           // 批量找 Booth 号（batchfind.go），有自己的锁
	accounts     *accountStore       // 账号与登录（accounts.go），有自己的锁；为 nil 时不认证（只在测试里）
	activity     *activityLog        // 操作记录（activity.go），有自己的锁
	contribs     *contribStore       // 贡献值（contrib.go），有自己的锁
	bot          *botStore           // 机器人接口：Token、文件票据、幂等记录（botapi.go），有自己的锁
	listen       string              // HTTP 监听地址（-listen）：机器人接入信息用它拼内网地址
	matchTimes   map[string]int64    // 「最近匹配」排序：bindKey → 匹配到来源的时间（matchtime.go），受 mu 保护
	matchSeed    bool                // 还没有记录文件：第一次按入库时间补
	strays       map[string]strayRef // 残留图片 → 对应的压缩包素材（strays.go），受 mu 保护
	mu           sync.RWMutex
	index        *Index
	byID         map[string]*Item
	tree         *treeNode
	roots        []string
	dataDir      string
	scanning     bool
	walked       int
	scanErr      string

	addedRoots    atomic.Pointer[[]string] // immutable snapshots, in root ID order
	rootPickerKey string
	localRecovery bool
	rootConfigMu  sync.Mutex

	// 扫描流程（见 scanflow.go）
	settling     bool // 两轮扫描之间，等待导入完成
	settleUntil  time.Time
	settleWake   chan struct{}
	rescanQueued bool
	https        *httpsManager     // 外网访问用的 HTTPS 端口（https.go）
	rescanTimer  *time.Timer       // 移动后延迟扫描（scanflow.go rescanSoon）
	notices      noticeBoard       // 公告板（notices.go），有自己的锁
	assistant    assistantHub      // 素材库的 AI 助手（assistant.go），有自己的锁
	bodyPeers    map[string]map[string]sameBody // 共通素体：模型 → 同素体的模型（bodygroups.go），受 mu 保护
	idAlias      map[string]string // 移动前的旧 ID → 扫描后的新 ID（fileops.go aliasLocked），受 mu 保护
	rescanWait   bool              // 有一次延迟扫描在等着
	scanRound    int
	scanStarted  time.Time
	lastScan     *scanSummary
	fresh        map[string]bool // 本次扫描新增的素材
	dirCache     *dirCache       // 增量扫描：上次读到的各文件夹内容
	fullNext     bool            // 下一次扫描不用缓存（手动「重新扫描」）
	order        []*Item         // 后台任务的处理顺序：新增的在前

	// 适配模型识别
	settings        settings
	listings        map[string]*listing
	boothCache      map[string]*boothInfo
	singleRoot      int
	singleDir       string
	singleNames     []string
	avatarNames     []string
	avatarsByID     map[string][]AvatarRef
	fileAvatars     map[string]map[string][]string // 素材 ID → 压缩包名 → 包里的模型（多模型素材，合并补全用）
	avatarCounts    map[string]int
	candidates      []candidate
	coverage        []coverageRow
	analysisTotal   int
	analysisRunning bool
	analyzeWake     chan struct{}
	rematchMu       sync.Mutex

	boothWake        chan struct{}
	boothRunning     bool
	boothPausedUntil time.Time
	boothError       string
	boothSinceSave   int

	boothWriteIssues map[boothWriteJob]boothWriteIssue
	previewWriteRevision uint64
	imagePausedUntil time.Time // 图片服务器拒绝访问或连不上：只暂停补图和下商品图，不影响搜索和补资料
	noteWritten      int
	coverTried       map[string]bool
	renameHold       map[string]time.Time // 绑定后要改名的素材（ID → 到期）：改名前后台不按旧文件名写说明、补图（renamehold.go）
	coversAdded      int
	galleryTried     map[string]bool
	galleryAdded     int

	suggestions      map[string][]suggestion // 整理建议：素材 ID → 推荐的子分类
	suggestStats     suggestStats
	dirModel         *dirModel // 下载前预选分类用的相似素材索引（downloaddir.go）
	suggestDirty     bool
	suggestScheduled bool
	dups             map[string]*dupRef       // 可能重复：素材 ID → 所在组
	dupMembers       map[string][]string      // 组 → 素材 ID
	keptDups         map[string]bool          // 已确认保留的副本，仍可在重复整理中重新核对
	health           map[string][]healthIssue // 压缩包健康检查：素材 ID → 问题
	updates          map[string]*updateRef    // BOOTH 可能有新版本：素材 ID → 说明
	appUpdates       appUpdateCache
	dockerUpdate     dockerUpdateJob
	backupError      string
	freshInstall     bool
	gone             map[string]bool            // BOOTH 已下架
	tagItems         map[string][]string        // BOOTH 标签（折叠后）→ 素材 ID
	canonItems       map[string][]string        // 规范标签（分组/中文名，见 tagdict.go）→ 素材 ID
	canonGroups      []tagGroupStat             // 「标签」页用的分组统计
	canonRaw         map[string]map[string]bool // 规范标签 → 对应的 BOOTH 原始标签（访客的标签页要按可见素材重算时用）
	itemCanon        map[string][]string        // 素材 ID → 规范标签 Key（算「常一起出现的标签」）
	itemTagText      map[string]string          // 素材 ID → 中文标签名和 BOOTH 原始标签（小写），搜索时一起找
	shopItems        map[string][]string        // BOOTH 店铺 → 素材 ID
}

type treeNode struct {
	Name     string      `json:"name"`
	Path     string      `json:"path"`
	Count    int         `json:"count"`
	Children []*treeNode `json:"children,omitempty"`
	CoverID  string      `json:"coverId,omitempty"` // 分类树里的小封面：这个文件夹（含子文件夹）里最新一个有图的素材
	Cover    string      `json:"cover,omitempty"`
	childMap map[string]*treeNode
	coverAt  int64
}

// takeCover：更新的、有封面的素材当这个文件夹的小封面
func (n *treeNode) takeCover(item *Item) {
	if item.Cover == "" || n.CoverID != "" && item.Added <= n.coverAt {
		return
	}
	n.CoverID, n.Cover, n.coverAt = item.ID, item.Cover, item.Added
}

// 飞牛向导通过环境变量传递开关。旧安装没有该字段，只有明确开启才允许双栈。
// 即使地址写成 0.0.0.0，Go 的 tcp 也可能绑定 IPv6 通配地址，必须指定 tcp4。
func listenWeb(address string) (net.Listener, error) {
	isFnOS := deployment == "fnos" || deployment == fnosTestDeployment || (deployment == "" && os.Getenv("TRIM_PKGVAR") != "")
	if isFnOS && os.Getenv("wizard_listen_ipv6") != "on" {
		return net.Listen("tcp4", address)
	}
	return net.Listen("tcp", address)
}

func main() {
	listen := flag.String("listen", ":18891", "监听地址")
	desktopLocal := flag.Bool("desktop-local", false, "桌面本地库模式，允许管理员单独启用 HTTP 共享端口")
	recoveryStdio := flag.Bool("desktop-recovery-stdio", false, "通过桌面启动器的进程管道恢复本地管理员")
	desktopStdio := flag.Bool("desktop-stdio", false, "由桌面启动器通过进程管道启动并管理本地库")
	dataDir := flag.String("data", "", "应用数据目录")
	rootsFlag := flag.String("roots", "", "资源库目录，多个用 ; 分隔")
	healthcheck := flag.Bool("healthcheck", false, "检查服务是否就绪")
	printVersion := flag.Bool("print-version", false, "打印版本号并退出")
	mihomoWorker := flag.Bool("booth-mihomo-worker", false, "启动 Docker 内部 BOOTH 加速服务")
	inspectDownload := flag.String("inspect-download", "", "识别本地下载的素材包并输出 JSON")
	adminFlag := flag.String("admin", "", "管理员「用户名:密码」（本机预览和测试用；飞牛上在应用设置里填）")
	exportZip := flag.String("export-migration", "", "从 -data 指定的离线应用数据目录导出迁移 ZIP")
	flag.Parse()
	if *mihomoWorker {
		if err := serveMihomoWorker(firstNonEmpty(os.Getenv("VRC_BOOTH_MIHOMO_BIN"), dockerMihomoBinary), dockerMihomoSocket); err != nil {
			log.Fatal(err)
		}
		return
	}
	if *inspectDownload != "" {
		if err := json.NewEncoder(os.Stdout).Encode(classifyDownload(*inspectDownload)); err != nil {
			log.Fatal(err)
		}
		return
	}
	if *exportZip != "" {
		if *dataDir == "" {
			log.Fatal("请用 -data 指定停用后复制的应用数据目录")
		}
		if err := exportOfflineMigration(*dataDir, *exportZip, os.Getenv("VRC_MIGRATION_PASSWORD")); err != nil {
			log.Fatal(err)
		}
		return
	}

	if *printVersion {
		fmt.Println(version)
		return
	}
	if *healthcheck {
		os.Exit(runHealthcheck(*listen))
	}
	var desktopInput *bufio.Reader
	var desktopRequest desktopStart
	var httpListener net.Listener
	if *desktopStdio {
		if !*desktopLocal || *rootsFlag == "" {
			log.Fatal("桌面启动器需要指定本地素材目录")
		}
		desktopInput = bufio.NewReader(os.Stdin)
		var err error
		desktopRequest, err = readDesktopStart(desktopInput)
		if err != nil {
			log.Fatalf("无法读取桌面启动设置：%v", err)
		}
		httpListener, err = listenDesktopLoopback(*listen)
		if err != nil {
			log.Fatalf("无法监听本地素材库：%v", err)
		}
		defer httpListener.Close()
		*listen = httpListener.Addr().String()
	}
	if *dataDir == "" {
		*dataDir = firstNonEmpty(os.Getenv("TRIM_PKGVAR"), "var")
	}
	if err := os.MkdirAll(*dataDir, 0o700); err != nil {
		log.Fatalf("无法创建数据目录：%v", err)
	}
	if err := applyPendingMigration(*dataDir); err != nil {
		if _, statErr := os.Stat(filepath.Join(*dataDir, migrationPending)); !os.IsNotExist(statErr) {
			log.Fatal(err)
		}
		log.Print(err)
	}
	if err := os.RemoveAll(filepath.Join(*dataDir, migrationWork)); err != nil {
		log.Printf("清理迁移暂存文件失败：%v", err)
	}
	lib := &library{listen: *listen, dataDir: *dataDir, roots: resolveRoots(*rootsFlag), analyzeWake: make(chan struct{}, 1), boothWake: make(chan struct{}, 1), settleWake: make(chan struct{}, 1), singleRoot: -1, coverTried: map[string]bool{}, galleryTried: map[string]bool{}}
	lib.support = openSupportJournal(lib.dataPath("support-events.json"))
	lib.support.record("服务启动 · " + version)
	defer lib.support.flush()
	lib.packagePreviewWake = make(chan struct{}, 1)
	lib.https = newHTTPSManager(*dataDir)
	if *desktopLocal {
		lib.https.desktopHTTP = &desktopHTTPListener{port: 18891}
		if *rootsFlag != "" {
			// The desktop picker supplies one literal path, which may contain a semicolon.
			lib.roots = []string{filepath.Clean(*rootsFlag)}
			lib.rootPickerKey = os.Getenv("VRC_DESKTOP_PICKER_KEY")
			os.Unsetenv("VRC_DESKTOP_PICKER_KEY")
			if err := lib.loadDesktopRoots(); err != nil {
				log.Fatalf("无法读取桌面素材目录：%v", err)
			}
		}
	}
	lib.loadAnalysisState()
	lib.accounts = loadAccounts(*dataDir)
	lib.migrateItchSecrets()
	lib.migrateStoreConfigs()
	lib.activity = loadActivity(lib.dataPath("activity.json"))
	lib.contribs = loadContrib(lib.dataPath("contrib.json"))
	lib.bot = loadBotStore(lib.dataPath("bot.json"))
	boothNet.load(lib.dataPath("network.json"))
	extensionSettings.load(lib.dataPath("extension.json"))
	if desktopInput != nil {
		if err := lib.bootstrapDesktopStdio(desktopRequest); err != nil {
			_ = sendDesktopStartup(os.Stdout, desktopStartup{Error: err.Error()})
			log.Print(err)
			return
		}
		lib.localRecovery = true
	} else {
		lib.bootstrapAdmin(*adminFlag)
	}
	if desktopInput == nil && *desktopLocal && *recoveryStdio {
		lib.localRecovery = true
		go lib.accounts.serveLocalRecovery(os.Stdin, os.Stdout)
	}
	setPlanKeywords(lib.allPlans()) // 分类树还没读，内置方案在算整理建议时（suggestInputs）补上
	setResourceTypes(lib.currentSubPlan())
	setNoBoothDirs(lib.currentNoBoothDirs(), lib.settings.NoBoothFolderPaths)
	lib.loadIndex()
	backgroundContext, stopBackground := context.WithCancel(context.Background())
	socket := ""
	if os.Getenv("VRC_BOOTH_MIHOMO_WORKER") == "1" {
		socket = dockerMihomoSocket
	}
	lib.boothAccelerator = openBoothAccelerator(backgroundContext, lib.dataPath("booth-accelerator.json"), os.Getenv("VRC_BOOTH_MIHOMO_BIN"), socket, boothNet)
	defer func() {
		stopBackground()
		if a := lib.boothAccelerator; a != nil && socket == "" {
			_ = a.engine.stop(context.Background())
		}
	}()
	lib.startProductJobs(backgroundContext)
	lib.startNetdiskQueue(backgroundContext)
	lib.startRemoteNotices(backgroundContext)
	lib.batch.alive = lib.batchAlive
	lib.loadBatch()
	lib.initSourceSearch()
	go lib.analyzeLoop()
	go lib.packagePreviewLoop()
	go lib.watchLoop()
	go lib.boothLoop()
	go lib.autoBackupLoop()
	go lib.upkeepLoop()
	lib.recoverStoreQueues()
	go lib.ownedSyncLoop(backgroundContext)
	if lib.index != nil {
		lib.requestAnalyze()
	}
	go lib.rescan()

	if httpListener == nil {
		var err error
		httpListener, err = listenWeb(*listen)
		if err != nil {
			log.Fatal(err)
		}
	}
	handler := lib.routes()
	server := &http.Server{Addr: *listen, Handler: handler, ReadHeaderTimeout: 10 * time.Second}
	lib.https.start(handler) // 设置里打开了外网访问时，另开 HTTPS 端口
	go lib.https.renewLoop()
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(stop)
	shutdownDone := make(chan struct{})
	go func() {
		defer close(shutdownDone)
		<-stop
		stopBackground()
		lib.sourceSearch.mu.Lock()
		if lib.sourceSearch.cancel != nil {
			lib.sourceSearch.cancel()
		}
		lib.sourceSearch.mu.Unlock()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = server.Shutdown(ctx)
	}()
	log.Printf("VRC 素材库 %s 监听 %s，资源库：%s", version, httpListener.Addr(), strings.Join(lib.rootPaths(), "；"))
	if desktopInput != nil {
		if err := sendDesktopStartup(os.Stdout, desktopStartup{URL: "http://" + *listen + "/"}); err != nil {
			log.Print(err)
			return
		}
		go func() {
			lib.accounts.serveLocalRecovery(desktopInput, os.Stdout)
			// Closing the private pipe also stops the server after an unexpected launcher exit.
			select {
			case stop <- syscall.SIGTERM:
			case <-shutdownDone:
			}
		}()
	}
	err := server.Serve(httpListener)
	if err == http.ErrServerClosed {
		<-shutdownDone
	} else if err != nil {
		log.Fatal(err)
	}
}

func runHealthcheck(listen string) int {
	host := listen
	if strings.HasPrefix(host, ":") {
		host = "127.0.0.1" + host
	}
	client := http.Client{Timeout: 2 * time.Second}
	response, err := client.Get("http://" + host + "/healthz")
	if err != nil {
		return 1
	}
	defer response.Body.Close()
	if response.StatusCode != 200 {
		return 1
	}
	return 0
}

// resolveRoots：命令行 > LIBRARY_ROOTS > 飞牛「授权目录」TRIM_DATA_ACCESSIBLE_PATHS（以 : 分隔）。
func resolveRoots(flagValue string) []string {
	raw := flagValue
	separator := ";"
	if raw == "" {
		raw = os.Getenv("LIBRARY_ROOTS")
	}
	if raw == "" {
		raw = os.Getenv("TRIM_DATA_ACCESSIBLE_PATHS")
		separator = ":"
	}
	var roots []string
	seen := map[string]bool{}
	for _, part := range strings.Split(raw, separator) {
		part = strings.TrimSpace(part)
		if part == "" || seen[part] {
			continue
		}
		seen[part] = true
		roots = append(roots, filepath.Clean(part))
	}
	return roots
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

func (lib *library) indexPath() string { return filepath.Join(lib.dataDir, "index.json") }

func (lib *library) loadIndex() {
	data, err := os.ReadFile(lib.indexPath())
	if err != nil {
		return
	}
	var index Index
	if json.Unmarshal(data, &index) != nil || index.Version != indexVersion {
		return
	}
	roots := lib.rootPaths()
	if len(index.Roots) > len(roots) || !sameRoots(index.Roots, roots[:len(index.Roots)]) ||
		(len(index.Roots) != len(roots) && lib.addedRoots.Load() == nil) {
		return
	}
	lib.install(&index)
}

func sameRoots(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func (lib *library) install(index *Index) {
	byID := make(map[string]*Item, len(index.Items))
	for _, item := range index.Items {
		byID[item.ID] = item
	}
	tree := buildTree(index)
	singleRoot, singleDir, singleNames := detectSingle(tree)
	lib.mu.Lock()
	lib.applyBinds(index.Items)
	lib.index, lib.byID, lib.tree = index, byID, tree
	for id, ref := range lib.packagePreviews {
		if !ref.job.matches(byID[id]) {
			delete(lib.packagePreviews, id)
		}
	}
	for from, to := range lib.idAlias { // 新索引里对不上的别名（猜错了、或素材已不在）丢掉；旧 ID 又被用上的也丢掉
		if byID[to] == nil || byID[from] != nil {
			delete(lib.idAlias, from)
		}
	}
	lib.order = workOrder(index.Items, lib.fresh)
	lib.singleRoot, lib.singleDir, lib.singleNames = singleRoot, singleDir, singleNames
	lib.applyArchiveBooth(index.Items)
	lib.applySources(index.Items)
	for job := range lib.boothWriteIssues {
		item := byID[job.item]
		if item == nil || item.Booth != job.booth || job.kind == boothWriteCover && !lib.needsCoverWriteLocked(item) {
			lib.clearBoothWriteIssueLocked(job)
		}
	}
	lib.fillMatchTimesLocked(index.Items)
	lib.strays = lib.computeStraysLocked(index.Items)
	lib.coverTried = map[string]bool{} // 新索引里仍没有封面的素材可以再试（已存在的图直接用，不重复下载）
	lib.galleryTried = map[string]bool{}
	lib.catalogRevision.Add(1)
	lib.mu.Unlock()
}

func writeJSONAtomic(target string, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return writeBytesAtomic(target, data)
}

func writeBytesAtomic(target string, data []byte) error {
	temporary, err := os.CreateTemp(filepath.Dir(target), ".index-*.tmp")
	if err != nil {
		return err
	}
	name := temporary.Name()
	defer os.Remove(name)
	if _, err = temporary.Write(data); err != nil {
		temporary.Close()
		return err
	}
	if err = temporary.Close(); err != nil {
		return err
	}
	return os.Rename(name, target)
}

// 树路径格式："根序号/相对路径"；只有一个授权目录时前端直接展开它的子文件夹。
func treePath(root int, rel string) string {
	if rel == "" {
		return strconv.Itoa(root)
	}
	return strconv.Itoa(root) + "/" + rel
}

func buildTree(index *Index) *treeNode {
	top := &treeNode{Name: "全部素材", Path: "", childMap: map[string]*treeNode{}}
	for i, root := range index.Roots {
		node := &treeNode{Name: filepath.Base(root), Path: strconv.Itoa(i), childMap: map[string]*treeNode{}}
		top.childMap[node.Path] = node
		top.Children = append(top.Children, node)
	}
	// 空的分类文件夹（例如刚在文件管理里新建的「羽绒服」）也要出现在分类里，素材数为 0
	for _, p := range index.EmptyDirs {
		parts := strings.Split(p, "/")
		current := top.childMap[parts[0]]
		for _, part := range parts[1:] {
			if current == nil {
				break
			}
			child := current.childMap[part]
			if child == nil {
				child = &treeNode{Name: part, Path: current.Path + "/" + part, childMap: map[string]*treeNode{}}
				current.childMap[part] = child
				current.Children = append(current.Children, child)
			}
			current = child
		}
	}
	for _, item := range index.Items {
		top.Count++
		node := top.childMap[strconv.Itoa(item.Root)]
		if node == nil {
			continue
		}
		node.Count++
		node.takeCover(item)
		if item.Dir == "" {
			continue
		}
		current := node
		for _, part := range strings.Split(item.Dir, "/") {
			child := current.childMap[part]
			if child == nil {
				child = &treeNode{Name: part, Path: current.Path + "/" + part, childMap: map[string]*treeNode{}}
				current.childMap[part] = child
				current.Children = append(current.Children, child)
			}
			child.Count++
			child.takeCover(item)
			current = child
		}
	}
	var sortChildren func(*treeNode)
	sortChildren = func(n *treeNode) {
		sort.Slice(n.Children, func(i, j int) bool { return naturalLess(n.Children[i].Name, n.Children[j].Name) })
		for _, c := range n.Children {
			sortChildren(c)
		}
	}
	sortChildren(top)
	return top
}

func (lib *library) routes() http.Handler {
	mux := http.NewServeMux()
	static, _ := fs.Sub(staticFiles, "static")
	files := http.FileServer(http.FS(static))
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "vrc-library:ready") })
	mux.HandleFunc("/api/state", lib.downloadPriority.interactive(lib.handleState))
	mux.HandleFunc("/api/tree", lib.downloadPriority.interactive(lib.handleTree))
	mux.HandleFunc("/api/items", lib.downloadPriority.interactive(lib.handleItems))
	mux.HandleFunc("/api/extension/", lib.handleExtension)
	mux.HandleFunc("/api/extension-settings", lib.handleExtensionSettings)
	mux.HandleFunc(botPrefix, lib.handleBot)
	mux.HandleFunc(legacyBotPrefix, lib.handleBot)
	mux.HandleFunc(botDownloadPath, lib.handleBotDownload)
	mux.HandleFunc(mcpPath, lib.handleMCP)
	mux.HandleFunc("/api/assistant/", lib.handleAssistant)
	mux.HandleFunc("/api/assistant-admin", lib.handleAssistantAdmin)
	mux.HandleFunc("/api/bot-admin", lib.handleBotAdmin)
	mux.HandleFunc("/api/booth-owned", lib.handleBoothOwned)
	mux.HandleFunc("/api/board-booth", lib.handleBoardBooth)
	mux.HandleFunc("/api/board-image", lib.handleBoardImage)
	mux.HandleFunc("/api/boards", lib.handleBoards)
	mux.HandleFunc("/api/item", lib.downloadPriority.interactive(lib.handleItem))
	mux.HandleFunc("/api/rescan", lib.handleRescan)
	mux.HandleFunc("/api/suggestions", lib.handleSuggestions)
	mux.HandleFunc("/api/suggest-ai", lib.handleSuggestAI)
	mux.HandleFunc("/api/part-find", lib.handlePartFind)
	mux.HandleFunc("/api/booth-lens", lib.handleBoothLens)
	mux.HandleFunc("/api/booth-lens-settings", lib.handleBoothLensSettings)
	mux.HandleFunc("/api/suggest-export", lib.handleSuggestExport)
	mux.HandleFunc("/api/backup", lib.handleBackup)
	mux.HandleFunc("/api/migration", lib.handleMigration)
	mux.HandleFunc("/api/migration-preview/paths", lib.handleMigrationPaths)
	mux.HandleFunc("/api/source-migration/import", lib.handleLibraryMigrationImport)
	mux.HandleFunc("/api/source-migration/export", lib.handleSourceExport)
	mux.HandleFunc("/api/booth-refresh", lib.handleBoothRefresh)
	mux.HandleFunc("/api/booth-search", lib.handleBoothSearch)
	mux.HandleFunc("/api/sources", lib.handleSources)
	mux.HandleFunc("/api/source-review", lib.handleSourceReview)
	mux.HandleFunc("/api/source-import", lib.handleSourceImport)
	mux.HandleFunc("/api/no-source", lib.handleNoSource)
	mux.HandleFunc("/api/source-direct", lib.handleSourceDirect)
	mux.HandleFunc("/api/product-assist", lib.handleProductAssist)
	mux.HandleFunc("/api/product-archive", lib.handleProductArchive)
	mux.HandleFunc("/api/contrib", lib.handleContrib)
	mux.HandleFunc("/api/shop", lib.handleShop)
	mux.HandleFunc("/api/shop/orders", lib.handleShopOrders)
	mux.HandleFunc("/api/shop/image", lib.handleShopImage)
	mux.HandleFunc("/api/source-preview", lib.handleSourcePreview)
	mux.HandleFunc("/api/source-image", lib.handleSourceImage)
	mux.HandleFunc("/api/source-search", lib.handleSourceSearch)
	mux.HandleFunc("/api/source-vision", lib.handleSourceVision)
	mux.HandleFunc("/api/source-gpt", lib.handleSourceGPT)
	mux.HandleFunc("/api/store-browser", lib.handleStoreBrowser)
	mux.HandleFunc("/api/store-catalog", lib.handleStoreCatalog)
	mux.HandleFunc("/api/store-media", lib.handleStoreMedia)
	mux.HandleFunc("/api/youtube-poster", lib.handleYouTubePoster)
	mux.HandleFunc("/api/youtube-lease", lib.handleYouTubeLease)
	mux.HandleFunc("/api/store-shelf", lib.handleStoreShelf)
	mux.HandleFunc("/api/itch-owned", lib.handleItchOwned)
	mux.HandleFunc("/api/gumroad-owned", lib.handleGumroadOwned)
	mux.HandleFunc("/api/payhip-owned", lib.handlePayhipOwned)
	mux.HandleFunc("/api/store-browser-config", lib.handleStoreBrowserConfig)
	mux.HandleFunc("/api/delete", lib.handleDelete)
	mux.HandleFunc("/api/delete-preview", lib.handleDeletePreview)
	mux.HandleFunc("/api/dup-review", lib.handleDupReview)
	mux.HandleFunc("/api/notices", lib.handleNotices)
	mux.HandleFunc("/api/merge", lib.handleMerge)
	mux.HandleFunc("/api/trash", lib.handleTrash)
	mux.HandleFunc("/api/trash-file", lib.handleTrashFile)
	mux.HandleFunc("/api/booth-bind", lib.handleBoothBind)
	mux.HandleFunc("/api/booth-batch", lib.handleBoothBatch)
	mux.HandleFunc("/api/fix-names", lib.handleFixNames)
	mux.HandleFunc("/api/plan", lib.handlePlan)
	mux.HandleFunc("/api/subplan", lib.handleSubPlan)
	mux.HandleFunc("/api/avatars", lib.handleAvatars)
	mux.HandleFunc("/api/settings", lib.handleSettings)
	mux.HandleFunc("/api/desktop-roots", lib.handleDesktopRoots)
	mux.HandleFunc("/api/insights", lib.handleInsights)
	mux.HandleFunc("/api/storage", lib.handleStorage)
	mux.HandleFunc("/api/candidate", lib.handleCandidate)
	mux.HandleFunc("/api/preview", lib.handlePreview)
	mux.HandleFunc("/api/move", lib.handleMove)
	mux.HandleFunc("/api/https", lib.handleHTTPS)
	mux.HandleFunc("/api/network", lib.handleNetwork)
	mux.HandleFunc("/api/booth-accelerator", lib.handleBoothAccelerator)
	mux.HandleFunc("/api/https/ca.crt", lib.handleHTTPSCA)
	mux.HandleFunc("/api/strays", lib.handleStrays)
	mux.HandleFunc("/api/check", lib.handleCheck)
	mux.HandleFunc("/api/undo", lib.handleUndo)
	mux.HandleFunc("/api/moves", lib.handleMoves)
	mux.HandleFunc("/api/dirs", lib.handleDirs)
	mux.HandleFunc("/api/mkdir", lib.handleMkdir)
	mux.HandleFunc("/api/category-template", lib.handleCategoryTemplate)
	mux.HandleFunc("/api/rmdir", lib.handleRmdir)
	mux.HandleFunc("/api/folder-mode", lib.handleFolderMode)
	mux.HandleFunc("/api/item-name", lib.handleItemName)
	mux.HandleFunc("/thumb", lib.downloadPriority.interactive(lib.handleThumb))
	mux.HandleFunc("/raw", lib.handleRaw)
	mux.HandleFunc("/api/netdisk", lib.handleNetdisk)
	mux.HandleFunc("/api/upload/start", lib.handleUploadStart)
	mux.HandleFunc("/api/upload/check", lib.handleUploadCheck)
	mux.HandleFunc("/api/upload/chunk", lib.handleUploadChunk)
	mux.HandleFunc("/api/upload/finish", lib.handleUploadFinish)
	mux.HandleFunc("/api/upload/status", lib.handleUploadStatus)
	mux.HandleFunc("/api/upload/cancel", lib.handleUploadCancel)
	mux.HandleFunc("/api/login", lib.handleLogin)
	mux.HandleFunc("/api/logout", lib.handleLogout)
	mux.HandleFunc("/api/me", lib.handleMe)
	mux.HandleFunc("/api/favorite", lib.handleFavorite)
	mux.HandleFunc("/api/adult", lib.handleAdult)
	mux.HandleFunc("/api/spell", lib.handleSpell)
	mux.HandleFunc("/api/spell/cast", lib.handleSpellCast)
	mux.HandleFunc("/api/accounts", lib.handleAccounts)
	mux.HandleFunc("/api/activity", lib.handleActivity)
	mux.HandleFunc("/api/tags", lib.handleTags)
	mux.HandleFunc("/api/gap", lib.handleGap)
	mux.HandleFunc("/api/peek", lib.handlePeek)
	mux.HandleFunc("/api/shops", lib.handleShops)
	mux.HandleFunc("/api/download-check", lib.handleDownloadCheck)
	mux.HandleFunc("/api/desktop-ticket", lib.handleDesktopTicket)
	mux.HandleFunc("/api/desktop-match-token", lib.handleDesktopMatchToken)
	mux.HandleFunc(desktopDLPath, lib.handleDesktopDL)
	mux.HandleFunc("/api/ping", func(w http.ResponseWriter, r *http.Request) {
		// 心跳；关页面时 POST ?bye=1，这台设备立即算离线
		if r.Method == http.MethodPost && r.URL.Query().Get("bye") == "1" {
			if c, err := r.Cookie(instanceCookieName(sessionCookie)); err == nil && lib.accounts != nil {
				lib.accounts.left(c.Value)
			}
		}
		writeJSON(w, 200, map[string]bool{"ok": true})
	})
	mux.HandleFunc("/login", func(w http.ResponseWriter, r *http.Request) { serveLogin(w, static) })
	mux.HandleFunc("/api/diag", handleDiag)
	mux.HandleFunc("/api/about/releases", handleReleaseNotes)
	mux.HandleFunc("/api/about/update", lib.handleAppUpdate)
	mux.HandleFunc("/api/about/docker-update", lib.handleDockerUpdate)
	mux.HandleFunc("/live2d/renderer-runtime.js", lib.handleLive2DRenderer)
	mux.HandleFunc("/api/live2d/core", lib.handleInstallLive2DCore)
	mux.HandleFunc("/api/about/support", lib.handleSupportInfo)
	mux.HandleFunc("/docs/qq-robot.md", helpDocHandler("qq-robot.md", "QQ 机器人接入"))
	mux.HandleFunc("/docs/robot-integrations.md", helpDocHandler("robot-integrations.md", "机器人接入指南"))
	mux.HandleFunc("/docs/bot-api.md", helpDocHandler("bot-api.md", "机器人 HTTP API"))
	mux.HandleFunc("/docs/usage-notice.md", helpDocHandler("usage-notice.md", "使用边界与免责声明"))
	mux.HandleFunc("/diag", handleDiagPage)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" || r.URL.Path == "/index.html" {
			diagRecord(r) // 诊断页（/diag）用：记下最近几次打开主页的请求，值打码
			serveIndex(w, static)
			return
		}
		// 页面本身不缓存（升级应用后飞牛小窗立即用上新界面）；样式、脚本带内容指纹，可以长期缓存（staticcache.go）
		w.Header().Set("Cache-Control", staticCacheControl(static, r))
		files.ServeHTTP(w, r)
	})
	if lib.accounts == nil {
		return securityHeaders(mux)
	}
	return lib.youtubeHandler(securityHeaders(lib.support.observe(mux, lib.authMiddleware(mux))))
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			lastSeen.Store(time.Now().Unix())
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	if status >= 400 {
		classifySupportResponse(w, value)
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func (lib *library) handleState(w http.ResponseWriter, r *http.Request) {
	lib.mu.RLock()
	defer lib.mu.RUnlock()
	w.Header().Set("Cache-Control", "private, no-store")
	revision := fmt.Sprintf("%x-%x-%x", catalogEpoch, lib.catalogRevision.Load(), lib.previewWriteRevision)
	if r.URL.Query().Get("since") == revision && !lib.scanning && !lib.settling && !lib.rescanWait && !lib.analysisRunning && !lib.boothRunning {
		writeJSON(w, 200, map[string]bool{"unchanged": true})
		return
	}
	vis := lib.visibilityFor(r)
	if v := vis; v != nil && v.guest {
		state := lib.guestState(v)
		state["revision"] = revision
		writeJSON(w, 200, state)
		return
	}
	state := map[string]any{
		"revision": revision,
		"version":     version,
		"roots":       lib.rootPaths(),
		"scanning":    lib.scanning,
		"settling":    lib.settling,
		"pending":     lib.rescanWait,
		"round":       lib.scanRound,
		"walked":      lib.walked,
		"error":       lib.scanErr,
		"ready":       lib.index != nil,
		"allowDelete": lib.settings.AllowDelete,
		"noticeAt":    lib.noticeLatest(),
	}
	if lib.index != nil {
		count := 0
		var totalSize int64
		for _, item := range lib.index.Items {
			if vis.allows(lib, item) {
				count++
				totalSize += item.Size
			}
		}
		state["count"] = count
		state["totalSize"] = totalSize
		state["scanTime"] = lib.index.ScanTime
		state["took"] = lib.index.Took
		state["errors"] = lib.index.Errors
		state["analysis"] = lib.analysisState()
		state["fresh"] = lib.freshState()
		state["dupGroups"] = lib.dupGroupCount()
		state["mergeGroups"] = lib.mergeGroupCount()
		state["suggestStats"] = lib.suggestStats
		state["problems"] = lib.problemCount()
		state["updatedCount"] = len(lib.updates)
		state["goneCount"] = len(lib.gone)
		state["noBoothCount"] = lib.noBoothCount()
		state["noSourceCount"] = lib.noSourceCount()
		state["renameCount"] = lib.renameCount()
		state["strayCount"] = lib.strayCount()
		state["tempFiles"] = len(lib.index.TempFiles)
	}
	if lib.scanning || lib.settling {
		state["elapsed"] = time.Since(lib.scanStarted).Seconds()
		state["freshCount"] = len(lib.fresh)
		if lib.settling {
			state["settleIn"] = max(0, time.Until(lib.settleUntil).Seconds())
		}
	}
	if lib.lastScan != nil {
		state["lastScan"] = lib.lastScan
	}
	if vis != nil && vis.streamer {
		delete(state, "error")
		delete(state, "errors")
		if analysis, ok := state["analysis"].(map[string]any); ok {
			if booth, ok := analysis["booth"].(map[string]any); ok {
				delete(booth, "error")
				delete(booth, "noteError")
			}
		}
	}
	writeJSON(w, 200, state)
}

func (lib *library) handleTree(w http.ResponseWriter, r *http.Request) {
	lib.mu.RLock()
	defer lib.mu.RUnlock()
	if lib.tree == nil {
		if r.URL.Query().Get("destinations") == "1" {
			roots := buildTree(&Index{Roots: lib.rootPaths()})
			vis := lib.visibilityFor(r)
			exclude := map[string]bool{}
			for _, root := range roots.Children {
				exclude[root.Path] = vis.blockedPath(root.Path)
			}
			writeJSON(w, 200, pickerTree(roots, exclude, true))
			return
		}
		writeJSON(w, 200, &treeNode{Name: "全部素材"})
		return
	}
	if r.URL.Query().Get("streamerFolders") == "1" {
		var vis *visibility
		if a := currentUser(r); a != nil && a.Role == roleGuest {
			vis = &visibility{blocked: a.Blocked}
		}
		writeJSON(w, 200, pickerTree(lib.treeFor(vis), nil, false))
		return
	}
	if r.URL.Query().Get("destinations") == "1" {
		exclude := map[string]bool{}
		for _, p := range lib.index.ProductDirs {
			exclude[p] = true
		}
		writeJSON(w, 200, pickerTree(lib.treeFor(lib.visibilityFor(r)), exclude, true))
		return
	}
	writeJSON(w, 200, lib.treeFor(lib.visibilityFor(r)))
}

func (lib *library) handleRescan(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]string{"error": "需要 POST"})
		return
	}
	lib.mu.Lock()
	lib.fullNext = true // 手动重新扫描：完整读一遍，不用缓存
	lib.mu.Unlock()
	go lib.rescan()
	writeJSON(w, 202, map[string]bool{"ok": true})
}

type itemView struct {
	ImportCover string          `json:"importCover,omitempty"`
	Imported    *importMetadata `json:"imported,omitempty"`
	StoreCoverOff bool `json:"storeCoverOff,omitempty"`
	StoreCoverVersion int64 `json:"storeCoverVersion,omitempty"`
	*Item
	DeletableImages []string `json:"deletableImages,omitempty"`
	ConfirmableCover string `json:"confirmableCover,omitempty"`
	PreviewWriteDenied bool `json:"previewWriteDenied,omitempty"`
	PackagePreview string `json:"packagePreview,omitempty"`
	ArchiveCover   bool   `json:"archiveCover,omitempty"`
	Path      string        `json:"path"`
	Avatars   []AvatarRef   `json:"avatars,omitempty"`
	Category  string        `json:"category,omitempty"` // 素材类型：单模型下取模型里的分类文件夹，其余取顶层分类
	PluginKind string       `json:"pluginKind,omitempty"` // Unity 工程管理使用的插件分类
	Model     string        `json:"model,omitempty"`    // 单模型适配的模型名
	Display   string        `json:"display,omitempty"`  // 精简标题（与原名不同时才有）
	CustomName string       `json:"customName,omitempty"`
	Suggest   []suggestion  `json:"suggest,omitempty"`  // 整理建议
	Dup       *dupView      `json:"dup,omitempty"`
	Health    []healthIssue `json:"health,omitempty"`    // 压缩包问题
	Update    *updateRef    `json:"update,omitempty"`    // BOOTH 可能有新版本
	Gone      bool          `json:"gone,omitempty"`      // BOOTH 已下架      // 可能重复
	Bound     bool          `json:"bound,omitempty"`     // 手动绑定的 BOOTH 商品号
	Fav       bool          `json:"fav,omitempty"`       // 当前账号收藏了
	Stray     *strayView    `json:"stray,omitempty"`     // 残留图片：压缩包在别的文件夹
	Adult     bool          `json:"adult,omitempty"`     // 成人内容（卡片上标 18+）
	AdultMark string        `json:"adultMark,omitempty"` // 手动标记：adult | safe（空 = 自动判断）
	Unlocked  bool          `json:"unlocked,omitempty"`  // 没有下载权限、但念咒语解锁了这个素材
	UnlockEnd int64         `json:"unlockEnd,omitempty"` // 解锁到期时间（卡片角标显示还剩几天）
	Shop      string        `json:"shop,omitempty"`      // BOOTH 店铺名（搭配图的素材清单用）
	ShopURL   string        `json:"shopUrl,omitempty"`
	BoothName string        `json:"boothName,omitempty"` // BOOTH 商品名
	BoothDisplay string     `json:"boothDisplay,omitempty"` // 精简后的 BOOTH 商品名（与商品名不同时才有）
	BoothPurchase string    `json:"boothPurchase,omitempty"` // self | member
	SameBody  *sameBody     `json:"sameBody,omitempty"`  // 按共通素体找到的，不是正式适配（bodygroups.go）
}

type strayView struct {
	Title string `json:"title"` // 对应的压缩包素材
	Path  string `json:"path"`  // 它所在的文件夹（树路径）
}

// view 输出副本：图片、文件列表为空时给空数组（前端不必判空），也不在读锁下改动共享的 Item。
func (lib *library) view(item *Item) itemView {
	out := *item
	out.BoothImageIDs = nil
	out.Source = lib.confirmedSource(item)
	if out.Source != nil {
		out.Source.Details = nil // 列表不携带商品介绍和图集
	}
	if out.Images == nil {
		out.Images = []string{}
	}
	if out.Files == nil {
		out.Files = []FileEntry{}
	}
	view := itemView{Item: &out, Path: treePath(item.Root, item.Dir), Avatars: lib.avatarsByID[item.ID]}
	preview := lib.packagePreviewFor(item)
	view.PackagePreview, view.ArchiveCover = preview.key, preview.cover
	view.PreviewWriteDenied = lib.boothWriteIssues[boothWriteKey(boothWriteCover, item)].imagePermission || lib.boothWriteIssues[boothWriteKey(boothWriteGallery, item)].imagePermission
	view.Category, view.Model = lib.itemCategory(item)
	view.PluginKind = pluginCategoryKind(view.Category)
	view.CustomName = lib.settings.ItemNames[bindKey(item)]
	if m := lib.imported(item); !m.empty() {
		view.Shop = m.Creator
		if item.Cover == "" {
			view.ImportCover = m.Cover
		}
	}
	if clean := cleanTitle(item.Title); clean != item.Title {
		view.Display = clean
	}
	view.Suggest = lib.suggestionsFor(item)
	view.Dup = lib.dupView(item)
	view.Health = lib.health[item.ID]
	if item.Source!=nil && item.Source.Platform!="booth"{
		view.StoreCoverOff=lib.settings.NoCoverFill
		if item.Source.Details!=nil {view.StoreCoverVersion=item.Source.Details.Fetched}
	}
	view.Update = lib.updates[item.ID]
	view.Gone = lib.gone[item.ID]
	view.Bound = lib.settings.BoothBinds[bindKey(item)] != "" || lib.importBindingLocked(item)
	view.Adult = lib.isAdultLocked(item)
	view.AdultMark = lib.settings.AdultMarks[bindKey(item)]
	if info := lib.boothCache[item.Booth]; item.Booth != "" && info != nil {
		view.Shop, view.BoothName = firstNonEmpty(info.Shop, view.Shop), info.Name
		view.ShopURL = info.ShopURL
		name := strings.TrimSpace(info.Name)
		if name == item.Title {
			view.BoothDisplay = view.Display
		} else if name != "" {
			if clean := cleanTitle(name); clean != name {
				view.BoothDisplay = clean
			}
		}
	}
	if ref, ok := lib.strays[item.ID]; ok {
		if host := lib.item(ref.Partner); host != nil {
			view.Stray = &strayView{Title: host.Title, Path: treePath(host.Root, host.Dir)}
		}
	}
	return view
}

// itemCategory：「单模型适配 Single/Airi/衣服 Clothes/…」→ 类型「衣服 Clothes」、模型「Airi」；
// 直接放在模型文件夹里的是「本体」；其他素材取顶层分类（如「着色器 Shader」）。
func (lib *library) itemCategory(item *Item) (category, model string) {
	if underPath(item.Dir, "迁入素材") {
		if c := lib.imported(item).Category; c != "" {
			return c, ""
		}
	}
	if folder, rest := lib.singleFolderOf(item); folder != "" {
		model = avatarFolderName(folder)
		if rest == "" && model != "" {
			return "本体", model
		}
		return strings.SplitN(rest, "/", 2)[0], model
	}
	if item.Dir == "" {
		return "", ""
	}
	return strings.SplitN(item.Dir, "/", 2)[0], ""
}

func (lib *library) handleItems(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	dir := strings.Trim(query.Get("dir"), "/")
	terms := strings.Fields(strings.ToLower(query.Get("q")))
	kind := query.Get("kind")
	avatar := avatarFilterName(query.Get("avatar"))
	tag := foldText(query.Get("tag"))
	ctags := query["ctag"]  // 规范标签（「标签」页），可以叠加几个：都带才算
	cat := query.Get("cat") // 素材类型短名（选了模型或标签后，标签条上点「衣服」「头发」…）
	shop := query.Get("shop")
	direct := query.Get("direct") == "1" // 只看直接放在这一层、没分到子分类的素材
	family := query.Get("family") == "1" // 选了模型时带上同素体模型的素材，排在后面
	sortBy := query.Get("sort")
	offset, _ := strconv.Atoi(query.Get("offset"))
	limit, _ := strconv.Atoi(query.Get("limit"))
	if limit <= 0 || limit > 500 {
		limit = 120
	}

	me := currentUser(r)
	purchases := lib.boothPurchasesFor(me)
	lib.mu.RLock()
	defer lib.mu.RUnlock()
	result := map[string]any{"total": 0, "items": []itemView{}, "subdirs": []*treeNode{}}
	if lib.index == nil {
		writeJSON(w, 200, result)
		return
	}
	mine, favs := lib.myAvatars(r), favSet(r) // 当前账号的「我的模型」和收藏
	vis := lib.visibilityFor(r) // 访客：成人内容和屏蔽的分类不出现
	visibleTree := lib.treeFor(vis)
	var ctagSet map[string]bool
	if len(ctags) > 0 {
		ctagSet = lib.canonSet(ctags)
	}
	var matched []*Item
	peers := lib.bodyPeers[avatar]
	sameBodies := map[string]*sameBody{}
	sameCount := 0
	// 选了标签或模型时，第一页带上标签条用的统计；类型按没筛类型前的算（选了「衣服」还能看到别的类型）
	wantFacets := (len(ctags) > 0 || avatar != "" || cat != "") && offset == 0
	var pool []*Item
	for _, item := range lib.index.Items {
		if vis != nil && !vis.allows(lib, item) {
			continue
		}
		if dir != "" {
			p := treePath(item.Root, item.Dir)
			if p != dir && (direct || !strings.HasPrefix(p, dir+"/")) {
				continue
			}
		}
		imageOnly := item.Kind == "image" || item.Kind == "pack"
		if kind == "archive" && imageOnly || kind == "image" && !imageOnly || kind == "nocover" && (item.Cover != "" || lib.packagePreviewFor(item).key != "") || kind == "dup" && (lib.dups[item.ID] == nil || lib.dups[item.ID].Kind == "merge" || lib.keptDups[item.ID]) ||
			kind == "merge" && (lib.dups[item.ID] == nil || lib.dups[item.ID].Kind != "merge") ||
			kind == "problem" && !lib.hasProblem(item.ID) || kind == "updated" && lib.updates[item.ID] == nil ||
			kind == "gone" && !lib.gone[item.ID] || kind == "nobooth" && !needsBooth(item) || kind == "nosource" && item.NoSource == "" || kind == "rename" && len(item.Renames) == 0 ||
			kind == "stray" && lib.strays[item.ID].Partner == "" ||
			kind == "fav" && !favs[bindKey(item)] {
			continue
		}
		if tag != "" && !hasTag(lib.productTagInfo(item), tag) {
			continue
		}
		if ctagSet != nil && !ctagSet[item.ID] {
			continue
		}
		if shop != "" {
			if info := lib.productTagInfo(item); info == nil || info.Shop != shop {
				continue
			}
		}
		var same *sameBody
		if avatar == "@mine" {
			if !hasAnyAvatar(lib.avatarsByID[item.ID], mine) {
				continue
			}
		} else if avatar != "" && !hasAvatar(lib.avatarsByID[item.ID], avatar) {
			if same = lib.sameBodyOf(item, peers); same == nil {
				continue
			}
		}
		if len(terms) > 0 {
			// 素材名、所在文件夹、Booth 商品号，以及补到的 BOOTH 资料里的店铺名和商品名
			// 还有标签：中文标签名（「猫耳」「双马尾」）和 BOOTH 原始标签
			text := item.Title + " " + item.Dir + " " + item.Booth + " " + lib.settings.ItemNames[bindKey(item)]
			if source := lib.confirmedSource(item); source != nil {
				text += " " + source.Name + " " + source.Shop + " " + source.Platform + " " + source.URL
			}
			if info := lib.boothCache[item.Booth]; info != nil {
				text += " " + info.Shop + " " + info.Name
			}
			if m := lib.imported(item); !m.empty() {
				text += " " + m.Creator + " " + m.Category
				if isAdmin(r) && (vis == nil || !vis.streamer) {
					text += " " + m.Note
				}
			}
			haystack := strings.ToLower(text) + " " + lib.itemTagText[item.ID]
			ok := true
			for _, t := range terms {
				if !strings.Contains(haystack, t) {
					ok = false
					break
				}
			}
			if !ok {
				continue
			}
		}
		if same != nil {
			sameCount++ // 没勾的时候也要告诉页面有几件
			if !family {
				continue
			}
			sameBodies[item.ID] = same
		}
		if wantFacets {
			pool = append(pool, item)
		}
		if cat != "" && lib.catOf(item) != cat {
			continue
		}
		matched = append(matched, item)
	}
	switch sortBy {
	case "matched": // 最近匹配：最近匹配到 Booth 商品号 / 商品来源的在前
		lib.sortByMatched(matched)
	case "random":
		shuffleBySeed(matched, query.Get("seed"))
	case "name":
		sort.SliceStable(matched, func(i, j int) bool {
			return naturalLess(lib.itemSortName(matched[i]), lib.itemSortName(matched[j]))
		})
	case "size":
		sort.SliceStable(matched, func(i, j int) bool { return matched[i].Size > matched[j].Size })
	case "old":
		sort.SliceStable(matched, func(i, j int) bool {
			if matched[i].Added != matched[j].Added {
				return matched[i].Added < matched[j].Added
			}
			return matched[i].MTime < matched[j].MTime
		})
	}
	if kind == "dup" || kind == "merge" {
		// 同一组排在一起；组按其中最新入库的排序
		newest := map[string]int64{}
		for _, item := range matched {
			g := lib.dups[item.ID].group
			newest[g] = max(newest[g], item.Added)
		}
		sort.SliceStable(matched, func(i, j int) bool {
			gi, gj := lib.dups[matched[i].ID].group, lib.dups[matched[j].ID].group
			if gi != gj {
				if newest[gi] != newest[gj] {
					return newest[gi] > newest[gj]
				}
				return gi < gj
			}
			return false
		})
	}
	if len(sameBodies) > 0 { // 正式适配在前
		sort.SliceStable(matched, func(i, j int) bool { return sameBodies[matched[i].ID] == nil && sameBodies[matched[j].ID] != nil })
	}
	views := []itemView{}
	for i := offset; i < len(matched) && i < offset+limit; i++ {
		v := lib.view(matched[i])
		lib.filterStreamLinks(&v, vis, func(p string) bool { return findNode(visibleTree, p) != nil })
		v.Fav = favs[bindKey(matched[i])]
		v.SameBody = sameBodies[matched[i].ID]
		v.BoothPurchase = purchases.status(v.Booth)
		if v.Unlocked = !me.can(permDownload) && me.unlocked(bindKey(matched[i])); v.Unlocked {
			v.UnlockEnd = me.Unlocks[bindKey(matched[i])]
		}
		views = append(views, v)
	}
	result["total"] = len(matched)
	result["items"] = views
	result["sameBody"] = sameCount
	if wantFacets {
		selected := map[string]bool{}
		for _, k := range ctags {
			selected[k] = true
		}
		f := lib.tagFacets(matched, selected, lib.itemCanon)
		f.Types = lib.categoryCounts(pool, 10)
		result["facets"] = f
	}
	if kind == "problem" && offset == 0 && (vis == nil || !vis.guest) {
		// 未下载完的临时文件（不是素材，单独列出）
		temps := []tempFile{}
		for _, t := range lib.index.TempFiles {
			if (dir == "" || strings.HasPrefix(t.Path, dir+"/")) && vis.streamPathVisible(lib, t.Path) {
				temps = append(temps, t)
			}
		}
		result["temps"] = temps
	}
	if node := findNode(visibleTree, dir); node != nil {
		result["subdirs"] = node.Children
		result["name"] = node.Name
	}
	writeJSON(w, 200, result)
}

func hasAnyAvatar(refs []AvatarRef, names []string) bool {
	for _, n := range names {
		if hasAvatar(refs, n) {
			return true
		}
	}
	return false
}

func hasAvatar(refs []AvatarRef, name string) bool {
	for _, r := range refs {
		if r.Name == name {
			return true
		}
	}
	return false
}

func findNode(node *treeNode, p string) *treeNode {
	if node == nil {
		return nil
	}
	if p == "" {
		return node
	}
	parts := strings.Split(p, "/")
	current := node.childMap[parts[0]]
	for _, part := range parts[1:] {
		if current == nil {
			return nil
		}
		current = current.childMap[part]
	}
	return current
}

func (lib *library) handleItem(w http.ResponseWriter, r *http.Request) {
	lib.mu.RLock()
	item := lib.item(r.URL.Query().Get("id"))
	var nasPath string
	if item != nil && item.Root < len(lib.rootPaths()) {
		nasPath = displayPath(lib.rootPaths()[item.Root], item.Base)
	}
	vis := lib.visibilityFor(r)
	if !vis.allows(lib, item) {
		item = nil
	}
	if item != nil && r.URL.Query().Get("preview") == "1" {
		preview := map[string]string{"title": firstNonEmpty(lib.settings.ItemNames[bindKey(item)], item.Title), "cover": item.Cover, "id": item.ID}
		lib.mu.RUnlock()
		writeJSON(w, 200, preview)
		return
	}
	lib.mu.RUnlock()
	if item == nil {
		writeJSON(w, 404, map[string]string{"error": "素材不存在，可能已被移动，请刷新"})
		return
	}
	// 说明文件里的商品介绍优先；没有时用 BOOTH 补充的介绍（必要时现在抓取一次）。
	passive := r.URL.Query().Get("passive") == "1"
	if !passive && item.Cover == "" && item.Booth != "" {
		lib.ensureBoothIntro(item.Booth) // 先确保有商品资料（含图片地址），再补图
		lib.ensureCover(item)
	}
	galleryPending := false
	if !passive && item.Booth != "" && lib.galleryEnabled() && !lib.scanBusy() {
		lib.mu.RLock()
		galleryPending = !lib.galleryTried[galleryKey(item)] && lib.galleryNeededLocked(item)
		lib.mu.RUnlock()
		if galleryPending {
			go lib.fillGallery(item)
		}
	}
	extras := collectExtras(nasPath, item.Notes, item.Booth)
	if len(extras.Intros) == 0 && item.Booth != "" {
		if !passive {
			lib.ensureBoothIntro(item.Booth)
		}
		if text := lib.readBoothIntro(item.Booth); text != "" {
			extras.Intros = append(extras.Intros, introBlock{Source: "booth", URL: "https://booth.pm/ja/items/" + item.Booth, Text: text})
		}
	}
	purchases := lib.boothPurchasesFor(currentUser(r))
	lib.mu.RLock()
	if !vis.allows(lib, lib.item(item.ID)) {
		lib.mu.RUnlock()
		writeJSON(w, 404, map[string]string{"error": "素材不可见"})
		return
	}
	view := lib.view(item)
	pathVisible := func(p string) bool { return lib.detailPathVisible(vis, p) }
	if vis != nil && vis.streamer {
		vis.memo = make(map[*Item]bool)
		lib.filterStreamLinks(&view, vis, pathVisible)
	}
	if lib.canDelete(r) {
		view.DeletableImages = deletablePreviews(item)
		view.ConfirmableCover = confirmablePreviewCover(item)
	}
	view.BoothPurchase = purchases.status(view.Booth)
	view.Fav = favSet(r)[bindKey(item)]
	if a := currentUser(r); a != nil && !a.can(permDownload) {
		if view.Unlocked = a.unlocked(bindKey(item)); view.Unlocked {
			view.UnlockEnd = a.Unlocks[bindKey(item)]
		}
	}
	var shop map[string]any
	tagCards := []tagCard{}
	shopViews, shopTotal := []itemView{}, 0
	if info := lib.boothCache[item.Booth]; info != nil {
		if vis == nil || !vis.guest {
			tagCards = lib.tagCards(item, info.Tags, vis)
		}
		if info.Shop != "" {
			shopViews, shopTotal = lib.shopOthers(item, info.Shop, vis)
		}
		shop = map[string]any{"status": info.Status, "name": info.Name, "shop": info.Shop, "shopUrl": info.ShopURL, "price": info.Price,
			"published": info.Published, "category": info.Category, "tags": info.Tags, "options": info.Options, "adult": info.Adult}
	}
	var offline archiveTarget
	if vis == nil || !vis.guest {
		view.Source = lib.confirmedSource(item)
		if currentUser(r).can(permBooth) {
			offline, _ = lib.archiveTargetLocked(item)
		}
		if c := view.Source; c != nil && c.Details != nil && item.Booth == "" {
			if len(extras.Intros) == 0 && c.Details.Desc != "" {
				extras.Intros = append(extras.Intros, introBlock{Source: c.Platform, URL: c.URL, Text: c.Details.Desc})
			}
			tagCards = lib.tagCards(item, c.Details.Tags, vis)
			if c.Shop != "" {
				shopViews, shopTotal = lib.shopOthers(item, c.Shop, vis)
			}
		}
	}
	boothEnabled := lib.settings.BoothEnabled
	if m := lib.imported(item); !m.empty() && (vis == nil || !vis.guest && !vis.streamer) {
		if !isAdmin(r) {
			m.Note = ""
		}
		view.Imported = &m
		if info := lib.productTagInfo(item); info != nil {
			tagCards = lib.tagCards(item, info.Tags, vis)
			if info.Shop != "" {
				shopViews, shopTotal = lib.shopOthers(item, info.Shop, vis)
			}
		}
	}
	dupViews := []itemView{}
	if d := lib.dups[item.ID]; d != nil && !lib.keptDups[item.ID] {
		for _, id := range lib.dupMembers[d.group] {
			if other := lib.item(id); other != nil && id != item.ID && vis.allows(lib, other) {
				otherView := lib.view(other)
				lib.filterStreamLinks(&otherView, vis, pathVisible)
				dupViews = append(dupViews, otherView)
			}
		}
	}
	// 手动纠正：这个素材自己的文件夹、所在分类文件夹当前的指定方式
	modes := map[string]string{
		"base":     lib.settings.FolderModes[treePath(item.Root, item.Base)],
		"dir":      lib.settings.FolderModes[treePath(item.Root, item.Dir)],
		"basePath": treePath(item.Root, item.Base),
		"dirPath":  treePath(item.Root, item.Dir),
	}
	if vis != nil && vis.guest {
		nasPath, modes = "", map[string]string{}
	}
	for i := range shopViews {
		lib.filterStreamLinks(&shopViews[i], vis, pathVisible)
	}
	lib.mu.RUnlock()
	if modes["base"] == "item" && (isAdmin(r) || lib.accounts == nil) {
		if exists(filepath.Join(nasPath, folderNoteBackup)) {
			modes["notes"] = "restore"
		} else if names := folderNoteNames(view.Item); len(names) > 1 || len(names) == 1 && names[0] != folderNote {
			modes["notes"] = "merge"
		}
	}
	var saved any
	if offline.folder != "" && offline.checkBase() == nil {
		if m, err := readProductManifest(offline.dir()); err == nil && m.Source == offline.source.ID && m.NoteHash != "" && exists(filepath.Join(offline.dir(), archiveNote)) {
			saved = map[string]any{"version": m.NoteHash, "path": offline.folder + "/" + archiveNote, "images": len(m.Files), "total": len(productImageURLs(offline.source))}
		}
	}
	writeJSON(w, 200, map[string]any{"item": view, "productArchive": saved, "nasPath": filepath.ToSlash(nasPath), "intros": extras.Intros,
		"passwords": extras.Passwords, "booth": shop, "boothEnabled": boothEnabled, "folderModes": modes, "galleryPending": galleryPending, "dups": dupViews,
		"tagCards": tagCards, "shopItems": shopViews, "shopTotal": shopTotal})
}

// resolveFileFor：同 resolveFile，访客还要能看到这个素材（缩略图、原文件、下载检查都走这里）。
func (lib *library) resolveFileFor(r *http.Request, id, name string) (string, *Item, bool) {
	file, item, ok := lib.resolveFile(id, name)
	if !ok {
		return "", nil, false
	}
	if v := lib.visibilityFor(r); v != nil {
		lib.mu.RLock()
		allowed := v.allows(lib, item)
		lib.mu.RUnlock()
		if !allowed {
			return "", nil, false
		}
	}
	return file, item, true
}

// resolveFile 只允许访问索引里登记过的文件名，避免任意路径读取。
func (lib *library) resolveFile(id, name string) (string, *Item, bool) {
	lib.mu.RLock()
	defer lib.mu.RUnlock()
	item := lib.item(id)
	// 解压文件夹 / 图片包里的文件带子路径（Texture/x.png）；只接受索引登记过的相对路径，不许 .. 或绝对路径。
	if item == nil || item.Root >= len(lib.rootPaths()) || name == "" || strings.Contains(name, "\\") || strings.HasPrefix(name, "/") {
		return "", nil, false
	}
	for _, part := range strings.Split(name, "/") {
		if part == "" || part == "." || part == ".." {
			return "", nil, false
		}
	}
	allowed := false
	for _, n := range item.Images {
		allowed = allowed || n == name
	}
	for _, f := range item.Files {
		allowed = allowed || f.Name == name
	}
	for _, n := range item.Notes {
		allowed = allowed || n == name
	}
	for _, n := range item.Documents {
		allowed = allowed || n == name
	}
	if !allowed {
		return "", nil, false
	}
	return filepath.Join(displayPath(lib.rootPaths()[item.Root], item.Base), filepath.FromSlash(name)), item, true
}

func (lib *library) handleRaw(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	name := query.Get("n")
	ext := strings.ToLower(path.Ext(name))
	view := query.Get("view") == "1" && query.Get("dl") != "1"
	if view && r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if view && !isPreviewDocument(ext) {
		http.NotFound(w, r)
		return
	}
	file, item, ok := lib.resolveFileFor(r, query.Get("id"), name)
	if !ok {
		http.NotFound(w, r)
		return
	}
	if a := currentUser(r); a != nil {
		lib.mu.RLock()
		allowed := canDownloadItem(a, item)
		lib.mu.RUnlock()
		if !allowed {
			http.Error(w, errNoDownload.Error(), http.StatusForbidden)
			return
		}
	}
	var handle *os.File
	var err error
	if isPreviewDocument(ext) {
		handle, err = openPreviewDocument(lib.rootPaths()[item.Root], file)
	} else {
		handle, err = os.Open(file)
	}
	if err != nil {
		http.Error(w, "文件无法读取，可能已被移动", 404)
		return
	}
	defer handle.Close()
	info, err := handle.Stat()
	if err != nil || !info.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	if view {
		servePreviewDocument(w, r, handle, info, ext)
		return
	}
	disposition := "inline"
	if query.Get("dl") == "1" || archiveExts[ext] || ext == ".pdf" || item.isDownloadImage(name) {
		disposition = "attachment"
		if a := currentUser(r); a != nil {
			// 每日下载限量：只在开始一个新文件前检查，已经开始的（续传）照常下完
			if q, err := lib.accounts.startDownload(a.Name, downloadKey(file), info.Size()); err != nil {
				lib.activity.download(a.Name, "quota\x00"+file, "下载额度已用完，没能下载「"+item.Title+"」的 "+path.Base(name))
				refuseQuota(w, q)
				return
			}
			lib.activity.download(a.Name, file, "下载「"+item.Title+"」的 "+path.Base(name)+"（"+formatBytes(info.Size())+"）")
		}
	}
	if ct := mime.TypeByExtension(ext); ct != "" && !archiveExts[ext] {
		if strings.HasPrefix(ct, "text/") {
			ct = "text/plain; charset=utf-8"
		}
		w.Header().Set("Content-Type", ct)
	} else {
		w.Header().Set("Content-Type", "application/octet-stream")
	}
	w.Header().Set("Content-Disposition", disposition+"; filename*=UTF-8''"+url.PathEscape(path.Base(name)))
	w.Header().Set("Cache-Control", "private, max-age=3600")
	if disposition == "attachment" {
		lib.downloadPriority.serve(w, r, info.ModTime(), handle)
		return
	}
	http.ServeContent(w, r, "", info.ModTime(), handle)
}
