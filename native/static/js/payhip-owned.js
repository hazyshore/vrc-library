'use strict';

const payhipAccount = { seq: 0, timer: 0, active: false };

function showPayhipAccount(on) {
  clearTimeout(payhipAccount.timer);
  payhipAccount.seq++;
  payhipAccount.active = false;
  $('payhipAccount').hidden = !on;
  $('payhipSync').reset();
  $('payhipState').textContent = '';
  if (on) updatePayhip();
}

function payhipShops() {
  const shops = $('payhipShops').value.trim().split(/[\s,，]+/).filter(Boolean).map(value =>
    value.replace(/^(?:https:\/\/)?(?:www\.)?payhip\.com\//i, '').replace(/(?:\/b-account)?\/?$/, ''));
  if (!shops.length || shops.some(shop => !/^[\w-]{1,100}$/.test(shop))) {
    toast(uiText('请输入 Payhip 店铺名或 https://payhip.com/店铺名'));
    $('payhipShops').focus();
    return [];
  }
  return [...new Set(shops)];
}

async function updatePayhip(body, poll = false) {
  const seq = ++payhipAccount.seq;
  clearTimeout(payhipAccount.timer);
  $('payhipRead').disabled = $('payhipLogin').disabled = true;
  try {
    const result = body ? await sourcePost('api/payhip-owned', body) : await api('api/payhip-owned');
    if (seq !== payhipAccount.seq) return;
    const task = result.task;
    const finished = !task.running && (payhipAccount.active || body);
    if ((!poll && !body) || body?.action === 'disconnect') {
      $('payhipShops').value = (result.shops || []).join(', ');
      $('payhipAuto').checked = Boolean(result.auto);
    }
    payhipAccount.active = task.running;
    $('payhipRead').disabled = task.running || !result.configured;
    $('payhipLogin').disabled = $('payhipAuto').disabled = $('payhipShops').disabled = task.running;
    $('payhipStop').hidden = !task.running;
    $('payhipDisconnect').hidden = !result.configured || task.running;
    $('payhipState').textContent = result.configured
      ? [task.message, task.problem, task.checked ? timeAgo(task.checked) : uiText('多家店铺可逐家登录，点击登录将打开第一家。')].filter(Boolean).join(' · ')
      : uiText('请管理员在「登录店铺」中连接新版独立浏览器组件。');
    if (finished) searchCatalog(1, true);
  } catch (error) {
    if (seq !== payhipAccount.seq) return;
    $('payhipState').textContent = error.message;
    $('payhipRead').disabled = $('payhipLogin').disabled = false;
  }
  if (payhipAccount.active) payhipAccount.timer = setTimeout(() => updatePayhip(null, true), 1800);
}

function bindPayhipAccount() {
  $('payhipLogin').addEventListener('click', () => {
    const shop = payhipShops()[0];
    if (shop) openLegacyStoreBrowser(null, 'payhip', 'https://payhip.com/' + shop + '/b-account');
  });
  $('payhipSync').addEventListener('submit', event => {
    event.preventDefault();
    const shops = payhipShops();
    if (shops.length) updatePayhip({ action: 'check', shops, auto: $('payhipAuto').checked });
  });
  $('payhipAuto').addEventListener('change', () => $('payhipSync').requestSubmit());
  $('payhipStop').addEventListener('click', () => updatePayhip({ action: 'stop' }));
  $('payhipDisconnect').addEventListener('click', () => updatePayhip({ action: 'disconnect' }));
  $('catalogDetail').addEventListener('click', event => {
    if (event.target.closest('[data-payhip-open]') && catalog.platform === 'payhip') {
      const row = catalog.detailRow;
      const address = row.synced && row.payhipShop ? 'https://payhip.com/' + encodeURIComponent(row.payhipShop) + '/b-account' : row.url;
      openLegacyStoreBrowser(null, 'payhip', address);
    }
  });
}
