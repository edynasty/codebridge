# CodeBridge ChatGPT Plugin Maintenance

## Authority and package boundaries

**The source directories are the maintenance authority, generated packages are reproducible delivery artifacts, and online release records are the authority for publication state.** A local ZIP, successful upload request, or local `tools/list` is not proof that a release is online or usable from a ChatGPT client.

| Generation | Source directory | Plugin name | Registered app ID | Source version | Skills |
|---|---|---|---|---:|---:|
| V1 | `deploy/agent-plugin/` | `dev-6ab63d167fbc819180d2386919fa3370` | `asdk_app_6ab63d167fbc819180d2386919fa3370` | `1.0.5` | 3 |
| V2 | `deploy/agent-plugin-v2/` | `dev-6acecc3b5d488191912cbdf8414eacf2` | `asdk_app_6acecc3b5d488191912cbdf8414eacf2` | `1.0.12` | 6 |

V1 contains only `codebridge-ops`, `codebridge-write`, and `codebridge-subagent`, which describe the Manager/Client workspace contract. V2 contains only the six Skills below, which describe the unified native daemon contract. Never copy Skills, plugin IDs, app IDs, onboarding pointers, or release numbers between generations.

The authenticated V2 online release before this maintenance was `pluginrel_6ad9e97c15f88191961f78f160979f5d`, version `1.0.9`, for plugin `plugin_asdk_app_6acecc3b5d488191912cbdf8414eacf2`. Release `1.0.12` is current, guarded Plugin Creator update verified (`pluginrel_6adc21c339a08191a77a639bfb686f91`); fresh-client UI acceptance remains OPEN.

## V2 Skills

| Skill | Source | Responsibility | Maintenance requirement |
|---|---|---|---|
| `codebridge-setup` | `deploy/agent-plugin-v2/skills/codebridge-setup/SKILL.md` | Health, project discovery, initialization | Remains the onboarding Skill in both manifests; do not infer connection success from discovery alone |
| `codebridge-projects` | `deploy/agent-plugin-v2/skills/codebridge-projects/SKILL.md` | Project registration and owned Sessions | Preserve exact IDs; removal unregisters and archives but never deletes files |
| `codebridge-code` | `deploy/agent-plugin-v2/skills/codebridge-code/SKILL.md` | Native file operations, shell, builds and tests | Use current native tool fields; protect existing work and approval boundaries |
| `codebridge-agent` | `deploy/agent-plugin-v2/skills/codebridge-agent/SKILL.md` | Durable Runs, continuation, status, result, cancellation | Keep required `agent_start` policy fields and avoid busy polling or duplicate Runs |
| `codebridge-browser` | `deploy/agent-plugin-v2/skills/codebridge-browser/SKILL.md` | Managed browser lifecycle and authorized actions | Preserve session/page/observation identity and credential isolation |
| `codebridge-desktop` | `deploy/agent-plugin-v2/skills/codebridge-desktop/SKILL.md` | Displays, Computer sessions, input and live preview | Distinguish widget bootstrap, decoded video, preview stream and ComputerSession state |

Each Skill requires `SKILL.md` frontmatter and `agents/openai.yaml` interface metadata. The source is maintained directly in the V2 directory; it is not copied from a ZIP. Before changing a workflow, obtain a real `tools/list`, compare tool names and required input fields, then update the Skill, verifier and regression tests together. UI-only tools such as `preview_handoff`, `preview_signal`, `preview_status`, `preview_stop`, `approval_decide`, `approvals_pending`, and `events_wait` are protected app callbacks, not model-call instructions.

## Manifest and client policy

- Root `plugin.json` is the portable manifest; `.codex-plugin/plugin.json` is the compatibility manifest.
- Root `mcp.json` uses `streamable-http`; `.mcp.json` uses Codex `http`. They are different formats and must not be normalized into one value.
- `.app.json` binds the existing registered app. `tools/pluginpack` replaces only its `id` and preserves policy fields such as `required: false`.
- Both V2 manifests point onboarding to `./skills/codebridge-setup/SKILL.md`.
- V2 uses remote HTTPS MCP at `https://cb.edynasty.asia/mcp`. It must not set `requires_local_executor: true`; that flag is for local execution and would incorrectly make the entire plugin desktop-only.
- The connected Mac is the execution host. Web, desktop and mobile can call remote MCP when the installed plugin and account support it. Live preview rendering, Computer UI controls, media negotiation and local macOS TCC remain capability-specific conditions.
- A client that cannot render or control a live preview does not make health, projects, files, Agent or managed Browser desktop-only.

