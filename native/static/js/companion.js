'use strict';
// The selected Cubism model and its preferences stay on this device.
// 反应：页面脚本调 companionReact('事件名')，点击角色、闲置和睡着在这里处理。

// 反应表：页面事件 → 表情（模型表情名，或 renderer.ts 的 FACES）、程序动作、手部动作、气泡。
// level 高的打断低的；gap 是同一反应的最短间隔（秒）。
// note：记进「最近的操作」，聊天时给 AI 看。
const COMPANION_REACTIONS = {
  morning: { face: ['smile'], gesture: 'sway', say: [uiText('早上好！今天改点什么？'), uiText('早呀，素材都给你看好了')], level: 1 },
  day: { face: ['smile'], gesture: 'sway', say: [uiText('你来啦！'), uiText('欢迎回来～')], level: 1 },
  night: { face: ['smile'], gesture: 'tilt', say: [uiText('这么晚还在改模呀'), uiText('夜深了，别熬太久哦')], level: 1 },
  patHead: { face: ['smile', '脸红'], gesture: 'nod', say: [uiText('嘿嘿，再摸摸'), uiText('好舒服～'), uiText('头发要乱啦')], level: 2, gap: 0 },
  pokeBody: { face: ['＞＜', '脸红'], gesture: 'shrink', say: [uiText('呀！'), uiText('不要戳那里！'), uiText('好痒！')], level: 2, gap: 0 },
  pokeAngry: { face: ['黑脸', 'pout'], gesture: 'shake', say: [uiText('再戳就真的生气了！'), uiText('哼！')], level: 3, gap: 0 },
  dragged: { face: ['圈圈眼'], say: [uiText('头好晕……')], level: 2, gap: 8 },
  uploadDone: { note: uiText('上传成功'), face: ['smile', '爱心眼'], gesture: 'hop', say: [uiText('上传好了！'), uiText('又多了新素材！')], level: 2, gap: 3 },
  uploadFail: { note: uiText('上传失败'), face: ['流泪', 'sad'], gesture: 'shake', say: [uiText('有文件没传上去……'), uiText('上传失败了，看看原因吧')], level: 3, gap: 3 },
  download: { note: uiText('下载了文件'), face: ['smile'], gesture: 'nod', say: [uiText('开始下载啦'), uiText('这件不错哦')], level: 1, gap: 6 },
  favorite: { note: uiText('收藏了素材'), face: ['爱心眼'], gesture: 'nod', say: [uiText('眼光真好！'), uiText('收藏了！')], level: 1, gap: 3 },
  deleted: { note: uiText('删除了素材'), face: ['流冷汗', 'surprise'], gesture: 'shrink', say: [uiText('真的删了呀，回收站里还有'), uiText('删掉了……')], level: 2, gap: 3 },
  boardDone: { note: uiText('导出了搭配图'), face: ['smile', '脸红'], gesture: 'hop', say: [uiText('这身搭配真好看！'), uiText('搭配图做好了！')], level: 2, gap: 3 },
  searchEmpty: { note: uiText('这次搜索没有结果'), face: ['屑屑眼'], gesture: 'tilt', say: [uiText('没找到呢，换个词试试？')], level: 1, gap: 20 },
  notice: { face: ['surprise'], gesture: 'nod', say: [uiText('有新公告！')], level: 2, gap: 30 },
  scanDone: { face: ['smile'], gesture: 'nod', say: [uiText('扫描完成！')], level: 1, gap: 30 },
  wake: { face: ['surprise'], gesture: 'nod', say: [uiText('啊，我没睡着！'), uiText('你回来啦')], level: 1, gap: 30 },
  idleTilt: { face: ['兔牙'], gesture: 'tilt', level: 0 },
  idleSway: { gesture: 'sway', level: 0 },
  idleTip: { gesture: 'nod', say: [uiText('要不要试试「上传新版本」？'), uiText('搭配图可以直接导出哦')], level: 0 },
};
const COMPANION_IDLE = ['idleTilt', 'idleSway', 'idleTip'];
const COMPANION_SLEEP_MS = 5 * 60 * 1000;
// AI 聊天时选的表情动作（desktop/companion.go 的固定选项）→ 模型的表情和动作
const COMPANION_MOODS = {
  faces: { 开心: ['smile'], 害羞: ['smile', '脸红'], 喜欢: ['smile', '爱心眼'], 惊讶: ['surprise'], 难过: ['流泪', 'sad'], 尴尬: ['流冷汗'], 头晕: ['圈圈眼'], 无语: ['屑屑眼'], 生气: ['黑脸', 'pout'], 闭眼笑: ['＞＜', 'smile'] },
  gestures: { 点头: 'nod', 摇头: 'shake', 歪头: 'tilt', 蹦跳: 'hop', 缩一下: 'shrink', 摇摆: 'sway' },
};
const COMPANION_NOTES = 14; // 最近的操作最多记几条
const COMPANION_SIZE = { min: 180, max: 800, step: 20 }; // 看板娘高度，Alt+滚轮和控件面板的滑块共用

