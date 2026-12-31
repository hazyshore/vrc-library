package main

// VRC 素材库桌面版（Wails v2 + 系统自带的 WebView2）。打开时先显示起始页（home.html），两种用法：
//   - 连接服务器：填 NAS 上素材库的地址，窗口直接打开那边的页面；
//   - 本地素材库：选电脑上放素材的文件夹，桌面程序在后台起一个只给本机用的素材库（local.go），窗口打开它。
// 记住上次用的方式，下次直接进去；素材库顶栏的「切换」、工具轮盘或 Ctrl+L 回到起始页。
// 两种方式都是窗口直接打开素材库的页面，不经过 Wails 转发（Wails v2 在 Windows 上会把转发的响应整个读进内存）。
// 编译：在仓库根目录运行 build-desktop.ps1，输出 build/desktop/。

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"unicode/utf8"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

var version = "dev"

//go:embed home.html
var homePage []byte

//go:embed inbox.html
var inboxPage []byte

//go:embed connection.html
var connectionPage []byte

//go:embed ai.html
var aiPage []byte

//go:embed ai-drafts.js
var aiDraftScript []byte

//go:embed projects.html
var projectsPage []byte

//go:embed clipboard-prompt.js
var clipboardPromptScript []byte

// 起始页所在的地址（Wails 在 Windows 上的固定起始地址）
const homeURL = "http://wails.localhost/"

// config：桌面版的设置（数据目录下的 desktop.json）。
type config struct {
	Language languagePreference `json:"language"`
	Mode         string `json:"mode"`                  // server | local；空：还没选过
	Server       string `json:"server"`                // 连接的素材库地址
	Root         string `json:"root"`                  // 本地素材库的文件夹
	ExitOnClose  bool   `json:"exitOnClose,omitempty"` // Windows 窗口关闭时退出，默认留在托盘
	GuidePending bool   `json:"guidePending,omitempty"`

	WheelShortcut *wheelShortcut `json:"wheelShortcut,omitempty"`
	// 连过的服务器（servers.go），起始页列出来快速切换
	Servers []savedServer `json:"servers,omitempty"`

	Current *modProject `json:"current,omitempty"` // 当前改模工程（modding.go）
	// 「Unity 工程」页的排列顺序（工程路径）。只存在这里，不改 ALCOM / VCC 的工程清单
	ProjectOrder []string `json:"projectOrder,omitempty"`
	// 各素材库发的素材清单凭证（素材库地址 → 凭证，assetlist.go）
	MatchTokens map[string]*matchCred `json:"matchTokens,omitempty"`
	// AI 改模的服务商设置（aifix_provider.go），Key 是 DPAPI 加密后的
	AI map[string]*aiProviderConfig `json:"ai,omitempty"`
}

type desktopApp struct {
	inboxFrame       atomic.Bool
	inbox            downloadInbox
	stopInbox        context.CancelFunc
	ctx              context.Context
	dataDir          string
	mu               sync.Mutex
	cfg              config
	current          string // 窗口正在用的素材库地址（「在浏览器中打开」用）
	local            localServer
	aiJobs           map[string]*aiJob // AI 改模的任务，按工程
	aiPricing        aiPricingCache
	aiExchange       aiExchangeCache
	chat             companionChat // 看板娘聊天（companion.go）
	downloads        saveDownloads
	netdiskClipboard netdiskClipboard
	tray             desktopTray
	connection       desktopConnection
	wheelShortcut    atomic.Pointer[wheelShortcut]
	wheelGesture     *wheelGesture   // 只由键盘钩子线程访问
	wheelAction      <-chan struct{} // 只由键盘钩子线程访问
}

