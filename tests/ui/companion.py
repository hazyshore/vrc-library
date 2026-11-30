"""Real-model Live2D smoke and lifecycle checks; use a disposable local server."""
import argparse
import json
import socket
import subprocess
import tempfile
import time
import urllib.request
import zipfile
from pathlib import Path
from playwright.sync_api import expect, sync_playwright


def check_reactions(page):
    bubble = page.locator('#companion .companion-bubble')
    page.wait_for_function("document.querySelector('.companion-bubble').hidden", timeout=6000)
    page.evaluate("companionReact('uploadDone')")
    assert bubble.is_visible() and bubble.inner_text() in ('上传好了！', '又多了新素材！'), 'Page event did not react'
    text = bubble.inner_text()
    page.evaluate("companionReact('download')")
    assert bubble.inner_text() == text, 'A minor event interrupted a bigger reaction'
    page.evaluate("companionReact('uploadFail')")
    assert '传' in bubble.inner_text() and bubble.inner_text() != text, 'A failure must interrupt'
    page.wait_for_function("document.querySelector('.companion-bubble').hidden", timeout=6000)
    print('PASS: page events react by priority', flush=True)
    box = page.locator('#companion canvas').bounding_box()
    page.mouse.move(box['x'] + box['width'] / 2, box['y'] + box['height'] * .14)
    page.wait_for_selector('#companion.touchable', timeout=3000)
    page.mouse.click(box['x'] + box['width'] / 2, box['y'] + box['height'] * .14)
    assert bubble.is_visible(), 'Clicking the model did not react'
    for _ in range(6):
        page.mouse.click(box['x'] + box['width'] / 2, box['y'] + box['height'] * .14)
    assert bubble.inner_text() in ('再戳就真的生气了！', '哼！'), 'Repeated pokes must escalate: ' + bubble.inner_text()
    page.mouse.move(box['x'] + 2, box['y'] + 2)
    page.wait_for_selector('#companion:not(.touchable)', timeout=3000)
    assert page.evaluate(f"document.elementFromPoint({box['x'] + 2}, {box['y'] + 2}).tagName") != 'CANVAS', 'Transparent area must not block the page'
    print('PASS: model is clickable, transparent area passes through', flush=True)
    page.wait_for_function("document.querySelector('.companion-bubble').hidden", timeout=6000)
    page.locator('#companion .companion-menu-btn').click()
    page.locator('#companion .companion-reactive input').uncheck()
    page.evaluate("companionReact('boardDone')")
    assert bubble.is_hidden(), 'Reactions must be switchable off'
    page.locator('#companion .companion-reactive input').check()
    page.locator('#companion .companion-menu-btn').click()
    print('PASS: reactions can be turned off', flush=True)
    quick = page.locator('#companion .companion-quick input')
    assert quick.is_disabled() and '还没开启' in quick.get_attribute('placeholder'), 'Chat without a key must say why'
    page.evaluate("api('api/assistant-admin', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ key: 'test-only-not-a-real-key', daily: 5 }) }).then(() => companionHooks.refreshTalk())")
    assert quick.is_enabled(), 'Key on the library opens chat in a plain browser'
    page.evaluate("api('api/assistant-admin', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ clear: true, daily: 5 }) }).then(() => companionHooks.refreshTalk())")
    assert quick.is_disabled(), 'Clearing the key closes chat'
    box = page.locator('#companion canvas').bounding_box()
    before = box['height']
    page.mouse.move(box['x'] + box['width'] / 2, box['y'] + box['height'] / 2)
    page.keyboard.down('Alt')
    page.mouse.wheel(0, -100)
    page.mouse.wheel(0, -100)
    page.keyboard.up('Alt')
    page.wait_for_timeout(100)
    after = page.locator('#companion canvas').bounding_box()['height']
    assert after == before + 40, f'Alt+wheel must resize: {before} -> {after}'
    assert page.evaluate("store.get('companion.height')") == after
    y = page.evaluate('scrollY')
    page.mouse.wheel(0, -100)
    assert page.locator('#companion canvas').bounding_box()['height'] == after, 'Plain wheel must not resize'
    page.mouse.move(5, 5)
    page.keyboard.down('Alt')
    page.mouse.wheel(0, -100)
    page.keyboard.up('Alt')
    page.wait_for_timeout(100)
    assert page.locator('#companion canvas').bounding_box()['height'] == after, 'Alt+wheel elsewhere must not resize'
    print('PASS: Alt+wheel resizes only over the model', flush=True)


