"""Read the signed-in buyer's library using this profile's own browser context."""
import hashlib
from html.parser import HTMLParser
import json
import re
from urllib.parse import urljoin, urlsplit

ORIGIN = 'https://gumroad.com'
CODE = re.compile(r'[A-Za-z0-9_-]{1,160}')


class PageData(HTMLParser):
    def __init__(self):
        super().__init__()
        self.page = None
        self.recording = False

    def handle_starttag(self, tag, attrs):
        raw = dict(attrs).get('data-page')
        if raw and not self.page:
            if tag == 'script':
                self.recording = True
            elif raw.lstrip().startswith('{'):
                self.page = json.loads(raw)

    def handle_data(self, text):
        if self.recording and not self.page:
            self.page = json.loads(text)

    def handle_endtag(self, tag):
        if tag == 'script':
            self.recording = False


def identity(value):
    return hashlib.sha256(str(value).encode()).hexdigest()


def public_product(product, purchase):
    link = urlsplit(purchase.get('product_long_url') or product.get('url') or '')
    creator = product.get('creator') or {}
    profile = urlsplit(creator.get('profile_url') or '')
    host = 'gumroad.com'
    for domain in (link.hostname, profile.hostname):
        if domain and re.fullmatch(r'[\w-]+\.gumroad\.com', domain) and domain not in ('app.gumroad.com', 'www.gumroad.com'):
            host = domain
            break
    match = re.fullmatch(r'/l/([\w-]+)/?', link.path)
    code = (match and match[1]) or purchase.get('product_permalink') or product.get('custom_permalink') or product.get('permalink')
    if isinstance(code, str) and CODE.fullmatch(code):
        return f'https://{host}/l/{code}'
    return ''


def purchase_url(raw):
    url = urlsplit(urljoin(ORIGIN, raw or ''))
    if url.scheme == 'https' and url.netloc in ('app.gumroad.com', 'gumroad.com') and re.fullmatch(r'/d/[\w=-]+/?', url.path):
        return ORIGIN + url.path
    return ''


def content_files(items, folders=()):
    for item in items:
        if item.get('type') == 'folder' and len(folders) < 12:
            yield from content_files(item.get('children') or [], folders + (item.get('name') or 'Folder',))
        elif item.get('type') == 'file':
            yield folders, item


class GumroadLibrary:
    def __init__(self, request):
        self.request = request
        self.purchases = {}
        self.files = {}

    async def fetch(self, url, params=None, signed=False):
        headers = {'Accept': 'application/json' if signed else 'text/html'}
        for _ in range(4):
            response = await self.request.get(url, params=params, headers=headers, max_redirects=0, timeout=20000)
            try:
                if response.status == 429:
                    return {'error': 'limited'}
                if response.status in (401, 403):
                    return {'error': 'login'}
                if 300 <= response.status < 400:
                    dest = urljoin(url, response.headers.get('location', ''))
                    if urlsplit(dest).path.startswith(('/login', '/sign_in')):
                        return {'error': 'login'}
                    target = urlsplit(dest)
                    if target.scheme != 'https' or target.netloc not in ('app.gumroad.com', 'gumroad.com'):
                        return {'error': 'verify'}
                    if target.path != urlsplit(url).path and not purchase_url(dest):
                        return {'error': 'verify'}
                    url = dest
                    if target.query:
                        params = None
                    continue
                if response.status != 200:
                    return {'error': 'unavailable'}
                if signed:
                    rows = (await response.json()).get('files') or []
                    if len(rows) != 1 or not rows[0].get('url'):
                        return {'error': 'unavailable'}
                    return {'url': rows[0]['url']}
                parser = PageData()
                parser.feed(await response.text())
                if not isinstance(parser.page, dict):
                    return {'error': 'verify'}
                return parser.page
            finally:
                await response.dispose()
        return {'error': 'verify'}

    async def library(self, page, archived):
        if not isinstance(page, int) or not 1 <= page <= 500:
            return {'error': 'invalid'}
        if page == 1 and not archived:
            self.purchases.clear()
            self.files.clear()
        data = await self.fetch(ORIGIN + '/library', {
            'page': page, 'sort': 'purchase_date', 'show_archived_only': 'true' if archived else 'false'})
        if 'error' in data:
            return data
        props = data.get('props') or {}
        if data.get('component') not in ('Library', 'Library/Index') or not isinstance(props.get('results'), list):
            return {'error': 'login'}
        pagination = props.get('pagination') or {}
        if pagination.get('page', page) != page or not isinstance(pagination.get('pages'), int):
            return {'error': 'invalid'}
        cards = []
        for row in props['results']:
            product, purchase = row.get('product') or {}, row.get('purchase') or {}
            url = purchase_url(purchase.get('download_url'))
            if not url or not purchase.get('id'):
                continue
            key = identity(purchase['id'])
            self.purchases[key] = (url, product)
            cards.append(dict(id=key, url=public_product(product, {}), name=product.get('name') or '',
                              shop=(product.get('creator') or {}).get('name') or '',
                              thumb=product.get('thumbnail_url') or '', variant=purchase.get('variants') or ''))
        return {'pages': pagination['pages'], 'items': cards}

    async def content(self, key):
        if key not in self.purchases:
            return {'error': 'expired'}
        url, product = self.purchases[key]
        data = await self.fetch(url)
        if 'error' in data:
            return data
        props = data.get('props') or {}
        token = props.get('token') or ''
        content = props.get('content') or {}
        purchase = props.get('purchase') or {}
        if not re.fullmatch(r'[\w=-]{1,256}', token) or not isinstance(content.get('content_items'), list):
            return {'error': 'verify'}
        files = []
        skipped = 0
        for folders, item in content_files(content['content_items']):
            fid = item.get('id')
            size = item.get('file_size')
            name = (item.get('file_name') or '').strip()
            ext = (item.get('extension') or '').lower().lstrip('.')
            if not fid or not name or not item.get('download_url') or not isinstance(size, int) or size <= 0:
                skipped += 1
                continue
            if ext and not name.lower().endswith('.' + ext):
                name += '.' + ext
            file_key = identity(fid)
            self.files[key, file_key] = (token, str(fid))
            files.append(dict(id=file_key, folders=folders, name=name, size=size, updated=item.get('updated_at') or ''))
        return dict(url=public_product(product, purchase), files=files, skipped=skipped)

    async def command(self, body):
        action, key = body.get('action'), body.get('purchase')
        if action == 'library':
            return await self.library(body.get('page'), body.get('archived') is True)
        if action == 'content':
            return await self.content(key)
        if action == 'resolve':
            ref = self.files.get((key, body.get('file')))
            if not ref:
                return {'error': 'expired'}
            token, fid = ref
            return await self.fetch(f'{ORIGIN}/r/{token}/product_files.json',
                                    {'product_file_ids[]': fid}, signed=True)
        return {'error': 'invalid'}