func main() {
	dataDir := os.Getenv("VRC_DESKTOP_DATA") // 测试时可以换个数据目录
	if dataDir == "" {
		base, err := os.UserConfigDir()
		if err != nil {
			log.Fatalf("找不到用户配置目录：%v", err)
		}
		dataDir = filepath.Join(base, "VRC素材库")
	}
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		log.Fatalf("无法创建数据目录：%v", err)
	}
	app := &desktopApp{dataDir: dataDir}
	app.netdiskClipboard.sequence = clipboardSequence()
	aiSkillsDir = filepath.Join(dataDir, "skills") // AI 改模的用户技能（aiskills.go）
	if data, err := os.ReadFile(app.cfgPath()); err == nil {
		_ = json.Unmarshal(data, &app.cfg)
		app.cfg.normalizeSavedServers()
	} else if os.IsNotExist(err) {
		app.cfg.GuidePending = true
	}
	if shortcut := app.cfg.WheelShortcut; shortcut != nil && shortcut.valid() {
		app.wheelShortcut.Store(shortcut)
	}

	err := wails.Run(&options.App{
		Title:            app.text("VRC 素材库"),
		Width:            1440,
		Height:           900,
		MinWidth:         960,
		MinHeight:        600,
		BackgroundColour: &options.RGBA{R: 0, G: 0, B: 0, A: 0}, // 透明：露出 Mica
		AssetServer:      &assetserver.Options{Handler: app},
		OnStartup: func(ctx context.Context) {
			app.ctx = ctx
			inboxCtx, cancel := context.WithCancel(ctx)
			app.stopInbox = cancel
			go app.startInbox(inboxCtx)
			app.installWindowsWebViewHooks(ctx)
			go app.runTray(ctx)
			app.startHotkeys()
			go app.sourcesLoop(ctx)
		},
		OnDomReady: func(ctx context.Context) {
			runtime.WindowExecJS(ctx, trayBoardScript+"(false);"+recoverLoginEntry)
		},
		OnBeforeClose: app.closeToTray,
		OnShutdown: func(context.Context) {
			if app.stopInbox != nil {
				app.stopInbox()
			}
			app.stopTray()
			app.stopLocal()
		},
		// 再双击图标时不开第二个（两个进程会同时写本地素材库的数据），把已开的窗口提到前面
		SingleInstanceLock: &options.SingleInstanceLock{
			UniqueId: instanceID(dataDir),
			OnSecondInstanceLaunch: func(options.SecondInstanceData) {
				if app.ctx != nil {
					runtime.WindowShow(app.ctx)
				}
			},
		},
		Windows: &windows.Options{
			WebviewUserDataPath:  filepath.Join(dataDir, "webview"), // 登录状态存在这里，下次打开不用再登录
			WebviewIsTransparent: true,
			WindowIsTranslucent:  true,
			BackdropType:         windows.Mica,
			Theme:                windows.SystemDefault,
		},
	})
	if err != nil {
		log.Fatal(err)
	}
}

// instanceID：同一个数据目录只开一个（换了数据目录的——测试用——各开各的，不会顶掉正在用的那个）。
func instanceID(dataDir string) string {
	id := "vrc-library-desktop-6f1c2b"
	if os.Getenv("VRC_DESKTOP_DATA") != "" {
		sum := sha256.Sum256([]byte(strings.ToLower(dataDir)))
		id += "-" + hex.EncodeToString(sum[:6])
	}
	return id
}

func (a *desktopApp) cfgPath() string { return filepath.Join(a.dataDir, "desktop.json") }

func (a *desktopApp) saveConfig(fn func(c *config)) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	fn(&a.cfg)
	return a.writeConfig(a.cfg)
}

