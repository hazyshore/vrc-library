'use strict';

const guideCategoryKinds = {
  empty: uiText('这个目录还没有素材或分类，可以用模板搭好目录。'),
  flat: uiText('这个目录已有文件，可以先按现有方式浏览，再决定怎么分类。'),
  unavailable: uiText('暂时无法读取这个授权目录。检查挂载或目录权限后可重试。'),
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
  $('guideCategoryLoadStatus').textContent = uiText('正在读取授权目录…');
  try {
    const data = await api('api/category-template?language=' + uiLanguage, { signal: guideTimeout(8000) });
    if (startGuide !== run) return;
    run.category = { ...data, root: data.roots[0]?.id, choices: new Map() };
    if (!data.roots.length) {
      $('guideCategoryLoadStatus').textContent = uiText('添加一个授权目录后，就可以在「设置 → 识别与分类 → 分类方案」使用模板。');
      return;
    }
    $('guideCategoryRoot').innerHTML = data.roots.map((root) =>
      `<option value="${root.id}">${esc(root.name)}${data.roots.filter(r => r.name === root.name).length > 1 ? uiText`（目录 ${root.id + 1}）` : ''}</option>`).join('');
    $('guideCategoryContent').hidden = false;
    selectGuideCategoryRoot(run.category.root);
  } catch {
    if (startGuide !== run) return;
    $('guideCategoryLoadStatus').textContent = uiText('暂时无法读取分类模板。可以重试，或继续完成引导。');
    $('guideCategoryRetry').hidden = false;
  } finally {
    run.categoryLoading = false;
    if (startGuide === run) renderGuideButtons();
  }
}

// 目录名来自服务端模板。跨语言复用时显示已有名称，选择和预览均用磁盘路径。
function guideFolderLabel(row, folder) {
  const rule = row.rule ? uiText(row.rule) : '';
  const actual = folder === row.name ? '' :
    `<small class="guide-folder-name">${esc(uiText('沿用已有文件夹'))} <bdi>${esc(folder)}</bdi></small>`;
  return `<span>${esc(row.name)}${rule && rule !== row.name ? `<small>${esc(rule)}</small>` : ''}${actual}</span>`;
}

function selectGuideCategoryRoot(id) {
  const data = startGuide.category;
  const root = data.roots.find(r => r.id === id);
  if (!root) return;
  data.root = id;
  const parentName = group => root.reused?.[group.name] || group.name;
  if (!data.choices.has(id)) {
    data.choices.set(id, { mode: root.kind === 'empty' ? 'template' : 'existing', paths: new Set(data.groups.map(parentName)) });
  }
  $('guideCategoryRoot').value = String(id);
  $('guideCategoryRootStatus').textContent = root.kind === 'classified'
    ? uiText`此目录已有 ${root.dirs} 个顶层文件夹，建议沿用现有分类。` : guideCategoryKinds[root.kind];
  $('guideCategoryExisting').textContent = root.kind === 'classified' ? uiText('沿用现有分类') : uiText('自己建分类');
  for (const radio of $('guideCategoryContent').querySelectorAll('[name="guideCategoryMode"]')) {
    radio.checked = radio.value === categoryDraft(startGuide).mode;
    radio.disabled = radio.value === 'template' && root.kind === 'unavailable';
  }
  $('guideCategoryLoad').hidden = root.kind !== 'unavailable';
  $('guideCategoryLoadStatus').textContent = '';
  $('guideCategoryRetry').hidden = root.kind !== 'unavailable';
  $('guideCategoryTree').innerHTML = data.groups.map(group => {
    const parent = parentName(group);
    const children = (group.children || []).map(row => {
      const folder = root.reused?.[group.name + '/' + row.name] || row.name;
      return `<label><input type="checkbox" value="${esc(parent + '/' + folder)}">${guideFolderLabel(row, folder)}</label>`;
    }).join('');
    const detail = group.single ? uiMarkup`<p>按模型名建文件夹。模型下可以使用这些子分类。</p><p>${data.modelFolders.map(row => esc(row.name)).join(' · ')}</p>` : children;
    const summary = group.single ? uiText('模型子分类') : uiText`${group.children?.length || 0} 个子分类`;
    return `<div class="guide-category-group">
      <label><input type="checkbox" value="${esc(parent)}">${guideFolderLabel(group, parent)}</label>
      ${detail ? `<details><summary>${summary}</summary><div class="guide-category-children">${detail}</div></details>` : ''}
    </div>`;
  }).join('');
  updateGuideCategoryPreview();
}

function updateGuideCategoryPreview() {
  const draft = categoryDraft(startGuide);
  $('guideCategoryPreview').hidden = draft.mode !== 'template';
  for (const box of $('guideCategoryTree').querySelectorAll('input')) box.checked = draft.paths.has(box.value);
  $('guideCategorySelection').textContent = draft.paths.size ? uiText`已选 ${draft.paths.size} 个文件夹` : uiText('请选择要创建的文件夹。');
  const { roots, root } = startGuide.category;
  const base = roots.find(r => r.id === root).name;
  $('guideFolderPreview').hidden = !draft.paths.size;
  $('guideFolderPaths').innerHTML = [...draft.paths].sort().map(path =>
    `<li><bdi>${esc(base)}/${esc(path)}</bdi></li>`).join('');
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
