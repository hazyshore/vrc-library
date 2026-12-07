'use strict';

const guideCategoryKinds = {
  empty: '这个目录还没有素材或分类，可以用模板搭好目录。',
  flat: '这个目录已有文件，可以先按现有方式浏览，再决定怎么分类。',
  unavailable: '暂时无法读取这个授权目录。检查挂载或目录权限后可重试。',
};

function categoryDraft(run) {
  return run.category?.choices.get(run.category.root);
}

function selectedGuideCategories(run) {
  const draft = categoryDraft(run);
  return draft?.mode === 'template' ? [...draft.paths] : [];
}

async function loadGuideCategories(run) {
  run.categoryLoading = true;
  $('guideCategoryContent').hidden = true;
  $('guideCategoryLoad').hidden = false;
  $('guideCategoryRetry').hidden = true;
  $('guideCategoryLoadStatus').textContent = '正在读取授权目录…';
  try {
    const data = await api('api/category-template', { signal: guideTimeout(8000) });
    if (startGuide !== run) return;
    run.category = { ...data, root: data.roots[0]?.id, choices: new Map() };
    if (!data.roots.length) {
      $('guideCategoryLoadStatus').textContent = '添加一个授权目录后，就可以在「设置 → 识别与分类 → 分类方案」使用模板。';
      return;
    }
    $('guideCategoryRoot').innerHTML = data.roots.map((root) =>
      `<option value="${root.id}">${esc(root.name)}${data.roots.filter(r => r.name === root.name).length > 1 ? `（目录 ${root.id + 1}）` : ''}</option>`).join('');
    $('guideCategoryContent').hidden = false;
    selectGuideCategoryRoot(run.category.root);
  } catch {
    if (startGuide !== run) return;
    $('guideCategoryLoadStatus').textContent = '暂时无法读取分类模板。可以重试，或继续完成引导。';
    $('guideCategoryRetry').hidden = false;
  } finally {
    run.categoryLoading = false;
    if (startGuide === run) renderGuideButtons();
  }
}

function selectGuideCategoryRoot(id) {
  const data = startGuide.category;
  const root = data.roots.find(r => r.id === id);
  if (!root) return;
  data.root = id;
  if (!data.choices.has(id)) {
    data.choices.set(id, { mode: root.kind === 'empty' ? 'template' : 'existing', paths: new Set(data.groups.map(group => group.name)) });
  }
  $('guideCategoryRoot').value = String(id);
  $('guideCategoryRootStatus').textContent = root.kind === 'classified'
    ? `此目录已有 ${root.dirs} 个顶层文件夹，建议沿用现有分类。` : guideCategoryKinds[root.kind];
  $('guideCategoryExisting').textContent = root.kind === 'classified' ? '沿用现有分类' : '自己建分类';
  for (const radio of $('guideCategoryContent').querySelectorAll('[name="guideCategoryMode"]')) {
    radio.checked = radio.value === categoryDraft(startGuide).mode;
    radio.disabled = radio.value === 'template' && root.kind === 'unavailable';
  }
  $('guideCategoryLoad').hidden = root.kind !== 'unavailable';
  $('guideCategoryLoadStatus').textContent = '';
  $('guideCategoryRetry').hidden = root.kind !== 'unavailable';
  $('guideCategoryTree').innerHTML = data.groups.map(group => {
    const children = (group.children || []).map(row =>
      `<label><input type="checkbox" value="${esc(group.name + '/' + row.name)}"><span>${esc(row.name)}${row.rule ? `<small>${esc(row.rule)}</small>` : ''}</span></label>`).join('');
    const model = group.name === '单模型适配 Single';
    const detail = model ? `<p>按模型名建文件夹。模型下可以使用这些子分类。</p><p>${data.modelFolders.map(row => esc(row.name)).join(' · ')}</p>` : children;
    const summary = model ? '模型子分类' : `${group.children?.length || 0} 个子分类`;
    return `<div class="guide-category-group">
      <label><input type="checkbox" value="${esc(group.name)}"><span>${esc(group.name)}</span></label>
      ${detail ? `<details><summary>${summary}</summary><div class="guide-category-children">${detail}</div></details>` : ''}
    </div>`;
  }).join('');
  updateGuideCategoryPreview();
}

function updateGuideCategoryPreview() {
  const draft = categoryDraft(startGuide);
  $('guideCategoryPreview').hidden = draft.mode !== 'template';
  for (const box of $('guideCategoryTree').querySelectorAll('input')) box.checked = draft.paths.has(box.value);
  $('guideCategorySelection').textContent = draft.paths.size ? `已选 ${draft.paths.size} 个文件夹` : '请选择要创建的文件夹。';
  renderGuideButtons();
}

function bindGuideCategories() {
  $('planOpenTemplate').addEventListener('click', () => { if (isAdminUser()) openStartGuide(false, true); });
  $('guideCategoryRetry').addEventListener('click', () => { if (startGuide) void loadGuideCategories(startGuide); });
  $('guideCategoryRoot').addEventListener('change', event => selectGuideCategoryRoot(Number(event.target.value)));
  $('guideCategoryContent').addEventListener('change', event => {
    const control = event.target;
    const draft = categoryDraft(startGuide);
    if (control.name === 'guideCategoryMode') draft.mode = control.value;
    else if (control.type === 'checkbox') {
      const name = control.value;
      if (control.checked) {
        draft.paths.add(name);
        draft.paths.add(name.split('/')[0]);
      } else {
        for (const p of draft.paths) if (p === name || p.startsWith(name + '/')) draft.paths.delete(p);
      }
    } else return;
    updateGuideCategoryPreview();
  });
}
