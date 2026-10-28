package main

// 桌面版窗口里的快捷键：用 Windows 的低级键盘钩子（WH_KEYBOARD_LL）在按键到达页面之前截住。
// 只在桌面版窗口在前台时生效（Alt+Q 在 Unity 在前台时也生效），别的程序里照常收到这些键。
//   按住 Alt+Q：弹出工具轮盘（wheel.js，注入当前页面——NAS 上的旧版素材库也能用）；松开 Q 或 Alt：打开光标所在的那一格。
//     在 Unity 里按：先把桌面版窗口提到前面，再弹轮盘（改模时在 Unity 里改着，随手切回素材库找素材）。
//   Ctrl+L：回到起始页（以前在窗口菜单里；菜单在 Mica 窗口里显示不出来，已去掉）。
// 用钩子而不是在页面里监听按键：页面可能是 NAS 上的素材库，桌面程序没法预先往里放脚本。

import (
	_ "embed"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
	"golang.org/x/sys/windows"
)

//go:embed wheel.js
var wheelScript string

var (
	user32                  = windows.NewLazySystemDLL("user32.dll")
	procSetWindowsHookEx    = user32.NewProc("SetWindowsHookExW")
	procCallNextHookEx      = user32.NewProc("CallNextHookEx")
	procGetMessage          = user32.NewProc("GetMessageW")
	procGetForegroundWindow = user32.NewProc("GetForegroundWindow")
	procGetWindowThreadPID  = user32.NewProc("GetWindowThreadProcessId")
	procGetAsyncKeyState    = user32.NewProc("GetAsyncKeyState")
	procGetCursorPos        = user32.NewProc("GetCursorPos")
	procScreenToClient      = user32.NewProc("ScreenToClient")
	procKeybdEvent          = user32.NewProc("keybd_event")
	procEnumWindows         = user32.NewProc("EnumWindows")
	procIsWindowVisible     = user32.NewProc("IsWindowVisible")
	procGetWindow           = user32.NewProc("GetWindow")
	procSetForeground       = user32.NewProc("SetForegroundWindow")
	procGetClientRect       = user32.NewProc("GetClientRect")
)

const (
	whKeyboardLL = 13
	wmKeyDown    = 0x0100
	wmKeyUp      = 0x0101
	wmSysKeyDown = 0x0104
	wmSysKeyUp   = 0x0105
	vkControl    = 0x11
	vkMenu       = 0x12 // Alt
	vkLMenu      = 0xA4
	vkRMenu      = 0xA5
	vkQ          = 0x51
	vkL          = 0x4C
	vkMask       = 0xE8 // 没分配用途的键，用来「垫」一下 Alt（见 maskAlt）
	keyeventfUp  = 0x0002
)

type kbdHook struct {
	VKCode, ScanCode, Flags, Time uint32
	ExtraInfo                     uintptr
}

type point struct{ X, Y int32 }

var wheelOpen atomic.Bool

// startHotkeys：开一个专门的系统线程装钩子并跑消息循环（钩子回调在装它的线程上执行）。
func (a *desktopApp) startHotkeys() {
	go func() {
		runtime.LockOSThread()
		// lParam 直接声明成指针（回调参数只要和 uintptr 一样大就行），不用从 uintptr 转指针
		cb := windows.NewCallback(func(code int, wParam uintptr, k *kbdHook) uintptr {
			if code == 0 && a.handleKey(wParam, k) {
				return 1 // 截住：页面收不到这个键
			}
			r, _, _ := procCallNextHookEx.Call(0, uintptr(code), wParam, uintptr(unsafe.Pointer(k)))
			return r
		})
		hook, _, _ := procSetWindowsHookEx.Call(whKeyboardLL, cb, 0, 0)
		if hook == 0 {
			return
		}
		var msg [48]byte // MSG 结构，这里只需要让消息循环转起来
		for {
			r, _, _ := procGetMessage.Call(uintptr(unsafe.Pointer(&msg[0])), 0, 0, 0)
			if int32(r) <= 0 {
				return
			}
		}
	}()
}

