"""Run the packaged extension against a disposable library and verify the proxy is left alone without a node."""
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


def exercise(ctx, base, password):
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
        manifest['host_permissions'] = ['http://127.0.0.1/*', 'https://*.youtube.com/*', 'https://*.youtube-nocookie.com/*',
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
                exercise(ctx, f'http://127.0.0.1:{port}/', password)
            finally:
                ctx.close()
        finally:
            server.terminate()
            server.wait(timeout=10)
        print('Browser extension integration passed')


if __name__ == '__main__':
    run()
