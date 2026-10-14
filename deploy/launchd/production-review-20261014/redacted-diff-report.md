# Production plist review — 2026-10-14

## Scope and status

Read-only production inspection; these are review materials, NOT installed LaunchAgents. No production start/stop, credential read, token body/hash, TCC/Keychain change or global configuration mutation was performed. Candidate binary validation and plutil lint are reserved to the main agent. Standard-directory duplicate-label audit is **BLOCKED for one unreadable unrelated LaunchDaemon**; do not call it globally passed.

## Inputs and path posture

Production inputs:

- `/Users/tangxingpeng/Library/LaunchAgents/com.codebridge.daemon.plist`: mode `0644`, uid `501`, gid `20`.

- `/Users/tangxingpeng/Library/LaunchAgents/io.github.edynasty.codebridged.native-files.plist`: mode `0600`, uid `501`, gid `20`.

- `/Users/tangxingpeng/Library/Application Support/CodeBridgeNativeFiles/tunnel-client.yaml`: mode `0600`, uid `501`, gid `20`.

Main runtime.db mode 0600 and run directory 0700, uid 501/gid 20; neither is a symlink. Main executable and existing vendor tunnel executable are regular paths with mode 0755, uid 501/gid 20. Both configured credential refs exist as regular files, mode 0600, uid 501/gid 20; contents were not read. Native YAML was inspected in memory only: config_version=1, structural keys config_version/control_plane/http_proxy, effective configured proxy `http://127.0.0.1:7897`. This corroborates the operator route; it is not a fresh network/availability verification. No YAML or credentials are copied.

## Candidate purpose

Both candidates retain `com.codebridge.daemon`, formal installed executable path, main App identity, main data/store/run identity and existing operator diagnostics. They are alternatives, not concurrent jobs. Release validation runs the new external binary in `desktop/macos/build/production-release-290d595-20261014/`, NOT the installed daemon.

- A-exit: main unified daemon with `-tunnel=false`; existing Native Files process, identity, files grant, paths and Tunnel remain untouched. No Native Files data/store is adopted. Main ingress/socket/bearer still exists: disabling Tunnel does not disable local ingress or erase/grant file authority.
- B: main daemon `-tunnel=true`, takes the existing Native Files Tunnel ID and credential *reference*, existing vendor binary and operator config-file proxy route. Uses main MCP/health sockets, not Native Files sockets. B itself does not authorize Files or copy Native Files grants/store; operator authorization and successful Files acceptance must be separately evidenced. No new Tunnel or credential is created. Before B is ever bootstrapped, persistently remove old Native Files plist from autoload directory, prove old service AND Tunnel child absent, preserve bytes/mode/owner/start path/override absent|false|true. bootout alone is insufficient; rollback restores original state without inventing overrides. This report does not execute that window.

## Main production plist: every field compared

| Field | Production | A-exit | B |
|---|---|---|---|

| `KeepAlive` | `{"SuccessfulExit": false}` | unchanged | unchanged |

| `Label` | `"com.codebridge.daemon"` | unchanged | unchanged |

| `RunAtLoad` | `true` | unchanged | unchanged |

| `StandardErrorPath` | `"/Users/tangxingpeng/Library/Application Support/CodeBridge/logs/daemon.stderr.log"` | unchanged | unchanged |

| `StandardOutPath` | `"/Users/tangxingpeng/Library/Application Support/CodeBridge/logs/daemon.stdout.log"` | unchanged | unchanged |

| `ThrottleInterval` | `5` | unchanged | unchanged |

| `ProgramArguments` | installed codebridged, `run`, proxy extra argument | explicit main paths + `-tunnel=false`; original proxy extra argument retained | same paths + `-tunnel=true`; original proxy retained |
| `EnvironmentVariables` | see per-key table | all original entries retained | only existing Tunnel ID/key refs changed; config-file ref added |

| Environment key | Production / A-exit | B |
|---|---|---|

| `CODEBRIDGE_APP_BUNDLE_ID` | `com.codebridge.app` | unchanged |

| `CODEBRIDGE_APP_TEAM_ID` | `HXAV5ALQQG` | unchanged |

| `CODEBRIDGE_PHASE0_DEBUG` | `1` | unchanged |

| `CODEBRIDGE_PHASE0_PROBE` | `/Users/tangxingpeng/Library/Application Support/CodeBridge/bin/codebridge-probe` | unchanged |

| `CODEBRIDGE_TUNNEL_BINARY` | `/Users/tangxingpeng/Library/Application Support/CodeBridge/vendor/tunnel-client/tunnel-client` | unchanged |

