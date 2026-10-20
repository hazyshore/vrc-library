import unittest
from unittest.mock import patch, MagicMock
import tempfile
from types import SimpleNamespace
from worker import product_url, BLOCKED_TEXT, SEARCH_ERROR_TEXT, SearchBrowser, browser_proxy, lens_crop_is_full, lens_drag_points


class ProductLinks(unittest.TestCase):
    def test_full_image_selection_uses_image_edges_and_checks_all_four_bounds(self):
        state = {'image':{'x':100,'y':100,'width':400,'height':300}, 'corners':{
            '0':{'value':10,'x':140,'y':160,'width':16,'height':16},
            '1':{'value':20}, '3':{'value':60,'x':340,'y':340,'width':16,'height':16}, '2':{'value':80}}}
        browser = SearchBrowser('unused')
        page = MagicMock()
        browser.lens_crop = lambda _: state
        changes = iter((('0','1',0),('3','2',100)))
        def update():
            a,b,value = next(changes)
            state['corners'][a]['value'] = state['corners'][b]['value'] = value
        page.mouse.up.side_effect = update
        browser.select_lens_full_image(page)
        self.assertTrue(lens_crop_is_full(state))
        self.assertEqual(page.mouse.move.call_args_list[0].args,(141,161))
        self.assertEqual(page.mouse.move.call_args_list[1].args,(96,96))
        self.assertEqual(page.mouse.move.call_args_list[3].args,(504,404))
        page.mouse.down.assert_called()
        self.assertEqual(page.wait_for_load_state.call_count,2)
        page.mouse.reset_mock()
        browser.select_lens_full_image(page)
        page.mouse.down.assert_not_called()
        state['corners']['1']['value'] = 1
        self.assertFalse(lens_crop_is_full(state))
        page.mouse.up.side_effect = None
        with self.assertRaises(ValueError):
            browser.select_lens_full_image(page)

    def test_lens_real_handle_centers_move_the_box_instead_of_resizing(self):
        state = {'image':{'x':360,'y':94,'width':415,'height':415},'corners':{
            '0':{'value':10,'x':415.34375,'y':224.84375,'width':28,'height':28},
            '1':{'value':28},'3':{'value':50},'2':{'value':100}}}
        start,end = lens_drag_points(state,'0')
        self.assertEqual(start,(402.5,211.2))
        self.assertEqual(end,(356,90))
        self.assertGreater(abs(start[0]-(415.34375+14)),20)
        self.assertGreater(abs(start[1]-(224.84375+14)),20)

    def verification_browser(self):
        browser = SearchBrowser('unused')
        page = MagicMock()
        page.is_closed.return_value = False
        page.url = 'https://www.google.com/sorry/index?private=value'
        page.viewport_size = {'width':1280,'height':900}
        page.locator.return_value.inner_text.return_value = 'Please verify you are human'
        page.screenshot.return_value = b'jpeg frame'
        browser.blocked_page = page
        return browser, page

    def test_lens_never_returns_candidates_when_full_image_cannot_be_verified(self):
        browser, page = self.verification_browser()
        browser.blocked_page = None
        page.url = 'https://www.google.com/search?vsrid=fixture'
        page.locator.return_value.inner_text.return_value = 'Visual matches'
        browser.context = MagicMock()
        browser.context.new_page.return_value = page
        browser.open = lambda: None
        browser.select_lens_full_image = MagicMock(side_effect=ValueError('partial crop'))
        result = browser.search('lens',b'image')
        self.assertFalse(result['complete'])
        self.assertIn('整张封面',result['error'])
        self.assertEqual(result['candidates'],[])
        page.close.assert_not_called()
        self.assertIs(browser.blocked_page,page)

    def test_retry_after_verification_reuses_the_same_uploaded_image_page(self):
        browser, page = self.verification_browser()
        browser.blocked_page = None
        browser.context = MagicMock()
        browser.context.new_page.return_value = page
        browser.open = lambda: None
        self.assertTrue(browser.search('lens',b'same image')['blocked'])
        page.url = 'https://www.google.com/search?vsrid=fixture'
        page.locator.return_value.inner_text.return_value = 'Visual matches'
        browser.select_lens_full_image = MagicMock(side_effect=ValueError('retain diagnostic page'))
        result = browser.search('lens',b'same image',refresh=True)
        self.assertFalse(result['complete'])
        browser.select_lens_full_image.assert_called_once_with(page)
        self.assertEqual(page.goto.call_count,1)
        self.assertEqual(browser.context.new_page.call_count,1)
        page.close.assert_not_called()

    def test_verification_frame_and_bounded_human_input(self):
        browser, page = self.verification_browser()
        frame = browser.verification_snapshot()
        self.assertTrue(frame['available'])
        self.assertTrue(frame['pending'])
        self.assertEqual(frame['host'], 'www.google.com')
        self.assertNotIn('private', str(frame))
        browser.verification_input({'action':'click','x':0,'y':899})
        page.mouse.click.assert_called_once_with(0,899)
        browser.verification_input({'action':'text','text':'human input'})
        page.keyboard.insert_text.assert_called_once_with('human input')
        for body in ({'action':'navigate','url':'http://127.0.0.1/'}, {'action':'key','key':'Control+L'},
                     {'action':'click','x':float('nan'),'y':5}, {'action':'click','x':1280,'y':5},
                     {'action':'text','text':'line\nbreak'}, {'action':'scroll','x':1,'y':1,'delta':1000}):
            with self.assertRaises(ValueError):
                browser.verification_input(body)
        page.url = 'http://127.0.0.1/private'
        self.assertFalse(browser.verification_snapshot()['available'])
        with self.assertRaises(ValueError):
            browser.verification_input({'action':'click','x':1,'y':1})

    def test_headless_verification_page_is_retained_and_can_be_discarded(self):
        browser, page = self.verification_browser()
        browser.blocked_page = None
        browser.context = MagicMock()
        browser.context.new_page.return_value = page
        browser.open = lambda: None
        result = browser.search('lens',b'image')
        self.assertTrue(result['blocked'])
        self.assertIs(browser.blocked_page,page)
        page.close.assert_not_called()
        self.assertTrue(browser.search('lens',b'image')['blocked'])
        browser.verification_input({'action':'discard'})
        page.close.assert_called_once()
        self.assertFalse(browser.verification_snapshot()['available'])

    def test_explicit_proxy_configuration(self):
        self.assertIsNone(browser_proxy(''))
        for value in ('http://192.168.1.2:7890', 'socks5://192.168.1.2:1080'):
            self.assertEqual(browser_proxy(value), {'server':value})
        for value in ('file:///tmp/proxy', 'http://user:secret@host:80', 'http://host:bad', 'http://host/path', 'http://host?secret=key'):
            with self.assertRaises(ValueError) as error:
                browser_proxy(value)
            self.assertNotIn(value, str(error.exception))

    def test_proxy_reaches_browser_and_failed_launch_can_retry(self):
        driver = MagicMock()
        driver.chromium.launch_persistent_context.side_effect = [RuntimeError('launch failed'), MagicMock()]
        with tempfile.TemporaryDirectory() as data, patch.dict('os.environ', {'SOURCE_WORKER_PROXY':'http://192.168.1.2:7890'}), patch('worker.sync_playwright') as factory:
            factory.return_value.start.return_value = driver
            browser = SearchBrowser(data)
            with self.assertRaises(RuntimeError):
                browser.open()
            driver.stop.assert_called_once()
            self.assertIsNone(browser.pw)
            browser.open()
            options = driver.chromium.launch_persistent_context.call_args.kwargs
            self.assertEqual(options['proxy'], {'server':'http://192.168.1.2:7890'})
            self.assertTrue(options['chromium_sandbox'])
            browser.close()

    def test_platforms_and_tracking(self):
        self.assertEqual(product_url('https://zde.booth.pm/items/5070785?x=1'),'https://booth.pm/ja/items/5070785')
        self.assertEqual(product_url('https://torinyan.gumroad.com/l/ewrqh?layout=profile'),'https://torinyan.gumroad.com/l/ewrqh')
        self.assertEqual(product_url('https://jinxxy.com/author/product'),'https://jinxxy.com/author/product')
        self.assertEqual(product_url('https://artist.itch.io/hair'),'https://artist.itch.io/hair')
        self.assertEqual(product_url('https://payhip.com/b/hair'),'https://payhip.com/b/hair')
        self.assertEqual(product_url('https://www.payhip.com/b/hair?ref=x'),'https://payhip.com/b/hair')

    def test_no_homepage_spoofed_host_or_protocol(self):
        for url in ['https://booth.pm/','https://artist.gumroad.com/','https://jinxxy.com/artist',
                    'https://booth.pm.evil.example/items/5070785','https://booth.pm@evil.example/items/5070785',
                    'http://booth.pm/ja/items/5070785','file:///etc/passwd','https://127.0.0.1/l/x',
                    'https://artist.gumroad.com:443/l/hair','https://booth.pm/ja/items/not-a-number']:
            self.assertEqual(product_url(url),'',url)

    def test_verification_is_not_empty_result(self):
        self.assertTrue(BLOCKED_TEXT.search('Our systems have detected unusual traffic'))
        self.assertTrue(BLOCKED_TEXT.search('Please verify you are human'))
        self.assertFalse(BLOCKED_TEXT.search('No matching results'))
        self.assertTrue(SEARCH_ERROR_TEXT.search('Unable to process this search. Please try a different image or keywords.'))
        self.assertFalse(SEARCH_ERROR_TEXT.search('No matching results'))

    def test_redirects_resolved_without_contacting_shop_or_unknown_host(self):
        for destination,expected in [('https://torinyan.gumroad.com/l/ewrqh','https://torinyan.gumroad.com/l/ewrqh'),('http://127.0.0.1/private',''),('https://evil.example/steal','')]:
            requests=[]
            def get(url,**options):
                requests.append(url)
                self.assertEqual(options['max_redirects'],0)
                return SimpleNamespace(status=302,headers={'location':destination},dispose=lambda:None)
            browser=SearchBrowser('unused')
            browser.context=SimpleNamespace(request=SimpleNamespace(get=get))
            self.assertEqual(browser.resolve_product('https://www.google.com/goto?url=opaque'),expected)
            self.assertEqual(requests,['https://www.google.com/goto?url=opaque'])

    def test_explicit_retry_bypasses_image_cache(self):
        import hashlib
        browser=SearchBrowser('unused')
        image=b'test bytes'
        browser.cache['bing:full-image-v4:'+hashlib.sha256(image).hexdigest()]={'complete':True,'candidates':[]}
        def sentinel(): raise RuntimeError('fresh browser requested')
        browser.open=sentinel
        self.assertTrue(browser.search('bing',image)['complete'])
        with self.assertRaisesRegex(RuntimeError,'fresh browser requested'):
            browser.search('bing',image,refresh=True)

if __name__ == '__main__':
    unittest.main()
