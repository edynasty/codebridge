"""Synthetic wire/PCAP regressions only; NEVER live/public TURN acceptance."""
import contextlib
import hashlib
import hmac
import io
import json
from pathlib import Path
import socket
import os
import signal
import subprocess
import struct
import sys
import threading
import time
import tempfile
import unittest
from unittest.mock import patch

import correlated_turn_probe as probe
import stun_turn_check as wire
import turn_capture_observer as capture
import turn_public_echo as echo

CREDS = ('fixture-user', 'fixture-password')
REALM = b'fixture.invalid'
NONCE = b'fixture-nonce'
TOKEN = bytes(range(32))


def signed(kind, tx, attrs, key):
    # Independent integrity construction, not the production message generator.
    body = b''.join(struct.pack('!HH', k, len(v)) + v + b'\0' * (-len(v) % 4)
                    for k, v in attrs)
    header = struct.pack('!HHI12s', kind, len(body) + 24, wire.COOKIE, tx)
    return header + body + struct.pack('!HH', wire.MI, 20) + hmac.new(
        key, header + body, hashlib.sha1).digest()


def read_exact(sock, count):
    result = bytearray()
    while len(result) < count:
        value = sock.recv(count - len(result))
        if not value:
            raise EOFError()
        result.extend(value)
    return bytes(result)


class SyntheticTurn:
    """Actual isolated socket peer verifies permission, relay bytes and teardown."""
    def __init__(self, transport, outcome='success', stale=False):
        self.transport, self.outcome, self.stale = transport, outcome, stale
        self.socket = socket.socket(socket.AF_INET,
            socket.SOCK_DGRAM if transport == 'udp' else socket.SOCK_STREAM)
        self.socket.bind(('127.0.0.1', 0))
        self.socket.settimeout(2)
        if transport == 'tcp':
            self.socket.listen(1)
        self.port = self.socket.getsockname()[1]
        self.methods = []
        self.payloads = []
        self.error = None
        self.allocation_active = False
        self.thread = threading.Thread(target=self.run, daemon=True)
        self.thread.start()

    def run(self):
        channel = self.socket
        try:
            if self.transport == 'tcp':
                channel, _ = self.socket.accept()
                channel.settimeout(2)
            key = hashlib.md5(CREDS[0].encode() + b':' + REALM + b':' + CREDS[1].encode()).digest()
            challenged = False
            for _ in range(8):
                if self.transport == 'udp':
                    request, peer = channel.recvfrom(65536)
                else:
                    header = read_exact(channel, 20)
                    request = header + read_exact(channel, struct.unpack('!H', header[2:4])[0])
                kind, _, _, tx = struct.unpack('!HHI12s', request[:20])
                self.methods.append(kind)
                authenticated = challenged and kind not in (probe.SEND, wire.BINDING)
                packet = wire.Packet(request, tx, key if authenticated else None,
                                     require_integrity=authenticated)
                if kind == wire.BINDING:
                    response = wire.message(kind + 0x100, tx, [
                        (wire.XOR_MAPPED, probe.xor_peer('127.0.0.1', 53000))])
                elif kind == wire.ALLOCATE and not challenged:
                    challenged = True
                    response = wire.message(wire.ALLOCATE + 0x110, tx, [
                        (wire.ERROR, b'\0\0\4\1'), (wire.REALM, REALM), (wire.NONCE, NONCE)])
                elif kind == wire.ALLOCATE:
                    assert packet.required(wire.REQUESTED_TRANSPORT) == b'\x11\0\0\0'
                    self.allocation_active = True
                    response = signed(kind + 0x100, tx, [
                        (wire.XOR_RELAYED, probe.xor_peer('127.0.0.1', 61001)),
                        (wire.LIFETIME, struct.pack('!I', 600))], key)
                    if self.outcome in ('lost-allocate', 'lost-allocate-and-cleanup'):
                        continue
                    if self.outcome == 'corrupt-allocate':
                        response = response[:-1] + bytes([response[-1] ^ 1])
                elif kind == probe.PERMISSION:
                    assert probe.decoded_peer(packet, probe.XOR_PEER) == ('127.0.0.1', 62000)
                    response = signed(kind + 0x100, tx, [], key)
                    if self.outcome == 'unsigned-permission':
                        response = wire.message(kind + 0x100, tx)
                elif kind == probe.SEND:
                    payload = packet.required(probe.PAYLOAD)
                    assert len(payload) == 64 and payload[:32] == TOKEN
                    self.payloads.append(payload)
                    address = '127.0.0.2' if self.outcome == 'wrong-peer' else '127.0.0.1'
                    value = payload[:-1] + bytes([payload[-1] ^ 1]) if (
                        self.outcome == 'wrong-payload') else payload
                    response = wire.message(probe.DATA, b'd' * 12, [
                        (probe.XOR_PEER, probe.xor_peer(address, 62000)), (probe.PAYLOAD, value)])
                elif kind == wire.REFRESH:
                    assert packet.required(wire.LIFETIME) == b'\0' * 4
                    self.allocation_active = False
                    if self.outcome == 'lost-allocate-and-cleanup':
                        break
                    response = signed(kind + 0x100, tx, [(wire.LIFETIME, b'\0' * 4)], key)
                else:
                    raise AssertionError('Unexpected protocol method')
                if self.transport == 'udp':
                    if self.stale:
                        # A prior transaction must not poison current auth or Refresh(0).
                        channel.sendto(response[:8] + b'z' * 12 + response[20:], peer)
                    channel.sendto(response, peer)
                else:
                    # Split every STUN frame across header and attribute boundaries.
                    for start, end in ((0, 3), (3, 13), (13, 19), (19, 27), (27, len(response))):
                        channel.sendall(response[start:end])
                if kind == wire.REFRESH or (kind == wire.BINDING and self.outcome == 'binding-only'):
                    break
        except Exception as failure:
            self.error = failure
        finally:
            if channel is not self.socket:
                channel.close()
            self.socket.close()

    def close(self):
        self.thread.join(timeout=3)
        if self.thread.is_alive():
            self.socket.close()
            raise AssertionError('Synthetic peer did not finish')
        if self.error:
            raise self.error


