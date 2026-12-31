#!/bin/bash
set -euo pipefail

if [[ "$(uname -s)" != Darwin || "$(uname -m)" != arm64 ]]; then
  echo '请在 Apple Silicon Mac 的终端中运行此脚本。' >&2
  exit 1
fi

root=$(cd "$(dirname "$0")" && pwd)
output=${1:-"$root/build/macos"}
mkdir -p "$output"
output=$(cd "$output" && pwd)
version=$(tr -d '\r\n' < "$root/VERSION")
source="$root/desktop/macos"
app_name='VRC 素材库.app'
zip_name="vrc-library-macos-arm64-$version.zip"
stage=$(mktemp -d "$output/.build.XXXXXX")
trap 'rm -rf -- "$stage"' EXIT
bundle="$stage/$app_name"
contents="$bundle/Contents"
mkdir -p "$contents/MacOS" "$contents/Resources/third_party/go"

export GOTOOLCHAIN=local
CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go -C "$root/native" build -trimpath \
  -ldflags "-s -w -X main.version=$version" -o "$contents/MacOS/vrc-library-server" .
sdk=$(xcrun --sdk macosx --show-sdk-path)
xcrun swiftc -sdk "$sdk" -parse-as-library -swift-version 5 -target arm64-apple-macosx13.0 -O \
  -o "$contents/MacOS/vrc-library" "$source"/*.swift

cp "$source/Info.plist" "$contents/Info.plist"
/usr/libexec/PlistBuddy -c "Set :CFBundleShortVersionString $version" -c "Set :CFBundleVersion $version" "$contents/Info.plist"
plutil -lint "$contents/Info.plist"
cp "$root/desktop/home.html" "$root/CHANGELOG.md" "$root/LICENSE" "$root/THIRD-PARTY-NOTICES.md" "$contents/Resources/"
cp "$root/desktop/locales.json" "$root/desktop/i18n.js" "$contents/Resources/"
cp -R "$source"/*.lproj "$contents/Resources/"
cp "$root/third_party/go/NOTICES.txt" "$contents/Resources/third_party/go/"

iconset="$stage/AppIcon.iconset"
mkdir "$iconset"
sed 's/viewBox=/width="1024" height="1024" viewBox=/' "$root/native/static/icon.svg" > "$stage/icon.svg"
sips -s format png "$stage/icon.svg" --out "$stage/icon.png" >/dev/null
for size in 16 32 128 256 512; do
  sips -z "$size" "$size" "$stage/icon.png" --out "$iconset/icon_${size}x${size}.png" >/dev/null
  doubled=$((size * 2))
  sips -z "$doubled" "$doubled" "$stage/icon.png" --out "$iconset/icon_${size}x${size}@2x.png" >/dev/null
done
iconutil -c icns "$iconset" -o "$contents/Resources/AppIcon.icns"

codesign --force --sign - "$contents/MacOS/vrc-library-server"
codesign --force --sign - "$bundle"
codesign --verify --deep --strict "$bundle"
ditto -c -k --sequesterRsrc --keepParent "$bundle" "$stage/$zip_name"

if [[ -e "$output/$app_name" ]]; then mv "$output/$app_name" "$stage/previous.app"; fi
if ! mv "$bundle" "$output/$app_name"; then
  if [[ -e "$stage/previous.app" ]]; then mv "$stage/previous.app" "$output/$app_name"; fi
  exit 1
fi
mv -f "$stage/$zip_name" "$output/$zip_name"
printf '已构建：%s\n' "$output/$app_name" "$output/$zip_name"
