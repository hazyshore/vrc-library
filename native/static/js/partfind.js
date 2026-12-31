// 照图找件（native/partfind.go）：发一张参考图，AI 拆成部位，每个部位分别在库里和 BOOTH 上找像的。
// 每个部位可以「选这个」，图下排出拼装清单，复制成文字贴给 AI 改模。
// 参考图在页面里先缩到 1280 像素宽的 JPEG 再发；结果只在服务器内存里放一小时，这里也只放在内存里。

const pf = { image: '', scope: '', job: null, timer: 0, seq: 0, picks: Object.create(null), profTimer: 0, rows: [], hidden: new Set(), expanded: new Set(), frame: 0 };

function openPartFind() {
  if (isGuestUser()) { toast(uiText('访客不能用照图找件')); return; }
  $('partFindDialog').hidden = false;
  document.body.style.overflow = 'hidden';
  loadPartProfiles();
  loadBoothLensSettings();
  schedulePartLines();
  if (!pf.image) $('pfDrop').focus();
}

function closePartFind() {
  $('partFindDialog').hidden = true;
  document.body.style.overflow = '';
  $('pfLensKey').value = $('pfLensPersonal').value = '';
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
    img.onerror = () => { URL.revokeObjectURL(url); reject(new Error(uiText('这张图打不开，换一张试试'))); };
    img.src = url;
  });
}

async function setPartFindImage(file) {
  if (!file || !file.type.startsWith('image/')) { toast(uiText('请选一张图片')); return; }
  try {
    pf.image = await pfShrink(file);
  } catch (e) { toast(e.message); return; }
  $('pfRef').src = pf.image;
  resetBoothLensImage();
  ++pf.seq;
  clearTimeout(pf.timer);
  pf.job = null;
  pf.hidden.clear();
  pf.expanded.clear();
  pf.picks = Object.create(null);
  $('pfStep').textContent = '';
  $('pfStep').classList.remove('busy', 'bad');
  $('pfSum').hidden = true;
  renderPartPlan();
  renderPartResults();
  $('pfBody').scrollTop = 0;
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
    $('pfProfile').textContent = running ? uiText`正在建部位档案 ${job.done}/${job.total}` : st.total ? uiText`部位档案 ${st.done}/${st.total}` : '';
    $('pfProfile').title = st.total ? uiText('部位档案能提高库内匹配准确度。可以直接开始找，未建档的素材按标题和 BOOTH 商品资料匹配。') : '';
    $('pfProfileBtn').hidden = running || !st.total || st.done >= st.total;
    $('pfProfileBtn').textContent = st.done ? uiText('继续建档案') : uiText('建部位档案');
    if (job && job.skipped) $('pfProfile').textContent += uiText` · ${running ? uiText('已跳过') : uiText('本轮跳过')} ${job.skipped} 个${running ? '' : uiText('，可继续重试')}`;
    if (job && job.error && !running) $('pfProfile').textContent += uiText(' · 上次中断：') + job.error;
    if (running && !$('partFindDialog').hidden) pf.profTimer = setTimeout(loadPartProfiles, 2500);
  } catch { $('pfProfile').textContent = ''; $('pfProfileBtn').hidden = true; }
}

async function startPartProfiles() {
  const btn = $('pfProfileBtn');
  btn.disabled = true;
  try {
    const out = await api('api/part-find?profiles=1', { method: 'POST' });
    toast(uiText`开始建部位档案：这次看 ${out.job.total} 个，可以关掉窗口，后台会接着做`);
  } catch (e) { toast(e.message); }
  btn.disabled = false;
  loadPartProfiles();
}