class RelayTests(unittest.TestCase):
    def run_peer(self, transport='udp', outcome='success', stale=False):
        peer = SyntheticTurn(transport, outcome, stale)
        connection = probe.DirectConnection(('turn', '127.0.0.1', peer.port, transport),
                                             time.monotonic() + 2)
        try:
            result = probe.relay_roundtrip(connection, CREDS,
                {'ipv4': '127.0.0.1', 'port': 62000, 'source_ipv4': '127.0.0.1',
                 'relay_min': 61000, 'relay_max': 61063, 'token_hex': TOKEN.hex()},
                time.monotonic() + 0.5, cleanup_timeout=1)
        finally:
            connection.close()
            peer.close()
        return peer, connection, result

    def test_udp_and_fragmented_tcp_relay_udp_permission_echo_refresh(self):
        for transport in ('udp', 'tcp'):
            with self.subTest(transport=transport):
                peer, connection, result = self.run_peer(transport)
                self.assertEqual(result['status'], 'relay-data-acknowledged')
                self.assertEqual(result['relay_transport'], 'udp')
                self.assertTrue(result['permission'] and result['echo'])
                self.assertEqual(result['teardown'], 'acknowledged')
                self.assertEqual(peer.methods, [wire.ALLOCATE, wire.ALLOCATE,
                    probe.PERMISSION, probe.SEND, wire.REFRESH])
                encoded = json.dumps({'result': result, 'events': connection.events})
                self.assertNotIn(TOKEN.hex(), encoded)
                self.assertNotIn(CREDS[0], encoded)
                self.assertNotIn('127.0.0.1', encoded)
                self.assertNotIn(peer.payloads[0].hex(), encoded)

    def test_stale_datagrams_do_not_break_allocate_or_refresh_zero(self):
        _, connection, result = self.run_peer(stale=True)
        self.assertEqual(result['teardown'], 'acknowledged')
        self.assertEqual(result['status'], 'relay-data-acknowledged')
        self.assertGreaterEqual(connection.ignored, 4)

    def test_wrong_echo_peer_payload_and_unsigned_permission_fail_with_cleanup(self):
        for outcome in ('wrong-peer', 'wrong-payload', 'unsigned-permission'):
            with self.subTest(outcome=outcome):
                peer, _, result = self.run_peer(outcome=outcome)
                self.assertEqual(result['status'], 'unconfirmed')
                self.assertFalse(result['echo'])
                self.assertEqual(result['teardown'], 'acknowledged')
                self.assertEqual(peer.methods[-1], wire.REFRESH)

    def test_payloads_are_unique_between_allocations(self):
        first, _, _ = self.run_peer()
        second, _, _ = self.run_peer()
        self.assertNotEqual(first.payloads[0], second.payloads[0])

    def test_uncertain_authenticated_allocate_still_deallocates_without_claiming_success(self):
        for outcome in ('lost-allocate', 'corrupt-allocate'):
            peer, _, result = self.run_peer(outcome=outcome)
            self.assertEqual(result['status'], 'unconfirmed')
            self.assertEqual(result['teardown'], 'acknowledged')
            self.assertFalse(result['permission'])
            self.assertFalse(result['echo'])
            self.assertFalse(peer.allocation_active)
            self.assertEqual(peer.methods, [wire.ALLOCATE, wire.ALLOCATE, wire.REFRESH])

    def test_lost_allocation_and_cleanup_replies_remain_unconfirmed_and_bounded(self):
        start = time.monotonic()
        peer, _, result = self.run_peer(outcome='lost-allocate-and-cleanup')
        self.assertEqual(result['status'], 'unconfirmed')
        self.assertEqual(result['teardown'], 'unconfirmed')
        self.assertFalse(peer.allocation_active)
        self.assertEqual(peer.methods[-1], wire.REFRESH)
        self.assertLess(time.monotonic() - start, 3)


