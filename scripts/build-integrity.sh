#!/bin/sh
# Generate the inventory for both final release assets. No execution or upload.
set -eu
[ "$#" -eq 1 ] || { echo "usage: $0 <artifact-directory>" >&2; exit 2; }
cd "$1"
test -f ZapretManager.exe
test -f zmc.exe
go version -m ZapretManager.exe > ZapretManager.buildinfo.txt
go version -m zmc.exe > zmc.buildinfo.txt
if command -v sha256sum >/dev/null 2>&1; then
    sha256sum ZapretManager.exe zmc.exe ZapretManager.buildinfo.txt zmc.buildinfo.txt > SHA256SUMS
    sha256sum -c SHA256SUMS
else
    shasum -a 256 ZapretManager.exe zmc.exe ZapretManager.buildinfo.txt zmc.buildinfo.txt > SHA256SUMS
    shasum -a 256 -c SHA256SUMS
fi
