# ASTRA Transport

Source snapshot for the private Windows release candidate, 2026-12-19. Source repository `github.com/NeiP4n/astra-transport`, branch `task/protocol-completion`, base `9515d9c` plus local strict-ECH changes. The transport files also match the working copy based on `05929a7`. UPSTREAM.sha256 records the exact input files before adapting imports.

Only the Go import prefix changed from `github.com/NeiP4n/astra-transport/` to `github.com/zapretmanager/zmwin/internal/astra/sdk/`. The parent application retains one go.mod. Do not copy the repository history, measurements, local configuration or credentials into the release. Review distribution rights before publishing the private library sources. No profile, ECH fallback or global traffic interception is selected by the Manager adapter.

To update, verify source hashes, repeat only the prefix substitution, bump `astra.Revision`, then run the checks in [the release notes](../../../docs/astra-release-1.3.21.md).
