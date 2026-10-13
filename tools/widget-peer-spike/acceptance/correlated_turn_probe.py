#!/usr/bin/env python3
"""Prepared direct-socket diagnostic, not WebRTC acceptance. No implicit deployment.

Private 0700/0600 JSON: ice_config_file, url_index, server_ipv4, echo_ipv4,
echo_port, echo_token_hex (32 random bytes shared with the approved echo),
relay_min, relay_max, mac_interface, observer_commands:{mac:[argv],vps:[argv]}.
Observer argv may invoke SSH with stdin/stdout forwarded, no shell interpolation.
UDP starts both observers concurrently and requires control-validated READY before
creating the client. TCP runs allocation/UDP relay without observer_commands or
UDP controls; capture attribution remains unsupported-tcp and overall unconfirmed.
"""
import hashlib
import ipaddress
import json
import os
import queue
import re
import secrets
import socket
import struct
import subprocess
import sys
import threading
import time

import stun_turn_check as wire

PERMISSION = 0x0008
SEND = 0x0016
DATA = 0x0017
XOR_PEER = 0x0012
PAYLOAD = 0x0013


def wait_for_stop(stopped):
    # Buffered stdin in a daemon thread can abort CPython at interpreter exit.
    # Raw reads also accept a fragmented STOP without an unbounded line buffer.
    try:
        line = bytearray()
        while len(line) < 16:
            part = os.read(sys.stdin.fileno(), 1)
            if not part:
                stopped.set()
                return
            line.extend(part)
            if part == b'\n':
                break
        if line == b'STOP\n':
            stopped.set()
    except OSError:
        stopped.set()


def digest(tx):
    return hashlib.sha256(tx).hexdigest()[:24]


def observer_identity(role, interface, endpoint):
    if role not in ('mac', 'vps') or not isinstance(interface, str) or not re.fullmatch(
            r'[A-Za-z][A-Za-z0-9_.-]{0,31}', interface) or interface == 'any':
        raise wire.CheckError()
    return {'role': role, 'interface': interface,
            'target_hash': digest((str(ipaddress.IPv4Address(endpoint[0])) + ':' +
                                   str(int(endpoint[1]))).encode('ascii'))}


def public_ipv4(value):
    address = ipaddress.IPv4Address(value)
    if not address.is_global:
        raise wire.CheckError()
    return str(address)


def xor_peer(address, port):
    packed = socket.inet_aton(address)
    mask = struct.pack('!I', wire.COOKIE)
    return b'\0\1' + struct.pack('!H', port ^ (wire.COOKIE >> 16)) + bytes(
        a ^ b for a, b in zip(packed, mask))


def decoded_peer(packet, kind):
    packet.xor_address(kind)
    value = packet.required(kind)
    if value[1] != 1:
        raise wire.CheckError()
    mask = struct.pack('!I', wire.COOKIE)
    return (socket.inet_ntoa(bytes(a ^ b for a, b in zip(value[4:], mask))),
            struct.unpack('!H', value[2:4])[0] ^ (wire.COOKIE >> 16))


class DirectConnection(wire.Connection):
    """AF_INET numeric direct sockets; HTTP/SOCKS proxy environment is unused."""
    def __init__(self, target, deadline):
        _, host, port, self.transport = target
        socket.inet_aton(host)
        self.events = []
        self.ignored = 0
        self.socket = socket.socket(socket.AF_INET,
            socket.SOCK_DGRAM if self.transport == 'udp' else socket.SOCK_STREAM)
        try:
            self.socket.settimeout(wire.remaining(deadline))
            self.socket.connect((host, port))
        except Exception:
            self.socket.close()
            raise

    def event(self, raw, direction):
        if len(raw) >= 20 and len(self.events) < 64:
            kind, _, cookie, tx = struct.unpack('!HHI12s', raw[:20])
            if cookie == wire.COOKIE:
                self.events.append({'tx': digest(tx), 'kind': kind, 'direction': direction})

    def send(self, raw, deadline):
        self.socket.settimeout(wire.remaining(deadline))
        self.socket.sendall(raw)
        self.event(raw, 'request')

    def receive(self, deadline):
        self.socket.settimeout(wire.remaining(deadline))
        if self.transport == 'udp':
            return self.socket.recv(65536)
        header = self.exact(20, deadline)
        kind, length, cookie, _ = struct.unpack('!HHI12s', header)
        if kind & 0xc000 or cookie != wire.COOKIE or length % 4:
            raise wire.CheckError()
        return header + self.exact(length, deadline)

    def exchange(self, request, deadline):
        self.send(request, deadline)
        tx = request[8:20]
        for _ in range(128):
            raw = self.receive(deadline)
            if len(raw) < 20 or raw[8:20] != tx:
                self.ignored += 1
                continue
            self.event(raw, 'response')
            return raw
        raise wire.CheckError()


