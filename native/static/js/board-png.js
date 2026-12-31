'use strict';

// vrCB is a private ancillary PNG chunk placed before IEND. Its payload is a
// big-endian JSON byte length, UTF-8 board metadata, then a clean PNG photo.
const BOARD_PNG_TYPE = 0x76724342;
const BOARD_PNG_META_LIMIT = 2 * 1024 * 1024;
const BOARD_COVER_EDGE = 1024;
const BOARD_COVER_LIMIT = 384 * 1024; // Includes the data URL and base64 overhead.
const boardCRCTable = Uint32Array.from({ length: 256 }, (_, index) => {
  let value = index;
  for (let bit = 0; bit < 8; bit++) value = value & 1 ? 0xedb88320 ^ (value >>> 1) : value >>> 1;
  return value;
});
function boardCRC(bytes) {
  let crc = 0xffffffff;
  for (const b of bytes) crc = boardCRCTable[(crc ^ b) & 255] ^ (crc >>> 8);
  return (crc ^ 0xffffffff) >>> 0;
}

function boardCanvasPNG(canvas) {
  return new Promise((resolve, reject) => canvas.toBlob(blob => blob ? resolve(blob) : reject(new Error(uiText('PNG 编码失败'))), 'image/png'));
}

function boardRaster(image, width, height) {
  const canvas = document.createElement('canvas');
  canvas.width = width;
  canvas.height = height;
  canvas.getContext('2d').drawImage(image, 0, 0, width, height);
  return canvas;
}

function portableCoverBudget(count) {
  return Math.min(BOARD_COVER_LIMIT, Math.floor((BOARD_PNG_META_LIMIT - 256 * 1024) / Math.max(1, count)));
}

function portableThumbnail(image, budget) {
  if (!image) return '';
  for (const edge of [BOARD_COVER_EDGE, 768, 512, 384, 256, 192, 128, 96, 64]) {
    const scale = Math.min(1, edge / Math.max(image.naturalWidth, image.naturalHeight));
    const canvas = boardRaster(image, Math.max(1, Math.round(image.naturalWidth * scale)), Math.max(1, Math.round(image.naturalHeight * scale)));
    const png = canvas.toDataURL('image/png');
    if (png.length <= budget) return png;
    const webp = canvas.toDataURL('image/webp', 0.92);
    if (webp.startsWith('data:image/webp;base64,') && webp.length <= budget) return webp;
  }
  throw new Error(uiText('缩略图编码失败'));
}

async function encodePortableBoard(rendered, width, height, name, covers) {
  if (board.cards.length > 60) throw new Error(uiText('可编辑 PNG 最多包含 60 张素材卡片'));
  const meta = boardMetadata();
  meta.name = name;
  meta.format = 'vrc-library.board';
  meta.version = 2;
  const budget = portableCoverBudget(board.cards.length);
  meta.qrLink = portableURL(meta.qrLink);
  meta.cards = board.cards.map(card => ({
    id: card.id, title: card.title, caption: card.caption, label: card.label, shop: card.shop, shopUrl: portableURL(card.shopUrl), link: portableURL(card.link),
    x: card.x, y: card.y, px: card.px, py: card.py, lineHidden: card.lineHidden, more: card.more, image: portableThumbnail(covers.get(card) || boardCover(card), budget),
  }));
  const json = new TextEncoder().encode(JSON.stringify(meta));
  if (json.length > BOARD_PNG_META_LIMIT) throw new Error(uiText('素材卡片数据太大'));
  const original = board.photo;
  let [flat, photo] = await Promise.all([rendered, boardCanvasPNG(boardRaster(original, width, height))]);
  while (photo.size > 30 * 1024 * 1024) {
    const scale = Math.sqrt(29 * 1024 * 1024 / photo.size);
    width = Math.max(1, Math.floor(width * scale));
    height = Math.max(1, Math.floor(height * scale));
    photo = await boardCanvasPNG(boardRaster(original, width, height));
  }
  const length = 4 + json.length + photo.size;
  const chunk = new Uint8Array(12 + length);
  const view = new DataView(chunk.buffer);
  view.setUint32(0, length);
  view.setUint32(4, BOARD_PNG_TYPE);
  view.setUint32(8, json.length);
  chunk.set(json, 12);
  chunk.set(new Uint8Array(await photo.arrayBuffer()), 12 + json.length);
  view.setUint32(8 + length, boardCRC(chunk.subarray(4, 8 + length)));
  return new Blob([flat.slice(0, -12), chunk, flat.slice(-12)], { type: 'image/png' });
}

