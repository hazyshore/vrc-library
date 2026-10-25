import asyncio
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
import tempfile
import os
import threading
import time
import unittest

from browser_worker import BrowserService, allowed_url, profile_name, number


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
    def test_scopes_and_pointer(self):
        for value in ['../other','a'*63,'A'*64,'x'*64,None]:
            with self.assertRaises(ValueError):profile_name(value)
        self.assertEqual(profile_name('a'*64),'a'*64)
        for value in [float('nan'),float('inf'),-1,1280,True,'10']:
            with self.assertRaises(ValueError):number({'x':value},'x',0,1279)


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