def relay_roundtrip(conn, credentials, echo, deadline, cleanup_timeout=5):
    username, password = credentials
    cleanup_needed = False
    realm = nonce = None
    result = {'status': 'unconfirmed', 'relay_transport': 'udp',
              'client_transport': conn.transport, 'permission': False,
              'echo': False, 'teardown': 'not-needed'}
    try:
        tx = secrets.token_bytes(12)
        initial = wire.Packet(conn.exchange(wire.message(wire.ALLOCATE, tx, [
            (wire.REQUESTED_TRANSPORT, b'\x11\0\0\0'),
            (wire.LIFETIME, struct.pack('!I', 60))]), deadline), tx)
        if initial.kind != wire.ALLOCATE + 0x110:
            raise wire.CheckError()
        realm, nonce = wire.challenge(initial, 401)

        def authenticated(method, attrs, until):
            nonlocal realm, nonce
            packet, realm, nonce = wire.authenticated_exchange(conn, method, attrs,
                username, password, realm, nonce, until)
            if packet.kind != method + 0x100 or wire.MI not in packet.attrs:
                raise wire.CheckError()
            return packet

        # The server may allocate before a lost/malformed authenticated reply.
        cleanup_needed = True
        packet = authenticated(wire.ALLOCATE, [
            (wire.REQUESTED_TRANSPORT, b'\x11\0\0\0'),
            (wire.LIFETIME, struct.pack('!I', 60))], deadline)
        relay_address, relay_port = decoded_peer(packet, wire.XOR_RELAYED)
        lifetime = packet.required(wire.LIFETIME)
        if (relay_address != echo['source_ipv4'] or
                not echo['relay_min'] <= relay_port <= echo['relay_max'] or
                len(lifetime) != 4 or not 0 < struct.unpack('!I', lifetime)[0] <= 600):
            raise wire.CheckError()
        peer = xor_peer(echo['ipv4'], echo['port'])
        authenticated(PERMISSION, [(XOR_PEER, peer)], deadline)
        result['permission'] = True
        payload = bytes.fromhex(echo['token_hex']) + secrets.token_bytes(32)
        tx = secrets.token_bytes(12)
        conn.send(wire.message(SEND, tx, [(XOR_PEER, peer), (PAYLOAD, payload)]), deadline)
        for _ in range(128):
            raw = conn.receive(deadline)
            if len(raw) < 20 or struct.unpack('!H', raw[:2])[0] != DATA:
                conn.ignored += 1
                continue
            indication = wire.Packet(raw, raw[8:20])
            if (decoded_peer(indication, XOR_PEER) != (echo['ipv4'], echo['port']) or
                    indication.required(PAYLOAD) != payload):
                conn.ignored += 1
                continue
            conn.event(raw, 'response')
            result.update(echo=True, status='relay-data-acknowledged')
            break
    except Exception:
        result['status'] = 'unconfirmed'
    finally:
        if cleanup_needed:
            result['teardown'] = 'unconfirmed'
            try:
                packet = authenticated(wire.REFRESH, [(wire.LIFETIME, b'\0' * 4)],
                    time.monotonic() + cleanup_timeout)
                if packet.required(wire.LIFETIME) != b'\0' * 4:
                    raise wire.CheckError()
                result['teardown'] = 'acknowledged'
            except Exception:
                result['status'] = 'unconfirmed'
    return result