function boardPNGHeader(bytes, maxEdge) {
  if (bytes.length < 33) return false;
  const view = new DataView(bytes.buffer, bytes.byteOffset, bytes.byteLength);
  const w = view.getUint32(16), h = view.getUint32(20);
  return view.getUint32(0) === 0x89504e47 && view.getUint32(4) === 0x0d0a1a0a
    && view.getUint32(8) === 13 && view.getUint32(12) === 0x49484452 && w > 0 && h > 0 && w <= maxEdge && h <= maxEdge;
}

function readBoardChunk(bytes) {
  if (!boardPNGHeader(bytes, 0x7fffffff)) throw new Error(uiText('请选择搭配图导出的 PNG 文件'));
  const view = new DataView(bytes.buffer, bytes.byteOffset, bytes.byteLength);
  let payload;
  for (let offset = 8; offset + 12 <= bytes.length;) {
    const length = view.getUint32(offset), type = view.getUint32(offset + 4);
    const end = offset + 8 + length;
    if (end + 4 > bytes.length) break;
    if (type === BOARD_PNG_TYPE) {
      if (payload || view.getUint32(end) !== boardCRC(bytes.subarray(offset + 4, end))) break;
      payload = bytes.subarray(offset + 8, end);
    }
    if (type === 0x49454e44 && length === 0) {
      if (!payload) throw new Error(uiText('这张 PNG 没有编辑数据。可以用「选择照片」把它作为底图；原卡片和连线需从草稿或「我的搭配」找回。'));
      return payload;
    }
    offset = end + 4;
  }
  throw new Error(uiText('搭配图文件不完整或数据已损坏'));
}

function portableURL(value) {
  if (!value) return '';
  try {
    const url = new URL(value);
    if (typeof value === 'string' && ['https:', 'http:'].includes(url.protocol) && !url.username && !url.password && value.length <= 300) return value;
  } catch { /* Report the field in the editor's language. */ }
  throw new Error(uiText('请检查搭配图的素材链接和二维码链接，使用完整的 http 或 https 地址'));
}

// Read dimensions before allocating decoded pixels. Canvas WebP exports use
// VP8, VP8L or VP8X (alpha); portable card images are single-frame.
function boardWebPHeader(bytes, maxEdge) {
  if (bytes.length < 25) return false;
  const v = new DataView(bytes.buffer, bytes.byteOffset, bytes.byteLength);
  if (v.getUint32(0) !== 0x52494646 || v.getUint32(8) !== 0x57454250 || v.getUint32(4, true) + 8 !== bytes.length) return false;
  let w, h;
  switch (v.getUint32(12)) {
    case 0x56503820:
      if (bytes.length < 30 || bytes[23] !== 0x9d || bytes[24] !== 1 || bytes[25] !== 0x2a) return false;
      w = v.getUint16(26, true) & 0x3fff; h = v.getUint16(28, true) & 0x3fff;
      break;
    case 0x5650384c: {
      if (bytes[20] !== 0x2f) return false;
      const bits = v.getUint32(21, true);
      w = 1 + (bits & 0x3fff); h = 1 + ((bits >>> 14) & 0x3fff);
      break;
    }
    case 0x56503858:
      if (bytes.length < 30 || (bytes[20] & 2)) return false;
      w = 1 + (v.getUint32(23, true) >>> 8); h = 1 + (v.getUint32(26, true) >>> 8);
      break;
    default: return false;
  }
  return w > 0 && h > 0 && w <= maxEdge && h <= maxEdge;
}

function validPortableCover(src, version) {
  if (typeof src !== 'string' || src.length > (version === 1 ? 16384 : BOARD_COVER_LIMIT)) return false;
  const match = /^data:image\/(png|webp);base64,([A-Za-z0-9+/]+=*)$/.exec(src);
  if (!match) return false;
  const bytes = Uint8Array.from(atob(match[2]), c => c.charCodeAt(0));
  if (match[1] === 'png') return boardPNGHeader(bytes, version === 1 ? 128 : BOARD_COVER_EDGE);
  return version === 2 && boardWebPHeader(bytes, BOARD_COVER_EDGE);
}

