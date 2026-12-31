'use strict';
// 类型与「检查…」筛选、窄屏滚动时收起顶栏。
// 页面按 index.html 里的顺序依次加载 js/ 下的各个文件，它们共用同一个全局作用域。

// 「全部 / 仅图片 / 收藏」与「检查…」下拉共用一个筛选
// 「质量检查」的各项直接从下拉选项里读，加新筛选时不用再改这里（之前漏了「无公开来源」，选了之后顶栏显示成没筛选）
function checkKinds() {
  return [...$('checkSelect').options].map((o) => o.value).filter(Boolean);
}

function knownKind(kind) {
  return kind === '' || checkKinds().includes(kind) || [...$('kindGroup').children].some((b) => b.dataset.kind === kind);
}

function syncKindControls() {
  if (!knownKind(state.kind)) { state.kind = ''; store.set('kind', ''); } // 不认识的旧值：回到「全部」
  const check = checkKinds().includes(state.kind);
  for (const b of $('kindGroup').children) b.setAttribute('aria-pressed', String(!check && b.dataset.kind === state.kind));
  $('checkSelect').value = check ? state.kind : '';
  $('checkSelect').classList.toggle('active', check);
  $('filterSelect').value = state.kind;
  $('filterSelect').classList.toggle('active', state.kind !== '');
}

function updateCheckCounts(s) {
  const counts = { problem: s.problems, dup: s.dupGroups, merge: s.mergeGroups, gone: s.goneCount, updated: s.updatedCount, nobooth: s.noBoothCount, nosource: s.noSourceCount, rename: s.renameCount, stray: s.strayCount };
  const labels = { problem: uiText('压缩包有问题'), dup: uiText('疑似重复'), merge: uiText('可合并补全'), gone: uiText('已下架'), updated: uiText('商品有更新'), nobooth: uiText('没有商品来源'), nosource: uiText('无公开来源'), rename: uiText('文件名不一致'), stray: uiText('残留图片') };
  for (const option of [...$('checkSelect').options, ...$('filterSelect').options]) {
    if (!(option.value in counts)) continue;
    const n = counts[option.value];
    option.textContent = n ? `${labels[option.value]}（${n.toLocaleString(uiLanguage)}）` : labels[option.value];
  }
}

// 「压缩包有问题」时，顺便列出没下载完的临时文件
function renderTemps(temps) {
  const box = $('tempNotice');
  box.hidden = !(state.kind === 'problem' && temps && temps.length);
  if (box.hidden) return;
  box.innerHTML = uiMarkup`另有 ${temps.length} 个没下载完的临时文件（浏览器下载中断留下的，素材列表里不显示）：<ul>${temps.slice(0, 50).map((t) => `<li>${esc(pathLabel(t.path))} · ${formatSize(t.size)}</li>`).join('')}</ul>`;
}

/* ---------- 窄屏：滚动时收起顶栏 ---------- */

// 手机、平板竖屏上顶栏盖在列表上面：往下滚动时收起，往上滚动或回到顶部时出现
function bindTopbarTuck(topbar) {
  const main = document.querySelector('.main');
  const narrow = window.matchMedia('(max-width: 860px)');
  const app = $('app');
  let last = 0;
  const show = () => app.classList.remove('tucked');
  main.addEventListener('scroll', () => {
    const top = main.scrollTop;
    if (main.dataset.keepTop || document.body.classList.contains('dragging-items')) {
      delete main.dataset.keepTop;
      last = top;
      return;
    }
    const delta = top - last;
    if (!narrow.matches || top < topbar.offsetHeight || !$('avatarPop').hidden || topbar.contains(document.activeElement) && document.activeElement.tagName === 'INPUT') {
      show();
    } else if (delta > 6) {
      app.classList.add('tucked');
    } else if (delta < -6) {
      show();
    }
    if (Math.abs(delta) > 6 || top < topbar.offsetHeight) last = top;
  }, { passive: true });
  narrow.addEventListener?.('change', show);
  topbar.addEventListener('focusin', show);
}