class Observer:
    """Bounded line reader prevents SSH banners/blocked pipes exposing data."""
    def __init__(self, command, expected):
        if (not isinstance(command, list) or not command or len(command) > 32 or
                not all(isinstance(x, str) and 0 < len(x) <= 4096 for x in command)):
            raise wire.CheckError()
        self.expected = expected
        self.process = subprocess.Popen(command, stdin=subprocess.PIPE,
            stdout=subprocess.PIPE, stderr=subprocess.DEVNULL)
        self.lines = queue.Queue(maxsize=4)
        threading.Thread(target=self.reader, daemon=True).start()

    def reader(self):
        try:
            for _ in range(4):
                line = self.process.stdout.readline(65537)
                if not line or len(line) > 65536 or not line.endswith(b'\n'):
                    break
                self.lines.put_nowait(json.loads(line))
        except Exception:
            pass
        finally:
            try:
                self.lines.put_nowait({'status': 'unconfirmed'})
            except queue.Full:
                pass

    def ready(self, deadline):
        value = self.lines.get(timeout=wire.remaining(deadline))
        if (value.get('status') != 'READY' or value.get('capture') != 'udp-only' or
                value.get('control') != 'captured-request-response'):
            raise wire.CheckError()
        if any(value.get(key) != item for key, item in self.expected.items()):
            raise wire.CheckError()

    def finish(self, deadline):
        self.process.stdin.write(b'STOP\n')
        self.process.stdin.flush()
        value = self.lines.get(timeout=wire.remaining(deadline))
        self.process.wait(timeout=wire.remaining(deadline))
        if (self.process.returncode or value.get('status') != 'capture-valid' or
                any(value.get(key) != item for key, item in self.expected.items())):
            return {'status': 'unconfirmed', 'events': []}
        return value

    def close(self):
        try:
            if self.process.poll() is None:
                self.process.terminate()
                try:
                    self.process.wait(timeout=12)
                except subprocess.TimeoutExpired:
                    self.process.kill()
                    self.process.wait(timeout=2)
        except Exception:
            # Exceptions may contain SSH argv/endpoints: never let them escape.
            pass
        for pipe in (self.process.stdin, self.process.stdout):
            try:
                pipe.close()
            except Exception:
                pass


def start_observers(commands, observers, deadline, expected):
    # Launch every process before waiting on either remote readiness handshake.
    for side in ('mac', 'vps'):
        observers[side] = Observer(commands[side], expected[side])
    for observer in observers.values():
        observer.ready(deadline)


def correlate(events, captures, transport):
    # Indications have independent transaction IDs, not request/reply pairs.
    result = []
    for event in events:
        row = dict(event)
        for side in ('mac', 'vps'):
            cap = captures.get(side, {})
            observed = any(all(e.get(key) == event[key] for key in ('tx', 'kind', 'direction'))
                           for e in cap.get('events', []))
            row[side] = ('observed' if observed else 'missing') if (
                transport == 'udp' and cap.get('status') == 'capture-valid') else 'unconfirmed'
        result.append(row)
    return result


def route_matches(server, expected):
    # Read-only macOS route inspection, no route/proxy changes and no raw output.
    try:
        completed = subprocess.run(['/sbin/route', '-n', 'get', server],
            capture_output=True, timeout=3, check=True)
        match = re.search(rb'^\s*interface:\s*(\S+)\s*$', completed.stdout, re.M)
        return bool(match and match.group(1).decode('ascii') == expected)
    except Exception:
        return None


def socket_interface_matches(conn, interface):
    try:
        if not re.fullmatch(r'[A-Za-z][A-Za-z0-9_.-]{0,31}', interface):
            raise wire.CheckError()
        completed = subprocess.run(['/sbin/ifconfig', interface], capture_output=True,
                                   timeout=3, check=True)
        addresses = re.findall(rb'^\s*inet\s+([0-9.]+)\s', completed.stdout, re.M)
        return conn.socket.getsockname()[0].encode('ascii') in addresses
    except Exception:
        return None


