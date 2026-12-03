// 照图找件（native/partfind.go）：发一张参考图，AI 拆成部位，每个部位分别在库里和 BOOTH 上找像的。
// 每个部位可以「选这个」，左边排出拼装清单，复制成文字贴给 AI 改模。
// 参考图在页面里先缩到 1280 像素宽的 JPEG 再发；结果只在服务器内存里放一小时，这里也只放在内存里。

const pf = { image: '', scope: '', job: null, timer: 0, seq: 0, picks: {}, profTimer: 0, opened: false };

function openPartFind() {
  if (isGuestUser()) { toast('访客不能用照图找件'); return; }
  $('partFindDialog').hidden = false;
  document.body.style.overflow = 'hidden';
  loadPartProfiles();
  if (!pf.image) $('pfDrop').focus();
}

function closePartFind() {
  $('partFindDialog').hidden = true;
  document.body.style.overflow = '';
  clearTimeout(pf.profTimer);
}

const pfCalm = () => matchMedia('(prefers-reduced-motion: reduce)').matches;

// pfShrink：图片缩到 1280 宽以内的 JPEG data URL
function pfShrink(file) {
  return new Promise((resolve, reject) => {
    const url = URL.createObjectURL(file);
    const img = new Image();
    img.onload = () => {
      const scale = Math.min(1, 1280 / img.naturalWidth, 2560 / img.naturalHeight);
      const c = document.createElement('canvas');
      c.width = Math.max(1, Math.round(img.naturalWidth * scale));
      c.height = Math.max(1, Math.round(img.naturalHeight * scale));
      const g = c.getContext('2d');
      g.fillStyle = '#fff';
      g.fillRect(0, 0, c.width, c.height);
      g.drawImage(img, 0, 0, c.width, c.height);
      URL.revokeObjectURL(url);
      resolve(c.toDataURL('image/jpeg', 0.86));
    };
    img.onerror = () => { URL.revokeObjectURL(url); reject(new Error('这张图打不开，换一张试试')); };
    img.src = url;
  });
}

async function setPartFindImage(file) {
  if (!file || !file.type.startsWith('image/')) { toast('请选一张图片'); return; }
  try {
    pf.image = await pfShrink(file);
  } catch (e) { toast(e.message); return; }
  $('pfRef').src = pf.image;
  resetBoothLensImage();
  $('pfRef').hidden = false;
  $('pfDropTip').hidden = true;
  $('pfGo').disabled = false;
  $('pfDrop').classList.remove('is-new');
  void $('pfDrop').offsetWidth;
  $('pfDrop').classList.add('is-new');
}

async function loadPartProfiles() {
  clearTimeout(pf.profTimer);
  try {
    const st = await api('api/part-find?profiles=1');
    const job = st.job;
    const running = job && job.running;
    $('pfProfile').textContent = running ? `正在建部位档案 ${job.done}/${job.total}` : st.total ? `部位档案 ${st.done}/${st.total}` : '';
    $('pfProfile').title = st.total ? '部位档案能提高库内匹配准确度。可以直接开始找，未建档的素材按标题和 BOOTH 商品资料匹配。' : '';
    $('pfProfileBtn').hidden = running || !st.total || st.done >= st.total;
    $('pfProfileBtn').textContent = st.done ? '继续建档案' : '建部位档案';
    if (job && job.skipped) $('pfProfile').textContent += ` · ${running ? '已跳过' : '本轮跳过'} ${job.skipped} 个${running ? '' : '，可继续重试'}`;
    if (job && job.error && !running) $('pfProfile').textContent += ' · 上次中断：' + job.error;
    if (running && !$('partFindDialog').hidden) pf.profTimer = setTimeout(loadPartProfiles, 2500);
  } catch { $('pfProfile').textContent = ''; $('pfProfileBtn').hidden = true; }
}

async function startPartProfiles() {
  const btn = $('pfProfileBtn');
  btn.disabled = true;
  try {
    const out = await api('api/part-find?profiles=1', { method: 'POST' });
    toast(`开始建部位档案：这次看 ${out.job.total} 个，可以关掉窗口，后台会接着做`);
  } catch (e) { toast(e.message); }
  btn.disabled = false;
  loadPartProfiles();
}

