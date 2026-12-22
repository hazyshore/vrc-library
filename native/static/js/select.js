'use strict';
// 顶栏的「质量检查…」和排序下拉、设置里的主题和推荐力度：系统自带的下拉列表是方块、改不了样式，有鼠标时换成自绘的菜单
// （圆角、阴影、选中打勾、数量单独靠右、可以带一行说明）。原来的 <select> 留着存值和发 change 事件，
// 其他代码照旧读写 $('sortSelect').value；触屏默认使用系统选择器，反馈窗口在各平台使用同一套菜单。
// 页面按 index.html 里的顺序依次加载 js/ 下的各个文件，它们共用同一个全局作用域。

const SELECT_CHECK = '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="m5 12.5 4.5 4.5L19 7.5"/></svg>';
const SELECT_CARET = '<svg viewBox="0 0 12 12" aria-hidden="true"><path d="M1.5 4 6 8.5 10.5 4"/></svg>';

function enhanceSelect(sel, { allowTouch = false } = {}) {
  if (!sel || sel.dataset.enhanced || (!allowTouch && !window.matchMedia('(hover: hover) and (pointer: fine)').matches)) return;
  sel.dataset.enhanced = '1';
  const box = document.createElement('div');
  box.className = 'fsel';
  box.id = sel.id + 'Box';
  box.innerHTML = `<button class="fsel-btn" type="button" aria-haspopup="listbox" aria-expanded="false" aria-label="${esc(sel.getAttribute('aria-label') || '')}"><span class="fsel-label"></span>${SELECT_CARET}</button><div class="fsel-menu" role="listbox" hidden></div>`;
  sel.before(box);
  box.appendChild(sel);
  sel.classList.add('fsel-native');
  sel.tabIndex = -1;
  sel.setAttribute('aria-hidden', 'true');
  const btn = box.querySelector('.fsel-btn');
  const menu = box.querySelector('.fsel-menu');

  // 「压缩包有问题（18）」→ 名称 + 数量
  const split = (text) => {
    const m = /^(.*?)（([\d,]+)）$/.exec(text.trim());
    return m ? [m[1], m[2]] : [text.trim(), ''];
  };
  const render = () => {
    const current = sel.options[sel.selectedIndex];
    btn.querySelector('.fsel-label').textContent = current ? (current.dataset.short || split(current.textContent)[0]) : '';
    btn.classList.toggle('active', sel.classList.contains('active'));
    btn.title = current && current.dataset.hint ? current.dataset.hint : '';
    if (menu.hidden) return;
    menu.innerHTML = [...sel.options].map((o, i) => {
      const [label, count] = split(o.textContent);
      const on = i === sel.selectedIndex;
      return `<button class="fsel-opt${on ? ' on' : ''}" type="button" role="option" aria-selected="${on}" data-i="${i}"${o.disabled ? ' disabled' : ''}>
        <span class="fsel-tick">${on ? SELECT_CHECK : ''}</span>
        <span class="fsel-text"><b>${esc(o.dataset.menu || label)}</b>${o.dataset.hint ? `<small>${esc(o.dataset.hint)}</small>` : ''}</span>
        ${count ? `<span class="fsel-count">${esc(count)}</span>` : ''}</button>`;
    }).join('');
  };
  const close = (focus) => {
    if (menu.hidden) return;
    menu.hidden = true;
    btn.setAttribute('aria-expanded', 'false');
    box.classList.remove('open');
    if (focus) btn.focus();
  };
  const open = () => {
    menu.hidden = false;
    btn.setAttribute('aria-expanded', 'true');
    box.classList.add('open');
    render();
    // 右边放不下时往左展开
    menu.classList.toggle('right', btn.getBoundingClientRect().left + menu.offsetWidth > window.innerWidth - 8);
    (menu.querySelector('.fsel-opt.on') || menu.querySelector('.fsel-opt:not([disabled])'))?.focus();
  };
  const pick = (i) => {
    close(true);
    if (i === sel.selectedIndex) return;
    sel.selectedIndex = i;
    sel.dispatchEvent(new Event('change', { bubbles: true }));
    render();
  };

  btn.addEventListener('click', () => (menu.hidden ? open() : close()));
  btn.addEventListener('keydown', (e) => {
    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') { e.preventDefault(); open(); }
  });
  menu.addEventListener('click', (e) => {
    const o = e.target.closest('.fsel-opt');
    if (o && !o.disabled) pick(Number(o.dataset.i));
  });
  menu.addEventListener('keydown', (e) => {
    const opts = [...menu.querySelectorAll('.fsel-opt:not([disabled])')];
    const at = opts.indexOf(document.activeElement);
    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      e.preventDefault();
      opts[(at + (e.key === 'ArrowDown' ? 1 : -1) + opts.length) % opts.length]?.focus();
    } else if (e.key === 'Escape') {
      e.preventDefault();
      e.stopPropagation();
      close(true);
    } else if (e.key === 'Tab') {
      close();
    }
  });
  document.addEventListener('pointerdown', (e) => { if (!box.contains(e.target)) close(); });
  window.addEventListener('resize', () => close());
  box.closest('dialog')?.addEventListener('close', () => close());

  // 代码里改了值（如「随机浏览」把排序设成随机）、改了选项文字（数量）或 active 样式时同步显示
  const proto = Object.getOwnPropertyDescriptor(HTMLSelectElement.prototype, 'value');
  Object.defineProperty(sel, 'value', {
    configurable: true,
    get() { return proto.get.call(this); },
    set(v) { proto.set.call(this, v); render(); },
  });
  new MutationObserver(render).observe(sel, { subtree: true, childList: true, characterData: true, attributes: true, attributeFilter: ['class'] });
  sel.addEventListener('change', render);
  render();
}

function bindSelects() {
  enhanceSelect($('checkSelect'));
  enhanceSelect($('sortSelect'));
  enhanceSelect($('themeSelect'));
  enhanceSelect($('suggestLevelSelect'));
  enhanceSelect($('contribTrendWho'));
  enhanceSelect($('feedbackType'), { allowTouch: true });
}
