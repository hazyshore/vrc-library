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
  const status = $('migrationStatus'), apply = $('migrationConfirm'), secret = $('migrationSecrets');
  const password = $('migrationPassword');
  let token = '';
  const invalidate = () => { token = ''; apply.hidden = true; summary.textContent = ''; };
  file.onchange = invalidate;
  unlock.oninput = invalidate;
  secret.onchange = () => { password.hidden = !secret.checked; if (!secret.checked) password.value = ''; };
  const cancel = $('migrationCancel');
  const controls = [cancel, file, unlock, apply, secret, password, $('migrationPreview'), $('migrationExport')];
  async function perform(text, fn) {
    controls.forEach(c => c.disabled = true);
    status.textContent = text;
    try { await fn(); } catch (error) { status.textContent = error.message; }
    finally { controls.forEach(c => c.disabled = false); }
  }
  $('migrationExport').onclick = () => perform('正在打包应用数据…', async () => {
    if (secret.checked && new TextEncoder().encode(password.value).length < 8) throw Error('请设置至少 8 字节的迁移口令');
    const data = await api('api/migration?action=export', {method:'POST', headers:{'Content-Type':'application/json'},
      body:JSON.stringify({password:secret.checked ? password.value : ''})});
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
    const count = '账号 ' + s.accounts + ' 个、搭配 ' + s.boards + ' 份、积分流水 ' + s.entries + ' 条、本地公告 ' + s.notices + ' 条、部位档案 ' + s.profiles + ' 份。';
    summary.textContent = '来源版本 ' + data.manifest.appVersion + '，导出于 ' + new Date(data.manifest.created).toLocaleString() + '。' + count +
      ' 下次启动时，上述数据及全局设置、入库时间、移动记录、BOOTH 资料将从备份恢复。目标端已有账号、搭配、商店和公告等会被替换，需用来源账号重新登录。' +
      (data.manifest.credentials ? '随包的登录和密钥配置将替换目标端对应配置。' : 'BOOTH 账号需要重新连接，目标端现有 AI 和识图密钥保留。');
    token = data.token; apply.hidden = false; status.textContent = '已校验，请核对后确认。';
  });
  cancel.onclick = () => perform('正在取消…', async () => {
    await api('api/migration?action=cancel', {method:'POST'});
    cancel.hidden = true; status.textContent = '已取消，当前数据继续使用。';
  });
  apply.onclick = () => perform('正在安排恢复…', async () => {
    await api('api/migration?action=confirm&token=' + encodeURIComponent(token), {method:'POST'});
    invalidate(); file.value = ''; cancel.hidden = false;
    status.textContent = '已安排恢复。现在停用再启用素材库，使用来源备份里的管理员账号登录。';
  });
}