let companionHooks = null;
// 给其它页面脚本用：没开看板娘时什么也不做
function companionReact(name) { companionHooks?.react(name); }
function companionBusy(on) { companionHooks?.busy(on); }
// 记一条最近的操作。只放在这个页面的内存里，聊天时才发给 AI。key 相同且隔得很近时替换（搜索框每打一个字都会走到这里）
function companionNote(text, key) { companionHooks?.note(text, key); }
function companionViewing(item) { companionHooks?.viewing(item); }

async function companionCoreFromFile(file, zipModule) {
  if (!/\.zip$/i.test(file.name)) return file;
  if (file.size > 64 * 1024 * 1024) throw new Error(uiText('请直接选择 ZIP 中的 live2dcubismcore.min.js'));
  const { openModelZip } = await import(zipModule);
  const archive = await openModelZip(file);
  try {
    const matches = [...archive.entries].filter(([name]) => /(?:^|\/)Core\/live2dcubismcore\.min\.js$/i.test(name));
    const entry = matches[0]?.[1];
    if (matches.length !== 1 || entry.size > 1024 * 1024) {
      throw new Error(uiText('ZIP 中没有找到可用的 Core，请选择官方 Web R4（5-r.4）的 SDK ZIP'));
    }
    return await entry.read();
  } finally {
    await archive.close();
  }
}

function bindCompanion() {
  const entryScript = document.querySelector('script[src*="js/companion.js"]');
  const version = new URL(entryScript.src).search;
  const base = new URL('live2d/', location.href);
  const renderer = new URL('renderer-runtime.js' + version, base);
  const status = $('companionModelStatus');
  const help = $('companionCoreHelp');
  const retry = $('companionCoreCheck');
  const pick = $('companionCorePick');
  const input = $('companionCoreFile');
  const admin = isAdminUser();
  $('companionCoreDownload').hidden = $('companionCoreSteps').hidden = pick.hidden = !admin;
  let busy = false, ready = false;

  function setBusy(value) {
    busy = value;
    retry.disabled = ready || busy;
    pick.disabled = !admin || ready || busy;
  }

  function enableModels() {
    ready = true;
    help.open = false;
    help.hidden = true;
    status.textContent = uiText('正在读取本机模型…');
    bindCompanionRuntime(base, version, renderer);
  }

  async function checkCore() {
    if (busy || ready) return;
    setBusy(true);
    status.textContent = uiText('正在检测 Live2D Core…');
    const code = await fetch(renderer, { method: 'HEAD', signal: AbortSignal.timeout(5000) })
      .then(response => response.status, () => 0);
    if (code === 200) {
      enableModels();
    } else {
      status.textContent = code !== 404 ? uiText('暂时无法检测 Live2D Core，请重试')
        : admin ? uiText('未检测到可用的 Live2D Core，请选择下载的文件') : uiText('请联系管理员安装 Live2D Core');
      help.open = true;
    }
    setBusy(false);
  }

  pick.addEventListener('click', () => input.click());
  input.addEventListener('change', async () => {
    const file = input.files[0];
    input.value = '';
    if (!file || !admin || busy || ready) return;
    setBusy(true);
    status.textContent = uiText('正在安装 Live2D Core…');
    try {
      const core = await companionCoreFromFile(file, new URL('model-zip-v1.js' + version, base).href);
      await api('api/live2d/core', { method: 'POST', headers: { 'Content-Type': 'application/octet-stream' }, body: core });
    } catch (error) {
      status.textContent = /[\u4e00-\u9fff]/.test(error.message) ? error.message : uiText('无法安装 Live2D Core，请核对文件后重试');
      setBusy(false);
      return;
    }
    enableModels();
    setBusy(false);
    toast(uiText('已安装 Live2D Core，可以选择模型了'));
  });
  retry.addEventListener('click', checkCore);
  void checkCore();
}

