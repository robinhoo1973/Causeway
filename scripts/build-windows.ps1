param(
  [string]$Out = "dist/causeway.exe"
)
$ErrorActionPreference = "Stop"
$version = (Get-Content version.txt -Raw).Trim()
$build = if ($env:BUILD_ID) { $env:BUILD_ID } else { (Get-Date -Format "yyyyMMdd") + "-" + (git rev-parse --short=7 HEAD) }
$env:CGO_ENABLED = "1"
go build -trimpath -tags "with_utls,with_quic,with_gvisor" -ldflags "-X github.com/robinhoo1973/causeway/internal/version.Version=$version -X github.com/robinhoo1973/causeway/internal/version.Build=$build" -o $Out ./cmd/causeway
Write-Host "built $Out version $version build $build"