def check_chat(page):
    """桌面窗口里的聊天：桌面程序的接口换成假的，模型不联网。"""
    root = page.locator('#companion')
    page.evaluate("""() => {
      const calls = [];
      let polls = 0;
      window.__chat = calls;
      window.deskFetch = async (path, body) => {
        if (path.includes('/status')) return { ready: true, provider: 'deepseek', library: true };
        if (path.includes('/chat')) { calls.push(body); polls = 0; return { ok: true }; }
        if (path.includes('/reset')) return { ok: true };
        if (path.includes('/job')) {
          if (polls++) return { status: 'idle', events: [] };
          return { status: 'idle', events: [
            { seq: 1, kind: 'react', detail: '{"face":"喜欢","gesture":"点头","hand":""}' },
            { seq: 2, kind: 'assets', detail: JSON.stringify([{ id: 'nope', title: '<b>水着</b>' }]) },
            { seq: 3, kind: 'text', text: '找到啦！' },
          ] };
        }
        return {};
      };
    }""")
    page.evaluate('companionHooks.refreshTalk()')
    assert root.locator('.companion-talk-btn').is_visible(), 'Desktop window must offer chat'
    assert root.locator('.companion-quick input').is_enabled(), 'Desktop window can chat from the bar'
    page.evaluate("companionNote('搜索「水着」', 'search'); companionNote('搜索「水着2」', 'search'); companionNote('上传成功')")
    root.locator('.companion-quick input').fill('帮我找水着')
    root.locator('.companion-quick input').press('Enter')
    page.wait_for_selector('#companion .companion-line.her')
    sent = page.evaluate('window.__chat[0]')
    assert sent['text'] == '帮我找水着' and '上传成功' in sent['context'], sent
    assert '水着2' in sent['context'] and '「水着」' not in sent['context'], 'Search typing must collapse: ' + sent['context']
    assert root.locator('.companion-line.me').inner_text() == '帮我找水着'
    assert root.locator('.companion-assets button').inner_text() == '<b>水着</b>', 'Titles are text, not HTML'
    assert root.locator('.companion-assets b').count() == 0
    assert root.locator('.companion-bubble').inner_text() == '找到啦！'
    page.screenshot(path='build/live2d/screenshots/companion-chat.png')
    root.locator('.companion-context input').uncheck()
    root.locator('.companion-form textarea').fill('再说一句')
    root.locator('.companion-send').click()
    page.wait_for_function('window.__chat.length === 2')
    assert page.evaluate('window.__chat[1].context') == '', 'Unticked context must not be sent'
    root.locator('.companion-context input').check()
    root.locator('.companion-new').click()
    page.wait_for_function("document.querySelector('.companion-log').children.length === 0")
    root.locator('.companion-talk-btn').click()
    print('PASS: chat, background and asset list', flush=True)


def choose_model(page, archive):
    if page.locator('#startGuide[open]').count():
        page.locator('#guideSkip').click()
    page.locator('#settingsBtn').click()
    page.locator('[data-tab="general"]').click()
    page.locator('#companionZip').set_input_files(str(archive.resolve()), timeout=120000)
    page.wait_for_function("!document.getElementById('companionPickZip').disabled", timeout=180000)
    status = page.locator('#companionModelStatus').inner_text()
    assert status.startswith('当前模型'), status
    page.locator('#settings:not(.dialog-ghost) button[data-close-settings]').click()


