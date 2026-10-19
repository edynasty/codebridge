"""Filesystem/command-state regressions only; no host service or firewall commands."""
import contextlib
import copy
import hashlib
import io
import json
import os
from pathlib import Path
import re
from types import SimpleNamespace
import tempfile
import unittest

import turn_rollback as rollback


class Runner:
    def __init__(self, receipt):
        self.receipt = receipt
        self.calls = []
        self.user = self.group = True
        self.active = True
        self.ignore_stop = False
        self.foreign_files = ""
        self.overrides = ""
        self.runtime_directory = None
        self.rules = [{"chain": {"family": "inet", "table": "filter",
                                  "name": "codebridge_turn", "handle": 20,
                                  "comment": "codebridge-phase2-" + receipt["token"]}}]
        self.rules += [{"rule": copy.deepcopy(r)} for r in receipt["nft_rules"]]
        self.foreign_rule = {"rule": {"family": "inet", "table": "filter", "chain": "input",
                                      "handle": 1, "expr": [{"accept": None}], "comment": "business"}}
        self.rules.append(copy.deepcopy(self.foreign_rule))

    def __call__(self, argv, *, input=None):
        self.calls.append((argv, input))
        code, out = 0, ""
        if argv[0] == "getent":
            kind = argv[1]
            number = self.receipt["account"]["uid" if kind == "passwd" else "gid"]
            if len(argv) == 3 and argv[2] not in ("codebridge-turn", str(number)):
                raise AssertionError("unexpected identity query")
            exists = self.user if kind == "passwd" else self.group
            if exists:
                if kind == "passwd":
                    out = "codebridge-turn:x:%d:%d:codebridge-phase2-%s:/nonexistent:/usr/sbin/nologin\n" % (
                        self.receipt["account"]["uid"], self.receipt["account"]["gid"], self.receipt["token"])
                else:
                    out = "codebridge-turn:x:%d:\n" % number
            elif len(argv) == 3:
                code = 2
        elif argv[:2] == ["systemctl", "show"]:
            if "--property=FragmentPath,DropInPaths" in argv:
                out = "FragmentPath=%s\nDropInPaths=%s\n" % (
                    "/etc/systemd/system/" + argv[2], self.overrides)
            else:
                out = "LoadState=loaded\nActiveState=%s\nMainPID=%s\nControlGroup=/system.slice/codebridge-turn.service\n" % (
                    "active" if self.active else "inactive", "123" if self.active else "0")
        elif argv[:2] == ["systemctl", "stop"]:
            if argv[2] == rollback.SERVICE and not self.ignore_stop:
                self.active = False
                if self.runtime_directory is not None:
                    (self.runtime_directory / "turnserver.pid").unlink()
                    self.runtime_directory.rmdir()
        elif argv[:2] == ["systemctl", "daemon-reload"]:
            pass
        elif argv[:2] == ["nft", "-j"]:
            out = json.dumps({"nftables": self.rules})
        elif argv == ["nft", "--file", "-"]:
            for line in input.splitlines():
                matched = re.fullmatch(r"delete rule inet filter (input|codebridge_turn) handle (\d+)", line)
                if matched:
                    self.rules = [item for item in self.rules if not (
                        "rule" in item and item["rule"]["chain"] == matched[1] and
                        item["rule"]["handle"] == int(matched[2]))]
                elif line == "delete chain inet filter codebridge_turn":
                    if any(item.get("rule", {}).get("chain") == "codebridge_turn" for item in self.rules):
                        raise AssertionError("deleting nonempty chain")
                    self.rules = [item for item in self.rules if "chain" not in item]
                else:
                    raise AssertionError("unexpected nft command")
        elif argv[:3] == ["nft", "--check", "--json"]:
            pass
        elif argv[0] == "find":
            out = self.foreign_files
        elif argv == ["userdel", "codebridge-turn"]:
            self.user = False
        elif argv == ["groupdel", "codebridge-turn"]:
            self.group = False
        else:
            raise AssertionError("unexpected command")
        return SimpleNamespace(returncode=code, stdout=out, stderr="")


