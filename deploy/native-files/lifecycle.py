#!/usr/bin/env python3
"""Isolated Native Files release operations; requires Python 3 and macOS launchctl.

No operation is executed by adding this script to the repository.
Local acceptance (use an absolute binary outside any .app):
  ROOT=$(mktemp -d /tmp/codebridge-native-files.XXXXXX)
  python3 deploy/native-files/lifecycle.py prepare --root "$ROOT" --binary /absolute/codebridged
  python3 deploy/native-files/lifecycle.py foreground --root "$ROOT"
  # In another terminal: health, then rollback (foreground exits after SIGTERM).
  python3 deploy/native-files/lifecycle.py health --root "$ROOT"
For launchd acceptance, use start instead of foreground, then rollback.

Production root defaults to ~/Library/Application Support/CodeBridgeNativeFiles.
prepare/install/start/foreground on that root require --authorize-production.
install persists the independent LaunchAgent across login; start alone does not.
Production activation is a separate caller authorization, NOT repository approval.
Stop and rollback revoke BOTH file caller classes before stopping; if revocation
fails they fail closed and leave the process running for operator investigation.
Rollback removes only this exact installed LaunchAgent; user files, audit/runtime
DB, logs and prepared config remain intact. The per-launch bearer and sockets are
removed on shutdown. It never restarts legacy.
stop is transient: bootout does not persistently disable an installed login job.
rollback is standalone uninstall, NOT the unified-daemon Tunnel migration rollback.
For that handoff, quarantine the installed plist outside auto-load directories
before stop, preserve absent/false/true overrides and original bytes/mode/owner,
and verify daemon AND tunnel-child exit before another owner starts. See
docs/v2/evidence/phase3-unified-daemon.md sections 5/6; do not use rollback here
to discard the installed-path snapshot required for migration restoration.

Tunnel is OFF by default. Only prepare accepts tunnel settings. Enabling requires
--enable-tunnel --confirm-new-tunnel-identity --tunnel-id NEW --legacy-tunnel-id OLD
--tunnel-binary /absolute/tunnel-client and --api-key-file ROOT/credentials/api-key.
The caller must separately provision a NEW 0600 key there, never copy/link an old
key. Attestation means both ID and credential were newly authorized/provisioned;
this script neither creates a tunnel nor reads/logs any API key or bearer secret.

Optional runtime settings belong in current-user 0600 ROOT/tunnel-client.yaml.
Create it before prepare (or after stopping the service) and retain it while the
prepared service is installed. Its TUNNEL_CLIENT_CONFIG reference is passed only
to this isolated service. CLI identity/socket flags still take precedence.
For existing local egress proxies, use control_plane.http_proxy in this YAML;
never a global http_proxy that would reroute the local MCP Unix-socket channel.
"""

import argparse
import hashlib
import json
import os
from pathlib import Path
import plistlib
import signal
import stat
import subprocess
import sys
import tempfile
import time


def fail(message):
    raise ValueError(message)


def safe_path(path):
    path = Path(os.path.abspath(os.path.expanduser(str(path))))
    for component in [*reversed(path.parents), path]:
        if component.is_symlink():
            fail("symlink paths are refused")
    return path