SERVER = ('198.51.100.1', 3478)
CONTROL = ('203.0.113.1', 3478)
CLIENT = ('192.0.2.1', 53000)
TX = bytes(range(12))


def frame(source, target, payload, linktype=1):
    udp = struct.pack('!HHHH', source[1], target[1], 8 + len(payload), 0) + payload
    ip = struct.pack('!BBHHHBBH4s4s', 0x45, 0, 20 + len(udp), 0, 0, 64, 17, 0,
                     socket.inet_aton(source[0]), socket.inet_aton(target[0])) + udp
    if linktype == 1:
        return b'\0' * 12 + b'\x08\x00' + ip
    if linktype == 113:
        return b'\0' * 14 + b'\x08\x00' + ip
    if linktype == 276:
        return b'\x08\x00' + b'\0' * 18 + ip
    return ip


def pcap(frames, linktype=1, endian='<', truncate=False):
    result = struct.pack(endian + 'IHHIIII', 0xa1b2c3d4, 2, 4, 0, 0, 2048, linktype)
    for packet in frames:
        result += struct.pack(endian + 'IIII', 0, 0, len(packet), len(packet) + int(truncate)) + packet
    return result


def controls():
    return [frame(CLIENT, CONTROL, wire.message(wire.BINDING, TX)),
            frame(CONTROL, CLIENT, wire.message(wire.BINDING + 0x100, TX,
                [(wire.XOR_MAPPED, probe.xor_peer(*CLIENT))]))]