| `CODEBRIDGE_TUNNEL_CONTROL_PLANE_API_KEY_FILE` | `/Users/tangxingpeng/Library/Application Support/CodeBridge/secrets/tunnel-control-plane-api-key` | `/Users/tangxingpeng/Library/Application Support/CodeBridgeNativeFiles/credentials/api-key` |

| `CODEBRIDGE_TUNNEL_CONTROL_PLANE_TUNNEL_ID` | `tunnel_6ac25525d0b08191b04a2cb39362ee9b` | `tunnel_6ace4001a774819190343c58e84f70c0` |

| `CODEBRIDGE_TUNNEL_TOKEN_ENV` | `CODEBRIDGE_TUNNEL_TOKEN` | unchanged |

| `CODEBRIDGE_TUNNEL_TOKEN_FILE` | `/Users/tangxingpeng/Library/Application Support/CodeBridge/run/tunnel-token` | unchanged |

| `TUNNEL_CLIENT_CONFIG` | absent | `/Users/tangxingpeng/Library/Application Support/CodeBridgeNativeFiles/tunnel-client.yaml` (existing Native Files operator file; child inherits) |


### A-exit exact ProgramArguments

```json
[
  "/Users/tangxingpeng/Library/Application Support/CodeBridge/bin/codebridged",
  "run",
  "-data-dir",
  "/Users/tangxingpeng/Library/Application Support/CodeBridge",
  "-run-dir",
  "/Users/tangxingpeng/Library/Application Support/CodeBridge/run",
  "-runtime-db",
  "/Users/tangxingpeng/Library/Application Support/CodeBridge/runtime.db",
  "-mcp-socket",
  "/Users/tangxingpeng/Library/Application Support/CodeBridge/run/mcp.sock",
  "-host-socket",
  "/Users/tangxingpeng/Library/Application Support/CodeBridge/run/hostipc.sock",
  "-tunnel-health-socket",
  "/Users/tangxingpeng/Library/Application Support/CodeBridge/run/tunnel-health.sock",
  "-tunnel-token-file",
  "/Users/tangxingpeng/Library/Application Support/CodeBridge/run/tunnel-token",
  "-tunnel=false",
  "-tunnel-extra-arg=--control-plane.http-proxy=http://127.0.0.1:7897"
]
```


### B exact ProgramArguments

```json
[
  "/Users/tangxingpeng/Library/Application Support/CodeBridge/bin/codebridged",
  "run",
  "-data-dir",
  "/Users/tangxingpeng/Library/Application Support/CodeBridge",
  "-run-dir",
  "/Users/tangxingpeng/Library/Application Support/CodeBridge/run",
  "-runtime-db",
  "/Users/tangxingpeng/Library/Application Support/CodeBridge/runtime.db",
  "-mcp-socket",
  "/Users/tangxingpeng/Library/Application Support/CodeBridge/run/mcp.sock",
  "-host-socket",
  "/Users/tangxingpeng/Library/Application Support/CodeBridge/run/hostipc.sock",
  "-tunnel-health-socket",
  "/Users/tangxingpeng/Library/Application Support/CodeBridge/run/tunnel-health.sock",
  "-tunnel-token-file",
  "/Users/tangxingpeng/Library/Application Support/CodeBridge/run/tunnel-token",
  "-tunnel=true",
  "-tunnel-extra-arg=--control-plane.http-proxy=http://127.0.0.1:7897"
]
```

## Native Files production plist: every field compared

Native plist remains byte-for-byte untouched by preparation. B is a main-label candidate, not a replacement Native Files-label job.

| Field | Production | A-exit relationship | B relationship |
|---|---|---|---|

| `KeepAlive` | `{"SuccessfulExit": false}` | Native job unchanged | not copied; main candidate retains original main field |

| `Label` | `"io.github.edynasty.codebridged.native-files"` | Native job unchanged | not copied; main candidate retains original main field |

| `ProcessType` | `"Interactive"` | Native job unchanged | not copied; absent in main candidate |

| `RunAtLoad` | `true` | Native job unchanged | not copied; main candidate retains original main field |

| `StandardErrorPath` | `"/Users/tangxingpeng/Library/Application Support/CodeBridgeNativeFiles/logs/stderr.log"` | Native job unchanged | not copied; main candidate retains original main field |

| `StandardOutPath` | `"/Users/tangxingpeng/Library/Application Support/CodeBridgeNativeFiles/logs/stdout.log"` | Native job unchanged | not copied; main candidate retains original main field |

| `ThrottleInterval` | `10` | Native job unchanged | not copied; main candidate retains original main field |

| `EnvironmentVariables` | absent | unchanged | main env used; relevant config-file ref carried over |
| `ProgramArguments` | per-index table below | entire Native argv untouched | only Tunnel ID/key/binary/config refs adopted; not files-only/data/run/store/socket/log |

