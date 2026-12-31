"""打包并校验飞牛 FPK。应用版本来自根目录 VERSION。"""
from __future__ import annotations

import argparse
import hashlib
import io
import json
import re
import tarfile
import zipfile
from pathlib import Path

from PIL import Image, ImageDraw
from fetch_mihomo import install_mihomo

ROOT = Path(__file__).resolve().parents[1]
ACCENT = (252, 77, 80, 255)  # BOOTH 红 #fc4d50
TEST_APP = 'vrc-library-test'
TEST_TITLE = 'VRC 素材库（测试版）'
TEST_PORT_CONFIG = 'VrcLibraryTest.sc'
VERSION_PATTERN = re.compile(r'(?:0|[1-9][0-9]*)\.(?:0|[1-9][0-9]*)\.(?:0|[1-9][0-9]*)')


def read_version() -> str:
    version = (ROOT / 'VERSION').read_text(encoding='ascii').strip()
    if not VERSION_PATTERN.fullmatch(version):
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


def test_package_file(name: str, data: bytes) -> bytes:
    if name in ('cmd/main', 'cmd/admin_handoff.sh'):
        return data.replace(b'/var/apps/vrc-library/', f'/var/apps/{TEST_APP}/'.encode())
    if name == 'VrcLibrary.sc':
        return data.replace(b'[VrcLibrary]', b'[VrcLibraryTest]').replace('VRC 素材库'.encode(), TEST_TITLE.encode())
    if name == 'ui/config':
        config = json.loads(data)
        launcher = config['.url'].pop('vrc-library.Application')
        launcher['title'] = TEST_TITLE
        config['.url'][f'{TEST_APP}.Application'] = launcher
    elif name == 'config/resource':
        config = json.loads(data)
        config['port-config']['protocol-file'] = TEST_PORT_CONFIG
    elif name == 'config/privilege':
        config = json.loads(data)
        config.update(username='vrclibrarytest', groupname='vrclibrarytest')
    elif name in ('wizard/install', 'wizard/config'):
        config = json.loads(data)
        config[0]['items'][0]['helpText'] = (
            f'在「应用中心 → {TEST_TITLE} → 应用设置 → 授权目录」添加单独的测试素材目录。'
            '需要测试整理或 BOOTH 写入时，请使用正式素材的副本，保存后停用再启用测试版。'
            '\nAuthorize a separate test folder with copies of your assets, then restart the app.'
            '\n素材のコピーを入れたテスト専用フォルダーを許可し、再起動してください。'
        )
    else:
        return data
    return (json.dumps(config, ensure_ascii=False, indent=2) + '\n').encode()


