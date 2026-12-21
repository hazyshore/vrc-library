"""Assemble the Chromium extension from its sources and shared library assets."""
import json
from pathlib import Path
import shutil
import zipfile

from build_fpk import icon_png

ROOT = Path(__file__).resolve().parents[1]
SOURCE = ROOT / 'extensions/vrc-library-browser'
STATIC = ROOT / 'native/static/js'


def build():
    version = json.loads((SOURCE / 'manifest.json').read_text(encoding='utf-8'))['version']
    name = f'vrc-library-browser_{version}'
    unpacked = ROOT / 'dist' / name
    unpacked.mkdir(parents=True, exist_ok=True)
    assets = {p.name: p for p in SOURCE.iterdir() if p.suffix in ('.js', '.css', '.html', '.json', '.md')}
    for path in ['upload-hash.js', 'vendor/js-sha256/sha256.min.js', 'vendor/js-sha256/LICENSE.txt']:
        assets[path] = STATIC / path
    for icon in (STATIC.parent / 'store-icons').iterdir():
        if icon.suffix in ('.ico', '.png'):
            assets['store-icons/' + icon.name] = icon
    for path, source in assets.items():
        dest = unpacked / path
        dest.parent.mkdir(parents=True, exist_ok=True)
        shutil.copyfile(source, dest)
    (unpacked / 'icons').mkdir(exist_ok=True)
    files = list(assets)
    for size in (16, 32, 48, 128):
        path = f'icons/{size}.png'
        (unpacked / path).write_bytes(icon_png(size))
        files.append(path)
    archive = unpacked.parent / (name + '.zip')
    with zipfile.ZipFile(archive, 'w', zipfile.ZIP_DEFLATED) as z:
        for path in sorted(files):
            z.write(unpacked / path, path)
    with zipfile.ZipFile(archive) as z:
        assert z.testzip() is None
    print(archive, archive.stat().st_size)


if __name__ == '__main__':
    build()