def model_moc_size(archive):
    with zipfile.ZipFile(archive) as z:
        entry = next(f for f in z.namelist() if f.endswith('.model3.json'))
        moc = json.loads(z.read(entry).decode('utf-8-sig'))['FileReferences']['Moc']
        return z.getinfo(entry.rsplit('/', 1)[0] + '/' + moc).file_size


def check_core_setup(page, context, base, output, source, installed):
    if page.locator('#startGuide[open]').count():
        page.locator('#guideSkip').click()
    page.locator('#settingsBtn').click()
    page.locator('[data-tab="general"]').click()
    picker = page.locator('#companionPickZip')
    install = page.locator('#companionCorePick')
    retry = page.locator('#companionCoreCheck')
    download = page.locator('#companionCoreDownload')
    expect(picker).to_be_disabled()
    expect(retry).to_be_enabled()
    expect(install).to_be_enabled()
    official = 'https://www.live2d.com/zh-CHS/sdk/download/web/'
    context.route(official, lambda route: route.fulfill(body='Live2D download page fixture'))
    try:
        with page.expect_popup() as navigation:
            download.click()
        popup = navigation.value
        popup.wait_for_load_state()
        assert popup.url == official
        popup.close()
    finally:
        context.unroute(official)
    page.screenshot(path=str(output / 'official-core-settings.png'))

    if source.suffix.lower() == '.zip':
        with zipfile.ZipFile(source) as sdk:
            core = sdk.read(next(name for name in sdk.namelist() if name.endswith('/Core/live2dcubismcore.min.js')))
    else:
        core = source.read_bytes()
    endpoint = base + 'api/live2d/core'
    assert context.request.post(endpoint, data=core).status == 403
    csrf = {'X-VRC-Request': '1'}
    member = {'name': 'core-test-member', 'password': 'test-core-pass'}
    created = context.request.post(base + 'api/accounts', data={**member, 'action': 'create', 'role': 'member'}, headers=csrf)
    assert created.ok, created.text()
    with context.browser.new_context() as member_context:
        logged_in = member_context.request.post(base + 'api/login', data=member, headers=csrf)
        assert logged_in.ok, logged_in.text()
        assert member_context.request.post(endpoint, data=core, headers=csrf).status == 403
    assert not installed.exists()

    installed.parent.mkdir(parents=True)
    wrong = b'\0' * len(core)
    installed.write_bytes(wrong)
    with page.expect_response(lambda response: response.url == endpoint) as rejected:
        page.locator('#companionCoreFile').set_input_files({
            'name': 'live2dcubismcore.min.js', 'mimeType': 'application/javascript', 'buffer': wrong,
        })
    assert rejected.value.status == 400
    expect(page.locator('#companionModelStatus')).to_contain_text('Core 文件校验失败')
    expect(picker).to_be_disabled()
    assert installed.read_bytes() == wrong
    with page.expect_file_chooser() as chooser:
        install.click()
    with page.expect_response(lambda response: response.url == endpoint) as uploaded:
        chooser.value.set_files(str(source))
    assert uploaded.value.status == 200, uploaded.value.text()
    assert installed.read_bytes() == core
    assert context.request.head(base + 'live2d/renderer-runtime.js').status == 200
    expect(picker).to_be_enabled()
    expect(retry).to_be_hidden()
    page.locator('#settings:not(.dialog-ghost) button[data-close-settings]').click()
    page.locator('#settings.dialog-ghost').wait_for(state='detached')
    print(f'PASS: official download, Core install from {source.suffix}, validation, and admin permissions', flush=True)


