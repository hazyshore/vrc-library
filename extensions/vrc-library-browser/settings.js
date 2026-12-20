import { libraryBase, originPattern, account, config } from './common.js';
import { videoOrigins } from './youtube.js';

const $ = id => document.getElementById(id);
const prefs = await config();
$('base').value = prefs.base || new URLSearchParams(location.search).get('base') || '';
$('forget').hidden = !prefs.base;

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
    await chrome.storage.local.set({ base });
    if (old && originPattern(old) !== originPattern(base)) await chrome.permissions.remove({ origins: [originPattern(old)] });
    $('base').value = base;
    await showVideo();
    $('forget').hidden = false;
    status('正在核对账号…');
    const me = await account(base);
    status('已连接 · ' + me.name + '。');
  } catch (error) { status(error.message, true); }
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
  await chrome.storage.local.remove(['base']);
  const { origins } = await chrome.permissions.getAll();
  if (origins?.length) await chrome.permissions.remove({ origins });
  location.replace('settings.html');
};
