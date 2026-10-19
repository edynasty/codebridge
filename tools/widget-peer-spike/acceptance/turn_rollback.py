#!/usr/bin/env python3
"""Scoped TURN rollback. Copy this file unchanged; never generate nested source.

Production CLI accepts only the fixed root-owned manifest path. Fixture roots and
command runners are Python API dependencies, not production command-line flags.
The manifest is an ownership receipt, not permission to adopt existing resources.
Persist it atomically before exposing the service, recording each created path and
its metadata, the dedicated account identity, and the exact nft rule expressions.
Missing resources are allowed for partial installation and repeated cleanup.
"""
import argparse
import hashlib
import json
import ipaddress
import os
from pathlib import Path
import re
import socket
import struct
import stat
import subprocess
import sys
import time

MANIFEST = "/var/lib/codebridge-turn-rollback/manifest.json"
SERVICE = "codebridge-turn.service"
TIMER = "codebridge-turn-cleanup.timer"
ROOTS = ("/etc/codebridge-turn", "/opt/codebridge-turn", "/var/lib/codebridge-turn",
         "/run/codebridge-turn")
UNITS = ("/etc/systemd/system/" + SERVICE,
         "/etc/systemd/system/codebridge-turn-cleanup.service",
         "/etc/systemd/system/" + TIMER)
COMMENT = {"input": "codebridge-phase2-turn-entry",
           "codebridge_turn": {"codebridge-phase2-turn-listener", "codebridge-phase2-turn-udp"}}


class RollbackError(Exception):
    pass


class SafeParser(argparse.ArgumentParser):
    def error(self, message):
        raise RollbackError("invalid arguments")


def require(condition, message):
    if not condition:
        raise RollbackError(message)


def command(argv, *, input=None):
    return subprocess.run(argv, input=input, text=True, capture_output=True,
                          timeout=45, check=False)


