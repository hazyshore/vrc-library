package main

import (
	"log"
	"reflect"

	"github.com/wailsapp/go-webview2/pkg/edge"
)

// Wails v2 binds WM_SETFOCUS to Chromium.Focus, which exits the process on
// any MoveFocus error. WebView2 can reject that focus request while closing
// its file dialog. Keep forwarding focus, but handle the error here.
func installWebViewFocusHandler(window any, view *edge.Chromium) {
	// OnSetFocus and Bind are exported methods, but their types are internal to Wails.
	onFocus := reflect.ValueOf(window).MethodByName("OnSetFocus")
	if !onFocus.IsValid() {
		log.Print("无法接入 WebView2 焦点恢复")
		return
	}
	bind := onFocus.Call(nil)[0].MethodByName("Bind")
	if !bind.IsValid() {
		log.Print("无法绑定 WebView2 焦点恢复")
		return
	}
	handler := reflect.MakeFunc(bind.Type().In(0), func([]reflect.Value) []reflect.Value {
		if controller := view.GetController(); controller != nil {
			if err := controller.MoveFocus(edge.COREWEBVIEW2_MOVE_FOCUS_REASON_PROGRAMMATIC); err != nil {
				log.Printf("WebView2 恢复焦点：%v", err)
			}
		}
		return nil
	})
	bind.Call([]reflect.Value{handler})
}