def main(argv=None):
    observers = {}
    conn = None
    result = {'status': 'unconfirmed', 'prerequisite': 'private-config-and-approved-services'}
    try:
        parser = wire.SafeParser(description=__doc__)
        parser.add_argument('--config-file', required=True)
        args = parser.parse_args(argv)
        config = wire.private_config(args.config_file)
        server = public_ipv4(config['server_ipv4'])
        target, credentials = wire.choose_server(wire.private_config(config['ice_config_file']),
            config.get('url_index', 0))
        if target[0] != 'turn' or target[1] != server:
            raise wire.CheckError()
        echo = {'ipv4': public_ipv4(config['echo_ipv4']), 'port': config['echo_port'],
                'source_ipv4': server, 'relay_min': config['relay_min'],
                'relay_max': config['relay_max'], 'token_hex': config['echo_token_hex']}
        if (echo['ipv4'] != server or not 1024 <= echo['port'] <= 65535 or
                not 1024 <= echo['relay_min'] <= echo['relay_max'] <= 65535 or
                echo['relay_min'] <= echo['port'] <= echo['relay_max'] or
                len(bytes.fromhex(echo['token_hex'])) != 32):
            raise wire.CheckError()
        if target[3] == 'udp':
            result['prerequisite'] = 'approved-capture-and-public-control-ready'
            expected = {side: observer_identity(side, interface, (server, target[2]))
                        for side, interface in (('mac', config['mac_interface']), ('vps', 'eth0'))}
            start_observers(config['observer_commands'], observers, time.monotonic() + 20, expected)
        # TCP control must remain usable when UDP public-control traffic is blocked.
        # No TCP capture attribution is claimed by this UDP-only implementation.
        result = {'status': 'unconfirmed', 'capture_scope': 'udp-only' if target[3] == 'udp' else 'unsupported-tcp',
                  'prerequisite': 'approved-live-turn-and-echo',
                  'route_interface_matches_capture': route_matches(server, config['mac_interface']),
                  'socket_family': 'AF_INET', 'socket_proxy_used': False,
                  'transparent_interception': 'unknown'}
        conn = DirectConnection(target, time.monotonic() + 8)
        result['socket_interface_matches_capture'] = socket_interface_matches(
            conn, config['mac_interface'])
        result['binding'] = wire.binding(conn, time.monotonic() + 8)['status']
        result['relay'] = relay_roundtrip(conn, credentials, echo, time.monotonic() + 15)
    except Exception:
        pass
    finally:
        captures = {}
        for side, observer in observers.items():
            try:
                captures[side] = observer.finish(time.monotonic() + 5)
            except Exception:
                captures[side] = {'status': 'unconfirmed', 'events': []}
            finally:
                observer.close()
        if conn:
            result['transactions'] = correlate(conn.events, captures, conn.transport)
            result['stale_datagrams_ignored'] = conn.ignored
            conn.close()
        result['captures'] = {side: cap['status'] for side, cap in captures.items()}
        result['protocol_status'] = ('confirmed' if (
            result.get('relay', {}).get('status') == 'relay-data-acknowledged' and
            result['relay'].get('teardown') == 'acknowledged') else 'unconfirmed')
        rows = result.get('transactions', [])
        result['correlation_status'] = ('unsupported-tcp' if conn and conn.transport == 'tcp' else
            'confirmed' if rows and {row['kind'] for row in rows} >= {SEND, DATA} and
                all(row.get(side) == 'observed' for row in rows for side in ('mac', 'vps'))
            else 'unconfirmed')
        if (result['protocol_status'] == 'confirmed' and
                result['correlation_status'] == 'confirmed' and
                result.get('route_interface_matches_capture') is True and
                result.get('socket_interface_matches_capture') is True):
            result['status'] = 'diagnostic-confirmed'
    print(json.dumps(result, sort_keys=True))
    return 0 if result['status'] == 'diagnostic-confirmed' else 1


if __name__ == '__main__':
    sys.exit(main())
