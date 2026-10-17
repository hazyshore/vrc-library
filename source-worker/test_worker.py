import unittest
from types import SimpleNamespace
from worker import product_url, BLOCKED_TEXT, SEARCH_ERROR_TEXT, SearchBrowser


class ProductLinks(unittest.TestCase):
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
        browser.cache['bing:'+hashlib.sha256(image).hexdigest()]={'complete':True,'candidates':[]}
        def sentinel(): raise RuntimeError('fresh browser requested')
        browser.open=sentinel
        self.assertTrue(browser.search('bing',image)['complete'])
        with self.assertRaisesRegex(RuntimeError,'fresh browser requested'):
            browser.search('bing',image,refresh=True)

if __name__ == '__main__':
    unittest.main()