class CaptureTests(unittest.TestCase):
    def observe(self, data):
        observer = capture.PcapObserver(SERVER, CONTROL)
        observer.consume(io.BytesIO(data))
        return observer

    def test_request_response_hashes_survive_endian_and_link_framing(self):
        for linktype in (1, 113, 276, 101):
            for endian in ('<', '>'):
                payloads = [wire.message(wire.BINDING, TX),
                    wire.message(wire.BINDING + 0x100, TX,
                                 [(wire.XOR_MAPPED, probe.xor_peer(*CLIENT))])]
                frames = [frame(CLIENT, CONTROL, payloads[0], linktype),
                    frame(CONTROL, CLIENT, payloads[1], linktype),
                    frame(CLIENT, SERVER, payloads[0], linktype),
                    frame(SERVER, CLIENT, payloads[1], linktype)]
                observer = self.observe(pcap(frames, linktype, endian))
                self.assertTrue(observer.valid(True, 0, 0))
                self.assertEqual([event['direction'] for event in observer.events], ['request', 'response'])
                self.assertTrue(all(event['tx'] == probe.digest(TX) for event in observer.events))
                self.assertNotIn(SERVER[0], json.dumps(observer.events))

    def test_zero_missing_control_truncated_and_dropped_capture_never_valid(self):
        for data in (pcap([]), pcap(controls()[:1]), pcap(controls(), truncate=True),
                     pcap(controls())[:-1], b'not a pcap'):
            self.assertFalse(self.observe(data).valid(True, 0, 0))
        observer = self.observe(pcap(controls()))
        for args in ((False, 0, 0), (True, None, 0), (True, 1, 0), (True, 0, 1)):
            self.assertFalse(observer.valid(*args))

    def test_unrelated_control_response_transaction_is_not_readiness(self):
        frames = controls()
        frames[1] = frame(CONTROL, CLIENT, wire.message(wire.BINDING + 0x100, b'x' * 12,
            [(wire.XOR_MAPPED, probe.xor_peer(*CLIENT))]))
        self.assertFalse(self.observe(pcap(frames)).control_ready.is_set())

    def test_invalid_capture_yields_unconfirmed_not_negative_missing(self):
        event = {'tx': probe.digest(TX), 'kind': wire.BINDING, 'direction': 'request'}
        response = {**event, 'kind': wire.BINDING + 0x100, 'direction': 'response'}
        captures = {'mac': {'status': 'capture-valid', 'events': [event]},
                    'vps': {'status': 'unconfirmed', 'events': []}}
        rows = probe.correlate([event, response], captures, 'udp')
        self.assertEqual(rows[0]['mac'], 'observed')
        self.assertEqual(rows[1]['mac'], 'missing')
        self.assertEqual(rows[0]['vps'], 'unconfirmed')
        self.assertEqual(probe.correlate([event], captures, 'tcp')[0]['mac'], 'unconfirmed')

    def test_send_and_data_require_exact_independent_capture_events(self):
        send = {'tx': 'fresh-send', 'kind': probe.SEND, 'direction': 'request'}
        data = {'tx': 'fresh-data', 'kind': probe.DATA, 'direction': 'response'}
        captures = {side: {'status': 'capture-valid', 'events': []} for side in ('mac', 'vps')}
        rows = probe.correlate([send, data], captures, 'udp')
        self.assertTrue(all(row[side] == 'missing' for row in rows for side in captures))
        for capture_result in captures.values():
            capture_result['events'] = [send, data]
        rows = probe.correlate([send, data], captures, 'udp')
        self.assertTrue(all(row[side] == 'observed' for row in rows for side in captures))
        captures['vps']['events'] = [send, {**data, 'kind': probe.SEND}]
        self.assertEqual(probe.correlate([data], captures, 'udp')[0]['vps'], 'missing')

    def test_memory_budget_rejects_flood_and_oversized_record(self):
        observer = self.observe(pcap(controls() + [frame(CLIENT, SERVER,
            wire.message(wire.BINDING, TX))] * 257))
        self.assertTrue(observer.invalid)
        oversized = pcap([]) + struct.pack('<IIII', 0, 0, 65537, 65537)
        self.assertTrue(self.observe(oversized).invalid)


