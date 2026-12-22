import { libraryBase, originPattern, account, config, stores, assistOrigins, payhipShopOrigins, can } from './common.js';

import { videoOrigins } from './youtube.js';

const $ = id => document.getElementById(id);
const prefs = await config();
$('base').value = prefs.base || new URLSearchParams(location.search).get('base') || '';
$('auto').checked = prefs.auto;
$('auto').disabled = !prefs.base;
$('forget').hidden = !prefs.base;

async function showAssist() {
  const { assist, assistStatus, base } = await chrome.storage.local.get(['assist', 'assistStatus', 'base']);
  $('assist').disabled = !base;
  $('assist').checked = Boolean(assist && base === assist.base);
  $('assistStatus').hidden = !$('assist').checked;
  $('assistStatus').textContent = assist ? assist.user + ' · ' + (assistStatus || '已开启，等待补全请求') : '';
}
await showAssist();
chrome.storage.onChanged.addListener(changes => {
  if (changes.assist || changes.assistStatus || changes.base) showAssist();
});

$('assist').onchange = async () => {
  try {
    if (!$('assist').checked) {
      await chrome.storage.local.remove(['assist', 'assistStatus']);
      status('自动补全已关闭。');
      return;
    }
    if (!await chrome.permissions.request({ origins: [...assistOrigins, ...payhipShopOrigins] })) throw new Error('需要允许扩展读取这四家商店的商品页');
    const { base } = await config();
    const me = await account(base);
    if (!can(me, 'booth')) throw new Error('当前账号没有商品来源权限');
    if (!me.productAssist) throw new Error('请先更新素材库服务端至多商店测试版 0.1.18 或以上');
    await chrome.storage.local.set({ assist: { base, user: me.name }, assistStatus: '' });
    status('已开启自动补全。请保持浏览器运行并登录素材库。');
  } catch (error) {
    await showAssist();
    status(error.message, true);
  }
};

function status(message, error = false) {
  $('status').className = error ? 'error' : 'good';
  $('status').textContent = message;
}

$('visit').onclick = () => {
  try { chrome.tabs.create({ url: libraryBase($('base').value) }); }
  catch (error) { status(error.message, true); }
};

$('connection').onsubmit = async event => {
  event.preventDefault();
  try {
    const base = libraryBase($('base').value);
    const grant = await chrome.permissions.request({ origins: [originPattern(base)] });
    if (!grant) throw new Error('请允许扩展连接这个地址');
    const { base: old } = await config();
    if (old !== base) await chrome.storage.local.remove(['schedule', 'assist', 'assistStatus']);
    await chrome.storage.local.set({ base, auto: old === base && $('auto').checked });
    if (old && originPattern(old) !== originPattern(base)) await chrome.permissions.remove({ origins: [originPattern(old)] });
    $('base').value = base;
    $('auto').checked = (await config()).auto;
    $('auto').disabled = false;
    $('forget').hidden = false;
    status('正在核对账号…');
    const me = await account(base);
    status('已连接 · ' + me.name + '。在商品页点击工具栏中的红色购物袋即可查库。');
  } catch (error) { status(error.message, true); }
};

$('auto').onchange = async () => {
  const origins = Object.entries(stores).filter(([key]) => key !== 'jinxxy').flatMap(([, s]) => s.origins);
  try {
    const on = $('auto').checked;
    if (on && !await chrome.permissions.request({ origins })) throw new Error('未授权商店访问，仍可点击图标手动查询');
    await chrome.storage.local.set({ auto: on });
    status(on ? '自动查库已开启，请固定扩展图标。' : '自动查库已关闭。');
  } catch (error) {
    $('auto').checked = (await config()).auto;
    status(error.message, true);
  }
};

let changingVideo = false;
async function showVideo() {
  const { base, videoStatus } = await chrome.storage.local.get(['base', 'videoStatus']);
  const { videoLease } = await chrome.storage.session.get('videoLease');
  $('video').disabled = changingVideo || !base;
  $('video').checked = Boolean(base && videoLease?.base === base);
  $('videoStatus').textContent = videoStatus || '默认关闭';
}
await showVideo();
chrome.storage.onChanged.addListener(changes => {
  if (changes.videoLease || changes.videoStatus || changes.base) showVideo();
});
$('video').onchange = async () => {
  const on = $('video').checked;
  changingVideo = true;
  $('video').disabled = true;
  try {
    if (on) {
      if (!await chrome.permissions.request({ origins: videoOrigins })) throw new Error('未授权 YouTube 相关域名');
      if (!confirm('开启后，此浏览器配置的所有普通标签页访问 YouTube 和相关视频域名都会使用 NAS 节点，其他网站改为直连。若依赖系统代理，请使用单独的浏览器配置。确认开启？')) return;
    }
    $('videoStatus').textContent = on ? '正在连接 NAS…' : '正在恢复代理设置…';
    const result = await chrome.runtime.sendMessage({ action: on ? 'videoStart' : 'videoStop' });
    if (!result?.ok) throw new Error(result?.error || '无法连接扩展后台');
  } catch (error) {
    await chrome.storage.local.set({ videoStatus: error.message });
  } finally {
    changingVideo = false;
    await showVideo();
  }
};

$('forget').onclick = async () => {
  await chrome.runtime.sendMessage({ action: 'videoStop' });
  await chrome.storage.local.remove(['base', 'auto', 'schedule', 'assist', 'assistStatus']);
  const { origins } = await chrome.permissions.getAll();
  if (origins?.length) await chrome.permissions.remove({ origins });
  location.replace('settings.html');
};
