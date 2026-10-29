package main

// 工程瘦身（Unity 插件的 TextureCleanup*.cs、CleanupBridge.cs）。扫描、回收都由 Unity 里的插件做（要用 AssetDatabase）：
//
//	POST /api/modinfo/texture-cleanup {path}   请 Unity 打开「工程瘦身」窗口（保护目录、恢复回收记录在那里做）
//	POST /api/cleanup/scan {path}              请插件扫描，返回 {id}；结果插件写到 Library/VrcLibrary/cleanup.json
//	GET  /api/cleanup/state?path=&rows=0|1     读插件写的状态（scanning / done / error / confirming / recycling / recycled / canceled）；
//	                                           rows=0 时不带资源清单（扫描、回收进行中轮询用）
//	POST /api/cleanup/recycle {path, id, guids} 请插件回收这次扫描里选中的项：插件在 Unity 里弹确认框，用户点确定才删，
//	                                           然后照旧重新扫描、整批备份、核对引用边界。桌面版这边只发选择，不删任何文件。
// 都只接受 ALCOM / VCC 工程清单里的工程，要 Unity 开着这个工程、插件够新。
import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

var textureCleanupUnityOpen = unityHasProjectOpen

// textureCleanupMinPlugin：「工程瘦身」窗口要求的最低插件版本；cleanupBridgeMinPlugin：在桌面版里扫描、回收要的版本
// （插件改了窗口和请求格式时跟着改）。
const (
	textureCleanupMinPlugin = "0.11.0"
	cleanupBridgeMinPlugin  = "0.13.0"
)

func randomID() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// readShared：读文件时允许别人同时替换它（FILE_SHARE_DELETE）。插件写 cleanup.json 是「写临时文件再替换」，
// 用 os.ReadFile 读的那一刻插件正好替换的话 Windows 会拒绝，插件那次的结果就写不进去（实测）。
func readShared(path string) ([]byte, error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateFile(name, windows.GENERIC_READ, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(h), path)
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, 64<<20))
}

func cleanupStatePath(project string) string {
	return filepath.Join(filepath.Dir(modinfoPath(project)), "cleanup.json")
}

// cleanupCheck：工程在清单里、插件够新、Unity 开着这个工程；不满足时写好错误并返回 false。
func cleanupCheck(w http.ResponseWriter, project, minPlugin string) bool {
	if !knownProject(project) {
		writeJSON(w, 404, map[string]string{"error": "ALCOM / VCC 的工程清单里没有这个工程"})
		return false
	}
	installed := installedPluginVersion(project)
	if installed == "" || newerVersion(minPlugin, installed) {
		writeJSON(w, 409, map[string]string{"error": "请先安装或更新 Unity 插件到 " + minPlugin + " 以上", "code": "plugin"})
		return false
	}
	if !textureCleanupUnityOpen(project) {
		writeJSON(w, 409, map[string]string{"error": "请先用 Unity 打开这个工程，再打开工程瘦身", "code": "unity"})
		return false
	}
	return true
}

// writeUnityRequest：写 Library/VrcLibrary/request.json（插件每秒看一次；先写临时文件再改名，插件不会读到一半）。
func writeUnityRequest(project string, data []byte) error {
	file := filepath.Join(filepath.Dir(modinfoPath(project)), "request.json")
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return errors.New("无法创建 Unity 请求目录：" + err.Error())
	}
	if err := os.WriteFile(file+".tmp", data, 0o600); err != nil {
		return errors.New("无法写入 Unity 请求")
	}
	if err := os.Rename(file+".tmp", file); err != nil {
		_ = os.Remove(file + ".tmp")
		return errors.New("无法提交 Unity 请求")
	}
	return nil
}

