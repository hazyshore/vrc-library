package main

// VRC 素材库桌面版（Wails v2 + 系统自带的 WebView2）。打开时先显示起始页（home.html），两种用法：
//   - 连接服务器：填 NAS 上素材库的地址，窗口直接打开那边的页面；
//   - 本地素材库：选电脑上放素材的文件夹，桌面程序在后台起一个只给本机用的素材库（local.go），窗口打开它。
// 记住上次用的方式，下次直接进去；菜单「素材库 → 切换素材库」（Ctrl+L）回到起始页。
// 两种方式都是窗口直接打开素材库的页面，不经过 Wails 转发（Wails v2 在 Windows 上会把转发的响应整个读进内存）。
// 编译：在仓库根目录运行 build-desktop.ps1，输出 build/desktop/。

import (
	"context"
	_ "embed"
	"encoding/json"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/menu"
	"github.com/wailsapp/wails/v2/pkg/menu/keys"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

var version = "dev"

//go:embed home.html
var homePage []byte

// 起始页所在的地址（Wails 在 Windows 上的固定起始地址）
const homeURL = "http://wails.localhost/"

// config：桌面版的设置（数据目录下的 desktop.json）。
type config struct {
	Mode   string `json:"mode"`   // server | local；空：还没选过
	Server string `json:"server"` // 连接的素材库地址
	Root   string `json:"root"`   // 本地素材库的文件夹
}

type desktopApp struct {
	ctx     context.Context
	dataDir string
	mu      sync.Mutex
	cfg     config
	current string // 窗口正在用的素材库地址（「在浏览器中打开」用）
	local   localServer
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
	if data, err := os.ReadFile(app.cfgPath()); err == nil {
		_ = json.Unmarshal(data, &app.cfg)
	}

	err := wails.Run(&options.App{
		Title:            "VRC 素材库",
		Width:            1440,
		Height:           900,
		MinWidth:         960,
		MinHeight:        600,
		BackgroundColour: &options.RGBA{R: 0, G: 0, B: 0, A: 0}, // 透明：露出 Mica
		AssetServer:      &assetserver.Options{Handler: app},
		Menu:             app.menu(),
		OnStartup:        func(ctx context.Context) { app.ctx = ctx },
		OnShutdown:       func(context.Context) { app.stopLocal() },
		// 再双击图标时不开第二个（两个进程会同时写本地素材库的数据），把已开的窗口提到前面
		SingleInstanceLock: &options.SingleInstanceLock{
			UniqueId: "vrc-library-desktop-6f1c2b",
			OnSecondInstanceLaunch: func(options.SecondInstanceData) {
				if app.ctx != nil {
					runtime.WindowUnminimise(app.ctx)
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

func (a *desktopApp) cfgPath() string { return filepath.Join(a.dataDir, "desktop.json") }

func (a *desktopApp) saveConfig(fn func(c *config)) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	fn(&a.cfg)
	data, _ := json.MarshalIndent(a.cfg, "", "  ")
	return os.WriteFile(a.cfgPath(), data, 0o600)
}

// menu：窗口菜单。页面跳到素材库之后，切换素材库只能靠这里。
func (a *desktopApp) menu() *menu.Menu {
	m := menu.NewMenu()
	lib := m.AddSubmenu("素材库")
	lib.AddText("切换素材库…", keys.CmdOrCtrl("l"), func(*menu.CallbackData) {
		runtime.WindowExecJS(a.ctx, "location.href = "+jsString(homeURL+"?switch=1"))
	})
	lib.AddText("刷新", keys.Key("f5"), func(*menu.CallbackData) {
		runtime.WindowExecJS(a.ctx, "location.reload()")
	})
	lib.AddText("在浏览器中打开", nil, func(*menu.CallbackData) {
		a.mu.Lock()
		current := a.current
		a.mu.Unlock()
		if current != "" {
			runtime.BrowserOpenURL(a.ctx, current)
		}
	})
	return m
}

// ServeHTTP：起始页和它用的接口（只在 wails.localhost 上；页面跳到素材库后就不经过这里了）。
//
//	GET  /            起始页
//	GET  /config      {mode, server, root, created, version}
//	POST /server      {server}：检查、保存，返回 {url}（页面先试通不通再跳过去）
//	POST /local/pick  弹系统的选文件夹窗口，返回 {root}（取消时为空）
//	POST /local       {root, admin, password}：保存并启动本地素材库，返回 {url}；第一次建库要填管理员用户名和密码
func (a *desktopApp) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		switch r.URL.Path {
		case "/":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			_, _ = w.Write(homePage)
		case "/config":
			a.mu.Lock()
			cfg := a.cfg
			a.mu.Unlock()
			writeJSON(w, 200, map[string]any{"mode": cfg.Mode, "server": cfg.Server, "root": cfg.Root, "created": a.localCreated(), "version": version})
		default:
			http.NotFound(w, r)
		}
		return
	}
	if r.Method != http.MethodPost {
		http.NotFound(w, r)
		return
	}
	var body struct{ Server, Root, Admin, Password string }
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
		if err := a.saveConfig(func(c *config) { c.Mode, c.Server = "server", server }); err != nil {
			writeJSON(w, 500, map[string]string{"error": "保存失败：" + err.Error()})
			return
		}
		a.stopLocal() // 换成连服务器：本地素材库不用了
		a.setCurrent(server)
		writeJSON(w, 200, map[string]string{"url": server})
	case "/local/pick":
		dir, err := runtime.OpenDirectoryDialog(a.ctx, runtime.OpenDialogOptions{Title: "选择素材所在的文件夹"})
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
	u.RawQuery, u.Fragment, u.User = "", "", nil
	if !strings.HasSuffix(u.Path, "/") {
		u.Path += "/"
	}
	return u.String(), ""
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func jsString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}