func (a *desktopApp) writeConfig(cfg config) error {
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(a.dataDir, ".desktop-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, writeErr := tmp.Write(data)
	closeErr := tmp.Close()
	if writeErr != nil {
		return writeErr
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(tmp.Name(), a.cfgPath())
}

// ServeHTTP：起始页和它用的接口（只在 wails.localhost 上；页面跳到素材库后就不经过这里了）。
//
//	GET  /            起始页
//	GET  /projects    Unity 工程页（projects.go，只读）
//	POST /server、/server/forget、/server/name：连接服务器（记进保存的服务器）、从列表移除、改名（servers.go）
//	GET  /api/projects {projects:[{name, path, exists, unity, kind, packages, error}]}
//	/api/project、/api/project/outdated、/api/packages、/api/project/op、/api/repos/update：管理包（packages.go）
//	/api/create/options、/api/create/pick-folder、/api/create：新建工程（create.go）
//	/api/backup、/api/backup/cancel、/api/backup/status、/api/backup/reveal：备份（backup.go）
//	/api/project/open、/api/project/pick-existing、/api/project/add、/api/project/remove、/api/project/order：打开 Unity、添加 / 移除工程、排序（unity.go）
//	/api/repos、/api/repos/add、/api/repos/remove：VPM 仓库（repos.go）；/api/project/migrate、/api/project/migrate/status：迁移（migrate.go）
//	/flow、/api/mod/*：改模——从素材库导入到工程（modding.go）；/api/mod/match-token、/api/modinfo/assets*：工程素材清单（assetlist.go）
//	/api/mod/companion/*：看板娘聊天（companion.go）
//	/api/plugin、/api/plugin/install、/api/plugin/remove：我们自己的 Unity 插件（plugin.go）
//	/modinfo、/api/modinfo：改模信息（modinfo.go，读插件写的 Library/VrcLibrary/modinfo.json）
//	/ai、/api/ai/*：AI 改模 · 报错检查（aifix.go）
//	所有 POST 都要带 X-VRC-Desktop: 1
//	GET  /config      {mode, server, servers, root, created, version}
//	POST /server      {server}：检查、保存，返回 {url}（页面先试通不通再跳过去）
//	POST /local/pick  弹系统的选文件夹窗口，返回 {root}（取消时为空）
//	POST /local       {root, admin, password}：保存并启动本地素材库，返回 {url}；第一次建库要填管理员用户名和密码
func (a *desktopApp) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/local/recovery" {
		a.handleLocalRecovery(w, r)
		return
	}
	// 只向窗口内的素材库开放下方列出的桌面接口和改模接口。
	if o := r.Header.Get("Origin"); o != "" && o != strings.TrimSuffix(homeURL, "/") {
		if !corsPaths[r.URL.Path] && !strings.HasPrefix(r.URL.Path, "/api/mod/") || !a.libraryOrigins()[o] {
			writeJSON(w, 403, map[string]string{"error": "不接受这个来源的请求"})
			return
		}
		w.Header().Set("Access-Control-Allow-Origin", o)
		w.Header().Set("Vary", "Origin")
		if r.Method == http.MethodOptions {
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type, X-VRC-Desktop, X-VRC-Request")
			w.Header().Set("Access-Control-Max-Age", "600")
			w.WriteHeader(http.StatusNoContent)
			return
		}
	}
	// 改动类请求必须带 X-VRC-Desktop 头：窗口里打开的素材库页面（别的来源）想跨站提交表单过来时带不上它
	// （带自定义头要先过 CORS 预检，这里从不放行）
	if r.Method != http.MethodGet && r.Header.Get("X-VRC-Desktop") != "1" {
		writeJSON(w, 403, map[string]string{"error": "请求缺少 X-VRC-Desktop 头"})
		return
	}
	if r.URL.Path == "/api/language" {
		a.handleLanguage(w,r)
		return
	}
	if a.handleInbox(w, r) {
		return
	}
	if r.URL.Path == "/api/start-guide" {
		a.handleStartGuide(w, r)
		return
	}
	if r.URL.Path == wheelShortcutPath {
		a.handleWheelShortcut(w, r)
		return
	}
	if a.handleNetdiskClipboard(w, r) || a.handleWindowTheme(w, r) || handlePackageAPI(w, r) || handleBackupAPI(w, r) || handleRepoAPI(w, r) || handleMigrateAPI(w, r) || a.handleAssetsAPI(w, r) || a.handleModAPI(w, r) || handlePluginAPI(w, r) || a.handleAIAPI(w, r) || a.handleModinfoAPI(w, r) || a.handleTextureCleanupAPI(w, r) || a.handleCreateAPI(w, r) || a.handleUnityAPI(w, r) {
		return
	}
	if r.Method == http.MethodGet {
		switch r.URL.Path {
		case "/clipboard-prompt.js":
			w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			_, _ = w.Write(clipboardPromptScript)
		case "/ai-drafts.js":
			w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			_, _ = w.Write(aiDraftScript)
		case "/connection":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			a.writePage(w, connectionPage)
		case "/shortcuts":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			a.writePage(w, shortcutsPage)
		case "/api/connection":
			writeJSON(w, 200, a.currentConnectionIssue(r.URL.Query().Get("open") == "board"))
		case "/api/app-update":
			checkDesktopAppUpdate(w, r)
		case "/", "/projects":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			if r.URL.Path == "/projects" {
				a.writePage(w, projectsPage)
			} else {
				w.Header().Set("Content-Security-Policy", "frame-ancestors 'none'")
				a.writePage(w, homePage)
			}
		case "/api/projects":
			projects, err := listProjects(r.Context())
			if err != nil {
				writeJSON(w, 500, map[string]string{"error": err.Error()})
				return
			}
			a.mu.Lock()
			order := a.cfg.ProjectOrder
			a.mu.Unlock()
			orderProjects(projects, order)
			writeJSON(w, 200, map[string]any{"projects": projects})
		case "/config":
			a.mu.Lock()
			cfg := a.cfg
			servers := a.cfg.serverList()
			a.mu.Unlock()
			writeJSON(w, 200, map[string]any{"mode": cfg.Mode, "server": cfg.Server, "servers": servers, "root": cfg.Root, "created": a.localCreated(), "version": version, "wheelShortcut": a.currentWheelShortcut().label()})
		default:
			http.NotFound(w, r)
		}
		return
	}
	if r.Method != http.MethodPost {
		http.NotFound(w, r)
		return
	}
	if r.URL.Path == "/local/pick-additional" {
		a.pickAdditionalRoot(w, r)
		return
	}
	var body struct{ Server, Name, Root, Admin, Password string }
	if r.URL.Path != "/local/pick" {
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&body); err != nil {
			writeJSON(w, 400, map[string]string{"error": "请求内容不对"})
			return
		}
	}
	switch r.URL.Path {
	case "/server":
		server, msg := normalizeServer(body.Server)
		if msg != "" {
			writeJSON(w, 400, map[string]string{"error": msg})
			return
		}
		if err := a.saveConfig(func(c *config) { c.Mode, c.Server = "server", server; c.useServer(server) }); err != nil {
			writeJSON(w, 500, map[string]string{"error": "保存失败：" + err.Error()})
			return
		}
		a.stopLocal() // 换成连服务器：本地素材库不用了
		a.setCurrent(server)
		writeJSON(w, 200, map[string]string{"url": server})
	case "/server/forget", "/server/name": // 保存的服务器：移除、改名（servers.go）
		var found bool
		msg := ""
		err := a.saveConfig(func(c *config) {
			if r.URL.Path == "/server/forget" {
				found = c.forgetServer(body.Server)
			} else {
				found, msg = c.nameServer(body.Server, body.Name)
			}
		})
		if err != nil {
			writeJSON(w, 500, map[string]string{"error": "保存失败：" + err.Error()})
			return
		}
		if !found {
			if msg == "" {
				msg = "这个地址不在保存的列表里"
			}
			writeJSON(w, 400, map[string]string{"error": msg})
			return
		}
		a.mu.Lock()
		servers := a.cfg.serverList()
		a.mu.Unlock()
		writeJSON(w, 200, map[string]any{"servers": servers})
	case "/local/pick":
		dir, err := runtime.OpenDirectoryDialog(a.ctx, runtime.OpenDialogOptions{Title: a.text("选择素材所在的文件夹")})
		if err != nil {
			writeJSON(w, 500, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]string{"root": dir})
	case "/local":
		root, err := validRoot(body.Root)
		if err != nil {
			writeJSON(w, 400, map[string]string{"error": err.Error()})
			return
		}
		admin := strings.TrimSpace(body.Admin)
		if !a.localCreated() {
			if admin == "" || utf8.RuneCountInString(admin) > 32 || strings.ContainsAny(admin, "/\\") {
				writeJSON(w, 400, map[string]string{"error": "请填管理员用户名（1–32 个字，不能有斜杠）"})
				return
			}
			if utf8.RuneCountInString(body.Password) < 6 {
				writeJSON(w, 400, map[string]string{"error": "密码至少 6 个字"})
				return
			}
		} else {
			admin, body.Password = "", ""
		}
		if err := a.saveConfig(func(c *config) { c.Mode, c.Root = "local", root }); err != nil {
			writeJSON(w, 500, map[string]string{"error": "保存失败：" + err.Error()})
			return
		}
		u, err := a.startLocal(root, admin, body.Password)
		if err != nil {
			writeJSON(w, 500, map[string]string{"error": err.Error()})
			return
		}
		a.setCurrent(u)
		writeJSON(w, 200, map[string]string{"url": u})
	default:
		http.NotFound(w, r)
	}
}

