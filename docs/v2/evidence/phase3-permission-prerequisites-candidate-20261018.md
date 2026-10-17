# CodeBridge permissions and scoped-grant candidate — 2026-10-18

Status: **source candidate validated on Linux for Go behavior and compile; macOS signed build/runtime validation remains owner-gated because this delegated workstation is Linux. Production was not changed.**

## Production facts retained

- Installed production source/build recorded by the prior Mac release: `80f01e8124d88e7f9383d5a49c5bae00403c6fde`.
- App is running `--runtime-only`; this mode deliberately constructs no `ComputerEngine`, input tap, or `HostStateReporter` and advertises no Computer host.
- Last signed production read reported daemon TCC Screen Recording/Accessibility/Input Monitoring all false, guard safe, host reporting false, no Computer/browser/provider session, pending approval, or live grant.
- The signed app already calls `UNUserNotificationCenter.requestAuthorization(options: [.alert, .sound])` from **Approvals → Enable Approval Notifications…**. It can trigger the OS authorization dialog directly while status is `notDetermined`; startup does not prompt. Existing denial requires System Settings.
- C-widget remains **BLOCKED**. This work did not represent it as available or use another privilege channel.

## Defects fixed in this candidate

1. **Observe-only TCC was incorrectly coupled to input privileges.** Both Swift report validation and the durable Go projection rejected an active controller-none session unless Screen Recording, Accessibility, and Input Monitoring were all granted. The candidate now requires:
   - controller-none active observation: available console + Screen Recording;
   - any input controller: Screen Recording + Accessibility + Input Monitoring.
   The capture path remains ScreenCaptureKit-only. The input preemption tap is now created lazily only when an input-capable session opens and is released when the last such session closes; observe-only startup never creates it. Action injection remains behind `computer.input`, the tap, a fresh cited frame, controller ownership, lease, and per-event validation.
2. **Reusable approval-issued Session grants were missing from approval management.** `approval_status` listed/revoked only Once grants even though native Runtime Only could issue Session grants. The candidate lists live approval-bound Once/Session grants and permits exact `(grant_id, approval_id)` revocation. Once expiry/consumption semantics and bounded terminal history remain unchanged. Durable Project/Always browser grants remain on the existing separately paged exact Browse Grants manager. Revocation prevents future admissions; it does not claim to undo consumed or running work.
3. Operator guidance now separates Notifications, Screen Recording, Accessibility/Input Monitoring, Files, browser policy, Keychain, and unrelated host permissions.

## Verification performed here

- Temporary official Go `1.26.9` Linux arm64 toolchain under `/tmp`; no global toolchain change.
- Focused regressions: `TestApprovalReusableGrantStatusAndExactRevoke`, `TestApprovalManagementRevokesSessionGrant`, and `TestComputerStateRejectsUnsafeHostPosture` PASS.
- Stress: affected Runtime tests above, 10 iterations, PASS.
- `go test ./internal/runtime -count=1` PASS.
- Focused daemon source behavior PASS.
- `go test ./... -run '^$'`: all 22 Go packages compile; 14 packages have no tests.
- `git diff --check`: PASS.
- A broad daemon suite on Linux is not a product failure signal: Darwin peer credentials/signing are unavailable and local MCP test ingress resolves unauthorized in this container. Its failures were platform-bound Host IPC/MCP tests; focused platform-independent changed paths passed.

## Mac-only verification still required before release

Use a signed candidate with identifier `com.codebridge.app`, Team `HXAV5ALQQG`, hardened runtime, secure timestamp, and the external daemon byte-identical to its bundle payload. In an isolated store/socket:

1. Run Swift tests, especially notification monitor/menu, approval management/menu, and Computer state validation.
2. Launch the signed app in normal mode with no input request. Confirm Host IPC reporting is live and passive state is Screen Recording granted (after human consent), Accessibility denied, Input Monitoring denied.
3. Open an `input=false` ComputerSession and capture one real still frame. Confirm controller stays `none`, no event tap is created, no CGEvent is posted, pixels are not persisted, then stop the session and verify engine/store cleanup.
4. Create an isolated Session-scoped `computer.observe` grant; confirm it appears in Runtime Only and exact revoke makes subsequent admission fail closed.
5. Query notification settings. If authorization is `notDetermined`, the user chooses the existing menu action once and decides the OS dialog. Then generate one legitimate isolated pending approval and confirm a banner; do not manufacture a production capability request.

## Consolidated human consent

One pass on the Mac, exact app name **CodeBridge**:

1. In the CodeBridge menu open **Approvals → Enable Approval Notifications…** and choose **Allow** in the macOS notification dialog. If no dialog appears and status says denied, enable **CodeBridge** in **System Settings → Notifications**.
2. Quit Runtime Only and launch the same installed signed **CodeBridge** app in normal mode. Run the explicit Screen Recording request, then enable **CodeBridge** in **System Settings → Privacy & Security → Screen & System Audio Recording** and restart CodeBridge if macOS asks.
3. Leave **Accessibility** and **Input Monitoring** off for read-only viewing. Do not enable Files and Folders, Keychain, Docker, browser-wide policy, or other permissions unless a separate exact feature request later needs them.

After those two consents, actual read-only CodeBridge screen observation is possible with `computer_start(input=false)` and `computer_observe`, provided the production app is switched from Runtime Only to normal host mode and this candidate is signed, isolated-smoked, reviewed, and separately approved for production installation.
