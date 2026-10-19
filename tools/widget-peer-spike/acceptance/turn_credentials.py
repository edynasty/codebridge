#!/usr/bin/env python3
"""Prepare private ICE fixtures for an operator-owned TURN relay, never deploy it."""
import argparse
import base64
import hashlib
import hmac
import ipaddress
import json
import os
import re
import secrets
import stat
import sys
import time
from contextlib import contextmanager
from pathlib import Path


class PreparationError(Exception):
    pass


class SafeParser(argparse.ArgumentParser):
    def error(self, message):
        raise PreparationError("invalid arguments")


@contextmanager
def private_directory(path):
    fd = os.open(path, os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW)
    try:
        info = os.fstat(fd)
        if info.st_uid != os.getuid() or stat.S_IMODE(info.st_mode) != 0o700:
            raise PreparationError("unsafe private directory")
        yield fd
    finally:
        os.close(fd)


def load_key(path):
    path = Path(path)
    with private_directory(path.parent) as directory:
        fd = os.open(path.name, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK,
                     dir_fd=directory)
        try:
            info = os.fstat(fd)
            if (not stat.S_ISREG(info.st_mode) or info.st_uid != os.getuid()
                    or stat.S_IMODE(info.st_mode) != 0o600 or info.st_nlink != 1
                    or info.st_size > 4096):
                raise PreparationError("unsafe key file")
            with os.fdopen(fd, "rb", closefd=False) as stream:
                data = stream.read(4097)
            if len(data) > 4096 or not re.fullmatch(rb"[0-9a-fA-F]{64}\n?", data):
                raise PreparationError("invalid key file")
            # Coturn's static-auth-secret is the literal hex string, not decoded bytes.
            return data.rstrip(b"\n")
        finally:
            os.close(fd)


def write_exclusive(directory, documents):
    """Reserve every name before writing, and roll back only files we created."""
    opened = []
    try:
        for name, data in documents.items():
            if len(data) > 65536:
                raise PreparationError("output too large")
            fd = os.open(name, os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW,
                         0o600, dir_fd=directory)
            opened.append((name, fd))
            os.fchmod(fd, 0o600)
        for name, fd in opened:
            with os.fdopen(fd, "wb", closefd=False) as stream:
                stream.write(documents[name])
                stream.flush()
                os.fsync(fd)
    except Exception:
        for name, fd in opened:
            os.unlink(name, dir_fd=directory)
        raise
    finally:
        for name, fd in opened:
            os.close(fd)


def generate_key(path):
    path = Path(path)
    with private_directory(path.parent) as directory:
        write_exclusive(directory, {path.name: (secrets.token_hex(32) + "\n").encode()})
    return {"status": "key-created"}


def render_config(key_file, base_config, output_file):
    key = load_key(key_file)
    fd = os.open(base_config, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK)
    try:
        info = os.fstat(fd)
        if not stat.S_ISREG(info.st_mode) or info.st_size > 65536:
            raise PreparationError("unsafe base config")
        with os.fdopen(fd, "rb", closefd=False) as stream:
            base = stream.read(65537)
        if len(base) > 65536:
            raise PreparationError("base config too large")
        text = base.decode("utf-8")
        if re.search(r"^\s*(?:--)?(?:static-auth-secret|no-auth)(?:\s|=|$)", text, re.MULTILINE):
            raise PreparationError("unsafe base authentication directive")
        content = base + (b"" if base.endswith(b"\n") else b"\n")
        content += b"static-auth-secret=" + key + b"\n"
        output = Path(output_file)
        with private_directory(output.parent) as directory:
            write_exclusive(directory, {output.name: content})
        return {"status": "config-rendered"}
    finally:
        os.close(fd)


def sign(key, username):
    return base64.b64encode(hmac.new(key, username.encode("ascii"), hashlib.sha1).digest()).decode("ascii")


