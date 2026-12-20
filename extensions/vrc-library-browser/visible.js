import { product, stores } from './common.js';

// 商店拒绝后台请求时，在用户已打开的购买页中读取商品卡片。
export async function visiblePage(platform, store) {
  const shop = stores[platform];
  const tabs = await chrome.tabs.query({ url: shop.origins });
  const target = tabs.sort((a, b) => b.lastAccessed - a.lastAccessed).find(t => {
    const u = new URL(t.url);
    if (platform === 'payhip') return u.hostname === 'payhip.com' && u.pathname.replace(/\/$/, '') === '/' + store + '/b-account';
    if (platform === 'gumroad') return ['gumroad.com', 'app.gumroad.com'].includes(u.hostname) && /^\/library\/?$/.test(u.pathname);
    if (platform === 'itch.io') return u.hostname === 'itch.io' && /^\/my-purchases\/?$/.test(u.pathname);
    return u.hostname === 'accounts.booth.pm' && /^\/library(?:\/gifts|\/free_downloads)?\/?$/.test(u.pathname);
  });
  if (!target) throw new Error('请先在同一浏览器打开该商店的购买页。');
  const [{ result }] = await chrome.scripting.executeScript({
    target: { tabId: target.id },
    args: [target.url, platform],
    func: async (expected, site) => {
      if (location.href !== expected) return null;
      if (site === 'gumroad') {
        const rows = [];
        for (const node of document.querySelectorAll('[data-page]')) {
          let props;
          try {
            props = JSON.parse(node.tagName === 'SCRIPT' ? node.textContent : node.getAttribute('data-page')).props;
          } catch { continue; }
          if (!Array.isArray(props?.results)) continue;
          for (const { product, purchase } of props.results) {
            if (!product || !purchase) continue;
            let code = product.custom_permalink || product.permalink || product.unique_permalink;
            if (!code && purchase.download_url) {
              const path = new URL(purchase.download_url, location.origin);
              if (!['gumroad.com', 'app.gumroad.com'].includes(path.hostname) || !/^\/d\/[\w=-]+\/?$/.test(path.pathname)) continue;
              await new Promise(resolve => setTimeout(resolve, 600));
              try {
                const response = await fetch(path.pathname, { cache: 'no-store', redirect: 'error' });
                const template = document.createElement('template');
                template.innerHTML = await response.text();
                const page = template.content.querySelector('[data-page]');
                const record = JSON.parse(page.tagName === 'SCRIPT' ? page.textContent : page.getAttribute('data-page')).props.purchase;
                code = record?.product_long_url?.match(/\/l\/([\w-]+)/)?.[1] || record?.product_permalink;
              } catch { continue; }
            }
            if (typeof code !== 'string' || !/^[\w-]+$/.test(code)) continue;
            const host = product.creator?.profile_url?.match(/^https:\/\/([\w-]+\.gumroad\.com)(?:[/?]|$)/i)?.[1] || 'gumroad.com';
            rows.push({ href: 'https://' + host + '/l/' + code, name: product.name });
          }
        }
        return rows;
      }
      const selector = site === 'payhip' ? 'a[href*="/b-account/"]' : site === 'itch.io' ? '.game_cell[data-game_id] a.game_link' : 'a[href*="/items/"]';
      return [...document.querySelectorAll(selector)].flatMap(a => {
        const u = new URL(a.href);
        if (site === 'itch.io' && (!a.closest('.user_game_grid') && !a.closest('.game_cell')?.querySelector('.download_btn'))) return [];
        if (site === 'payhip' && !/\/b-account\/(digital|products?|downloads?)\/[\w-]+\/?$/i.test(u.pathname)) return [];
        const name = a.closest('.product-card-wrapper,.grid-item,.game_cell,.bg-white')?.querySelector('.product-name,.game_title .title,.font-bold.text-16')?.textContent || a.textContent;
        return [{ href: u.origin + u.pathname, name: name.trim().slice(0, 240) }];
      });
    }
  });
  if (!result) throw new Error('购买页刚刚发生了变化，请重试。');
  return result.map(({ href, name }) => {
    if (platform === 'payhip') href = 'https://payhip.com/b/' + href.replace(/\/$/, '').split('/').pop();
    const card = product(href, name);
    return card?.platform === platform ? card : null;
  });
}
