"""Free browser worker: image -> public search results -> unconfirmed product candidates.

No NAS access, archive access, login, CAPTCHA solving, or automatic product confirmation.
Only this local HTTP service receives a bearer key; it is never sent to search engines.
"""
import argparse
import base64
from collections import OrderedDict
import hashlib
import hmac
from http.server import BaseHTTPRequestHandler, HTTPServer
import json
import os
from pathlib import Path
import re
import time
from urllib.parse import urlsplit, parse_qs, urlunsplit, urljoin

from playwright.sync_api import sync_playwright, TimeoutError as BrowserTimeout

SHOP_TEXT = re.compile(r"booth|gumroad|jinxxy|itch\.io|payhip", re.I)
BLOCKED_TEXT = re.compile(r"unusual traffic|verify you are human|verify that you|not a robot|异常流量|驗證您|验证您|人机验证|captcha", re.I)
SEARCH_ERROR_TEXT = re.compile(r"unable to process this search|无法处理此搜索|無法處理此搜尋", re.I)


def product_url(raw):
    try:
        u = urlsplit(raw)
        if u.scheme != 'https' or u.username or u.password or u.port:
            return ''
        host, path = (u.hostname or '').lower(), u.path.rstrip('/')
        if host == 'booth.pm' or host.endswith('.booth.pm'):
            m = re.fullmatch(r'/(?:[a-z]{2}/)?items/(\d{4,9})', path)
            return 'https://booth.pm/ja/items/' + m[1] if m else ''
        if host == 'gumroad.com' or host.endswith('.gumroad.com'):
            return urlunsplit(('https', host, path, '', '')) if re.fullmatch(r'/l/[^/]+', path) else ''
        if host in ('jinxxy.com', 'www.jinxxy.com'):
            return urlunsplit(('https', host, path, '', '')) if len(path.strip('/').split('/')) == 2 else ''
        if host.endswith('.itch.io'):
            return urlunsplit(('https', host, path, '', '')) if re.fullmatch(r'/[^/]+', path) else ''
        if host in ('payhip.com', 'www.payhip.com') and re.fullmatch(r'/b/[^/]+', path):
            return urlunsplit(('https', 'payhip.com', path, '', ''))
    except ValueError:
        pass
    return ''


# Read only rendered links and their card images. Never use AI overview prose as a product ID.
COLLECT = """() => Array.from(document.querySelectorAll('a[href]')).filter(a =>
  a.getClientRects().length && /booth|gumroad|jinxxy|itch\\.io|payhip/i.test(a.innerText+' '+a.href)
).slice(0,40).map(a => {
  let img=null, p=a;
  for(let n=0;n<4 && p;n++,p=p.parentElement) {
    const images=Array.from(p.querySelectorAll('img')).filter(i=>i.naturalWidth>=80 && i.naturalHeight>=60);
    if(images.length===1){img=images[0];break;}
    if(images.length>1)break;
  }
  return {url:a.href,name:(a.querySelector('h3')?.innerText || a.innerText).slice(0,450),
    thumb:img?.currentSrc || ''};
})"""


