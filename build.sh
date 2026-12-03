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
# source art is cmd/zapret-manager/app.ico (multi-size, derived from
# tray.ico). The trap removes the .syso even when the build fails.
SYSO="cmd/zapret-manager/rsrc_windows_amd64.syso"
trap 'rm -f "$SYSO"' EXIT INT TERM
go tool rsrc -ico cmd/zapret-manager/app.ico -arch amd64 -o "$SYSO"
GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o dist/ZapretManager.exe ./cmd/zapret-manager
echo "dist/ZapretManager.exe"
