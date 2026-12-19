#!/bin/sh
# Builds two unsigned Windows x64 release assets and local integrity metadata.
set -eu
cd "$(dirname "$0")"
mkdir -p dist
STAGE=$(mktemp -d dist/.zm-build.XXXXXX)
SYSO="cmd/zapret-manager/rsrc_windows_amd64.syso"
PAYLOAD="internal/web/console_payload"
DIGEST="$PAYLOAD/ZapretConsole.sha256"
# Never include a legacy packaged CLI, or overwrite another build's files.
if [ -e "$PAYLOAD/ZapretConsole.exe.gz" ] || [ -L "$PAYLOAD/ZapretConsole.exe.gz" ] ||
   [ -e "$DIGEST" ] || [ -L "$DIGEST" ] || [ -e "$SYSO" ] || [ -L "$SYSO" ]; then
    rmdir "$STAGE"
    echo "Existing CLI payload, digest or resource; inspect it or stop the other build first" >&2
    exit 1
fi
trap 'rm -f "$SYSO" "$DIGEST"; rm -rf "$STAGE"' EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
go mod verify
go run scripts/sync-architecture-sources.go
go tool rsrc -ico cmd/zapret-manager/app.ico -arch amd64 -o "$SYSO"

# Optional: use the already signed final CLI asset from a trusted signing
# environment so the manager trusts the exact bytes that will be published.
if [ -n "${ZM_CLI_RELEASE_ASSET:-}" ]; then
    cp -- "$ZM_CLI_RELEASE_ASSET" "$STAGE/zmc.exe"
else
    CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -mod=readonly -trimpath -ldflags "-s -w" -o "$STAGE/zmc.exe" ./cmd/zapret-console
fi
go run scripts/pack-console-payload.go "$STAGE/zmc.exe" "$PAYLOAD"
# The desktop build embeds only the pinned digest, never the CLI binary.
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -mod=readonly -trimpath -ldflags "-s -w -H windowsgui" -o "$STAGE/ZapretManager.exe" ./cmd/zapret-manager
go mod verify
sh scripts/build-integrity.sh "$STAGE"
for name in ZapretManager.exe zmc.exe ZapretManager.buildinfo.txt zmc.buildinfo.txt SHA256SUMS; do
    mv "$STAGE/$name" "dist/$name"
    echo "dist/$name"
done