async function startPartFind() {
  if (!pf.image) { $('pfFile').click(); return; }
  if ($('pfGo').disabled) return;
  pfLens.instances = [];
  if (!$('pfLensGo').disabled) searchBoothLens();
  else if (!pfLens.request) boothLensStatus('');
  const seq = ++pf.seq;
  clearTimeout(pf.timer);
  pf.picks = Object.create(null);
  pf.hidden.clear();
  pf.expanded.clear();
  pf.job = null;
  renderPartPlan();
  $('pfGo').disabled = true;
  $('pfStep').textContent = uiText('正在上传参考图…');
  $('pfStep').classList.add('busy');
  $('pfSum').hidden = true;
  $('pfStep').classList.remove('bad');
  renderPartResults();
  try {
    const job = await api('api/part-find', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ image: pf.image, note: $('pfNote').value.trim(), scope: pf.scope }) });
    if (seq === pf.seq) pollPartFind(job.id, seq);
  } catch (e) {
    if (seq !== pf.seq) return;
    $('pfStep').textContent = e.message;
    $('pfStep').classList.remove('busy');
    $('pfGo').disabled = false;
    $('pfStep').classList.add('bad');
    renderPartResults();
  }
}

async function pollPartFind(id, seq) {
  let job;
  try { job = await api('api/part-find?id=' + encodeURIComponent(id)); } catch (e) { job = { status: 'error', error: e.message }; }
  if (seq !== pf.seq) return;
  const previous = pf.job;
  pf.job = job;
  const done = job.status === 'done' || job.status === 'error';
  $('pfStep').textContent = job.status === 'error' ? job.error : job.step || (job.status === 'done' ? pfDoneText(job) : '');
  $('pfStep').classList.toggle('busy', !done);
  $('pfStep').classList.toggle('bad', job.status === 'error');
  if (done) $('pfGo').disabled = false;
  // 部位搜索逐个完成，进度未变化时保留当前焦点、展开的说明和图片。
  if (done || previous?.status !== job.status || job.results?.some((r, i) => r.items && !previous?.results?.[i]?.items)) {
    renderPartSummary(job);
    renderPartResults();
  }
  if (!done) pf.timer = setTimeout(() => pollPartFind(id, seq), 1200);
}

function pfDoneText(job) {
  const n = (job.results || []).reduce((s, r) => s + (r.items?.length || 0), 0);
  return uiText`默认 · ${(job.results || []).length} 个部位，库内 ${n} 个候选` + (job.profiles ? '' : uiText('（未建档，按标题和商品资料匹配）'));
}

function renderPartSummary(job) {
  if (!job.summary) { $('pfSum').hidden = true; return; }
  const chips = [...(job.colors || []), ...(job.style || [])].map((w) => `<span class="pf-chip">${esc(w)}</span>`).join('');
  $('pfSum').innerHTML = `<p>${esc(job.summary)}</p>${chips ? `<div class="pf-chips">${chips}</div>` : ''}`;
  $('pfSum').hidden = false;
}

function pfBadges(h, part) {
  const out = [];
  if (h.split) out.push(uiMarkup`<span class="pf-tag ok" title="这个素材里${esc(part)}是单独的物体，可以只留下它">${esc(part)}可单独用</span>`);
  else if (h.whole) out.push(uiMarkup('<span class="pf-tag warn" title="从档案看不出分件：可能要整个用，拆不出单独的部位">可能不分件</span>'));
  if (h.noProfile) out.push(uiMarkup('<span class="pf-tag" title="这个素材还没有部位档案，只按名字找到的">只按名字</span>'));
  if (h.owned) out.push(uiMarkup('<span class="pf-tag ok">已购</span>'));
  if (h.inLib) out.push(uiMarkup('<span class="pf-tag ok">库里有</span>'));
  return out.join('');
}

// 将 Lens 的大类与默认拆出的细分部位对齐。不同检测框（例如左右鞋）各自保留。
const pfGroups = {
  whole: '主衣装', onepiece: '连衣裙', hair: '头发', upper: '上衣', lower: '下装', outer: '外套', dress: '连衣裙',
  shoe: '鞋', shoes: '鞋', footwear: '鞋', accessory: '配饰', accessories: '配饰', acc: '配饰', socks: '袜子',
};
const pfColors = ['#238e89', '#e35c43', '#8754db', '#d68718', '#d84489', '#169769'];
const pfHair = ['前发', '后发', '马尾', '侧发', '头发'];