class ObserverReadinessTests(unittest.TestCase):
    def test_both_subprocesses_start_before_waiting_and_stop_is_acknowledged(self):
        barrier = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
        barrier.bind(('127.0.0.1', 0))
        barrier.settimeout(3)
        port = barrier.getsockname()[1]
        errors = []

        def release_pair():
            try:
                peers = [barrier.recvfrom(32)[1] for _ in range(2)]
                for peer in peers:
                    barrier.sendto(b'GO', peer)
            except Exception as failure:
                errors.append(failure)

        release = threading.Thread(target=release_pair, daemon=True)
        release.start()
        # A serial spawn-then-wait implementation deadlocks this real barrier.
        script = '''import json,socket,sys
s=socket.socket(socket.AF_INET,socket.SOCK_DGRAM)
s.settimeout(3)
s.sendto(b"START",("127.0.0.1",int(sys.argv[1])))
assert s.recv(8)==b"GO"
s.close()
identity=json.loads(sys.argv[2])
print(json.dumps({"status":"READY","capture":"udp-only", "control":"captured-request-response",**identity}),flush=True)
assert sys.stdin.readline()=="STOP\\n"
print(json.dumps({"status":"capture-valid","events":[],**identity}),flush=True)
'''
        observers = {}
        try:
            expected = {side: probe.observer_identity(side, iface, SERVER)
                        for side, iface in (('mac', 'en0'), ('vps', 'eth0'))}
            commands = {side: [sys.executable, '-c', script, str(port), json.dumps(identity)]
                        for side, identity in expected.items()}
            probe.start_observers(commands, observers, time.monotonic() + 5, expected)
            for observer in observers.values():
                self.assertEqual(observer.finish(time.monotonic() + 3)['status'], 'capture-valid')
        finally:
            for observer in observers.values():
                observer.close()
            release.join(timeout=4)
            barrier.close()
        self.assertFalse(errors)
        self.assertFalse(release.is_alive())

    def test_no_control_ready_and_banner_output_fail_closed(self):
        for output in ('SSH banner', json.dumps({'status': 'unconfirmed'}),
                       json.dumps({'status': 'READY', 'capture': 'tcp'}),
                       json.dumps({'status': 'READY', 'capture': 'udp-only'})):
            observer = probe.Observer([sys.executable, '-c', 'import sys;print(sys.argv[1])', output],
                                      probe.observer_identity('mac', 'en0', SERVER))
            try:
                with self.assertRaises(wire.CheckError):
                    observer.ready(time.monotonic() + 3)
            finally:
                observer.close()

    def test_miswired_role_or_interface_and_final_provenance_drift_fail_closed(self):
        expected = probe.observer_identity('vps', 'eth0', SERVER)
        for observed in (probe.observer_identity('mac', 'en0', SERVER),
                         probe.observer_identity('vps', 'en0', SERVER)):
            ready = {'status': 'READY', 'capture': 'udp-only',
                     'control': 'captured-request-response', **observed}
            observer = probe.Observer([sys.executable, '-c', 'import sys;print(sys.argv[1])',
                                       json.dumps(ready)], expected)
            try:
                with self.assertRaises(wire.CheckError):
                    observer.ready(time.monotonic() + 3)
            finally:
                observer.close()
        ready = {'status': 'READY', 'capture': 'udp-only',
                 'control': 'captured-request-response', **expected}
        final = {'status': 'capture-valid', 'events': [], **expected, 'interface': 'en0'}
        script = 'import sys;print(sys.argv[1],flush=True);sys.stdin.readline();print(sys.argv[2],flush=True)'
        observer = probe.Observer([sys.executable, '-c', script, json.dumps(ready), json.dumps(final)], expected)
        try:
            observer.ready(time.monotonic() + 3)
            self.assertEqual(observer.finish(time.monotonic() + 3)['status'], 'unconfirmed')
        finally:
            observer.close()

    def test_wrapper_term_and_ssh_hangup_reap_owned_capture_child(self):
        fake = r'''import os,socket,sys,time,struct
s=socket.socket(socket.AF_INET,socket.SOCK_DGRAM)
s.sendto(str(os.getpid()).encode(),("127.0.0.1",int(sys.argv[1])))
s.close()
sys.stderr.write("listening on fixture\n");sys.stderr.flush()
sys.stdout.buffer.write(struct.pack("<IHHIIII",0xa1b2c3d4,2,4,0,0,2048,1))
sys.stdout.buffer.flush()
time.sleep(60)
'''
        for termination in (signal.SIGTERM, signal.SIGHUP):
            rendezvous = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
            rendezvous.bind(('127.0.0.1', 0))
            rendezvous.settimeout(5)
            script = ('import sys,time,json\n'
                      'sys.path.insert(0,' + repr(str(Path(capture.__file__).parent)) + ')\n'
                      'import turn_capture_observer as c\n'
                      'old=c.subprocess.Popen\n'
                      'code=' + repr(fake) + '\n'
                      'c.subprocess.Popen=lambda argv,**kw:old([sys.executable,"-c",code,sys.argv[1]],**kw)\n'
                      'c.DirectConnection=lambda *args:time.sleep(60)\n'
                      'result=c.run({"interface":"fixture0","server_ipv4":"8.8.8.8",'
                      '"server_port":3478,"control_ipv4":"1.1.1.1","control_port":3478,'
                      '"role":"mac","duration":20})\n'
                      'print(json.dumps(result),flush=True)\n')
            observer = probe.Observer([sys.executable, '-c', script,
                str(rendezvous.getsockname()[1])], probe.observer_identity('mac', 'fixture0', ('8.8.8.8', 3478)))
            owned_pid = None
            try:
                owned_pid = int(rendezvous.recvfrom(64)[0])
                if termination == signal.SIGHUP:
                    observer.process.send_signal(termination)
                    observer.process.wait(timeout=12)
                observer.close()
                with self.assertRaises(ProcessLookupError):
                    os.kill(owned_pid, 0)
            finally:
                observer.close()
                if owned_pid is not None:
                    try:
                        os.kill(owned_pid, signal.SIGTERM)
                    except ProcessLookupError:
                        pass
                rendezvous.close()


