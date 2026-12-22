"""Run the packaged extension against a disposable library and simulated shop pages."""
import html
import json
import os
from pathlib import Path
import secrets
import socket
import subprocess
import sys
import tempfile
import zipfile

from playwright.sync_api import expect, sync_playwright


ROOT = Path(__file__).resolve().parents[2]
SERVER = Path(sys.argv[1]) if len(sys.argv) > 1 else ROOT / 'build/vrc-library-preview.exe'
VERSION = json.loads((ROOT / 'extensions/vrc-library-browser/manifest.json').read_text(encoding='utf8'))['version']
PACKAGE = ROOT / 'dist' / f'vrc-library-browser_{VERSION}.zip'


def shop(route):
    url = route.request.url
    if 'product_files.json' in url:
        return route.fulfill(json={'files': [{'url': 'https://files.gumroad.com/fixture.zip?private=1'}]})
    if '/fixture.zip' in url:
        return route.fulfill(content_type='application/zip', body=b'PK42')
    if '/l/fox' in url:
        return route.fulfill(content_type='text/html', body='<title>Fox</title><h1>Fox</h1>')
    if '/d/' in url:
        props = {'purchase': {'product_permalink': 'fox'}, 'token': 'fixture-private',
                 'content': {'content_items': [{'type': 'file', 'id': 'part', 'extension': 'zip',
                                                'file_name': 'Fox Pack', 'file_size': 4, 'download_url': '/r/fixture-private'}]}}
    else:
        props = {'pagination': {'pages': 1}, 'results': [{
            'product': {'name': 'Fox', 'creator': {'name': 'Maker', 'profile_url': 'https://maker.gumroad.com'}},
            'purchase': {'id': 'order-1', 'download_url': 'https://gumroad.com/d/fixture-private'}
        }]}
    payload = html.escape(json.dumps({'props': props}))
    route.fulfill(content_type='text/html', body=f'<div id="app" data-page="{payload}"></div>')


def assist(ctx, base, settings):
    # Simulate the task queue while the packaged worker reads the open product tabs.
    urls = ['https://payhip.com/b/test', 'https://maker.gumroad.com/l/test', 'https://creator.itch.io/hair',
            'https://jinxxy.com/Artist/Top', 'https://payhip.com/b/blocked', 'https://payhip.com/b/not-found',
            'https://novapies.com/b/63Hfh', 'https://payhip.com/marketplace/3d']
    tabs, results = [], []
    for url in urls:
        markup = """<meta property="og:title" content="Example"><meta property="author" content="Maker">
            <meta property="product:price:amount" content="6">
            <div class="product-description"><h2>Details</h2><b>Body</b><a href="https://example.org/demo">Demo</a>
            <input value="some-private-value"></div>"""
        if url.endswith('blocked'):
            markup = '<title>Attention Required! | Cloudflare</title>' + markup
        if url.endswith('not-found'):
            markup = '<title>Page not found</title>' + markup
        if 'novapies.com' in url:
            url += '?layout=mp&marketplace=search'
            markup = """<h1 class="product-title">Winter</h1><div class="store-title">Nova</div>
                <div class="product-price">$6</div><div class="product-description"><b>Details</b></div>
                <div class="product-gallery"><img data-src="https://images.payhip.com/cover?private=1"></div>"""
        if url.endswith('/marketplace/3d'):
            markup = """<article><a href="https://novapies.com/b/63Hfh?layout=mp&marketplace=search">
                <img data-src="https://images.payhip.com/cover?private=1"></a><h3>Winter</h3>
                <span class="store-name">Nova</span><span class="price">$6</span></article>
                <a href="/b/Other?private=1">Other</a><a href="/b-account/digital/Order">Private</a>
                <a href="https://example.org/b/Other">Unrelated</a>"""
        tab = ctx.new_page()
        tab.route(url, lambda route, _request, body=markup: route.fulfill(content_type='text/html', body=body))
        tab.goto(url)
        tabs.append(tab)
    settings.bring_to_front()

    def queue(route):
        data = route.request.post_data_json
        assert data['user'] == 'tester'
        index = len(results)
        if index >= len(urls):
            return route.fulfill(status=409, json={'error': 'test complete'})
        if data['action'] == 'claim':
            return route.fulfill(json={'token': str(index), 'url': urls[index]})
        assert data['token'] == str(index) and data['url'] == urls[index]
        results.append(data.get('card') or data.get('cards'))
        return route.fulfill(json={'ok': True})

    ctx.route(base + 'api/product-assist', queue)
    settings.locator('#assist').check()
    for _ in range(100):
        if len(results) == len(urls):
            break
        settings.wait_for_timeout(100)
    settings.locator('#assist').uncheck()
    assert len(results) == len(urls), results
    for card in results[:4]:
        assert card['name'] == 'Example' and card['shop'] == 'Maker' and '<h2>Details</h2>' in card['bodyHTML']
        assert 'some-private-value' not in str(card)
    assert results[4:6] == [None, None]
    assert results[6]['name'] == 'Winter' and results[6]['shop'] == 'Nova' and results[6]['price'] == '$6'
    assert results[6]['images'] == ['https://images.payhip.com/cover'] and 'Details' in results[6]['bodyHTML']
    assert [card['url'] for card in results[7]] == [urls[6], 'https://payhip.com/b/Other']
    assert results[7][0]['thumb'] == results[6]['images'][0] and results[7][0]['shop'] == 'Nova'
    assert 'private' not in str(results[7])
    for tab in tabs:
        assert not tab.is_closed()
        tab.close()
    ctx.unroute(base + 'api/product-assist', queue)


