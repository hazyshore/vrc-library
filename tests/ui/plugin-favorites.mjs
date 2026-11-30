// Test the desktop package drawer against a local fixture, without writing to a Unity project.
import { createServer } from 'node:http';
import { readFileSync } from 'node:fs';
import { launchBrowser, openPage, sleep } from './cdp.mjs';

const html = readFileSync(new URL('../../desktop/projects.html', import.meta.url));
const modular = { name: 'nadena.dev.modular-avatar', displayName: 'Modular Avatar', summary: '组合服装与配件', repo: 'bd_', version: '1.18.0',
  documentationUrl: 'https://modular-avatar.nadena.dev/' };
const lilToon = { name: 'jp.lilxyzw.liltoon', displayName: 'lilToon', summary: '卡通材质', installed: '2.4.1' };
const optimizer = { name: 'com.anatawa12.avatar-optimizer', displayName: 'Avatar Optimizer', summary: '优化模型', repo: 'anatawa12' };
const audioLink = { name: 'com.llealloo.audiolink', displayName: 'AudioLink', summary: '音频联动', repo: 'Curated', version: '3.1.0' };
const available = [...Array.from({ length: 61 }, (_, i) => ({
  name: 'test.pkg-' + i, displayName: 'A fixture ' + i, version: '1.0.0'
})), modular, audioLink];
const avatar = { name: '测试 Avatar', path: 'C:/Fixture/Avatar', exists: true, unity: '2022.3.22f1', kind: 'avatars',
  packages: [lilToon, { name: 'test.installed', displayName: 'Installed fixture', installed: '1.0.0' }] };