func (a *desktopApp) handleTextureCleanupAPI(w http.ResponseWriter, r *http.Request) bool {
	switch r.URL.Path {
	case "/api/modinfo/texture-cleanup", "/api/cleanup/scan", "/api/cleanup/recycle", "/api/cleanup/state":
	default:
		return false
	}
	if r.URL.Path == "/api/cleanup/state" {
		if r.Method != http.MethodGet {
			writeJSON(w, 405, map[string]string{"error": "需要 GET"})
			return true
		}
		project := r.URL.Query().Get("path")
		if !knownProject(project) {
			writeJSON(w, 404, map[string]string{"error": "ALCOM / VCC 的工程清单里没有这个工程"})
			return true
		}
		data, err := readShared(cleanupStatePath(project))
		var state map[string]json.RawMessage
		if err != nil || json.Unmarshal(data, &state) != nil {
			state = map[string]json.RawMessage{}
		}
		if r.URL.Query().Get("rows") == "0" {
			delete(state, "rows")
		}
		state["unityOpen"], _ = json.Marshal(textureCleanupUnityOpen(project))
		state["plugin"], _ = json.Marshal(installedPluginVersion(project))
		state["minPlugin"], _ = json.Marshal(cleanupBridgeMinPlugin)
		writeJSON(w, 200, state)
		return true
	}
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]string{"error": "需要 POST"})
		return true
	}
	var body struct {
		Path, ID string
		GUIDs    []string
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20)).Decode(&body) != nil {
		writeJSON(w, 400, map[string]string{"error": "请求内容不对"})
		return true
	}
	switch r.URL.Path {
	case "/api/modinfo/texture-cleanup":
		if !cleanupCheck(w, body.Path, textureCleanupMinPlugin) {
			return true
		}
		if err := writeUnityRequest(body.Path, []byte(`{"action":"textureCleanup"}`)); err != nil {
			writeJSON(w, 500, map[string]string{"error": err.Error()})
			return true
		}
		focusUnity(body.Path)
		writeJSON(w, 200, map[string]bool{"ok": true})
	case "/api/cleanup/scan":
		if !cleanupCheck(w, body.Path, cleanupBridgeMinPlugin) {
			return true
		}
		id := randomID()
		data, _ := json.Marshal(map[string]string{"action": "cleanupScan", "id": id})
		if err := writeUnityRequest(body.Path, data); err != nil {
			writeJSON(w, 500, map[string]string{"error": err.Error()})
			return true
		}
		focusUnity(body.Path) // 扫描时 Unity 有进度条（工程大时要一两分钟）
		writeJSON(w, 200, map[string]string{"id": id})
	case "/api/cleanup/recycle":
		if !cleanupCheck(w, body.Path, cleanupBridgeMinPlugin) {
			return true
		}
		if body.ID == "" || len(body.GUIDs) == 0 {
			writeJSON(w, 400, map[string]string{"error": "没有选中要回收的资源"})
			return true
		}
		for _, g := range body.GUIDs {
			if len(g) != 32 || strings.Trim(g, "0123456789abcdef") != "" {
				writeJSON(w, 400, map[string]string{"error": "选择里有不认识的资源编号"})
				return true
			}
		}
		data, _ := json.Marshal(map[string]any{"action": "cleanupRecycle", "id": body.ID, "guids": body.GUIDs})
		if err := writeUnityRequest(body.Path, data); err != nil {
			writeJSON(w, 500, map[string]string{"error": err.Error()})
			return true
		}
		focusUnity(body.Path) // 确认框在 Unity 里弹出
		writeJSON(w, 200, map[string]bool{"ok": true})
	}
	return true
}

// focusUnity：把开着这个工程的 Unity 窗口提到前面（标题以「工程文件夹名 - 」开头）。用户刚在桌面版里点过按钮，系统允许切前台。
func focusUnity(project string) {
	name := filepath.Base(filepath.Clean(project))
	enumMu.Lock()
	unityTitle, unityFound = name+" - ", 0
	procEnumWindows.Call(unityCB, 0)
	h := unityFound
	enumMu.Unlock()
	if h == 0 {
		return
	}
	if iconic, _, _ := procIsIconic.Call(h); iconic != 0 {
		procShowWindow.Call(h, 9) // SW_RESTORE
	}
	procSetForeground.Call(h)
}

var (
	procGetWindowText = user32.NewProc("GetWindowTextW")
	procIsIconic      = user32.NewProc("IsIconic")
	procShowWindow    = user32.NewProc("ShowWindow")
	unityTitle        string // 受 enumMu 保护
	unityFound        uintptr
	unityCB           = windows.NewCallback(func(h, _ uintptr) uintptr {
		visible, _, _ := procIsWindowVisible.Call(h)
		owner, _, _ := procGetWindow.Call(h, 4) // GW_OWNER
		if visible == 0 || owner != 0 {
			return 1
		}
		var buf [512]uint16
		n, _, _ := procGetWindowText.Call(h, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
		title := string(utf16.Decode(buf[:n]))
		if !strings.HasPrefix(title, unityTitle) || !strings.Contains(title, "Unity") {
			return 1
		}
		var pid uint32
		procGetWindowThreadPID.Call(h, uintptr(unsafe.Pointer(&pid)))
		p, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
		if err != nil {
			return 1
		}
		defer windows.CloseHandle(p)
		var img [windows.MAX_PATH]uint16
		size := uint32(len(img))
		if windows.QueryFullProcessImageName(p, 0, &img[0], &size) == nil && strings.EqualFold(filepath.Base(windows.UTF16ToString(img[:size])), "Unity.exe") {
			unityFound = h
			return 0
		}
		return 1
	})
)
