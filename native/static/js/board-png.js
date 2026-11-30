'use strict';

// vrCB is a private ancillary PNG chunk placed before IEND. Its payload is a
// big-endian JSON byte length, UTF-8 board metadata, then a clean PNG photo.
const BOARD_PNG_TYPE = 0x76724342;
const BOARD_PNG_META_LIMIT = 2 * 1024 * 1024;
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
  return new Promise((resolve, reject) => canvas.toBlob(blob => blob ? resolve(blob) : reject(new Error('PNG 编码失败')), 'image/png'));
}

function boardRaster(image, width, height) {
  const canvas = document.createElement('canvas');
  canvas.width = width;
  canvas.height = height;
  canvas.getContext('2d').drawImage(image, 0, 0, width, height);
  return canvas;
}

function portableThumbnail(card) {
  const image = boardCover(card);
  if (!image) return '';
  for (const edge of [128, 96, 64, 48]) {
    const scale = Math.min(1, edge / Math.max(image.naturalWidth, image.naturalHeight));
    const canvas = boardRaster(image, Math.max(1, Math.round(image.naturalWidth * scale)), Math.max(1, Math.round(image.naturalHeight * scale)));
    const data = canvas.toDataURL('image/png');
    if (data.length <= 16384) return data;
  }
  throw new Error('缩略图编码失败');
}

async function encodePortableBoard(rendered, width, height, name) {
  if (board.cards.length > 60) throw new Error('可编辑 PNG 最多包含 60 张素材卡片');
  const meta = boardMetadata();
  meta.name = name;
  meta.format = 'vrc-library.board';
  meta.version = 1;
  meta.qrLink = portableURL(meta.qrLink);
  meta.cards = board.cards.map(card => ({
    id: card.id, title: card.title, caption: card.caption, label: card.label, shop: card.shop, shopUrl: portableURL(card.shopUrl), link: portableURL(card.link),
    x: card.x, y: card.y, px: card.px, py: card.py, lineHidden: card.lineHidden, more: card.more, image: portableThumbnail(card),
  }));
  const json = new TextEncoder().encode(JSON.stringify(meta));
  if (json.length > BOARD_PNG_META_LIMIT) throw new Error('素材卡片数据太大');
  const [flat, photo] = await Promise.all([rendered, boardCanvasPNG(boardRaster(board.photo, width, height))]);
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
  if (!boardPNGHeader(bytes, 0x7fffffff)) throw new Error('请选择搭配图导出的 PNG 文件');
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
      if (!payload) throw new Error('这张 PNG 没有编辑数据。可以用「选择照片」把它作为底图；原卡片和连线需从草稿或「我的搭配」找回。');
      return payload;
    }
    offset = end + 4;
  }
  throw new Error('搭配图文件不完整或数据已损坏');
}

function portableURL(value) {
  if (!value) return '';
  try {
    const url = new URL(value);
    if (typeof value === 'string' && ['https:', 'http:'].includes(url.protocol) && !url.username && !url.password && value.length <= 300) return value;
  } catch { /* Report the field in the editor's language. */ }
  throw new Error('请检查搭配图的素材链接和二维码链接，使用完整的 http 或 https 地址');
}

function cleanPortableBoard(meta) {
  if (meta?.format !== 'vrc-library.board' || meta.version !== 1) throw new Error('无法识别这个版本的搭配数据');
  if (!Array.isArray(meta.cards) || meta.cards.length > 60) throw new Error('搭配图的素材卡片数据无效');
  const text = (value, max) => typeof value === 'string' ? value.slice(0, max) : '';
  const unit = n => Number.isFinite(n) ? Math.min(1, Math.max(0, n)) : 0.5;
  const ids = new Set();
  const cards = meta.cards.map(c => {
    if (!c || typeof c.id !== 'string' || !c.id || c.id.length > 80 || ids.has(c.id)) throw new Error('素材编号无效或重复');
    ids.add(c.id);
    const image = c.image || '';
    if (image && (typeof image !== 'string' || image.length > 16384 || !/^data:image\/png;base64,[A-Za-z0-9+/]+=*$/.test(image)
      || !boardPNGHeader(Uint8Array.from(atob(image.slice(22)), c => c.charCodeAt(0)), 128))) throw new Error('素材缩略图无效');
    if (c.more != null && (!Array.isArray(c.more) || c.more.length > 8)) throw new Error('素材线头数量无效');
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
  if (file.size > 128 * 1024 * 1024) throw new Error('搭配图文件超过 128 MB');
  const payload = readBoardChunk(new Uint8Array(await file.arrayBuffer()));
  if (payload.length < 4) throw new Error('搭配数据不完整');
  const length = new DataView(payload.buffer, payload.byteOffset, 4).getUint32(0);
  const photo = payload.subarray(4 + length);
  if (length > BOARD_PNG_META_LIMIT || photo.length > 30 * 1024 * 1024 || !boardPNGHeader(photo, BOARD_MAX_EXPORT)) throw new Error('搭配图的底图或编辑数据无效');
  let meta;
  try { meta = JSON.parse(new TextDecoder('utf-8', { fatal: true }).decode(payload.subarray(4, 4 + length))); }
  catch { throw new Error('搭配数据无法读取'); }
  const saved = cleanPortableBoard(meta);
  await Promise.all(saved.cards.filter(c => c.image).map(async card => {
    const thumb = new Image();
    thumb.src = card.image;
    try { await thumb.decode(); } catch { throw new Error('搭配图中的素材缩略图已损坏'); }
  }));
  if (me.streamer && !await boardDraftVisible(saved)) throw new Error('这张搭配图在直播模式下不可见');
  const blob = new Blob([photo], { type: 'image/png' });
  const img = await decodeBoardPhoto(blob);
  if (!boardDiscardOK()) { URL.revokeObjectURL(img.src); return; }
  applyBoardDocument(saved, img, blob, '');
  toast('搭配图已导入，可以继续编辑');
}
