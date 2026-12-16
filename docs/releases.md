# Binary Releases

GitHub Releases are built and published automatically when a version tag matching `v*` is pushed (see [.github/workflows/release.yml](../.github/workflows/release.yml)).

## Release Assets

### CodeBridge V2 (macOS Native Host)

| Asset | Contents & Usage |
| --- | --- |
| `CodeBridge_vX.Y.Z_darwin_arm64.dmg` | Signed (and notarized when Apple notary secrets are configured) macOS desktop app (`CodeBridge.app`) with embedded `codebridged` payload — published when `Developer ID Application` signing secrets are configured |
| `CodeBridge_vX.Y.Z_darwin_arm64_unsigned-dev.zip` | Unsigned development bundle built automatically when no `Developer ID Application` signing secret is configured. **Not valid for macOS TCC / LaunchAgent verification**; for a real signed local install without a paid Apple Developer account, build locally with a free Apple Development certificate as documented in [README.md](../README.md) |
| `codebridged_vX.Y.Z_darwin_arm64.tar.gz` | Native CGO `codebridged` daemon binary for macOS Apple Silicon (for standalone/local `mcp-stdio` usage) |
| `codebridged_vX.Y.Z_darwin_amd64.tar.gz` | Native CGO `codebridged` daemon binary for macOS Intel |
| `codebridge-plugin-v2-source_vX.Y.Z.zip` | Checked-in V2 ChatGPT / Codex plugin skills and templates (bundle with `go run ./tools/pluginpack`) |

### Legacy V1 (Cross-Platform Self-Hosted Manager + Client)

Each V1 archive contains `codebridge-client`, `codebridge-manager`, and `codebridge-doctor`:

| Platform | Asset |
| --- | --- |
| macOS Apple Silicon | `codebridge_vX.Y.Z_darwin_arm64.tar.gz` |
| macOS Intel | `codebridge_vX.Y.Z_darwin_amd64.tar.gz` |
| Linux x86_64 | `codebridge_vX.Y.Z_linux_amd64.tar.gz` |
| Linux arm64 | `codebridge_vX.Y.Z_linux_arm64.tar.gz` |
| Windows x86_64 | `codebridge_vX.Y.Z_windows_amd64.zip` |

A unified `SHA256SUMS` file is published alongside all archives.

## Verify Checksums

On macOS/Linux:

```bash
sha256sum -c SHA256SUMS
# or on macOS for a single file:
shasum -a 256 <asset>
```

## Optional GitHub Actions Secrets for Signed & Notarized `.dmg`

To publish a Developer ID-signed and Apple-notarized `CodeBridge_vX.Y.Z_darwin_arm64.dmg` that opens directly on any Mac without Gatekeeper warnings, configure these repository secrets:

- `MACOS_CERT_P12_BASE64`: Base64-encoded `Developer ID Application` `.p12` certificate + private key
- `MACOS_CERT_PASSWORD`: Password for the `.p12` archive
- `MACOS_SIGN_IDENTITY`: Certificate SHA-1 hash or common name (`Developer ID Application: ...`)
- `MACOS_TEAM_ID` (optional): Expected 10-character Apple Team ID
- `APPLE_NOTARY_APPLE_ID`, `APPLE_NOTARY_TEAM_ID`, `APPLE_NOTARY_APP_PASSWORD` (optional): Enables automatic `xcrun notarytool submit --wait` and `xcrun stapler staple`

When these secrets are not set, the release workflow still builds and verifies the full macOS app bundle and publishes an explicitly marked `unsigned-dev` zip plus native `codebridged` binaries and V1 cross-platform archives.

## Creating a Release

After verifying `make ci` and `swift test --package-path desktop/macos` pass:

```bash
git tag -a v0.2.0 -m "CodeBridge v0.2.0"
git push origin v0.2.0
```
