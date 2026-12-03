#!/usr/bin/env bash
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"
VERSION="${VERSION:-$(tr -d '[:space:]' < version.txt)}"
BUILD_ID="${BUILD_ID:-$(date -u +%Y%m%d)-$(git rev-parse --short=7 HEAD 2>/dev/null || echo local)}"
OUT="${1:-dist/causeway-darwin}"
mkdir -p "$(dirname "$OUT")"
CGO_ENABLED=1 GOTOOLCHAIN="${GOTOOLCHAIN:-auto}" go build -trimpath -tags "with_utls,with_quic,with_gvisor" \
  -ldflags "-X github.com/robinhoo1973/causeway/internal/version.Version=${VERSION} -X github.com/robinhoo1973/causeway/internal/version.Build=${BUILD_ID}" \
  -o "$OUT" ./cmd/causeway
printf 'built %s\nversion %s\nbuild %s\n' "$OUT" "$VERSION" "$BUILD_ID"