function pfCenterPoint(box) {
  if (box?.length !== 4 || !box.every(n => Number.isFinite(n) && n >= 0 && n <= 1) ||
      box[2] <= box[0] || box[3] <= box[1]) return;
  return [(box[0] + box[2]) / 2, (box[1] + box[3]) / 2];
}

function pfRows() {
  const rows = (pf.job?.results || []).map(r => ({ ...r }));
  const extra = [];
  // 两路并行请求时先显示默认结果，避免 Lens 先返回时用户看到的卡片随后改名或移位。
  const instances = $('pfStep').classList.contains('busy') && !rows.some(r => r.items) ? [] : pfLens.instances;
  const counts = new Map(rows.map(r => [r.part, 1]));
  // 优先配对同名部位，避免「主衣装」占用「上衣」等细部框。
  const parts = instances.map(x => {
    const category = x.pool === 'hair' ? '头发' : x.pool === 'accessories' ? '配饰' : '衣装';
    const part = x.group === 'custom' ? '框选' + category : Object.hasOwn(pfGroups, x.group) ? pfGroups[x.group] : category;
    return { part, point: pfCenterPoint(x.box), hits: x.hits, primary: x.tier === 'primary' };
  });
  for (const lens of parts) {
    let row = rows.find(r => !r.lens && r.part === lens.part);
    if (!row && (lens.part === '头发' || lens.part === '主衣装')) {
      const names = lens.part === '头发' ? pfHair : ['上衣', '连衣裙', '外套'];
      row = rows.find(r => !r.lens && names.includes(r.part) && !parts.some(p => p.part === r.part));
    }
    if (!row) {
      const n = (counts.get(lens.part) || 0) + 1;
      counts.set(lens.part, n);
      row = { part: lens.part + (n > 1 ? ' #' + n : ''), lensOnly: true };
      extra.push(row);
    }
    row.lens = lens;
    if (row.part === lens.part || !row.point) row.point = lens.point || row.point;
  }
  return [...rows, ...extra].map((r, i) => ({
    ...r, color: pfColors[i % pfColors.length],
    primary: r.lens?.primary || pfHair.includes(r.part) || ['主衣装', '上衣', '连衣裙', '外套', '下装'].includes(r.part),
  }));
}

function pfCard(r, h, i, source) {
  const store = source !== 'items', lens = source === 'lens';
  const mixed = !lens && r.items.length && r.store?.length;
  const picked = pf.picks[r.part];
  const on = picked?.source === source && (store ? picked.hit.url === h.url : picked.hit.id === h.id);
  const src = store ? h.thumb && catalogLink(h.thumb) : h.cover && thumbURL(h, h.cover, 320);
  const img = src ? `<img src="${esc(src)}" alt="" loading="lazy" referrerpolicy="no-referrer">` : uiMarkup('<span class="pf-noimg">无封面</span>');
  const sub = h.reason || (store ? [h.price, h.shop].filter(Boolean).join(' · ') : h.summary);
  const score = lens ? uiText('相似度 ') + Number(h.score).toFixed(2) : Math.round(h.score * 100) + uiText(' 分');
  const detail = [score, sub, h.matched?.length && uiText('对上：') + h.matched.join('、')].filter(Boolean).join('\n');
  return uiMarkup`<article class="pf-card${on ? ' picked' : ''}" data-source="${source}" data-index="${i}" title="${esc(h.title)}&#10;${esc(detail)}">
    <div class="pf-cover">
      <button class="pf-open" type="button" aria-label="打开 ${esc(h.title)}">${img}
        <span class="pf-rank">#${i + 1}${mixed ? (store ? uiMarkup('<span> 商店</span>') : uiMarkup('<span> 库内</span>')) : ''}</span>
        ${h.hearts ? `<span class="pf-hearts">♥ ${Number(h.hearts).toLocaleString(uiLanguage)}</span>` : ''}
      </button>
      <button class="pf-pick" type="button" aria-pressed="${on}" title="${on ? uiText('取消选择') : uiText('加入拼装清单')}" aria-label="选择 ${esc(h.title)}">
        <svg viewBox="0 0 16 16" aria-hidden="true"><path d="${on ? 'M3 8l3 3 7-7' : 'M3 8h10M8 3v10'}"/></svg>
      </button>
    </div>
    <div class="pf-info">
      <details><summary>${esc(h.title)}</summary><p>${esc(detail)}</p></details>
      <div class="pf-tags">${pfBadges(h, r.part)}</div>
    </div>
  </article>`;
}

