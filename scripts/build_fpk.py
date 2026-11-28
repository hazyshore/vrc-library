"""打包并校验飞牛 FPK。版本号以根目录 VERSION 为准。"""
from __future__ import annotations

import hashlib
import io
import json
import re
import tarfile
import zipfile
from pathlib import Path

from PIL import Image, ImageDraw

ROOT = Path(__file__).resolve().parents[1]
ACCENT = (252, 77, 80, 255)  # BOOTH 红 #fc4d50


def read_version() -> str:
    version = (ROOT / 'VERSION').read_text(encoding='ascii').strip()
    if not re.fullmatch(r'\d+\.\d+\.\d+', version):
        raise SystemExit(f'VERSION 格式无效：{version!r}')
    return version


def icon_png(size: int) -> bytes:
    """与 static/icon.svg 同一图形：红底（BOOTH 红）、白色购物袋，袋上是一张商品图（山与太阳）。"""
    s = 16
    big = size * s
    u = big / 64
    white = (255, 255, 255, 255)
    img = Image.new('RGBA', (big, big), (0, 0, 0, 0))
    d = ImageDraw.Draw(img)
    d.rounded_rectangle([0, 0, big - 1, big - 1], radius=15 * u, fill=ACCENT)
    # 提手：两段竖线 + 上半圆弧，端点画圆点做圆头
    w = 3.5 * u
    # PIL 的粗弧线向内侧加宽，外框按半个线宽外扩，才能和竖线中心对齐
    d.arc([24 * u - w / 2, 11 * u - w / 2, 40 * u + w / 2, 27 * u + w / 2], start=180, end=360, fill=white, width=round(w))
    for x in (24, 40):
        d.line([(x * u, 19 * u), (x * u, 23 * u)], fill=white, width=round(w))
    r = w / 2
    for x, y in ((24, 19), (40, 19)):
        d.ellipse([x * u - r, y * u - r, x * u + r, y * u + r], fill=white)
    # 袋身与商品图
    d.rounded_rectangle([14 * u, 22 * u, 50 * u, 52 * u], radius=5 * u, fill=white)
    d.polygon([(19 * u, 47 * u), (28 * u, 36 * u), (34 * u, 43 * u), (38 * u, 38 * u), (45 * u, 47 * u)], fill=ACCENT)
    d.ellipse([(41 - 3.2) * u, (30 - 3.2) * u, (41 + 3.2) * u, (30 + 3.2) * u], fill=(255, 184, 77, 255))
    out = io.BytesIO()
    img.resize((size, size), Image.LANCZOS).save(out, 'PNG', optimize=True)
    return out.getvalue()


def add(archive, name, data, mode=0o644):
    entry = tarfile.TarInfo(name)
    entry.size = len(data)
    entry.mode = mode
    entry.uid = entry.gid = 0
    entry.mtime = 0
    archive.addfile(entry, io.BytesIO(data))


