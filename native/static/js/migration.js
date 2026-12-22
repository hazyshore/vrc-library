'use strict';

async function loadMigrationStatus() {
  try {
    const data = await api('api/migration?action=status');
    $('migrationCancel').hidden = !data.pending;
    if (data.pending) $('migrationStatus').textContent = '已有迁移等待重启，可以在重启前取消。';
    else if (data.last?.at && !data.last.at.startsWith('0001-')) $('migrationStatus').textContent =
      new Date(data.last.at).toLocaleString() + (data.last.ok ? ' 已恢复迁移备份。' : ' 恢复失败，已回滚。');
  } catch { /* 导出或预览时会显示具体错误。 */ }
}

function bindMigrationBackup() {
  const file = $('migrationFile'), unlock = $('migrationUnlock'), summary = $('migrationSummary');
  const status = $('migrationStatus'), apply = $('migrationConfirm');
  const password = $('migrationPassword');
  const options = [
    ['settings', '素材库设置', '模型别名、分类方案、手动绑定'],
    ['records', '整理记录', '素材入库时间与移动记录'],
    ['booth', 'BOOTH 商品资料', '商品信息缓存与本地介绍'],
    ['accounts', '账号与收藏', '密码校验信息、权限与个人偏好'],
    ['boards', '已保存搭配', '按账号名归属的搭配、底图与布局'],
    ['shop', '贡献与积分商店', '积分流水、订单、商品与配图'],
    ['notices', '本地公告', '公告板中保存的内容'],
    ['profiles', '部位档案', '照图找件已建立的素材档案'],
    ['credentials', 'BOOTH 登录与 API 密钥', '随所属账号迁移，包含 AI 与识图密钥'],
    ['network', '外网访问', 'HTTPS 设置、证书、私钥与 Cloudflare 令牌'],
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
    toggle.textContent = regular.every(input => input.checked) ? '清空常规项' : '全选常规项';
    exportBtn.disabled = !groups.length;
    $('migrationCount').textContent = '已选 ' + groups.length + ' 项';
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
    label.textContent = name || '未选择文件';
    label.classList.toggle('selected', Boolean(name));
    file.title = name || '选择迁移 ZIP 文件';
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
  $('migrationExport').onclick = () => perform('正在打包应用数据…', async () => {
    if (!password.hidden && new TextEncoder().encode(password.value).length < 8) throw Error('请设置至少 8 字节的迁移口令');
    const data = await api('api/migration?action=export', {method:'POST', headers:{'Content-Type':'application/json'},
      body:JSON.stringify({groups:selected(), password:password.value})});
    password.value = '';
    const a = document.createElement('a');
    a.href = 'api/migration?action=download&token=' + encodeURIComponent(data.token);
    a.download = ''; document.body.append(a); a.click(); a.remove();
    status.textContent = '已生成迁移 ZIP，请保存到应用数据目录之外。';
  });
  $('migrationPreview').onclick = () => perform('正在校验迁移包…', async () => {
    invalidate();
    if (!file.files[0]) throw Error('请选择迁移 ZIP');
    const form = new FormData();
    form.append('password', unlock.value); form.append('file', file.files[0]);
    const data = await api('api/migration?action=preview', {method:'POST',body:form});
    unlock.value = '';
    const s = data.summary;
    const groups = data.manifest.groups;
    const counts = {accounts:'账号 ' + s.accounts + ' 个', boards:s.boards + ' 份', shop:'积分流水 ' + s.entries + ' 条',
      notices:s.notices + ' 条', profiles:s.profiles + ' 份'};
    const scope = options.filter(([id]) => groups.includes(id)).map(([id, title]) => counts[id] ? title + '（' + counts[id] + '）' : title);
    restoreAccounts = groups.includes('accounts');
    summary.textContent = '来源版本 ' + data.manifest.appVersion + '，导出于 ' + new Date(data.manifest.created).toLocaleString() +
      '。重启后将整类替换' + scope.join('、') + '，包含备份中为空的类别。' +
      (restoreAccounts ? '请使用来源账号重新登录。' + (groups.includes('credentials') ? '' : 'BOOTH 登录需重新连接。') : '') +
      (groups.includes('network') ? 'HTTPS 将使用来源端的端口与证书配置。' : '');
    token = data.token; apply.hidden = false; status.textContent = '已校验，请核对后确认。';
  });
  cancel.onclick = () => perform('正在取消…', async () => {
    await api('api/migration?action=cancel', {method:'POST'});
    cancel.hidden = true; status.textContent = '已取消，当前数据继续使用。';
  });
  apply.onclick = () => perform('正在安排恢复…', async () => {
    await api('api/migration?action=confirm&token=' + encodeURIComponent(token), {method:'POST'});
    file.value = ''; updateFileName(); cancel.hidden = false;
    status.textContent = '已安排恢复。请停用再启用素材库。' + (restoreAccounts ? '使用来源备份里的管理员账号登录。' : '');
  });
}