function bindCompanionRuntime(base, version, renderer) {
  const toggle = $('companionToggle');
  const reduced = matchMedia('(prefers-reduced-motion: reduce)');
  let enabled = false, selectedModel = null;
  let height = Math.min(COMPANION_SIZE.max, Math.max(COMPANION_SIZE.min, Number(store.get('companion.height', 320)) || 320));
  let follow = store.get('companion.follow', true) !== false;
  let position = store.get('companion.position', { right: 20, bottom: 20 });
  let runtime = null, abort = null, frame = 0, previous = 0, generation = 0;
  let queue = Promise.resolve(), pending = false, drag = null, target = { x: 0, y: 0 };
  let reactive = store.get('companion.react', true) !== false;
  let active = null, activeTimer = 0, working = false, greeted = false, asleep = false, probing = false;
  let lastInput = Date.now(), idleTimer = 0, pokes = 0, pokeTimer = 0, dragSpun = 0;
  const lastPlayed = {};
  const notes = [];
  const talk = { seen: 0, timer: 0, busy: false, viewing: null, status: null, assets: null, context: store.get('companion.context', true) !== false };
  const root = document.createElement('aside');
  root.id = 'companion';
  root.className = 'companion';
  root.setAttribute('aria-label', uiText('Live2D 看板娘'));
  root.hidden = true;
  root.innerHTML = uiMarkup`
    <div class="companion-stage">
      <canvas aria-label="Live2D 模型" role="img"></canvas>
      <div class="companion-bubble" role="status" hidden></div>
      <div class="companion-status" role="status"><span></span><button type="button" hidden>重新加载</button></div>
    </div>
    <div class="companion-dock">
      <button type="button" class="companion-grip" aria-label="拖动看板娘" title="拖动调整位置；方向键也可移动">⠿</button>
      <span>看板娘</span>
      <button type="button" class="companion-talk-btn" aria-expanded="false" aria-controls="companionTalk">聊天</button>
      <button type="button" class="companion-menu-btn" aria-expanded="false" aria-controls="companionPanel">表情 / 动作</button>
      <button type="button" class="companion-close" aria-label="关闭看板娘" title="关闭，可在设置 → 常规重新开启">×</button>
      <form class="companion-quick"><input type="text" maxlength="500" aria-label="和看板娘说话"></form>
    </div>
    <div class="companion-panel" id="companionPanel" hidden>
      <label>表情<select class="companion-expression"><option value="">默认表情</option></select></label>
      <label>动作<select class="companion-action"></select></label>
      <div class="companion-buttons"><button type="button" class="companion-play">播放动作</button><button type="button" class="companion-reset">恢复默认</button></div>
      <label>大小<input class="companion-size" type="range" min="${COMPANION_SIZE.min}" max="${COMPANION_SIZE.max}" step="${COMPANION_SIZE.step}" aria-label="看板娘大小" title="也可以把鼠标放在她身上，按住 Alt 滚动滚轮"></label>
      <label class="companion-follow"><input type="checkbox">视线跟随鼠标</label>
      <label class="companion-reactive"><input type="checkbox">对操作做出反应</label>
      <details class="companion-hotkeys" hidden>
        <summary>模型热键</summary>
        <p class="companion-hotkey-hint"></p>
        <div class="companion-hotkey-list"></div>
      </details>
      <p class="companion-credit">动画技术：Live2D Cubism SDK</p>
    </div>
    <div class="companion-panel companion-talk" id="companionTalk" hidden>
      <div class="companion-log" role="log" aria-label="和看板娘的对话"></div>
      <p class="companion-doing" role="status" hidden></p>
      <form class="companion-form">
        <textarea rows="2" maxlength="500" placeholder="例如，帮我找一件泳装" aria-label="说的话"></textarea>
        <button type="submit" class="companion-send">发送</button>
      </form>
      <label class="companion-context"><input type="checkbox">让她知道我最近的操作</label>
      <p class="companion-credit"><span class="companion-via"></span>聊天内容会发给 AI 服务商；勾选时也包括最近的搜索词和看过的素材名，只在你发消息时发送。<button type="button" class="companion-new">新对话</button></p>
    </div>`;
  document.body.append(root);
  let canvas = root.querySelector('canvas');
  const status = root.querySelector('.companion-status');
  const retry = status.querySelector('button');
  const panel = root.querySelector('.companion-panel');
  const menu = root.querySelector('.companion-menu-btn');
  const expressions = root.querySelector('.companion-expression');
  const actions = root.querySelector('.companion-action');
  const size = root.querySelector('.companion-size');
  const tracking = root.querySelector('.companion-follow input');
  const reacting = root.querySelector('.companion-reactive input');
  const bubble = root.querySelector('.companion-bubble');
  const talkPanel = root.querySelector('.companion-talk');
  const quickInput = root.querySelector('.companion-quick input');
  const talkVia = root.querySelector('.companion-via');
  const talkBtn = root.querySelector('.companion-talk-btn');
  const talkLog = root.querySelector('.companion-log');
  const talkDoing = root.querySelector('.companion-doing');
  const talkInput = root.querySelector('.companion-form textarea');
  const talkSend = root.querySelector('.companion-send');
  const talkContext = root.querySelector('.companion-context input');
  const grip = root.querySelector('.companion-grip');
  const stage = root.querySelector('.companion-stage');
  const dock = root.querySelector('.companion-dock');
  const hotkeys = bindCompanionHotkeys(root.querySelector('.companion-hotkeys'), {
    getRuntime: () => runtime,
    ready: () => enabled && runtime && root.dataset.state === 'ready',
    reduced,
    clearManual: () => { expressions.value = ''; },
    redraw: () => { if (reduced.matches) resume(); },
  });
  size.value = height;
  tracking.checked = follow;
  reacting.checked = reactive;

  function applyMood() {
    if (!runtime) return;
    runtime.mood([...(working || talk.busy ? ['加载'] : []), ...(active?.face || [])]);
    if (reduced.matches) resume(); // 没有逐帧动画时要手动画一次
  }

  function clearReaction() {
    clearTimeout(activeTimer);
    active = null;
    bubble.hidden = true;
    applyMood();
  }

  function note(text, key) {
    const last = notes[notes.length - 1];
    if (key && last?.key === key && Date.now() - last.at < 4000) notes.pop();
    notes.push({ text, key, at: Date.now() });
    if (notes.length > COMPANION_NOTES) notes.shift();
  }

  function viewing(item) {
    const seen = talk.viewing;
    talk.viewing = null;
    if (seen && Date.now() - seen.at >= 8000) note(uiText`在「${seen.name}」上看了 ${Math.round((Date.now() - seen.at) / 1000)} 秒`);
    if (!item) return;
    // 成人素材的名字不发出去
    const name = item.adult ? uiText('一件成人素材') : shownTitle(item);
    talk.viewing = { name, at: Date.now() };
    note(uiText`打开素材「${name}」`, 'open');
  }

  function react(name) {
    const reaction = COMPANION_REACTIONS[name];
    if (reaction?.note) note(reaction.note);
    if (!reaction || !reactive || !runtime || !enabled || document.hidden || root.dataset.state !== 'ready') return false;
    if (active && reaction.level < active.level) return false;
    const gap = (reaction.gap ?? 2) * 1000;
    if (Date.now() - (lastPlayed[name] || 0) < gap) return false;
    lastPlayed[name] = Date.now();
    if (asleep && name !== 'wake') wake();
    clearTimeout(activeTimer);
    active = reaction;
    applyMood();
    const lines = reaction.say || [];
    const line = lines[Math.floor(Math.random() * lines.length)] || '';
    bubble.textContent = line;
    bubble.hidden = !line;
    if (!reduced.matches) {
      if (reaction.gesture) runtime.gesture(reaction.gesture);
      if (line) runtime.talk(Math.min(2, line.length * .14));
    }
    activeTimer = setTimeout(clearReaction, line ? 3200 : 2400);
    return true;
  }

  /* ---------- 聊天：浏览器里用素材库的 Key（native/assistant.go）；桌面版窗口里优先用桌面版自己的 Key（desktop/companion.go），
     没填时也走素材库。两边接口一样 ---------- */

  function talkFetch(name, body) {
    if (talk.via === 'desk') return deskFetch('/api/mod/companion/' + name, body);
    return api('api/assistant/' + name, body === undefined ? undefined : { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) });
  }

  // 发给 AI 的背景：现在在看什么 + 最近的操作
  function talkBackground() {
    const lines = [];
    const dir = state.dir ? pathLabel(state.dir) : '';
    if (talk.viewing) lines.push(uiText`现在打开着素材「${talk.viewing.name}」`);
    else if (dir) lines.push(uiText`现在在分类「${dir}」`);
    if (state.q) lines.push(uiText`搜索框里是「${state.q}」`);
    if (desk.current) lines.push(uiText`当前改模工程「${desk.current.name}」${desk.current.avatar ? uiText`，素体 ${desk.current.avatar}` : ''}`);
    const now = Date.now();
    for (const n of notes) {
      const minutes = Math.round((now - n.at) / 60000);
      lines.push(`${minutes ? minutes + uiText(' 分钟前') : uiText('刚才')}：${n.text}`);
    }
    return lines.join('\n').slice(0, 1900);
  }

  function talkLine(kind, text) {
    const line = document.createElement('p');
    line.className = 'companion-line ' + kind;
    line.textContent = text;
    talkLog.append(line);
    talkLog.scrollTop = talkLog.scrollHeight;
    return line;
  }

  function talkShowAssets(list) {
    if (!talk.assets) {
      talk.assets = document.createElement('div');
      talk.assets.className = 'companion-assets';
      talkLog.append(talk.assets);
    }
    talk.assets.replaceChildren(...list.map(asset => {
      const chip = document.createElement('button');
      chip.type = 'button';
      chip.textContent = asset.title;
      chip.title = asset.title;
      chip.dataset.asset = asset.id;
      return chip;
    }));
    talkLog.scrollTop = talkLog.scrollHeight;
  }

  // AI 选的表情动作：比页面事件优先，说完话再收回去
  function talkMove(move) {
    wake();
    clearTimeout(activeTimer);
    active = { level: 3, face: COMPANION_MOODS.faces[move.face] || [] };
    applyMood();
    if (!reduced.matches && runtime) {
      if (COMPANION_MOODS.gestures[move.gesture]) runtime.gesture(COMPANION_MOODS.gestures[move.gesture]);
    }
    activeTimer = setTimeout(clearReaction, 6000);
  }

  function talkSay(text) {
    talkLine('her', text);
    if (!runtime) return;
    bubble.textContent = text.length > 44 ? text.slice(0, 42) + '…' : text;
    bubble.hidden = false;
    if (!reduced.matches) runtime.talk(Math.min(4, text.length * .12));
    if (!active) active = { level: 3, face: [] };
    clearTimeout(activeTimer);
    activeTimer = setTimeout(clearReaction, 6000);
  }

  function talkEvent(e) {
    if (e.kind === 'text') talkSay(e.text);
    else if (e.kind === 'error') talkLine('err', e.text);
    else if (e.kind === 'react') talkMove(JSON.parse(e.detail));
    else if (e.kind === 'assets') talkShowAssets(JSON.parse(e.detail));
  }

  function talkSetBusy(on, doing = '') {
    talk.busy = on;
    talkSend.textContent = on ? uiText('停止') : uiText('发送');
    talkDoing.hidden = !on;
    talkDoing.textContent = doing || uiText('她在想…');
    applyMood();
  }

  async function talkPoll() {
    clearTimeout(talk.timer);
    let job;
    try { job = await talkFetch('job?after=' + talk.seen); } catch { talk.timer = setTimeout(talkPoll, 1500); return; }
    for (const e of job.events) {
      talk.seen = e.seq;
      talkEvent(e);
    }
    if (job.status === 'running') {
      talkDoing.textContent = job.doing && job.doing !== '正在想' ? job.doing + '…' : uiText('她在想…');
      talk.timer = setTimeout(talkPoll, 600);
    } else {
      talkSetBusy(false);
      talkStatus(true); // 更新今天剩余的次数
    }
  }

  async function talkSubmit() {
    if (talk.busy) { talkFetch('stop', {}).catch(() => {}); return; }
    const text = talkInput.value.trim();
    if (!text) return;
    touched();
    talk.assets = null; // 这一轮搜到的另起一组
    talkLine('me', text);
    talkInput.value = '';
    talkSetBusy(true);
    try {
      await talkFetch('chat', { text, context: talk.context ? talkBackground() : '' });
      talkPoll();
    } catch (error) {
      talkLine('err', error.message);
      talkSetBusy(false);
    }
  }

  async function talkStatus(quiet) {
    let s = null, via = 'nas';
    if (inDesktop) {
      try {
        const own = await deskFetch('/api/mod/companion/status');
        if (own.ready) { s = own; via = 'desk'; }
      } catch { /* 旧版桌面版：走素材库 */ }
    }
    if (!s) {
      try { s = await api('api/assistant/status'); } catch (error) { s = { ready: false, why: error.message }; }
    }
    talk.status = s;
    talk.via = via; // 查完才换：回答途中刷新状态时，不能把正在用的通道换掉
    talkInput.disabled = talkSend.disabled = quickInput.disabled = !s.ready;
    quickInput.placeholder = s.ready ? uiText('和看板娘说点什么…') : s.why || uiText('AI 还没有开启');
    talkVia.textContent = !s.ready ? '' : talk.via === 'desk' ? uiText('用的是你在桌面版设置的 Key。') : s.left >= 0 ? uiText`用的是素材库的 Key，今天还能聊 ${s.left} 次。` : uiText('用的是素材库的 Key。');
    if (quiet) return;
    if (!s.ready) talkLine('err', s.why || uiText('AI 还没有开启'));
    else if (s.left === 0) talkLine('err', uiText('今天的聊天次数用完了，明天再来吧。'));
  }

  function openPanel(box) {
    for (const [each, btn] of [[panel, menu], [talkPanel, talkBtn]]) {
      each.hidden = each !== box || !each.hidden;
      btn.setAttribute('aria-expanded', String(!each.hidden));
    }
    root.classList.toggle('menu-open', !panel.hidden || !talkPanel.hidden);
    if (box.hidden) return false;
    place();
    return true;
  }

  function wake() {
    if (!asleep) return;
    asleep = false;
    runtime?.sleep(false);
    root.classList.remove('asleep');
  }

  function fallAsleep() {
    if (asleep || active || working || !runtime || !reactive) return;
    asleep = true;
    runtime.sleep(true);
    root.classList.add('asleep');
    bubble.textContent = 'zZz…';
    bubble.hidden = false;
  }

  function touched() {
    lastInput = Date.now();
    if (asleep) {
      wake();
      bubble.hidden = true;
      react('wake');
    }
  }

  // 没人操作时偶尔动一下，久了就睡着；窗口藏起来时不算
  function scheduleIdle() {
    clearTimeout(idleTimer);
    idleTimer = setTimeout(() => {
      scheduleIdle();
      if (!runtime || !enabled || !reactive || document.hidden || reduced.matches || asleep) return;
      if (Date.now() - lastInput >= COMPANION_SLEEP_MS) fallAsleep();
      else react(COMPANION_IDLE[Math.floor(Math.random() * COMPANION_IDLE.length)]);
    }, 40000 + Math.random() * 60000);
  }

  function poke(event) {
    const rect = canvas.getBoundingClientRect();
    pokes++;
    clearTimeout(pokeTimer);
    pokeTimer = setTimeout(() => { pokes = 0; }, 5000);
    if (pokes >= 6) { pokes = 0; react('pokeAngry'); return; }
    react((event.clientY - rect.top) / rect.height < .26 ? 'patHead' : 'pokeBody');
  }

  companionHooks = {
    react,
    note,
    viewing,
    refreshTalk: () => talkStatus(true),
    busy(on) {
      if (on === working) return;
      working = on;
      if (on) wake();
      applyMood();
      if (!on) react('scanDone');
    },
  };

  function setStatus(state, message = '') {
    root.dataset.state = state;
    status.hidden = !message;
    status.querySelector('span').textContent = message;
    retry.hidden = state !== 'error';
    canvas.hidden = state === 'error' || state === 'loading';
  }

  function place() {
    const stageHeight = Math.min(height, Math.max(160, innerHeight - 160));
    root.style.setProperty('--companion-height', stageHeight + 'px');
    root.style.width = Math.min(stageHeight * .68, innerWidth - 32) + 'px';
    const right = Math.max(8, Math.min(Number(position?.right) || 20, Math.max(8, innerWidth - root.offsetWidth - 8)));
    const bottom = Math.max(8, Math.min(Number(position?.bottom) || 20, Math.max(8, innerHeight - root.offsetHeight - 8)));
    root.style.right = right + 'px';
    root.style.bottom = bottom + 'px';
    for (const box of [panel, talkPanel]) {
      if (box.hidden) continue;
      const panelWidth = box.offsetWidth;
      const leftSpace = innerWidth - right - root.offsetWidth;
      let offset = 0;
      if (leftSpace >= panelWidth + 20) {
        box.style.right = (root.offsetWidth + 12) + 'px';
      } else if (right >= panelWidth + 20) {
        box.style.right = -(panelWidth + 12) + 'px';
      } else {
        box.style.right = Math.min(0, innerWidth - right - panelWidth - 8) + 'px';
        offset = dock.offsetHeight + 8;
      }
      box.style.bottom = offset + 'px';
      box.style.maxHeight = Math.max(0, innerHeight - bottom - offset - 8) + 'px';
    }
    const ratio = Math.min(devicePixelRatio || 1, 1.5);
    const width = Math.max(1, Math.round(root.offsetWidth * ratio));
    const pixelHeight = Math.max(1, Math.round(stageHeight * ratio));
    if (canvas.width !== width) canvas.width = width;
    if (canvas.height !== pixelHeight) canvas.height = pixelHeight;
    if (runtime) draw(1 / 30);
  }

  function draw(dt) {
    runtime?.draw(dt, follow && !reduced.matches ? target.x : 0, follow && !reduced.matches ? target.y : 0, reduced.matches);
    if (probing && runtime) {
      probing = false;
      root.classList.toggle('touchable', runtime.over());
    }
  }

  function stopFrames() {
    cancelAnimationFrame(frame);
    frame = 0;
    previous = 0;
  }

  function animate(now) {
    frame = 0;
    if (!runtime || !enabled || document.hidden || reduced.matches) return;
    if (!previous || now - previous >= 1000 / 30) {
      const dt = previous ? Math.min((now - previous) / 1000, .05) : 1 / 30;
      previous = now;
      try { draw(dt); } catch (error) { fail(error); return; }
    }
    frame = requestAnimationFrame(animate);
  }

  function resume() {
    stopFrames();
    if (!runtime || !enabled || document.hidden) return;
    setStatus('ready');
    try { draw(1 / 30); } catch (error) { fail(error); return; }
    if (!reduced.matches) frame = requestAnimationFrame(animate);
  }

  function fail(error) {
    console.warn('Live2D companion:', error?.stack || error);
    stopFrames();
    abort?.abort();
    runtime?.dispose();
    runtime = null;
    const message = error?.message || '';
    if (enabled) setStatus('error', /[\u4e00-\u9fff]/.test(message) ? message : uiText('看板娘加载失败，请检查模型文件后重试'));
  }

  function load() {
    const current = ++generation;
    abort?.abort();
    stopFrames();
    runtime?.dispose();
    runtime = null;
    if (!enabled || !selectedModel) return;
    pending = true;
    setStatus('loading', uiText('正在加载本机模型…'));
    expressions.disabled = actions.disabled = true;
    queue = queue.catch(() => {}).then(async () => {
      if (current !== generation || !enabled) return;
      const controller = new AbortController();
      abort = controller;
      try {
        const { createCompanion } = await import(renderer.href);
        controller.signal.throwIfAborted();
        if (current !== generation || !enabled) return;
        // A released WebGL context cannot be reused. Each load owns a fresh canvas.
        const fresh = canvas.cloneNode(false);
        canvas.removeEventListener('webglcontextlost', contextLost);
        canvas.replaceWith(fresh);
        canvas = fresh;
        canvas.addEventListener('webglcontextlost', contextLost);
        place();
        const instance = await createCompanion(canvas, selectedModel, controller.signal,
          message => { if (current === generation && enabled) setStatus('loading', message); });
        if (current !== generation || !enabled) { instance.dispose(); return; }
        runtime = instance;
        hotkeys.refresh(false);
        expressions.replaceChildren(new Option(uiText('默认表情'), ''), ...instance.expressions.map(name => new Option(name, name)));
        actions.replaceChildren(...instance.actions.map((name, i) => new Option(name, String(i))));
        expressions.disabled = !instance.expressions.length;
        actions.disabled = root.querySelector('.companion-play').disabled = !instance.actions.length;
        pending = false;
        resume();
        applyMood();
        if (!greeted) {
          greeted = true;
          const hour = new Date().getHours();
          react(hour >= 5 && hour < 11 ? 'morning' : hour >= 23 || hour < 5 ? 'night' : 'day');
        }
        scheduleIdle();
        talkStatus(true);
      } catch (error) {
        if (current === generation && enabled && !controller.signal.aborted) {
          pending = false;
          fail(error);
        }
      }
    });
  }

  function setEnabled(value) {
    value = Boolean(value && selectedModel);
    enabled = value;
    toggle.checked = value;
    store.set('companion.enabled', value, true);
    root.hidden = !value;
    panel.hidden = true;
    talkPanel.hidden = true;
    talkBtn.setAttribute('aria-expanded', 'false');
    menu.setAttribute('aria-expanded', 'false');
    root.classList.remove('menu-open');
    pending = false;
    if (value) { place(); load(); }
    else {
      hotkeys.release();
      clearReaction();
      clearTimeout(idleTimer);
      wake();
      generation++;
      abort?.abort();
      stopFrames();
      runtime?.dispose();
      runtime = null;
      setStatus('off');
    }
  }

  toggle.checked = enabled;
  toggle.addEventListener('change', () => setEnabled(toggle.checked));
  root.querySelector('.companion-close').addEventListener('click', () => { setEnabled(false); $('settingsBtn').focus({ preventScroll: true }); });
  retry.addEventListener('click', load);
  menu.addEventListener('click', () => { if (openPanel(panel)) expressions.focus(); });
  // 底部这栏一直有输入框；还不能聊时输入框里写明原因
  quickInput.disabled = true;
  quickInput.placeholder = uiText('正在连接…');
  root.querySelector('.companion-quick').addEventListener('submit', async event => {
    event.preventDefault();
    const text = quickInput.value.trim();
    if (!text || talk.busy) return;
    quickInput.value = '';
    if (talkPanel.hidden) openPanel(talkPanel);
    if (!talk.status) await talkStatus();
    if (!talk.status?.ready) return;
    talkInput.value = text;
    talkSubmit();
  });
  root.querySelector('.companion-dock').classList.add('has-talk');
  talkContext.checked = talk.context;
  talkContext.addEventListener('change', () => { talk.context = talkContext.checked; store.set('companion.context', talk.context, true); });
  talkBtn.addEventListener('click', () => {
    if (!openPanel(talkPanel)) return;
    if (!talk.status) talkStatus();
    talkInput.focus();
  });
  root.querySelector('.companion-form').addEventListener('submit', event => { event.preventDefault(); talkSubmit(); });
  talkInput.addEventListener('keydown', event => {
    if (event.key === 'Enter' && !event.shiftKey && !event.isComposing) { event.preventDefault(); talkSubmit(); }
  });
  root.querySelector('.companion-new').addEventListener('click', async () => {
    if (talk.busy) return;
    try {
      await talkFetch('reset', {});
      talkLog.replaceChildren();
      talk.seen = 0;
      talk.assets = null;
      notes.length = 0;
    } catch (error) { toast(error.message); }
  });
  talkLog.addEventListener('click', async event => {
    const id = event.target.closest('[data-asset]')?.dataset.asset;
    if (!id) return;
    try {
      const data = await api('api/item?id=' + encodeURIComponent(id));
      openPanel(talkPanel);
      await openDetail(data.item);
    } catch (error) { toast(error.message); }
  });
  root.addEventListener('keydown', event => {
    if (event.key === 'Escape' && (!panel.hidden || !talkPanel.hidden)) {
      event.stopPropagation();
      const box = panel.hidden ? talkPanel : panel;
      openPanel(box);
      (box === panel ? menu : talkBtn).focus();
    }
  });
  expressions.addEventListener('change', () => { runtime?.expression(expressions.value); resume(); });
  root.querySelector('.companion-play').addEventListener('click', () => {
    if (reduced.matches) { toast(uiText('系统已开启减少动态效果；关闭后可以播放动作')); return; }
    if (runtime && actions.value !== '') { runtime.action(Number(actions.value)); resume(); }
  });
  root.querySelector('.companion-reset').addEventListener('click', () => {
    expressions.value = '';
    hotkeys.clear();
    runtime?.expression('');
    resume();
  });
  size.addEventListener('input', () => { height = Number(size.value); store.set('companion.height', height, true); place(); });
  // Alt+滚轮缩放：画布平时不接鼠标，所以在窗口上听，只认鼠标在她这一块的时候
  addEventListener('wheel', event => {
    if (!event.altKey || !enabled || root.hidden) return;
    const rect = root.getBoundingClientRect();
    if (event.clientX < rect.left || event.clientX > rect.right || event.clientY < rect.top || event.clientY > rect.bottom) return;
    event.preventDefault();
    const most = Math.max(COMPANION_SIZE.min, Math.min(COMPANION_SIZE.max, innerHeight - 160));
    height = Math.max(COMPANION_SIZE.min, Math.min(most, Math.min(height, most) + (event.deltaY < 0 ? COMPANION_SIZE.step : -COMPANION_SIZE.step)));
    size.value = height;
    store.set('companion.height', height, true);
    place();
  }, { passive: false, capture: true });
  tracking.addEventListener('change', () => { follow = tracking.checked; store.set('companion.follow', follow, true); target = { x: 0, y: 0 }; });
  reacting.addEventListener('change', () => {
    reactive = reacting.checked;
    store.set('companion.react', reactive, true);
    if (!reactive) { wake(); clearReaction(); }
  });
  // 只有鼠标在角色身上时画布才接点击，透明的地方照常点到下面的页面。下一帧读这一点的透明度
  function probePointer(event) {
    const rect = canvas.getBoundingClientRect();
    const x = (event.clientX - rect.left) / rect.width, y = (event.clientY - rect.top) / rect.height;
    if (x < 0 || x > 1 || y < 0 || y > 1) { probing = false; root.classList.remove('touchable'); return; }
    runtime.probe(x, y);
    probing = true;
    if (reduced.matches) draw(1 / 30);
  }
  stage.addEventListener('click', event => {
    if (event.target === canvas && runtime) { touched(); poke(event); }
  });
  addEventListener('pointermove', event => { if (runtime && enabled) { touched(); probePointer(event); } }, { passive: true });
  addEventListener('keydown', touched, { passive: true });
  // 下载是页面上的普通链接，不经过脚本
  document.addEventListener('click', event => { if (event.target.closest?.('a[download]')) react('download'); }, { capture: true, passive: true });
  addEventListener('pointermove', event => {
    if (!enabled || !runtime || !follow || reduced.matches || event.pointerType === 'touch') return;
    const rect = canvas.getBoundingClientRect();
    target = {
      x: Math.max(-1, Math.min(1, (event.clientX - rect.left - rect.width / 2) / (innerWidth * .4))),
      y: Math.max(-1, Math.min(1, -(event.clientY - rect.top - rect.height * .28) / (innerHeight * .4))),
    };
  }, { passive: true });
  document.documentElement.addEventListener('pointerleave', () => { target = { x: 0, y: 0 }; });
  grip.addEventListener('pointerdown', event => {
    if (event.button !== 0) return;
    event.preventDefault();
    drag = { id: event.pointerId, x: event.clientX, y: event.clientY, right: parseFloat(root.style.right), bottom: parseFloat(root.style.bottom) };
    grip.setPointerCapture(event.pointerId);
  });
  grip.addEventListener('pointermove', event => {
    if (!drag || drag.id !== event.pointerId) return;
    position = { right: drag.right - (event.clientX - drag.x), bottom: drag.bottom - (event.clientY - drag.y) };
    place();
    dragSpun += Math.abs(event.movementX) + Math.abs(event.movementY);
    if (dragSpun > 1500) { dragSpun = 0; react('dragged'); }
  });
  function savePosition() {
    if (!drag) return;
    drag = null;
    dragSpun = 0;
    position = { right: parseFloat(root.style.right), bottom: parseFloat(root.style.bottom) };
    store.set('companion.position', position, true);
  }
  grip.addEventListener('pointerup', savePosition);
  grip.addEventListener('pointercancel', savePosition);
  grip.addEventListener('lostpointercapture', savePosition);
  grip.addEventListener('keydown', event => {
    const offsets = { ArrowLeft: [12, 0], ArrowRight: [-12, 0], ArrowUp: [0, 12], ArrowDown: [0, -12] };
    const offset = offsets[event.key];
    if (!offset) return;
    event.preventDefault();
    position = { right: parseFloat(root.style.right) + offset[0], bottom: parseFloat(root.style.bottom) + offset[1] };
    place();
    store.set('companion.position', position, true);
  });
  addEventListener('resize', () => { if (enabled) place(); });
  document.addEventListener('visibilitychange', () => {
    if (document.hidden) { stopFrames(); if (runtime) root.dataset.state = 'paused'; }
    else if (enabled) { if (runtime) resume(); else if (!pending) load(); }
  });
  reduced.addEventListener('change', resume);
  function contextLost(event) {
    event.preventDefault();
    if (runtime) fail(new Error(uiText('图形资源已释放，点击重新加载恢复看板娘')));
  }
  canvas.addEventListener('webglcontextlost', contextLost);
  addEventListener('pagehide', () => { generation++; abort?.abort(); stopFrames(); runtime?.dispose(); runtime = null; pending = false; });
  addEventListener('pageshow', event => { if (event.persisted && enabled) { place(); load(); } });
  bindCompanionModels((model, activate) => {
    selectedModel = model;
    hotkeys.configure(model);
    toggle.disabled = !model;
    canvas.setAttribute('aria-label', model?.name || uiText('Live2D 模型'));
    greeted = false;
    clearReaction();
    setEnabled(Boolean(model) && (activate || Boolean(store.get('companion.enabled', false))));
  }, new URL('model-zip-v1.js' + version, base).href);
}
