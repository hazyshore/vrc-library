"""Pack a Docker application export and output its signed version feed entry."""

import argparse
import hashlib
import json
from pathlib import Path
import re
import subprocess
import tarfile
from tempfile import TemporaryDirectory
from urllib.parse import urlsplit


def sign_entry(args):
    if not re.fullmatch(r'(0|[1-9][0-9]{0,5})(\.(0|[1-9][0-9]{0,5})){2}', args.version):
        raise SystemExit('Version must be a stable version such as 0.161.0.')
    address = urlsplit(args.url)
    if address.scheme != 'https' or not address.hostname or address.username is not None or address.fragment or len(args.url) > 2048:
        raise SystemExit('Use the final HTTPS package URL without a username or fragment.')

    with tarfile.open(args.output, 'x:gz') as archive:
        for name in ('vrc-library', 'CHANGELOG.md'):
            path = args.input / name
            with path.open('rb') as src:
                info = tarfile.TarInfo(name)
                info.size = path.stat().st_size
                info.mode = 0o755 if name == 'vrc-library' else 0o644
                archive.addfile(info, src)
    with args.output.open('rb') as package:
        sha = hashlib.file_digest(package, 'sha256').hexdigest()

    with TemporaryDirectory(prefix='vrc-docker-sign-') as tmp:
        message = Path(tmp) / 'message'
        message.write_bytes(f'vrc-library docker linux/{args.arch}\n{args.version}\n{sha}\n{args.url}\n'.encode())
        signature = subprocess.check_output([args.openssl, 'pkeyutl', '-sign', '-rawin', '-inkey', str(args.key), '-in', str(message)])
    if len(signature) != 64:
        raise SystemExit('The signing key must be an Ed25519 key.')

    return {'docker': {'version': args.version, 'artifact': {
        'arch': args.arch, 'url': args.url, 'sha256': sha, 'signature': signature.hex(),
    }}}


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--input', type=Path, required=True, help='Directory exported by the Docker app-artifact target.')
    parser.add_argument('--output', type=Path, required=True, help='Path for the new .tar.gz package.')
    parser.add_argument('--version', required=True)
    parser.add_argument('--arch', choices=('amd64', 'arm64'), default='amd64')
    parser.add_argument('--url', required=True)
    parser.add_argument('--key', type=Path, required=True, help='PEM Ed25519 private key used only on the release machine.')
    parser.add_argument('--openssl', default='openssl')
    print(json.dumps(sign_entry(parser.parse_args()), indent=2))