function cleanPortableBoard(meta) {
  if (meta?.format !== 'vrc-library.board' || ![1, 2].includes(meta.version)) throw new Error(uiText('无法识别这个版本的搭配数据'));
  if (!Array.isArray(meta.cards) || meta.cards.length > 60) throw new Error(uiText('搭配图的素材卡片数据无效'));
  const text = (value, max) => typeof value === 'string' ? value.slice(0, max) : '';
  const unit = n => Number.isFinite(n) ? Math.min(1, Math.max(0, n)) : 0.5;
  const ids = new Set();
  const cards = meta.cards.map(c => {
    if (!c || typeof c.id !== 'string' || !c.id || c.id.length > 80 || ids.has(c.id)) throw new Error(uiText('素材编号无效或重复'));
    ids.add(c.id);
    const image = c.image || '';
    if (image && !validPortableCover(image, meta.version)) throw new Error(uiText('素材缩略图无效'));
    if (c.more != null && (!Array.isArray(c.more) || c.more.length > 8)) throw new Error(uiText('素材线头数量无效'));
    return { id: c.id, cover: '', image, title: text(c.title, 200), caption: text(c.caption, 120), label: text(c.label, 40),
      shop: text(c.shop, 80), shopUrl: portableURL(c.shopUrl), link: portableURL(c.link), x: unit(c.x), y: unit(c.y), px: unit(c.px), py: unit(c.py),
      lineHidden: c.lineHidden === true || undefined,
      more: (c.more || []).map(pin => ({ px: unit(pin?.px), py: unit(pin?.py), lineHidden: pin?.lineHidden === true || undefined })) };
  });
  return { cards, name: text(meta.name, 60), size: Number.isFinite(meta.size) && meta.size >= 0.08 && meta.size <= 0.4 ? meta.size : 0.2,
    textSize: boardTextFrom(meta.textSize), color: /^#[a-f0-9]{6}$/i.test(meta.color) ? meta.color : BOARD_COLORS[0],
    theme: boardThemeFrom(meta), sign: meta.sign, qrMode: meta.qrMode, qrContent: meta.qrContent, qrLink: portableURL(meta.qrLink),
    qrX: meta.qrX, qrY: meta.qrY, qrSize: meta.qrSize, qrBg: meta.qrBg, showId: meta.showId === true };
}

async function importPortableBoard(file) {
  await board.draftReady;
  if (file.size > 128 * 1024 * 1024) throw new Error(uiText('搭配图文件超过 128 MB'));
  const payload = readBoardChunk(new Uint8Array(await file.arrayBuffer()));
  if (payload.length < 4) throw new Error(uiText('搭配数据不完整'));
  const length = new DataView(payload.buffer, payload.byteOffset, 4).getUint32(0);
  const photo = payload.subarray(4 + length);
  if (length > BOARD_PNG_META_LIMIT || photo.length > 30 * 1024 * 1024 || !boardPNGHeader(photo, BOARD_MAX_EXPORT)) throw new Error(uiText('搭配图的底图或编辑数据无效'));
  let meta;
  try { meta = JSON.parse(new TextDecoder('utf-8', { fatal: true }).decode(payload.subarray(4, 4 + length))); }
  catch { throw new Error(uiText('搭配数据无法读取')); }
  const saved = cleanPortableBoard(meta);
  await Promise.all(saved.cards.filter(c => c.image).map(async card => {
    const thumb = new Image();
    thumb.src = card.image;
    try { await thumb.decode(); } catch { throw new Error(uiText('搭配图中的素材缩略图已损坏')); }
  }));
  if (me.streamer && !await boardDraftVisible(saved)) throw new Error(uiText('这张搭配图在直播模式下不可见'));
  const blob = new Blob([photo], { type: 'image/png' });
  const img = await decodeBoardPhoto(blob);
  if (!boardDiscardOK()) { URL.revokeObjectURL(img.src); return; }
  applyBoardDocument(saved, img, blob, '');
  toast(uiText('搭配图已导入，可以继续编辑'));
}
