package main

import (
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// bootstrapAdmin：按飞牛「应用设置」里填的管理员（或本机预览用的 --admin 用户名:密码）创建账号或重置密码。
// 原来全局的「我的模型」转给新建的管理员。
func (lib *library) bootstrapAdmin(flagValue string) {
	name, password := os.Getenv("wizard_admin_user"), os.Getenv("wizard_admin_password")
	// 安装 / 升级 / 应用设置的回调写下的一次性文件（fnos/cmd/admin_handoff.sh）：读完立即删除，不把密码留在磁盘上
	handoff := filepath.Join(lib.dataDir, "admin-handoff")
	if data, err := os.ReadFile(handoff); err == nil {
		_ = os.Remove(handoff)
		lines := strings.SplitN(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n", 3)
		if len(lines) >= 2 && strings.TrimSpace(lines[0]) != "" && lines[1] != "" {
			name, password = lines[0], lines[1]
		}
	}
	if flagValue != "" {
		if i := strings.Index(flagValue, ":"); i > 0 {
			name, password = flagValue[:i], flagValue[i+1:]
		}
	}
	if strings.TrimSpace(name) == "" || password == "" {
		if lib.accounts.empty() {
			log.Printf("还没有管理员账号：请在飞牛「应用中心 → VRC 素材库 → 应用设置」里填写管理员用户名和密码")
		}
		return
	}
	if err := lib.saveBootstrapAdmin(name, password); err != nil {
		log.Printf("管理员账号设置失败：%v", err)
	}
}

func (lib *library) saveBootstrapAdmin(name, password string) error {
	lib.mu.RLock()
	mine := append([]string(nil), lib.settings.MyAvatars...)
	lib.mu.RUnlock()
	created, err := lib.accounts.bootstrap(name, password, mine)
	if err != nil {
		return err
	}
	if created {
		log.Printf("已按应用设置创建管理员账号 %q", strings.TrimSpace(name))
		if len(mine) > 0 {
			lib.mu.Lock()
			lib.settings.MyAvatars = nil
			lib.mu.Unlock()
			_ = lib.saveSettings()
		}
	}
	return nil
}

// 旧桌面版会在粘贴的页面地址后补斜杠。使用相对 Location，保留反代在转发时去掉的子路径。
func redirectLibraryEntry(w http.ResponseWriter, path string, signedIn bool) bool {
	var base string
	switch path {
	case "/", "/index.html":
		if signedIn {
			return false
		}
	case "/login/", "/login/index.html", "/index.html/":
		base = "../"
	case "/login/index.html/":
		base = "../../"
	default:
		return false
	}
	if !signedIn {
		base += "login"
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Location", base)
	w.WriteHeader(http.StatusFound)
	return true
}

func serveLogin(w http.ResponseWriter, static fs.FS) {
	loadAssets(static)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(loginBytes)
}