## Build and validate the V2 candidate

Run from the repository root. This is the only formal V2 build command:

```bash
make plugin-v2 \
  MCP_URL=https://cb.edynasty.asia/mcp \
  APP_ID=asdk_app_6acecc3b5d488191912cbdf8414eacf2 \
  PLUGIN_V2_OUT=dist/codebridge-plugin-v2-1.0.12.zip
```

The target passes `--package-dir deploy/agent-plugin-v2` explicitly and rejects the V1 app ID. Validate the actual ZIP, not only the source directory:

```bash
make verify-plugin-v2 \
  PLUGIN_V2_OUT=dist/codebridge-plugin-v2-1.0.12.zip
/usr/bin/unzip -t dist/codebridge-plugin-v2-1.0.12.zip
/usr/bin/unzip -Z1 dist/codebridge-plugin-v2-1.0.12.zip
/usr/bin/shasum -a 256 dist/codebridge-plugin-v2-1.0.12.zip
go test ./...
go vet ./...
go build ./...
```

`verify-plugin-v2` runs packer tests and extracts the ZIP into a temporary directory before checking JSON, identity, app policy, onboarding, the exact six-Skill set, interface metadata, version and transport values. With `CODEBRIDGE_AS_ADMIN_PASSWORD` supplied explicitly, the verifier additionally performs OAuth, MCP initialize and remote `tools/list`. Never save that password in the repository, shell history, ZIP or report.

## Update the existing ChatGPT plugin

1. Confirm the current online plugin ID, release ID and version in the authenticated plugin management surface. Stop if they differ from the release record above.
2. Build and validate the exact candidate ZIP. Record path, byte size and SHA-256.
3. Update plugin `plugin_asdk_app_6acecc3b5d488191912cbdf8414eacf2` using the observed current release ID as the concurrency guard. Do not create a plugin, connector, tunnel or app identity.
4. Confirm the update response keeps the plugin ID and reports `1.0.10`.
5. List the plugin's releases and files. Verify the new release is current and contains both manifests, `.app.json`, both MCP files, assets, verifier, and exactly six V2 Skills with metadata.
6. Refresh changed MCP metadata through the existing connection when the installation type requires it. Start a new conversation; old conversations do not prove refreshed metadata.
7. Record the new release ID, publication timestamp, artifact SHA-256 and actual client results here. Until steps 4–7 pass, report the candidate as local or uploaded—not published.

## Acceptance matrix

| Surface | Remote MCP and non-UI workflows | Live preview / Computer UI | Required publication evidence |
|---|---|---|---|
| ChatGPT web | Test setup, project discovery, one read-only file task, one durable Run status flow and one managed Browser observation | Verify widget mount, ICE connection and decoded frames separately; verify controls only when authorized | New conversation using listed `1.0.10` release; recorded tool/result evidence |
| ChatGPT desktop | Repeat remote MCP workflows; do not require a local plugin executor | Verify actual preview rendering and supported controls; macOS TCC applies on execution host, not client | Installed `1.0.8` plus real result/UI evidence |
| ChatGPT mobile | Repeat a remote read-only workflow to prove remote access | Verify preview/handoff only if the mobile host exposes the widget; record exact unsupported behavior otherwise | Installed `1.0.8` plus real mobile result/UI evidence |

Manifest and ZIP checks establish configuration compatibility only. They do not prove any of these client rows. A successful `preview_view` MCP result proves widget bootstrap, not media connection or decoded video.

## Rollback

1. Identify the last known-good online V2 release from the platform release list; do not infer it from a local filename.
2. Re-select or re-upload that exact historical package through the existing plugin identity, following the platform's supported release operation and concurrency guard.
3. Refresh the existing MCP connection if metadata changed and start a new conversation.
4. Re-run the relevant row of the acceptance matrix and record the resulting active release ID.

Never delete historical release records, V1 source, credentials, connectors or tunnels as part of rollback. A daemon rollback and plugin release rollback are separate operations.

## Failure diagnosis

