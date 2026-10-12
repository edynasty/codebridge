"""Deterministic wire-protocol tests; these are not live TURN acceptance."""
import hashlib
import hmac
import struct
import time
import unittest

import stun_turn_check as check

TX = bytes.fromhex("000102030405060708090a0b")
KEY = b"synthetic-integrity-key"
REALM = b"synthetic.invalid"
NONCE = b"nonce-one"
CREDS = ("synthetic-user", "synthetic-password")


def error_attrs(code, nonce=NONCE):
    return [(check.ERROR, b"\0\0" + bytes((code // 100, code % 100))),
            (check.REALM, REALM), (check.NONCE, nonce)]


def xor_address(family=1):
    packed = bytes.fromhex("c0000201") if family == 1 else bytes.fromhex("20010db8000000000000000000000001")
    mask = struct.pack("!I", check.COOKIE) + TX
    return b"\0" + bytes((family,)) + struct.pack("!H", 50000 ^ (check.COOKIE >> 16)) + bytes(
        a ^ b for a, b in zip(packed, mask))


def signed_wire(kind, tx, attrs, key):
    # Independent construction of the RFC5389 integrity framing.
    body = b"".join(struct.pack("!HH", t, len(v)) + v + b"\0" * (-len(v) % 4)
                    for t, v in attrs)
    header = struct.pack("!HHI12s", kind, len(body) + 24, check.COOKIE, tx)
    digest = hmac.new(key, header + body, hashlib.sha1).digest()
    return header + body + struct.pack("!HH", check.MI, 20) + digest


class ProtocolPeer:
    """Scripted protocol outcomes with independently verified authenticated requests."""
    transport = "udp"

    def __init__(self, outcomes):
        self.outcomes = list(outcomes)
        self.requests = []
        self.key = hashlib.md5(CREDS[0].encode() + b":" + REALM + b":" + CREDS[1].encode()).digest()

    def exchange(self, request, deadline):
        if not self.outcomes:
            raise TimeoutError()
        kind, _, _, tx = struct.unpack("!HHI12s", request[:20])
        packet = check.Packet(request, tx, self.key if self.requests else None)
        if self.requests:
            if check.MI not in packet.attrs or packet.required(check.USERNAME) != CREDS[0].encode():
                raise AssertionError("Authenticated request required")
            # Check outgoing integrity without relying on the production parser.
            mi_start = len(request) - 24
            digest = hmac.new(self.key, request[:mi_start], hashlib.sha1).digest()
            if not hmac.compare_digest(digest, request[-20:]):
                raise AssertionError("Bad request integrity")
        if kind == check.ALLOCATE:
            if packet.required(check.REQUESTED_TRANSPORT) != b"\x11\0\0\0":
                raise AssertionError("Must request UDP relay")
            if packet.required(check.LIFETIME) != struct.pack("!I", 60):
                raise AssertionError("Must cap requested lifetime")
        self.requests.append(packet)
        outcome = self.outcomes.pop(0)
        if isinstance(outcome, Exception):
            raise outcome
        if outcome == "challenge":
            return check.message(check.ALLOCATE + 0x110, tx, error_attrs(401))
        if outcome == "rejected":
            return check.message(check.ALLOCATE + 0x110, tx, error_attrs(401))
        if outcome == "wrong-transaction":
            return check.message(check.ALLOCATE + 0x110, b"x" * 12, error_attrs(401))
        if outcome == "missing-challenge-fields":
            return check.message(check.ALLOCATE + 0x110, tx, error_attrs(401)[:1])
        if outcome in ("stale", "unsigned-stale"):
            return check.message(kind + 0x110, tx, error_attrs(438, b"nonce-two"),
                                 self.key if outcome == "stale" else None)
        if outcome in ("allocated", "coturn-minimum", "overlong", "missing-relay"):
            lifetime = 601 if outcome == "overlong" else 600 if outcome == "coturn-minimum" else 60
            attrs = [(check.LIFETIME, struct.pack("!I", lifetime))]
            if outcome != "missing-relay":
                # IPv4 XOR mask depends only on the cookie, not the transaction.
                attrs.append((check.XOR_RELAYED, xor_address()))
            return signed_wire(check.ALLOCATE + 0x100, tx, attrs, self.key)
        if outcome == "deallocated":
            if kind != check.REFRESH or packet.required(check.LIFETIME) != b"\0" * 4:
                raise AssertionError("Must deallocate")
            return signed_wire(check.REFRESH + 0x100, tx, [(check.LIFETIME, b"\0" * 4)], self.key)
        raise AssertionError("Unknown protocol outcome")


class PacketTests(unittest.TestCase):
    def test_integrity_accepts_adjusted_length_with_trailing_fingerprint(self):
        import zlib
        raw = signed_wire(check.ALLOCATE + 0x100, TX,
                          [(check.XOR_RELAYED, xor_address())], KEY)
        raw = raw[:2] + struct.pack("!H", len(raw) - 20 + 8) + raw[4:]
        fingerprint = (zlib.crc32(raw) & 0xFFFFFFFF) ^ 0x5354554E
        raw += check.attribute(check.FINGERPRINT, struct.pack("!I", fingerprint))
        packet = check.Packet(raw, TX, KEY, require_integrity=True)
        self.assertEqual(packet.xor_address(check.XOR_RELAYED), "ipv4")

    def test_integrity_rejects_changed_bytes_wrong_key_and_missing_signature(self):
        raw = signed_wire(check.ALLOCATE + 0x100, TX, [(check.LIFETIME, b"\0\0\0\x3c")], KEY)
        altered = bytearray(raw)
        altered[27] ^= 1
        for data, key in ((bytes(altered), KEY), (raw, b"wrong"),
                          (check.message(check.ALLOCATE + 0x100, TX), KEY)):
            with self.subTest(data_size=len(data)), self.assertRaises(check.CheckError):
                check.Packet(data, TX, key, require_integrity=True)

    def test_rejects_unsigned_semantic_attribute_after_integrity(self):
        raw = signed_wire(check.ALLOCATE + 0x100, TX, [], KEY)
        raw += check.attribute(check.XOR_RELAYED, xor_address())
        raw = raw[:2] + struct.pack("!H", len(raw) - 20) + raw[4:]
        with self.assertRaises(check.CheckError):
            check.Packet(raw, TX, KEY)

    def test_header_and_attribute_boundaries(self):
        raw = check.message(check.BINDING + 0x100, TX, [(check.XOR_MAPPED, xor_address())])
        bad_cookie = raw[:4] + b"\0" * 4 + raw[8:]
        bad_length = raw[:2] + b"\0\x01" + raw[4:]
        bad_attribute = raw[:22] + b"\0\xff" + raw[24:]
        duplicate = check.message(check.BINDING + 0x100, TX,
                                  [(check.XOR_MAPPED, xor_address())] * 2)
        for data, tx in ((raw[:-1], TX), (raw + b"\0", TX), (raw, b"x" * 12),
                         (bad_cookie, TX), (bad_length, TX), (bad_attribute, TX), (duplicate, TX)):
            with self.subTest(size=len(data)), self.assertRaises(check.CheckError):
                check.Packet(data, tx)

    def test_xor_address_family_length_reserved_byte_and_port(self):
        for family in (1, 2):
            packet = check.Packet(check.message(check.BINDING + 0x100, TX,
                [(check.XOR_MAPPED, xor_address(family))]), TX)
            self.assertEqual(packet.xor_address(check.XOR_MAPPED), "ipv4" if family == 1 else "ipv6")
        valid = xor_address()
        for value in (valid[:-1], b"\x01" + valid[1:], b"\0\x03" + valid[2:],
                      valid[:2] + struct.pack("!H", check.COOKIE >> 16) + valid[4:]):
            packet = check.Packet(check.message(check.BINDING + 0x100, TX,
                [(check.XOR_MAPPED, value)]), TX)
            with self.assertRaises(check.CheckError):
                packet.xor_address(check.XOR_MAPPED)


class TurnSequenceTests(unittest.TestCase):
    def run_peer(self, outcomes, expectation="allocated"):
        peer = ProtocolPeer(outcomes)
        result = check.turn(peer, CREDS, expectation, time.monotonic() + 5, 2)
        return peer, result

    def test_success_requires_authenticated_allocation_and_teardown(self):
        peer, result = self.run_peer(["challenge", "allocated", "deallocated"])
        self.assertEqual(result["status"], "allocation-acknowledged")
        self.assertEqual(result["teardown"], "acknowledged")
        self.assertEqual(len(peer.requests), 3)

    def test_coturn_minimum_lifetime_is_deallocated_without_waiting(self):
        peer, result = self.run_peer(["challenge", "coturn-minimum", "deallocated"])
        self.assertEqual(result["status"], "allocation-acknowledged")
        self.assertEqual(result["teardown"], "acknowledged")
        self.assertEqual(peer.requests[-1].kind, check.REFRESH)


    def test_negative_pass_requires_response_to_authenticated_request(self):
        peer, result = self.run_peer(["challenge", "rejected"], "rejected")
        self.assertEqual(result["status"], "credential-rejected")
        self.assertEqual(len(peer.requests), 2)
        self.assertEqual(result["teardown"], "not-needed")
        for outcomes in (["challenge"], [TimeoutError()], ["challenge", TimeoutError()],
                         ["challenge", "wrong-transaction"], ["challenge", "missing-challenge-fields"]):
            with self.subTest(outcomes=outcomes):
                _, result = self.run_peer(outcomes, "rejected")
                self.assertEqual(result["status"], "failed")

    def test_unexpected_allocation_is_still_deallocated(self):
        peer, result = self.run_peer(["challenge", "allocated", "deallocated"], "rejected")
        self.assertEqual(result["status"], "failed")
        self.assertEqual(result["teardown"], "acknowledged")
        self.assertEqual(peer.requests[-1].kind, check.REFRESH)

    def test_invalid_allocation_semantics_still_trigger_cleanup(self):
        for outcome in ("overlong", "missing-relay"):
            with self.subTest(outcome=outcome):
                _, result = self.run_peer(["challenge", outcome, "deallocated"])
                self.assertEqual(result["status"], "failed")
                self.assertEqual(result["teardown"], "acknowledged")

    def test_cleanup_timeout_is_failure_not_allocation_pass(self):
        _, result = self.run_peer(["challenge", "allocated", TimeoutError()])
        self.assertEqual(result["status"], "failed")
        self.assertEqual(result["teardown"], "failed")

    def test_stale_nonce_retry_is_signed_bounded_and_used_by_next_request(self):
        peer, result = self.run_peer(["challenge", "stale", "allocated", "deallocated"])
        self.assertEqual(result["status"], "allocation-acknowledged")
        self.assertEqual(peer.requests[2].required(check.NONCE), b"nonce-two")
        for outcomes in (["challenge", "unsigned-stale"], ["challenge", "stale", "stale"]):
            with self.subTest(outcomes=outcomes):
                peer, result = self.run_peer(outcomes)
                self.assertEqual(result["status"], "failed")
                self.assertLessEqual(len(peer.requests), 3)


if __name__ == "__main__":
    unittest.main()
