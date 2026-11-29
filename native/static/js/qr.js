'use strict';

// 二维码生成（搭配图里印商品链接、素材清单用）：字节模式、纠错等级 M、版本 1–40（最多 2331 字节），
// 按规范挑罚分最低的掩码。qrMatrix(text) → { size, dark(x, y) }；drawQR 在画布上画出来（带白边）。

const QR_EC_M = { // 纠错 M：版本 1–40 每块纠错码字数、块数；总码字数按版本算（qrRawCodewords）
  ecc: [10, 16, 26, 18, 24, 16, 18, 22, 22, 26, 30, 22, 22, 24, 24, 28, 28, 26, 26, 26, 26, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28],
  blocks: [1, 1, 1, 2, 2, 4, 4, 4, 5, 5, 5, 8, 9, 9, 10, 10, 11, 13, 14, 16, 17, 17, 18, 20, 21, 23, 25, 26, 28, 29, 31, 33, 35, 37, 38, 40, 43, 45, 47, 49],
};
const QR_MAX_VERSION = 40;

// qrRawCodewords：这个版本去掉定位、定时、校正、格式、版本信息后能放的码字数
function qrRawCodewords(ver) {
  let bits = (16 * ver + 128) * ver + 64;
  if (ver >= 2) {
    const n = Math.floor(ver / 7) + 2;
    bits -= (25 * n - 10) * n - 55;
    if (ver >= 7) bits -= 36;
  }
  return Math.floor(bits / 8);
}

// qrCapacity：这个版本（纠错 M、字节模式）最多放多少字节
function qrCapacity(ver) {
  const dataBits = (qrRawCodewords(ver) - QR_EC_M.ecc[ver - 1] * QR_EC_M.blocks[ver - 1]) * 8;
  return Math.floor((dataBits - 4 - (ver < 10 ? 8 : 16)) / 8);
}

// qrVersionFor：放得下这段文字的最小版本（放不下返回 0）
function qrVersionFor(text) {
  const n = new TextEncoder().encode(text).length;
  for (let v = 1; v <= QR_MAX_VERSION; v++) if (qrCapacity(v) >= n) return v;
  return 0;
}

function qrGfMul(x, y) {
  let z = 0;
  for (let i = 7; i >= 0; i--) {
    z = (z << 1) ^ ((z >>> 7) * 0x11d);
    z ^= ((y >>> i) & 1) * x;
  }
  return z & 0xff;
}

function qrRsDivisor(degree) {
  const result = new Array(degree).fill(0);
  result[degree - 1] = 1;
  let root = 1;
  for (let i = 0; i < degree; i++) {
    for (let j = 0; j < degree; j++) {
      result[j] = qrGfMul(result[j], root);
      if (j + 1 < degree) result[j] ^= result[j + 1];
    }
    root = qrGfMul(root, 2);
  }
  return result;
}

function qrRsRemainder(data, divisor) {
  const result = new Array(divisor.length).fill(0);
  for (const b of data) {
    const factor = b ^ result.shift();
    result.push(0);
    divisor.forEach((c, i) => { result[i] ^= qrGfMul(c, factor); });
  }
  return result;
}

function qrAlignment(ver, size) {
  if (ver === 1) return [];
  const n = Math.floor(ver / 7) + 2;
  const step = ver === 32 ? 26 : Math.ceil((size - 13) / (n * 2 - 2)) * 2; // 版本 32 是规范里唯一不按公式的
  const out = [6];
  for (let pos = size - 7; out.length < n; pos -= step) out.splice(1, 0, pos);
  return out;
}

// qrCodewords：数据加纠错码，按块交错好的码字序列
function qrCodewords(bytes, ver) {
  const ecLen = QR_EC_M.ecc[ver - 1], numBlocks = QR_EC_M.blocks[ver - 1], raw = qrRawCodewords(ver);
  const capacity = raw - ecLen * numBlocks;
  // 位流：模式 0100、长度、数据、结束符，再补 0xEC 0x11
  const bits = [];
  const put = (v, n) => { for (let i = n - 1; i >= 0; i--) bits.push((v >>> i) & 1); };
  put(4, 4);
  put(bytes.length, ver < 10 ? 8 : 16);
  bytes.forEach((b) => put(b, 8));
  put(0, Math.min(4, capacity * 8 - bits.length));
  put(0, (8 - bits.length % 8) % 8);
  for (let pad = 0xec; bits.length < capacity * 8; pad ^= 0xec ^ 0x11) put(pad, 8);
  const data = [];
  for (let i = 0; i < bits.length; i += 8) data.push(bits.slice(i, i + 8).reduce((a, b) => (a << 1) | b, 0));
  // 分块：前面的短块少一个数据码字
  const numShort = numBlocks - raw % numBlocks, shortLen = Math.floor(raw / numBlocks);
  const divisor = qrRsDivisor(ecLen);
  const blocks = [];
  for (let i = 0, k = 0; i < numBlocks; i++) {
    const dat = data.slice(k, k + shortLen - ecLen + (i < numShort ? 0 : 1));
    k += dat.length;
    const block = dat.concat(qrRsRemainder(dat, divisor));
    if (i < numShort) block.splice(shortLen - ecLen, 0, null); // 占位，交错时跳过
    blocks.push(block);
  }
  const out = [];
  for (let i = 0; i < blocks[0].length; i++) {
    blocks.forEach((b, j) => { if (i !== shortLen - ecLen || j >= numShort) out.push(b[i]); });
  }
  return out;
}

