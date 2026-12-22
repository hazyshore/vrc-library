"""Authenticated, per-library-account Chromium viewer, separate from image search."""
import argparse
import asyncio
import base64
import hashlib
import hmac
import ipaddress
import json
import math
import os
from pathlib import Path
import re
import signal
import threading
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from urllib.parse import urlsplit, parse_qs, unquote
from uuid import uuid4

from gumroad_library import GumroadLibrary
from payhip_library import CUSTOM_SHOPS, SHOP, payhip_page

from playwright.async_api import async_playwright, TimeoutError as BrowserTimeout

# BOOTH、Gumroad、Payhip 和登录 / 付款相关站点
TOP_HOSTS = ('payhip.com', 'gumroad.com', 'booth.pm', 'pixiv.net', 'pay.jp', 'stripe.com', 'paypal.com', 'google.com')
RESOURCE_HOSTS = TOP_HOSTS + ('gumroadusercontent.com', 'pximg.net', 'pixiv.org', 'gstatic.com', 'googleusercontent.com',
    'recaptcha.net',
    'imgur.com', 'i.imgur.com', 'gravatar.com', 'cloudflare.com', 'challenges.cloudflare.com',
    'jsdelivr.net', 'cdnjs.com', 'unpkg.com', 'buyee.jp', 'zendesk.com', 'zdassets.com',
    'googletagmanager.com', 'google-analytics.com', 'youtube.com', 'ytimg.com', 'vimeo.com')
PROFILE_RE = re.compile(r'^[0-9a-f]{64}$')
ID_RE = re.compile(r'^[0-9a-f]{32}$')
KEY_RE = re.compile(r'^(?:(?:Control|Shift|Alt|Meta)\+){0,3}(?:[A-Za-z0-9]|Enter|Tab|Escape|Backspace|Delete|ArrowLeft|ArrowRight|ArrowUp|ArrowDown|Home|End|PageUp|PageDown|Space)$')


def browser_proxy(raw):
    u = urlsplit(raw)
    if u.scheme not in ('http', 'https', 'socks5') or not u.hostname or u.query or u.fragment or u.path not in ('', '/'):
        raise ValueError('浏览器代理地址无效')
    options = {'server': u.scheme + '://' + u.netloc.rsplit('@', 1)[-1]}
    if u.username:
        options.update(username=unquote(u.username), password=unquote(u.password or ''))
    return options


def allowed_url(raw, navigation=False, test_origin=''):
    try:
        u = urlsplit(raw)
        if test_origin and raw.startswith(test_origin + '/'):
            return True
        if not navigation and u.scheme in ('data', 'blob'):
            return True
        if raw == 'about:blank':
            return True
        if u.scheme not in (('https',) if navigation else ('https', 'wss')) or u.username or u.password or u.port not in (None, 443):
            return False
        host = (u.hostname or '').lower()
        try:
            ipaddress.ip_address(host)
            return False
        except ValueError:
            pass
        domains = TOP_HOSTS if navigation else RESOURCE_HOSTS
        if host in CUSTOM_SHOPS:
            return not navigation or (u.path.startswith('/b/') and bool(SHOP.fullmatch(u.path[3:].rstrip('/'))))
        return any(host == d or host.endswith('.' + d) for d in domains)
    except (ValueError, TypeError):
        return False


def profile_name(value):
    if not isinstance(value, str) or not PROFILE_RE.fullmatch(value):
        raise ValueError('Invalid account scope')
    return value


def number(body, key, low, high):
    value = body.get(key)
    if not isinstance(value, (int, float)) or isinstance(value, bool) or not math.isfinite(value) or not low <= value <= high:
        raise ValueError('Invalid pointer position')
    return value