def main():
    version = read_version()
    binary = ROOT / 'build' / 'vrc-library-linux-amd64'
    if not binary.is_file():
        raise SystemExit('请先运行 build.ps1 编译 Linux 程序')
    dist = ROOT / 'dist'
    dist.mkdir(exist_ok=True)
    worker_files = ['worker.py', 'requirements.txt', 'Dockerfile', 'compose.yaml', 'seccomp_profile.json', 'setup.py', 'README.md', 'LICENSE-Playwright', '.dockerignore', 'test_worker.py']
    browser_files = ['worker.py', 'browser_worker.py', 'requirements.txt', 'Dockerfile.browser.patch', 'compose.browser.yaml', 'seccomp_profile.json', 'setup_browser.py', 'README-browser.md', 'LICENSE-Playwright', '.dockerignore', 'test_browser_worker.py']
    worker_files += [name for name in browser_files if name not in worker_files]
    with zipfile.ZipFile(dist / f'vrc-source-worker_{version}.zip', 'w', compression=zipfile.ZIP_DEFLATED) as bundle:
        bundle.write(ROOT / 'LICENSE', 'source-worker/LICENSE')
        for name in worker_files:
            bundle.writestr('source-worker/' + name, (ROOT / 'source-worker' / name).read_bytes().replace(b'\r\n', b'\n'))
    with zipfile.ZipFile(dist / f'vrc-store-browser_{version}.zip', 'w', compression=zipfile.ZIP_DEFLATED) as bundle:
        bundle.write(ROOT / 'LICENSE', 'source-worker/LICENSE')
        for name in browser_files:
            bundle.writestr('source-worker/' + name, (ROOT / 'source-worker' / name).read_bytes().replace(b'\r\n', b'\n'))
    icons = {n: icon_png(n) for n in (64, 256)}
    launcher = (ROOT / 'fnos/ui/config').read_bytes()
    json.loads(launcher)
    app_data = io.BytesIO()
    with tarfile.open(fileobj=app_data, mode='w:gz') as tar:
        add(tar, 'vrc-library', binary.read_bytes(), 0o755)
        for name in ('README.md', 'GUIDE.md', 'CHANGELOG.md', 'LICENSE',
                     'THIRD-PARTY-NOTICES.md', 'third_party/go/NOTICES.txt'):
            add(tar, name, (ROOT / name).read_bytes())
        add(tar, 'ui/config', launcher)
        for size, data in icons.items():
            add(tar, f'ui/images/app-{size}.png', data)
    payload = app_data.getvalue()
    manifest = (ROOT / 'fnos/manifest').read_text(encoding='utf-8')
    manifest = re.sub(r'(?m)^version\s*=.*$', f'version         = {version}', manifest)
    manifest = manifest.replace('checksum        =', 'checksum        = ' + hashlib.md5(payload).hexdigest())
    target = dist / f'vrc-library_{version}_x86.fpk'
    with tarfile.open(target, 'w:gz') as tar:
        add(tar, 'app.tgz', payload)
        add(tar, 'manifest', manifest.encode())
        add(tar, 'ICON.PNG', icons[64])
        add(tar, 'ICON_256.PNG', icons[256])
        for path in sorted((ROOT / 'fnos').rglob('*')):
            if not path.is_file() or path.name == 'manifest':
                continue
            name = path.relative_to(ROOT / 'fnos').as_posix()
            content = path.read_bytes().replace(b'\r\n', b'\n')
            if name.startswith(('config/', 'ui/', 'wizard/')):
                json.loads(content)
            add(tar, name, content, 0o755 if name.startswith('cmd/') else 0o644)
        for size, data in icons.items():
            add(tar, f'ui/images/app-{size}.png', data)
        for name in ('install_init', 'install_callback', 'uninstall_init', 'uninstall_callback', 'upgrade_init', 'upgrade_callback', 'config_init', 'config_callback'):
            if not (ROOT / 'fnos' / 'cmd' / name).is_file():  # fnos/cmd 里没有的回调给一个空脚本
                add(tar, f'cmd/{name}', b'#!/bin/bash\nexit 0\n', 0o755)
    with tarfile.open(target) as tar:
        assert hashlib.md5(tar.extractfile('app.tgz').read()).hexdigest() in tar.extractfile('manifest').read().decode()
        assert tar.getmember('cmd/main').mode == 0o755
        for name in ('config_callback', 'install_callback', 'upgrade_callback', 'admin_handoff.sh'):
            assert tar.getmember(f'cmd/{name}').mode == 0o755
        assert len(tar.getnames()) == len(set(tar.getnames()))
        with tarfile.open(fileobj=io.BytesIO(tar.extractfile('app.tgz').read())) as app:
            elf = app.extractfile('vrc-library').read(20)
            assert elf[:4] == b'\x7fELF' and elf[18:20] == b'\x3e\x00', '需要 Linux x86_64 程序'
    (ROOT / 'build' / 'icon-256.png').write_bytes(icons[256])
    sha = hashlib.sha256(target.read_bytes()).hexdigest()
    target.with_suffix('.fpk.sha256').write_text(f'{sha}  {target.name}\n', encoding='ascii')
    print(f'已打包并校验：{target}（{target.stat().st_size:,} 字节）')


if __name__ == '__main__':
    main()
