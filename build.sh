#!/bin/sh
# Builds dist/ZapretManager.exe (Windows x64) from any OS.
set -eu
cd "$(dirname "$0")"
mkdir -p dist
# Keep unpublished output separate until all local integrity checks pass.
STAGE=$(mktemp -d dist/.zm-build.XXXXXX)
# Icon resource (1.3.7, D2): the exe carries its icon as a Win32
# resource — shortcuts and Explorer read it from there, not from the
# tray's embedded copy. The .syso is GENERATED here and never
# committed (AGENTS.md: build artifacts stay out of the repo); the
# generator is a pinned go.mod tool (github.com/akavel/rsrc), the
# source art is cmd/zapret-manager/app.ico (multi-size; the same art
# is embedded as tray.ico. Since 1.3.8 both carry the user's design:
# an orange rounded square with a white bold Z, drawn programmatically
# in every size). The trap removes the .syso even when the build fails.
SYSO="cmd/zapret-manager/rsrc_windows_amd64.syso"
if [ -e "$SYSO" ] || [ -L "$SYSO" ]; then
    rmdir "$STAGE"
    echo "Existing resource $SYSO; stop other builds or inspect it first" >&2
    exit 1
fi
trap 'rm -f "$SYSO"; rm -rf "$STAGE"' EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
# Validate the cached module contents before running the resource generator.
go mod verify
go run scripts/sync-architecture-sources.go
go tool rsrc -ico cmd/zapret-manager/app.ico -arch amd64 -o "$SYSO"
# -H windowsgui (1.3.8): the exe is a GUI-subsystem binary, so no
# console window can EVER appear — not on double-click, not from the
# logon Run entry, not from the service's CreateProcessAsUser spawn.
# Terminal commands (version/help/menu/…) re-attach to the parent
# console at runtime instead (osx.AttachParentConsole).
GOOS=windows GOARCH=amd64 go build -mod=readonly -trimpath -ldflags "-s -w -H windowsgui" -o "$STAGE/ZapretManager.exe" ./cmd/zapret-manager
# Verify cached Go module contents against recorded module sums. The
# build metadata records the actual compiler, modules and VCS stamp.
go mod verify
sh scripts/build-integrity.sh "$STAGE"
mv "$STAGE/ZapretManager.exe" dist/ZapretManager.exe
mv "$STAGE/ZapretManager.buildinfo.txt" dist/ZapretManager.buildinfo.txt
mv "$STAGE/SHA256SUMS" dist/SHA256SUMS
echo "dist/ZapretManager.exe"
echo "dist/ZapretManager.buildinfo.txt"
echo "dist/SHA256SUMS"
