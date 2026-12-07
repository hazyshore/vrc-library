// 生成测试用的资源库：真的 zip（带包内文件名，压缩包检查和整理建议都能用）、真的 PNG 预览图。
import { mkdirSync, writeFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { deflateSync } from 'node:zlib';

const CRC = new Uint32Array(256).map((_, n) => {
  let c = n;
  for (let k = 0; k < 8; k++) c = c & 1 ? 0xedb88320 ^ (c >>> 1) : c >>> 1;
  return c >>> 0;
});
function crc32(buf) {
  let c = 0xffffffff;
  for (const b of buf) c = CRC[(c ^ b) & 0xff] ^ (c >>> 8);
  return (c ^ 0xffffffff) >>> 0;
}

// 不压缩的 zip，文件名按 UTF-8 标记
export function makeZip(entries, contents = {}) {
  const locals = [];
  const centrals = [];
  let offset = 0;
  for (const name of entries) {
    const nameBuf = Buffer.from(name, 'utf8');
    const data = Buffer.from(Object.hasOwn(contents, name) ? contents[name] : (name.endsWith('/') ? '' : 'x'));
    const crc = crc32(data);
    const local = Buffer.alloc(30);
    local.writeUInt32LE(0x04034b50, 0); local.writeUInt16LE(20, 4); local.writeUInt16LE(0x0800, 6);
    local.writeUInt32LE(crc, 14); local.writeUInt32LE(data.length, 18); local.writeUInt32LE(data.length, 22);
    local.writeUInt16LE(nameBuf.length, 26);
    const central = Buffer.alloc(46);
    central.writeUInt32LE(0x02014b50, 0); central.writeUInt16LE(20, 4); central.writeUInt16LE(20, 6); central.writeUInt16LE(0x0800, 8);
    central.writeUInt32LE(crc, 16); central.writeUInt32LE(data.length, 20); central.writeUInt32LE(data.length, 24);
    central.writeUInt16LE(nameBuf.length, 28); central.writeUInt32LE(offset, 42);
    locals.push(local, nameBuf, data);
    centrals.push(central, nameBuf);
    offset += local.length + nameBuf.length + data.length;
  }
  const cd = Buffer.concat(centrals);
  const end = Buffer.alloc(22);
  end.writeUInt32LE(0x06054b50, 0); end.writeUInt16LE(entries.length, 8); end.writeUInt16LE(entries.length, 10);
  end.writeUInt32LE(cd.length, 12); end.writeUInt32LE(offset, 16);
  return Buffer.concat([...locals, cd, end]);
}

// 64×64 的纯色 PNG
export function makePng(r, g, b) {
  const w = 64, h = 64;
  const raw = Buffer.alloc((w * 3 + 1) * h);
  for (let y = 0; y < h; y++) for (let x = 0; x < w; x++) {
    const i = y * (w * 3 + 1) + 1 + x * 3;
    raw[i] = (r + x) & 255; raw[i + 1] = (g + y) & 255; raw[i + 2] = b;
  }
  const chunk = (type, data) => {
    const len = Buffer.alloc(4); len.writeUInt32BE(data.length);
    const td = Buffer.concat([Buffer.from(type), data]);
    const crc = Buffer.alloc(4); crc.writeUInt32BE(crc32(td));
    return Buffer.concat([len, td, crc]);
  };
  const ihdr = Buffer.alloc(13);
  ihdr.writeUInt32BE(w, 0); ihdr.writeUInt32BE(h, 4); ihdr[8] = 8; ihdr[9] = 2;
  return Buffer.concat([Buffer.from([137, 80, 78, 71, 13, 10, 26, 10]), chunk('IHDR', ihdr), chunk('IDAT', deflateSync(raw)), chunk('IEND', Buffer.alloc(0))]);
}

const FULL = '多模型适配衣服 FullSet';
// 子分类：够多，手机上子分类标签会折叠（拖动时展开）；名字覆盖拼音 A–Z 排序
const STYLES = ['常服、衬衫', '地雷系', '冬装、毛衣', '哥特、lolita', '和服、浴衣', '护士、警察', '内衣、丝袜', '偶像、舞台',
  '上班OL制服', '兽娘、玩偶', '天使、魔女', '吸血鬼、恶魔', '夏装', '修女、巫女', '学院制服', '异域风情'];

export function buildLibrary(root) {
  let color = 0;
  const put = (rel, data) => { const p = join(root, rel); mkdirSync(dirname(p), { recursive: true }); writeFileSync(p, data); };
  const pair = (dir, name, inner = [`${name}/${name}.unitypackage`]) => {
    put(`${dir}/${name}.zip`, makeZip(inner));
    color += 37;
    put(`${dir}/${name}.png`, makePng(color, color * 3, 160));
  };
  for (const n of ['Classic Maid Dress', 'Victorian Maid', 'Maid Apron Set', 'クラシックメイド', 'Maid Cafe Uniform']) {
    pair(`${FULL}/女仆服`, n, [`${n}/`, `${n}/Maid_Dress.prefab`, `${n}/Maid_Apron.fbx`]);
  }
  for (const n of ['Summer Bikini', 'Beach Swimwear', 'Micro Bikini', 'スク水セット', 'Ocean Bikini Set']) {
    pair(`${FULL}/泳装`, n, [`${n}/`, `${n}/Bikini.prefab`, `${n}/Swimwear.fbx`]);
  }
  for (const s of STYLES) {
    pair(`${FULL}/${s}`, `${s} A`);
    pair(`${FULL}/${s}`, `${s} B`);
  }
  // 单素材的商品文件夹（不该当分类推荐）
  put(`${FULL}/めいどばにー Fullset/めいどばにー.zip`, makeZip(['めいどばにー/Bunny.prefab']));
  put(`${FULL}/めいどばにー Fullset/めいどばにー-下载说明.txt`, 'めいどばにー\n');
  // 还没分的：标题能认出女仆；标题看不出、靠包里的文件名认出女仆；拖动测试用的
  pair(FULL, 'Elegant メイド服', ['Elegant/Maid_Dress.prefab']);
  pair(FULL, 'Lure Me', ['LureMe/', 'LureMe/Maid_Apron.prefab', 'LureMe/Maid Dress.unitypackage']);
  pair(FULL, 'Drag Chip Test');
  pair(FULL, 'Drag Edge Test');
  pair(FULL, 'iPad Drag Test');
  pair(FULL, 'iPad Trackpad Test');
  pair(FULL, 'Mouse Drag Test');
  pair(FULL, 'Touch Laptop Test');
  // 名字被截短的图片（文件名不一致）
  put('未整理/Zettai Yakanai Full.zip', makeZip(['Zettai/Zettai.prefab']));
  put('未整理/Zettai Yakanai Full.png', makePng(10, 20, 30));
  put('未整理/Zettai Yakanai Ful.png', makePng(30, 20, 10));
  for (let i = 1; i <= 24; i++) pair('未整理', `Loose Item ${String(i).padStart(2, '0')}`);
  put('未整理/Lonely Picture.png', makePng(200, 100, 50)); // 仅图片
  pair('饰品 Accessories', 'Ring');
  pair('饰品 Accessories', 'Necklace');
  pair('Blender', 'Blend Tool');
  pair('单模型适配 Single/Airi/衣服 Clothes', 'Airi Maid', ['Airi/Maid_Dress.prefab']);
  pair('单模型适配 Single/Airi/衣服 Clothes', 'Airi Coat');
  pair('单模型适配 Single/Airi', 'Airi Body');
  pair('单模型适配 Single/Manuka', 'Manuka Body');
  put('单模型适配 Single/Airi/Airi Dress Unsorted.zip', makeZip(['Airi/Maid_Dress.prefab']));
  return { FULL, STYLES };
}
