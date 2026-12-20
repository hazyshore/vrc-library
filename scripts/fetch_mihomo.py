"""Fetch the pinned Mihomo binary and its corresponding upstream source."""
import argparse
import gzip
import hashlib
import os
import shutil
import tarfile
import tempfile
import time
import urllib.request
from pathlib import Path

VERSION = '1.19.35'
ASSETS = {
    'amd64': ('amd64-v1', '9380a643f794c115f4ac25ee6a78267e88992290222dea2b3e3523ae5e622ccb'),
    'arm64': ('arm64', 'c905e5b269be631c0b0335ea23e26693d168f01ffc6bedcd818f6e7fa86fcf94'),
}
SOURCE_URL = f'https://codeload.github.com/MetaCubeX/mihomo/tar.gz/refs/tags/v{VERSION}'
SOURCE_SHA256 = 'e12ba99db5c0d551c32d1701e86e06827942c2e87e675570cdcffacc08fa5647'


def verify(path, digest):
    if not path.is_file():
        return False
    with path.open('rb') as handle:
        return hashlib.file_digest(handle, 'sha256').hexdigest() == digest


def fetch(url, path, digest):
    if verify(path, digest):
        return
    for attempt in range(3):
        fd, temp_name = tempfile.mkstemp(dir=path.parent)
        temp = Path(temp_name)
        try:
            with os.fdopen(fd, 'wb') as handle:
                request = urllib.request.Request(url, headers={'User-Agent': 'VRC-Library-Build'})
                with urllib.request.urlopen(request, timeout=60) as response:
                    shutil.copyfileobj(response, handle)
            if not verify(temp, digest):
                raise ValueError(f'SHA256 校验失败：{url}')
            os.replace(temp, path)
            return
        except OSError:
            if attempt == 2:
                raise
            time.sleep(1 + attempt)
        finally:
            temp.unlink(missing_ok=True)


def install_mihomo(arch, cache, output):
    platform, digest = ASSETS[arch]
    asset = f'mihomo-linux-{platform}-v{VERSION}.gz'
    release = f'https://github.com/MetaCubeX/mihomo/releases/download/v{VERSION}'
    cache.mkdir(parents=True, exist_ok=True)
    output.mkdir(parents=True, exist_ok=True)
    source = cache / f'mihomo-{VERSION}-source.tar.gz'
    fetch(f'{release}/{asset}', cache / asset, digest)
    fetch(SOURCE_URL, source, SOURCE_SHA256)
    binary = output / 'mihomo'
    with gzip.open(cache / asset, 'rb') as release_file, binary.open('wb') as handle:
        shutil.copyfileobj(release_file, handle)
    binary.chmod(0o755)
    license_path = output / 'LICENSE'
    with tarfile.open(source, 'r:gz') as archive:
        with archive.extractfile(f'mihomo-{VERSION}/LICENSE') as license_file:
            license_path.write_bytes(license_file.read())
    source_path = output / source.name
    shutil.copyfile(source, source_path)
    source_note = output / 'SOURCE.txt'
    source_note.write_text(
        f'Mihomo v{VERSION}\nBinary: {release}/{asset}\nSource: {SOURCE_URL}\n'
        f'The source archive includes go.mod and the upstream .github/workflows/build.yml.\n',
        encoding='utf-8',
    )
    return binary, license_path, source_path, source_note


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--arch', required=True, choices=ASSETS)
    parser.add_argument('--cache', type=Path, required=True)
    parser.add_argument('--output', type=Path, required=True)
    args = parser.parse_args()
    install_mihomo(args.arch, args.cache, args.output)