class KernelFixture:
    """Atomic generation/commit behavior; never opens a host netlink socket."""
    def __init__(self, runner):
        self.runner = runner
        self.number = 1
        self.before_delete = None
        self.fail = False

    def generation(self):
        return self.number

    def delete(self, generation, rules, chain_present):
        if self.before_delete:
            self.before_delete()
        if self.fail or generation != self.number:
            raise rollback.RollbackError('fixture kernel rejects stale generation')
        lines = ['delete rule inet filter %s handle %d' % (r['chain'], r['handle']) for r in rules]
        if chain_present:
            lines.append('delete chain inet filter codebridge_turn')
        self.runner(['nft', '--file', '-'], input='\n'.join(lines) + '\n')
        self.number += 1


class RollbackTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)
        self.receipt = {"version": 1, "token": "a" * 32,
                        "account": {"uid": os.getuid() or 995, "gid": os.getgid() or 995},
                        "paths": [], "nft_rules": []}
        self.add_resource("/etc/codebridge-turn", directory=True)
        self.add_resource("/etc/codebridge-turn/private", directory=True)
        self.add_resource("/etc/codebridge-turn/private/rest.key", content=b"private-fixture-value")
        self.add_resource(rollback.UNITS[0], content=b"[Service]\nRuntimeMaxSec=1800\n")
        self.add_resource("/opt/codebridge-turn", directory=True)
        self.add_resource("/opt/codebridge-turn/4.18.0", directory=True)
        self.add_resource("/opt/codebridge-turn/4.18.0/turnserver", content=b"fixture-binary")
        for chain, handle, comment, expr in (
                ("input", 26, "codebridge-phase2-turn-entry", [{"jump": {"target": "codebridge_turn"}}]),
                ("codebridge_turn", 27, "codebridge-phase2-turn-listener", [{"accept": None}]),
                ("codebridge_turn", 28, "codebridge-phase2-turn-udp", [{"accept": None}])):
            self.receipt["nft_rules"].append({"family": "inet", "table": "filter", "chain": chain,
                                               "handle": handle,
                                               "comment": comment + "-" + self.receipt["token"], "expr": expr})
        (self.root / "proc").mkdir()
        self.manifest = self.root / rollback.MANIFEST[1:]
        self.manifest.parent.mkdir(parents=True, mode=0o700)
        self.save()
        self.runner = Runner(self.receipt)
        self.kernel = KernelFixture(self.runner)
        self.tool = rollback.Rollback(self.root, self.runner, owner_uid=os.getuid(), firewall=self.kernel)

    def add_resource(self, name, *, directory=False, content=b""):
        path = self.root / name[1:]
        path.parent.mkdir(parents=True, exist_ok=True)
        if directory:
            path.mkdir(mode=0o700)
        else:
            path.write_bytes(content)
            path.chmod(0o600)
        info = path.stat()
        self.receipt["paths"].append({"path": name, "kind": "directory" if directory else "file",
                                     "uid": info.st_uid, "gid": info.st_gid,
                                     "mode": info.st_mode & 0o777,
                                     "sha256": None if directory else hashlib.sha256(content).hexdigest()})
        return path

    def save(self):
        self.manifest.write_text(json.dumps(self.receipt))
        self.manifest.chmod(0o600)

    def assert_private_survives(self):
        self.assertTrue((self.root / "etc/codebridge-turn/private/rest.key").exists())

    def test_complete_cleanup_and_repeat_preserve_foreign_rules(self):
        result = self.tool.execute()
        self.assertEqual(result["rollback"], "complete")
        self.assertFalse(self.runner.user)
        self.assertFalse(self.runner.group)
        self.assertEqual(self.runner.rules, [self.runner.foreign_rule])
        self.assertFalse((self.root / "etc/codebridge-turn").exists())
        self.assertTrue(self.manifest.exists())
        self.assertEqual(self.tool.execute()["rollback"], "complete")
        stop = next(i for i, (argv, _) in enumerate(self.runner.calls) if argv[:2] == ["systemctl", "stop"])
        firewall = next(i for i, (argv, _) in enumerate(self.runner.calls) if argv == ["nft", "--file", "-"])
        self.assertLess(stop, firewall)

    def test_partial_install_missing_resources(self):
        (self.root / "etc/codebridge-turn/private/rest.key").unlink()
        self.runner.rules = [self.runner.foreign_rule]
        self.runner.user = self.runner.group = False
        self.assertEqual(self.tool.execute()["rollback"], "complete")

    def test_already_removed_unit_but_running_service_refused(self):
        (self.root / rollback.UNITS[0][1:]).unlink()
        with self.assertRaises(rollback.RollbackError):
            self.tool.execute()
        self.assert_private_survives()
        self.assertFalse(any(argv[:2] == ["nft", "--file"] for argv, _ in self.runner.calls))

    def test_stop_failure_leaves_private_files_and_firewall(self):
        self.runner.ignore_stop = True
        before = copy.deepcopy(self.runner.rules)
        with self.assertRaises(rollback.RollbackError):
            self.tool.execute()
        self.assert_private_survives()
        self.assertEqual(before, self.runner.rules)

    def test_cgroup_descendant_blocks_cleanup(self):
        path = self.root / "sys/fs/cgroup/system.slice/codebridge-turn.service/child"
        path.mkdir(parents=True)
        (path / "cgroup.procs").write_text("123\n")
        with self.assertRaises(rollback.RollbackError):
            self.tool.execute()
        self.assert_private_survives()

    def test_account_process_blocks_cleanup(self):
        path = self.root / "proc/123"
        path.mkdir()
        (path / "status").write_text("Uid:\t%d\t%d\t%d\t%d\n" % ((self.receipt["account"]["uid"],) * 4))
        with self.assertRaises(rollback.RollbackError):
            self.tool.execute()
        self.assert_private_survives()

    def test_modified_file_and_unrecorded_child_refused(self):
        path = self.root / "etc/codebridge-turn/private/rest.key"
        path.write_bytes(b"changed")
        with self.assertRaises(rollback.RollbackError):
            self.tool.execute()
        self.assertFalse(self.runner.active)
        self.assertEqual(self.runner.rules, [self.runner.foreign_rule])
        self.assert_private_survives()
        path.write_bytes(b"private-fixture-value")
        foreign = path.parent / "foreign"
        foreign.write_text("not owned")
        with self.assertRaises(rollback.RollbackError):
            self.tool.execute()
        self.assertTrue(foreign.exists())

    def test_symlink_and_hardlink_resources_refused(self):
        path = self.root / "etc/codebridge-turn/private/rest.key"
        other = self.root / "unrelated"
        other.write_bytes(b"private-fixture-value")
        path.unlink()
        path.symlink_to(other)
        with self.assertRaises(rollback.RollbackError):
            self.tool.execute()
        path.unlink()
        os.link(other, path)
        with self.assertRaises(rollback.RollbackError):
            self.tool.execute()
        self.assertTrue(other.exists())

    def test_foreign_rule_in_owned_chain_or_foreign_reference_refused(self):
        for chain, expr in (("codebridge_turn", [{"accept": None}]),
                            ("output", [{"goto": {"target": "codebridge_turn"}}])):
            with self.subTest(chain=chain):
                extra = {"rule": {"family": "inet", "table": "filter", "chain": chain,
                                   "handle": 91, "expr": expr, "comment": "foreign"}}
                self.runner.rules.append(extra)
                with self.assertRaises(rollback.RollbackError):
                    self.tool.execute()
                self.assert_private_survives()
                self.runner.rules.remove(extra)

    def test_owned_handle_reused_or_expression_changed_refused(self):
        self.runner.rules[1]["rule"]["expr"] = [{"accept": None}]
        with self.assertRaises(rollback.RollbackError):
            self.tool.execute()
        self.assert_private_survives()

    def test_hook_chain_and_unit_override_refused(self):
        self.runner.rules[0]["chain"]["hook"] = "input"
        with self.assertRaises(rollback.RollbackError):
            self.tool.execute()
        self.assert_private_survives()
        self.runner.rules[0]["chain"].pop("hook")
        self.runner.overrides = "/foreign/override.conf"
        with self.assertRaises(rollback.RollbackError):
            self.tool.execute()
        self.assert_private_survives()

    def test_foreign_path_and_insecure_manifest_refused(self):
        self.receipt["paths"][0]["path"] = "/etc/unrelated"
        self.save()
        with self.assertRaises(rollback.RollbackError):
            self.tool.execute()
        self.receipt["paths"][0]["path"] = "/etc/codebridge-turn"
        self.save()
        self.manifest.chmod(0o644)
        with self.assertRaises(rollback.RollbackError):
            self.tool.execute()
        self.assertEqual(self.runner.calls, [])

    def test_external_account_resources_preserve_account(self):
        self.runner.foreign_files = "/private-unrecorded-resource\n"
        with self.assertRaises(rollback.RollbackError):
            self.tool.execute()
        self.assertTrue(self.runner.user)
        self.assertTrue(self.runner.group)
        self.assertEqual(self.runner.rules, [self.runner.foreign_rule])

    def test_runtime_directory_is_removed_by_service_stop(self):
        runtime = self.add_resource("/run/codebridge-turn", directory=True)
        (runtime / "turnserver.pid").write_text("123\n")
        self.save()
        self.runner.runtime_directory = runtime
        self.assertEqual(self.tool.execute()["rollback"], "complete")
        self.assertFalse(runtime.exists())

    def test_numeric_identity_reuse_and_foreign_account_marker_refused(self):
        runner = self.runner
        for numeric in (True, False):
            def changed(argv, *, input=None):
                result = runner(argv, input=input)
                if argv[0:2] == ["getent", "passwd"] and len(argv) == 3:
                    if numeric and argv[2].isdigit():
                        result.stdout = result.stdout.replace("codebridge-turn:", "foreign:", 1)
                    elif not numeric and argv[2] == "codebridge-turn":
                        result.stdout = result.stdout.replace("codebridge-phase2-", "foreign-owner-")
                return result
            self.tool.runner = changed
            with self.assertRaises(rollback.RollbackError):
                self.tool.execute()
            self.assert_private_survives()
            self.assertFalse(any(argv[0] == "userdel" for argv, _ in runner.calls))

    def test_crash_after_atomic_firewall_apply_before_handle_recording(self):
        # Live firewall has real handles; the pre-exposure receipt still has null.
        for rule in self.receipt["nft_rules"]:
            rule["handle"] = None
        self.save()
        self.assertEqual(self.tool.execute()["rollback"], "complete")
        self.assertEqual(self.runner.rules, [self.runner.foreign_rule])

    def test_duplicate_exact_rule_is_ambiguous_not_owned(self):
        for rule in self.receipt["nft_rules"]:
            rule["handle"] = None
        self.save()
        duplicate = copy.deepcopy(self.runner.rules[1])
        duplicate["rule"]["handle"] = 92
        self.runner.rules.append(duplicate)
        with self.assertRaises(rollback.RollbackError):
            self.tool.execute()
        self.assert_private_survives()
        self.assertFalse(any(argv == ["nft", "--file", "-"] for argv, _ in self.runner.calls))

    def test_unmarked_same_named_chain_is_never_adopted(self):
        self.runner.rules[0]["chain"].pop("comment")
        with self.assertRaises(rollback.RollbackError):
            self.tool.execute()
        self.assert_private_survives()

    def test_firewall_transaction_failure_preserves_private_resources(self):
        self.kernel.fail = True
        with self.assertRaises(rollback.RollbackError):
            self.tool.execute()
        self.assert_private_survives()
        self.assertTrue(self.runner.user)

    def test_replacement_after_ownership_snapshot_preserves_foreign_rule(self):
        replacement = None
        def concurrent_writer():
            nonlocal replacement
            rule = next(item['rule'] for item in self.runner.rules
                        if item.get('rule', {}).get('handle') == 26)
            rule.update(expr=[{'accept': None}], comment='concurrent-business')
            replacement = copy.deepcopy(rule)
            self.kernel.number += 1
        self.kernel.before_delete = concurrent_writer
        with self.assertRaises(rollback.RollbackError):
            self.tool.execute()
        self.assertIn({'rule': replacement}, self.runner.rules)
        self.assertTrue(any('chain' in item for item in self.runner.rules))
        self.assert_private_survives()
        self.assertTrue(self.runner.user)

    def test_generation_drift_during_snapshot_has_no_firewall_or_private_deletion(self):
        before = copy.deepcopy(self.runner.rules)
        values = iter((1, 2))
        self.kernel.generation = lambda: next(values)
        with self.assertRaises(rollback.RollbackError):
            self.tool.execute()
        self.assertEqual(self.runner.rules, before)
        self.assert_private_survives()

    def test_zero_generation_never_reaches_kernel_wildcard_commit(self):
        with self.assertRaises(rollback.RollbackError):
            rollback.NftKernel().delete(0, [], True)

    def test_prepare_persists_private_receipt_before_any_exposure(self):
        self.manifest.unlink()
        self.runner.active = False
        self.runner.rules = [self.runner.foreign_rule]
        self.add_resource("/etc/codebridge-turn/turnserver.conf",
                          content=b"listening-ip=192.0.2.1\nrelay-ip=192.0.2.1\n")
        for unit in rollback.UNITS[1:]:
            self.add_resource(unit, content=b"[Unit]\nDescription=owned fixture\n")
        result = self.tool.prepare(self.receipt["token"])
        self.assertEqual(result["exposure"], "not-applied")
        loaded = self.tool.load()
        self.assertTrue(all(rule["handle"] is None for rule in loaded["nft_rules"]))
        exposure = self.manifest.parent / "exposure.nft.json"
        self.assertEqual(exposure.stat().st_mode & 0o777, 0o600)
        transaction = json.loads(exposure.read_text())
        self.assertEqual(len(transaction["nftables"]), 4)
        self.assertEqual(self.runner.rules, [self.runner.foreign_rule])
        self.assertFalse(any(argv[:2] == ["systemctl", "start"] or argv == ["nft", "--file", "-"]
                             for argv, _ in self.runner.calls))
        # Simulate the committed atomic transaction, without persisting handles.
        self.runner.rules = [{"chain": transaction["nftables"][0]["add"]["chain"]}]
        for handle, item in enumerate(transaction["nftables"][1:], 30):
            rule = dict(item["add"]["rule"], handle=handle)
            self.runner.rules.append({"rule": rule})
        self.runner.rules.append(self.runner.foreign_rule)
        self.assertEqual(self.tool.execute()["rollback"], "complete")
        self.assertEqual(self.runner.rules, [self.runner.foreign_rule])

    def test_preparation_never_overwrites_existing_receipt(self):
        before = self.manifest.read_bytes()
        with self.assertRaises(rollback.RollbackError):
            self.tool.prepare(self.receipt["token"])
        self.assertEqual(before, self.manifest.read_bytes())

    def test_private_unit_drift_requires_independent_manual_stop(self):
        (self.root / rollback.UNITS[0][1:]).write_bytes(b"foreign ExecStop")
        with self.assertRaises(rollback.RollbackError):
            self.tool.execute()
        self.assertTrue(self.runner.active)
        self.assertEqual(self.runner.calls, [])

    def test_errors_do_not_emit_input_payloads(self):
        error = io.StringIO()
        with contextlib.redirect_stderr(error):
            result = rollback.main(["--manifest", "private-input-value"])
        self.assertEqual(result, 1)
        self.assertNotIn("private-input-value", error.getvalue())


if __name__ == "__main__":
    unittest.main()