const world = { ...avatar, name: '测试 World', path: 'C:/Fixture/World', kind: 'worlds', packages: [] };
const ops = [];
const server = createServer(async (req, res) => {
  const url = new URL(req.url, 'http://localhost');
  if (url.pathname === '/projects') {
    res.setHeader('Content-Type', 'text/html; charset=utf-8');
    res.end(html);
    return;
  }
  if (url.pathname === '/api/project/op') {
    let raw = '';
    for await (const chunk of req) raw += chunk;
    const op = JSON.parse(raw);
    ops.push(op);
    avatar.packages.push({ ...modular, installed: modular.version });
  }
  const data = {
    '/api/projects': { projects: [avatar, world] },
    '/api/project': { project: url.searchParams.get('path') === world.path ? world : avatar },
    '/api/project/library-plugins': { server: 'https://library.example/test/', items: [
      { id: 'avatar-file', title: '模型工具', kind: 'avatars', dir: '模型插件 AvatarPlugins', canImport: true },
      { id: 'world-file', title: '地图工具', kind: 'worlds', dir: '地图插件 MapPlugins', canImport: true },
    ] },
    '/api/packages': { packages: available, recommendations: { avatars: [modular, lilToon, optimizer], worlds: [audioLink] } },
    '/api/plugin': { installed: '0.14.0', latest: '0.14.0' },
  };
  res.setHeader('Content-Type', 'application/json');
  res.end(JSON.stringify(data[url.pathname] || {}));
});
await new Promise((resolve) => server.listen(0, '127.0.0.1', resolve));
let browser, page;
try {
  browser = await launchBrowser(9490 + Math.floor(Math.random() * 50));
  page = await openPage(browser.port);
  const until = async (expression) => {
    for (let i = 0; i < 60; i++) {
      if (await page.eval('return Boolean(' + expression + ');')) return;
      await sleep(80);
    }
    throw Error('Timed out: ' + expression);
  };
  const open = async (kind) => {
    await until('projects.length === 2');
    await page.eval(`await openManager(projects.find((p) => p.kind === '${kind}'));`);
    await until('mgr.available?.length === 63');
    await until('!!$("dLibraryPlugins").querySelector("a")');
    await page.eval(`
      const links = $('dLibraryPlugins').querySelectorAll('a');
      const url = new URL(links[0].href);
      const args = new URLSearchParams(url.hash.slice(1));
      const item = mgr.project.kind === 'worlds' ? 'world-file' : 'avatar-file';
      if (links.length !== 1 || links[0].textContent !== '导入 Unity' || url.search || args.get('importItem') !== item
        || args.get('project') !== mgr.path) throw Error('Wrong library plugin or Unity project');
    `);
  };
  const url = 'http://127.0.0.1:' + server.address().port + '/projects';
  await page.device({ width: 1280, height: 860 });
  await page.goto(url);
  await open('avatars');
  await page.eval(`
    window.packageRows = (id) => [...$(id).querySelectorAll('[data-row]')].map((row) => row.dataset.row);
    const star = (id, scope = 'dResults') => $(scope).querySelector('[data-favorite="' + id + '"]');
    const search = (text) => { $('dQuery').value = text; $('dQuery').dispatchEvent(new Event('input')); };
    const installed = 'test.installed', recommended = 'nadena.dev.modular-avatar';
    star(installed, 'dInstalled').click();
    if (packageRows('dInstalled')[0] !== installed || star(installed, 'dInstalled').getAttribute('aria-pressed') !== 'true') {
      throw Error('Installed favorite is not first');
    }
    search('Modular Avatar');
    star(recommended).click();
    if (document.activeElement !== star(recommended)) throw Error('Favorite lost keyboard focus');
    search('');
    if (packageRows('dResults')[0] !== recommended || packageRows('dResults').length !== 60) throw Error('Favorite must sort before the result limit');
    $('dRecommend').click();
    if (packageRows('dResults').join() !== 'nadena.dev.modular-avatar,jp.lilxyzw.liltoon,com.anatawa12.avatar-optimizer'
      || $('dManageRepos').hidden || !$('dResults').textContent.includes('已安装') || !$('dResults').textContent.includes('仓库暂无可用版本')
      || $('dResults').querySelector('.pkg-doc').href !== 'https://modular-avatar.nadena.dev/') {
      throw Error('Avatar recommendations must show the package source, documentation, and availability states');
    }
    $('dManageRepos').click();
    if (!$('repoDlg').classList.contains('open')) throw Error('Repository manager did not open');
  `);
  await until('!!$("repoCard").querySelector("[data-repo-close]")');
  await page.eval('$("repoCard").querySelector("[data-repo-close]").click();');
  await page.goto(url);
  await open('worlds');
  await page.device({ width: 430, height: 720, dark: true });
  await page.eval(`
    if (!packageFavorites.has('nadena.dev.modular-avatar') || !packageFavorites.has('test.installed')) throw Error('Favorites did not survive a reload');
    $('dRecommend').click();
    if ($('dResults').querySelectorAll('[data-row]').length !== 1 || !$('dResults').textContent.includes('AudioLink')) throw Error('Expected only World recommendations');
    $('dAllPackages').click();
    const first = () => $('dResults').querySelector('[data-row]')?.dataset.row;
    if (first() !== 'nadena.dev.modular-avatar') throw Error('Favorite did not carry across projects');
    $('dResults').querySelector('[data-favorite="nadena.dev.modular-avatar"]').click();
    if (first() !== 'test.pkg-0' || packageFavorites.has('nadena.dev.modular-avatar')) throw Error('Unfavorite did not restore list order');
  `);
  await open('avatars');
  await page.eval(`
    $('dRecommend').click();
    $('dResults').querySelector('[data-favorite="nadena.dev.modular-avatar"]').click();
    $('dResults').querySelector('[data-op="install"]').click();
  `);
  await until('!queue.running && mgr.project.packages.some((p) => p.name === "nadena.dev.modular-avatar")');
  await page.eval(`
    const star = $('dInstalled').querySelector('[data-favorite="nadena.dev.modular-avatar"]');
    if (star?.getAttribute('aria-pressed') !== 'true' || $('dResults').querySelector('[data-op="install"]')) throw Error('Favorite or recommendation was lost after installation');
  `);
  if (ops.length !== 1 || ops[0].op !== 'install' || ops[0].path !== avatar.path || ops[0].name !== modular.name) {
    throw Error('The recommendation should use the existing package install operation');
  }
  if (page.errors.length) throw Error(page.errors.join('\n'));
  console.log('PASS: favorites, ranking, persistence, recommendations, and installation');
} finally {
  if (page) { await page.send('Page.close'); page.close(); }
  if (browser) await browser.close();
  server.closeAllConnections();
  server.close();
}
