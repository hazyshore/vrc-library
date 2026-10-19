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
.reg { height: 40px; margin-top: 10px; background: transparent; color: var(--muted); border: 1px dashed var(--line); font-weight: 600; }
.reg:hover { color: var(--accent); border-color: var(--accent); }
.tease { position: fixed; left: 50%; top: 18%; z-index: 10; padding: 12px 20px; border-radius: 14px; background: var(--card); color: var(--ink); border: 1px solid var(--line); box-shadow: 0 12px 40px rgba(0, 0, 0, .16); font-weight: 700; font-size: 16px; white-space: nowrap; pointer-events: none; transform: translate(-50%, -12px) scale(.8); opacity: 0; transition: transform .35s cubic-bezier(.2, .9, .3, 1.4), opacity .25s; }
.tease.show { transform: translate(-50%, 0) scale(1); opacity: 1; }
main.wiggle { animation: wiggle .5s cubic-bezier(.36, .07, .19, .97); }
@keyframes wiggle { 20% { transform: rotate(-2deg); } 40% { transform: rotate(2deg); } 60% { transform: rotate(-1.2deg); } 80% { transform: rotate(1deg); } }
.drool { position: fixed; z-index: 9; pointer-events: none; font-size: 22px; animation: drool 1.4s ease-in forwards; }
@keyframes drool { from { transform: translateY(0) rotate(0); opacity: 1; } to { transform: translateY(70vh) rotate(var(--r)); opacity: 0; } }
@media (prefers-reduced-motion: reduce) { main.wiggle, .drool { animation: none; } .drool { display: none; } .tease { transition: none; } }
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
    <button id="register" class="reg" type="button">注册</button>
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
// 注册：不开放，点了只是逗一下——卡片摇头、顶上弹出一句话、往下掉几个馋嘴表情
let teaseTimer = 0, teaseCount = 0;
// 前面按顺序越点越「升级」，点完一轮后从后半段随机挑
const TEASES = [
  '不给注册，纯馋人 😋',
  '真的不给注册，纯馋人 😋',
  '再点也不给，馋着吧 🤤',
  '按钮都快被你点秃了 👆',
  '这按钮只是摆设，懂？🙂',
  '口水擦擦，别滴键盘上 💧',
  '你点的不是按钮，是寂寞 🍃',
  '想进来？先找管理员递个小纸条 📝',
  '门口立个牌：内部素材，谢绝参观 🚧',
  '点再多次，服务器也不会心软的 🧊',
  '好吧，我承认你很执着 👏',
  '但执着也没用 🙃',
  '偷偷告诉你：真的没有注册功能 🤫',
  '你已经点了 {n} 次了，歇会儿吧 🍵',
  '再点我就要报告管理员了 📣',
  '……（按钮已罢工）😶',
  '馋吧，馋也是一种快乐 🤤',
  '素材在里面，你在外面 🚪',
  '隔着屏幕都听见你咽口水了 😏',
  '要不……你求求管理员？🥺',
];
$('register').addEventListener('click', () => {
  let tip = document.querySelector('.tease');
  if (!tip) { tip = document.createElement('div'); tip.className = 'tease'; tip.setAttribute('role', 'status'); document.body.appendChild(tip); }
  const half = Math.floor(TEASES.length / 2);
  const i = teaseCount < TEASES.length ? teaseCount : half + Math.floor(Math.random() * (TEASES.length - half));
  teaseCount++;
  tip.textContent = TEASES[i].replace('{n}', teaseCount);
  requestAnimationFrame(() => tip.classList.add('show'));
  clearTimeout(teaseTimer);
  teaseTimer = setTimeout(() => tip.classList.remove('show'), 2200);
  const card = document.querySelector('main');
  card.classList.remove('wiggle'); void card.offsetWidth; card.classList.add('wiggle');
  const r = $('register').getBoundingClientRect();
  for (let i = 0; i < 6; i++) {
    const d = document.createElement('span');
    d.className = 'drool';
    d.textContent = ['😋', '🤤', '💧'][i % 3];
    d.style.left = (r.left + Math.random() * r.width) + 'px';
    d.style.top = (r.top - 10) + 'px';
    d.style.setProperty('--r', (Math.random() * 120 - 60) + 'deg');
    d.style.animationDelay = (i * 0.08) + 's';
    document.body.appendChild(d);
    setTimeout(() => d.remove(), 1900);
  }
});
$('name').focus();
</script>
</body>
</html>`