def mint(key, expiry, suffix):
    username = f"{expiry}:{suffix}"
    return {"username": username, "credential": sign(key, username)}


def validate_endpoint(host, port):
    if not 1 <= port <= 65535:
        raise PreparationError("invalid endpoint")
    try:
        address = ipaddress.ip_address(host)
    except ValueError:
        labels = host.split(".")
        if (len(host) > 253 or not all(re.fullmatch(
                r"[A-Za-z0-9](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?", label)
                for label in labels) or re.fullmatch(r"[0-9.]+", host)):
            raise PreparationError("invalid endpoint") from None
    else:
        if address.version != 4:
            raise PreparationError("invalid endpoint")


def fixtures(key, host, port, transport, ttl, now):
    if not 1 <= ttl <= 600 or transport not in ("udp", "tcp", "both"):
        raise PreparationError("invalid credential options")
    validate_endpoint(host, port)
    transports = ("udp", "tcp") if transport == "both" else (transport,)
    urls = [f"turn:{host}:{port}?transport={item}" for item in transports]
    expiry = now + ttl
    valid = mint(key, expiry, secrets.token_hex(16))
    expired = mint(key, now - 60, secrets.token_hex(16))
    incorrect = mint(key, expiry, secrets.token_hex(16))
    digest = bytearray(base64.b64decode(incorrect["credential"]))
    digest[0] ^= 1
    incorrect["credential"] = base64.b64encode(digest).decode("ascii")
    configurations = {}
    for name, credential in (("turn-valid.json", valid), ("turn-expired.json", expired),
                             ("turn-incorrect-hmac.json", incorrect)):
        configurations[name] = {"iceServers": [{"urls": urls, **credential}],
                                "iceTransportPolicy": "relay"}
    configurations["stun-public.json"] = {
        "iceServers": [{"urls": [f"stun:{host}:{port}"]}], "iceTransportPolicy": "all"}
    documents = {name: (json.dumps(config, separators=(",", ":")) + "\n").encode()
                 for name, config in configurations.items()}
    metadata = {"status": "prepared", "files": list(documents),
                "issued_at": now, "valid_expires_at": expiry,
                "expired_expires_at": now - 60}
    return documents, metadata


def prepare(key_file, output_dir, host, port, transport, ttl):
    key = load_key(key_file)
    documents, metadata = fixtures(key, host, port, transport, ttl, int(time.time()))
    with private_directory(output_dir) as directory:
        write_exclusive(directory, documents)
    return metadata


def main(argv=None):
    parser = SafeParser(description=__doc__)
    commands = parser.add_subparsers(dest="command", required=True, parser_class=SafeParser)
    generate = commands.add_parser("generate-key", help="explicitly create a new local relay key")
    generate.add_argument("--key-file", required=True)
    render = commands.add_parser("render-config", help="render a private local config from a reviewed base")
    render.add_argument("--key-file", required=True)
    render.add_argument("--base-config", required=True)
    render.add_argument("--output-file", required=True)
    make = commands.add_parser("prepare", help="read an existing key and prepare private ICE files")
    make.add_argument("--key-file", required=True)
    make.add_argument("--output-dir", required=True)
    make.add_argument("--host", default="45.202.240.63")
    make.add_argument("--port", type=int, default=3478)
    make.add_argument("--transport", choices=("udp", "tcp", "both"), default="both")
    make.add_argument("--ttl", type=int, default=300)
    try:
        args = parser.parse_args(argv)
        if args.command == "generate-key":
            result = generate_key(args.key_file)
        elif args.command == "render-config":
            result = render_config(args.key_file, args.base_config, args.output_file)
        else:
            result = prepare(args.key_file, args.output_dir, args.host, args.port,
                             args.transport, args.ttl)
        print(json.dumps(result, separators=(",", ":")))
        return 0
    except Exception:
        print("ERROR: private TURN preparation failed", file=sys.stderr)
        return 1


if __name__ == "__main__":
    sys.exit(main())
