package main

import (
	"context"
	_ "embed"
	"fmt"
	"log"
	"runtime"
	"sync/atomic"
	"unsafe"

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
	"golang.org/x/sys/windows"
)

const (
	trayWindowClass     = "VrcLibraryTrayWindow"
	trayNotifyMessage   = 0x8000 + 41 // WM_APP + 41
	trayWMDestroy       = 0x0002
	trayWMClose         = 0x0010
	trayWMEndSession    = 0x0016
	trayWMContextMenu   = 0x007b
	trayWMLButtonUp     = 0x0202
	trayWMRButtonUp     = 0x0205
	trayNINSelect       = 0x0400
	trayNINKeySelect    = 0x0401
	trayNIMAdd          = 0
	trayNIMModify       = 1
	trayNIMDelete       = 2
	trayNIMSetFocus     = 3
	trayNIMSetVersion   = 4
	trayNotifyVersion   = 4
	trayNotifyFlags     = 0x01 | 0x02 | 0x04 | 0x80 // MESSAGE | ICON | TIP | SHOWTIP
	trayIconID          = 1
	trayMenuChecked     = 0x0008
	trayMenuSeparator   = 0x0800
	trayMenuOptions     = 0x0002 | 0x0008 | 0x0080 | 0x0100 // RIGHTBUTTON | RIGHTALIGN | NONOTIFY | RETURNCMD
	trayOpenWindow      = 1
	trayOpenProjects    = 2
	trayOpenBoard       = 3
	trayOpenAI          = 4
	trayToggleRetention = 5
	trayExit            = 6
)

var (
	trayShell                = windows.NewLazySystemDLL("shell32.dll")
	procNotifyIcon           = trayShell.NewProc("Shell_NotifyIconW")
	procNotifyIconGetRect    = trayShell.NewProc("Shell_NotifyIconGetRect")
	procRegisterTrayClass    = user32.NewProc("RegisterClassW")
	procUnregisterTrayClass  = user32.NewProc("UnregisterClassW")
	procCreateTrayWindow     = user32.NewProc("CreateWindowExW")
	procDestroyTrayWindow    = user32.NewProc("DestroyWindow")
	procTrayDefWindowProc    = user32.NewProc("DefWindowProcW")
	procRegisterTrayMessage  = user32.NewProc("RegisterWindowMessageW")
	procTrayPostMessage      = user32.NewProc("PostMessageW")
	procTrayPostQuit         = user32.NewProc("PostQuitMessage")
	procTrayTranslateMessage = user32.NewProc("TranslateMessage")
	procTrayDispatchMessage  = user32.NewProc("DispatchMessageW")
	procTrayLoadIcon         = user32.NewProc("LoadIconW")
	procCreateTrayMenu       = user32.NewProc("CreatePopupMenu")
	procAppendTrayMenu       = user32.NewProc("AppendMenuW")
	procDestroyTrayMenu      = user32.NewProc("DestroyMenu")
	procTrackTrayMenu        = user32.NewProc("TrackPopupMenu")
)

//go:embed tray-board.js
var trayBoardScript string

// The tray owns a hidden top-level window on its own Win32 message thread.
// A message-only window would miss the Explorer TaskbarCreated broadcast.
type desktopTray struct {
	window    atomic.Uintptr
	available atomic.Bool
	exiting   atomic.Bool
}

type trayWindowClassData struct {
	Style                   uint32
	WindowProc              uintptr
	ClassExtra, WindowExtra int32
	Instance, Icon, Cursor  uintptr
	Background, Menu, Name  uintptr
}

type trayWindowMessage struct {
	Window         uintptr
	Message        uint32
	WParam, LParam uintptr
	Time           uint32
	Cursor         point
	Private        uint32
}

type trayIconData struct {
	Size                uint32
	Window              uintptr
	ID, Flags, Callback uint32
	Icon                uintptr
	Tip                 [128]uint16
	State, StateMask    uint32
	Info                [256]uint16
	Version             uint32
	InfoTitle           [64]uint16
	InfoFlags           uint32
	GUID                windows.GUID
	BalloonIcon         uintptr
}

func trayIconFor(hwnd uintptr) trayIconData {
	return trayIconData{Size: uint32(unsafe.Sizeof(trayIconData{})), Window: hwnd, ID: trayIconID}
}

func (data *trayIconData) notify(action uintptr) bool {
	ok, _, _ := procNotifyIcon.Call(action, uintptr(unsafe.Pointer(data)))
	return ok != 0
}

