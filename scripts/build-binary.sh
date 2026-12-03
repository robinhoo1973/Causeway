#!/usr/bin/env bash
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"
VERSION="${VERSION:-$(tr -d '[:space:]' < version.txt)}"
if [[ -z "${BUILD_ID:-}" ]]; then
  if command -v git >/dev/null 2>&1 && git rev-parse --short=7 HEAD >/dev/null 2>&1; then
    BUILD_ID="$(date -u +%Y%m%d)-$(git rev-parse --short=7 HEAD)"
  else
    BUILD_ID="$(date -u +%Y%m%d)-local"
  fi
fi
OUT="${1:-dist/causeway}"
mkdir -p "$(dirname "$OUT")"
GOTOOLCHAIN="${GOTOOLCHAIN:-auto}" go build -trimpath -tags "with_utls,with_quic,with_gvisor" \
  -ldflags "-X github.com/robinhoo1973/causeway/internal/version.Version=${VERSION} -X github.com/robinhoo1973/causeway/internal/version.Build=${BUILD_ID}" \
  -o "$OUT" ./cmd/causeway
printf 'built %s\nversion %s\nbuild %s\n' "$OUT" "$VERSION" "$BUILD_ID"