def build_browser_zip(target: Path):
    browser_files = ['browser_worker.py', 'gumroad_library.py', 'payhip_library.py', 'requirements.txt', 'Dockerfile.browser.patch', 'compose.browser.yaml', 'seccomp_profile.json', 'setup_browser.py', 'README-browser.md', 'LICENSE-Playwright', '.dockerignore', 'test_browser_worker.py']

    with zipfile.ZipFile(target, 'w', compression=zipfile.ZIP_DEFLATED) as bundle:
        bundle.write(ROOT / 'LICENSE', 'source-worker/LICENSE')
        for name in browser_files:
            bundle.writestr('source-worker/' + name, (ROOT / 'source-worker' / name).read_bytes().replace(b'\r\n', b'\n'))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--test', action='store_true', help='构建使用独立包名和版本号的飞牛测试包')
    parser.add_argument('--package-version', help='飞牛应用中心使用的三段式包版本')
    parser.add_argument('--output-dir', type=Path, help='打包输出目录')
    args = parser.parse_args()
    if args.test and not args.package_version:
        parser.error('--test 需要显式指定 --package-version，例如 0.1.0')
    version = read_version()
    package_version = args.package_version or version
    if not VERSION_PATTERN.fullmatch(package_version):
        parser.error('--package-version 必须为主版本.次版本.修订号')
    app_name = TEST_APP if args.test else 'vrc-library'
    dist = ROOT / 'dist'
    if args.test:
        artifact_version = package_version
        dist /= 'fnos-test'
    else:
        artifact_version = version if package_version == version else f'{version}_fpk-{package_version}'
    binary = ROOT / 'build' / f'{app_name}-linux-amd64'
    if not binary.is_file():
        raise SystemExit(f'缺少 {binary.name}，请先用 build.ps1 构建相应的飞牛包')
    dist = (args.output_dir or dist).resolve()
    dist.mkdir(parents=True, exist_ok=True)
    if not args.test:
        build_browser_zip(dist / f'vrc-store-browser_{version}.zip')
    icons = {n: icon_png(n) for n in (64, 256)}
    launcher = (ROOT / 'fnos/ui/config').read_bytes()
    if args.test:
        launcher = test_package_file('ui/config', launcher)
    json.loads(launcher)
    app_data = io.BytesIO()
    mihomo = ROOT / 'build' / 'booth-accelerator' / 'fnos-amd64'
    mihomo_files = install_mihomo('amd64', mihomo.parent / 'upstream', mihomo)
    with tarfile.open(fileobj=app_data, mode='w:gz') as tar:
        add(tar, 'vrc-library', binary.read_bytes(), 0o755)
        for path in mihomo_files:
            add(tar, f'booth-accelerator/{path.name}', path.read_bytes(), 0o755 if path.name == 'mihomo' else 0o644)
        for name in ('README.md', 'native/static/docs/afdian-support.png', 'GUIDE.md', 'CHANGELOG.md', 'LICENSE',
                     'THIRD-PARTY-NOTICES.md', 'third_party/go/NOTICES.txt'):
            add(tar, name, (ROOT / name).read_bytes())
        add(tar, 'ui/config', launcher)
        if args.test:
            protocol = (ROOT / 'fnos/VrcLibrary.sc').read_bytes().replace(b'\r\n', b'\n')
            add(tar, TEST_PORT_CONFIG, test_package_file('VrcLibrary.sc', protocol))
        for size, data in icons.items():
            add(tar, f'ui/images/app-{size}.png', data)
    payload = app_data.getvalue()
    manifest = (ROOT / 'fnos/manifest').read_text(encoding='utf-8')
    manifest = re.sub(r'(?m)^version\s*=.*$', f'version         = {package_version}', manifest)
    manifest = manifest.replace('checksum        =', 'checksum        = ' + hashlib.md5(payload).hexdigest())
    if args.test:
        fields = {
            'appname': TEST_APP,
            'display_name': TEST_TITLE,
            'desktop_applaunchname': f'{TEST_APP}.Application',
        }
        for key, value in fields.items():
            manifest = re.sub(rf'(?m)^({key}[ \t]*=[ \t]*).*$', lambda m: m[1] + value, manifest)
    target = dist / f'{app_name}_{artifact_version}_x86.fpk'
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
            if args.test and name == 'VrcLibrary.sc':
                continue  # fnpack only retains this file inside app.tgz.
            if name == 'ui/config':
                content = launcher.replace(b'\r\n', b'\n')
            elif args.test:
                content = test_package_file(name, content)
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
            for executable in ('vrc-library', 'booth-accelerator/mihomo'):
                assert app.getmember(executable).mode == 0o755
                elf = app.extractfile(executable).read(20)
                assert elf[:4] == b'\x7fELF' and elf[18:20] == b'\x3e\x00', '需要 Linux x86_64 程序'
    (ROOT / 'build' / 'icon-256.png').write_bytes(icons[256])
    sha = hashlib.sha256(target.read_bytes()).hexdigest()
    target.with_suffix('.fpk.sha256').write_text(f'{sha}  {target.name}\n', encoding='ascii')
    print(f'已打包并校验：{target}（{target.stat().st_size:,} 字节）')


if __name__ == '__main__':
    main()