def run(base, output, model, second, core_setup=None):
    output.mkdir(parents=True, exist_ok=True)
    errors, requests = [], []
    with sync_playwright() as p:
        browser = p.chromium.launch(
            executable_path='C:/Program Files (x86)/Microsoft/Edge/Application/msedge.exe',
            headless=True,
            args=['--disable-background-networking'],
        )
        context = browser.new_context(viewport={'width': 1440, 'height': 960})
        page = context.new_page()
        page.on('pageerror', lambda e: errors.append(str(e)))
        page.on('request', lambda r: requests.append((r.method, r.url)))
        response = context.request.post(base + 'api/login', data={'name': 'tester', 'password': 'tester-pass'}, headers={'X-VRC-Request': '1'})
        assert response.ok, response.text()
        page.goto(base, wait_until='networkidle')
        if core_setup:
            check_core_setup(page, context, base, output, *core_setup)
            requests.clear()
        page.wait_for_selector('#companion', state='attached')
        assert page.locator('#companion').is_hidden()
        assert page.locator('#companionToggle').is_disabled()
        assert not any(method != 'HEAD' and '/live2d/' in url for method, url in requests), 'Disabled companion downloaded model assets'
        assert context.request.get(base + 'live2d/deepseek-v1/model.model3.json').status == 404
        print('PASS: disabled does not load assets', flush=True)
        choose_model(page, model)
        print('Loading actual model', flush=True)
        try:
            page.wait_for_selector('#companion[data-state="ready"], #companion[data-state="error"]', timeout=30000)
            assert page.locator('#companion').get_attribute('data-state') == 'ready', page.locator('#companion').inner_text()
        except Exception:
            print('STATE', page.locator('#companion').inner_text(), 'ERRORS', errors)
            page.screenshot(path=str(output / 'failure.png'), timeout=5000)
            raise
        print('PASS: actual model ready', flush=True)
        check_reactions(page)
        page.evaluate("sessionStorage.setItem('vrc-desktop', '1')")
        page.reload(wait_until='networkidle')
        page.wait_for_selector('#companion[data-state="ready"]', timeout=120000)
        check_chat(page)
        page.evaluate("sessionStorage.removeItem('vrc-desktop')")
        page.reload(wait_until='networkidle')
        page.wait_for_selector('#companion[data-state="ready"]', timeout=120000)
        page.wait_for_timeout(800)
        page.screenshot(path=str(output / 'companion-light.png'))
        root = page.locator('#companion')
        assert root.locator('canvas').is_visible()
        # The composed canvas screenshot must have a varied image palette.
        from PIL import Image, ImageChops, ImageStat
        import io
        stage_image = Image.open(io.BytesIO(root.locator('canvas').screenshot()))
        assert len(stage_image.getcolors(stage_image.width * stage_image.height) or []) > 200, 'Model rendered blank'
        root.locator('.companion-menu-btn').click()
        assert root.locator('.companion-expression option').count() == 24
        assert root.locator('.companion-action option').count() == 7
        root.locator('.companion-expression').select_option(label='脸红')
        page.wait_for_timeout(500)
        page.screenshot(path=str(output / 'companion-controls.png'))
        root.locator('.companion-action').select_option(index=0)
        root.locator('.companion-play').click()
        root.locator('.companion-reset').click()
        root.locator('.companion-size').fill('400')
        assert root.locator('canvas').bounding_box()['height'] == 400
        root.locator('.companion-follow input').uncheck()
        root.locator('.companion-menu-btn').click()
        before = root.bounding_box()
        root.locator('.companion-grip').focus()
        page.keyboard.press('ArrowLeft')
        after = root.bounding_box()
        assert after['x'] < before['x'], 'Keyboard movement did not work'
        # Dragging to the far left must keep both the character and menu in view.
        handle = root.locator('.companion-grip').bounding_box()
        page.mouse.move(handle['x'] + 8, handle['y'] + 8)
        page.mouse.down()
        page.mouse.move(8, handle['y'] + 8, steps=10)
        page.mouse.up()
        root.locator('.companion-menu-btn').click()
        assert root.locator('#companionPanel').bounding_box()['x'] >= 0
        root.locator('.companion-menu-btn').click()
        # Put the character back on the right for the remaining screenshots.
        handle = root.locator('.companion-grip').bounding_box()
        page.mouse.move(handle['x'] + 8, handle['y'] + 8)
        page.mouse.down()
        page.mouse.move(1440 - 270, handle['y'] + 8, steps=10)
        page.mouse.up()
        page.evaluate("document.documentElement.dataset.theme='dark'")
        page.screenshot(path=str(output / 'companion-dark.png'))
        # Exercise visibility events deterministically in a headless browser.
        page.evaluate("Object.defineProperty(document,'hidden',{configurable:true,get:()=>true});document.dispatchEvent(new Event('visibilitychange'))")
        assert root.get_attribute('data-state') == 'paused'
        page.evaluate("delete document.hidden;document.dispatchEvent(new Event('visibilitychange'))")
        page.wait_for_selector('#companion[data-state="ready"]')
        # Reload restores this device's choices, without changing server prefs.
        page.reload(wait_until='networkidle')
        page.wait_for_selector('#companion[data-state="ready"]', timeout=90000)
        print('PASS: close/reopen and preferences', flush=True)
        # Hold a local read, close during loading, then reopen. An old completion
        # must not resurrect the disabled companion or invalidate the new model.
        page.locator('#companion .companion-close').click()
        moc_size = model_moc_size(model)
        page.evaluate("""size => {
          const original = Blob.prototype.arrayBuffer;
          Blob.prototype.arrayBuffer = function () {
            if (this.size !== size) return original.call(this);
            Blob.prototype.arrayBuffer = original;
            return new Promise(resolve => {
              window.releaseMocRead = () => resolve(original.call(this));
            });
          };
        }""", moc_size)
        page.locator('#settingsBtn').click()
        page.locator('#settings:not(.dialog-ghost) #companionToggle').check()
        page.locator('#settings:not(.dialog-ghost) button[data-close-settings]').click()
        page.wait_for_function('!!window.releaseMocRead', timeout=10000)
        page.locator('#companion .companion-close').click()
        page.evaluate('window.releaseMocRead()')
        page.wait_for_timeout(150)
        assert page.locator('#companion').is_hidden()
        page.locator('#settingsBtn').click()
        page.locator('#settings:not(.dialog-ghost) #companionToggle').check()
        page.locator('#settings:not(.dialog-ghost) button[data-close-settings]').click()
        page.wait_for_selector('#companion[data-state="ready"]', timeout=90000)
        print('PASS: cancelled load cannot recreate the model', flush=True)
        assert page.locator('#companion canvas').bounding_box()['height'] == 400
        prefs = context.request.get(base + 'api/me').json().get('prefs', {})
        assert not any(k.startswith('companion.') for k in prefs)
        # Several close/reopen cycles must each create a working new context.
        for _ in range(3):
            page.locator('#companion .companion-close').click()
            assert page.locator('#companion').is_hidden()
            page.locator('#settingsBtn').click()
            page.locator('#settings:not(.dialog-ghost) #companionToggle').check()
            page.locator('#settings:not(.dialog-ghost) button[data-close-settings]').click()
            page.wait_for_selector('#companion[data-state="ready"]', timeout=90000)
        # A local read failure should surface a retry button.
        page.locator('#companion .companion-close').click()
        page.evaluate("""size => {
          const original = Blob.prototype.arrayBuffer;
          Blob.prototype.arrayBuffer = function () {
            if (this.size !== size) return original.call(this);
            Blob.prototype.arrayBuffer = original;
            return Promise.reject(new Error('fixture read failure'));
          };
        }""", moc_size)
        page.locator('#settingsBtn').click()
        page.locator('#settings:not(.dialog-ghost) #companionToggle').check()
        page.locator('#settings:not(.dialog-ghost) button[data-close-settings]').click()
        page.wait_for_selector('#companion[data-state="error"]', timeout=30000)
        page.locator('#companion .companion-status button').click()
        page.wait_for_selector('#companion[data-state="ready"]', timeout=90000)
        print('PASS: failed local file read and retry', flush=True)
        # Reduced motion gives a still image and keeps expression controls working.
        page.emulate_media(reduced_motion='reduce')
        page.wait_for_timeout(500)
        default_image = page.locator('#companion canvas').screenshot()
        page.locator('#companion .companion-menu-btn').click()
        page.locator('#companion .companion-expression').select_option(label='黑脸')
        page.locator('#companion .companion-menu-btn').click()
        assert default_image != page.locator('#companion canvas').screenshot(), 'Reduced-motion expression did not change the model'
        page.screenshot(path=str(output / 'companion-still.png'))
        page.set_viewport_size({'width': 390, 'height': 740})
        box = page.locator('#companion').bounding_box()
        assert box['x'] >= 0 and box['y'] >= 0 and box['x'] + box['width'] <= 390
        page.screenshot(path=str(output / 'companion-narrow.png'))
        assert not errors, errors
        assert all(url.startswith((base, 'http://wails.localhost')) for _, url in requests), 'Unexpected external asset request'
        # Persisted off really means no model download on the next page load.
        page.locator('#companion .companion-close').click()
        requests.clear()
        page.reload(wait_until='networkidle')
        assert page.locator('#companion').is_hidden()
        assert not any(method != 'HEAD' and '/live2d/' in url for method, url in requests)
        if second:
            choose_model(page, second)
            page.wait_for_selector('#companion[data-state="ready"]', timeout=120000)
            root = page.locator('#companion')
            root.locator('.companion-menu-btn').click()
            assert root.locator('.companion-expression option').count() == 33
            assert root.locator('.companion-action option').count() == 1
            root.locator('.companion-hotkeys summary').click()
            watermark = root.locator('.companion-hotkey').filter(has_text='水印关')
            assert watermark.locator('kbd').inner_text() == 'S + Y'
            assert watermark.get_attribute('aria-pressed') == 'false'
            root.locator('.companion-menu-btn').click()
            page.wait_for_function("document.querySelector('.companion-bubble').hidden", timeout=8000)
            canvas = root.locator('canvas')
            default_watermark = canvas.screenshot()
            page.keyboard.down('s')
            page.keyboard.press('y')
            page.keyboard.up('s')
            assert watermark.get_attribute('aria-pressed') == 'true'
            hidden_watermark = canvas.screenshot()
            page.keyboard.down('y')
            page.keyboard.press('s')
            page.keyboard.up('y')
            assert watermark.get_attribute('aria-pressed') == 'false'
            restored_watermark = canvas.screenshot()
            def difference(a, b):
                before = Image.open(io.BytesIO(a)).convert('RGB')
                after = Image.open(io.BytesIO(b)).convert('RGB')
                return sum(ImageStat.Stat(ImageChops.difference(before, after)).mean) / 3
            hidden_delta = difference(default_watermark, hidden_watermark)
            restored_delta = difference(default_watermark, restored_watermark)
            if hidden_delta <= 0.3 or restored_delta >= hidden_delta / 2:
                for name, image in [('default', default_watermark), ('hidden', hidden_watermark), ('restored', restored_watermark)]:
                    (output / ('watermark-' + name + '.png')).write_bytes(image)
                raise AssertionError(f'Watermark did not render as a reversible switch ({hidden_delta:.2f}, {restored_delta:.2f})')
            page.evaluate("""() => {
              const input = document.createElement('input');
              input.id = 'fixtureHotkeyInput';
              document.body.append(input);
              input.focus();
            }""")
            page.keyboard.down('s')
            page.keyboard.press('y')
            page.keyboard.up('s')
            assert watermark.get_attribute('aria-pressed') == 'false', 'Typing must not activate a model hotkey'
            page.locator('#fixtureHotkeyInput').evaluate('(el) => el.remove()')
            root.locator('.companion-menu-btn').click()
            watermark.click()
            assert watermark.get_attribute('aria-pressed') == 'true'
            watermark.click()
            assert watermark.get_attribute('aria-pressed') == 'false'
            root.locator('.companion-menu-btn').click()
            print('PASS: original Snow S+Y and panel button toggle the rendered watermark', flush=True)
            stage_image = Image.open(io.BytesIO(root.locator('canvas').screenshot()))
            assert len(stage_image.getcolors(stage_image.width * stage_image.height) or []) > 200, 'Second model rendered blank'
            page.screenshot(path=str(output / 'companion-second.png'))
            page.reload(wait_until='networkidle')
            page.wait_for_selector('#companion[data-state="ready"]', timeout=120000)
            assert '雪女' in root.locator('canvas').get_attribute('aria-label')
            assert watermark.count() == 1, 'VTS hotkeys must survive a refresh'
            page.locator('#settingsBtn').click()
            page.locator('#companionRemove').click()
            page.wait_for_function("document.getElementById('companionModelStatus').textContent === '尚未选择模型'")
            assert root.is_hidden() and page.locator('#companionToggle').is_disabled()
            print('PASS: second VTS archive renders, persists and can be removed', flush=True)
        # First-time desktop behavior and graceful lack of WebGL, in isolation.
        desktop_context = browser.new_context(viewport={'width': 1280, 'height': 800}, storage_state={'cookies': context.cookies(), 'origins': []})
        desktop_page = desktop_context.new_page()
        desktop_page.add_init_script("const original=HTMLCanvasElement.prototype.getContext;HTMLCanvasElement.prototype.getContext=function(type,...args){return type==='webgl'?null:original.call(this,type,...args)}")
        desktop_page.goto(base + '#vrc-desktop', wait_until='networkidle')
        assert desktop_page.locator('#companion').is_hidden()
        choose_model(desktop_page, model)
        desktop_page.wait_for_selector('#companion[data-state="error"]')
        assert '图形加速' in desktop_page.locator('#companion .companion-status').inner_text()
        assert desktop_page.locator('#settingsBtn').is_enabled()
        desktop_context.close()
        print(json.dumps({'ok': True, 'expressions': 23, 'actions': 7, 'screenshots': str(output), 'pageErrors': errors}, ensure_ascii=False))
        browser.close()


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--base')
    parser.add_argument('--exe', type=Path, default=Path('build/live2d/vrc-library-preview.exe'))
    parser.add_argument('--core', type=Path, help='Local official Cubism Web R4 SDK ZIP or Core file')
    parser.add_argument('--model', type=Path, required=True, help='DeepSeek VTS ZIP for the expression and lifecycle assertions')
    parser.add_argument('--second', type=Path, help='Snow model VTS ZIP for the replacement test')
    parser.add_argument('--output', type=Path, default=Path('build/live2d/screenshots'))
    args = parser.parse_args()
    if args.base:
        run(args.base, args.output, args.model, args.second)
    else:
        if not args.core or not args.core.is_file():
            parser.error('provide the local official Core file with --core, or use --base with a configured server')
        # with_server.py launches through cmd.exe on Windows; terminating that
        # shell can leave its server alive. Own the actual process directly.
        with tempfile.TemporaryDirectory(prefix='vrc-companion-') as work:
            directory = Path(work)
            fixture = directory / 'fixture'
            fixture.mkdir()
            with socket.socket() as probe:
                probe.bind(('127.0.0.1', 0))
                port = probe.getsockname()[1]
            server = subprocess.Popen([str(args.exe.resolve()), '-listen', f'127.0.0.1:{port}', '-data', str(directory / 'data'),
                '-roots', str(fixture), '-admin', 'tester:tester-pass'], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL,
                creationflags=subprocess.CREATE_NO_WINDOW)
            try:
                base = f'http://127.0.0.1:{port}/'
                for attempt in range(100):
                    try:
                        with urllib.request.urlopen(base + 'healthz', timeout=1):
                            break
                    except OSError:
                        if server.poll() is not None:
                            raise RuntimeError('Temporary server exited')
                        time.sleep(.1)
                else:
                    raise RuntimeError('Temporary server did not start')
                run(base, args.output, args.model, args.second,
                    (args.core.resolve(), directory / 'data/live2d/live2dcubismcore.min.js'))
            finally:
                server.terminate()
                server.wait(timeout=15)

