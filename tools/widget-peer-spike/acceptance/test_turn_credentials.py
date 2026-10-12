"""Behavioral tests only: synthetic keys and temporary local private directories."""
import base64
import contextlib
import hashlib
import hmac
import io
import json
import os
from pathlib import Path
import stat
import tempfile
import unittest
from unittest import mock

import turn_credentials as helper


class CredentialTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)
        self.root.chmod(0o700)
        self.key = self.root / "private.key"
        self.secret = b"0123456789abcdef" * 4
        self.key.write_bytes(self.secret + b"\n")
        self.key.chmod(0o600)
        self.output = self.root / "output"
        self.output.mkdir(mode=0o700)

    def invoke(self, *arguments):
        stdout, stderr = io.StringIO(), io.StringIO()
        with contextlib.redirect_stdout(stdout), contextlib.redirect_stderr(stderr):
            result = helper.main(list(arguments))
        return result, stdout.getvalue(), stderr.getvalue()

    def prepared(self, **options):
        values = dict(host="45.202.240.63", port=3478, transport="both", ttl=300)
        values.update(options)
        return helper.prepare(self.key, self.output, **values)

    def assert_signed(self, credential):
        expected = base64.b64encode(hmac.new(
            self.secret, credential["username"].encode(), hashlib.sha1).digest()).decode()
        self.assertEqual(credential["credential"], expected)

    def test_hmac_rfc2202_expected_value(self):
        expected = base64.b64encode(bytes.fromhex(
            "effcdf6ae5eb2fa2d27416d5f184df9c259a7c79")).decode()
        self.assertEqual(helper.sign(b"Jefe", "what do ya want for nothing?"), expected)

    def test_expiry_suffix_and_negative_distinction(self):
        suffixes = ["a" * 32, "b" * 32, "c" * 32]
        with mock.patch.object(helper.secrets, "token_hex", side_effect=suffixes):
            documents, metadata = helper.fixtures(self.secret, "45.202.240.63", 3478,
                                                  "both", 600, 1700000000)
        valid = json.loads(documents["turn-valid.json"])["iceServers"][0]
        expired = json.loads(documents["turn-expired.json"])["iceServers"][0]
        incorrect = json.loads(documents["turn-incorrect-hmac.json"])["iceServers"][0]
        self.assertEqual(valid["username"], "1700000600:" + suffixes[0])
        self.assertEqual(expired["username"], "1699999940:" + suffixes[1])
        self.assertEqual(incorrect["username"], "1700000600:" + suffixes[2])
        self.assert_signed(valid)
        self.assert_signed(expired)
        self.assertNotEqual(incorrect["credential"], helper.sign(self.secret, incorrect["username"]))
        self.assertEqual(len(base64.b64decode(incorrect["credential"], validate=True)), 20)
        self.assertEqual(metadata["valid_expires_at"] - metadata["issued_at"], 600)
        self.assertEqual(valid["urls"], ["turn:45.202.240.63:3478?transport=udp",
                                          "turn:45.202.240.63:3478?transport=tcp"])

    def test_ttl_bounds_and_endpoint_validation(self):
        for ttl in (0, -1, 601):
            with self.subTest(ttl=ttl), self.assertRaises(helper.PreparationError):
                helper.fixtures(self.secret, "relay.example.org", 3478, "udp", ttl, 1000)
        for host in ("host/secret", "bad:3478", "::1", "999.999.999.999", "-bad.example"):
            with self.subTest(host=host), self.assertRaises(helper.PreparationError):
                helper.fixtures(self.secret, host, 3478, "udp", 1, 1000)
        for port in (0, 65536):
            with self.subTest(port=port), self.assertRaises(helper.PreparationError):
                helper.fixtures(self.secret, "relay.example.org", port, "udp", 1, 1000)
        for transport in ("udp", "tcp"):
            documents, metadata = helper.fixtures(self.secret, "relay.example.org", 3478,
                                                  transport, 1, 1000)
            config = json.loads(documents["turn-valid.json"])
            self.assertEqual(config["iceServers"][0]["urls"],
                             [f"turn:relay.example.org:3478?transport={transport}"])
            self.assertEqual(metadata["valid_expires_at"], 1001)
            public = json.loads(documents["stun-public.json"])
            self.assertEqual(public, {"iceServers": [{"urls": ["stun:relay.example.org:3478"]}],
                                      "iceTransportPolicy": "all"})

    def test_private_modes_and_no_sensitive_output(self):
        with mock.patch.object(helper.time, "time", return_value=1700000000):
            code, stdout, stderr = self.invoke("prepare", "--key-file", str(self.key),
                                              "--output-dir", str(self.output))
        self.assertEqual(code, 0)
        self.assertEqual(stderr, "")
        metadata = json.loads(stdout)
        self.assertEqual(metadata["valid_expires_at"], 1700000300)
        self.assertNotIn(str(self.root), stdout)
        self.assertNotIn(self.secret.decode(), stdout)
        for filename in metadata["files"]:
            path = self.output / filename
            self.assertEqual(stat.S_IMODE(path.stat().st_mode), 0o600)
            config = json.loads(path.read_text())
            for server in config["iceServers"]:
                for field in ("username", "credential"):
                    if field in server:
                        self.assertNotIn(server[field], stdout + stderr)

    def test_key_generation_is_explicit_and_exclusive(self):
        new = self.root / "new.key"
        with mock.patch.object(helper.secrets, "token_hex", return_value="a" * 64) as random:
            code, stdout, stderr = self.invoke("generate-key", "--key-file", str(new))
        self.assertEqual((code, stderr), (0, ""))
        random.assert_called_once_with(32)
        self.assertEqual(new.read_bytes(), b"a" * 64 + b"\n")
        self.assertEqual(stat.S_IMODE(new.stat().st_mode), 0o600)
        self.assertNotIn("a" * 64, stdout)
        code, stdout, stderr = self.invoke("generate-key", "--key-file", str(new))
        self.assertEqual(code, 1)
        self.assertEqual(stdout, "")
        self.assertEqual(new.read_bytes(), b"a" * 64 + b"\n")
        missing = self.root / "missing.key"
        code, stdout, stderr = self.invoke("prepare", "--key-file", str(missing),
                                          "--output-dir", str(self.output))
        self.assertEqual(code, 1)
        self.assertFalse(missing.exists())
        self.assertEqual(list(self.output.iterdir()), [])

    def test_reject_unsafe_keys_and_directories(self):
        self.key.chmod(0o644)
        with self.assertRaises(helper.PreparationError):
            helper.load_key(self.key)
        self.key.chmod(0o600)
        link = self.root / "link.key"
        link.symlink_to(self.key)
        with self.assertRaises(OSError):
            helper.load_key(link)
        hardlink = self.root / "hard.key"
        os.link(self.key, hardlink)
        with self.assertRaises(helper.PreparationError):
            helper.load_key(self.key)
        hardlink.unlink()
        fifo = self.root / "fifo.key"
        os.mkfifo(fifo, 0o600)
        with self.assertRaises(helper.PreparationError):
            helper.load_key(fifo)
        with self.assertRaises(helper.PreparationError):
            helper.load_key(self.output)
        for payload in (b"x" * 4097, b"not-a-secret", self.secret + b"\nextra"):
            self.key.write_bytes(payload)
            with self.subTest(size=len(payload)), self.assertRaises(helper.PreparationError):
                helper.load_key(self.key)
        self.key.write_bytes(self.secret)
        self.output.chmod(0o755)
        with self.assertRaises(helper.PreparationError):
            self.prepared()
        self.output.chmod(0o700)
        alias = self.root / "alias"
        alias.symlink_to(self.output, target_is_directory=True)
        with self.assertRaises(OSError):
            helper.prepare(self.key, alias, "45.202.240.63", 3478, "udp", 300)
        self.root.chmod(0o755)
        with self.assertRaises(helper.PreparationError):
            helper.load_key(self.key)

    def test_reject_overwrite_and_roll_back_reserved_outputs(self):
        sentinel = self.output / "turn-expired.json"
        sentinel.write_bytes(b"preserve")
        sentinel.chmod(0o600)
        with self.assertRaises(FileExistsError):
            self.prepared()
        self.assertEqual(sentinel.read_bytes(), b"preserve")
        self.assertEqual([path.name for path in self.output.iterdir()], [sentinel.name])
        sentinel.unlink()
        sentinel.symlink_to(self.key)
        with self.assertRaises(FileExistsError):
            self.prepared()
        self.assertEqual(self.key.read_bytes(), self.secret + b"\n")

    def test_render_config_private_exclusive_and_sanitized(self):
        base = self.root / "public.conf"
        original = b"# reviewed base\nuse-auth-secret\nrealm=relay.example.org"
        base.write_bytes(original)
        base.chmod(0o644)
        output = self.output / "complete.conf"
        arguments = ("render-config", "--key-file", str(self.key),
                     "--base-config", str(base), "--output-file", str(output))
        code, stdout, stderr = self.invoke(*arguments)
        self.assertEqual((code, stderr), (0, ""))
        self.assertEqual(json.loads(stdout), {"status": "config-rendered"})
        self.assertEqual(output.read_bytes(), original + b"\nstatic-auth-secret=" + self.secret + b"\n")
        self.assertEqual(stat.S_IMODE(output.stat().st_mode), 0o600)
        self.assertEqual(base.read_bytes(), original)
        self.assertNotIn(self.secret.decode(), stdout)
        self.assertNotIn(str(self.root), stdout)
        rendered = output.read_bytes()
        code, stdout, stderr = self.invoke(*arguments)
        self.assertEqual((code, stdout, stderr),
                         (1, "", "ERROR: private TURN preparation failed\n"))
        self.assertEqual(output.read_bytes(), rendered)

    def test_render_config_rejects_duplicate_secret_no_auth_and_unsafe_base(self):
        base = self.root / "public.conf"
        output = self.output / "complete.conf"
        for line in (b"static-auth-secret=PRIVATE", b" static-auth-secret = PRIVATE",
                     b"--static-auth-secret=PRIVATE", b"no-auth", b" --no-auth\n"):
            base.write_bytes(b"use-auth-secret\n" + line + b"\n")
            with self.subTest(line=line), self.assertRaises(helper.PreparationError):
                helper.render_config(self.key, base, output)
            self.assertFalse(output.exists())
        base.write_bytes(b"x" * 65537)
        with self.assertRaises(helper.PreparationError):
            helper.render_config(self.key, base, output)
        base.write_bytes(b"# static-auth-secret is appended locally\nuse-auth-secret\n")
        alias = self.root / "base-alias"
        alias.symlink_to(base)
        with self.assertRaises(OSError):
            helper.render_config(self.key, alias, output)
        self.assertFalse(output.exists())

    def test_errors_are_fixed_without_private_arguments(self):
        for arguments in (("prepare", "--ttl", "SECRET-ARGUMENT"),
                          ("prepare", "--key-file", str(self.key), "--output-dir", str(self.output),
                           "--host", "SECRET-ARGUMENT/invalid")):
            code, stdout, stderr = self.invoke(*arguments)
            self.assertEqual(code, 1)
            self.assertEqual(stdout, "")
            self.assertEqual(stderr, "ERROR: private TURN preparation failed\n")
            self.assertNotIn("SECRET-ARGUMENT", stdout + stderr)
            self.assertNotIn(str(self.root), stdout + stderr)


if __name__ == "__main__":
    unittest.main()
