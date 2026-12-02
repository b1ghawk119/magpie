import unittest
from datetime import datetime, timezone
from watch_updates import stale


class WatchUpdates(unittest.TestCase):
    def test_only_dispatches_when_schedule_is_stale(self):
        now = datetime(2026, 12, 2, 12, tzinfo=timezone.utc)
        self.assertTrue(stale([], now))
        self.assertTrue(stale([{'status':'completed','createdAt':'2026-12-02T10:00:00Z'}], now))
        self.assertFalse(stale([{'status':'completed','createdAt':'2026-12-02T11:30:00Z'}], now))
        self.assertFalse(stale([{'status':'in_progress','createdAt':'2026-12-02T10:00:00Z'}], now))
