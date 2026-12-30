# Binary Releases

GitHub Releases are built and published automatically when a version tag matching `v*` is pushed (see [.github/workflows/release.yml](../.github/workflows/release.yml)).

## Release Assets

### CodeBridge V2 (macOS Desktop App & Daemon)

| Asset | Contents & Usage |
| --- | --- |
| `CodeBridge_vX.Y.Z_darwin_arm64.dmg` | Signed (and notarized when Apple notary secrets are configured) macOS `.dmg` installer containing `CodeBridge.app` + `/Applications` shortcut — published when `Developer ID Application` signing secrets are configured |
| `CodeBridge_vX.Y.Z_darwin_arm64_unsigned-dev.dmg` | Drag-to-Applications `.dmg` installer built automatically when no `Developer ID Application` signing secret is configured (includes `CodeBridge.app`, `/Applications` symlink, and `INSTALL-README.txt`). Works out of the box after approving Gatekeeper once on first launch (System Settings -> Privacy & Security -> "Open Anyway", or `xattr -dr com.apple.quarantine /Applications/CodeBridge.app`), supports installing the external LaunchAgent background service via same-user local IPC, and supports 1-click in-app updates without repeat Gatekeeper prompts. Users who build once with a free Apple Development certificate (`make deploy-macos`) also get 1-click local auto-resign in-app updates that preserve macOS TCC grants and strict Apple-anchored Team ID IPC |
| `CodeBridge_vX.Y.Z_darwin_arm64_unsigned-dev.zip` | Zipped copy of the macOS `CodeBridge.app` bundle used for fast SHA-256-verified in-app updates (direct swap for unsigned installs, or automatic local re-signing when a matching Apple certificate exists in Keychain) |
| `codebridged_vX.Y.Z_darwin_arm64.tar.gz` | Native CGO `codebridged` daemon binary for macOS Apple Silicon (for standalone/local `mcp-stdio` usage) |
| `codebridged_vX.Y.Z_darwin_amd64.tar.gz` | Native CGO `codebridged` daemon binary for macOS Intel |
| `codebridge-plugin-v2-source_vX.Y.Z.zip` | Checked-in V2 ChatGPT / Codex plugin skills and templates (bundle with `go run ./tools/pluginpack`) |
| `codebridge-gemini-skills_vX.Y.Z.zip` | Ready-to-upload Gemini Skills archive (`SKILL.md` + `references/*.md`) matching the release |

### CodeBridge V2 (Linux Headless Node & Web Management Console)

| Asset | Contents & Usage |
| --- | --- |
| `codebridged_vX.Y.Z_linux_amd64.tar.gz` | Static pure-Go (`CGO_ENABLED=0`) `codebridged` daemon with built-in Web Management Console + `install-linux-node.sh` systemd installer for Linux x86_64 |
| `codebridged_vX.Y.Z_linux_arm64.tar.gz` | Static pure-Go (`CGO_ENABLED=0`) `codebridged` daemon with built-in Web Management Console + `install-linux-node.sh` systemd installer for Linux ARM64 |

### CodeBridge V2 (Windows Desktop App, Daemon & Setup Installer)

| Asset | Contents & Usage |
| --- | --- |
| `CodeBridge_vX.Y.Z_windows_amd64_setup.exe` | Standard Windows 10/11 (x64) Setup Wizard (Inno Setup) installing `CodeBridge.exe` (native WebView2 desktop app), `codebridged.exe`, and V1 CLI tools (`codebridge-client.exe`, `codebridge-manager.exe`, `codebridge-doctor.exe`) with Start Menu / Desktop shortcuts, optional autostart, optional user `PATH` registration, and Add/Remove Programs uninstaller. Supports per-user install without admin privileges or system-wide install |
| `codebridged_vX.Y.Z_windows_amd64.zip` | Portable Windows x64 archive containing `CodeBridge.exe` and `codebridged.exe` (no installation required) |

### Gemini Web Auto-Allow Chrome Extension

| Asset | Contents & Usage |
| --- | --- |
| `codebridge-gemini-guardian_vX.Y.Z.zip` | Manifest V3 Gemini Web auto-allow Chrome extension archive (`gemini.google.com` confirmation guardian); load unpacked after unzipping or auto-deploy via `deploy/install-chrome-extension.sh` / `.ps1` |

### Cross-Platform CLI & Standalone Hub (`codebridge-hub` + Legacy V1)

Each archive contains `codebridge-hub`, `codebridge-client`, `codebridge-manager`, and `codebridge-doctor`:

| Platform | Asset |
| --- | --- |
| macOS Apple Silicon | `codebridge_vX.Y.Z_darwin_arm64.tar.gz` |
| macOS Intel | `codebridge_vX.Y.Z_darwin_amd64.tar.gz` |
| Linux x86_64 | `codebridge_vX.Y.Z_linux_amd64.tar.gz` |
| Linux arm64 | `codebridge_vX.Y.Z_linux_arm64.tar.gz` |
| Windows x86_64 | `codebridge_vX.Y.Z_windows_amd64.zip` |

A unified `SHA256SUMS` file is published alongside all archives and installers.

## Verify Checksums

On macOS/Linux:

```bash
sha256sum -c SHA256SUMS
# or on macOS for a single file:
shasum -a 256 <asset>
```

On Windows (PowerShell):

```powershell
Get-FileHash .\CodeBridge_vX.Y.Z_windows_amd64_setup.exe -Algorithm SHA256
```

## Optional GitHub Actions Secrets for Signed & Notarized macOS `.dmg`

To publish a Developer ID-signed and Apple-notarized `CodeBridge_vX.Y.Z_darwin_arm64.dmg` that opens directly on any Mac without Gatekeeper warnings, configure these repository secrets:

- `MACOS_CERT_P12_BASE64`: Base64-encoded `Developer ID Application` `.p12` certificate + private key
- `MACOS_CERT_PASSWORD`: Password for the `.p12` archive
- `MACOS_SIGN_IDENTITY`: Certificate SHA-1 hash or common name (`Developer ID Application: ...`)
- `MACOS_TEAM_ID` (optional): Expected 10-character Apple Team ID
- `APPLE_NOTARY_APPLE_ID`, `APPLE_NOTARY_TEAM_ID`, `APPLE_NOTARY_APP_PASSWORD` (optional): Enables automatic `xcrun notarytool submit --wait` and `xcrun stapler staple`

When these secrets are not set, the release workflow still builds and verifies the full macOS app bundle and publishes an explicitly marked `unsigned-dev.dmg` + `.zip` alongside native `codebridged` binaries, the Windows `.exe` setup installer, and V1 cross-platform archives.

## Creating a Release

After verifying `make ci` and `swift test --package-path desktop/macos` pass:

```bash
git tag -a v0.5.5 -m "CodeBridge v0.5.5"
git push origin v0.5.5
```