class NftKernel:
    """Only GETGEN and an ownership-validated, generation-guarded delete batch.

    Linux nfnetlink rejects a stale NFNL_BATCH_GENID under its transaction lock.
    A second userspace ownership check alone cannot close a replace-by-handle race.
    Constants follow Linux UAPI nfnetlink.h/nf_tables.h, supported on VPS Linux6.1.
    """
    @staticmethod
    def attribute(kind, value):
        size = 4 + len(value)
        return struct.pack('=HH', size, kind) + value + b'\0' * (-size % 4)

    @staticmethod
    def message(kind, flags, sequence, payload):
        size = 16 + len(payload)
        return struct.pack('=IHHII', size, kind, flags, sequence, 0) + payload

    @staticmethod
    def open_socket():
        sock = None
        try:
            sock = socket.socket(socket.AF_NETLINK, socket.SOCK_RAW, 12)
            sock.bind((0, 0))
            return sock
        except Exception:
            if sock is not None:
                sock.close()
            raise RollbackError('nft kernel interface unavailable') from None

    @staticmethod
    def replies(sock, deadline):
        for _ in range(32):
            duration = deadline - time.monotonic()
            require(duration > 0, 'nft kernel reply deadline')
            sock.settimeout(duration)
            raw, sender = sock.recvfrom(65536)
            require(sender[0] == 0, 'non-kernel nft reply')
            position = 0
            while position < len(raw):
                require(len(raw) - position >= 16, 'truncated nft reply')
                size, kind, flags, sequence, _ = struct.unpack_from('=IHHII', raw, position)
                require(16 <= size <= len(raw) - position and not flags & 0x10,
                        'invalid or interrupted nft reply')
                yield kind, sequence, raw[position + 16:position + size]
                position += (size + 3) & ~3
        raise RollbackError('nft kernel reply budget')

    def generation(self):
        try:
            with self.open_socket() as sock:
                # NFT_MSG_GETGEN=16; reply NFT_MSG_NEWGEN=15, NFTA_GEN_ID=1.
                sock.sendto(self.message(0xA10, 1, 1, struct.pack('!BBH', 0, 0, 0)), (0, 0))
                for kind, sequence, payload in self.replies(sock, time.monotonic() + 5):
                    require(sequence == 1 and kind == 0xA0F and len(payload) >= 4,
                            'invalid nft generation reply')
                    position = 4
                    generation = None
                    while position < len(payload):
                        require(len(payload) - position >= 4, 'invalid nft generation attribute')
                        size, attr = struct.unpack_from('=HH', payload, position)
                        require(4 <= size <= len(payload) - position, 'invalid nft generation attribute')
                        if attr & 0x3FFF == 1:
                            require(size == 8 and generation is None, 'ambiguous nft generation')
                            generation = struct.unpack_from('!I', payload, position + 4)[0]
                        position += (size + 3) & ~3
                    # Zero disables the kernel generation check: never submit it.
                    require(type(generation) is int and generation > 0, 'nft generation unavailable')
                    return generation
        except Exception:
            raise RollbackError('nft generation query failed') from None

    def delete(self, generation, rules, chain_present):
        require(type(generation) is int and 0 < generation < 2**32 and len(rules) <= 3,
                'invalid nft guarded deletion')
        # NFNL_MSG_BATCH_BEGIN=16 / END=17, NFNL_BATCH_GENID=1.
        batch = self.message(16, 1, 1, struct.pack('!BBH', 0, 0, 10) +
                             self.attribute(1, struct.pack('!I', generation)))
        pending = set()
        sequence = 2
        for rule in rules:
            require(rule['chain'] in ('input', 'codebridge_turn') and
                    type(rule['handle']) is int and 0 < rule['handle'] < 2**64,
                    'invalid owned rule deletion')
            payload = (struct.pack('!BBH', 1, 0, 0) + self.attribute(1, b'filter\0') +
                       self.attribute(2, rule['chain'].encode('ascii') + b'\0') +
                       self.attribute(3, struct.pack('!Q', rule['handle'])))
            batch += self.message(0xA08, 5, sequence, payload)  # DELRULE + REQUEST|ACK
            pending.add(sequence)
            sequence += 1
        if chain_present:
            payload = (struct.pack('!BBH', 1, 0, 0) + self.attribute(1, b'filter\0') +
                       self.attribute(3, b'codebridge_turn\0'))
            batch += self.message(0xA05, 5, sequence, payload)  # DELCHAIN
            pending.add(sequence)
            sequence += 1
        require(pending, 'empty nft guarded deletion')
        batch += self.message(17, 1, sequence, struct.pack('!BBH', 0, 0, 10))
        try:
            with self.open_socket() as sock:
                sock.sendto(batch, (0, 0))
                for kind, ack_sequence, payload in self.replies(sock, time.monotonic() + 5):
                    require(kind == 2 and 1 <= ack_sequence <= sequence and len(payload) >= 4,
                            'invalid nft batch acknowledgement')
                    require(struct.unpack_from('=i', payload)[0] == 0,
                            'nft guarded deletion rejected')
                    require(ack_sequence in pending, 'unexpected nft batch acknowledgement')
                    pending.remove(ack_sequence)
                    if not pending:
                        return
        except Exception:
            # No retry/rebase: a concurrent writer requires new ownership review.
            raise RollbackError('nft guarded deletion failed') from None


