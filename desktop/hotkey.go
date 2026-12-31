package main

// 桌面版窗口里的快捷键：用 Windows 的低级键盘钩子（WH_KEYBOARD_LL）在按键到达页面之前截住。
// 只在桌面版窗口在前台时生效（工具轮盘快捷键在 Unity 在前台时也生效），别的程序里照常收到这些键。
//   按住工具轮盘快捷键（默认 Alt+Q）：弹出轮盘（wheel.js，注入当前页面）；松开组合中的任一键：打开光标所在的那一格。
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
	vkShift      = 0x10
	vkControl    = 0x11
	vkMenu       = 0x12 // Alt
	vkLWin       = 0x5B
	vkRWin       = 0x5C
	vkLShift     = 0xA0
	vkRShift     = 0xA1
	vkLControl   = 0xA2
	vkRControl   = 0xA3
	vkLMenu      = 0xA4
	vkRMenu      = 0xA5
	vkL          = 0x4C
	vkMask       = 0xE8 // 没分配用途的键，用来「垫」一下 Alt
	keyeventfUp  = 0x0002
)

type kbdHook struct {
	VKCode, ScanCode, Flags, Time uint32
	ExtraInfo                     uintptr
}

type point struct{ X, Y int32 }

type wheelGesture struct {
	shortcut *wheelShortcut
	released bool
}

func (s wheelShortcut) modifierReleased(key uint32) bool {
	switch key {
	case vkShift, vkLShift, vkRShift:
		return s.Shift
	case vkControl, vkLControl, vkRControl:
		return s.Ctrl
	case vkMenu, vkLMenu, vkRMenu:
		return s.Alt
	}
	return false
}

// 将打开和松开的操作按顺序交给 WebView。从 Unity 切回窗口时，打开可能晚于实际放键。
func (a *desktopApp) queueWheelAction(run func()) {
	previous := a.wheelAction
	done := make(chan struct{})
	a.wheelAction = done
	go func() {
		defer close(done)
		if previous != nil {
			<-previous
		}
		run()
	}()
}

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
		return false // 自己垫的键不处理；别的模拟按键（屏幕键盘、远程桌面）照常处理
	}
	down := wParam == wmKeyDown || wParam == wmSysKeyDown
	up := wParam == wmKeyUp || wParam == wmSysKeyUp
	if gesture := a.wheelGesture; gesture != nil {
		mainKey := k.VKCode == uint32(gesture.shortcut.Key[0])
		if up && !gesture.released && (mainKey || gesture.shortcut.modifierReleased(k.VKCode)) {
			gesture.released = true
			a.queueWheelAction(func() {
				wailsruntime.WindowExecJS(a.ctx, "window.__vrcWheel&&window.__vrcWheel.release();")
			})
		}
		// 主键的按下已被截住，连发和松开也截住。修饰键的松开仍交给窗口。
		if mainKey {
			if up {
				a.wheelGesture = nil
			}
			return true
		}
	}

	shortcut := a.currentWheelShortcut()
	if a.wheelGesture == nil && down && k.VKCode == uint32(shortcut.Key[0]) &&
		keyHeld(vkControl) == shortcut.Ctrl && keyHeld(vkMenu) == shortcut.Alt && keyHeld(vkShift) == shortcut.Shift &&
		!keyHeld(vkLWin) && !keyHeld(vkRWin) {
		inFront := ourWindowInFront()
		if inFront || unityInFront() {
			a.wheelGesture = &wheelGesture{shortcut: shortcut}
			if shortcut.Alt || !inFront {
				sendWheelMaskKey()
			}
			a.queueWheelAction(func() {
				if !inFront {
					a.bringToFront()
				}
				x, y := cursorInWindow()
				wailsruntime.WindowExecJS(a.ctx, a.toolScript(wheelScript)+";window.__vrcWheel.open("+strconv.Itoa(x)+","+strconv.Itoa(y)+");")
			})
			return true
		}
	}
	if k.VKCode == vkL && down && keyHeld(vkControl) && !keyHeld(vkMenu) && ourWindowInFront() {
		go a.navigateDesktop(a.ctx, homeURL+"?switch=1")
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

// 垫一个无用的键，避免 Alt 释放时把焦点交给窗口菜单，也让 Windows 允许从 Unity 提到前台。
func sendWheelMaskKey() {
	procKeybdEvent.Call(vkMask, 0, 0, 0)
	procKeybdEvent.Call(vkMask, 0, keyeventfUp, 0)
}
