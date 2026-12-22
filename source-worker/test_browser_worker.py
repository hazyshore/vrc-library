import asyncio
import json
from html import escape
from unittest.mock import AsyncMock
from gumroad_library import GumroadLibrary, ORIGIN
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
import tempfile
import os
import threading
import time
import unittest

from browser_worker import BrowserService, allowed_url, profile_name, number, browser_proxy


class BrowserBoundaryTests(unittest.TestCase):
    def test_urls(self):
        for url in ['http://booth.pm','https://127.0.0.1/','https://localhost/','https://booth.pm.evil.test/',
                    'https://booth.pm@192.168.1.1','file:///etc/passwd','https://booth.pm:8443','https://evil.test/',
                    'https://forum.ripper.store/search?term=123','https://www.goofish.com/search?q=test','https://login.taobao.com/']:
            self.assertFalse(allowed_url(url,True),url)
        for url in ['https://booth.pm/ja','https://shop.booth.pm/items/1234567','https://accounts.pixiv.net/login']:
            self.assertTrue(allowed_url(url,True),url)
        self.assertTrue(allowed_url('https://booth.pximg.net/file.jpg'))
        self.assertFalse(allowed_url('https://booth.pximg.net/file.jpg',True))
        self.assertFalse(allowed_url('https://169.254.169.254/latest/meta-data/'))
        self.assertTrue(allowed_url('https://novapies.com/b/63Hfh?layout=mp', True))
        self.assertFalse(allowed_url('https://novapies.com/b-account', True))
        self.assertFalse(allowed_url('https://novapies.com.evil.test/b/63Hfh', True))
    def test_scopes_and_pointer(self):
        for value in ['../other','a'*63,'A'*64,'x'*64,None]:
            with self.assertRaises(ValueError):profile_name(value)
        self.assertEqual(profile_name('a'*64),'a'*64)
        for value in [float('nan'),float('inf'),-1,1280,True,'10']:
            with self.assertRaises(ValueError):number({'x':value},'x',0,1279)


class GumroadTests(unittest.IsolatedAsyncioTestCase):
    async def test_purchase_and_file_scope(self):
        def page(component, props):
            raw = escape(json.dumps({'component': component, 'props': props}))
            res = AsyncMock(status=200)
            res.text.return_value = f'<div data-page="{raw}"></div>'
            return res

        request = AsyncMock()
        library = GumroadLibrary(request)
        request.get.return_value = page('Library/Index', {
            'pagination': {'pages': 2, 'page': 1},
            'results': [{'product': {'name': 'Dress', 'creator': {'profile_url': 'https://artist.gumroad.com'}},
                         'purchase': {'id': 'one', 'download_url': ORIGIN + '/d/privatePurchase'}},
                        {'purchase': {'id': 'skip', 'download_url': 'https://wrong.example/d/secret'}}]})
        result = await library.library(1, False)
        self.assertEqual(len(result['items']), 1)
        self.assertNotIn('privatePurchase', json.dumps(result))
        purchase = result['items'][0]['id']
        request.get.return_value = page('UrlRedirects/DownloadPage', {
            'token': 'privateToken', 'purchase': {'product_permalink': 'dress', 'email': 'private@example.org'},
            'content': {'content_items': [{'type': 'folder', 'name': 'Assets', 'children': [
                {'type': 'file', 'id': 'part', 'file_name': 'Pack', 'extension': 'ZIP', 'file_size': 4,
                 'download_url': '/r/privateToken/product_files'},
                {'type': 'file', 'file_name': 'Video', 'file_size': 123}]}]}})
        info = await library.content(purchase)
        self.assertEqual(info['url'], 'https://artist.gumroad.com/l/dress')
        self.assertEqual(info['files'][0]['name'], 'Pack.zip')
        self.assertEqual(info['files'][0]['folders'], ('Assets',))
        self.assertEqual(info['skipped'], 1)
        self.assertNotIn('private', json.dumps(info))
        request.get.return_value = AsyncMock(status=200)
        request.get.return_value.json.return_value = {'files': [{'url': 'https://files.gumroad.com/fixture'}]}
        operation = {'action': 'resolve', 'purchase': purchase, 'file': info['files'][0]['id']}
        self.assertIn('url', await library.command(operation))
        self.assertEqual(request.get.call_args.kwargs['max_redirects'], 0)
        self.assertEqual(request.get.call_args.kwargs['params'], {'product_file_ids[]': 'part'})
        self.assertEqual(await GumroadLibrary(request).command(operation), {'error': 'expired'})

    async def test_login_and_proxy(self):
        self.assertTrue(allowed_url(ORIGIN + '/library', True))
        self.assertFalse(allowed_url('https://gumroad.com.attacker.example/library', True))
        self.assertEqual(browser_proxy('http://mihomo:7890'), {'server': 'http://mihomo:7890'})
        request = AsyncMock()
        request.get.side_effect = [
            AsyncMock(status=301, headers={'location': 'https://app.gumroad.com/library'}),
            AsyncMock(status=302, headers={'location': '/login'}),
        ]
        self.assertEqual(await GumroadLibrary(request).library(1, False), {'error': 'login'})