func (a *desktopApp) retainOnClose() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return !a.cfg.ExitOnClose
}

func (a *desktopApp) notifyInbox(count int) {
	if hwnd := a.tray.window.Load(); hwnd != 0 && a.tray.available.Load() {
		data := trayIconFor(hwnd)
		data.Flags = 0x10 // NIF_INFO
		copy(data.InfoTitle[:], windows.StringToUTF16(a.text("下载待入库")))
		copy(data.Info[:], windows.StringToUTF16(fmt.Sprintf(a.text("%d 个素材已下载完成，点击选择入库位置。"), count)))
		data.notify(trayNIMModify)
	}
}

func (a *desktopApp) closeToTray(ctx context.Context) bool {
	if a.tray.exiting.Load() || !a.tray.available.Load() || !a.retainOnClose() {
		return false
	}
	wailsruntime.WindowHide(ctx)
	return true
}

func (a *desktopApp) quitFromTray(ctx context.Context) {
	if !a.tray.exiting.Swap(true) {
		wailsruntime.Quit(ctx)
	}
}

func (a *desktopApp) stopTray() {
	a.tray.exiting.Store(true)
	if hwnd := a.tray.window.Load(); hwnd != 0 {
		data := trayIconFor(hwnd)
		data.notify(trayNIMDelete)
		procTrayPostMessage.Call(hwnd, trayWMClose, 0, 0)
	}
}

func (a *desktopApp) runTray(ctx context.Context) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	var instance windows.Handle
	if err := windows.GetModuleHandleEx(windows.GET_MODULE_HANDLE_EX_FLAG_UNCHANGED_REFCOUNT, nil, &instance); err != nil {
		log.Printf("初始化托盘失败：%v", err)
		return
	}
	icon, _, _ := procTrayLoadIcon.Call(uintptr(instance), 3) // scripts/desktop_icon.py 的应用图标
	if icon == 0 {
		icon, _, _ = procTrayLoadIcon.Call(0, 32512) // IDI_APPLICATION
	}
	taskbarName, _ := windows.UTF16PtrFromString("TaskbarCreated")
	taskbarCreated, _, _ := procRegisterTrayMessage.Call(uintptr(unsafe.Pointer(taskbarName)))
	v4 := false
	register := func(hwnd uintptr) {
		if a.tray.exiting.Load() {
			return
		}
		data := trayIconFor(hwnd)
		data.Flags, data.Callback, data.Icon = trayNotifyFlags, trayNotifyMessage, icon
		copy(data.Tip[:], windows.StringToUTF16(a.text("VRC 素材库")))
		ok := data.notify(trayNIMAdd) || data.notify(trayNIMModify)
		if ok {
			data.Version = trayNotifyVersion
			v4 = data.notify(trayNIMSetVersion)
		}
		if a.tray.available.Swap(ok) && !ok {
			go wailsruntime.WindowShow(ctx)
		}
	}
	callback := windows.NewCallback(func(hwnd uintptr, message uint32, wParam, lParam uintptr) uintptr {
		if taskbarCreated != 0 && uintptr(message) == taskbarCreated {
			register(hwnd)
			return 0
		}
		switch message {
		case trayNotifyMessage:
			if a.tray.exiting.Load() {
				return 0
			}
			event := uint16(lParam)
			switch {
			case event == 0x0405: // NIN_BALLOONUSERCLICK
				go openTrayTool(ctx, "if(typeof openDownloadInboxSettings==='function'){openDownloadInboxSettings()}else{location.href='http://wails.localhost/?open=inbox'}")
			case event == trayNINSelect || event == trayNINKeySelect || event == trayWMLButtonUp:
				go wailsruntime.WindowShow(ctx)
			case event == trayWMContextMenu || !v4 && event == trayWMRButtonUp:
				a.trayMenu(ctx, hwnd)
			}
			return 0
		case trayWMEndSession:
			if wParam != 0 {
				go a.quitFromTray(ctx)
			}
		case trayWMDestroy:
			a.tray.available.Store(false)
			data := trayIconFor(hwnd)
			data.notify(trayNIMDelete)
			procTrayPostQuit.Call(0)
			return 0
		}
		result, _, _ := procTrayDefWindowProc.Call(hwnd, uintptr(message), wParam, lParam)
		return result
	})
	name, _ := windows.UTF16PtrFromString(trayWindowClass)
	class := trayWindowClassData{Instance: uintptr(instance), WindowProc: callback, Name: uintptr(unsafe.Pointer(name))}
	if registered, _, err := procRegisterTrayClass.Call(uintptr(unsafe.Pointer(&class))); registered == 0 {
		log.Printf("注册托盘窗口失败：%v", err)
		return
	}
	defer procUnregisterTrayClass.Call(uintptr(unsafe.Pointer(name)), uintptr(instance))
	hwnd, _, err := procCreateTrayWindow.Call(0, uintptr(unsafe.Pointer(name)), 0, 0, 0, 0, 0, 0, 0, 0, uintptr(instance), 0)
	if hwnd == 0 {
		log.Printf("创建托盘窗口失败：%v", err)
		return
	}
	defer procDestroyTrayWindow.Call(hwnd)
	a.tray.window.Store(hwnd)
	defer a.tray.window.Store(0)
	register(hwnd)
	if a.tray.exiting.Load() {
		return
	}

	var message trayWindowMessage
	for {
		ok, _, _ := procGetMessage.Call(uintptr(unsafe.Pointer(&message)), 0, 0, 0)
		if int32(ok) <= 0 {
			return
		}
		procTrayTranslateMessage.Call(uintptr(unsafe.Pointer(&message)))
		procTrayDispatchMessage.Call(uintptr(unsafe.Pointer(&message)))
	}
}