| Native argv index | Production value | B disposition |
|---|---|---|

| 0 | `/usr/bin/env` | not copied; main run contract and main paths retained |

| 1 | `-i` | not copied; main run contract and main paths retained |

| 2 | `HOME=/Users/tangxingpeng` | Native env-isolation wrapper not copied; offline validator supplies minimal HOME/PATH/TMPDIR |

| 3 | `PATH=/usr/bin:/bin:/usr/sbin:/sbin` | Native env-isolation wrapper not copied; offline validator supplies minimal HOME/PATH/TMPDIR |

| 4 | `TMPDIR=/var/folders/cq/047kqj3x70bg9s6c6vpv4wxh0000gn/T` | Native env-isolation wrapper not copied; offline validator supplies minimal HOME/PATH/TMPDIR |

| 5 | `TUNNEL_CLIENT_CONFIG=/Users/tangxingpeng/Library/Application Support/CodeBridgeNativeFiles/tunnel-client.yaml` | copied as EnvironmentVariables.TUNNEL_CLIENT_CONFIG |

| 6 | `/Users/tangxingpeng/Library/Application Support/CodeBridgeNativeFiles/bin/codebridged-native-files` | not copied; main run contract and main paths retained |

| 7 | `files-only` | not copied; main run contract and main paths retained |

| 8 | `-data-dir` | not copied; main run contract and main paths retained |

| 9 | `/Users/tangxingpeng/Library/Application Support/CodeBridgeNativeFiles` | not copied; main run contract and main paths retained |

| 10 | `-run-dir` | not copied; main run contract and main paths retained |

| 11 | `/Users/tangxingpeng/Library/Application Support/CodeBridgeNativeFiles/run` | not copied; main run contract and main paths retained |

| 12 | `-runtime-db` | not copied; main run contract and main paths retained |

| 13 | `/Users/tangxingpeng/Library/Application Support/CodeBridgeNativeFiles/runtime.db` | not copied; main run contract and main paths retained |

| 14 | `-mcp-socket` | not copied; main run contract and main paths retained |

| 15 | `/Users/tangxingpeng/Library/Application Support/CodeBridgeNativeFiles/run/mcp.sock` | not copied; main run contract and main paths retained |

| 16 | `-log-file` | not copied; main run contract and main paths retained |

| 17 | `/Users/tangxingpeng/Library/Application Support/CodeBridgeNativeFiles/logs/daemon.log` | not copied; main run contract and main paths retained |

| 18 | `-enable-tunnel=true` | files-only flag not valid for main run; B uses -tunnel=true |

| 19 | `-tunnel-control-plane-tunnel-id` | not copied; main run contract and main paths retained |

| 20 | `tunnel_6ace4001a774819190343c58e84f70c0` | same non-secret reference used by B env |

| 21 | `-tunnel-control-plane-api-key-file` | not copied; main run contract and main paths retained |

| 22 | `/Users/tangxingpeng/Library/Application Support/CodeBridgeNativeFiles/credentials/api-key` | same non-secret reference used by B env |

| 23 | `-tunnel-binary` | not copied; main run contract and main paths retained |

| 24 | `/Users/tangxingpeng/Library/Application Support/CodeBridge/vendor/tunnel-client/tunnel-client` | same non-secret reference used by B env |

## CLI, socket and bearer lifecycle contract

Sources: `cmd/codebridged/main.go:113-136,410-492`, `internal/daemon/config.go:190-247,251-391`, `internal/daemon/tunnel.go:77-123,126-146`, `internal/daemon/daemon.go:169-186`, `internal/daemon/ingress.go:24-47`. Defaults → ApplyEnv → explicit flags → derived paths → Validate. Main flag is `-tunnel`; `-enable-tunnel`/`-log-file` belong to files-only and must not be used here. Main log stays its existing default `~/Library/Logs/CodeBridge/codebridged.log`; existing stdout/stderr paths unchanged (do not silently adopt Installer logs/daemon.log).

Main MCP `CodeBridge/run/mcp.sock`; Host IPC `CodeBridge/run/hostipc.sock`; health `CodeBridge/run/tunnel-health.sock`; bearer file `CodeBridge/run/tunnel-token`; runtime DB `CodeBridge/runtime.db`. Native paths remain distinct. The main durable install identity is retained by retaining the same main store; no DB/Keychain identity is extracted or transplanted. Bearer is freshly minted each daemon lifetime, written at 0600 even with Tunnel disabled, removed during graceful exit, invalidated by restart; crash may leave stale file, which must never be copied/reused. Token env name is `CODEBRIDGE_TUNNEL_TOKEN`, not a secret env value in plist. Tunnel child receives `Bearer <per-launch-secret>` only in environment; args contain `Authorization: env:CODEBRIDGE_TUNNEL_TOKEN` and key `file:<existing-ref>`, never bodies. `TUNNEL_CLIENT_CONFIG` is inherited operator configuration; the existing proxy CLI extra argument is also retained.