function pfGrid(r, entries, limit, source) {
  const key = source + ':' + r.part;
  const expanded = pf.expanded.has(key);
  const cards = entries.slice(0, expanded ? entries.length : limit).map(([h, i, from]) => pfCard(r, h, i, from));
  const lens = source === 'lens';
  const label = lens ? 'BOOTH Lens' : uiText('默认');
  const info = lens ? (r.lens.part === r.part ? '' : r.lens.part)
    : [r.items.length && uiText`库内 ${r.items.length}`, r.store?.length && uiText`商店 ${r.store.length}`].filter(Boolean).join(' · ');
  const action = expanded ? uiText('收起') : uiText('展开其余 ') + (entries.length - limit) + uiText(' 个');
  const more = entries.length > limit ? `<button class="pf-more" type="button" data-more="${esc(key)}" aria-expanded="${expanded}"
      title="${action}" aria-label="${esc(r.part)} · ${label} · ${action}">${expanded ? uiText('收起') : '+' + (entries.length - limit)}</button>` : '';
  return `<div class="${lens ? 'pf-supplement' : 'pf-default'}">
    <div class="pf-source"><b>${lens ? '<span>BOOTH </span>Lens' : label}</b>${info ? `<small>${esc(info)}</small>` : ''}${more}</div>
    ${!lens && r.note ? `<p class="pf-note">${esc(r.note)}</p>` : ''}
    ${entries.length ? `<div class="pf-grid">${cards.join('')}</div>` : `<p class="pf-none">${lens ? uiText('没有匹配商品') : uiText('库里没找到像的')}</p>`}
  </div>`;
}

function pfSection(r, order) {
  const title = `<header class="pf-part-head"><h3>${esc(r.part)}</h3>
    ${r.desc ? `<span class="pf-desc">${esc(r.desc)}</span>` : ''}
    ${r.search && can('booth') ? uiMarkup`<button class="text-btn pf-booth" type="button" data-pf-search="${esc(r.search)}" title="在 BOOTH 搜「${esc(r.search)}」">BOOTH ↗</button>` : ''}
    ${r.tags?.length ? `<span class="pf-chips">${r.tags.map(t => `<span class="pf-chip">${esc(t)}</span>`).join('')}</span>` : ''}
  </header>`;
  let normal = '';
  if (!r.lensOnly) {
    const entries = [...(r.items || []).map((h, i) => [h, i, 'items']), ...(r.store || []).map((h, i) => [h, i, 'store'])];
    normal = r.items ? pfGrid(r, entries, 4, 'default') : uiMarkup('<p class="pf-wait-row"><span class="pf-spin"></span>正在找相似款…</p>');
  }
  const lens = r.lensOnly || r.items ? r.lens : null;
  const supplement = lens ? pfGrid(r, lens.hits.map((h, i) => [h, i, 'lens']), r.lensOnly ? 4 : 2, 'lens') : '';
  return `<section class="pf-part" style="--part:${r.color};--order:${order}" data-part="${esc(r.part)}">${title}<div class="pf-groups">${normal}${supplement}</div></section>`;
}