async function startPartFind() {
  if (!pf.image) { $('pfFile').click(); return; }
  showBoothLensResults(false);
  const seq = ++pf.seq;
  clearTimeout(pf.timer);
  pf.picks = {};
  pf.job = null;
  renderPartPlan();
  $('pfGo').disabled = true;
  $('pfStep').textContent = '正在上传参考图…';
  $('pfStep').classList.add('busy');
  $('pfSum').hidden = true;
  $('pfResults').innerHTML = '';
  try {
    const job = await api('api/part-find', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ image: pf.image, note: $('pfNote').value.trim(), scope: pf.scope }) });
    if (seq === pf.seq) pollPartFind(job.id, seq);
  } catch (e) {
    if (seq !== pf.seq) return;
    $('pfStep').textContent = e.message;
    $('pfStep').classList.remove('busy');
    $('pfGo').disabled = false;
    $('pfResults').innerHTML = `<div class="pf-empty">${esc(e.message)}</div>`;
  }
}

async function pollPartFind(id, seq) {
  let job;
  try { job = await api('api/part-find?id=' + encodeURIComponent(id)); } catch (e) { job = { status: 'error', error: e.message }; }
  if (seq !== pf.seq) return;
  pf.job = job;
  const done = job.status === 'done' || job.status === 'error';
  $('pfStep').textContent = job.status === 'error' ? job.error : job.step || (job.status === 'done' ? pfDoneText(job) : '');
  $('pfStep').classList.toggle('busy', !done);
  $('pfStep').classList.toggle('bad', job.status === 'error');
  renderPartSummary(job);
  renderPartResults(job);
  if (done) $('pfGo').disabled = false;
  else pf.timer = setTimeout(() => pollPartFind(id, seq), 1200);
}

function pfDoneText(job) {
  const n = (job.results || []).reduce((s, r) => s + r.items.length, 0);
  return `找完了：${(job.results || []).length} 个部位，库里找到 ${n} 个候选` + (job.profiles ? '' : '。本次库内候选按标题和 BOOTH 商品资料匹配，建立部位档案可以提高准确度。');
}

function renderPartSummary(job) {
  if (!job.summary) { $('pfSum').hidden = true; return; }
  const chips = [...(job.colors || []), ...(job.style || [])].map((w) => `<span class="pf-chip">${esc(w)}</span>`).join('');
  $('pfSum').innerHTML = `<p>${esc(job.summary)}</p>${chips ? `<div class="pf-chips">${chips}</div>` : ''}`;
  $('pfSum').hidden = false;
}

const pfKey = (r) => r.part;

function pfScore(h) {
  const pct = Math.round(Math.max(0, Math.min(1, h.score)) * 100);
  return `<span class="pf-score" title="像不像：${pct} 分（AI 对着参考图看封面的分为主，加上特征对上的多少）"><i style="width:${pct}%"></i></span>`;
}

function pfBadges(h, part) {
  const out = [];
  if (h.split) out.push(`<span class="pf-tag ok" title="这个素材里${esc(part)}是单独的物体，可以只留下它">${esc(part)}可单独用</span>`);
  else if (h.whole) out.push('<span class="pf-tag warn" title="从档案看不出分件：可能要整个用，拆不出单独的部位">可能不分件</span>');
  if (h.noProfile) out.push('<span class="pf-tag" title="这个素材还没有部位档案，只按名字找到的">只按名字</span>');
  if (h.owned) out.push('<span class="pf-tag ok">已购</span>');
  if (h.inLib) out.push('<span class="pf-tag ok">库里有</span>');
  return out.join('');
}

function pfCard(r, h, i, store) {
  const picked = pf.picks[pfKey(r)];
  const on = picked && (store ? picked.url === h.url : picked.id === h.id);
  const img = store ? (h.thumb ? `<img src="${esc(catalogLink(h.thumb))}" alt="" loading="lazy" referrerpolicy="no-referrer">` : '<span class="pf-noimg">无图</span>')
    : h.cover ? `<img src="${thumbURL(h, h.cover, 320)}" alt="" loading="lazy">` : '<span class="pf-noimg">无封面</span>';
  const sub = store ? [h.price, h.shop].filter(Boolean).map(esc).join(' · ') : esc(h.summary || '');
  return `<div class="pf-card${on ? ' picked' : ''}" style="--i:${i}" data-pf-part="${esc(r.part)}" data-pf-${store ? 'store' : 'item'}="${i}">
    <button class="pf-open" type="button" title="${store ? '在 BOOTH 商店里看这个商品' : '打开素材详情'}">${img}</button>
    <div class="pf-info">
      <b title="${esc(h.title)}">${esc(h.title)}</b>
      ${pfScore(h)}
      ${h.reason ? `<p class="pf-why">${esc(h.reason)}</p>` : sub ? `<p class="pf-why">${sub}</p>` : ''}
      ${h.matched?.length ? `<p class="pf-match">对上：${h.matched.map(esc).join('、')}</p>` : ''}
      <div class="pf-tags">${pfBadges(h, r.part)}</div>
      <button class="btn pf-pick" type="button" aria-pressed="${on ? 'true' : 'false'}">${on ? '✓ 已选' : '选这个'}</button>
    </div>
  </div>`;
}

