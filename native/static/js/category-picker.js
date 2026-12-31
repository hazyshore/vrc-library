'use strict';

// Single destinations and checkbox settings share the tree. Expanding a row
// never changes the selection, including when its descendants are inherited.
function mountCategoryPicker({list, tools, nodes, chosen, multiple, attr, showCounts, rules, iconFor, expanded = new Set(), onChange}) {
  for (const p of chosen) {
    for (let i = p.indexOf('/'); i !== -1; i = p.indexOf('/', i + 1)) expanded.add(p.slice(0, i));
  }
  const [expandAll, collapseAll] = tools.querySelectorAll('button');
  list.classList.add('dirpick-list', 'foldable');
  tools.hidden = !nodes.some(node => node.children?.length);

  function render(focusSelector) {
    const rows = [];
    let anyOpen = false, anyClosed = false;
    function walk(branch, depth, inherited) {
      for (const node of branch) {
        const p = esc(node.path), name = esc(node.name);
        const selected = chosen.has(node.path) || inherited;
        const count = showCounts && (multiple || node.count) ? `<span class="num">${(node.count || 0).toLocaleString(uiLanguage)}</span>` : '';
        const rule = rules && planRule(node.name);
        let toggle = '<span class="twisty leaf" aria-hidden="true"></span>';
        if (node.children?.length) {
          const open = expanded.has(node.path);
          if (open) anyOpen = true; else anyClosed = true;
          toggle = `<button type="button" class="twisty" data-dir-toggle="${p}" aria-expanded="${open}" aria-label="${open ? uiText('收起') : uiText('展开')} ${name}">${ICON.chevron}</button>`;
        }
        const row = multiple
          ? `<label class="${inherited ? 'inherit' : ''}"><input type="checkbox" ${attr}="${p}"${selected ? ' checked' : ''}${inherited ? ' disabled' : ''}><span class="name">${name}</span>${count}</label>`
          : `<button type="button" class="dirpick-choice${selected ? ' current' : ''}" ${attr}="${p}" aria-pressed="${selected}"><span class="dirpick-mark" aria-hidden="true"></span>${iconFor ? iconFor(node) : ''}<span class="name">${name}${rule ? uiMarkup`<small class="rule">放：${esc(rule)}</small>` : ''}</span>${count}</button>`;
        rows.push(`<li style="--depth:${depth}">${toggle}${row}</li>`);
        if (node.children?.length && expanded.has(node.path)) walk(node.children, depth + 1, multiple && selected);
      }
    }
    walk(nodes, 0, false);
    const scrollTop = list.scrollTop;
    list.innerHTML = rows.join('') || uiMarkup('<li class="move-empty">没有可选的分类</li>');
    list.scrollTop = scrollTop;
    expandAll.disabled = !anyClosed;
    collapseAll.disabled = !anyOpen;
    if (focusSelector) list.querySelector(focusSelector)?.focus({preventScroll:true});
  }
  list.onclick = event => {
    const toggle = event.target.closest('[data-dir-toggle]');
    if (toggle) {
      const p = toggle.dataset.dirToggle;
      if (expanded.has(p)) expanded.delete(p); else expanded.add(p);
      render(`[data-dir-toggle="${CSS.escape(p)}"]`);
      return;
    }
    const button = event.target.closest(`button[${attr}]`);
    if (button && !multiple) {
      event.stopPropagation();
      const p = button.getAttribute(attr);
      chosen.clear(); chosen.add(p);
      render(`[${attr}="${CSS.escape(p)}"]`);
      onChange(p);
    }
  };
  list.onchange = event => {
    const box = event.target.closest(`input[${attr}]`);
    if (!multiple || !box) return;
    const p = box.getAttribute(attr);
    if (box.checked) {
      chosen.add(p);
      for (const child of chosen) if (child.startsWith(p + '/')) chosen.delete(child);
    } else chosen.delete(p);
    render(`[${attr}="${CSS.escape(p)}"]`);
    onChange();
  };
  expandAll.onclick = () => {
    function expand(branch) {
      for (const n of branch) if (n.children?.length) { expanded.add(n.path); expand(n.children); }
    }
    expand(nodes); render();
  };
  collapseAll.onclick = () => { expanded.clear(); render(); list.scrollTop = 0; };
  render();
  list.scrollTop = 0;
  return render;
}

// The server supplies the permitted destination tree without product folders.
// Keep confirmation disabled until a current response has validated the path.
async function loadCategoryDestination({list, crumbs, confirm, attr, action, rules, select}, path) {
  const request = list.pickerRequest = (list.pickerRequest || 0) + 1;
  const tools = list.previousElementSibling;
  confirm.disabled = true;
  confirm.textContent = uiText('请选择分类');
  select('');
  crumbs.replaceChildren();
  tools.hidden = true;
  list.innerHTML = uiMarkup('<li class="move-empty">读取中…</li>');
  try {
    const tree = await api('api/tree?destinations=1');
    if (request !== list.pickerRequest) return;
    const roots = tree.children || [];
    const byPath = new Map();
    function index(nodes) {
      nodes.sort((a,b) => nameCompare(a.name,b.name));
      for (const node of nodes) {
        byPath.set(node.path, node);
        if (node.children) index(node.children);
      }
    }
    index(roots);
    const single = state.singleRoot && roots.length === 1;
    const root = single && roots[0];
    const nodes = root ? [{ ...root, name:uiText('资源库'), children:[] }, ...(root.children || [])] : roots;
    while (path && !byPath.has(path)) path = path.includes('/') ? path.slice(0, path.lastIndexOf('/')) : '';
    const initial = path || (root ? root.path : '');
    function choose(p) {
      select(p);
      confirm.disabled = !p;
      confirm.textContent = p ? action : uiText('请选择分类');
      const parts = p ? p.split('/') : [];
      const trail = parts.map((_, i) => {
        const key = parts.slice(0,i+1).join('/');
        const name = i === 0 && single ? uiText('资源库') : byPath.get(key)?.name || parts[i];
        return i === parts.length-1 ? `<span class="here">${esc(name)}</span>` : `<button type="button" ${attr}="${esc(key)}">${esc(name)}</button>`;
      });
      crumbs.innerHTML = trail.join('<span class="sep">/</span>');
    }
    mountCategoryPicker({list,tools,nodes,chosen:new Set(initial ? [initial] : []),multiple:false,attr,showCounts:true,rules,onChange:choose});
    choose(initial);
    list.querySelector('.current')?.scrollIntoView({block:'nearest'});
  } catch (error) {
    if (request === list.pickerRequest) list.innerHTML = `<li class="move-empty">${esc(error.message)}</li>`;
  }
}