def main():
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("operation", choices=("prepare", "install", "start", "foreground", "health", "stop", "rollback"))
    parser.add_argument("--root", default=str(Path.home() / "Library/Application Support/CodeBridgeNativeFiles"))
    parser.add_argument("--binary")
    parser.add_argument("--authorize-production", action="store_true")
    parser.add_argument("--enable-tunnel", action="store_true")
    parser.add_argument("--confirm-new-tunnel-identity", action="store_true")
    parser.add_argument("--tunnel-id")
    parser.add_argument("--legacy-tunnel-id")
    parser.add_argument("--tunnel-binary")
    parser.add_argument("--api-key-file")
    args = parser.parse_args()
    # /tmp itself is a macOS system symlink: normalize only this known temp alias.
    raw_root = os.path.abspath(os.path.expanduser(args.root))
    if raw_root.startswith("/tmp/"):
        raw_root = "/private" + raw_root
    root = safe_path(raw_root)
    production = safe_path(Path.home() / "Library/Application Support/CodeBridgeNativeFiles")
    temporary = root.parent in (Path("/private/tmp"), Path(tempfile.gettempdir()).resolve()) and root.name.startswith("codebridge-native-files.")
    if root != production and not temporary:
        fail("root must be the independent production root or mktemp codebridge-native-files.* directory")
    if root == production and args.operation in ("prepare", "install", "start", "foreground") and not args.authorize_production:
        fail("production prepare/install/start/foreground requires --authorize-production")
    if temporary and args.operation == "install":
        fail("temporary acceptance must use start, not persistent install")
    if root.exists() and (root.stat().st_uid != os.getuid() or stat.S_IMODE(root.stat().st_mode) != 0o700):
        fail("root must be owned by the current user with mode 0700")
    label = "io.github.edynasty.codebridged.native-files"
    if temporary:
        label += ".acceptance-" + hashlib.sha256(str(root).encode()).hexdigest()[:12]
    service = "gui/{}/{}".format(os.getuid(), label)
    config = safe_path(root / "launchd.plist")
    installed = safe_path(Path.home() / "Library/LaunchAgents" / (label + ".plist"))
    run = safe_path(root / "run")
    data = root
    logs = safe_path(root / "logs")
    env = {"HOME": str(Path.home()), "PATH": "/usr/bin:/bin:/usr/sbin:/sbin", "TMPDIR": tempfile.gettempdir()}
    # Optional runtime-only settings; identities and MCP sockets stay explicit.
    tunnel_config = safe_path(root / "tunnel-client.yaml")
    if tunnel_config.exists():
        info = tunnel_config.stat()
        if not stat.S_ISREG(info.st_mode) or info.st_uid != os.getuid() or stat.S_IMODE(info.st_mode) != 0o600:
            fail("runtime YAML must be a current-user 0600 regular file")
        env["TUNNEL_CLIENT_CONFIG"] = str(tunnel_config)
    os.umask(0o077)

    if args.operation != "prepare" and any((args.binary, args.enable_tunnel, args.confirm_new_tunnel_identity, args.tunnel_id, args.legacy_tunnel_id, args.tunnel_binary, args.api_key_file)):
        fail("identity and binary settings are accepted only by prepare; use the prepared config afterward")
    if args.operation == "prepare":
        if not args.binary:
            fail("prepare requires --binary")
        binary = safe_path(args.binary)
        if not binary.is_file() or not os.access(binary, os.X_OK) or any(p.name.endswith(".app") for p in binary.parents):
            fail("binary must be an executable outside .app bundles")
        if config.exists():
            fail("prepared config already exists; do not overwrite a running or retained release")
        if args.enable_tunnel:
            if not all((args.confirm_new_tunnel_identity, args.tunnel_id, args.legacy_tunnel_id, args.tunnel_binary, args.api_key_file)):
                fail("tunnel enabling requires explicit new-identity attestation, new/legacy IDs, binary and new key reference")
            if args.tunnel_id.strip() == args.legacy_tunnel_id.strip() or not args.tunnel_id.strip() or not args.legacy_tunnel_id.strip():
                fail("new tunnel ID must differ from the supplied legacy ID")
            key = safe_path(args.api_key_file)
            if key != root / "credentials/api-key":
                fail("new API key reference must be ROOT/credentials/api-key")
            info = key.stat()
            if not stat.S_ISREG(info.st_mode) or info.st_uid != os.getuid() or stat.S_IMODE(info.st_mode) != 0o600 or info.st_nlink != 1:
                fail("new API key must be a current-user 0600 regular file, not a hardlink")
            tunnel_binary = safe_path(args.tunnel_binary)
            if not tunnel_binary.is_file() or not os.access(tunnel_binary, os.X_OK):
                fail("tunnel binary must be executable")
        elif any((args.confirm_new_tunnel_identity, args.tunnel_id, args.legacy_tunnel_id, args.tunnel_binary, args.api_key_file)):
            fail("tunnel settings require --enable-tunnel")
        for directory in (root, run, data, logs):
            directory.mkdir(mode=0o700, parents=True, exist_ok=True)
            if directory.stat().st_uid != os.getuid() or stat.S_IMODE(directory.stat().st_mode) != 0o700:
                fail("release directories must be current-user owned with mode 0700")
        argv = [str(binary), "files-only", "-data-dir", str(data), "-run-dir", str(run),
                "-runtime-db", str(data / "runtime.db"), "-mcp-socket", str(run / "mcp.sock"),
                "-log-file", str(logs / "daemon.log"),
                "-enable-tunnel=" + str(args.enable_tunnel).lower(),
                "-tunnel-control-plane-tunnel-id", args.tunnel_id or "",
                "-tunnel-control-plane-api-key-file", str(key) if args.enable_tunnel else ""]
        if args.enable_tunnel:
            argv += ["-tunnel-binary", str(tunnel_binary)]
        # env -i prevents inherited launchd/legacy CodeBridge configuration.
        plist = {"Label": label, "ProgramArguments": ["/usr/bin/env", "-i", *[k + "=" + v for k, v in env.items()], *argv],
                 "RunAtLoad": True, "KeepAlive": {"SuccessfulExit": False}, "ProcessType": "Interactive", "ThrottleInterval": 10,
                 "StandardOutPath": str(logs / "stdout.log"), "StandardErrorPath": str(logs / "stderr.log")}
        with config.open("xb") as handle:
            plistlib.dump(plist, handle)
        print("Prepared isolated files-only config; no service installed or started.")
        return

    with config.open("rb") as handle:
        plist = plistlib.load(handle)
    argv = plist["ProgramArguments"]
    prefix = ["/usr/bin/env", "-i", *[k + "=" + v for k, v in env.items()]]
    if plist.get("Label") != label or argv[:len(prefix)] != prefix:
        fail("prepared config label/environment does not match this isolated release")
    daemon_argv = argv[len(prefix):]
    if len(daemon_argv) < 2 or daemon_argv[1] != "files-only":
        fail("prepared config is not files-only")
    for flag, expected in (("-data-dir", data), ("-run-dir", run), ("-runtime-db", data / "runtime.db"),
                           ("-mcp-socket", run / "mcp.sock"), ("-log-file", logs / "daemon.log")):
        safe_path(expected)
        if daemon_argv.count(flag) != 1 or daemon_argv[daemon_argv.index(flag) + 1] != str(expected):
            fail("prepared config paths do not match this isolated release")
    allowed = {"-data-dir", "-run-dir", "-runtime-db", "-mcp-socket", "-log-file",
               "-tunnel-control-plane-tunnel-id", "-tunnel-control-plane-api-key-file", "-tunnel-binary"}
    settings = {}
    index = 2
    enabled = None
    while index < len(daemon_argv):
        flag = daemon_argv[index]
        if flag in ("-enable-tunnel=true", "-enable-tunnel=false") and enabled is None:
            enabled = flag.endswith("true")
            index += 1
        elif flag in allowed and flag not in settings and index + 1 < len(daemon_argv):
            settings[flag] = daemon_argv[index + 1]
            index += 2
        else:
            fail("prepared config contains unexpected or duplicate settings")
    if enabled is None:
        fail("prepared config must explicitly set tunnel posture")
    if enabled:
        if not settings.get("-tunnel-control-plane-tunnel-id") or "-tunnel-binary" not in settings:
            fail("enabled tunnel requires its independently prepared identity")
        key = safe_path(settings.get("-tunnel-control-plane-api-key-file", ""))
        if key != root / "credentials/api-key":
            fail("prepared key reference is outside the independent release")
        info = key.stat()
        if not stat.S_ISREG(info.st_mode) or info.st_uid != os.getuid() or stat.S_IMODE(info.st_mode) != 0o600 or info.st_nlink != 1:
            fail("prepared API key must remain current-user 0600 and not a hardlink")
        safe_path(settings["-tunnel-binary"])
    elif settings.get("-tunnel-control-plane-tunnel-id") or settings.get("-tunnel-control-plane-api-key-file") or settings.get("-tunnel-binary"):
        fail("disabled tunnel must not contain identity references")
    binary = str(safe_path(daemon_argv[0]))

    def command(arguments, **kwargs):
        return subprocess.run(arguments, env=env, check=True, **kwargs)

    def revoke():
        for caller in ("remote_ai", "local_mcp"):
            command([binary, "files", "revoke", "-control-socket", str(run / "files-control.sock"), "-caller", caller], stdout=subprocess.DEVNULL)

    if args.operation == "install":
        installed.parent.mkdir(mode=0o700, parents=True, exist_ok=True)
        with installed.open("xb") as handle:
            handle.write(config.read_bytes())
        print("Installed independent LaunchAgent; not started.")
    elif args.operation == "start":
        command(["/bin/launchctl", "bootstrap", "gui/" + str(os.getuid()), str(config)])
        deadline = time.monotonic() + 15
        while time.monotonic() < deadline:
            result = subprocess.run([binary, "files", "status", "-control-socket", str(run / "files-control.sock")],
                                    env=env, capture_output=True, text=True)
            if result.returncode == 0 and (run / "tunnel-token").is_file():
                command([binary, "probe", "ingress", "-socket", str(run / "mcp.sock"),
                         "-token-file", str(run / "tunnel-token"), "-tool", "health", "-args", "{}"], stdout=subprocess.DEVNULL)
                print("Independent Native Files service ready; file grants remain unchanged.")
                break
            time.sleep(0.1)
        else:
            fail("service did not become ready within 15 seconds; inspect independent logs")
    elif args.operation == "foreground":
        # Keep wrapper alive so rollback can authenticate and terminate its exact child.
        pidfile = safe_path(run / "foreground.pid")
        with pidfile.open("x") as handle:
            child = subprocess.Popen(daemon_argv, env=env)
            handle.write(str(child.pid))
        def terminate(signum, frame):
            child.send_signal(signum)
        signal.signal(signal.SIGTERM, terminate)
        signal.signal(signal.SIGINT, terminate)
        try:
            sys.exit(child.wait())
        finally:
            pidfile.unlink(missing_ok=True)
    elif args.operation == "health":
        command([binary, "probe", "ingress", "-socket", str(run / "mcp.sock"),
                 "-token-file", str(run / "tunnel-token"), "-tool", "health", "-args", "{}"])
        for caller in ("remote_ai", "local_mcp"):
            command([binary, "files", "status", "-control-socket", str(run / "files-control.sock"), "-caller", caller])
    else:
        # Never stop before successful authenticated revocation of both authorities.
        revoke()
        pidfile = safe_path(run / "foreground.pid")
        if pidfile.exists():
            pid = int(pidfile.read_text().strip())
            status = command([binary, "files", "status", "-control-socket", str(run / "files-control.sock")],
                             capture_output=True, text=True)
            if json.loads(status.stdout)["daemon_pid"] != pid:
                fail("foreground PID does not match authenticated service; refusing to signal")
            os.kill(pid, signal.SIGTERM)
        else:
            command(["/bin/launchctl", "bootout", service])
        deadline = time.monotonic() + 15
        while (run / "files-control.sock").exists() or (run / "mcp.sock").exists() or (run / "tunnel-token").exists():
            if time.monotonic() >= deadline:
                fail("service stop did not finish within 15 seconds; inspect independent logs")
            time.sleep(0.1)
        if args.operation == "rollback" and installed.exists():
            if installed.read_bytes() != config.read_bytes():
                fail("installed LaunchAgent changed; refusing to remove it")
            installed.unlink()
        print("Revoked both native-file authorities and stopped; data and audit DB preserved.")


if __name__ == "__main__":
    try:
        main()
    except (ValueError, OSError, KeyError, IndexError, plistlib.InvalidFileException, subprocess.CalledProcessError) as error:
        # Never render argv, child output or secret values from failed commands.
        print("native-files lifecycle: " + (str(error) if isinstance(error, ValueError) else type(error).__name__), file=sys.stderr)
        sys.exit(1)
