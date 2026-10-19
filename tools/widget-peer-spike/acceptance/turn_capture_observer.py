#!/usr/bin/env python3
"""Finite UDP-only PCAP observer for future approved local/SSH execution.

Private config: interface, server_ipv4, server_port, control_ipv4, control_port,
role (mac/vps), duration (default60, maximum90). Control must be an approved
public STUN endpoint distinct from the target. Emits READY only after tcpdump
reports listening, valid PCAP header, and captured control Binding request and
response. STOP on stdin finishes; deadline also stops. No raw packets/files,
addresses, credentials, payloads or raw transaction IDs leave this process.

Requires tcpdump and capture privilege. TCP capture is NOT supported/claimed.
"""
import json
import os
import re
import signal
import socket
import struct
import subprocess
import sys
import threading
import time

import stun_turn_check as wire
from correlated_turn_probe import DirectConnection, digest, public_ipv4, wait_for_stop, observer_identity


class PcapObserver:
    def __init__(self, server, control):
        self.server = server
        self.control = control
        self.events = []
        self.controls = set()
        self.header_ready = threading.Event()
        self.control_ready = threading.Event()
        self.invalid = False
        self.packet_count = 0
        self.byte_count = 0
        self.linktype = None

    def udp(self, frame):
        if self.linktype == 1:
            if len(frame) < 14:
                raise wire.CheckError()
            protocol = struct.unpack('!H', frame[12:14])[0]
            offset = 14
            for _ in range(2):
                if protocol not in (0x8100, 0x88a8):
                    break
                if len(frame) < offset + 4:
                    raise wire.CheckError()
                protocol = struct.unpack('!H', frame[offset + 2:offset + 4])[0]
                offset += 4
            if protocol != 0x0800:
                return None
            packet = frame[offset:]
        elif self.linktype == 113:
            if len(frame) < 16 or frame[14:16] != b'\x08\x00':
                return None
            packet = frame[16:]
        elif self.linktype == 276:
            if len(frame) < 20 or frame[:2] != b'\x08\x00':
                return None
            packet = frame[20:]
        elif self.linktype in (0, 108):
            if len(frame) < 4 or 2 not in (struct.unpack('<I', frame[:4])[0],
                                          struct.unpack('>I', frame[:4])[0]):
                return None
            packet = frame[4:]
        elif self.linktype in (12, 101, 228):
            packet = frame
        else:
            raise wire.CheckError()
        if len(packet) < 20 or packet[0] >> 4 != 4 or packet[9] != 17:
            return None
        header = (packet[0] & 15) * 4
        total = struct.unpack('!H', packet[2:4])[0]
        fragments = struct.unpack('!H', packet[6:8])[0]
        if fragments & 0x3fff or header < 20 or total > len(packet) or total < header + 8:
            raise wire.CheckError()
        source = socket.inet_ntoa(packet[12:16])
        target = socket.inet_ntoa(packet[16:20])
        udp = packet[header:total]
        source_port, target_port, length, _ = struct.unpack('!HHHH', udp[:8])
        if length < 8 or length != len(udp):
            raise wire.CheckError()
        return (source, source_port), (target, target_port), udp[8:]

    def packet(self, frame):
        decoded = self.udp(frame)
        if not decoded:
            return
        source, target, raw = decoded
        if len(raw) < 20:
            return
        kind, length, cookie, tx = struct.unpack('!HHI12s', raw[:20])
        if kind & 0xc000 or cookie != wire.COOKIE or length % 4 or length + 20 != len(raw):
            return
        tx_hash = digest(tx)
        if target == self.control and kind == wire.BINDING:
            self.controls.add((tx_hash, 'request'))
        elif source == self.control and kind == wire.BINDING + 0x100:
            # Validate the positive control's mapped-address framing as well.
            wire.Packet(raw, tx).xor_address(wire.XOR_MAPPED)
            self.controls.add((tx_hash, 'response'))
        if any((x, 'response') in self.controls for x, direction in self.controls
               if direction == 'request'):
            self.control_ready.set()
        direction = 'request' if target == self.server else 'response' if source == self.server else None
        if direction:
            if len(self.events) >= 256:
                raise wire.CheckError()
            self.events.append({'tx': tx_hash, 'kind': kind, 'direction': direction})
        if len(self.controls) > 32:
            raise wire.CheckError()

    def consume(self, stream):
        def exact(count):
            data = bytearray()
            while len(data) < count:
                chunk = stream.read(count - len(data))
                if not chunk:
                    if not data:
                        return None
                    raise wire.CheckError()
                data.extend(chunk)
            return bytes(data)

        try:
            header = exact(24)
            if header is None:
                raise wire.CheckError()
            magic = header[:4]
            if magic in (b'\xd4\xc3\xb2\xa1', b'\x4d\x3c\xb2\xa1'):
                endian = '<'
            elif magic in (b'\xa1\xb2\xc3\xd4', b'\xa1\xb2\x3c\x4d'):
                endian = '>'
            else:
                raise wire.CheckError()
            major, minor, _, _, snaplen, self.linktype = struct.unpack(endian + 'HHIIII', header[4:])
            if (major, minor) != (2, 4) or not 20 <= snaplen <= 65536 or self.linktype not in (
                    0, 1, 12, 101, 108, 113, 228, 276):
                raise wire.CheckError()
            self.header_ready.set()
            while True:
                record = exact(16)
                if record is None:
                    break
                _, _, included, original = struct.unpack(endian + 'IIII', record)
                self.packet_count += 1
                self.byte_count += included
                if (included != original or included > snaplen or included < 20 or
                        self.packet_count > 4096 or self.byte_count > 4 * 1024 * 1024):
                    raise wire.CheckError()
                frame = exact(included)
                if frame is None:
                    raise wire.CheckError()
                self.packet(frame)
        except Exception:
            self.invalid = True

    def valid(self, listening, dropped, exited):
        return (listening and self.header_ready.is_set() and self.control_ready.is_set()
                and not self.invalid and dropped == 0 and exited == 0)