function renderPartResults() {
  pf.rows = pfRows();
  const visible = pf.rows.filter(r => !pf.hidden.has(r.part));
  $('pfResults').classList.toggle('has-parts', !!pf.rows.length);
  $('pfEmpty').hidden = !!pf.rows.length;
  $('pfParts').hidden = !pf.rows.length;
  $('pfParts').innerHTML = pf.rows.map(r =>
    `<button type="button" style="--part:${r.color}" aria-pressed="${!pf.hidden.has(r.part)}" data-toggle="${esc(r.part)}">${esc(r.part)} <small>${(r.items?.length || 0) + (r.store?.length || 0) + (r.lens?.hits.length || 0)}</small></button>`).join('') +
    (pf.rows.some(r => r.primary) && pf.rows.some(r => !r.primary) ? uiMarkup('<button type="button" data-all="primary">只看主件</button>') : '') +
    uiMarkup('<button type="button" data-all="show">全选</button><button type="button" data-all="hide">清空</button>');
  const rails = [[], []];
  const pins = [];
  for (const [i, r] of visible.entries()) {
    rails[i % 2].push(pfSection(r, i));
    if (r.point) pins.push(uiMarkup`<button type="button" class="pf-pin" style="--part:${r.color};left:${100*r.point[0]}%;top:${100*r.point[1]}%" data-pin="${esc(r.part)}" aria-label="查看${esc(r.part)}"></button>`);
  }
  $('pfLeft').innerHTML = rails[0].join('');
  $('pfRight').innerHTML = rails[1].join('');
  $('pfPins').innerHTML = pins.join('');
  schedulePartLines();
}

function schedulePartLines() {
  if (pf.frame) return;
  pf.frame = requestAnimationFrame(() => {
    pf.frame = 0;
    const svg = $('pfLines');
    if (!svg.getClientRects().length) return;
    const box = svg.getBoundingClientRect();
    const pins = new Map([...$('pfPins').children].map(pin => [pin.dataset.pin, pin]));
    const paths = [];
    for (const el of $('pfResults').querySelectorAll('.pf-part')) {
      const pin = pins.get(el.dataset.part);
      if (!pin) continue;
      const from = pin.getBoundingClientRect(), to = el.querySelector('h3').getBoundingClientRect();
      const left = el.parentElement === $('pfLeft');
      const x = from.left + from.width / 2 - box.left, y = from.top + from.height / 2 - box.top;
      const end = (left ? el.getBoundingClientRect().right : el.getBoundingClientRect().left) - box.left;
      const h = to.top + to.height / 2 - box.top;
      const d = left ? 10 : -10;
      // 远处的卡片先沿参考图边缘走线，避开下方的筛选和拼装清单。
      const bend = end + d * 2;
      const start = Math.abs(h - y) > 120 ? end + Math.sign(d) * Math.min(70, Math.abs(end - x)) : x;
      paths.push(`<g data-line="${esc(el.dataset.part)}" style="color:${pin.style.getPropertyValue('--part')}">
        <path d="M${x} ${y} H${start} C${bend} ${y} ${bend} ${h} ${end+d} ${h}"/>
        <path fill="currentColor" stroke="none" d="M${end} ${h}l${d} -5v10Z"/></g>`);
    }
    svg.innerHTML = paths.join('');
  });
}

function renderPartPlan() {
  const rows = Object.values(pf.picks);
  $('pfPlan').hidden = !rows.length;
  $('pfPlanList').innerHTML = rows.map((r) => {
    const h = r.hit;
    return uiMarkup`<li><b>${esc(r.part)}</b><span title="${esc(h.title)}">${esc(h.title)}</span><small>${h.url ? (h.inLib || h.owned ? uiText('BOOTH · 已有') : uiText('BOOTH · 还没有')) : uiText('库里')}</small><button type="button" class="pf-unpick" data-pf-unpick="${esc(r.part)}" aria-label="不要这个">×</button></li>`;
  }).join('');
}

