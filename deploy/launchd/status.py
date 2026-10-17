#!/usr/bin/env python3
"""Read-only launchd metadata. Never request or print job environments/arguments."""
import argparse
import json
import os
import re
import subprocess
import sys


class StatusError(Exception):
    pass


def job_status(text, label):
    lines = text.splitlines()
    if not lines or lines[0].split() != ['PID', 'Status', 'Label']:
        raise StatusError('unrecognized_job_list')
    matches = []
    for line in lines[1:]:
        fields = line.split()
        if len(fields) != 3:
            raise StatusError('unrecognized_job_list')
        pid, status, name = fields
        if name != label:
            continue
        if not re.fullmatch(r'-|[1-9][0-9]*', pid) or not re.fullmatch(r'-?[0-9]+', status):
            raise StatusError('unrecognized_job_metadata')
        matches.append((None if pid == '-' else int(pid), int(status)))
    if len(matches) > 1:
        raise StatusError('ambiguous_job_metadata')
    pid, status = matches[0] if matches else (None, None)
    return {'loaded_in_current_context': bool(matches), 'pid': pid, 'last_exit_status': status}


def override_status(text, label):
    # print-disabled contains only override metadata, unlike print <job>.
    lines = [line.strip() for line in text.splitlines() if line.strip()]
    if len(lines) < 2 or lines[0] != 'disabled services = {' or lines[-1] != '}':
        raise StatusError('unrecognized_override_metadata')
    rows = []
    for line in lines[1:-1]:
        match = re.fullmatch(r'"([^"\r\n]+)"\s*=>\s*(true|false|enabled|disabled)\s*,?', line)
        if not match:
            raise StatusError('unrecognized_override_metadata')
        if match[1] == label:
            rows.append(match[2])
    if len(rows) > 1:
        raise StatusError('ambiguous_override_metadata')
    return {'true': 'disabled', 'false': 'enabled'}.get(rows[0], rows[0]) if rows else 'absent'


def run_metadata(arguments):
    try:
        result = subprocess.run(['/bin/launchctl', *arguments], capture_output=True, text=True,
                                timeout=5, env={'PATH': '/usr/bin:/bin', 'LC_ALL': 'C'})
    except (OSError, subprocess.SubprocessError, UnicodeError):
        raise StatusError('launchctl_unavailable') from None
    if result.returncode != 0:
        # Do not surface CalledProcessError, stdout, stderr or argv dumps.
        raise StatusError('launchctl_query_failed')
    return result.stdout


def inspect(label):
    if not re.fullmatch(r'[A-Za-z0-9][A-Za-z0-9._-]{0,254}', label):
        raise StatusError('invalid_label')
    domain = 'gui/' + str(os.getuid())
    report = {'label': label, 'list_context': 'current_bootstrap', 'override_domain': domain}
    # list without a label is PID / status / label only. list <label> and
    # print <job/domain> can expose inherited environment and are forbidden here.
    report.update(job_status(run_metadata(['list']), label))
    report['override'] = override_status(run_metadata(['print-disabled', domain]), label)
    return report


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('label', help='one exact launchd label; no service mutation')
    args = parser.parse_args()
    try:
        report = inspect(args.label)
    except StatusError as error:
        print(json.dumps({'status': 'unknown', 'error': str(error)}))
        return 1
    print(json.dumps({'status': 'ok', **report}, sort_keys=True))
    return 0


if __name__ == '__main__':
    sys.exit(main())