def capture_filter(server, control):
    # Numeric validated endpoints only; BPF narrowly restricts both directions.
    return 'udp and ((host %s and port %d) or (host %s and port %d))' % (
        server[0], server[1], control[0], control[1])


def run(config):
    server = (public_ipv4(config['server_ipv4']), int(config['server_port']))
    control = (public_ipv4(config['control_ipv4']), int(config['control_port']))
    interface = config['interface']
    duration = float(config.get('duration', 60))
    if (server == control or not all(1 <= endpoint[1] <= 65535 for endpoint in (server, control)) or
            not isinstance(interface, str) or not re.fullmatch(r'[A-Za-z][A-Za-z0-9_.-]{0,31}', interface) or
            interface == 'any' or not 20 <= duration <= 90 or config['role'] not in ('mac', 'vps')):
        raise wire.CheckError()
    identity = observer_identity(config['role'], interface, server)
    observer = PcapObserver(server, control)
    listening = threading.Event()
    dropped = [None]
    stopped = threading.Event()
    interruptible = [False]
    process = None
    readers = []

    def cancel(signum, frame):
        stopped.set()
        if interruptible[0]:
            # Unwind once; subsequent signals must not interrupt child cleanup.
            interruptible[0] = False
            raise wire.CheckError()

    signals = (signal.SIGTERM, signal.SIGINT, signal.SIGHUP)
    previous = {kind: signal.signal(kind, cancel) for kind in signals}
    deadline = time.monotonic() + duration
    try:
        # Cancellation during spawn only records a request: do not lose the PID.
        process = subprocess.Popen(['tcpdump', '-n', '-U', '-s', '2048', '-i', interface,
            '-w', '-', capture_filter(server, control)], stdout=subprocess.PIPE,
            stderr=subprocess.PIPE, env={**os.environ, 'LC_ALL': 'C'})
        reader = threading.Thread(target=observer.consume, args=(process.stdout,), daemon=True)
        readers.append(reader)
        reader.start()

        def errors():
            try:
                for _ in range(32):
                    line = process.stderr.readline(4097)
                    if not line:
                        break
                    if len(line) > 4096:
                        observer.invalid = True
                        break
                    if b'listening on ' in line:
                        listening.set()
                    match = re.search(rb'^(\d+) packets dropped by kernel\s*$', line)
                    if match:
                        dropped[0] = int(match.group(1))
            except Exception:
                observer.invalid = True

        errors_thread = threading.Thread(target=errors, daemon=True)
        readers.append(errors_thread)
        errors_thread.start()
        threading.Thread(target=wait_for_stop, args=(stopped,), daemon=True).start()
        interruptible[0] = True
        if stopped.is_set() or not listening.wait(4):
            raise wire.CheckError()
        conn = DirectConnection(('stun', *control, 'udp'), time.monotonic() + 5)
        try:
            wire.binding(conn, time.monotonic() + 5)
            control_tx = conn.events[0]['tx']
        finally:
            conn.close()
        control_deadline = time.monotonic() + 3
        while not all((control_tx, direction) in observer.controls
                      for direction in ('request', 'response')):
            if time.monotonic() >= control_deadline or observer.invalid or stopped.is_set():
                raise wire.CheckError()
            time.sleep(0.01)
        if not observer.header_ready.is_set() or observer.invalid or stopped.is_set():
            raise wire.CheckError()
        print(json.dumps({'status': 'READY', 'capture': 'udp-only',
                          'control': 'captured-request-response', **identity}), flush=True)
        stopped.wait(max(0, deadline - time.monotonic()))
    except Exception:
        observer.invalid = True
    finally:
        interruptible[0] = False
        if process is not None:
            if process.poll() is None:
                process.send_signal(signal.SIGINT)
            try:
                process.wait(timeout=3)
            except subprocess.TimeoutExpired:
                process.kill()
                process.wait(timeout=2)
                observer.invalid = True
            for reader in readers:
                reader.join(timeout=2)
                if reader.is_alive():
                    observer.invalid = True
            process.stdout.close()
            process.stderr.close()
        for kind, handler in previous.items():
            signal.signal(kind, handler)
    valid = process is not None and observer.valid(listening.is_set(), dropped[0], process.returncode)
    return {'status': 'capture-valid' if valid else 'unconfirmed', **identity,
            'capture': 'udp-only', 'control_confirmed': observer.control_ready.is_set(),
            'events': observer.events if valid else []}


def main(argv=None):
    try:
        parser = wire.SafeParser(description=__doc__)
        parser.add_argument('--config-file', required=True)
        args = parser.parse_args(argv)
        result = run(wire.private_config(args.config_file))
    except Exception:
        result = {'status': 'unconfirmed', 'prerequisite': 'approved-capture-and-public-control',
                  'events': []}
    print(json.dumps(result, sort_keys=True), flush=True)
    return 0 if result['status'] == 'capture-valid' else 1


if __name__ == '__main__':
    sys.exit(main())