class EchoTests(unittest.TestCase):
    def test_real_udp_echo_accepts_only_token_source_range_and_exact_size(self):
        server = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
        server.bind(('127.0.0.1', 0))
        client = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
        client.bind(('127.0.0.1', 0))
        client.settimeout(0.05)
        port = client.getsockname()[1]
        stopped = threading.Event()
        results = []
        thread = threading.Thread(target=lambda: results.append(echo.serve(server,
            '127.0.0.1', port, port, TOKEN, time.monotonic() + 2, stopped)))
        thread.start()
        try:
            for bad in (b'a' * 64, TOKEN + b'a' * 31, TOKEN + b'a' * 33):
                client.sendto(bad, server.getsockname())
                with self.assertRaises(socket.timeout):
                    client.recv(128)
            good = TOKEN + b'a' * 32
            client.sendto(good, server.getsockname())
            self.assertEqual(client.recv(128), good)
        finally:
            stopped.set()
            thread.join(timeout=3)
            client.close()
            server.close()
        self.assertFalse(thread.is_alive())
        self.assertEqual(results[0]['echoed'], 1)

    def test_real_udp_wrong_source_and_outside_relay_range_are_silent(self):
        for wrong_source in (True, False):
            server = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
            server.bind(('127.0.0.1', 0))
            client = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
            client.bind(('127.0.0.1', 0))
            client.settimeout(0.1)
            port = client.getsockname()[1]
            low = high = port if wrong_source else (port + 1 if port < 65535 else port - 1)
            stopped = threading.Event()
            results = []
            thread = threading.Thread(target=lambda: results.append(echo.serve(server,
                '127.0.0.2' if wrong_source else '127.0.0.1', low, high,
                TOKEN, time.monotonic() + 2, stopped)))
            thread.start()
            try:
                client.sendto(TOKEN + b'a' * 32, server.getsockname())
                with self.assertRaises(socket.timeout):
                    client.recv(128)
            finally:
                stopped.set()
                thread.join(timeout=3)
                client.close()
                server.close()
            self.assertFalse(thread.is_alive())
            self.assertEqual(results[0], {'received': 1, 'echoed': 0})

    def test_private_peer_policy_is_not_relaxed(self):
        config = {'bind_ipv4': '8.8.8.8', 'source_ipv4': '8.8.8.8', 'port': 62000,
                  'relay_min': 61000, 'relay_max': 61063, 'token_hex': TOKEN.hex()}
        self.assertEqual(echo.validate(config)[2], 62000)
        for changes in ({'bind_ipv4': '127.0.0.1'}, {'source_ipv4': '10.0.0.1'},
                        {'port': 61001}, {'token_hex': '00'}, {'duration': 91}):
            with self.assertRaises(wire.CheckError):
                echo.validate({**config, **changes})