Installer caveat: `desktop/macos/Sources/CodeBridgeApp/DaemonInstaller.swift:270-309` regenerates plist/env and uses default Tunnel=true, discarding custom refs; install bootstraps immediately. A safety cannot be “click install then fix”. Controlled manual/atomic installed binary + approved plist must establish `-tunnel=false` before first bootstrap. Neither candidate is automatically preserved by future Install/Repair.

## Duplicate-label/autoload evidence

| Directory | plist files inspected/inventoried |
|---|---:|

| `/Users/tangxingpeng/Library/LaunchAgents` | 16 |

| `/Library/LaunchAgents` | 6 |

| `/Library/LaunchDaemons` | 19 |

| `/System/Library/LaunchAgents` | 486 |

| `/System/Library/LaunchDaemons` | 425 |


Only readable target matches were the two original user LaunchAgents. `/System/Library/LaunchAgents/com.apple.familycircled.plist` failed Python plist parsing; label-only XML extraction resolved `com.apple.familycircled`, not a target. `/Library/LaunchDaemons/com.sangfor.eaio.service.plist` failed PermissionError; `sudo -n plutil -extract Label raw -o - <path>` exit 1, no interactive sudo requested: **BLOCKED**, exact target-match status unknown. Required closure: authorized read-only label extraction by operator, record only target-label-match boolean (no content dump).

`sfltool dumpbtm` exit 0: both target labels registered as enabled/allowed/notified legacy agents, URLs `/Users/501/Library/LaunchAgents/<target>.plist`, executables `/usr/bin/env` and `/Users/501/Library/Application Support/CodeBridge/bin/codebridged`; no second target registration observed. `crontab -l` exit 1, no target/codebridge mention; this alone is not universal cron proof. `/Library/StartupItems` inspected recursively: no matching codebridge paths or target-label contents; no read errors. `/Applications/CodeBridge.app` and `~/Applications/CodeBridge.app` have no embedded `Contents/Library/{LoginItems,LaunchAgents,LaunchDaemons}`. BTM inventory is read-only and not a proof of fresh login/reboot behavior. Standard scan is filename-independent Label comparison, but cannot prove absence of arbitrary nonstandard external wrappers.

## Main-agent offline validation commands and evidence

Run from repository root after signed artifacts exist. These commands have NOT been executed by this worker.

```sh
/usr/bin/plutil -lint deploy/launchd/production-review-20261014/A-exit.plist deploy/launchd/production-review-20261014/B.plist
python3 - <<'PY'
import os, pathlib, plistlib, subprocess
root = pathlib.Path.cwd()
binary = root / "desktop/macos/build/production-release-290d595-20261014/codebridged"
for name in ("A-exit.plist", "B.plist"):
    candidate = root / "deploy/launchd/production-review-20261014" / name
    cfg = plistlib.loads(candidate.read_bytes())
    assert cfg["Label"] == "com.codebridge.daemon"
    argv = cfg["ProgramArguments"]
    assert argv[1] == "run"
    env = {"HOME": str(pathlib.Path.home()), "PATH": "/usr/bin:/bin:/usr/sbin:/sbin", "TMPDIR": "/tmp"}
    env.update(cfg["EnvironmentVariables"])
    # No launchctl, no daemon run, no --exec, no inherited bearer/API-key values.
    result = subprocess.run([str(binary), "tunnel", "doctor", "-exec=false", *argv[2:]], env=env, capture_output=True, text=True, timeout=30)
    print(name, "exit", result.returncode)
    print(result.stdout)
    print(result.stderr)
    assert result.returncode == 0
PY
```

Evidence needed: two plutil successes and two doctor exit 0 JSON outputs; main binary signed identity/manifest proof separately. Assert binary_exists/binary_executable, main server_url/health_socket/token_file/token_env, B Native key-file ref exists/mode 0600 and Native Tunnel ID present, A original refs retained; args preserve proxy route. Doctor uses os.Stat only for binary/key and builds arguments; it does not open DB, bind socket, write token, read key or launch Tunnel unless `-exec` true (do not enable). It validates CLI config, not YAML parser/network authentication or Files authority. JSON lacks Tunnel.Enabled, so independently inspect exact A `-tunnel=false`/B `-tunnel=true` argv; A doctor still renders hypothetical child args despite disabled state and is NOT evidence Tunnel launched. Do not execute candidates with `run`, files status/grant/revoke, probe or ctl as an “offline config test”; those cross production boundaries.
