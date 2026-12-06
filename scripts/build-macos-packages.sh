#!/usr/bin/env bash
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"
VERSION="${VERSION:?VERSION required}"
BUILD="${BUILD:?BUILD required}"
TAG="${TAG:-v${VERSION}-r${BUILD}}"
ARCH="${ARCH:-arm64}"
BIN="${1:-dist/causeway}"
OUT="${2:-dist}"
mkdir -p "$OUT"
[[ -x "$BIN" ]] || { echo "missing $BIN" >&2; exit 1; }

APP="$OUT/Causeway.app"
rm -rf "$APP"
mkdir -p "$APP/Contents/MacOS" "$APP/Contents/Resources"
cp "$BIN" "$APP/Contents/MacOS/causeway"
chmod +x "$APP/Contents/MacOS/causeway"
cp LICENSE NOTICE.md internal/gui/assets/LICENSE-CausewaySans.txt "$APP/Contents/Resources/"
ICONSET="$OUT/Causeway.iconset"
rm -rf "$ICONSET"; mkdir -p "$ICONSET"
for size in 16 32 128 256 512; do
  sips -z "$size" "$size" "packaging/icons/causeway-${size}.png" --out "$ICONSET/icon_${size}x${size}.png" >/dev/null
  double=$((size * 2))
  sips -z "$double" "$double" "packaging/icons/causeway-${size}.png" --out "$ICONSET/icon_${size}x${size}@2x.png" >/dev/null
done
iconutil -c icns "$ICONSET" -o "$APP/Contents/Resources/AppIcon.icns"
rm -rf "$ICONSET"

cat > "$APP/Contents/Info.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
  <key>CFBundleDevelopmentRegion</key><string>zh_CN</string>
  <key>CFBundleDisplayName</key><string>Causeway</string>
  <key>CFBundleExecutable</key><string>causeway</string>
  <key>CFBundleIconFile</key><string>AppIcon.icns</string>
  <key>CFBundleIdentifier</key><string>io.github.robinhoo1973.causeway</string>
  <key>CFBundleInfoDictionaryVersion</key><string>6.0</string>
  <key>CFBundleName</key><string>Causeway</string>
  <key>CFBundlePackageType</key><string>APPL</string>
  <key>CFBundleShortVersionString</key><string>${VERSION}</string>
  <key>CFBundleVersion</key><string>${BUILD}</string>
  <key>LSMinimumSystemVersion</key><string>11.0</string>
  <key>NSHighResolutionCapable</key><true/>
</dict></plist>
PLIST
plutil -lint "$APP/Contents/Info.plist" >/dev/null
codesign --force --deep --sign - "$APP" >/dev/null 2>&1 || true

python3 - "$OUT" "$VERSION" "$BUILD" "$TAG" "$ARCH" <<'PY'
import json, sys
from pathlib import Path
out, version, build, tag, arch = sys.argv[1:]
Path(out, "build-info.json").write_text(json.dumps({
    "name": "causeway", "version": version, "build": build,
    "tag": tag, "platform": "macos", "arch": arch,
}, ensure_ascii=False) + "\n")
PY
cp README.md LICENSE NOTICE.md internal/gui/assets/LICENSE-CausewaySans.txt "$OUT/" 2>/dev/null || true
# app zip / dmg
ditto -c -k --keepParent "$APP" "$OUT/causeway_${VERSION}-r${BUILD}_macos_${ARCH}.app.zip"
hdiutil create -volname Causeway -srcfolder "$APP" -ov -format UDZO "$OUT/causeway_${VERSION}-r${BUILD}_macos_${ARCH}.dmg" >/dev/null
# pkg with app + CLI path
PKGROOT="$OUT/pkgroot"
rm -rf "$PKGROOT"; mkdir -p "$PKGROOT/Applications" "$PKGROOT/usr/local/bin"
ditto "$APP" "$PKGROOT/Applications/Causeway.app"
cp "$BIN" "$PKGROOT/usr/local/bin/causeway"
pkgbuild --root "$PKGROOT" --identifier io.github.robinhoo1973.causeway \
  --version "${VERSION}.${BUILD}" --install-location / \
  "$OUT/causeway_${VERSION}-r${BUILD}_macos_${ARCH}.pkg" >/dev/null
rm -rf "$PKGROOT"
# tar.gz with app, CLI and docs
TARROOT="$OUT/tarroot"
rm -rf "$TARROOT"; mkdir -p "$TARROOT"
ditto "$APP" "$TARROOT/Causeway.app"
cp "$BIN" "$TARROOT/causeway"
cp README.md LICENSE NOTICE.md internal/gui/assets/LICENSE-CausewaySans.txt "$OUT/build-info.json" "$TARROOT/"
tar -czf "$OUT/causeway_${VERSION}-r${BUILD}_macos_${ARCH}.tar.gz" -C "$TARROOT" .
rm -rf "$TARROOT" "$OUT/build-info.json"
printf 'built macOS packages for %s\n' "$ARCH"
