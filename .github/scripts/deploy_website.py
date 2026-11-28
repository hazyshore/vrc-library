import argparse
import mimetypes
import os
from pathlib import Path
import re
import time
from urllib.parse import quote
from urllib.request import Request, urlopen


DIST = Path(__file__).resolve().parents[2] / "website" / ".vitepress" / "dist"
ORIGIN = "https://vrclib.hazyshore.com"
REQUIRED_FILES = (
    "index.html",
    "404.html",
    "hashmap.json",
    "guide/index.html",
    "guide/outfit-board.html",
    "install/index.html",
    "install/docker.html",
    "development/index.html",
    "development/environment.html",
)
HASHED_ASSET = re.compile(r"\.[A-Za-z0-9_-]{8,}\.[^.]+$")


def output_files():
    for name in REQUIRED_FILES:
        path = DIST / name
        if not path.is_file() or path.stat().st_size == 0:
            raise SystemExit(f"Missing or empty VitePress build output: {name}")

    files = {path.relative_to(DIST).as_posix(): path for path in sorted(DIST.rglob("*")) if path.is_file()}
    for prefix in ("assets/app.", "assets/style."):
        if not any(key.startswith(prefix) for key in files):
            raise SystemExit(f"Missing VitePress asset: {prefix}*")
    return files


def content_type(path):
    if path.suffix == ".js":
        return "application/javascript"
    mime = mimetypes.guess_type(path.name)[0] or "application/octet-stream"
    if mime == "text/html":
        return "text/html; charset=utf-8"
    return mime


def upload_order(key):
    if key == "index.html":
        return 2
    return int(key.endswith(".html"))


def publish(files):
    from qcloud_cos import CosConfig, CosS3Client

    names = ("VRCLIB_COS_BUCKET", "VRCLIB_COS_REGION", "VRCLIB_TENCENT_SECRET_ID", "VRCLIB_TENCENT_SECRET_KEY")
    missing = [name for name in names if not os.environ.get(name)]
    if missing:
        raise SystemExit("Missing GitHub Actions variables or secrets: " + ", ".join(missing))

    client = CosS3Client(CosConfig(
        Region=os.environ["VRCLIB_COS_REGION"],
        SecretId=os.environ["VRCLIB_TENCENT_SECRET_ID"],
        SecretKey=os.environ["VRCLIB_TENCENT_SECRET_KEY"],
        Scheme="https",
    ))
    bucket = os.environ["VRCLIB_COS_BUCKET"]

    # COS API origins need an explicit object for a directory URL without a slash.
    # EdgeOne rewrites URLs ending with a slash to the corresponding index.html.
    aliases = {
        key.removesuffix("/index.html"): path
        for key, path in files.items()
        if key.endswith("/index.html")
    }
    collisions = files.keys() & aliases.keys()
    if collisions:
        raise SystemExit("Directory aliases conflict with build output: " + ", ".join(sorted(collisions)))

    # Publish assets and the route map before any page can reference them.
    for key in sorted(files, key=upload_order):
        path = files[key]
        is_hashed = key.startswith("assets/") and HASHED_ASSET.search(path.name)
        client.put_object(
            Bucket=bucket,
            Key=key,
            Body=path.read_bytes(),
            ContentType=content_type(path),
            CacheControl="public, max-age=31536000, immutable" if is_hashed else "no-cache",
        )
        print(f"Published /{key}")

    for key, path in aliases.items():
        client.put_object(
            Bucket=bucket, Key=key, Body=path.read_bytes(),
            ContentType=content_type(path), CacheControl="no-cache",
        )
        print(f"Published directory alias /{key}")


def verify(files):
    checks = {"/": files["index.html"]}
    for key, path in files.items():
        if key.endswith("/index.html"):
            route = "/" + key.removesuffix("index.html")
            checks[route] = path
            checks[route.rstrip("/")] = path

    for key in REQUIRED_FILES:
        if not key.endswith("index.html") and key != "404.html":
            checks["/" + key] = files[key]
    for prefix in ("assets/app.", "assets/style."):
        key = next(key for key in files if key.startswith(prefix))
        checks["/" + key] = files[key]

    for route, path in checks.items():
        expected = path.read_bytes()
        mime = content_type(path).split(";", 1)[0]
        request = Request(ORIGIN + quote(route), headers={
            "Accept-Encoding": "identity",
            "Cache-Control": "no-cache",
        })
        for attempt in range(8):
            try:
                with urlopen(request, timeout=12) as response:
                    if response.status != 200 or response.headers.get_content_type() != mime:
                        raise ValueError(f"expected HTTP 200 and Content-Type {mime}")
                    if response.geturl() != request.full_url:
                        raise ValueError(f"unexpected redirect to {response.geturl()}")
                    if response.read() != expected:
                        raise ValueError("response differs from the deployed build")
                print(f"Verified {route}")
                break
            except (OSError, ValueError) as error:
                if attempt == 7:
                    raise SystemExit(f"{ORIGIN}{route}: {error}") from None
                time.sleep(5)


def main():
    parser = argparse.ArgumentParser(description="Publish and verify the VRC Library documentation website.")
    parser.add_argument("action", choices=("check", "publish", "verify"))
    args = parser.parse_args()
    files = output_files()
    if args.action == "publish":
        publish(files)
    elif args.action == "verify":
        verify(files)
    else:
        print(f"Checked {len(files)} static site files")


if __name__ == "__main__":
    main()
