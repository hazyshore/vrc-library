// Only loaded by the migration worker. Query a private in-memory copy using
// fixed statements and return only the fields needed for the preview.
import initSqlJs from './vendor/sql.js/sql-wasm-browser.js';

function* rows(db, query) {
  const stmt = db.prepare(query);
  try {
    while (stmt.step()) yield stmt.getAsObject();
  } finally { stmt.free(); }
}

// Read optional fields only when this release actually persisted them.
function productFields(db, fields) {
  const columns = new Set([...rows(db, 'PRAGMA table_info(products)')].map(r => r.name));
  return fields.filter(f => columns.has(f)).map(f => ', ' + f).join('');
}

function libManor(db) {
  const products = new Map(), loose = [];
  const fields = productFields(db, ['shop', 'category', 'genre', 'thumbnail_path', 'booth_tags', 'booth_category_name']);
  for (const p of rows(db, 'SELECT booth_id, title, url' + fields + ' FROM products')) {
    let tags = [];
    if (p.booth_tags) {
      try { tags = JSON.parse(p.booth_tags); } catch { tags = p.booth_tags.split(/[,\n]/); }
    }
    products.set(p.booth_id, { name: p.title, paths: [], links: [[p.booth_id, '商品编号'], [p.url, '商品链接']],
      creator: p.shop, category: p.category || p.genre || p.booth_category_name, tags, thumbnail: p.thumbnail_path });
  }
  for (const f of rows(db, 'SELECT path, filename, is_dir, linked_product_id, candidate_product_id FROM local_files')) {
    const path = [f.path, f.is_dir ? 'dir' : 'file'];
    const product = products.get(f.linked_product_id);
    if (product) product.paths.push(path);
    else loose.push({ name: f.filename, paths: [path], links: [[f.linked_product_id, '商品编号'], [f.candidate_product_id, '候选']] });
  }
  return { source: 'LibManor', entries: [...products.values(), ...loose] };
}

function avatance(db, has) {
  const products = new Map();
  const fields = productFields(db, ['shop', 'note', 'thumbnail', 'category_id', 'folder_id']);
  const categories = has('categories') ? new Map([...rows(db, 'SELECT id, name FROM categories')].map(c => [c.id, c.name])) : new Map();
  for (const p of rows(db, 'SELECT id, name, booth_item_id, url' + fields + ' FROM products WHERE deleted_at IS NULL')) {
    products.set(p.id, { name: p.name, files: [], links: [[p.booth_item_id, '商品编号'], [p.url, '商品链接']],
      creator: p.shop, note: p.note, thumbnail: p.thumbnail, category: categories.get(p.category_id),
      favorite: p.folder_id === '0000000000000001', tags: [] });
  }
  if (has('product_tags', 'tags')) {
    for (const t of rows(db, 'SELECT product_id, name FROM product_tags JOIN tags ON tags.id = tag_id')) {
      products.get(t.product_id)?.tags.push(t.name);
    }
  } else if (has('product_tags')) {
    for (const t of rows(db, 'SELECT product_id, tag FROM product_tags')) products.get(t.product_id)?.tags.push(t.tag);
  }
  // A source can occur in multiple versions of a package. Keep it once
  // per product, and keep unassigned downloads separate from deleted releases.
  const indexJoin = has('index_packages') ? 'JOIN index_packages i USING(index_id, vpm_name)' : 'JOIN indexes i USING(package_id)';
  const indexed = has('indexes', 'index_releases') ? `
      UNION SELECT json_extract(j.value, '$.sha256'), i.product_id
      FROM index_releases ir ${indexJoin}, json_each(ir.files) j
      WHERE ir.removed = 0 AND ir.blocked IS NULL` : '';
  const loose = [];
  for (const f of rows(db, `WITH owners(hash, product_id) AS (
        SELECT DISTINCT rf.hash, p.product_id FROM release_files rf
        JOIN releases r ON r.id = rf.release_id JOIN packages p ON p.id = r.package_id
        WHERE r.deleted_at IS NULL ${indexed}
      )
      SELECT f.hash, f.name, f.booth_item_id, o.product_id
      FROM source_files f LEFT JOIN owners o ON o.hash = f.hash
      WHERE o.product_id IS NOT NULL OR (f.ignored = 0 AND NOT EXISTS
        (SELECT 1 FROM release_files rf WHERE rf.hash = f.hash))
      ORDER BY f.hash`)) {
    const product = products.get(f.product_id);
    if (f.product_id != null && !product) continue;
    if (product) {
      product.files.push(f);
      if (f.booth_item_id) product.links.push([f.booth_item_id, '下载记录']);
    } else loose.push({ name: f.name, files: [f], links: [[f.booth_item_id, '下载记录']] });
  }
  return { source: 'Avatance', entries: [...products.values(), ...loose] };
}

function nekoCatalogue(db) {
  const roots = [...rows(db, "SELECT body FROM entities WHERE kind = 'root'")].map(r => JSON.parse(r.body));
  const entries = [];
  for (const row of rows(db, 'SELECT body FROM products')) {
    const p = JSON.parse(row.body);
    entries.push({ id: p.id, title: p.title, provider: p.provider, store: p.store,
      sourceUrl: p.sourceUrl, sourceOriginUrl: p.sourceOriginUrl, files: p.files, thumbnailPath: p.thumbnailPath,
      category: p.category, shop: p.shop, tags: p.tags, note: p.note });
  }
  return { source: 'NekoNekoAsset', roots, entries };
}

export async function readSQLite(file) {
  if (file.size > 512 * 1024 * 1024) throw new Error('SQLite 索引超过 512 MB，请选择较小的备份。');
  if (await file.slice(0, 16).text() !== 'SQLite format 3\0') throw new Error('请从已关闭的旧素材库选择 SQLite 主文件。');
  const SQL = await initSqlJs({ locateFile: name => new URL('./vendor/sql.js/' + name, import.meta.url).href });
  let db;
  try {
    db = new SQL.Database(new Uint8Array(await file.arrayBuffer()));
    db.run('PRAGMA trusted_schema=OFF; PRAGMA query_only=ON;');
    const tables = new Set([...rows(db, "SELECT name FROM sqlite_schema WHERE type='table' AND rootpage>0")].map(r => r.name));
    const has = (...names) => names.every(n => tables.has(n));
    if (has('products', 'local_files')) return libManor(db);
    if (has('products', 'source_files', 'packages', 'releases', 'release_files')) return avatance(db, has);
    if (has('products', 'entities')) return nekoCatalogue(db);
  } catch {
    throw new Error('无法读取数据库，请退出旧软件后重新选择完整的 SQLite 文件，或检查软件版本。');
  } finally { db?.close(); }
  throw new Error('无法识别此数据库，请选择 Avatance、LibManor 或 NekoNekoAsset 的素材库索引。');
}