class SearchBrowser:
    def __init__(self, data, channel='', headed=False):
        self.data, self.channel, self.headed = Path(data), channel, headed
        self.pw = self.context = None
        self.cache = OrderedDict()
        self.blocked_page = None

    def open(self):
        if self.context:
            return
        self.data.mkdir(parents=True, exist_ok=True)
        self.pw = sync_playwright().start()
        options = dict(headless=not self.headed, locale='en-US', viewport={'width':1280,'height':900},
                       accept_downloads=False, chromium_sandbox=True)
        if self.channel:
            options['channel'] = self.channel
        self.context = self.pw.chromium.launch_persistent_context(str(self.data/'browser'), **options)
        self.context.set_default_timeout(12000)

    def close(self):
        if self.context:
            self.context.close()
        if self.pw:
            self.pw.stop()
        self.context = self.pw = None

    def resolve_product(self, raw):
        direct = product_url(raw)
        if direct:
            return direct
        u = urlsplit(raw)
        if u.scheme != 'https' or u.hostname not in ('www.google.com','www.bing.com'):
            return ''
        if u.path not in ('/goto','/url','/ck/a'):
            return ''
        for k in ('url','q'):
            target = parse_qs(u.query).get(k,[''])[0]
            direct = product_url(target)
            if direct:
                return direct
        # The browser context's HTTP client shares search cookies. Never auto-follow
        # redirects: inspect Location before contacting a new destination.
        try:
            for _ in range(4):
                p = urlsplit(raw)
                target = product_url(raw)
                if target:
                    return target
                if p.scheme != 'https' or p.hostname not in ('www.google.com','www.bing.com') or p.username or p.port:
                    return ''
                response = self.context.request.get(raw,timeout=8000,max_redirects=0)
                try:
                    if response.status not in (301,302,303,307,308):
                        return ''
                    location = response.headers.get('location','')
                    if not location:
                        return ''
                    raw = urljoin(raw,location)
                finally:
                    response.dispose()
            return product_url(raw)
        except Exception:
            return ''

    def search(self, engine, image, refresh=False):
        if self.blocked_page and not self.blocked_page.is_closed():
            if '/sorry/' in self.blocked_page.url or BLOCKED_TEXT.search(self.blocked_page.locator('body').inner_text()):
                return {'complete':False,'blocked':True,'error':'组件浏览器仍在等待人工验证，请先处理后再重试。','candidates':[]}
            self.blocked_page.close()
            self.blocked_page = None
        key = engine + ':' + hashlib.sha256(image).hexdigest()
        if key in self.cache and not refresh:
            self.cache.move_to_end(key)
            return self.cache[key]
        self.open()
        page = self.context.new_page()
        candidates, seen, seen_raw = [], set(), set()
        keep_open = False
        try:
            page.goto('https://www.google.com/imghp?hl=en' if engine == 'lens' else 'https://www.bing.com/images',
                      wait_until='domcontentloaded', timeout=30000)
            # Only dismiss optional cookies; never accept agreements or sign in.
            reject = page.get_by_role('button', name=re.compile(r'^Reject all$|^全部拒绝$|^拒絕全部$'))
            if reject.count() and reject.first.is_visible():
                reject.first.click()
            # Both home pages contain dormant file inputs. Open the visual-search
            # dialog first so its upload handler is initialized.
            button = page.get_by_role('button', name=re.compile(r'Search by image|Search using an image|按图搜索|以圖搜尋|使用图像搜索|Visual Search|视觉搜索', re.I))
            button.first.click()
            payload = {'name':'cover.jpg','mimeType':'image/jpeg','buffer':image}
            if engine == 'lens':
                # The home page also has an AI attachment input. Use the Lens upload
                # button's chooser so a cover never enters the unrelated AI composer.
                upload = page.get_by_role('button',name=re.compile(r'upload a file|upload file|上传文件|上傳檔案',re.I))
                with page.expect_file_chooser(timeout=15000) as chooser:
                    upload.click()
                chooser.value.set_files(payload)
            else:
                upload = page.get_by_role('button',name=re.compile(r'upload.*image|browse|上传图像|上傳影像',re.I))
                with page.expect_file_chooser(timeout=15000) as chooser:
                    upload.first.click()
                chooser.value.set_files(payload)
            deadline = time.monotonic() + 35
            loaded, blocked, text = False, False, ''
            while time.monotonic() < deadline:
                page.wait_for_timeout(1200)
                text = page.locator('body').inner_text(timeout=4000)
                if '/sorry/' in page.url or BLOCKED_TEXT.search(text):
                    blocked = True
                    break
                if SEARCH_ERROR_TEXT.search(text):
                    return {'complete':False,'error':'搜索引擎表示无法处理这张图片；可稍后重试或切换引擎。','candidates':[]}
                u = urlsplit(page.url)
                loaded = (u.path == '/search' and ('vsrid=' in u.query or engine=='bing')) or (
                    engine=='bing' and u.path.startswith('/images/search') and 'insightsToken=' in u.query)
                if loaded and page.locator('a[href]').count() > 10:
                    rows = page.evaluate(COLLECT)
                    if rows or re.search(r'No results|No matching|找不到|没有找到',text,re.I):
                        break
                    if time.monotonic() > deadline-20 and re.search(r'Visual matches|外观匹配|Search results|搜索结果',text,re.I):
                        break
            if blocked:
                if self.headed:
                    keep_open = True
                    self.blocked_page = page
                return {'complete':False,'blocked':True,'error':'搜索引擎要求验证或限制访问，任务已暂停；请稍后重试或在组件浏览器中人工处理。','candidates':[]}
            if not loaded:
                return {'complete':False,'error':'未进入图搜结果页，可能被退回首页或页面结构变化。','candidates':[]}
            unresolved = 0
            resolve_deadline = time.monotonic()+35
            for row in page.evaluate(COLLECT):
                if time.monotonic()>=resolve_deadline:
                    unresolved += 1
                    break
                if row['url'] in seen_raw:
                    continue
                seen_raw.add(row['url'])
                if len(seen_raw)>10:
                    break
                ref = self.resolve_product(row['url'])
                if not ref:
                    if urlsplit(row['url']).hostname in ('www.google.com','www.bing.com'):
                        unresolved += 1
                    continue
                if ref in seen:
                    continue
                seen.add(ref)
                c = {'url':ref,'name':row['name'], 'evidence':('Google Lens' if engine=='lens' else 'Bing')+' 自动图搜候选；尚未人工核对适配版本'}
                thumb = row['thumb']
                if thumb.startswith('data:image/') and ';base64,' in thumb and len(thumb)<110000:
                    c['image'] = thumb.split(';base64,',1)[1]
                elif thumb.startswith('https://'):
                    c['thumb'] = thumb
                candidates.append(c)
                if len(candidates)>=6:
                    break
            if not candidates and unresolved:
                return {'complete':False,'error':'检出了商店条目，但商品跳转链接未能解析；请重试。','candidates':[]}
            query = parse_qs(urlsplit(page.url).query).get('q',[''])[0] if engine=='bing' else ''
            result = {'complete':True,'candidates':candidates,'query':query[:200]}
            self.cache[key] = result
            while len(self.cache)>128:
                self.cache.popitem(last=False)
            return result
        except BrowserTimeout:
            return {'complete':False,'error':'浏览器搜索超时，可能是页面未加载或控件发生变化。','candidates':[]}
        except Exception as exc:
            return {'complete':False,'error':'浏览器组件异常：'+type(exc).__name__,'candidates':[]}
        finally:
            if os.environ.get('SOURCE_WORKER_DEBUG') == '1':
                try:
                    self.data.mkdir(parents=True,exist_ok=True)
                    (self.data/'last-page.txt').write_text(page.url+'\n'+page.locator('body').inner_text(),encoding='utf-8')
                    page.screenshot(path=str(self.data/'last-page.png'))
                except Exception:
                    pass  # Diagnostics must not replace the actual search outcome.
            if not keep_open:
                page.close()