function renderPartResults(job) {
  const box = $('pfResults');
  const results = job.results || [];
  if (!results.length) {
    if (job.status === 'error') box.innerHTML = `<div class="pf-empty">${esc(job.error || '没找成')}</div>`;
    else if (!box.querySelector('.pf-wait')) box.innerHTML = '<div class="pf-empty pf-wait"><span class="pf-spin"></span>AI 正在看参考图…</div>';
    return;
  }
  const open = new Set([...box.querySelectorAll('details.pf-more[open]')].map((d) => d.dataset.part));
  const was = new Set([...box.querySelectorAll('.pf-part[data-ready]')].map((s) => s.dataset.part));
  box.innerHTML = results.map((r) => {
    const ready = r.items !== undefined && r.items !== null;
    const tags = (r.tags || []).map((t) => `<span class="pf-chip">${esc(t)}</span>`).join('');
    const head = `<header class="pf-part-head"><h3>${esc(r.part)}</h3><span class="pf-desc">${esc(r.desc || '')}</span><span class="pf-chips">${tags}</span>
      ${r.search && can('booth') ? `<button class="btn pf-booth" type="button" data-pf-search="${esc(r.search)}" title="在 BOOTH 商店里搜「${esc(r.search)}」">BOOTH 搜「${esc(r.search)}」</button>` : ''}</header>`;
    if (!ready) return `<section class="pf-part" data-part="${esc(r.part)}">${head}<div class="pf-wait-row"><span class="pf-spin"></span>正在找、让 AI 对着参考图挑…</div></section>`;
    const items = r.items.length ? r.items.map((h, i) => pfCard(r, h, i, false)).join('') : '<p class="pf-none">库里没找到像的</p>';
    const store = (r.store || []).length ? `<details class="pf-more" data-part="${esc(r.part)}"${open.has(r.part) ? ' open' : ''}><summary>BOOTH 商店里的 ${r.store.length} 个</summary><div class="pf-grid">${r.store.map((h, i) => pfCard(r, h, i, true)).join('')}</div></details>` : '';
    return `<section class="pf-part${was.has(r.part) ? '' : ' fresh'}" data-part="${esc(r.part)}" data-ready>${head}${r.note ? `<p class="pf-note">${esc(r.note)}</p>` : ''}<div class="pf-grid">${items}</div>${store}</section>`;
  }).join('');
}

function pfHit(el) {
  const card = el.closest('.pf-card');
  if (!card || !pf.job) return null;
  const r = (pf.job.results || []).find((x) => x.part === card.dataset.pfPart);
  if (!r) return null;
  const store = card.dataset.pfStore !== undefined;
  const h = store ? r.store[Number(card.dataset.pfStore)] : r.items[Number(card.dataset.pfItem)];
  return h && { r, h, store };
}

function renderPartPlan() {
  const rows = (pf.job?.results || []).filter((r) => pf.picks[pfKey(r)]);
  $('pfPlan').hidden = !rows.length;
  $('pfPlanList').innerHTML = rows.map((r) => {
    const h = pf.picks[pfKey(r)];
    return `<li><b>${esc(r.part)}</b><span title="${esc(h.title)}">${esc(h.title)}</span><small>${h.url ? (h.inLib || h.owned ? 'BOOTH · 已有' : 'BOOTH · 还没有') : '库里'}</small><button type="button" class="pf-unpick" data-pf-unpick="${esc(r.part)}" aria-label="不要这个">×</button></li>`;
  }).join('');
}