class BrowserLiveFixtureTests(unittest.IsolatedAsyncioTestCase):
    async def asyncSetUp(self):
        class Fixture(BaseHTTPRequestHandler):
            def log_message(self,*_):pass
            def do_GET(self):
                if self.path=='/file':
                    body=b'PK-local-browser-download-test'
                    self.send_response(200);self.send_header('Content-Type','application/zip')
                    self.send_header('Content-Disposition','attachment; filename="sample.zip"')
                    self.send_header('Content-Length',str(len(body)));self.end_headers();self.wfile.write(body);return
                body=b'''<!doctype html><meta charset="utf-8"><title>Local browser fixture</title>
                <input id="field" style="position:absolute;left:20px;top:20px;width:200px;height:30px">
                <button id="go" style="position:absolute;left:20px;top:80px" onclick="document.title=document.querySelector('input').value">Apply</button>
                <a href="/second" target="_blank" style="position:absolute;left:20px;top:140px">New page</a>
                <button id="alert" style="position:absolute;left:20px;top:200px" onclick="alert('human decision')">Dialog</button>
                <a href="/file" download style="position:absolute;left:20px;top:260px">Download</a>'''
                self.send_response(200);self.send_header('Content-Length',str(len(body)));self.end_headers();self.wfile.write(body)
        self.server=ThreadingHTTPServer(('127.0.0.1',0),Fixture)
        self.thread=threading.Thread(target=self.server.serve_forever,daemon=True);self.thread.start()
        self.origin='http://127.0.0.1:'+str(self.server.server_port)
        self.tmp=tempfile.TemporaryDirectory()
        self.service=BrowserService(self.tmp.name,test_origin=self.origin)
    async def asyncTearDown(self):
        await self.service.close();self.server.shutdown();self.server.server_close();self.thread.join();self.tmp.cleanup()
    async def test_payhip_library_wishlist_detail(self):
        from payhip_library import payhip_page
        session = await self.service.session('e' * 64)
        page = await session['context'].new_page()
        async def fixture(route):
            path = route.request.url
            if 'wishlists' in path:
                body = '<article><a href="/b/coat">Coat</a></article>'
            elif '/b-account' in path:
                body = '<div class="grid-item"><a class="product-name" href="/Fox/b-account/digital/suit?private=1">Suit</a></div><a rel="next" href="?page=2">Next</a>'
            elif '/marketplace/3d' in path:
                body = """<article></article><script>setTimeout(() => {
                    document.querySelector('article').innerHTML = '<a href="https://novapies.com/b/63Hfh?layout=mp&amp;marketplace=search">Winter</a>';
                }, 1050)</script>"""
            else:
                body = '<meta property="og:title" content="Suit"><meta property="og:description" content="Blue">'
            await route.fulfill(status=200, content_type='text/html', body=body)
        await page.route('https://payhip.com/**', fixture)
        await page.route('https://novapies.com/**', fixture)
        owned = await payhip_page(page, dict(action='owned', shop='Fox'))
        self.assertTrue(owned['more'])
        self.assertEqual(owned['cards'][0]['url'], 'https://payhip.com/b/suit')
        self.assertNotIn('private', json.dumps(owned))
        wish = await payhip_page(page, dict(action='wish', shop='Fox'))
        self.assertEqual(wish['cards'][0]['name'], 'Coat')
        detail = await payhip_page(page, dict(action='detail', code='suit'))
        self.assertEqual(detail['cards'][0]['desc'], 'Blue')
        detail = await payhip_page(page, dict(action='detail', code='63Hfh', host='novapies.com'))
        self.assertEqual(detail['cards'][0]['url'], 'https://novapies.com/b/63Hfh')
        catalog = await payhip_page(page, dict(action='catalog'))
        self.assertEqual(catalog['cards'][0]['url'], 'https://novapies.com/b/63Hfh?layout=mp')
        self.assertEqual(await payhip_page(page, dict(action='detail', code='suit', host='example.com')), {'error': 'invalid'})
        self.assertEqual(await payhip_page(page, dict(action='owned', shop='Fox', host='novapies.com')), {'error': 'invalid'})
        self.assertEqual(await payhip_page(page, dict(action='owned', shop='../evil')), {'error': 'invalid'})

    async def test_real_pages_input_tabs_cookie_isolation_and_dialog(self):
        await asyncio.wait_for(self.exercise_browser(),timeout=40)
    async def exercise_browser(self):
        a,b='a'*64,'b'*64
        result=await self.service.command(a,{'action':'navigate','url':self.origin+'/'})
        print('browser fixture: navigated',flush=True)
        self.assertTrue(result['image']);self.assertEqual(len(result['tabs']),1)
        await self.service.command(a,{'action':'click','x':40,'y':35})
        await self.service.command(a,{'action':'text','text':'Material 123'})
        result=await self.service.command(a,{'action':'click','x':40,'y':90})
        self.assertEqual(result['tabs'][0]['title'],'Material 123')
        print('browser fixture: input verified',flush=True)
        sa=await self.service.session(a)
        await sa['context'].add_cookies([{'name':'private-login','value':'account-a','url':self.origin,'expires':time.time()+86400}])
        resultb=await self.service.command(b,{'action':'navigate','url':self.origin+'/','tab':result['tab']})
        self.assertNotEqual(resultb['tab'],result['tab'])
        sb=await self.service.session(b)
        self.assertFalse(await sb['context'].cookies())
        print('browser fixture: account isolation verified',flush=True)
        result=await self.service.command(a,{'action':'new','url':self.origin+'/second'})
        self.assertEqual(len(result['tabs']),2)
        result=await self.service.command(a,{'action':'viewport','width':390,'height':844})
        self.assertEqual((result['width'],result['height']),(390,844))
        print('browser fixture: tabs and viewport verified',flush=True)
        result=await self.service.command(a,{'action':'click','x':40,'y':210})
        self.assertEqual(result['dialog']['message'],'human decision')
        result=await self.service.command(a,{'action':'dialog','accept':False})
        self.assertNotIn('dialog',result)
        print('browser fixture: dialog verified',flush=True)
        blocked=await self.service.command(a,{'action':'click','x':40,'y':270})
        await asyncio.sleep(.1)
        result=await self.service.command(a,{'action':'snapshot'})
        self.assertFalse(result['downloads'],'没有上传权限时不应将网页文件写到 NAS')
        self.assertIn('权限',blocked.get('notice','')+result.get('notice',''))
        await self.service.command(a,{'action':'navigate','url':self.origin+'/second','allowDownloads':True})
        await self.service.command(a,{'action':'click','x':40,'y':270,'allowDownloads':True})
        for _ in range(30):
            result=await self.service.command(a,{'action':'snapshot','allowDownloads':True})
            if result['downloads'] and result['downloads'][0]['status']=='complete':break
            await asyncio.sleep(.05)
        self.assertEqual(result['downloads'][0]['status'],'complete')
        file=Path(self.tmp.name)/a/'downloads'/result['downloads'][0]['id']
        self.assertEqual(file.read_bytes(),b'PK-local-browser-download-test')
        await self.service.close_user(a)
        await self.service.session(a)
        cookies=await self.service.sessions[a]['context'].cookies()
        self.assertEqual(next(c['value'] for c in cookies if c['name']=='private-login'),'account-a')
        with self.assertRaises(ValueError):await self.service.command(a,{'action':'navigate','url':'https://127.0.0.1/'})


if __name__=='__main__':unittest.main()
