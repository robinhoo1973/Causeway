#!/usr/bin/env bash
set -euo pipefail

ARCH="${1:-arm64}"
ROOT_DIR="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT_DIR"
VERSION="${VERSION:-$(tr -d '[:space:]' < version.txt)}"

APP_BIN="dist/causeway-${ARCH}"
if [[ "$ARCH" != "arm64" ]]; then
  echo "only arm64 packaging is wired" >&2
  exit 2
fi
[[ -x "$APP_BIN" ]] || { echo "missing $APP_BIN" >&2; exit 1; }

WORK="$(mktemp -d)"
trap 'rm -rf "$WORK"' EXIT
PKG="$WORK/causeway"
install -Dm0755 "$APP_BIN" "$PKG/usr/bin/causeway"
install -Dm0755 packaging/deb/causeway-gui "$PKG/usr/bin/causeway-gui"
ln -s causeway "$PKG/usr/bin/causeway-askpass"
install -Dm0644 packaging/deb/causeway.service "$PKG/usr/lib/systemd/system/causeway.service"
install -Dm0644 packaging/deb/causewayd.service "$PKG/usr/lib/systemd/system/causewayd.service"
install -Dm0644 packaging/deb/causeway.desktop "$PKG/usr/share/applications/causeway.desktop"
for size in 16 24 32 48 64 128 256 512; do
  install -Dm0644 "packaging/icons/causeway-${size}.png" "$PKG/usr/share/icons/hicolor/${size}x${size}/apps/causeway.png"
done
install -Dm0644 packaging/icons/causeway.svg "$PKG/usr/share/icons/hicolor/scalable/apps/causeway.svg"
install -Dm0644 README.md "$PKG/usr/share/doc/causeway/README.md"
install -Dm0644 NOTICE.md "$PKG/usr/share/doc/causeway/NOTICE.md"
install -Dm0644 LICENSE "$PKG/usr/share/doc/causeway/copyright"
install -Dm0644 internal/gui/assets/LICENSE-CausewaySans.txt "$PKG/usr/share/doc/causeway/LICENSE-CausewaySans.txt"
install -d "$PKG/DEBIAN"
install -m0755 packaging/deb/postinst "$PKG/DEBIAN/postinst"
install -m0755 packaging/deb/prerm "$PKG/DEBIAN/prerm"
install -m0755 packaging/deb/postrm "$PKG/DEBIAN/postrm"
INSTALLED_SIZE="$(du -sk "$PKG/usr" | awk '{print $1}')"
cat > "$PKG/DEBIAN/control" <<CONTROL
Package: causeway
Version: ${VERSION}
Architecture: ${ARCH}
Maintainer: robinhoo1973 <robinhoo1973@users.noreply.github.com>
Installed-Size: ${INSTALLED_SIZE}
Depends: libc6 (>= 2.34), libgl1, libx11-6, libxcursor1, libxrandr2, libxinerama1, libxi6, libxxf86vm1, libxkbcommon0, libwayland-client0, libffi8, sudo | pkexec
Recommends: ca-certificates
Section: net
Priority: optional
Homepage: https://github.com/robinhoo1973/Causeway
Description: Cross-platform network path console
 Causeway manages trojan/vless/vmess/ss/hysteria2/tuic/socks/http nodes, five-mode split routing, user policy,
 rule sources, DNS takeover and company/home/hotel/unknown network policies.
 It provides a Fyne desktop GUI, a loopback web console and a CLI in one binary.
 .
 sing-box 1.14.6 is embedded in the causeway binary; no separate engine is required.
CONTROL
mkdir -p dist
dpkg-deb --root-owner-group --build "$PKG" "dist/causeway_${VERSION}_${ARCH}.deb"
echo "built dist/causeway_${VERSION}_${ARCH}.deb"
