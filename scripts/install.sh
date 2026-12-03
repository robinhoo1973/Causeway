#!/usr/bin/env bash
set -euo pipefail

if [[ ${EUID} -ne 0 ]]; then
  echo "run as root: sudo $0 [--switch]" >&2
  exit 2
fi

SWITCH=0
if [[ ${1:-} == "--switch" ]]; then SWITCH=1; fi
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"

echo "== build =="
mkdir -p dist
./scripts/build-binary.sh dist/causeway

echo "== install binaries =="
install -Dm0755 dist/causeway /usr/local/bin/causeway
install -Dm0755 packaging/deb/causeway-gui /usr/local/bin/causeway-gui
ln -sf causeway /usr/local/bin/causeway-askpass

echo "== dirs =="
install -d -m0700 /etc/causeway
install -d -m0750 /var/lib/causeway
install -d -m0750 /var/lib/causeway/backups
install -d -m0750 /var/lib/causeway/rulesets

if [[ ! -f /etc/causeway/config.json ]]; then
  echo "== migrate legacy configs =="
  /usr/local/bin/causeway migrate || true
fi

echo "== systemd =="
install -Dm0644 packaging/systemd/causeway.service /etc/systemd/system/causeway.service
install -Dm0644 packaging/systemd/causewayd.service /etc/systemd/system/causewayd.service
install -Dm0644 packaging/deb/causeway.desktop /usr/share/applications/causeway.desktop
for size in 16 24 32 48 64 128 256 512; do
  install -Dm0644 "packaging/icons/causeway-${size}.png" "/usr/share/icons/hicolor/${size}x${size}/apps/causeway.png"
done
install -Dm0644 packaging/icons/causeway.svg /usr/share/icons/hicolor/scalable/apps/causeway.svg
systemctl daemon-reload
systemctl enable causeway.service causewayd.service

if [[ $SWITCH -eq 1 ]]; then
  echo "== stop legacy services =="
  for svc in wsl-network-monitor.timer wsl-network-monitor.service wsl-trojan-split.service wsl-network-bridge.service wsl-trojan-recover.service sing-box-trojan.service; do
    systemctl disable --now "$svc" 2>/dev/null || true
  done
  echo "== start causeway =="
  systemctl restart causeway.service
  systemctl restart causewayd.service
  systemctl --no-pager --full status causeway.service causewayd.service || true
fi

echo "done. config: /etc/causeway/config.json"