const QR_MASKS = [
  (x, y) => (x + y) % 2 === 0,
  (x, y) => y % 2 === 0,
  (x) => x % 3 === 0,
  (x, y) => (x + y) % 3 === 0,
  (x, y) => (Math.floor(x / 3) + Math.floor(y / 2)) % 2 === 0,
  (x, y) => (x * y) % 2 + (x * y) % 3 === 0,
  (x, y) => ((x * y) % 2 + (x * y) % 3) % 2 === 0,
  (x, y) => ((x + y) % 2 + (x * y) % 3) % 2 === 0,
];

// qrPenalty：规范里的四项罚分（连续同色、2×2 色块、像定位图形的序列、深浅比例）
function qrPenalty(m, size) {
  let score = 0;
  const line = (get) => {
    for (let a = 0; a < size; a++) {
      let run = 1;
      const seq = [];
      for (let b = 0; b < size; b++) {
        const v = get(a, b);
        seq.push(v);
        if (b > 0) {
          if (v === get(a, b - 1)) { run++; if (run === 5) score += 3; else if (run > 5) score++; } else run = 1;
        }
      }
      // 1:1:3:1:1 的深浅序列，一侧接着 4 个浅色
      for (let b = 0; b + 7 <= size; b++) {
        if (seq[b] && !seq[b + 1] && seq[b + 2] && seq[b + 3] && seq[b + 4] && !seq[b + 5] && seq[b + 6]) {
          const before = b >= 4 && !seq[b - 1] && !seq[b - 2] && !seq[b - 3] && !seq[b - 4];
          const after = b + 11 <= size && !seq[b + 7] && !seq[b + 8] && !seq[b + 9] && !seq[b + 10];
          if (before || after) score += 40;
        }
      }
    }
  };
  line((y, x) => m[y][x]);
  line((x, y) => m[y][x]);
  let dark = 0;
  for (let y = 0; y < size; y++) {
    for (let x = 0; x < size; x++) {
      if (m[y][x]) dark++;
      if (x + 1 < size && y + 1 < size && m[y][x] === m[y][x + 1] && m[y][x] === m[y + 1][x] && m[y][x] === m[y + 1][x + 1]) score += 3;
    }
  }
  score += Math.floor(Math.abs(dark * 20 - size * size * 10) / (size * size)) * 10;
  return score;
}