| Symptom | Check |
|---|---|
| Upload name mismatch | Compare both manifest names and `.app.json` key with the online plugin ID; confirm the V2 target was used |
| V1 Skills in a V2 ZIP | Confirm `make plugin-v2` and exact six-Skill ZIP list; never use an implicit packer directory |
| App policy disappeared | Inspect packaged `.app.json`; `required: false` must survive regeneration |
| Plugin visible, tools absent | Check public endpoint/auth, app mapping, installed release, metadata refresh and a new conversation—in that order |
| Old tools or schemas | Confirm deployed daemon version, perform the supported connection refresh, then use a new conversation |
| Skill absent | Check both `SKILL.md` and `agents/openai.yaml`, onboarding pointer, ZIP contents and platform release files |
| Entire plugin marked desktop-only | Remove only erroneous `requires_local_executor`; do not claim preview support that the client did not demonstrate |
| Preview opens but no video | Separate widget mount, SDP/ICE, decoded frames, nonce ownership and host permissions; do not weaken nonce or TCC protections |
| Computer action refused | Check input-authorized session, fresh frame, approval, controller epoch, TCC and human takeover state |
| Online status uncertain | Treat platform release listing as unresolved; local ZIP metadata is not a substitute |

## Release record

- Candidate: `1.0.10`
- Formal local artifact: `dist/codebridge-plugin-v2-1.0.12.zip`
- Previous observed online release: `pluginrel_6ad9e97c15f88191961f78f160979f5d` (`1.0.9`)
- Plugin ID: `plugin_asdk_app_6acecc3b5d488191912cbdf8414eacf2`
- Online release: `pluginrel_6adc0dfd23fc8191bb1dad8e68ec53bc`, `1.0.10`, Plugin Creator guarded update success, verified via authenticated `get_plugin_files`; new ChatGPT client Skill loading/Manage button appearance not verified.

## Session continuation / background execution (2026-10-24)

- CodeBridge continuation: `project_list` → `session_list` → `runs_list` and `agent_start` with exact `continues_run_id`; Run continuity is new Run on the same ProviderSession.
- Native OMP continuation: locate the verified OMP UUID from `~/.omp/agent/sessions`, then `omp --resume <UUID> -p "<incremental task>"`. Do not pass `ses_...`/`run_...` as an OMP UUID. Plain `omp -p` creates a separate conversation.
- Detached OMP: one-shot `launchd` job with `KeepAlive=false`; check existing process/session/result before retrying; single writer per worktree; verify terminal state, don't infer completion from launch.
- Existing CodeBridge deployment evidence, backups, permissions and rollback guarantees must be preserved. Do not bypass `daemon_tcc_unsafe` or touch TCC data directly.

## Why the ChatGPT 'Manage' control may not appear

The original `1.0.9` online plugin is an editable **private USER-scope App-backed plugin** (authenticated Plugin Creator metadata); the local `1.0.8` ZIP was older and did not prove installed state. The generic 'Manage' button is **ChatGPT client UI**, not an MCP tool, Skill, or manifest setting. Its display can depend on whether the user is viewing the Installed entry, Personal → Created by me, an App's connected-account settings, and web versus mobile feature support.

Check ChatGPT **Plugins → Installed → CodeBridge** and **Personal → Created by me**, or **Settings → Plugins → CodeBridge** (legacy UI may say Apps). If the expected control is absent on one client, compare on the web with the same account and workspace. The Creator API can still read/update this owned plugin even when the client entry point differs. Do not invent a `manageButton` manifest field or change app ownership to force UI.

For release actions: retain the exact plugin ID, app binding and transport; use the platform's guarded update against the observed online release, verify the returned new release, and separately validate client-side Manage UI (not accessible solely from archive data).

## 1.0.10 actual release and local source reconciliation

- Confirmed source version before update: private USER plugin `plugin_asdk_app_6acecc3b5d488191912cbdf8414eacf2`, online version `1.0.9`, release `pluginrel_6ad9e97c15f88191961f78f160979f5d`.
- Updated existing plugin using an overlay archive with unchanged online presentation, app binding, and MCP transports; new version `1.0.10`, release `pluginrel_6adc0dfd23fc8191bb1dad8e68ec53bc`. Confirmed both manifests, six Skills, OMP continuation section and README from the authenticated file list. No new plugin or app was created.
- Exact platform release overlay artifact SHA-256: `daf952cf0b84625fc4860bdbd4896e7fbfb4ec50705d8612d957b034c6047f49`. The overlay intentionally preserves omitted files from the previous release. Original presentational fields are managed by the app-backed plugin; a local full-package ZIP is not byte-identical to the platform's incremental release.
- Local V2 source/full-package candidate version `1.0.10`: `dist/codebridge-plugin-v2-1.0.11.zip`, SHA-256 `d674c0308273115fad1effff2454b5c6bb9b3a8d9ed3d6e6c0630d416dd2b14a`; build, static verifier 20 PASS/0 FAIL, ZIP integrity PASS. Live OAuth/MCP verification not attempted because no administrator credential was supplied.
- Existing `deploy/agent-plugin-v2/plugin.json` description and `.app.json` optional binding (`required:false`) differ from the older online App-backed presentation/binding that the guarded patch preserved. A future full replacement requires explicit identity/presentation/binding compatibility checks; do not presume local ZIP can be blindly uploaded over online source.
- The account's ChatGPT UI alone determines whether a Manage button is displayed; a release update does not force the UI to show it. Review in web Plugins > Personal > Created by me or Installed, and in Settings > Plugins. Verify same account/workspace, connected app entry, and client version before escalating a platform/UI issue.