func trayMenuAnchor(hwnd uintptr) point {
	type iconIdentifier struct {
		Size   uint32
		Window uintptr
		ID     uint32
		GUID   windows.GUID
	}
	icon := iconIdentifier{Window: hwnd, ID: trayIconID}
	icon.Size = uint32(unsafe.Sizeof(icon))
	var rect struct{ Left, Top, Right, Bottom int32 }
	if result, _, _ := procNotifyIconGetRect.Call(uintptr(unsafe.Pointer(&icon)), uintptr(unsafe.Pointer(&rect))); int32(result) == 0 {
		return point{X: rect.Right, Y: rect.Top}
	}
	var cursor point
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&cursor)))
	return cursor
}

func (a *desktopApp) trayMenu(ctx context.Context, hwnd uintptr) {
	menu, _, _ := procCreateTrayMenu.Call()
	if menu == 0 {
		return
	}
	defer procDestroyTrayMenu.Call(menu)
	add := func(id, flags uintptr, label string) {
		text, _ := windows.UTF16PtrFromString(a.text(label))
		procAppendTrayMenu.Call(menu, flags, id, uintptr(unsafe.Pointer(text)))
	}
	keep := a.retainOnClose()
	var checked uintptr
	if keep {
		checked = trayMenuChecked
	}
	add(trayOpenWindow, 0, "打开 VRC 素材库")
	add(trayOpenProjects, 0, "Unity 工程")
	add(trayOpenBoard, 0, "搭配图")
	add(trayOpenAI, 0, "AI 改模")
	add(trayToggleRetention, checked, "关闭时留在后台")
	procAppendTrayMenu.Call(menu, trayMenuSeparator, 0, 0)
	add(trayExit, 0, "退出 VRC 素材库")
	p := trayMenuAnchor(hwnd)
	procSetForeground.Call(hwnd)
	command, _, _ := procTrackTrayMenu.Call(menu, trayMenuOptions, uintptr(p.X), uintptr(p.Y), 0, hwnd, 0)
	procTrayPostMessage.Call(hwnd, 0, 0, 0) // WM_NULL：让下一次打开菜单也能正确接管焦点
	switch command {
	case trayOpenWindow:
		go wailsruntime.WindowShow(ctx)
	case trayOpenProjects:
		go a.openTrayPage(ctx, homeURL+"projects")
	case trayOpenBoard:
		go openTrayTool(ctx, trayBoardScript+"(true)")
	case trayOpenAI:
		go a.openTrayPage(ctx, homeURL+"ai")
	case trayToggleRetention:
		if err := a.saveConfig(func(c *config) { c.ExitOnClose = keep }); err != nil {
			log.Printf("保存托盘设置失败：%v", err)
		}
		fallthrough
	case 0:
		data := trayIconFor(hwnd)
		data.notify(trayNIMSetFocus)
	case trayExit:
		go a.quitFromTray(ctx)
	}
}

func openTrayTool(ctx context.Context, script string) {
	wailsruntime.WindowUnminimise(ctx)
	wailsruntime.WindowShow(ctx)
	wailsruntime.WindowExecJS(ctx, script)
}

func (a *desktopApp) openTrayPage(ctx context.Context, target string) {
	wailsruntime.WindowUnminimise(ctx)
	wailsruntime.WindowShow(ctx)
	a.navigateDesktop(ctx, target)
}
