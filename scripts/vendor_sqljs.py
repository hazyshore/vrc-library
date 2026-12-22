"""Run python scripts/vendor_sqljs.py to refresh the offline migration reader."""

import hashlib
import io
from pathlib import Path
import tarfile
import urllib.request


VERSION = "1.17.0"
SHA256 = "0764479cba502816fe07510a9499a941899fe3bd71c51ccf56bb8a7afdc293bc"
DEST = Path(__file__).resolve().parents[1] / "native/static/js/vendor/sql.js"


def main():
    url = f"https://registry.npmjs.org/sql.js/-/sql.js-{VERSION}.tgz"
    with urllib.request.urlopen(url, timeout=60) as response:
        data = response.read()
    if hashlib.sha256(data).hexdigest() != SHA256:
        raise ValueError("Unexpected sql.js archive")
    with tarfile.open(fileobj=io.BytesIO(data), mode="r:gz") as archive:
        license_text = archive.extractfile("package/LICENSE").read().decode()
        script = archive.extractfile("package/dist/sql-wasm-browser.js").read().decode()
        wasm = archive.extractfile("package/dist/sql-wasm-browser.wasm").read()
    DEST.mkdir(exist_ok=True)
    header = f"/*! sql.js {VERSION} | python scripts/vendor_sqljs.py\n{license_text}\n*/\n"
    # The upstream UMD wrapper assigns to `module` in its initializer.
    module = header + "let module;\n" + script + "\nexport default initSqlJs;\n"
    module = "\n".join(line.rstrip() for line in module.splitlines()) + "\n"
    (DEST / "sql-wasm-browser.js").write_text(module, encoding="utf-8", newline="\n")
    (DEST / "sql-wasm-browser.wasm").write_bytes(wasm)


if __name__ == "__main__":
    main()