function partPlanText() {
  const job = pf.job;
  const lines = [uiText`照图拼装清单${job?.summary ? uiText`（参考：${job.summary}）` : ''}`];
  for (const r of Object.values(pf.picks)) {
    const h = r.hit;
    const where = h.url ? `BOOTH ${h.url}${h.inLib || h.owned ? uiText('（已有）') : uiText('（还没有）')}` : uiText`素材库「${h.title}」`;
    lines.push(uiText`- ${r.part}：${h.url ? `「${h.title}」` : ''}${where}——要的是：${r.desc || r.part}`);
  }
  lines.push(uiText('每个素材只留下对应的部位，其他部分关掉；颜色统一成参考图的样子。'));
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
    if ($('partFindDialog').hidden || e.target.matches('textarea, input')) return;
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
    try { await navigator.clipboard.writeText(partPlanText()); toast(uiText('已复制拼装清单，可以贴给 AI 改模')); } catch { toast(uiText('复制失败，浏览器不让写剪贴板')); }
  });
  $('pfPlanList').addEventListener('click', (e) => {
    const b = e.target.closest('[data-pf-unpick]');
    if (!b) return;
    delete pf.picks[b.dataset.pfUnpick];
    renderPartPlan();
    renderPartResults();
  });
  $('pfParts').addEventListener('click', e => {
    const b = e.target.closest('button');
    if (!b) return;
    const key = b.dataset.toggle;
    if (b.dataset.all === 'primary') pf.hidden = new Set(pf.rows.filter(r => !r.primary).map(r => r.part));
    else if (b.dataset.all) pf.hidden = new Set(b.dataset.all === 'hide' ? pf.rows.map(r => r.part) : []);
    else if (pf.hidden.has(key)) pf.hidden.delete(key);
    else pf.hidden.add(key);
    renderPartResults();
    [...$('pfParts').children].find(x => x.dataset.toggle === key && x.dataset.all === b.dataset.all)?.focus({ preventScroll: true });
  });
  $('pfBody').addEventListener('scroll', schedulePartLines, { passive: true });
  $('pfResults').addEventListener('toggle', schedulePartLines, true);
  const observer = new ResizeObserver(schedulePartLines);
  for (const id of ['pfResults', 'pfPicture', 'pfLeft', 'pfRight']) observer.observe($(id));
  $('pfResults').addEventListener('click', async e => {
    const search = e.target.closest('[data-pf-search]');
    if (search) { await openStoreBrowser(); $('catalogQuery').value = search.dataset.pfSearch; searchCatalog(); return; }
    const pin = e.target.closest('[data-pin]');
    if (pin) {
      const target = [...$('pfResults').querySelectorAll('.pf-part')].find(el => el.dataset.part === pin.dataset.pin);
      target?.querySelector('button')?.focus({ preventScroll: true });
      target?.scrollIntoView({ block: 'center', behavior: pfCalm() ? 'instant' : 'smooth' });
      return;
    }
    const more = e.target.closest('[data-more]');
    if (more) {
      const key = more.dataset.more;
      const oldTop = more.parentElement.getBoundingClientRect().top;
      if (pf.expanded.has(key)) pf.expanded.delete(key); else pf.expanded.add(key);
      renderPartResults();
      const button = [...$('pfResults').querySelectorAll('[data-more]')].find(x => x.dataset.more === key);
      if (button) {
        const newTop = button.parentElement.getBoundingClientRect().top;
        $('pfBody').scrollTop += newTop - Math.max(oldTop, $('pfBody').getBoundingClientRect().top);
        button.focus({ preventScroll: true });
      }
      return;
    }
    const card = e.target.closest('.pf-card');
    if (!card) return;
    const r = pf.rows.find(x => x.part === card.closest('.pf-part').dataset.part);
    const { source, index } = card.dataset;
    const h = (source === 'lens' ? r.lens.hits : r[source])[index];
    if (e.target.closest('.pf-pick')) {
      if (card.classList.contains('picked')) delete pf.picks[r.part];
      else pf.picks[r.part] = { hit: h, source, part: r.part, desc: r.desc || r.tags?.join('、') };
      renderPartPlan();
      renderPartResults();
      const section = [...$('pfResults').querySelectorAll('.pf-part')].find(el => el.dataset.part === r.part);
      section?.querySelector(`[data-source="${source}"][data-index="${index}"] .pf-pick`)?.focus({ preventScroll: true });
      if (pf.picks[r.part] && !pfCalm()) {
        const li = [...$('pfPlanList').children].find(x => x.querySelector('b')?.textContent === r.part);
        li?.classList.add('fresh');
      }
      return;
    }
    if (e.target.closest('.pf-open')) {
      if (source === 'items') openItemById(h.id);
      else if (h.inLib) openItemById(h.inLib);
      else if (can('booth')) openStoreBrowser({ title: h.title, booth: h.booth, boothName: h.title });
      else window.open(h.url, '_blank', 'noopener');
    }
  });
}
