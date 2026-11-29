package main

import "testing"

func TestLibraryConnectionRecoveryStaysOnSelectedLibrary(t *testing.T) {
	app := &desktopApp{cfg: config{Mode: "server", Server: "https://library.example:443/vrc/"}}
	const failing = "https://library.example/vrc/login?private=1#vrc-desktop&open=board"
	want := connectionIssue{
		Server: "https://library.example:443/vrc/",
		Retry:  "https://library.example:443/vrc/#vrc-desktop&open=board",
		Reason: "服务器连接已中断",
	}
	if got := app.libraryConnectionIssue(failing, want.Reason); got != want {
		t.Fatalf("连接恢复地址有误：%+v", got)
	}
	for _, source := range []string{
		"http://library.example/vrc/", "https://library.example:8443/vrc/",
		"https://another.example/vrc/", "https://library.example/another-app/", "http://wails.localhost/ai",
	} {
		if got := app.libraryConnectionIssue(source, want.Reason); got != (connectionIssue{}) {
			t.Errorf("非当前素材库不应触发恢复：%s", source)
		}
	}
}

func TestLibraryConnectionFailureStatuses(t *testing.T) {
	for _, status := range []int32{6, 7, 8, 9, 10, 11, 12, 13} {
		if connectionFailureMessage(status) == "" {
			t.Errorf("连接失败类型 %d 应打开恢复页", status)
		}
	}
	for _, status := range []int32{0, 1, 2, 3, 4, 5, 14, 17, 18} {
		if connectionFailureMessage(status) != "" {
			t.Errorf("不能覆盖 WebView2 的证书、授权或取消状态 %d", status)
		}
	}
}