def serve(args):
    token = os.environ.get('SOURCE_WORKER_TOKEN','')
    if not 32 <= len(token) <= 256 or token.startswith('replace-'):
        raise SystemExit('Set SOURCE_WORKER_TOKEN to a random key of at least 32 characters. See README.md.')
    browser = SearchBrowser(args.data, args.channel, args.headed)
    class Handler(BaseHTTPRequestHandler):
        def log_message(self, fmt, *values):
            # Do not log uploaded images, query URLs or credentials.
            pass
        def reply(self, code, body):
            b = json.dumps(body,ensure_ascii=False).encode()
            self.send_response(code)
            self.send_header('Content-Type','application/json; charset=utf-8')
            self.send_header('Content-Length',str(len(b)))
            self.send_header('Cache-Control','no-store')
            self.end_headers()
            try:
                self.wfile.write(b)
            except (BrokenPipeError, ConnectionResetError):
                pass
        def authorized(self):
            return hmac.compare_digest(self.headers.get('Authorization',''), 'Bearer '+token)
        def do_GET(self):
            if not self.authorized():
                self.reply(401,{'error':'Unauthorized'});return
            if self.path != '/health':
                self.reply(404,{});return
            self.reply(200,{'service':'vrc-source-worker','version':1})
        def do_POST(self):
            if not self.authorized():
                self.reply(401,{'error':'Unauthorized'});return
            if self.path != '/search' or self.headers.get('Content-Type','').split(';')[0] != 'application/json':
                self.reply(400,{'error':'Invalid request'});return
            try:
                length = int(self.headers.get('Content-Length','0'))
                if not 1 <= length <= 4*1024*1024:
                    raise ValueError()
                body = json.loads(self.rfile.read(length))
                image = base64.b64decode(body['image'],validate=True)
                engine = body['engine']
                if engine not in ('lens','bing') or len(image)>2*1024*1024 or not image.startswith(b'\xff\xd8\xff'):
                    raise ValueError()
            except (ValueError, KeyError, TypeError):
                self.reply(400,{'error':'Invalid JPEG or engine'});return
            try:
                self.reply(200,browser.search(engine,image,body.get('refresh') is True))
            except Exception as exc:
                self.reply(200,{'complete':False,'error':'浏览器启动失败：'+type(exc).__name__,'candidates':[]})
    server = HTTPServer((args.host,args.port),Handler)
    server.timeout = 1
    print(f'VRC source worker listening on {args.host}:{args.port}',flush=True)
    try:
        server.serve_forever()
    finally:
        server.server_close();browser.close()


if __name__ == '__main__':
    parser = argparse.ArgumentParser()
    parser.add_argument('--host',default='127.0.0.1')
    parser.add_argument('--port',type=int,default=18892)
    parser.add_argument('--data',default='data')
    parser.add_argument('--channel',default='')
    parser.add_argument('--headed',action='store_true',help='Show component browser for manual verification on a desktop')
    serve(parser.parse_args())
