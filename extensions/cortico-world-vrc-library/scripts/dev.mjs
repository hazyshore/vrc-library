import { spawnSync } from 'node:child_process';
import { existsSync, mkdirSync, readdirSync, rmSync, writeFileSync } from 'node:fs';
import { createRequire } from 'node:module';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';

const command = process.argv[2];
const project = fileURLToPath(new URL('../', import.meta.url));
const host = resolve(process.env.COOPANION_ROOT || join(project, '../Coopanion'));
const cortico = join(host, 'vendor', 'cortico');
const hostModules = join(host, 'node_modules');
const requiresAdapters = command === 'test:qq';
const economy = resolve(process.env.VRC_QQ_ECONOMY_ROOT || join(dirname(host), 'cortico-world-qq-economy'));
const paced = resolve(process.env.VRC_QQ_PACED_ROOT || join(dirname(host), 'cortico-world-qq-paced'));

function requirePath(path, hint) {
  if (!existsSync(path)) throw new Error(hint + '\n' + path);
  return path;
}

requirePath(join(cortico, 'src', 'world.ts'), '请将 COOPANION_ROOT 指向含 Cortico 子模块的 Coopanion 源码目录。');
requirePath(hostModules, '请先在 Coopanion 源码目录安装依赖。');
if (requiresAdapters) {
  requirePath(join(economy, 'src', 'library-files.ts'), 'VRC_QQ_ECONOMY_ROOT 需要指向配套 QQ economy 源码。');
  for (const adapter of [economy, paced]) {
    requirePath(join(adapter, 'dist', 'index.js'), '请先构建 test:qq 所需的 QQ 适配器。');
  }
}

const requireHost = createRequire(join(host, 'package.json'));
const adapterTests = new Set(['freebie-downloads.test.ts', 'group-followup.test.ts', 'image-search.test.ts',
  'material-inbox.test.ts', 'natural-sharing.test.ts', 'qq-files.test.ts']);
const fixtures = readdirSync(join(project, 'tests'))
  .filter(name => name.endsWith('.test.ts') && (requiresAdapters || !adapterTests.has(name)))
  .map(name => join(project, 'tests', name));
const buildDir = join(project, 'build');
mkdirSync(buildDir, { recursive: true });
const tsconfig = join(buildDir, 'tsconfig-' + process.pid + '.json');
const paths = {
  'cortico/*': [join(cortico, 'src', '*')],
  '@host/coo-vendors': [join(host, 'packages', 'cortico-provider-coo', 'src', 'vendors.ts')],
  '@host/cortico-tests/*': [join(cortico, 'tests', '*')],
  '@host/qq-economy/*': [join(economy, 'src', '*')],
};
if (command !== 'build') paths['@host/jsdom'] = [requireHost.resolve('jsdom')];
writeFileSync(tsconfig, JSON.stringify({
  extends: join(project, 'tsconfig.json'),
  compilerOptions: { typeRoots: [join(hostModules, '@types')], paths },
  include: [join(project, 'src', '**', '*.ts'), ...fixtures],
}));

function run(args) {
  const result = spawnSync(process.execPath, args, {
    cwd: project,
    env: { ...process.env, TSX_TSCONFIG_PATH: tsconfig, VRC_QQ_ECONOMY_ROOT: economy, VRC_QQ_PACED_ROOT: paced },
    stdio: 'inherit',
  });
  if (result.error) throw result.error;
  process.exitCode = result.status ?? 1;
}

try {
  if (command === 'build') {
    const { build } = requireHost('esbuild');
    const common = { absWorkingDir: project, tsconfig, bundle: true, format: 'esm' };
    await build({ ...common, entryPoints: ['src/index.ts'], platform: 'node', target: 'node22', outfile: 'dist/index.js' });
    await build({ ...common, entryPoints: ['src/webui.ts'], platform: 'browser', target: 'es2022', outfile: 'dist/webui.js' });
  } else if (command === 'typecheck') {
    run([join(hostModules, 'typescript', 'bin', 'tsc'), '-p', tsconfig]);
  } else if (command === 'test' || requiresAdapters) {
    run(['--import', pathToFileURL(join(hostModules, 'tsx', 'dist', 'loader.mjs')).href,
      '--test', '--test-timeout=30000', ...fixtures]);
  } else {
    throw new Error('Usage: node scripts/dev.mjs build|typecheck|test|test:qq');
  }
} finally {
  rmSync(tsconfig, { force: true });
}