function qrMatrix(text) {
  const bytes = [...new TextEncoder().encode(text)];
  const ver = qrVersionFor(text);
  if (!ver) return null; // 太长了
  const size = ver * 4 + 17;
  const mods = Array.from({ length: size }, () => new Array(size).fill(false));
  const fixed = Array.from({ length: size }, () => new Array(size).fill(false));
  const set = (x, y, v) => { mods[y][x] = v; fixed[y][x] = true; };
  // 定时图形、定位图形（带分隔白边）、校正图形
  for (let i = 0; i < size; i++) { set(6, i, i % 2 === 0); set(i, 6, i % 2 === 0); }
  for (const [cx, cy] of [[3, 3], [size - 4, 3], [3, size - 4]]) {
    for (let dy = -4; dy <= 4; dy++) {
      for (let dx = -4; dx <= 4; dx++) {
        const x = cx + dx, y = cy + dy;
        if (x >= 0 && x < size && y >= 0 && y < size) { const d = Math.max(Math.abs(dx), Math.abs(dy)); set(x, y, d !== 2 && d !== 4); }
      }
    }
  }
  const align = qrAlignment(ver, size);
  align.forEach((ax, i) => align.forEach((ay, j) => {
    const last = align.length - 1;
    if ((i === 0 && j === 0) || (i === 0 && j === last) || (i === last && j === 0)) return;
    for (let dy = -2; dy <= 2; dy++) for (let dx = -2; dx <= 2; dx++) set(ax + dx, ay + dy, Math.max(Math.abs(dx), Math.abs(dy)) !== 1);
  }));
  // 格式信息先占位（选好掩码再写），版本 7 以上写版本信息
  const drawFormat = (mask) => {
    const data = (0 << 3) | mask; // 纠错等级 M 的格式位是 00
    let rem = data;
    for (let i = 0; i < 10; i++) rem = (rem << 1) ^ ((rem >>> 9) * 0x537);
    const bits = ((data << 10) | rem) ^ 0x5412;
    const bit = (i) => ((bits >>> i) & 1) === 1;
    for (let i = 0; i <= 5; i++) set(8, i, bit(i));
    set(8, 7, bit(6)); set(8, 8, bit(7)); set(7, 8, bit(8));
    for (let i = 9; i < 15; i++) set(14 - i, 8, bit(i));
    for (let i = 0; i < 8; i++) set(size - 1 - i, 8, bit(i));
    for (let i = 8; i < 15; i++) set(8, size - 15 + i, bit(i));
    set(8, size - 8, true); // 固定的深色模块
  };
  drawFormat(0);
  if (ver >= 7) {
    let rem = ver;
    for (let i = 0; i < 12; i++) rem = (rem << 1) ^ ((rem >>> 11) * 0x1f25);
    const bits = (ver << 12) | rem;
    for (let i = 0; i < 18; i++) {
      const v = ((bits >>> i) & 1) === 1, a = size - 11 + i % 3, b = Math.floor(i / 3);
      set(a, b, v); set(b, a, v);
    }
  }
  // 数据：从右下角起两列一组之字形往上、往下，跳过第 6 列
  const words = qrCodewords(bytes, ver);
  let k = 0;
  for (let right = size - 1; right >= 1; right -= 2) {
    if (right === 6) right = 5;
    for (let vert = 0; vert < size; vert++) {
      for (let j = 0; j < 2; j++) {
        const x = right - j, upward = ((right + 1) & 2) === 0, y = upward ? size - 1 - vert : vert;
        if (!fixed[y][x] && k < words.length * 8) { mods[y][x] = ((words[k >>> 3] >>> (7 - (k & 7))) & 1) === 1; k++; }
      }
    }
  }
  // 八种掩码各试一次，取罚分最低的
  let best = null, bestScore = Infinity;
  QR_MASKS.forEach((fn, mask) => {
    const m = mods.map((row, y) => row.map((v, x) => (fixed[y][x] ? v : v !== fn(x, y))));
    const saved = mods.map((r) => r.slice());
    for (let y = 0; y < size; y++) for (let x = 0; x < size; x++) mods[y][x] = m[y][x];
    drawFormat(mask);
    const score = qrPenalty(mods, size);
    if (score < bestScore) { bestScore = score; best = { mods: mods.map((r) => r.slice()), mask }; }
    for (let y = 0; y < size; y++) for (let x = 0; x < size; x++) mods[y][x] = saved[y][x];
  });
  return { size, version: ver, mask: best.mask, dark: (x, y) => best.mods[y][x] };
}

// drawQR：在 (x, y) 画一个边长 side 的二维码（四周留 2 格边）。bg：white 白底 | glass 半透明白底 | none 透明
// （透明时每个深色格子外面描一圈半透明白边，压在照片上也有对比）。生成不了（太长）时不画，返回 false
function drawQR(ctx, text, x, y, side, bg = 'white', color = '#111') {
  const qr = qrMatrix(text);
  if (!qr) return false;
  const cells = qr.size + 4;
  const cell = side / cells;
  const each = (fn) => { for (let r = 0; r < qr.size; r++) for (let c = 0; c < qr.size; c++) if (qr.dark(c, r)) fn(x + (c + 2) * cell, y + (r + 2) * cell); };
  ctx.save();
  if (bg === 'white') {
    ctx.fillStyle = '#fff';
    ctx.fillRect(x, y, side, side);
  } else if (bg === 'glass') {
    ctx.fillStyle = 'rgba(255,255,255,.55)';
    ctx.beginPath();
    ctx.roundRect(x, y, side, side, cell * 1.5);
    ctx.fill();
  } else {
    ctx.fillStyle = 'rgba(255,255,255,.75)';
    const halo = cell * 0.35;
    each((cx, cy) => ctx.fillRect(cx - halo, cy - halo, cell + halo * 2, cell + halo * 2));
  }
  ctx.fillStyle = color;
  // 稍微放大一点点，免得相邻方块之间露出发丝细缝
  each((cx, cy) => ctx.fillRect(cx, cy, cell + 0.4, cell + 0.4));
  ctx.restore();
  return true;
}