function partPlanText() {
  const job = pf.job;
  const lines = [`照图拼装清单${job?.summary ? `（参考：${job.summary}）` : ''}`];
  for (const r of job?.results || []) {
    const h = pf.picks[pfKey(r)];
    if (!h) continue;
    const where = h.url ? `BOOTH ${h.url}${h.inLib || h.owned ? '（已有）' : '（还没有）'}` : `素材库「${h.title}」`;
    lines.push(`- ${r.part}：${h.url ? `「${h.title}」` : ''}${where}——要的是：${r.desc || (r.tags || []).join('、')}`);
  }
  lines.push('每个素材只留下对应的部位，其他部分关掉；颜色统一成参考图的样子。');
  return lines.join('\n');
}

function bindPartFind() {
  bindBoothLens();
  $('partFindBtn').hidden = isGuestUser();
  $('partFindBtn').addEventListener('click', openPartFind);
  document.querySelectorAll('[data-close-partfind]').forEach((el) => el.addEventListener('click', closePartFind));
  $('pfFile').addEventListener('change', (e) => { if (e.target.files[0]) setPartFindImage(e.target.files[0]); e.target.value = ''; });
  $('pfDrop').addEventListener('keydown', (e) => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); $('pfFile').click(); } });
  $('pfDrop').addEventListener('dragover', (e) => { e.preventDefault(); $('pfDrop').classList.add('over'); });
  $('pfDrop').addEventListener('dragleave', () => $('pfDrop').classList.remove('over'));
  $('pfDrop').addEventListener('drop', (e) => {
    e.preventDefault();
    $('pfDrop').classList.remove('over');
    const f = [...(e.dataTransfer?.files || [])].find((x) => x.type.startsWith('image/'));
    if (f) setPartFindImage(f);
  });
  document.addEventListener('paste', (e) => {
    if ($('partFindDialog').hidden || e.target === $('pfNote') || e.target === $('pfLensKey')) return;
    const f = [...(e.clipboardData?.files || [])].find((x) => x.type.startsWith('image/'));
    if (f) { e.preventDefault(); setPartFindImage(f); }
  });
  $('pfScope').addEventListener('click', (e) => {
    const b = e.target.closest('[data-pf-scope]');
    if (!b) return;
    pf.scope = b.dataset.pfScope;
    for (const x of $('pfScope').children) x.setAttribute('aria-pressed', String(x === b));
  });
  $('pfGo').addEventListener('click', startPartFind);
  $('pfNote').addEventListener('keydown', (e) => { if (e.key === 'Enter' && (e.ctrlKey || e.metaKey)) startPartFind(); });
  $('pfProfileBtn').addEventListener('click', startPartProfiles);
  $('pfPlanCopy').addEventListener('click', async () => {
    try { await navigator.clipboard.writeText(partPlanText()); toast('已复制拼装清单，可以贴给 AI 改模'); } catch { toast('复制失败，浏览器不让写剪贴板'); }
  });
  $('pfPlanList').addEventListener('click', (e) => {
    const b = e.target.closest('[data-pf-unpick]');
    if (!b) return;
    delete pf.picks[b.dataset.pfUnpick];
    renderPartPlan();
    if (pf.job) renderPartResults(pf.job);
  });
  $('pfResults').addEventListener('click', async (e) => {
    const search = e.target.closest('[data-pf-search]');
    if (search) { await openStoreBrowser(); $('catalogQuery').value = search.dataset.pfSearch; searchCatalog(); return; }
    const hit = pfHit(e.target);
    if (!hit) return;
    const { r, h, store } = hit;
    if (e.target.closest('.pf-pick')) {
      const cur = pf.picks[pfKey(r)];
      if (cur === h) delete pf.picks[pfKey(r)]; else pf.picks[pfKey(r)] = h;
      renderPartPlan();
      renderPartResults(pf.job);
      if (pf.picks[pfKey(r)] && !pfCalm()) {
        const li = [...$('pfPlanList').children].find((x) => x.querySelector('b')?.textContent === r.part);
        li?.classList.add('fresh');
      }
      return;
    }
    if (e.target.closest('.pf-open')) {
      if (!store) openItemById(h.id);
      else if (h.inLib) openItemById(h.inLib);
      else if (can('booth')) openStoreBrowser({ title: h.title, booth: h.booth, boothName: h.title });
      else window.open(h.url, '_blank', 'noopener');
    }
  });
}