def exercise(ctx, base, password, root, data):
    errors = []
    ctx.on('weberror', lambda error: errors.append(str(error.error)))
    worker = ctx.service_workers[0] if ctx.service_workers else ctx.wait_for_event('serviceworker')
    prefix = worker.url.rsplit('/', 1)[0] + '/'
    page = ctx.pages[0]
    page.goto(base + 'login', wait_until='networkidle')
    status = page.evaluate("""async password => (await fetch('api/login', {
        method:'POST', headers:{'Content-Type':'application/json','X-VRC-Request':'1'},
        body:JSON.stringify({name:'tester',password})})).status""", password)
    assert status == 200
    settings = ctx.new_page()
    settings.goto(prefix + 'settings.html', wait_until='networkidle')
    settings.locator('#base').fill(base)
    settings.locator('#connection button[type=submit]').click()
    expect(settings.locator('#status')).to_contain_text('已连接')
    # The standalone Windows server has no managed node. The browser must keep its proxy settings.
    video = settings.locator('#video')
    expect(video).not_to_be_checked()
    before = settings.evaluate('async () => (await chrome.proxy.settings.get({incognito:false})).value')
    settings.once('dialog', lambda dialog: dialog.accept())
    video.check()
    expect(settings.locator('#videoStatus')).to_contain_text('内置商店加速')
    expect(video).not_to_be_checked()
    assert before == settings.evaluate('async () => (await chrome.proxy.settings.get({incognito:false})).value')
    ctx.route('https://*.gumroad.com/**', shop)
    ctx.route('https://gumroad.com/**', shop)
    page.goto('https://maker.gumroad.com/l/fox?utm_source=fixture', wait_until='networkidle')
    page.bring_to_front()
    worker.evaluate('chrome.action.openPopup()')
    popup = "chrome.extension.getViews({type:'popup'})[0]?.document"
    for _ in range(50):
        if settings.evaluate(popup + "?.querySelector('#stamp')?.textContent") == '名称相似':
            break
        settings.wait_for_timeout(100)
    else:
        raise AssertionError('Popup did not match the test product')
    settings.evaluate(popup + ".querySelector('#wish').click()")
    for _ in range(50):
        if settings.evaluate(popup + "?.querySelector('#wish')?.textContent") == '♥ 已收藏':
            break
        settings.wait_for_timeout(100)
    else:
        raise AssertionError('Could not add product to wishlist')
    tab = ctx.new_page()
    tab.goto(prefix + 'panel.html?shop=gumroad', wait_until='networkidle')
    tab.locator('#read').click()
    expect(tab.locator('#rows')).to_contain_text('maker.gumroad.com/l/fox')
    tab.locator('#import').click()
    expect(tab.locator('#syncStatus')).to_contain_text('已将 1 件')
    tab.locator('#rows button').click()
    tab.locator('#start').click()
    expect(tab.locator('#fileList')).to_contain_text('已入库')
    assert (root / 'Fox Pack.zip').read_bytes() == b'PK42'
    shelf = next(data.glob('store-shelf-*.json')).read_text(encoding='utf8')
    record = json.loads(shelf)['https://maker.gumroad.com/l/fox']
    assert record['Wish'] and record['Manual']
    assert not any(text in shelf for text in ('fixture-private', 'private=1', 'utm_source', 'mock_purchase_session'))
    tab.goto(prefix + 'panel.html?upload=1', wait_until='networkidle')
    tab.locator('#files').set_input_files([
        {'name': 'Another.zip', 'mimeType': 'application/zip', 'buffer': b'PK42'},
        {'name': 'Local.zip', 'mimeType': 'application/zip', 'buffer': b'PK' + bytes(9 << 20)}
    ])
    tab.locator('#start').click()
    expect(tab.locator('#fileList')).to_contain_text('已跳过')
    expect(tab.locator('#fileList')).to_contain_text('已入库', timeout=15000)
    assert (root / 'Local.zip').stat().st_size == (9 << 20) + 2
    assert not (root / 'Another.zip').exists()
    ctx.route('https://payhip.com/**', lambda route: route.fulfill(
        content_type='text/html; charset=utf-8',
        body='<div class="grid-item"><a class="product-name" href="/Maker/b-account/digital/Hair?private=1">发型</a></div>'))
    page.goto('https://payhip.com/Maker/b-account')
    tab.goto(prefix + 'panel.html?shop=payhip&store=Maker', wait_until='networkidle')
    tab.locator('#visible').click()
    expect(tab.locator('#rows')).to_contain_text('payhip.com/b/Hair')
    tab.locator('#import').click()
    expect(tab.locator('#syncStatus')).to_contain_text('已将 1 件')
    assist(ctx, base, settings)
    page.goto(base)
    page.evaluate("fetch('api/logout',{method:'POST',headers:{'X-VRC-Request':'1'}}).then(r=>r.status)")
    tab.reload(wait_until='networkidle')
    expect(tab.locator('#status')).to_contain_text('请在这个浏览器中登录素材库')
    assert not errors, errors