## 1.0.11 native OMP second-path completion

- The direct CLI path is now a full operational runbook in `skills/codebridge-agent/SKILL.md`, not merely a mention of `--resume`: validate native session `cwd` and full UUID, exact worktree, prior terminal state, correct `--resume` semantics, operator-granted approval policy, detached one-shot launchd with single-flight, and terminal evidence.
- This path remains separate from CodeBridge-owned `continues_run_id`. A new native OMP-specific MCP tool is NOT claimed. No TCC/security/approval bypass and no extra background job was launched as part of plugin documentation.
- Local package target: `dist/codebridge-plugin-v2-1.0.11.zip`. Published release status must be verified separately; older documentation for 1.0.10 describes the previous successfully published release.

## 1.0.11 publication verification (2026-10-24)

- Published in the SAME private V2 plugin identity: `plugin_asdk_app_6acecc3b5d488191912cbdf8414eacf2`.
- Current authenticated online release: `pluginrel_6adc13215118819191d3b9fa20328869`, version `1.0.11`.
- Overlay SHA-256 `e769b842315b454a4217a8226113690869a0ec948dbab3d0bd590d82167a0838` (changed plugin manifests, CodeBridge Agent Skill, README; all other existing online files preserved).
- Verified using Plugin Creator `get_plugin_files`: online has 20 files; both manifests report 1.0.11; the Agent Skill contains the complete native OMP runbook and detached single-flight guidance; other V2 Skills retained.
- Local V2 package SHA-256 `c3667d7f779f57675cba77b1616bf43de7467bc38cab480529a0e09168a7f370`, 20 static checks pass. The local full package differs from the platform's incremental overlay and must not blindly replace it.
- No new MCP tool, UI management control, or direct CodeBridge-managed OMP Run is claimed. Actual native OMP resume remains an authorized use of existing `bash`. No background job started for this documentation-only change.

## 1.0.12 online publication record (2026-10-24)

- Existing private CodeBridge V2 plugin identity preserved: plugin_asdk_app_6acecc3b5d488191912cbdf8414eacf2.
- Previous online release: 1.0.11 / pluginrel_6adc13215118819191d3b9fa20328869.
- New confirmed online release: 1.0.12 / pluginrel_6adc21c339a08191a77a639bfb686f91.
- Actual uploaded delta ZIP: codebridge-plugin-v2-1.0.12-omp-rule.zip; SHA-256 409a8a4366a7edf13255f02464b6479e9eba3919f85ca06065f03bfef4871e74. The overlay updates both manifest versions and the CodeBridge Agent Skill; all other installed assets and App-backed configuration are preserved.
- The published Agent Skill exactly matches the local source, SHA-256 55d2c29980fa60c3411538a47b0331b29bfb8857d8b0175ec77322f5d80d4686.
- OMP may be started, resumed, restored, retried, or scheduled only when explicitly requested by the user in the current ChatGPT conversation. Requests for prompts, model suggestions, code reviews, reports, or generic work do not authorize OMP.
- Plugin Creator readback verified active 1.0.12, six V2 Skills, original App binding, and original onboarding. No OMP was invoked; Web/Desktop/Mobile runtime UI acceptance remains unverified.
- The local complete source package still differs in presentation text and optional App binding from the platform-owned App-backed configuration. Always use a guarded incremental update for this plugin, not an unreviewed full package replacement.
- Reproducible local full V2 package: dist/codebridge-plugin-v2-1.0.12.zip, SHA-256 2624b3eb183a0c75d9b06650c8c6557b5c84277f299eb7becdf206109a232308. Local tools/pluginpack Go tests PASS; V2 package verifier 20 PASS / 0 FAIL, ZIP integrity PASS. Live MCP credentials/client UI checks not part of that static verification.
