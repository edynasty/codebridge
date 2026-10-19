#!/usr/bin/env python3
"""Approval-gated finite public UDP echo peer, NEVER an acceptance substitute.

Start only in a freshly approved VPS window. Private 0700/0600 JSON fields:
bind_ipv4 (VPS public IPv4), port (free reserved port outside relay range),
source_ipv4 (same VPS public IPv4), relay_min, relay_max, token_hex (32 random
bytes shared privately with diagnostic), duration (default60, maximum90).
No private/loopback-peer exception or coturn policy change is required.

READY means bound socket only. Source IP+relay range and token constrain echo,
not an open reflection service. At most128 datagrams,64 accepted bytes each,
strict deadline, no payload/address logs. STOP on stdin or SIGTERM stops owned
process/socket; no service install, firewall modification, persistent state or
child process. Operator removes only privately owned config/token and any
separately approved, recorded, source+port-narrow firewall rule after reaping.
"""
import hmac
import json
import signal
import socket
import sys
import threading
import time

import stun_turn_check as wire
from correlated_turn_probe import public_ipv4, wait_for_stop


def validate(config):
    address = public_ipv4(config['bind_ipv4'])
    source = public_ipv4(config['source_ipv4'])
    port = int(config['port'])
    low, high = int(config['relay_min']), int(config['relay_max'])
    token = bytes.fromhex(config['token_hex'])
    duration = float(config.get('duration', 60))
    if (address != source or not 1024 <= port <= 65535 or
            not 1024 <= low <= high <= 65535 or low <= port <= high or
            len(token) != 32 or not 1 <= duration <= 90):
        raise wire.CheckError()
    return address, source, port, low, high, token, duration


def serve(sock, source, low, high, token, deadline, stopped):
    counts = {'received': 0, 'echoed': 0}
    while counts['received'] < 128:
        remaining = deadline - time.monotonic()
        if stopped.is_set() or remaining <= 0:
            break
        sock.settimeout(min(0.2, remaining))
        try:
            data, peer = sock.recvfrom(65)
        except socket.timeout:
            continue
        counts['received'] += 1
        if (peer[0] != source or not low <= peer[1] <= high or len(data) != 64 or
                not hmac.compare_digest(data[:32], token)):
            continue
        sock.sendto(data, peer)
        counts['echoed'] += 1
    return counts


def main(argv=None):
    sock = None
    stopped = threading.Event()
    result = {'status': 'unconfirmed', 'prerequisite': 'approved-public-echo-config'}
    try:
        parser = wire.SafeParser(description=__doc__)
        parser.add_argument('--config-file', required=True)
        args = parser.parse_args(argv)
        address, source, port, low, high, token, duration = validate(
            wire.private_config(args.config_file))
        sock = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
        # No SO_REUSEADDR/REUSEPORT: never share another owner's endpoint.
        sock.bind((address, port))
        signal.signal(signal.SIGTERM, lambda *_: stopped.set())
        signal.signal(signal.SIGINT, lambda *_: stopped.set())

        threading.Thread(target=wait_for_stop, args=(stopped,), daemon=True).start()
        print(json.dumps({'status': 'READY', 'ownership': 'exclusive-socket',
                          'relay_transport': 'udp'}), flush=True)
        counts = serve(sock, source, low, high, token, time.monotonic() + duration, stopped)
        result = {'status': 'stopped', **counts}
    except Exception:
        pass
    finally:
        if sock:
            sock.close()
    print(json.dumps(result, sort_keys=True), flush=True)
    return 0 if result['status'] == 'stopped' else 1


if __name__ == '__main__':
    sys.exit(main())
