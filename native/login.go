package main

import (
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
	lib.mu.RLock()
	mine := append([]string(nil), lib.settings.MyAvatars...)
	lib.mu.RUnlock()
	created, err := lib.accounts.bootstrap(name, password, mine)
	if err != nil {
		log.Printf("管理员账号设置失败：%v", err)
		return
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
}

func (lib *library) handleLoginPage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(loginPage))
}

const loginPage = `<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1, viewport-fit=cover">
<title>登录 · VRC 素材库</title>
<script>
// 默认浅色；跟上次在素材库里选的主题一致（prefs.js 记在 vrclib.loginTheme：light / dark / system）
try { var t = localStorage.getItem('vrclib.loginTheme'); if (t === 'dark' || (t === 'system' && matchMedia('(prefers-color-scheme: dark)').matches)) document.documentElement.dataset.theme = 'dark'; } catch (e) {}
</script>
<link rel="icon" href="icon.svg" type="image/svg+xml">
<style>
:root { color-scheme: light; --bg: #f3f5f8; --card: #fff; --ink: #1d232a; --muted: #5d6874; --line: #dde2e8; --accent: #2f7de1; --accent-ink: #fff; --danger: #d64545; }
:root[data-theme="dark"] { color-scheme: dark; } :root[data-theme="dark"] { --bg: #0f1215; --card: #181d23; --ink: #e8ecf0; --muted: #9aa5b1; --line: #2a3139; --accent: #5aa0ff; --accent-ink: #0b1220; --danger: #ff7b7b; }
* { box-sizing: border-box; }
html, body { height: 100%; margin: 0; }
body { display: grid; place-items: center; padding: 16px; background: var(--bg); color: var(--ink); font: 15px/1.6 system-ui, -apple-system, "PingFang SC", "Microsoft YaHei", sans-serif; }
main { width: min(360px, 100%); background: var(--card); border: 1px solid var(--line); border-radius: 16px; padding: 28px 24px 24px; box-shadow: 0 10px 40px rgba(0, 0, 0, .08); }
.brand { display: flex; align-items: center; gap: 10px; font-weight: 700; font-size: 18px; margin-bottom: 18px; }
.brand img { width: 32px; height: 32px; border-radius: 8px; }
label { display: block; font-size: 13px; color: var(--muted); margin: 12px 0 4px; }
input { width: 100%; height: 42px; padding: 0 12px; border: 1px solid var(--line); border-radius: 10px; background: transparent; color: var(--ink); font: inherit; }
input:focus { outline: 2px solid var(--accent); outline-offset: -1px; border-color: transparent; }
button { width: 100%; height: 44px; margin-top: 20px; border: 0; border-radius: 10px; background: var(--accent); color: var(--accent-ink); font: inherit; font-weight: 700; cursor: pointer; }
button:disabled { opacity: .6; cursor: default; }
.msg { min-height: 1.6em; margin: 12px 0 0; font-size: 13.5px; color: var(--danger); }
.setup { margin: 0; font-size: 14px; color: var(--muted); }
.setup b { color: var(--ink); }
</style>
</head>
<body>
<main>
  <div class="brand"><img src="icon.svg" alt=""><span>VRC 素材库</span></div>
  <form id="form">
    <label for="name">用户名</label>
    <input id="name" name="username" autocomplete="username" autocapitalize="off" spellcheck="false" required>
    <label for="password">密码</label>
    <input id="password" name="password" type="password" autocomplete="current-password" required>
    <button id="submit" type="submit">登录</button>
    <p class="msg" id="msg" role="alert"></p>
  </form>
  <p class="setup" id="setup" hidden>还没有管理员账号。请 NAS 管理员在飞牛 <b>应用中心 → VRC 素材库 → 应用设置</b> 里填写管理员用户名和密码，保存后应用会自动重启，再回来登录。</p>
</main>
<script>
const $ = (id) => document.getElementById(id);
fetch('api/me').then((r) => r.json()).then((d) => {
  if (d.name) location.replace('./');
  else if (d.setup) { $('form').hidden = true; $('setup').hidden = false; }
}).catch(() => {});
$('form').addEventListener('submit', async (e) => {
  e.preventDefault();
  $('submit').disabled = true;
  $('msg').textContent = '';
  try {
    const r = await fetch('api/login', { method: 'POST', headers: { 'Content-Type': 'application/json', 'X-VRC-Request': '1' },
      body: JSON.stringify({ name: $('name').value, password: $('password').value }) });
    const d = await r.json().catch(() => ({}));
    if (r.ok) { location.replace('./'); return; }
    if (d.setup) { $('form').hidden = true; $('setup').hidden = false; return; }
    $('msg').textContent = d.error || ('登录失败（' + r.status + '）');
    $('password').select();
  } catch {
    $('msg').textContent = '连不上素材库，请稍后再试';
  } finally {
    $('submit').disabled = false;
  }
});
$('name').focus();
</script>
</body>
</html>`
