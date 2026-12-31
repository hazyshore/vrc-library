'use strict';

// 只根据结构化数据创建指定的 DOM 元素，绝不拼入原站 HTML。
const productBodyTags = new Set([
  'h1', 'h2', 'h3', 'h4', 'h5', 'h6', 'p', 'div', 'blockquote', 'strong', 'b', 'em', 'i', 'u', 's', 'del',
  'sup', 'sub', 'small', 'mark', 'br', 'hr', 'code', 'pre', 'ol', 'ul', 'li', 'figure', 'figcaption',
  'span', 'table', 'thead', 'tbody', 'tr', 'td', 'th', 'a',
]);
const productObservers = new WeakMap();
const productBodyKeys = new WeakMap();

function clearProductBody(target) {
  const article = target.querySelector('.product-body');
  if (article) {
    productObservers.get(article)?.disconnect();
    productObservers.delete(article);
    article.remove();
  }
  target.querySelectorAll('iframe').forEach(frame => frame.remove());
}

function publicProductLink(raw) {
  try {
    const url = new URL(raw);
    if (!['http:', 'https:'].includes(url.protocol) || url.username || url.password || url.port) return '';
    return url.href;
  } catch { return ''; }
}

function productVideoCard(node) {
  if (!/^[a-zA-Z0-9_-]{11}$/.test(node.link)) return null;
  const card = document.createElement('div');
  card.className = 'product-video';
  const play = document.createElement('button');
  play.type = 'button';
  play.setAttribute('aria-label', uiText('播放 ') + (node.text || uiText('YouTube 视频')));
  const poster = document.createElement('img');
  poster.referrerPolicy = 'no-referrer';
  const posterURL = 'https://i.ytimg.com/vi/' + node.link + '/hqdefault.jpg';
  poster.dataset.media = can('booth') && !isGuestUser() ? 'api/youtube-poster?id=' + node.link : posterURL;
  poster.alt = '';
  poster.onerror = () => {
    if (poster.src !== posterURL) { poster.src = posterURL; return; }
    poster.hidden = true;
    play.classList.add('no-poster');
  };
  play.append(poster);
  const link = document.createElement('a');
  link.href = 'https://www.youtube.com/watch?v=' + node.link;
  link.target = '_blank';
  link.rel = 'noopener noreferrer';
  link.textContent = uiText('在 YouTube 打开 ↗');
  link.title = node.text || uiText('在 YouTube 打开');
  const caption = document.createElement('div');
  caption.className = 'product-video-caption';
  const title = document.createElement('span');
  title.textContent = node.text || uiText('YouTube 视频');
  caption.append(title, link);
  play.onclick = () => {
    const frame = document.createElement('iframe');
    frame.title = node.text || 'YouTube';
    frame.src = 'https://www.youtube-nocookie.com/embed/' + node.link + '?autoplay=1&playsinline=1';
    frame.allow = 'autoplay; encrypted-media; picture-in-picture; fullscreen';
    frame.referrerPolicy = 'strict-origin';
    frame.allowFullscreen = true;
    play.replaceWith(frame);
  };
  card.append(play, caption);
  return card;
}

function renderProductBody(target, body, source = null, media = null) {
  // 状态轮询会返回新对象。正文和来源未变时复用节点，保留播放进度、动图和懒加载状态。
  const key = source && JSON.stringify([detailProduct.itemId, source.id, can('booth') && !isGuestUser(), body]);
  const localImage = index => 'api/source-image?' + new URLSearchParams({
    id: detailProduct.itemId, candidate: source.id, inline: index, v: source.details.fetched,
    saved: detailProduct.data?.productArchive?.version || '',
  });
  if (key && productBodyKeys.get(target.firstElementChild) === key) {
    // 同一个网址可能换了图。只更新已加载的图片，不重建视频和整篇介绍。
    for (const img of target.querySelectorAll('img[data-inline]')) {
      const next = localImage(img.dataset.inline);
      if (next === img.dataset.media) continue;
      img.dataset.media = next;
      img.classList.remove('unavailable');
      if (img.hasAttribute('src')) img.src = next;
    }
    return;
  }
  clearProductBody(target);
  const article = document.createElement('article');
  if (key) productBodyKeys.set(article, key);
  article.className = 'product-body';
  const render = (parent, nodes) => {
    for (const node of nodes || []) {
      if (node.kind === 'text') { parent.append(node.text || ''); continue; }
      if (node.kind === 'youtube') {
        const player = productVideoCard(node);
        if (player) parent.append(player);
        continue;
      }
      if (node.kind === 'img') {
        const index = node.image ?? 0;
        const url = publicProductLink(body.images?.[index]);
        if (!url || !url.startsWith('https://')) continue;
        const img = document.createElement('img');
        img.alt = node.text || uiText('商品介绍图');
        img.referrerPolicy = 'no-referrer';
        img.decoding = 'async';
        img.className = 'product-inline-image';
        if (source && can('booth') && !isGuestUser()) {
          img.dataset.inline = index;
          img.dataset.media = localImage(index);
        } else {
          img.dataset.media = media?.[body.images[index]] ? 'api/store-media?id=' + encodeURIComponent(media[body.images[index]]) : url;
        }
        img.onload = () => img.classList.add('ready');
        img.onerror = () => {
          if (img.src !== url) { img.src = url; return; }
          img.classList.add('unavailable');
          img.alt = uiText('商品图暂时无法读取');
        };
        parent.append(img);
        continue;
      }
      if (!productBodyTags.has(node.kind)) continue;
      const el = document.createElement(node.kind);
      if (node.kind === 'a') {
        const url = publicProductLink(node.link);
        if (!url) { render(parent, node.children); continue; }
        el.href = url;
        el.target = '_blank';
        el.rel = 'noopener noreferrer';
      }
      if (Number.isInteger(node.size)) el.style.fontSize = Math.max(11, Math.min(40, node.size)) + 'px';
      if (['left', 'right', 'center', 'justify'].includes(node.align)) el.style.textAlign = node.align;
      render(el, node.children);
      parent.append(el);
    }
  };
  render(article, body.nodes);
  target.replaceChildren(article);
  // 动图经常有几十 MB，只在接近可视区域时开始读取。
  const observer = new IntersectionObserver(entries => {
    for (const entry of entries) {
      if (!entry.isIntersecting) continue;
      const img = entry.target;
      observer.unobserve(img);
      img.src = img.dataset.media;
    }
  }, { rootMargin: '160px 0px' });
  productObservers.set(article, observer);
  article.querySelectorAll('img[data-media]').forEach(img => observer.observe(img));
}
