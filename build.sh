#!/bin/sh
# Builds dist/ZapretManager.exe (Windows x64) from any OS.
set -e
cd "$(dirname "$0")"
mkdir -p dist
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
trap 'rm -f "$SYSO"' EXIT INT TERM
go tool rsrc -ico cmd/zapret-manager/app.ico -arch amd64 -o "$SYSO"
# -H windowsgui (1.3.8): the exe is a GUI-subsystem binary, so no
# console window can EVER appear — not on double-click, not from the
# logon Run entry, not from the service's CreateProcessAsUser spawn.
# Terminal commands (version/help/menu/…) re-attach to the parent
# console at runtime instead (osx.AttachParentConsole).
GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-s -w -H windowsgui" -o dist/ZapretManager.exe ./cmd/zapret-manager
echo "dist/ZapretManager.exe"
