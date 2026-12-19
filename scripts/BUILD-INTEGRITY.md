# Build integrity and release signing

build.sh verifies the Go module cache before the resource tool and again
after compilation. It stages the two Windows x64 executables and records the actual
Go build information and SHA-256 hashes before publishing local outputs:

- dist/ZapretManager.exe (release label: zapretmanager-desktop)
- dist/zmc.exe (release label: zapretmanager-cli)
- dist/ZapretManager.buildinfo.txt
- dist/zmc.buildinfo.txt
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

Publish both final assets and their trusted checksums/build metadata under the
same version tag (v + the built app version). The desktop embeds the SHA-256
of the exact published zmc.exe, not the executable itself. Do not replace or
re-sign zmc.exe after compiling the desktop. To prepare a signed release,
sign the CLI first and then invoke ZM_CLI_RELEASE_ASSET=/absolute/path/to/zmc.exe
sh build.sh. The script validates/stages that exact CLI without changing its
bytes; sign the resulting desktop, stage both final files together and rerun
the integrity script. Treat local builds without a corresponding published
CLI asset as offline artifacts, not proof the download is available.
Signing is not an assurance of zero detections.

External runtime assets and self-updates require their own provenance,
trusted publisher signature or independently authenticated digest, and a
fail-closed verification policy before installation. The zmc.exe release
asset is pinned by the exact digest embedded in Desktop.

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
