# Build integrity and release signing

build.sh verifies the Go module cache before the resource tool and again
after compilation. It stages the Windows executable and records the actual
Go build information and SHA-256 hashes before publishing local outputs:

- dist/ZapretManager.exe
- dist/ZapretManager.buildinfo.txt
- dist/SHA256SUMS

The executable is not signed by the build. Go sums and module-cache verification
are not a malware verdict or an Authenticode signature. A hash manifest must
itself be obtained through a trusted channel. Do not treat a matching hash
from the same untrusted mirror as publisher authentication.

For an approved release, use a clean reviewed commit, the declared Go toolchain,
record its build metadata, and sign the final EXE with a publisher-controlled
code-signing certificate (or trusted signing service). On a separately
authorized Windows signing environment use Microsoft SignTool with SHA-256,
an RFC 3161 timestamp from the certificate provider, and verify with
signtool verify /pa /v. Do not store private keys or certificate passwords
in this repository. Recreate hashes after signing:

    sh scripts/build-integrity.sh dist

Publish the signed binary, trusted checksums and build metadata together.
Signing is not an assurance of zero detections.

External runtime assets and self-updates require their own provenance,
trusted publisher signature or independently authenticated digest, and a
fail-closed verification policy before installation. This is separate
from the manager's build and has not been implemented here.

If an antivirus flags a release, retain the exact SHA-256, affected filename,
detection name, product/database version, download source, and build metadata.
Use the vendor's official review process after consent. Do not disable
protection, add exclusions as a release strategy, obfuscate, or change
binary flags to evade detection. No binaries are uploaded by these scripts.

## Windows release signing

On the publisher's signing machine, install Microsoft Windows SDK SignTool
and provision a trusted code-signing certificate with its private key.
Use the certificate provider's RFC 3161 timestamp service:

    .\scripts\sign-windows-release.ps1 -Executable .\dist\ZapretManager.exe -OutputDirectory C:\Releases\signed -Thumbprint <certificate-thumbprint> -TimestampUrl <provider-timestamp-url> -SignTool <full-path-to-signtool.exe>

The script signs a copy, verifies the signature and timestamp, and writes a
SHA-256 file for the signed copy. Add `-MachineStore` if the certificate is in
LocalMachine\\My. Publish only after reviewing the release and its provenance.
An Authenticode signature identifies the publisher and detects modifications.
Antivirus products can still flag signed files.

For a suspected Kaspersky false positive, record the detection name and exact
file hash, then request review through Kaspersky support or Kaspersky's file
analysis portal (https://opentip.kaspersky.com/). Review the portal's terms
before submitting a file. A new build has a different hash and may require
another review. Never distribute a private key with the release.
