"""Payhip's hosted shop pages. Only public card fields leave the profile."""
import re
from urllib.parse import urlsplit

SHOP = re.compile(r'[A-Za-z0-9_-]{1,100}')
ORIGIN = 'https://payhip.com'

CARDS = r"""mode => {
  const out = new Map();
  const text = el => (el?.textContent || '').trim().replace(/\s+/g, ' ').slice(0, 450);
  const own = !!document.querySelector('.account-type-switcher-wrapper,.account-type-switcher-link');
  const shop = own ? '' : text(document.querySelector('.logo-link'));
  const links = document.querySelectorAll('a[href]');
  for (const a of links) {
    if (a.closest('header,nav,aside,footer,[role=navigation]')) continue;
    let link;
    try { link = new URL(a.href); } catch { continue; }
    if (link.origin !== 'https://payhip.com') continue;
    const code = mode === 'owned'
      ? link.pathname.match(/^(?:\/[\w-]+)?\/b-account\/(?:digital|products?|downloads?)\/([\w-]+)\/?$/i)?.[1]
      : link.pathname.match(/^\/b\/([\w-]+)\/?$/)?.[1];
    if (!code) continue;
    const box = a.closest('.product-card-wrapper, .grid-item, .product-card, .product-wrapper, .wishlist-row, article') || a.parentElement;
    const img = box?.querySelector('img');
    const name = text(box?.querySelector('.product-name,.card__heading,h1,h2,h3,h4,h5,.title')) || text(a) || img?.alt || '';
    const row = { url:'https://payhip.com/b/'+code, name, shop, thumb:img?.currentSrc || img?.src || '',
      price:text(box?.querySelector('.product-price,.price,.card-price')) };
    if (!out.get(code)?.name) out.set(code, row);
    if (out.size >= 200) break;
  }
  const next = Array.from(document.querySelectorAll('a[rel=next],.pagination a,a.next')).find(a =>
    a.rel === 'next' || /next|›|»/i.test(text(a)));
  const empty = !!document.querySelector('.empty-state,.no-products,.wishlist-empty') ||
    /no (?:products|purchases|items)|you (?:haven't|don't have)|wishlist is empty/i.test(document.body.innerText);
  return {cards:[...out.values()], next:next?.href || '', empty};
}"""

DETAIL = r"""() => {
  const meta = key => document.querySelector('meta[property="'+key+'"],meta[name="'+key+'"]')?.content || '';
  const text = selector => document.querySelector(selector)?.innerText?.trim() || '';
  return {name:meta('og:title') || text('h1'), shop:meta('author') || text('.store-name,.seller-name,.logo-link'),
    thumb:meta('og:image'), desc:(text('.product-description,.product-description-wrapper') || meta('og:description')).slice(0,6000),
    price:text('.product-price,.price') || [meta('product:price:currency'),meta('product:price:amount')].join(' ').trim(),
    images:Array.from(document.querySelectorAll('.product-image img,.product-gallery img,.product-images img')).slice(0,12).map(img=>img.currentSrc||img.src)};
}"""


async def payhip_page(page, body):
    mode = body.get('action')
    shop = body.get('shop', '')
    if mode in ('owned', 'wish') and SHOP.fullmatch(shop):
        path = f'/{shop}/b-account' + ('/wishlists' if mode == 'wish' else '')
    elif mode == 'detail' and SHOP.fullmatch(body.get('code', '')):
        path = '/b/' + body['code']
    elif mode == 'catalog':
        path = '/marketplace/3d'
    else:
        return {'error': 'invalid'}
    index = body.get('page', 1)
    if not isinstance(index, int) or not 1 <= index <= 200:
        return {'error': 'invalid'}
    target = ORIGIN + path + (f'?page={index}' if index > 1 else '')
    response = await page.goto(target, wait_until='domcontentloaded', timeout=20000)
    await page.wait_for_timeout(800)
    current = urlsplit(page.url)
    if current.scheme != 'https' or current.netloc != 'payhip.com' or current.path.rstrip('/') != path:
        return {'error': 'login'}
    if not response or response.status != 200 or await page.locator('input[type=password]:visible, #challenge-running, #challenge-form').count():
        return {'error': 'verify'}
    if mode == 'detail':
        result = await page.evaluate(DETAIL)
        if not result.get('name') or 'just a moment' in result['name'].lower():
            return {'error': 'verify'}
        return {'cards': [dict(result, url=target)]}
    result = await page.evaluate(CARDS, mode)
    if not result['cards'] and not result['empty']:
        return {'error': 'verify'}
    if result['next']:
        from urllib.parse import parse_qs
        link = urlsplit(result['next'])
        if link.netloc != 'payhip.com' or link.path.rstrip('/') != path or parse_qs(link.query).get('page') != [str(index + 1)]:
            return {'error': 'pagination'}
    return {'cards': result['cards'], 'more': bool(result['next'])}