func (a *desktopApp) handleStartGuide(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	defer a.mu.Unlock()
	switch r.Method {
	case http.MethodGet:
	case http.MethodPost:
		if a.cfg.GuidePending {
			next := a.cfg
			next.GuidePending = false
			if err := a.writeConfig(next); err != nil {
				writeJSON(w, 500, map[string]string{"error": "无法保存桌面版引导状态：" + err.Error()})
				return
			}
			a.cfg = next
		}
	default:
		writeJSON(w, 405, map[string]string{"error": "请求方式不支持"})
		return
	}
	writeJSON(w, 200, map[string]bool{"pending": a.cfg.GuidePending})
}

// corsPaths：素材库页面可访问的桌面接口（另外还有 /api/mod/ 下的全部）。
var corsPaths = map[string]bool{
	"/api/inbox-count": true, "/api/inbox-transfer": true,
	"/local/pick-additional": true,
	"/api/start-guide":       true,
	"/api/language": true,
	wheelShortcutPath:        true,
	"/api/netdisk-clipboard": true,
	"/api/create/options":    true, "/api/create/pick-folder": true, "/api/create": true,
	"/api/project/op": true, "/api/repos/add": true, "/api/backup": true, "/api/backup/status": true, "/api/plugin/install": true,
}

func (a *desktopApp) setCurrent(u string) {
	a.mu.Lock()
	a.current = u
	a.mu.Unlock()
}

// normalizeServer：补上 http://、去掉多余的部分，只留「协议://主机[:端口]/路径/」。
// 「192.168.1.10:18891」→「http://192.168.1.10:18891/」；飞牛反代的 https 地址原样保留路径。
func normalizeServer(raw string) (string, string) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", "请填写素材库的地址"
	}
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return "", "地址格式不对，例如 http://192.168.1.10:18891 或 https://你的域名/"
	}
	u.RawQuery, u.Fragment, u.RawFragment, u.User, u.ForceQuery = "", "", "", nil, false
	// 从浏览器复制的登录页和首页都指向所在的素材库。保留反代前缀及其转义。
	path := strings.TrimRight(u.EscapedPath(), "/")
	for _, suffix := range []string{"/login/index.html", "/index.html", "/login"} {
		if strings.HasSuffix(path, suffix) {
			path = strings.TrimSuffix(path, suffix)
			break
		}
	}
	u.RawPath = path + "/"
	u.Path, _ = url.PathUnescape(u.RawPath)
	return u.String(), ""
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if w.Header().Get("Cache-Control") == "" {
		w.Header().Set("Cache-Control", "no-store") // 接口都是现读的，窗口里不能拿缓存（仓库列表加完不刷新就是这个）
	}
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func jsString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}
