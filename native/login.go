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

// handleLoginWarp：登录页的星空与跃迁动画（static/js/login-warp.js）。登录前就要用，所以单独开一个不用登录的地址。
func handleLoginWarp(w http.ResponseWriter, r *http.Request) {
	data, err := staticFiles.ReadFile("static/js/login-warp.js")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(data)
}

const loginPage = `<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1, viewport-fit=cover">
<meta name="theme-color" content="#03040c">
<title>登录 · VRC 素材库</title>
<link rel="icon" href="icon.svg" type="image/svg+xml">
<style>
/* 登录页：星空背景（login-warp.js 画），飞船仪表风的登录面板；登录成功后起飞跃迁进素材库 */
:root { color-scheme: dark; --ink: #dfe9ff; --muted: #8c9ab8; --line: rgba(130, 170, 255, .28); --hud: #7cc4ff; --accent: #4fa3ff; --danger: #ff7b7b; --ok: #59d39a; --mono: "Cascadia Mono", "Consolas", "SF Mono", ui-monospace, monospace; }
* { box-sizing: border-box; }
html, body { height: 100%; margin: 0; }
body { display: grid; place-items: center; padding: 16px; overflow: hidden; background: #03040c; color: var(--ink); font: 15px/1.6 system-ui, -apple-system, "PingFang SC", "Microsoft YaHei", sans-serif; }
#space { position: fixed; inset: 0; width: 100%; height: 100%; z-index: 0; display: block; }
.warp-flash { position: fixed; inset: 0; z-index: 20; background: #eef4ff; opacity: 0; pointer-events: none; }
/* 面板：半透明深色、细线边框、四个角标 */
main { position: relative; z-index: 2; width: min(380px, 100%); padding: 22px 22px 16px; border: 1px solid var(--line); border-radius: 4px; background: rgba(6, 12, 28, .34); backdrop-filter: blur(2.5px); -webkit-backdrop-filter: blur(2.5px); /* 半透明，看得到后面待机的飞船 */ box-shadow: 0 24px 70px rgba(0, 0, 0, .55), inset 0 0 40px rgba(60, 120, 255, .07); transition: transform .55s cubic-bezier(.5, 0, .75, 0), opacity .45s; }
.corner { position: absolute; width: 14px; height: 14px; border: 2px solid var(--hud); pointer-events: none; opacity: .85; }
.corner.tl { top: -2px; left: -2px; border-right: 0; border-bottom: 0; } .corner.tr { top: -2px; right: -2px; border-left: 0; border-bottom: 0; }
.corner.bl { bottom: -2px; left: -2px; border-right: 0; border-top: 0; } .corner.br { bottom: -2px; right: -2px; border-left: 0; border-top: 0; }
.brand { display: flex; align-items: center; gap: 10px; margin-bottom: 4px; }
.brand-text { display: flex; flex-direction: column; min-width: 0; }
.brand-text b { font-size: 17px; letter-spacing: .02em; }
.brand-text small { font: 11.5px var(--mono); color: var(--hud); letter-spacing: .14em; }
.status { margin-left: auto; display: flex; align-items: center; gap: 6px; font: 11px var(--mono); color: var(--muted); letter-spacing: .1em; }
.status i { width: 7px; height: 7px; border-radius: 50%; background: var(--ok); box-shadow: 0 0 8px var(--ok); animation: pulse 2.4s ease-in-out infinite; }
@keyframes pulse { 50% { opacity: .35; } }
label { display: block; margin: 14px 0 5px; font: 11.5px var(--mono); color: var(--muted); letter-spacing: .16em; }
input { width: 100%; height: 42px; padding: 0 12px; border: 1px solid var(--line); border-radius: 3px; background: rgba(4, 8, 20, .55); color: var(--ink); font: inherit; transition: border-color .2s, box-shadow .2s; }
input:focus { outline: 0; border-color: var(--hud); box-shadow: 0 0 0 3px rgba(124, 196, 255, .15), 0 0 18px rgba(124, 196, 255, .18); }
input.bad { border-color: var(--danger); box-shadow: 0 0 0 3px rgba(255, 123, 123, .15); }
button { font: inherit; cursor: pointer; }
#submit { position: relative; width: 100%; height: 46px; margin-top: 22px; border: 1px solid rgba(140, 200, 255, .6); border-radius: 3px; background: linear-gradient(90deg, #1d5fd0, #3a8cff 55%, #57b8ff); color: #fff; font-weight: 700; letter-spacing: .12em; box-shadow: 0 0 22px rgba(79, 163, 255, .35); overflow: hidden; }
#submit::after { content: ""; position: absolute; inset: 0; background: linear-gradient(105deg, transparent 35%, rgba(255, 255, 255, .35) 50%, transparent 65%); transform: translateX(-120%); }
#submit:disabled { opacity: .7; cursor: default; }
#submit.ok { background: linear-gradient(90deg, #1e8a5c, #39c486); border-color: rgba(120, 240, 180, .6); box-shadow: 0 0 26px rgba(89, 211, 154, .45); opacity: 1; }
.reg { width: 100%; height: 38px; margin-top: 10px; border: 1px dashed var(--line); border-radius: 3px; background: transparent; color: var(--muted); font-weight: 600; letter-spacing: .08em; }
.msg { min-height: 1.6em; margin: 10px 0 0; font-size: 13.5px; color: var(--danger); }
.caps { margin: 6px 0 0; font-size: 12.5px; color: #f0b450; }
.setup { margin: 14px 0 4px; font-size: 14px; color: var(--muted); }
.setup b { color: var(--ink); }
.foot { display: flex; justify-content: space-between; gap: 8px; margin-top: 14px; padding-top: 10px; border-top: 1px solid rgba(130, 170, 255, .14); font: 11px var(--mono); color: var(--muted); letter-spacing: .08em; }
.foot b { color: var(--hud); font-weight: 400; }
/* 音效开关、飞行仪表文字、跳过提示 */
.sound { position: fixed; top: 14px; right: 14px; z-index: 5; padding: 6px 10px; border: 1px solid var(--line); border-radius: 3px; background: rgba(6, 12, 28, .5); color: var(--muted); font: 12px var(--mono); letter-spacing: .08em; }
.sound[aria-pressed="true"] { color: var(--hud); border-color: var(--hud); }
.desk-switch { right: auto; left: 14px; text-decoration: none; }
.flight-hud, .skip-hint { position: fixed; left: 50%; z-index: 6; margin: 0; transform: translateX(-50%); font-family: var(--mono); letter-spacing: .2em; white-space: nowrap; opacity: 0; transition: opacity .4s; pointer-events: none; }
.flight-hud { top: 9%; font-size: 14px; color: var(--hud); text-shadow: 0 0 12px rgba(124, 196, 255, .8); }
.skip-hint { bottom: 22px; font-size: 11.5px; color: var(--muted); }
body.launching main { transform: scale(.88) translateY(14px); opacity: 0; pointer-events: none; }
body.launching .flight-hud, body.launching .skip-hint { opacity: 1; transition-delay: .3s; }
body.launching .sound { opacity: .4; }
/* 注册：不开放，点了只是逗一下 */
.tease { position: fixed; left: 50%; top: 16%; z-index: 10; padding: 12px 20px; border: 1px solid var(--line); border-radius: 4px; background: rgba(6, 12, 28, .85); color: var(--ink); box-shadow: 0 12px 40px rgba(0, 0, 0, .4); font-weight: 700; font-size: 16px; white-space: nowrap; pointer-events: none; transform: translate(-50%, -12px) scale(.8); opacity: 0; transition: transform .35s cubic-bezier(.2, .9, .3, 1.4), opacity .25s; }
.tease.show { transform: translate(-50%, 0) scale(1); opacity: 1; }
main.wiggle { animation: wiggle .5s cubic-bezier(.36, .07, .19, .97); }
@keyframes wiggle { 20% { transform: rotate(-2deg); } 40% { transform: rotate(2deg); } 60% { transform: rotate(-1.2deg); } 80% { transform: rotate(1deg); } }
.drool { position: fixed; z-index: 9; pointer-events: none; font-size: 22px; animation: drool 1.4s ease-in forwards; }
@keyframes drool { from { transform: translateY(0) rotate(0); opacity: 1; } to { transform: translateY(70vh) rotate(var(--r)); opacity: 0; } }
/* 密码错：面板左右抖一下 */
main.shake { animation: shake .45s cubic-bezier(.36, .07, .19, .97); }
@keyframes shake { 15%, 75% { transform: translateX(-8px); } 30%, 90% { transform: translateX(8px); } 45% { transform: translateX(-5px); } 60% { transform: translateX(5px); } }
/* 吉祥物：输用户名时眼睛跟着光标看，输密码时捂眼睛 */
.mascot { width: 36px; height: 36px; flex: none; overflow: visible; filter: drop-shadow(0 0 10px rgba(252, 77, 80, .35)); }
.mascot .eyes { transform: translate(var(--lx, 0px), var(--ly, 0px)); transition: transform .25s ease-out; }
.mascot .pupil { transform-box: fill-box; transform-origin: center; animation: blink 4.6s infinite; }
@keyframes blink { 0%, 94%, 100% { transform: scaleY(1); } 97% { transform: scaleY(.1); } }
.mascot .hands { transform: translateY(40px); transition: transform .38s cubic-bezier(.3, 1.4, .5, 1); }
.mascot.cover .hands { transform: translateY(0); }
.mascot.happy .pupil { animation: none; transform: scaleY(.45) translateY(-2px); }
@media (hover: hover) {
  #submit:hover:not(:disabled)::after { transform: translateX(120%); transition: transform .7s ease; }
  #submit:hover:not(:disabled) { box-shadow: 0 0 32px rgba(79, 163, 255, .55); }
  .reg:hover, .sound:hover, .desk-switch:hover { color: var(--hud); border-color: var(--hud); }
}
@media (max-width: 420px) { main { padding: 20px 16px 14px; } .status { display: none; } }
@media (prefers-reduced-motion: reduce) {
  main.wiggle, main.shake, .drool, .status i, .mascot .pupil { animation: none; } .drool { display: none; }
  .tease, main, .mascot .hands, .mascot .eyes, input { transition: none; }
}
</style>
</head>
<body>
<canvas id="space" aria-hidden="true"></canvas>
<div class="warp-flash" id="warpFlash" aria-hidden="true"></div>
<a class="sound desk-switch" id="deskSwitch" href="http://wails.localhost/?switch=1" title="回到桌面版的起始页，换一个素材库（Ctrl+L）" hidden>切换素材库</a>
<button class="sound" id="soundBtn" type="button" aria-pressed="false" title="起飞时的引擎和跃迁音效（只在这台设备上记住）">音效 关</button>
<main>
  <span class="corner tl"></span><span class="corner tr"></span><span class="corner bl"></span><span class="corner br"></span>
  <div class="brand"><svg class="mascot" id="mascot" viewBox="0 0 64 64" aria-hidden="true">
    <defs><clipPath id="mclip"><rect width="64" height="64" rx="15"/></clipPath></defs>
    <g clip-path="url(#mclip)">
      <rect width="64" height="64" rx="15" fill="#fc4d50"/>
      <path d="M24 22v-3a8 8 0 0 1 16 0v3" fill="none" stroke="#fff" stroke-width="3.5" stroke-linecap="round"/>
      <rect x="14" y="22" width="36" height="30" rx="5" fill="#fff"/>
      <path d="m19 47 9-11 6 7 4-5 7 9z" fill="#fc4d50"/>
      <g class="eyes"><ellipse class="pupil" cx="26" cy="30" rx="2.6" ry="3" fill="#1d232a"/><ellipse class="pupil" cx="38" cy="30" rx="2.6" ry="3" fill="#1d232a"/></g>
      <g class="hands" fill="#ffd2a6" stroke="#e39a66" stroke-width="1.4"><ellipse cx="25" cy="31" rx="7.5" ry="6"/><ellipse cx="39" cy="31" rx="7.5" ry="6"/></g>
    </g>
  </svg><span class="brand-text"><b>VRC 素材库</b><small>曲率引擎 · 身份校验</small></span><span class="status"><i></i>待机</span></div>
  <form id="form">
    <label for="name">用户名</label>
    <input id="name" name="username" autocomplete="username" autocapitalize="off" spellcheck="false" required>
    <label for="password">密码</label>
    <input id="password" name="password" type="password" autocomplete="current-password" required>
    <p class="caps" id="caps" hidden>⇪ 大写锁定已打开</p>
    <button id="submit" type="submit">▶ 启动曲率引擎</button>
    <button id="register" class="reg" type="button">注册</button>
    <p class="msg" id="msg" role="alert"></p>
  </form>
  <p class="setup" id="setup" hidden>还没有管理员账号。请 NAS 管理员在飞牛 <b>应用中心 → VRC 素材库 → 应用设置</b> 里填写管理员用户名和密码，保存后应用会自动重启，再回来登录。</p>
  <div class="foot"><span>目的地：<b>VRC 素材库</b></span><span>航线已锁定</span></div>
</main>
<p class="flight-hud" id="flightHud" aria-live="polite"></p>
<p class="skip-hint">点击任意处跳过</p>
<script src="login-warp.js"></script>
<script>
const $ = (id) => document.getElementById(id);
fetch('api/me').then((r) => r.json()).then((d) => {
  if (d.name) location.replace('./' + importFragment());
  else if (d.setup) { $('form').hidden = true; $('setup').hidden = false; }
}).catch(() => {});
const calm = () => matchMedia('(prefers-reduced-motion: reduce)').matches;
const card = document.querySelector('main');
function shakeCard() {
  card.classList.remove('shake'); void card.offsetWidth; card.classList.add('shake');
  $('password').classList.add('bad');
}
card.addEventListener('animationend', () => card.classList.remove('shake', 'wiggle'));
$('password').addEventListener('input', () => $('password').classList.remove('bad'));

// 在桌面版窗口里：左上角显示「切换素材库」，回到桌面版的起始页。桌面版打开素材库时地址带 #vrc-desktop
// （从首页 302 跳到登录页时也带着），记在这个窗口的 sessionStorage 里，登录后进首页（js/desktop.js）也认得
function importFragment() { return location.hash.startsWith('#vrc-desktop&importItem=') ? location.hash : ''; }
try {
  const marker = /^#vrc-desktop(?:&netdisk=([0-9a-f]{32}))?$/.exec(location.hash);
  if (importFragment()) sessionStorage.setItem('vrc-desktop', '1');
  if (marker) {
    sessionStorage.setItem('vrc-desktop', '1');
    if (marker[1]) sessionStorage.setItem('vrc-netdisk-token', marker[1]);
    history.replaceState(null, '', location.pathname + location.search);
  }
  if (sessionStorage.getItem('vrc-desktop') === '1') $('deskSwitch').hidden = false;
} catch { /* 存储被禁用时当作浏览器 */ }

// 音效开关：默认关，记在这台设备上
function syncSound() {
  const on = Boolean(window.warpDrive && warpDrive.soundOn());
  $('soundBtn').setAttribute('aria-pressed', String(on));
  $('soundBtn').textContent = on ? '音效 开' : '音效 关';
}
$('soundBtn').addEventListener('click', () => {
  if (!window.warpDrive) return;
  warpDrive.setSound(!warpDrive.soundOn());
  syncSound();
});
syncSound();

// 吉祥物：眼睛跟着用户名的光标左右看，输密码时双手捂眼
const mascot = $('mascot');
function look() {
  const n = $('name'), len = Math.min(n.selectionStart || n.value.length, 24);
  mascot.style.setProperty('--lx', (len / 24 * 5 - 2.5).toFixed(2) + 'px');
  mascot.style.setProperty('--ly', '1.5px');
}
$('name').addEventListener('focus', look);
$('name').addEventListener('input', look);
$('name').addEventListener('keyup', look);
$('name').addEventListener('click', look);
$('name').addEventListener('blur', () => { mascot.style.removeProperty('--lx'); mascot.style.removeProperty('--ly'); });
$('password').addEventListener('focus', () => mascot.classList.add('cover'));
$('password').addEventListener('blur', () => mascot.classList.remove('cover'));

// 大写锁定提示
function caps(e) { if (e.getModifierState) $('caps').hidden = !e.getModifierState('CapsLock'); }
$('password').addEventListener('keydown', caps);
$('password').addEventListener('keyup', caps);
$('password').addEventListener('blur', () => { $('caps').hidden = true; });

let entering = false;
$('form').addEventListener('submit', async (e) => {
  e.preventDefault();
  if (entering) return;
  $('submit').disabled = true;
  $('submit').textContent = '身份校验中…';
  $('msg').textContent = '';
  try {
    const r = await fetch('api/login', { method: 'POST', headers: { 'Content-Type': 'application/json', 'X-VRC-Request': '1' },
      body: JSON.stringify({ name: $('name').value, password: $('password').value }) });
    const d = await r.json().catch(() => ({}));
    if (r.ok) {
      // 成功：按钮变 ✓，吉祥物放下手笑一下，面板收起，起飞跃迁进素材库（login-warp.js）
      entering = true;
      $('submit').classList.add('ok');
      $('submit').textContent = '✓ 身份确认 · 起飞';
      mascot.classList.remove('cover');
      mascot.classList.add('happy');
      const go = () => location.replace('./' + importFragment());
      if (window.warpDrive) setTimeout(() => warpDrive.launch(go), calm() ? 0 : 450);
      else setTimeout(go, 150);
      return;
    }
    if (d.setup) { $('form').hidden = true; $('setup').hidden = false; return; }
    $('msg').textContent = d.error || ('登录失败（' + r.status + '）');
    shakeCard();
    $('password').select();
  } catch {
    $('msg').textContent = '连不上素材库，请稍后再试';
  } finally {
    if (!entering) { $('submit').disabled = false; $('submit').textContent = '▶ 启动曲率引擎'; }
  }
});
// 注册：不开放，点了只是逗一下——面板摇头、顶上弹出一句话、往下掉几个馋嘴表情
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