// handleKey 在钩子线程上跑，要很快返回（系统等太久会跳过这个钩子）：真正的操作都丢给别的 goroutine。
// 返回 true 表示截住这个键。
func (a *desktopApp) handleKey(wParam uintptr, k *kbdHook) bool {
	if k.VKCode == vkMask || a.ctx == nil {
		return false // 自己垫的键（maskAlt）不处理；别的模拟按键（屏幕键盘、远程桌面）照常处理
	}
	down := wParam == wmKeyDown || wParam == wmSysKeyDown
	up := wParam == wmKeyUp || wParam == wmSysKeyUp
	switch {
	case k.VKCode == vkQ && down && keyHeld(vkMenu) && (wheelOpen.Load() || ourWindowInFront() || unityInFront()):
		if !wheelOpen.Swap(true) { // 按住时会连发，只在第一下弹出
			maskAlt() // 也让 Unity 那边不会因为 Alt 单按打开菜单
			fromUnity := !ourWindowInFront()
			go func() {
				if fromUnity {
					a.bringToFront()
				}
				x, y := cursorInWindow()
				wailsruntime.WindowExecJS(a.ctx, wheelScript+";window.__vrcWheel.open("+strconv.Itoa(x)+","+strconv.Itoa(y)+");")
			}()
		}
		return true
	case k.VKCode == vkQ && up && wheelOpen.Load():
		wheelOpen.Store(false)
		go wailsruntime.WindowExecJS(a.ctx, "window.__vrcWheel&&window.__vrcWheel.release();")
		return true
	case (k.VKCode == vkMenu || k.VKCode == vkLMenu || k.VKCode == vkRMenu) && up && wheelOpen.Load():
		// 先松开 Alt 也算确认。Alt 的松开不截住，不然页面会以为 Alt 一直按着
		wheelOpen.Store(false)
		go wailsruntime.WindowExecJS(a.ctx, "window.__vrcWheel&&window.__vrcWheel.release();")
	case k.VKCode == vkL && down && keyHeld(vkControl) && !keyHeld(vkMenu) && ourWindowInFront():
		go wailsruntime.WindowExecJS(a.ctx, "location.href = "+jsString(homeURL+"?switch=1"))
		return true
	}
	return false
}

func keyHeld(vk int) bool {
	r, _, _ := procGetAsyncKeyState.Call(uintptr(vk))
	return r&0x8000 != 0
}

// ourWindowInFront：前台窗口属于这个进程（WebView2 的页面画在我们的窗口里，前台的顶层窗口还是我们的）。
func ourWindowInFront() bool {
	h, _, _ := procGetForegroundWindow.Call()
	if h == 0 {
		return false
	}
	var pid uint32
	procGetWindowThreadPID.Call(h, uintptr(unsafe.Pointer(&pid)))
	return int(pid) == os.Getpid()
}

// unityInFront：前台窗口是 Unity 编辑器（进程名 Unity.exe）。
func unityInFront() bool {
	h, _, _ := procGetForegroundWindow.Call()
	if h == 0 {
		return false
	}
	var pid uint32
	procGetWindowThreadPID.Call(h, uintptr(unsafe.Pointer(&pid)))
	p, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(p)
	var buf [windows.MAX_PATH]uint16
	n := uint32(len(buf))
	if windows.QueryFullProcessImageName(p, 0, &buf[0], &n) != nil {
		return false
	}
	return strings.EqualFold(filepath.Base(windows.UTF16ToString(buf[:n])), "Unity.exe")
}

// bringToFront：把桌面版窗口提到前面（刚垫过一个按键，系统允许这个进程抢前台）。
func (a *desktopApp) bringToFront() {
	wailsruntime.WindowUnminimise(a.ctx)
	wailsruntime.WindowShow(a.ctx)
	if h := ourMainWindow(); h != 0 {
		procSetForeground.Call(h)
	}
	for i := 0; i < 20 && !ourWindowInFront(); i++ {
		time.Sleep(15 * time.Millisecond)
	}
}

// ourMainWindow：这个进程看得见的顶层窗口（没有所有者的那个）。
// 回调只建一次：windows.NewCallback 建的回调不会释放，个数有上限。
func ourMainWindow() uintptr {
	enumMu.Lock()
	defer enumMu.Unlock()
	enumFound = 0
	procEnumWindows.Call(enumCB, 0)
	return enumFound
}

var (
	enumMu    sync.Mutex
	enumFound uintptr
	enumCB    = windows.NewCallback(func(h, _ uintptr) uintptr {
		var pid uint32
		procGetWindowThreadPID.Call(h, uintptr(unsafe.Pointer(&pid)))
		visible, _, _ := procIsWindowVisible.Call(h)
		owner, _, _ := procGetWindow.Call(h, 4) // GW_OWNER
		if int(pid) == os.Getpid() && visible != 0 && owner == 0 {
			enumFound = h
			return 0
		}
		return 1
	})
)

// cursorInWindow：光标在前台窗口客户区里的位置（物理像素，页面里再除以 devicePixelRatio）。
// 光标不在窗口里（从 Unity 切过来时常见）返回 -1, -1，轮盘显示在窗口正中。
func cursorInWindow() (int, int) {
	var p point
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&p)))
	h, _, _ := procGetForegroundWindow.Call()
	procScreenToClient.Call(h, uintptr(unsafe.Pointer(&p)))
	var rc struct{ L, T, R, B int32 }
	procGetClientRect.Call(h, uintptr(unsafe.Pointer(&rc)))
	if p.X < 0 || p.Y < 0 || p.X >= rc.R || p.Y >= rc.B {
		return -1, -1
	}
	return int(p.X), int(p.Y)
}

// maskAlt：Alt 按下后、松开前「垫」一个无用的键。Windows 看到 Alt 单独按下又松开，会把键盘焦点交给窗口菜单，
// 页面就收不到键了；中间夹了别的键就不会（Q 被钩子截住了，窗口看不到它，所以要另外垫一个）。
func maskAlt() {
	procKeybdEvent.Call(vkMask, 0, 0, 0)
	procKeybdEvent.Call(vkMask, 0, keyeventfUp, 0)
}
