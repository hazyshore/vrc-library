'use strict';

async function loadMigrationStatus() {
  try {
    const data = await api('api/migration?action=status');
    $('migrationCancel').hidden = !data.pending;
    if (data.pending) $('migrationStatus').textContent = uiText('已有迁移等待重启，可以在重启前取消。');
    else if (data.last?.at && !data.last.at.startsWith('0001-')) $('migrationStatus').textContent =
      new Date(data.last.at).toLocaleString(uiLanguage) + (data.last.ok ? uiText(' 已恢复迁移备份。') : uiText(' 恢复失败，已回滚。'));
  } catch { /* 导出或预览时会显示具体错误。 */ }
}

function bindMigrationBackup() {
  const file = $('migrationFile'), unlock = $('migrationUnlock'), summary = $('migrationSummary');
  const status = $('migrationStatus'), apply = $('migrationConfirm');
  const password = $('migrationPassword');
  const options = [
    ['settings', uiText('素材库设置'), uiText('模型别名、分类方案、手动绑定')],
    ['records', uiText('整理记录'), uiText('素材入库时间与移动记录')],
    ['booth', uiText('BOOTH 商品资料'), uiText('商品信息缓存与本地介绍')],
    ['accounts', uiText('账号与收藏'), uiText('密码校验信息、权限与个人偏好')],
    ['boards', uiText('已保存搭配'), uiText('按账号名归属的搭配、底图与布局')],
    ['shop', uiText('贡献与积分商店'), uiText('积分流水、订单、商品与配图')],
    ['notices', uiText('本地公告'), uiText('公告板中保存的内容')],
    ['profiles', uiText('部位档案'), uiText('照图找件已建立的素材档案')],
    ['credentials', uiText('BOOTH 登录与 API 密钥'), uiText('随所属账号迁移，包含 AI 与识图密钥')],
    ['network', uiText('外网访问'), uiText('HTTPS 设置、证书、私钥与 Cloudflare 令牌')],
  ];
  const inputs = new Map();
  for (const [id, title, help] of options) {
    const encrypted = id === 'credentials' || id === 'network';
    const label = document.createElement('label'), input = document.createElement('input');
    input.type = 'checkbox'; input.value = id; input.checked = !encrypted;
    if (id === 'credentials') input.id = 'migrationSecrets';
    const copy = document.createElement('span'), detail = document.createElement('small');
    detail.textContent = help; copy.append(title, detail); label.append(input, copy);
    $(encrypted ? 'migrationProtected' : 'migrationGroups').append(label);
    inputs.set(id, input);
  }
  const regular = [...$('migrationGroups').querySelectorAll('input')];
  const toggle = $('migrationToggleGroups'), exportBtn = $('migrationExport');
  const selected = () => [...inputs.values()].filter(input => input.checked).map(input => input.value);
  function refreshSelection() {
    const groups = selected();
    password.hidden = !groups.includes('credentials') && !groups.includes('network');
    if (password.hidden) password.value = '';
    toggle.textContent = regular.every(input => input.checked) ? uiText('清空常规项') : uiText('全选常规项');
    exportBtn.disabled = !groups.length;
    $('migrationCount').textContent = uiText('已选 ') + groups.length + uiText(' 项');
  }
  for (const [id, input] of inputs) input.onchange = () => {
    if (id === 'credentials' && input.checked) inputs.get('accounts').checked = true;
    if (id === 'accounts' && !input.checked) inputs.get('credentials').checked = false;
    refreshSelection();
  };
  toggle.onclick = () => {
    const on = !regular.every(input => input.checked);
    regular.forEach(input => { input.checked = on; });
    if (!on) inputs.get('credentials').checked = false;
    refreshSelection();
  };
  refreshSelection();
  let token = '', restoreAccounts = false;
  const invalidate = () => { token = ''; apply.hidden = true; summary.textContent = ''; };
  function updateFileName() {
    const name = file.files[0]?.name || '';
    const label = $('migrationFileName');
    label.textContent = name || uiText('未选择文件');
    label.classList.toggle('selected', Boolean(name));
    file.title = name || uiText('选择迁移 ZIP 文件');
    invalidate();
  }
  file.onchange = updateFileName;
  unlock.oninput = invalidate;
  const cancel = $('migrationCancel');
  const controls = [cancel, file, unlock, apply, ...inputs.values(), toggle, password, $('migrationPreview'), exportBtn];
  async function perform(text, fn) {
    controls.forEach(c => c.disabled = true);
    status.textContent = text;
    try { await fn(); } catch (error) { status.textContent = error.message; }
    finally { controls.forEach(c => c.disabled = false); refreshSelection(); }
  }
  $('migrationExport').onclick = () => perform(uiText('正在打包应用数据…'), async () => {
    if (!password.hidden && new TextEncoder().encode(password.value).length < 8) throw Error(uiText('请设置至少 8 字节的迁移口令'));
    const data = await api('api/migration?action=export', {method:'POST', headers:{'Content-Type':'application/json'},
      body:JSON.stringify({groups:selected(), password:password.value})});
    password.value = '';
    const a = document.createElement('a');
    a.href = 'api/migration?action=download&token=' + encodeURIComponent(data.token);
    a.download = ''; document.body.append(a); a.click(); a.remove();
    status.textContent = uiText('已生成迁移 ZIP，请保存到应用数据目录之外。');
  });
  $('migrationPreview').onclick = () => perform(uiText('正在校验迁移包…'), async () => {
    invalidate();
    if (!file.files[0]) throw Error(uiText('请选择迁移 ZIP'));
    const form = new FormData();
    form.append('password', unlock.value); form.append('file', file.files[0]);
    const data = await api('api/migration?action=preview', {method:'POST',body:form});
    unlock.value = '';
    const s = data.summary;
    const groups = data.manifest.groups;
    const counts = {accounts:uiText('账号 ') + s.accounts + uiText(' 个'), boards:s.boards + uiText(' 份'), shop:uiText('积分流水 ') + s.entries + uiText(' 条'),
      notices:s.notices + uiText(' 条'), profiles:s.profiles + uiText(' 份')};
    const scope = options.filter(([id]) => groups.includes(id)).map(([id, title]) => counts[id] ? title + '（' + counts[id] + '）' : title);
    restoreAccounts = groups.includes('accounts');
    summary.textContent = uiText('来源版本 ') + data.manifest.appVersion + uiText('，导出于 ') + new Date(data.manifest.created).toLocaleString(uiLanguage) +
      uiText('。重启后将整类替换') + scope.join('、') + uiText('，包含备份中为空的类别。') +
      (restoreAccounts ? uiText('请使用来源账号重新登录。') + (groups.includes('credentials') ? '' : uiText('BOOTH 登录需重新连接。')) : '') +
      (groups.includes('network') ? uiText('HTTPS 将使用来源端的端口与证书配置。') : '');
    token = data.token; apply.hidden = false; status.textContent = uiText('已校验，请核对后确认。');
  });
  cancel.onclick = () => perform(uiText('正在取消…'), async () => {
    await api('api/migration?action=cancel', {method:'POST'});
    cancel.hidden = true; status.textContent = uiText('已取消，当前数据继续使用。');
  });
  apply.onclick = () => perform(uiText('正在安排恢复…'), async () => {
    await api('api/migration?action=confirm&token=' + encodeURIComponent(token), {method:'POST'});
    file.value = ''; updateFileName(); cancel.hidden = false;
    status.textContent = uiText('已安排恢复。请停用再启用素材库。') + (restoreAccounts ? uiText('使用来源备份里的管理员账号登录。') : '');
  });
}
