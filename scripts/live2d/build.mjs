import { readFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import { dirname, resolve } from 'node:path';
import { build } from 'esbuild';

const root = resolve(dirname(fileURLToPath(import.meta.url)), '../..');
const vendor = resolve(root, 'third_party/live2d');
await build({
  entryPoints: [resolve(root, 'scripts/live2d/renderer.ts')],
  outfile: resolve(root, 'native/static/live2d/renderer-v1.js'),
  bundle: true, format: 'esm', target: 'es2022', minify: true, legalComments: 'inline',
  // Core is shipped unchanged, in the same module scope as its SDK consumers.
  banner: { js: readFileSync(resolve(vendor, 'Core/live2dcubismcore.min.js'), 'utf8') },
});
await build({
  entryPoints: [resolve(root, 'scripts/live2d/model-zip.ts')],
  outfile: resolve(root, 'native/static/live2d/model-zip-v1.js'),
  bundle: true, format: 'esm', target: 'es2022', minify: true, legalComments: 'inline',
  banner: { js: '/*!\n' + readFileSync(resolve(root, 'scripts/live2d/node_modules/@zip.js/zip.js/LICENSE'), 'utf8') + '\n*/' },
});