def run():
    with tempfile.TemporaryDirectory() as folder, sync_playwright() as pw:
        test = Path(folder)
        ext, root, data = test / 'extension', test / 'library', test / 'data'
        with zipfile.ZipFile(PACKAGE) as z:
            z.extractall(ext)
        # Pre-approve just the fixture origins in the disposable copy for headless Chromium.
        manifest = json.loads((ext / 'manifest.json').read_text(encoding='utf8'))
        assert 'cookies' not in manifest['permissions'] and not manifest.get('host_permissions')
        manifest['host_permissions'] = ['http://127.0.0.1/*', 'https://*.gumroad.com/*', 'https://payhip.com/*',
                                        'https://*.itch.io/*', 'https://jinxxy.com/*',
                                        'https://novapies.com/*', 'https://www.novapies.com/*',
                                        'https://*.youtube.com/*', 'https://*.youtube-nocookie.com/*',
                                        'https://*.googlevideo.com/*', 'https://*.ytimg.com/*', 'https://*.youtu.be/*',
                                        'https://youtubei.googleapis.com/*', 'https://youtube.googleapis.com/*',
                                        'https://yt3.ggpht.com/*', 'https://yt3.googleusercontent.com/*']
        (ext / 'manifest.json').write_text(json.dumps(manifest), encoding='utf8')
        data.mkdir()
        (root / 'Clothes').mkdir(parents=True)
        (root / 'Clothes/Fox.zip').write_bytes(b'PK-fox')
        password = secrets.token_urlsafe(28)
        (data / 'admin-handoff').write_text('tester\n' + password + '\n', encoding='utf8')
        with socket.socket() as sock:
            sock.bind(('127.0.0.1', 0))
            port = sock.getsockname()[1]
        server = subprocess.Popen([str(SERVER), '-listen', f'127.0.0.1:{port}', '-data', str(data), '-roots', str(root)],
                                  env=dict(os.environ, VRC_NOTICE_URL=''), creationflags=getattr(subprocess, 'CREATE_NO_WINDOW', 0))
        try:
            ctx = pw.chromium.launch_persistent_context(str(test / 'profile'), channel='chromium', headless=True,
                args=[f'--disable-extensions-except={ext}', f'--load-extension={ext}'])
            try:
                exercise(ctx, f'http://127.0.0.1:{port}/', password, root, data)
            finally:
                ctx.close()
        finally:
            server.terminate()
            server.wait(timeout=10)
        print('Browser extension integration passed')


if __name__ == '__main__':
    run()
