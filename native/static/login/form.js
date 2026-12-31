'use strict';

const $ = (id) => document.getElementById(id);
const form = $('form');
const card = document.querySelector('.login');
const password = $('password');
const submit = $('submit');
const submitLabel = $('submitLabel');
const scene = window.loginScene;

function importFragment() {
  return location.hash.startsWith('#vrc-desktop&importItem=') || location.hash === '#vrc-desktop&open=inbox' || /^#vrc-desktop&inbox=[a-zA-Z0-9]{26}$/.test(location.hash) ? location.hash : '';
}

function enterLibrary() {
  location.replace('./' + importFragment());
}

function showSetup() {
  form.hidden = true;
  $('recoveryHelp').hidden = true;
  if (document.documentElement.dataset.docker) {
    $('setup').textContent = uiText('请管理员在映射到 /data 的目录创建仅容器账号可读写的 admin-handoff 文件。第一行填用户名，第二行填密码，然后重启容器。');
  }
  $('setup').hidden = false;
}

// 桌面窗口在 URL 片段中交接状态，登录后素材库也要认出同一个窗口。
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

fetch('api/me').then((r) => r.json()).then((account) => {
  if (account.name) enterLibrary();
  else if (account.setup) showSetup();
  else if (account.localRecovery && !$('deskSwitch').hidden) $('recoverLocal').hidden = false;
}).catch(() => {});

if (scene) {
  const sound = $('soundBtn');
  const syncSound = () => {
    const enabled = scene.soundOn();
    sound.setAttribute('aria-pressed', String(enabled));
    sound.textContent = enabled ? uiText('音效 开') : uiText('音效 关');
  };
  sound.hidden = false;
  sound.addEventListener('click', () => {
    scene.setSound(!scene.soundOn());
    syncSound();
  });
  syncSound();
}

card.addEventListener('animationend', () => card.classList.remove('shake', 'wiggle'));
password.addEventListener('input', () => password.classList.remove('bad'));
function caps(event) { $('caps').hidden = !event.getModifierState('CapsLock'); }
password.addEventListener('keydown', caps);
password.addEventListener('keyup', caps);
password.addEventListener('blur', () => { $('caps').hidden = true; });

form.addEventListener('submit', async (event) => {
  event.preventDefault();
  if (submit.disabled || form.hidden || card.inert) return;
  submit.disabled = true;
  submitLabel.textContent = uiText('身份校验中…');
  $('msg').textContent = '';
  scene?.prepareSound();
  let signedIn = false;
  try {
    const response = await fetch('api/login', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', 'X-VRC-Request': '1' },
      body: JSON.stringify({ name: $('name').value, password: password.value }),
    });
    signedIn = response.ok;
    if (signedIn) {
      if (scene) scene.launch(enterLibrary);
      else enterLibrary();
      return;
    }
    const result = await response.json().catch(() => ({}));
    if (result.setup) {
      showSetup();
      return;
    }
    const retry = /^输错次数太多，请 (\d+) 分钟后再试$/.exec(result.error);
    $('msg').textContent = retry ? uiText`输错次数太多，请 ${retry[1]} 分钟后再试`
      : uiText(result.error) || uiText`登录失败（${response.status}）`;
    card.classList.remove('shake');
    void card.offsetWidth;
    card.classList.add('shake');
    password.classList.add('bad');
    password.select();
  } catch {
    if (signedIn) enterLibrary();
    else $('msg').textContent = uiText('连不上素材库，请稍后再试');
  } finally {
    if (!signedIn) {
      submit.disabled = false;
      submitLabel.textContent = uiText('进入素材库');
    }
  }
});

// 注册：不开放，点了只是逗一下——面板摇头、顶上弹出一句话、往下掉几个馋嘴表情
let teaseTimer = 0, teaseCount = 0;
// 前面按顺序越点越「升级」，点完一轮后从后半段随机挑
const TEASES = [
  uiText('不给注册，纯馋人 😋'),
  uiText('真的不给注册，纯馋人 😋'),
  uiText('再点也不给，馋着吧 🤤'),
  uiText('按钮都快被你点秃了 👆'),
  uiText('这按钮只是摆设，懂？🙂'),
  uiText('口水擦擦，别滴键盘上 💧'),
  uiText('你点的不是按钮，是寂寞 🍃'),
  uiText('想进来？先找管理员递个小纸条 📝'),
  uiText('门口立个牌：内部素材，谢绝参观 🚧'),
  uiText('点再多次，服务器也不会心软的 🧊'),
  uiText('好吧，我承认你很执着 👏'),
  uiText('但执着也没用 🙃'),
  uiText('偷偷告诉你：真的没有注册功能 🤫'),
  uiText('你已经点了 {n} 次了，歇会儿吧 🍵'),
  uiText('再点我就要报告管理员了 📣'),
  uiText('……（按钮已罢工）😶'),
  uiText('馋吧，馋也是一种快乐 🤤'),
  uiText('素材在里面，你在外面 🚪'),
  uiText('隔着屏幕都听见你咽口水了 😏'),
  uiText('要不……你求求管理员？🥺'),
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
