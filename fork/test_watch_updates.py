import contextlib
import io
import subprocess
import tempfile
import unittest
from datetime import datetime, timedelta, timezone
from pathlib import Path
from unittest.mock import patch
from watch_updates import stale, watch


class WatchUpdates(unittest.TestCase):
    now = datetime(2026, 12, 2, 12, tzinfo=timezone.utc)

    def test_only_dispatches_when_schedule_is_stale(self):
        now = datetime(2026, 12, 2, 12, tzinfo=timezone.utc)
        self.assertTrue(stale([], now))
        self.assertTrue(stale([{'status':'completed','createdAt':'2026-12-02T10:00:00Z'}], now))
        self.assertFalse(stale([{'status':'completed','createdAt':'2026-12-02T11:30:00Z'}], now))
        self.assertFalse(stale([{'status':'in_progress','createdAt':'2026-12-02T10:00:00Z'}], now))

    @patch('watch_updates.subprocess.run')
    @patch('watch_updates.runs', return_value=[])
    def test_disabled_dispatch_pauses_until_new_run(self, runs, dispatch):
        dispatch.return_value = subprocess.CompletedProcess(
            [], 1, '', 'gh: Actions has been disabled for this repository. (HTTP 422)')
        with tempfile.TemporaryDirectory() as directory, \
                contextlib.redirect_stdout(io.StringIO()), contextlib.redirect_stderr(io.StringIO()):
            blocked = Path(directory) / 'dispatch-blocked'
            self.assertEqual(watch(blocked, self.now), 1)
            self.assertEqual(watch(blocked, self.now + timedelta(minutes=30)), 1)
            self.assertEqual(dispatch.call_count, 1)

            runs.return_value = [{'status': 'completed', 'createdAt': '2026-12-02T12:45:00Z'}]
            self.assertEqual(watch(blocked, self.now + timedelta(hours=1)), 0)
            self.assertFalse(blocked.exists())
            self.assertEqual(dispatch.call_count, 1)

    @patch('watch_updates.subprocess.run')
    @patch('watch_updates.runs', return_value=[])
    def test_other_dispatch_errors_do_not_pause(self, runs, dispatch):
        dispatch.return_value = subprocess.CompletedProcess([], 1, '', 'gh: HTTP 422: invalid ref')
        with tempfile.TemporaryDirectory() as directory, contextlib.redirect_stderr(io.StringIO()):
            blocked = Path(directory) / 'dispatch-blocked'
            self.assertEqual(watch(blocked, self.now), 1)
            self.assertFalse(blocked.exists())
