import contextlib
import importlib.util
import io
from pathlib import Path
import subprocess
import sys
import unittest
from unittest.mock import patch

spec = importlib.util.spec_from_file_location('launchd_status', Path(__file__).with_name('status.py'))
status = importlib.util.module_from_spec(spec)
spec.loader.exec_module(status)


class LaunchdMetadataTests(unittest.TestCase):
    def test_current_context_running_stopped_and_absent_are_distinct(self):
        text = 'PID\tStatus\tLabel\n123\t0\tcom.example.live\n-\t-9\tcom.example.stopped\n'
        self.assertEqual(status.job_status(text, 'com.example.live'),
                         {'loaded_in_current_context': True, 'pid': 123, 'last_exit_status': 0})
        self.assertEqual(status.job_status(text, 'com.example.stopped'),
                         {'loaded_in_current_context': True, 'pid': None, 'last_exit_status': -9})
        self.assertEqual(status.job_status(text, 'com.example.absent'),
                         {'loaded_in_current_context': False, 'pid': None, 'last_exit_status': None})

    def test_override_absence_is_not_false_and_exact_label_is_required(self):
        for value, expected in [('true', 'disabled'), ('disabled', 'disabled'),
                                ('false', 'enabled'), ('enabled', 'enabled')]:
            with self.subTest(value=value):
                text = 'disabled services = {\n "com.example.target" => ' + value + '\n}'
                self.assertEqual(status.override_status(text, 'com.example.target'), expected)
        self.assertEqual(status.override_status(
            'disabled services = {\n "com.example.target.other" => true\n}', 'com.example.target'), 'absent')

    def test_unknown_or_ambiguous_metadata_fails_closed(self):
        for text in ['', 'unexpected format', 'PID Status Label\n0 0 com.example.target\n',
                     'PID Status Label\n1 0 com.example.target\n2 0 com.example.target\n']:
            with self.subTest(text=text), self.assertRaises(status.StatusError):
                status.job_status(text, 'com.example.target')
        for text in ['', 'not an override table',
                     'disabled services = {\n"com.example.target" => maybe\n}',
                     'disabled services = {\n"com.example.other" => unknown\n}',
                     'disabled services = { unexpected\n}',
                     'disabled services = {\n"com.example.target" => true\n"com.example.target" => false\n}']:
            with self.subTest(text=text), self.assertRaises(status.StatusError):
                status.override_status(text, 'com.example.target')

    def test_failed_command_content_never_crosses_cli_output(self):
        sentinel = 'SYNTHETIC_ENV_VALUE_DO_NOT_ECHO'
        failed = subprocess.CompletedProcess([], 1, sentinel, sentinel)
        with patch.object(status.subprocess, 'run', return_value=failed), \
                patch.object(sys, 'argv', ['status.py', 'com.example.target']), \
                contextlib.redirect_stdout(io.StringIO()) as out:
            self.assertEqual(status.main(), 1)
        self.assertNotIn(sentinel, out.getvalue())
        self.assertEqual(out.getvalue().strip(), '{"status": "unknown", "error": "launchctl_query_failed"}')
        timeout = subprocess.TimeoutExpired('SYNTHETIC_ARG', 5, output=sentinel, stderr=sentinel)
        with patch.object(status.subprocess, 'run', side_effect=timeout):
            with self.assertRaisesRegex(status.StatusError, '^launchctl_unavailable$'):
                status.inspect('com.example.target')

    def test_invalid_label_cannot_become_a_command_or_diagnostic(self):
        for label in ['gui/501/com.example', '-print', 'com.example\nSYNTHETIC_ENV', 'a' * 256]:
            with self.subTest(label=label), self.assertRaisesRegex(status.StatusError, '^invalid_label$'):
                status.inspect(label)


if __name__ == '__main__':
    unittest.main()
