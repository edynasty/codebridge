#!/usr/bin/env python3
"""Finite STUN reachability / TURN allocation checks; never WebRTC pair evidence."""
import argparse
import hashlib
import hmac
import ipaddress
import json
import os
import queue
import secrets
import socket
import stat
import struct
import sys
import threading
import time
import urllib.parse

COOKIE = 0x2112A442
BINDING = 0x0001
ALLOCATE = 0x0003
REFRESH = 0x0004
MI = 0x0008
ERROR = 0x0009
LIFETIME = 0x000D
XOR_RELAYED = 0x0016
XOR_MAPPED = 0x0020
USERNAME = 0x0006
REALM = 0x0014
NONCE = 0x0015
REQUESTED_TRANSPORT = 0x0019
FINGERPRINT = 0x8028


class CheckError(Exception):
    """Intentionally carries no remote or private data."""


def attribute(kind, value):
    return struct.pack("!HH", kind, len(value)) + value + b"\0" * (-len(value) % 4)


def message(kind, tx, attrs=(), key=None):
    body = b"".join(attribute(k, v) for k, v in attrs)
    length = len(body) + (24 if key is not None else 0)
    header = struct.pack("!HHI12s", kind, length, COOKIE, tx)
    if key is not None:
        body += attribute(MI, hmac.new(key, header + body, hashlib.sha1).digest())
    return header + body


class Packet:
    def __init__(self, raw, tx, key=None, require_integrity=False):
        if len(raw) < 20:
            raise CheckError()
        self.kind, length, cookie, actual_tx = struct.unpack("!HHI12s", raw[:20])
        if (self.kind & 0xC000 or cookie != COOKIE or actual_tx != tx
                or length % 4 or len(raw) != length + 20):
            raise CheckError()
        self.attrs = {}
        pos = 20
        integrity_seen = False
        while pos < len(raw):
            if pos + 4 > len(raw):
                raise CheckError()
            kind, size = struct.unpack("!HH", raw[pos:pos + 4])
            end = pos + 4 + size
            padded_end = end + (-size % 4)
            if padded_end > len(raw) or kind in self.attrs:
                raise CheckError()
            if integrity_seen and kind != FINGERPRINT:
                # Attributes after MI are not authenticated; never consume them.
                raise CheckError()
            value = raw[pos + 4:end]
            if kind == MI:
                if size != 20 or key is None:
                    raise CheckError()
                adjusted = raw[:2] + struct.pack("!H", end - 20) + raw[4:pos]
                expected = hmac.new(key, adjusted, hashlib.sha1).digest()
                if not hmac.compare_digest(expected, value):
                    raise CheckError()
                integrity_seen = True
            if kind == FINGERPRINT:
                import zlib
                if size != 4 or padded_end != len(raw):
                    raise CheckError()
                expected = (zlib.crc32(raw[:pos]) & 0xFFFFFFFF) ^ 0x5354554E
                if struct.unpack("!I", value)[0] != expected:
                    raise CheckError()
            self.attrs[kind] = value
            pos = padded_end
        if require_integrity and not integrity_seen:
            raise CheckError()
        self.tx = tx

    def required(self, kind):
        if kind not in self.attrs:
            raise CheckError()
        return self.attrs[kind]

    def error_code(self):
        value = self.required(ERROR)
        if (len(value) < 4 or value[:2] != b"\0\0" or value[2] & 0xF8
                or value[2] not in range(3, 7) or value[3] > 99):
            raise CheckError()
        return value[2] * 100 + value[3]

    def xor_address(self, kind):
        value = self.required(kind)
        if len(value) < 4 or value[0] != 0:
            raise CheckError()
        family = value[1]
        if (family == 1 and len(value) != 8) or (family == 2 and len(value) != 20):
            raise CheckError()
        if family not in (1, 2):
            raise CheckError()
        port = struct.unpack("!H", value[2:4])[0] ^ (COOKIE >> 16)
        if not port:
            raise CheckError()
        mask = struct.pack("!I", COOKIE) + self.tx
        decoded = bytes(a ^ b for a, b in zip(value[4:], mask))
        ipaddress.ip_address(decoded)
        return "ipv4" if family == 1 else "ipv6"


def endpoint(url):
    if not isinstance(url, str) or len(url) > 2048:
        raise CheckError()
    scheme, sep, rest = url.partition(":")
    if not sep or scheme not in ("stun", "turn") or rest.startswith("//"):
        raise CheckError()
    parsed = urllib.parse.urlsplit("//" + rest)
    if (not parsed.hostname or parsed.username is not None or parsed.password is not None
            or parsed.path or parsed.fragment):
        raise CheckError()
    params = urllib.parse.parse_qs(parsed.query, strict_parsing=True)
    if any(k != "transport" for k in params) or len(params.get("transport", [])) > 1:
        raise CheckError()
    transport = params.get("transport", ["udp"])[0]
    if transport not in ("udp", "tcp"):
        raise CheckError()
    port = 3478 if parsed.port is None else parsed.port
    if not 1 <= port <= 65535:
        raise CheckError()
    return scheme, parsed.hostname, port, transport


