#!/bin/sh
# Generate release inventory from an existing built (or signed) executable.
# This script does not execute the binary, sign it, or transmit it.
set -eu
[ "$#" -eq 1 ] || { echo "usage: $0 <artifact-directory>" >&2; exit 2; }
cd "$1"
test -f ZapretManager.exe
go version -m ZapretManager.exe > ZapretManager.buildinfo.txt
if command -v sha256sum >/dev/null 2>&1; then
    sha256sum ZapretManager.exe ZapretManager.buildinfo.txt > SHA256SUMS
    sha256sum -c SHA256SUMS
else
    shasum -a 256 ZapretManager.exe ZapretManager.buildinfo.txt > SHA256SUMS
    shasum -a 256 -c SHA256SUMS
fi