class TCPControlTests(unittest.TestCase):
    def test_stun_url_over_fragmented_tcp_acknowledges_binding(self):
        peer = SyntheticTurn('tcp', outcome='binding-only')
        connection = wire.Connection(wire.endpoint(f'stun:127.0.0.1:{peer.port}?transport=tcp'),
                                     time.monotonic() + 2)
        try:
            result = wire.binding(connection, time.monotonic() + 2)
            self.assertEqual(result['status'], 'binding-acknowledged')
            self.assertEqual(result['transport'], 'tcp')
            self.assertEqual(peer.methods, [wire.BINDING])
        finally:
            connection.close()
            peer.close()

    def test_tcp_protocol_remains_usable_without_udp_capture_controls(self):
        peer = SyntheticTurn('tcp')
        try:
            with tempfile.TemporaryDirectory() as directory:
                ice = Path(directory) / 'ice.json'
                ice.write_text(json.dumps({'iceServers': [{
                    'urls': f'turn:127.0.0.1:{peer.port}?transport=tcp',
                    'username': CREDS[0], 'credential': CREDS[1]}]}))
                ice.chmod(0o600)
                config = Path(directory) / 'probe.json'
                config.write_text(json.dumps({'ice_config_file': str(ice),
                    'server_ipv4': '127.0.0.1', 'echo_ipv4': '127.0.0.1',
                    'echo_port': 62000, 'echo_token_hex': TOKEN.hex(),
                    'relay_min': 61000, 'relay_max': 61063, 'mac_interface': 'lo0'}))
                config.chmod(0o600)
                output = io.StringIO()
                # Only the isolated fixture permits loopback; production does not.
                with patch.object(probe, 'public_ipv4', lambda value: value), contextlib.redirect_stdout(output):
                    exit_code = probe.main(['--config-file', str(config)])
                result = json.loads(output.getvalue())
                self.assertEqual(result['protocol_status'], 'confirmed')
                self.assertEqual(result['binding'], 'binding-acknowledged')
                self.assertEqual(peer.methods[0], wire.BINDING)
                self.assertEqual(result['relay']['teardown'], 'acknowledged')
                self.assertEqual(result['correlation_status'], 'unsupported-tcp')
                self.assertEqual(result['captures'], {})
                self.assertEqual(exit_code, 1)  # Never claim full correlated success.
                self.assertEqual(peer.methods[-1], wire.REFRESH)
        finally:
            peer.close()


class StopReaderTests(unittest.TestCase):
    def child(self, tail):
        script = ('import threading,time\n'
                  'from correlated_turn_probe import wait_for_stop\n'
                  'event=threading.Event()\n'
                  'threading.Thread(target=wait_for_stop,args=(event,),daemon=True).start()\n'
                  'print("READY",flush=True)\n' + tail)
        return subprocess.Popen([sys.executable, '-c', script],
            cwd=str(Path(probe.__file__).parent),
            stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.PIPE)

    def test_deadline_exit_with_controller_stdin_open_does_not_abort(self):
        child = self.child('time.sleep(0.2)\n')
        try:
            self.assertEqual(child.stdout.readline(), b'READY\n')
            # Keep the writer open: a buffered daemon reader used to abort exit.
            self.assertEqual(child.wait(timeout=4), 0)
        finally:
            child.kill() if child.poll() is None else None
            child.communicate(timeout=2)

    def test_fragmented_stop_and_controller_eof_stop_the_reader(self):
        for eof in (False, True):
            child = self.child('print(event.wait(2),flush=True)\n')
            try:
                self.assertEqual(child.stdout.readline(), b'READY\n')
                if eof:
                    child.stdin.close()
                    child.stdin = None
                else:
                    child.stdin.write(b'ST')
                    child.stdin.flush()
                    child.stdin.write(b'OP\n')
                    child.stdin.flush()
                output, _ = child.communicate(timeout=4)
                self.assertEqual(output, b'True\n')
                self.assertEqual(child.returncode, 0)
            finally:
                if child.poll() is None:
                    child.kill()
                    child.communicate(timeout=2)


if __name__ == '__main__':
    unittest.main()