class BrowserService:
    def __init__(self, data, channel='', proxy='', test_origin=''):
        self.data, self.channel, self.proxy = Path(data), channel, proxy
        self.test_origin = test_origin  # in-process local tests only; not exposed by CLI/API
        self.pw = None
        self.sessions = {}
        self.open_lock = asyncio.Lock()

    async def session(self, user):
        profile_name(user)
        async with self.open_lock:
            if user in self.sessions:
                return self.sessions[user]
            if len(self.sessions) >= 3:
                idle = [(s['used'], k) for k, s in self.sessions.items()
                        if not s['lock'].locked() and not s['tasks'] and time.monotonic()-s['used'] > 60]
                if not idle:
                    raise ValueError('浏览器忙：最多同时打开三个账号，请稍后重试。')
                await self.close_user(min(idle)[1])
            if not self.pw:
                self.pw = await async_playwright().start()
            folder = self.data/user
            folder.mkdir(parents=True, exist_ok=True, mode=0o700)
            options = dict(headless=True, viewport={'width':1280, 'height':720}, locale='ja-JP',
                           accept_downloads=True, chromium_sandbox=True, service_workers='block')
            if self.channel:
                options['channel'] = self.channel
            if self.proxy:
                options['proxy'] = browser_proxy(self.proxy)
            context = await self.pw.chromium.launch_persistent_context(str(folder/'profile'), **options)
            context.set_default_timeout(5000)
            s = dict(context=context, pages={}, selected='', lock=asyncio.Lock(), used=time.monotonic(),
                     notice='', dialog=None, dialog_event=asyncio.Event(), downloads=[], tasks=set(), folder=folder, allow_downloads=False)
            try:
                saved = json.loads((folder/'downloads.json').read_text())
                s['downloads'] = [d for d in saved if ID_RE.fullmatch(d.get('id','')) and (folder/'downloads'/d['id']).is_file()][:50]
            except (OSError, ValueError, TypeError, AttributeError):
                pass
            self.sessions[user] = s
            async def route(req_route):
                req = req_route.request
                top_navigation = req.is_navigation_request() and req.frame.parent_frame is None
                if allowed_url(req.url, top_navigation, self.test_origin):
                    await req_route.continue_()
                else:
                    if top_navigation:
                        s['notice'] = '该外部地址未在浏览器支持的网站范围内，可复制地址到本机浏览器打开。'
                    await req_route.abort()
            await context.route('**/*', route)
            async def websocket(ws):
                if allowed_url(ws.url, False, self.test_origin):
                    ws.connect_to_server()
                else:
                    await ws.close()
            await context.route_web_socket('**/*', websocket)
            def track(page):
                if page in s['pages'].values():
                    return
                if len(s['pages']) >= 8:
                    asyncio.create_task(page.close())
                    s['notice'] = '最多保留八个标签页，请先关闭不用的标签。'
                    return
                tab = uuid4().hex
                s['pages'][tab] = page
                s['selected'] = tab
                def dialog(d):
                    s.update(dialog=d,selected=tab)
                    s['dialog_event'].set()
                page.on('dialog', dialog)
                page.on('download', lambda d: self.track_download(s, d))
            context.on('page', track)
            for page in context.pages:
                track(page)
            if not s['pages']:
                track(await context.new_page())
            return s

    def track_download(self, s, download):
        async def save():
            if not s['allow_downloads']:
                await download.cancel()
                s['notice'] = '浏览器下载已取消：需要上传和下载原文件权限。'
                return
            if len(s['downloads']) >= 50:
                await download.cancel()
                s['notice'] = '浏览器下载记录已达 50 项，请先在组件数据目录整理下载文件。'
                return
            row = dict(id=uuid4().hex, name=download.suggested_filename[:250], status='downloading')
            s['downloads'].append(row)
            folder = s['folder']/'downloads'
            folder.mkdir(exist_ok=True, mode=0o700)
            try:
                await download.save_as(str(folder/row['id']))
                row['status'] = 'complete'
                row['size'] = (folder/row['id']).stat().st_size
                saved = [d for d in s['downloads'] if d['status'] == 'complete']
                (s['folder']/'downloads.json').write_text(json.dumps(saved, ensure_ascii=False), encoding='utf-8')
                os.chmod(s['folder']/'downloads.json', 0o600)
            except Exception:
                row['status'] = 'failed'
        task = asyncio.create_task(save())
        s['tasks'].add(task)
        task.add_done_callback(s['tasks'].discard)

    async def close_user(self, user):
        s = self.sessions.pop(user, None)
        if s:
            await s['context'].close()
            if s['tasks']:
                await asyncio.gather(*s['tasks'], return_exceptions=True)

    async def close(self):
        for user in list(self.sessions):
            await self.close_user(user)
        if self.pw:
            await self.pw.stop()

    async def janitor(self):
        while True:
            await asyncio.sleep(60)
            async with self.open_lock:
                for user, s in list(self.sessions.items()):
                    if not s['lock'].locked() and not s['tasks'] and time.monotonic()-s['used'] > 600:
                        await self.close_user(user)

    async def interact(self, s, operation):
        """A JavaScript dialog may suspend the input CDP call itself. Return the
        dialog to its human operator instead of waiting for that call to finish."""
        task=asyncio.create_task(operation)
        dialog=asyncio.create_task(s['dialog_event'].wait())
        try:
            ready,_=await asyncio.wait((task,dialog),return_when=asyncio.FIRST_COMPLETED)
            if task in ready:
                return await task
            task.cancel()
            await asyncio.gather(task,return_exceptions=True)
        finally:
            dialog.cancel()
            if not task.done():task.cancel()
            await asyncio.gather(task,dialog,return_exceptions=True)

    async def shop_data(self, user, body, platform):
        session = await self.session(user)
        async with session['lock']:
            session['used'] = time.monotonic()
            if body.get('action') == 'disconnect':
                await session['context'].clear_cookies()
                session.pop('gumroad', None)
                for page in list(session['pages'].values()):
                    if not page.is_closed():
                        await page.close()
                return {'ok': True}
            if platform == 'payhip':
                selected = session['selected']
                page = await session['context'].new_page()
                try:
                    return await payhip_page(page, body)
                finally:
                    await page.close()
                    session['pages'] = {k:p for k,p in session['pages'].items() if not p.is_closed()}
                    session['selected'] = selected
            if 'gumroad' not in session:
                session['gumroad'] = GumroadLibrary(session['context'].request)
            return await session['gumroad'].command(body)

    async def command(self, user, body):
        s = await self.session(user)
        async with s['lock']:
            s['allow_downloads'] = body.get('allowDownloads') is True
            s['used'] = time.monotonic()
            s['pages'] = {k:p for k,p in s['pages'].items() if not p.is_closed()}
            if not s['pages']:
                await s['context'].new_page()
            tab = body.get('tab') or s['selected']
            if tab not in s['pages']:
                tab = next(iter(s['pages']))
            s['selected'] = tab
            page = s['pages'][tab]
            action = body.get('action', 'snapshot')
            try:
                async def operate():
                    nonlocal page
                    if action in ('navigate','new'):
                        url = body.get('url', 'https://booth.pm/ja')
                        if not isinstance(url, str) or len(url)>4096 or not allowed_url(url, True, self.test_origin):
                            raise ValueError('仅支持 BOOTH、Gumroad、Payhip 及其登录页面的 HTTPS 地址。')
                        if action == 'new':
                            if len(s['pages']) >= 8:
                                raise ValueError('最多八个标签页')
                            page = await s['context'].new_page()
                        await page.goto(url, wait_until='domcontentloaded', timeout=20000)
                    elif action == 'back':
                        await page.go_back(wait_until='domcontentloaded', timeout=20000)
                    elif action == 'forward':
                        await page.go_forward(wait_until='domcontentloaded', timeout=20000)
                    elif action == 'reload':
                        await page.reload(wait_until='domcontentloaded', timeout=20000)
                    elif action == 'viewport':
                        await page.set_viewport_size({'width':int(number(body,'width',360,1920)),
                                                      'height':int(number(body,'height',600,1200))})
                    elif action == 'close':
                        await page.close()
                        s['pages'].pop(tab, None)
                        if not s['pages']:
                            await s['context'].new_page()
                        s['selected'] = next(iter(s['pages']))
                    elif action in ('click','drag','scroll'):
                        viewport = page.viewport_size or {'width':1280,'height':900}
                        x,y = number(body,'x',0,viewport['width']-1),number(body,'y',0,viewport['height']-1)
                        if action == 'click':
                            await page.mouse.click(x,y,click_count=2 if body.get('double') else 1)
                        elif action == 'drag':
                            x2,y2 = number(body,'x2',0,viewport['width']-1),number(body,'y2',0,viewport['height']-1)
                            await page.mouse.move(x,y);await page.mouse.down()
                            try:
                                await page.mouse.move(x2,y2,steps=12)
                            finally:
                                await page.mouse.up()
                        else:
                            await page.mouse.move(x,y)
                            await page.mouse.wheel(0,number(body,'delta',-1800,1800))
                    elif action == 'text':
                        text = body.get('text','')
                        if not isinstance(text,str) or len(text)>4096:
                            raise ValueError('文字过长')
                        await page.keyboard.insert_text(text)
                    elif action == 'key':
                        key = body.get('key','')
                        if not isinstance(key,str) or not KEY_RE.fullmatch(key):
                            raise ValueError('不支持的按键')
                        await page.keyboard.press(key)
                    elif action == 'dialog':
                        if s['dialog']:
                            dialog,s['dialog'] = s['dialog'],None
                            s['dialog_event'].clear()
                            if body.get('accept') is True:
                                await dialog.accept(str(body.get('text',''))[:4096])
                            else:
                                await dialog.dismiss()
                    elif action == 'selection':
                        return {'selection':(await page.evaluate('String(window.getSelection())'))[:20000]}
                    elif action not in ('snapshot','select'):
                        raise ValueError('不支持的浏览器操作')
                if action == 'dialog':
                    value = await operate()
                else:
                    value = await self.interact(s,operate())
                if value is not None:
                    return value
            except BrowserTimeout:
                s['notice'] = '页面仍在加载，可稍后刷新画面；登录和标签页会保留。'
            s['pages'] = {k:p for k,p in s['pages'].items() if not p.is_closed()}
            if not s['pages']:
                await s['context'].new_page()
            if s['selected'] not in s['pages']:
                s['selected'] = next(iter(s['pages']))
            page = s['pages'][s['selected']]
            # Dialogs pause page JavaScript. Expose a human choice before evaluating
            # titles or requesting another frame, otherwise an alert can deadlock UI.
            tabs = []
            # Popups/download tabs can arrive or close while title() yields.
            for key, tab_page in list(s['pages'].items()):
                if tab_page.is_closed():continue
                try:
                    title = tab_page.url if s['dialog'] else await tab_page.title()
                except Exception:
                    if tab_page.is_closed():continue
                    title = tab_page.url
                tabs.append(dict(id=key,title=title[:120],url=tab_page.url))
            viewport = page.viewport_size or {'width':1280,'height':900}
            result = dict(tabs=tabs,tab=s['selected'],url=page.url,**viewport,
                          downloads=s['downloads'],notice=s['notice'])
            s['notice'] = ''
            if s['dialog']:
                d = s['dialog']
                result['dialog'] = dict(type=d.type,message=d.message[:1500])
                return result
            image = await page.screenshot(type='jpeg',quality=82,timeout=5000)
            result['hash'] = hashlib.sha256(image).hexdigest()
            if result['hash'] != body.get('hash'):
                result['image'] = base64.b64encode(image).decode('ascii')
            return result