class Rollback:
    def __init__(self, root=Path('/'), runner=command, owner_uid=0, firewall=None):
        self.root = Path(root)
        self.runner = runner
        self.owner_uid = owner_uid
        self.firewall = firewall if firewall is not None else NftKernel()

    def path(self, value):
        require(isinstance(value, str) and value.startswith("/") and
                str(Path(value)) == value and ".." not in Path(value).parts,
                "invalid owned path")
        result = self.root / value[1:]
        for parent in reversed(result.parents):
            if parent == self.root or self.root in parent.parents:
                require(not parent.is_symlink(), "symlink parent refused")
        require(not result.is_symlink(), "symlink resource refused")
        return result

    def run(self, argv, *, input=None, absent=False):
        try:
            result = self.runner(argv, input=input)
        except Exception:
            raise RollbackError("command execution failed") from None
        require(result.returncode == 0 or (absent and result.returncode == 2),
                "owned command failed")
        return result

    def load(self):
        path = self.path(MANIFEST)
        parent = path.parent.stat()
        info = path.lstat()
        require(parent.st_uid == self.owner_uid and stat.S_IMODE(parent.st_mode) == 0o700,
                "unsafe manifest directory")
        require(stat.S_ISREG(info.st_mode) and info.st_nlink == 1 and
                info.st_uid == self.owner_uid and stat.S_IMODE(info.st_mode) == 0o600 and
                info.st_size <= 1048576, "unsafe manifest")
        fd = os.open(path, os.O_RDONLY | os.O_NOFOLLOW)
        try:
            require(os.fstat(fd) == info, "manifest changed")
            with os.fdopen(fd, "r", closefd=False) as stream:
                receipt = json.load(stream)
        finally:
            os.close(fd)
        self.validate(receipt)
        return receipt

    def prepare(self, token):
        """Receipt for freshly created, preflight-absent resources only.

        Run after installation but before timer arming/exposure/start. The account
        must have been created with GECOS codebridge-phase2-<token>. Root must
        already have established that every dedicated path/name was absent before
        this installation: this method does not confer ownership on old files.
        """
        require(isinstance(token, str) and re.fullmatch(r"[a-f0-9]{32}", token), "invalid token")
        parent = self.path(MANIFEST).parent
        info = parent.stat()
        require(info.st_uid == self.owner_uid and stat.S_IMODE(info.st_mode) == 0o700,
                "unsafe preparation directory")
        require(not self.path(MANIFEST).exists() and
                not self.path("/var/lib/codebridge-turn-rollback/exposure.nft.json").exists(),
                "existing preparation refused")
        fields = self.run(["getent", "passwd", "codebridge-turn"]).stdout.strip().split(":")
        require(len(fields) == 7, "account unavailable")
        receipt = {"version": 1, "token": token,
                   "account": {"uid": int(fields[2]), "gid": int(fields[3])},
                   "paths": [], "nft_rules": []}
        self.check_account(receipt)
        self.stopped(receipt)
        snapshot = json.loads(self.run(["nft", "-j", "list", "ruleset"]).stdout)
        require(isinstance(snapshot.get("nftables"), list), "invalid firewall snapshot")
        for item in snapshot["nftables"]:
            chain = item.get("chain", {})
            require(not ((chain.get("family"), chain.get("table"), chain.get("name")) ==
                         ("inet", "filter", "codebridge_turn")) and
                    not self.references(item.get("rule", {}).get("expr")),
                    "existing TURN firewall resource refused")
        for name in (*ROOTS, *UNITS):
            path = self.path(name)
            require(path.exists() or name in ROOTS, "required unit unavailable")
            names = [name]
            if path.is_dir():
                names += ["/" + str(child.relative_to(self.root)) for child in path.rglob("*")]
            for owned in names:
                resource = self.path(owned)
                if not resource.exists():
                    continue
                metadata = resource.lstat()
                is_dir = stat.S_ISDIR(metadata.st_mode)
                require(is_dir or stat.S_ISREG(metadata.st_mode), "foreign resource type")
                receipt["paths"].append({"path": owned, "kind": "directory" if is_dir else "file",
                    "uid": metadata.st_uid, "gid": metadata.st_gid, "mode": stat.S_IMODE(metadata.st_mode),
                    "sha256": None if is_dir else hashlib.sha256(resource.read_bytes()).hexdigest()})
        config = self.path("/etc/codebridge-turn/turnserver.conf").read_text()
        addresses = {}
        for line in config.splitlines():
            key, separator, value = line.strip().partition("=")
            if key in ("listening-ip", "relay-ip"):
                require(separator and key not in addresses, "ambiguous relay address")
                addresses[key] = str(ipaddress.IPv4Address(value))
        require(set(addresses) == {"listening-ip", "relay-ip"} and
                addresses["listening-ip"] == addresses["relay-ip"], "invalid relay address")
        def match(left, right, op="=="):
            return {"match": {"op": op, "left": left, "right": right}}
        planned = (
            ("input", "codebridge-phase2-turn-entry", [
                match({"meta": {"key": "iifname"}}, "eth0"),
                match({"payload": {"protocol": "ip", "field": "daddr"}}, addresses["listening-ip"]),
                {"jump": {"target": "codebridge_turn"}}]),
            ("codebridge_turn", "codebridge-phase2-turn-listener", [
                match({"payload": {"protocol": "tcp", "field": "dport"}}, 3478),
                match({"ct": {"key": "state"}}, "new", "in"), {"accept": None}]),
            ("codebridge_turn", "codebridge-phase2-turn-udp", [
                match({"payload": {"protocol": "udp", "field": "dport"}},
                      {"set": [3478, {"range": [61000, 61063]}]}), {"accept": None}]))
        receipt["nft_rules"] = [{"family": "inet", "table": "filter", "chain": chain,
                                 "handle": None, "expr": expr, "comment": comment + "-" + token}
                                for chain, comment, expr in planned]
        self.validate(receipt)
        self.check_paths(receipt)
        chain = {"family": "inet", "table": "filter", "name": "codebridge_turn",
                 "comment": "codebridge-phase2-" + token}
        transaction = {"nftables": [{"add": {"chain": chain}}] + [
            {"add": {"rule": {key: value for key, value in rule.items() if key != "handle"}}}
            for rule in receipt["nft_rules"]]}
        exposure = "/var/lib/codebridge-turn-rollback/exposure.nft.json"
        self.publish(exposure, transaction)
        self.run(["nft", "--check", "--json", "--file", exposure])
        self.publish(MANIFEST, receipt)
        self.load()
        return {"preparation": "complete", "exposure": "not-applied"}

    def publish(self, name, document):
        path = self.path(name)
        temporary = path.with_name(path.name + ".pending")
        fd = os.open(temporary, os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW, 0o600)
        try:
            with os.fdopen(fd, "w", closefd=False) as stream:
                json.dump(document, stream, separators=(",", ":"))
                stream.flush()
                os.fsync(fd)
            # link publishes atomically without replacing an existing receipt.
            os.link(temporary, path, follow_symlinks=False)
            temporary.unlink()
            directory = os.open(path.parent, os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW)
            try:
                os.fsync(directory)
            finally:
                os.close(directory)
        finally:
            os.close(fd)


    def validate(self, receipt):
        require(set(receipt) == {"version", "token", "account", "paths", "nft_rules"} and
                receipt["version"] == 1 and
                re.fullmatch(r"[a-f0-9]{32}", receipt["token"] or ""), "invalid manifest")
        account = receipt["account"]
        require(set(account) == {"uid", "gid"} and all(type(account[k]) is int and
                0 < account[k] < 65534 for k in account), "invalid account receipt")
        require(isinstance(receipt["paths"], list), "invalid path receipt")
        seen = set()
        for entry in receipt["paths"]:
            require(set(entry) == {"path", "kind", "uid", "gid", "mode", "sha256"},
                    "invalid path receipt")
            name = entry["path"]
            require(isinstance(name, str) and name.startswith("/") and
                    str(Path(name)) == name and ".." not in Path(name).parts,
                    "invalid owned path")
            require(name not in seen and (name in UNITS or any(
                name == root or name.startswith(root + "/") for root in ROOTS)),
                "foreign path refused")
            seen.add(name)
            require(entry["kind"] in ("file", "directory") and
                    entry["uid"] in (0, account["uid"]) and
                    entry["gid"] in (0, account["gid"]) and
                    type(entry["mode"]) is int and 0 <= entry["mode"] <= 0o777 and
                    (entry["sha256"] is None if entry["kind"] == "directory" else
                     isinstance(entry["sha256"], str) and
                     re.fullmatch(r"[0-9a-f]{64}", entry["sha256"])), "invalid path identity")
            if name in UNITS:
                require(entry["kind"] == "file" and entry["uid"] == self.owner_uid and
                        not entry["mode"] & 0o022, "unsafe owned unit")
        require(isinstance(receipt["nft_rules"], list), "invalid firewall receipt")
        handles = set()
        for rule in receipt["nft_rules"]:
            require(set(rule) == {"family", "table", "chain", "handle", "expr", "comment"} and
                    rule["family"] == "inet" and rule["table"] == "filter" and
                    rule["chain"] in COMMENT and (rule["handle"] is None or
                    type(rule["handle"]) is int and rule["handle"] > 0) and
                    isinstance(rule["expr"], list),
                    "invalid firewall identity")
            key = (rule["chain"], rule["comment"])
            require(key not in handles, "duplicate firewall identity")
            handles.add(key)
            allowed = COMMENT[rule["chain"]]
            allowed = {allowed} if isinstance(allowed, str) else allowed
            require(rule["comment"] in {comment + "-" + receipt["token"] for comment in allowed},
                    "foreign firewall comment")
            if rule["chain"] == "input":
                require({"jump": {"target": "codebridge_turn"}} in rule["expr"],
                        "invalid entry rule")
            else:
                require(not self.references(rule["expr"]), "foreign chain reference")

    @staticmethod
    def references(value):
        if isinstance(value, dict):
            return any(k in ("jump", "goto") and isinstance(v, dict) and
                       v.get("target") == "codebridge_turn" or Rollback.references(v)
                       for k, v in value.items())
        return isinstance(value, list) and any(Rollback.references(v) for v in value)

    def check_paths(self, receipt):
        entries = {e["path"]: e for e in receipt["paths"]}
        for name, entry in entries.items():
            path = self.path(name)
            if not path.exists():
                continue
            info = path.lstat()
            require(info.st_uid == entry["uid"] and info.st_gid == entry["gid"] and
                    stat.S_IMODE(info.st_mode) == entry["mode"], "owned path changed")
            if entry["kind"] == "file":
                require(stat.S_ISREG(info.st_mode) and info.st_nlink == 1,
                        "foreign file type")
                require(hashlib.sha256(path.read_bytes()).hexdigest() == entry["sha256"],
                        "owned file changed")
            else:
                require(stat.S_ISDIR(info.st_mode), "foreign directory type")
                for child in path.iterdir():
                    logical = "/" + str(child.relative_to(self.root))
                    require(logical in entries, "unrecorded resource refused")

    def check_account(self, receipt):
        uid, gid = receipt["account"]["uid"], receipt["account"]["gid"]
        user = self.run(["getent", "passwd", "codebridge-turn"], absent=True)
        group = self.run(["getent", "group", "codebridge-turn"], absent=True)
        if user.returncode == 0:
            fields = user.stdout.strip().split(":")
            require(len(fields) == 7 and fields[0] == "codebridge-turn" and
                    fields[2:5] == [str(uid), str(gid), "codebridge-phase2-" + receipt["token"]] and
                    fields[5:] == ["/nonexistent", "/usr/sbin/nologin"], "foreign account refused")
        if group.returncode == 0:
            fields = group.stdout.strip().split(":")
            require(len(fields) == 4 and fields[0] == "codebridge-turn" and
                    fields[2:] == [str(gid), ""], "foreign group refused")
        # Numeric identity reuse is also foreign even when the dedicated name vanished.
        for kind, number in (("passwd", uid), ("group", gid)):
            result = self.run(["getent", kind, str(number)], absent=True)
            require(result.returncode == 2 or result.stdout.startswith("codebridge-turn:"),
                    "numeric account identity reused")
        users = self.run(["getent", "passwd"]).stdout.splitlines()
        require(all(len(row.split(":")) == 7 and
                    (row.split(":")[3] != str(gid) or
                     row.split(":")[0] == "codebridge-turn") for row in users),
                "dedicated group reused")
        groups = self.run(["getent", "group"]).stdout.splitlines()
        require(all(len(row.split(":")) == 4 and
                    "codebridge-turn" not in row.split(":")[3].split(",") for row in groups),
                "dedicated account group membership changed")
        return user.returncode == 0, group.returncode == 0

    def stopped(self, receipt):
        result = self.run(["systemctl", "show", SERVICE, "--no-pager",
                           "--property=LoadState,ActiveState,MainPID,ControlGroup"])
        values = dict(line.split("=", 1) for line in result.stdout.splitlines() if "=" in line)
        require(values.get("LoadState") in ("loaded", "not-found") and
                values.get("ActiveState") in ("inactive", "failed") and
                values.get("MainPID") == "0", "service stop unverified")
        cgroup = values.get("ControlGroup")
        require(cgroup is not None, "cgroup identity unavailable")
        if cgroup:
            require(cgroup == "/system.slice/" + SERVICE, "foreign service cgroup")
            directory = self.path("/sys/fs/cgroup" + cgroup)
            if directory.exists():
                for procs in directory.rglob("cgroup.procs"):
                    require(not procs.is_symlink() and not procs.read_text().strip(),
                            "service cgroup populated")
        proc = self.path("/proc")
        require(proc.is_dir(), "process inspection unavailable")
        for process in proc.iterdir():
            if not process.name.isdigit():
                continue
            try:
                text = (process / "status").read_text()
            except FileNotFoundError:
                continue
            for line in text.splitlines():
                if line.startswith("Uid:"):
                    require(str(receipt["account"]["uid"]) not in line.split()[1:],
                            "owned account process remains")

    def remove_firewall(self, receipt):
        generation = self.firewall.generation()
        snapshot = json.loads(self.run(["nft", "-j", "list", "ruleset"]).stdout)
        require(self.firewall.generation() == generation, 'nft snapshot generation changed')
        require(isinstance(snapshot.get("nftables"), list), "invalid firewall snapshot")
        expected = receipt["nft_rules"]
        matched = set()
        delete = []
        chain_present = False
        for item in snapshot["nftables"]:
            if "chain" in item:
                chain = item["chain"]
                if (chain.get("family"), chain.get("table"), chain.get("name")) == (
                        "inet", "filter", "codebridge_turn"):
                    require(set(chain) <= {"family", "table", "name", "handle", "comment"} and
                            chain.get("comment") == "codebridge-phase2-" + receipt["token"],
                            "foreign chain properties")
                    chain_present = True
            if "rule" not in item:
                continue
            rule = item["rule"]
            owned_chain = (rule.get("family"), rule.get("table"), rule.get("chain")) == (
                "inet", "filter", "codebridge_turn")
            reference = self.references(rule.get("expr"))
            candidates = []
            for index, candidate in enumerate(expected):
                identity = dict(rule)
                if candidate["handle"] is None:
                    require(type(rule.get("handle")) is int and rule["handle"] > 0,
                            "invalid observed firewall handle")
                    identity["handle"] = None
                if identity == candidate:
                    candidates.append(index)
            if candidates:
                require(len(candidates) == 1 and candidates[0] not in matched,
                        "ambiguous owned firewall rule")
                matched.add(candidates[0])
                delete.append(rule)
            else:
                claimed = any(rule.get("comment") == candidate["comment"] or
                              candidate["handle"] is not None and all(
                                  rule.get(key) == candidate[key] for key in
                                  ("family", "table", "chain", "handle")) for candidate in expected)
                require(not claimed, "owned firewall identity changed")
                require(not owned_chain and not reference, "foreign firewall reference refused")
        if delete or chain_present:
            self.firewall.delete(generation, delete, chain_present)

    def stop_unit(self, name):
        identity = self.run(["systemctl", "show", name, "--no-pager",
                             "--property=FragmentPath,DropInPaths"]).stdout
        values = dict(line.split("=", 1) for line in identity.splitlines() if "=" in line)
        require(values == {"FragmentPath": "/etc/systemd/system/" + name, "DropInPaths": ""},
                "service unit override refused")
        self.run(["systemctl", "stop", name])

    def execute(self):
        receipt = self.load()
        unit_receipt = dict(receipt, paths=[entry for entry in receipt["paths"]
                                          if entry["path"] in UNITS])
        self.check_paths(unit_receipt)
        entries = {e["path"]: e for e in receipt["paths"]}
        unit = "/etc/systemd/system/" + SERVICE
        require(unit in entries, "service ownership receipt missing")
        if self.path(unit).exists():
            self.stop_unit(SERVICE)
        if self.path(UNITS[2]).exists():
            require(UNITS[2] in entries, "timer ownership receipt missing")
            self.stop_unit(TIMER)
        self.stopped(receipt)
        self.remove_firewall(receipt)
        # Recheck immediately before deletion; do not recursively remove directories.
        self.check_paths(receipt)
        user, group = self.check_account(receipt)
        self.stopped(receipt)
        for entry in sorted(receipt["paths"], key=lambda e: len(Path(e["path"]).parts), reverse=True):
            path = self.path(entry["path"])
            if path.exists():
                path.unlink() if entry["kind"] == "file" else path.rmdir()
        if user or group:
            # Detect reuse outside the receipt, including mounted persistent filesystems.
            result = self.run(["find", "/", "-path", "/proc", "-prune", "-o",
                               "-path", "/sys", "-prune", "-o", "-path", "/dev", "-prune", "-o",
                               "(", "-uid", str(receipt["account"]["uid"]), "-o",
                               "-gid", str(receipt["account"]["gid"]), ")", "-print"])
            require(not result.stdout.strip(), "account still owns unrecorded resources")
            self.check_account(receipt)
            self.stopped(receipt)
            if user:
                self.run(["userdel", "codebridge-turn"])
            # userdel may remove the private group automatically.
            remaining = self.run(["getent", "group", "codebridge-turn"], absent=True)
            if remaining.returncode == 0:
                self.check_account(receipt)
                self.run(["groupdel", "codebridge-turn"])
        # Reload last: unloading our deleted unit resets its active startup timeout.
        # Account audit/removal must remain covered by TimeoutStartSec.
        self.run(["systemctl", "daemon-reload"])
        return {"rollback": "complete", "evidence": "scoped-local-cleanup"}


def main(argv=None):
    parser = SafeParser(description=__doc__)
    parser.add_argument("--manifest", required=True, choices=[MANIFEST])
    parser.add_argument("--prepare", action="store_true")
    parser.add_argument("--token")
    try:
        args = parser.parse_args(argv)
        require(os.geteuid() == 0, "root required")
        require(bool(args.token) == args.prepare, "invalid preparation arguments")
        tool = Rollback()
        result = tool.prepare(args.token) if args.prepare else tool.execute()
        print(json.dumps(result, separators=(",", ":")))
        return 0
    except Exception:
        print("ERROR: scoped TURN rollback failed; independent manual cleanup required", file=sys.stderr)
        return 1


if __name__ == "__main__":
    sys.exit(main())