def private_config(path):
    parent, name = os.path.split(os.path.abspath(path))
    directory = os.open(parent, os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW)
    try:
        directory_info = os.fstat(directory)
        if (stat.S_IMODE(directory_info.st_mode) != 0o700
                or directory_info.st_uid != os.getuid()):
            raise CheckError()
        fd = os.open(name, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK, dir_fd=directory)
        try:
            info = os.fstat(fd)
            if (not stat.S_ISREG(info.st_mode) or stat.S_IMODE(info.st_mode) != 0o600
                    or info.st_size > 65536 or info.st_uid != os.getuid()):
                raise CheckError()
            with os.fdopen(fd, "rb", closefd=False) as source:
                raw = source.read(65537)
            if len(raw) > 65536:
                raise CheckError()
            return json.loads(raw)
        finally:
            os.close(fd)
    finally:
        os.close(directory)


def choose_server(config, index):
    if not isinstance(config, dict) or not isinstance(config.get("iceServers"), list):
        raise CheckError()
    choices = []
    for server in config["iceServers"]:
        if not isinstance(server, dict):
            raise CheckError()
        urls = server.get("urls")
        if isinstance(urls, str):
            urls = [urls]
        if not isinstance(urls, list) or not all(isinstance(u, str) for u in urls):
            raise CheckError()
        choices.extend((url, server) for url in urls)
    if index < 0 or index >= len(choices):
        raise CheckError()
    url, server = choices[index]
    target = endpoint(url)
    if target[0] == "stun":
        return target, None
    username, password = server.get("username"), server.get("credential")
    if (not isinstance(username, str) or not isinstance(password, str)
            or not username or not password or len(username.encode()) > 512
            or len(password.encode()) > 4096):
        raise CheckError()
    return target, (username, password)


def remaining(deadline):
    duration = deadline - time.monotonic()
    if duration <= 0:
        raise CheckError()
    return duration


def resolve(host, port, socktype, deadline):
    # A daemon resolver ensures even an OS DNS stall cannot keep this CLI alive.
    result = queue.Queue(maxsize=1)

    def worker():
        try:
            result.put(socket.getaddrinfo(host, port, type=socktype))
        except Exception:
            result.put(None)

    threading.Thread(target=worker, daemon=True).start()
    addresses = result.get(timeout=remaining(deadline))
    if not addresses:
        raise CheckError()
    return addresses[0]


class Connection:
    def __init__(self, target, deadline):
        _, host, port, self.transport = target
        socktype = socket.SOCK_DGRAM if self.transport == "udp" else socket.SOCK_STREAM
        family, kind, proto, _, address = resolve(host, port, socktype, deadline)
        self.socket = socket.socket(family, kind, proto)
        try:
            self.socket.settimeout(remaining(deadline))
            self.socket.connect(address)
        except Exception:
            self.socket.close()
            raise

    def exact(self, count, deadline):
        chunks = bytearray()
        while len(chunks) < count:
            self.socket.settimeout(remaining(deadline))
            part = self.socket.recv(count - len(chunks))
            if not part:
                raise CheckError()
            chunks.extend(part)
        return bytes(chunks)

    def exchange(self, request, deadline):
        self.socket.settimeout(remaining(deadline))
        self.socket.sendall(request)
        self.socket.settimeout(remaining(deadline))
        if self.transport == "udp":
            return self.socket.recv(65536)
        header = self.exact(20, deadline)
        length = struct.unpack("!H", header[2:4])[0]
        return header + self.exact(length, deadline)

    def close(self):
        self.socket.close()


def challenge(packet, expected_code):
    if packet.error_code() != expected_code:
        raise CheckError()
    realm, nonce = packet.required(REALM), packet.required(NONCE)
    if not realm or not nonce or len(realm) > 763 or len(nonce) > 763:
        raise CheckError()
    # Realm contributes to the UTF-8 long-term credential string.
    realm.decode("utf-8", "strict")
    return realm, nonce


def long_term_key(username, realm, password):
    return hashlib.md5(username.encode("utf-8") + b":" + realm + b":"
                       + password.encode("utf-8")).digest()


def authenticated_exchange(conn, method, attrs, username, password, realm, nonce, deadline):
    # One bounded stale-nonce retry, with a fresh transaction per request.
    for attempt in range(2):
        key = long_term_key(username, realm, password)
        tx = secrets.token_bytes(12)
        request = message(method, tx, [(USERNAME, username.encode()), (REALM, realm),
                          (NONCE, nonce)] + attrs, key)
        packet = Packet(conn.exchange(request, deadline), tx, key)
        if packet.kind == method + 0x110 and packet.error_code() == 438 and attempt == 0:
            # A stale nonce is trusted only when signed with our credential key.
            if MI not in packet.attrs:
                raise CheckError()
            new_realm, nonce = challenge(packet, 438)
            if new_realm != realm:
                raise CheckError()
            continue
        return packet, realm, nonce
    raise CheckError()


