#!/usr/bin/env python3
"""Offline handoff acceptance only: unique launchd labels, private real daemons.
No production paths/IDs/credentials; no network Tunnel or login/reboot performed.
Run with --binary pointing to an externally signed codebridged candidate.
"""
import argparse
import hashlib
import json
import os
from pathlib import Path
import plistlib
import re
import shutil
import subprocess
import sys
import tempfile
import time
import uuid


def cmd(*args, check=True):
    return subprocess.run(args, check=check, capture_output=True, text=True)


def wait_for(predicate):
    end = time.monotonic() + 20
    while time.monotonic() < end:
        if predicate():
            return
        time.sleep(0.05)
    raise RuntimeError("fixture deadline exceeded")


def alive(pid):
    try:
        os.kill(pid, 0)
        return True
    except ProcessLookupError:
        return False


def override(domain, label):
    text = cmd('/bin/launchctl', 'print-disabled', domain).stdout
    rows = re.findall(r'"' + re.escape(label) + r'"\s*=>\s*(true|false|enabled|disabled)', text)
    if len(rows) > 1:
        raise RuntimeError('ambiguous print-disabled output')
    return {'enabled': 'false', 'disabled': 'true'}.get(rows[0], rows[0]) if rows else 'absent'


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--binary', required=True)
    parser.add_argument('--evidence', required=True)
    args = parser.parse_args()
    binary = Path(args.binary).resolve(strict=True)
    if not binary.is_file() or not os.access(binary, os.X_OK) or any(p.name.endswith('.app') for p in binary.parents):
        raise ValueError('external executable required')
    evidence = Path(args.evidence).absolute()
    if evidence.exists():
        raise ValueError('evidence must not overwrite existing output')
    os.umask(0o077)
    root = Path(tempfile.mkdtemp(prefix='cbh-', dir='/private/tmp'))
    domain = 'gui/' + str(os.getuid())
    report = {'scope': 'offline launchd handoff; simulated no-network Tunnel child',
              'login_reboot': 'NOT EXERCISED; persistent path/override and bootstrap refusal checked',
              'control_plane': 'NOT EXERCISED', 'cases': [], 'retained_override_labels': []}
    owned = []
    installed_paths = []
    child = root / 'tunnel-child'
    child.write_text('''#!/usr/bin/env python3
import fcntl,json,os,sys,time
from pathlib import Path
p=Path(os.environ['FIXTURE_ROOT'])
id=sys.argv[sys.argv.index('--control-plane.tunnel-id')+1]
assert id==os.environ['FIXTURE_ID']
with (p/'ledger.lock').open('a') as lock:
 fcntl.flock(lock,fcntl.LOCK_EX)
 ledger=p/'clients.json'
 rows=json.loads(ledger.read_text()) if ledger.exists() else []
 live=[]
 for pid in rows:
  try: os.kill(pid,0);live.append(pid)
  except ProcessLookupError: pass
 if live: (p/'overlap').write_text('overlapping clients')
 rows.append(os.getpid());ledger.write_text(json.dumps(rows))
(p/(os.environ['FIXTURE_ROLE']+'.child')).write_text(str(os.getpid()))
while True: time.sleep(0.1)
''')
    child.chmod(0o700)
    try:
        for state in ('absent', 'false', 'true'):
            case = root / state
            case.mkdir()
            fixture_id = 'offline-fixture-' + uuid.uuid4().hex
            labels = ['com.codebridge.handoff-fixture.' + uuid.uuid4().hex for _ in range(2)]
            old, new = [domain + '/' + label for label in labels]
            owned.extend((old, new))
            plists = []
            for role, mode, label in zip(('old', 'new'), ('files-only', 'run'), labels):
                base = case / role
                base.mkdir()
                (base / 'run').mkdir()
                key = base / 'fixture-key'
                key.write_text('offline-placeholder-not-a-control-plane-credential\n')
                argv = [str(binary), mode, '-data-dir', str(base), '-run-dir', str(base / 'run'),
                        '-runtime-db', str(base / 'runtime.db'), '-mcp-socket', str(base / 'run/mcp.sock'),
                        '-log-file' if mode == 'files-only' else '-log', str(base / 'daemon.log'), '-tunnel-binary', str(child),
                        '-tunnel-control-plane-tunnel-id', fixture_id,
                        '-tunnel-control-plane-api-key-file', str(key)]
                if mode == 'files-only':
                    argv.append('-enable-tunnel=true')
                else:
                    argv += ['-host-socket', str(base / 'run/hostipc.sock')]
                env = {'HOME': str(root), 'PATH': '/usr/bin:/bin:/usr/sbin:/sbin',
                       'FIXTURE_ROOT': str(case), 'FIXTURE_ID': fixture_id, 'FIXTURE_ROLE': role}
                path = base / 'launchd.plist'
                path.write_bytes(plistlib.dumps({'Label': label, 'ProgramArguments': ['/usr/bin/env', '-i', *[k+'='+v for k,v in env.items()], *argv],
                    'RunAtLoad': True, 'KeepAlive': {'SuccessfulExit': False}, 'ThrottleInterval': 1,
                    'StandardOutPath': str(base/'stdout'), 'StandardErrorPath': str(base/'stderr')}))
                plists.append(path)
            installed = Path.home() / 'Library/LaunchAgents' / (labels[0]+'.plist')
            installed.parent.mkdir(parents=True, exist_ok=True)
            with installed.open('xb') as f:
                f.write(plists[0].read_bytes())
            installed_paths.append(installed)
            if state != 'absent':
                cmd('/bin/launchctl', 'enable' if state == 'false' else 'disable', old)
                report['retained_override_labels'].append(labels[0])
            assert override(domain, labels[0]) == state
            original = installed.read_bytes()
            metadata = installed.stat()
            original_pid = original_child = None
            if state != 'true':
                cmd('/bin/launchctl', 'bootstrap', domain, str(installed))
                wait_for(lambda: (case/'old.child').exists() and (case/'old/run/files-control.sock').exists())
                status = json.loads(cmd(str(binary), 'files', 'status', '-control-socket', str(case/'old/run/files-control.sock')).stdout)
                original_pid = status['daemon_pid']
                original_child = int((case/'old.child').read_text())
            # Quarantine keeps an absent override absent. It is outside all auto-load directories.
            parked = case / 'rollback.plist'
            installed.rename(parked)
            assert not installed.exists() and parked.read_bytes() == original
            if state != 'absent':
                cmd('/bin/launchctl', 'disable', old)
                assert override(domain, labels[0]) == 'true'
            if original_pid:
                for caller in ('remote_ai', 'local_mcp'):
                    cmd(str(binary), 'files', 'revoke', '-control-socket', str(case/'old/run/files-control.sock'), '-caller', caller)
                cmd('/bin/launchctl', 'bootout', old)
                wait_for(lambda: not alive(original_pid) and not alive(original_child))
            assert cmd('/bin/launchctl', 'print', old, check=False).returncode != 0
            if state != 'absent':
                assert cmd('/bin/launchctl', 'bootstrap', domain, str(parked), check=False).returncode != 0
            cmd('/bin/launchctl', 'bootstrap', domain, str(plists[1]))
            wait_for(lambda: (case/'new.child').exists() and (case/'new/run/files-control.sock').exists())
            new_status = json.loads(cmd(str(binary), 'files', 'status', '-control-socket', str(case/'new/run/files-control.sock')).stdout)
            new_child = int((case/'new.child').read_text())
            assert not (case/'overlap').exists()
            for caller in ('remote_ai', 'local_mcp'):
                cmd(str(binary), 'files', 'revoke', '-control-socket', str(case/'new/run/files-control.sock'), '-caller', caller)
            cmd('/bin/launchctl', 'bootout', new)
            wait_for(lambda: not alive(new_status['daemon_pid']) and not alive(new_child))
            if state == 'false':
                cmd('/bin/launchctl', 'enable', old)
            parked.rename(installed)
            assert override(domain, labels[0]) == state
            assert installed.read_bytes() == original
            restored = installed.stat()
            assert (restored.st_mode, restored.st_uid, restored.st_gid) == (metadata.st_mode, metadata.st_uid, metadata.st_gid)
            if state != 'true':
                (case/'old.child').unlink()
                cmd('/bin/launchctl', 'bootstrap', domain, str(installed))
                wait_for(lambda: (case/'old.child').exists() and (case/'old/run/files-control.sock').exists())
                restored_pid = json.loads(cmd(str(binary), 'files', 'status', '-control-socket', str(case/'old/run/files-control.sock')).stdout)['daemon_pid']
                restored_child = int((case/'old.child').read_text())
                cmd('/bin/launchctl', 'bootout', old)
                wait_for(lambda: not alive(restored_pid) and not alive(restored_child))
            else:
                assert cmd('/bin/launchctl', 'print', old, check=False).returncode != 0
            assert not (case/'overlap').exists()
            report['cases'].append({'initial_override': state, 'restored_override': override(domain, labels[0]),
                'status': 'PASS', 'same_fixture_id': True, 'old_daemon_child_gone_before_new': True,
                'installed_plist_bytes_mode_owner_path_restored': True,
                'binary_sha256': hashlib.sha256(binary.read_bytes()).hexdigest()})
            installed.unlink()
        report['status'] = 'PASS'
    except Exception as error:
        report['status'] = 'FAIL'
        report['error_type'] = type(error).__name__
        raise
    finally:
        for service in owned:
            cmd('/bin/launchctl', 'bootout', service, check=False)
        for path in installed_paths:
            path.unlink(missing_ok=True)
        # Unique override rows cannot safely be removed individually with launchctl.
        # Preserve their exact final state; never reset another user's domain.
        if report.get('status') == 'PASS':
            shutil.rmtree(root)
            report['private_resources_removed'] = True
        else:
            # Keep only this acceptance-owned root for failure investigation;
            # installed autoload plists were removed above. Never render tokens.
            report['private_resources_removed'] = False
            report['private_failure_root'] = str(root)
        with evidence.open('x') as handle:
            handle.write(json.dumps(report, indent=2)+'\n')


if __name__ == '__main__':
    main()