def serve(args):
    token = os.environ.get('STORE_BROWSER_TOKEN','')
    if not 32 <= len(token) <= 256 or token.startswith('replace-'):
        raise SystemExit('Set STORE_BROWSER_TOKEN to a private random token of 32+ characters.')
    loop = asyncio.new_event_loop()
    service = BrowserService(args.data,args.channel,os.environ.get('STORE_BROWSER_PROXY',''))
    thread = threading.Thread(target=loop.run_forever,daemon=True);thread.start()
    asyncio.run_coroutine_threadsafe(service.janitor(),loop)
    class Handler(BaseHTTPRequestHandler):
        def log_message(self,*args):
            pass  # no addresses, entered text, credentials or cookies in logs
        def reply(self,status,value):
            data = json.dumps(value,ensure_ascii=False).encode()
            self.send_response(status);self.send_header('Content-Type','application/json; charset=utf-8')
            self.send_header('Cache-Control','no-store');self.send_header('Content-Length',str(len(data)))
            self.end_headers()
            try:self.wfile.write(data)
            except (BrokenPipeError,ConnectionResetError):pass
        def auth(self):
            if hmac.compare_digest(self.headers.get('Authorization',''),'Bearer '+token):return True
            self.reply(401,{'error':'Unauthorized'});return False
        def do_GET(self):
            if not self.auth():return
            path = urlsplit(self.path)
            if path.path == '/health':
                self.reply(200,{'service':'vrc-store-browser','protocol':1});return
            if path.path == '/download':
                query = parse_qs(path.query)
                try:
                    user = profile_name(query.get('profile',[''])[0]);key=query.get('id',[''])[0]
                    if not ID_RE.fullmatch(key):raise ValueError()
                    file = Path(args.data)/user/'downloads'/key
                    if not file.is_file():raise ValueError()
                    self.send_response(200);self.send_header('Content-Type','application/octet-stream')
                    self.send_header('Content-Length',str(file.stat().st_size));self.end_headers()
                    with file.open('rb') as src:
                        while data:=src.read(256*1024):self.wfile.write(data)
                except (ValueError,OSError):
                    self.reply(404,{'error':'Download not available'})
                return
            self.reply(404,{'error':'Not found'})
        def do_POST(self):
            if not self.auth():return
            if self.path not in ('/command', '/gumroad', '/payhip') or self.headers.get('Content-Type','').split(';')[0]!='application/json':
                self.reply(400,{'error':'Invalid request'});return
            try:
                size = int(self.headers.get('Content-Length','0'))
                if not 0<size<=24000:raise ValueError('Invalid request size')
                body = json.loads(self.rfile.read(size))
                if not isinstance(body,dict):raise ValueError('Invalid request')
                user=profile_name(body.pop('profile',''))
                operation = service.command(user, body) if self.path == '/command' else service.shop_data(user, body, self.path[1:])
                future=asyncio.run_coroutine_threadsafe(operation,loop)
                self.reply(200,future.result(timeout=35))
            except ValueError as exc:
                self.reply(400,{'error':'invalid' if self.path != '/command' else str(exc)[:250]})
            except Exception:
                if 'future' in locals():future.cancel()
                self.reply(503,{'error':'浏览器暂时不可用，请刷新；若未启动，请先连接浏览器组件。'})
    server = ThreadingHTTPServer((args.host,args.port),Handler)
    server.daemon_threads = True
    def stop(*_):raise KeyboardInterrupt()
    signal.signal(signal.SIGTERM,stop)
    print(f'VRC store browser listening on {args.host}:{args.port}',flush=True)
    try:server.serve_forever()
    except KeyboardInterrupt:pass
    finally:
        server.server_close()
        asyncio.run_coroutine_threadsafe(service.close(),loop).result(timeout=20)
        loop.call_soon_threadsafe(loop.stop);thread.join(timeout=5)


if __name__=='__main__':
    parser=argparse.ArgumentParser()
    parser.add_argument('--host',default='127.0.0.1');parser.add_argument('--port',type=int,default=18894)
    parser.add_argument('--data',default='browser-data');parser.add_argument('--channel',default='')
    serve(parser.parse_args())