def credential_rejected(packet):
    # Initial anonymous challenges must never reach this predicate.
    if packet.kind != ALLOCATE + 0x110 or packet.error_code() != 401:
        return False
    challenge(packet, 401)
    return True


def binding(conn, deadline):
    tx = secrets.token_bytes(12)
    packet = Packet(conn.exchange(message(BINDING, tx), deadline), tx)
    if packet.kind != BINDING + 0x100:
        raise CheckError()
    packet.xor_address(XOR_MAPPED)
    return {"status": "binding-acknowledged", "type": "mapped", "transport": conn.transport}


def turn(conn, credentials, expectation, deadline, cleanup_timeout):
    username, password = credentials
    allocated = False
    result = {"status": "failed", "transport": conn.transport, "teardown": "not-needed"}
    realm = nonce = None
    try:
        tx = secrets.token_bytes(12)
        initial = Packet(conn.exchange(message(ALLOCATE, tx, [
            (REQUESTED_TRANSPORT, b"\x11\0\0\0"), (LIFETIME, struct.pack("!I", 60))]), deadline), tx)
        if initial.kind != ALLOCATE + 0x110:
            raise CheckError()
        realm, nonce = challenge(initial, 401)
        # Once sent, Allocate may succeed even if its reply is lost or invalid.
        allocated = True
        packet, realm, nonce = authenticated_exchange(conn, ALLOCATE, [
            (REQUESTED_TRANSPORT, b"\x11\0\0\0"), (LIFETIME, struct.pack("!I", 60))],
            username, password, realm, nonce, deadline)
        if packet.kind == ALLOCATE + 0x100:
            if MI not in packet.attrs:
                raise CheckError()
            allocated = True
            packet.xor_address(XOR_RELAYED)
            lifetime = packet.required(LIFETIME)
            # Coturn clamps short requests to its 600-second minimum; bounded
            # CLI teardown is still Refresh(0), not waiting for allocation expiry.
            if len(lifetime) != 4 or not 0 < struct.unpack("!I", lifetime)[0] <= 600:
                raise CheckError()
            if expectation != "allocated":
                raise CheckError()
            result.update(status="allocation-acknowledged", type="relay")
        elif expectation == "rejected" and credential_rejected(packet):
            allocated = False  # A validated rejection proves no allocation exists.
            result["status"] = "credential-rejected"
        else:
            raise CheckError()
    except Exception:
        result["status"] = "failed"
    finally:
        if allocated:
            result["teardown"] = "failed"
            try:
                cleanup_deadline = time.monotonic() + cleanup_timeout
                packet, _, _ = authenticated_exchange(conn, REFRESH, [(LIFETIME, b"\0" * 4)],
                    username, password, realm, nonce, cleanup_deadline)
                if (packet.kind != REFRESH + 0x100 or MI not in packet.attrs
                        or packet.required(LIFETIME) != b"\0" * 4):
                    raise CheckError()
                result["teardown"] = "acknowledged"
            except Exception:
                result["status"] = "failed"
    return result


class SafeParser(argparse.ArgumentParser):
    def error(self, message):
        raise CheckError()


def main(argv=None):
    conn = None
    try:
        parser = SafeParser(description=__doc__)
        inputs = parser.add_mutually_exclusive_group(required=True)
        inputs.add_argument("--stun-url")
        inputs.add_argument("--ice-config-file")
        parser.add_argument("--url-index", type=int, default=0,
                            help="Zero-based index across iceServers URLs in file order")
        parser.add_argument("--expect", choices=("allocated", "rejected"), default="allocated")
        parser.add_argument("--timeout", type=float, default=8.0,
                            help="Entire connect/challenge/allocation deadline, seconds (0,30]")
        parser.add_argument("--cleanup-timeout", type=float, default=5.0,
                            help="Independent teardown deadline, seconds (0,15]")
        args = parser.parse_args(argv)
        if not 0 < args.timeout <= 30 or not 0 < args.cleanup_timeout <= 15:
            raise CheckError()
        if args.stun_url:
            target, credentials = endpoint(args.stun_url), None
            if target[0] != "stun" or args.url_index != 0:
                raise CheckError()
        else:
            target, credentials = choose_server(private_config(args.ice_config_file), args.url_index)
        if target[0] == "stun" and args.expect != "allocated":
            raise CheckError()
        deadline = time.monotonic() + args.timeout
        conn = Connection(target, deadline)
        result = (binding(conn, deadline) if target[0] == "stun" else
                  turn(conn, credentials, args.expect, deadline, args.cleanup_timeout))
    except Exception:
        result = {"status": "failed"}
    finally:
        if conn is not None:
            conn.close()
    print(json.dumps(result, sort_keys=True))
    return 1 if result["status"] == "failed" else 0


if __name__ == "__main__":
    sys.exit(main())
