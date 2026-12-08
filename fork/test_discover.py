import unittest
from discover import pending


def release(tag, day):
    return {'tag_name': tag, 'published_at': day}


def run(tag, status='completed', source='now'):
    return {'displayTitle': 'Build ' + tag, 'status': status, 'headSha': source}


class Discovery(unittest.TestCase):
    def test_newest_stable_and_beta_before_backlog(self):
        rows = [release('v0.1.1', '1'), release('v0.1.2', '2'), release('v0.1.3-beta.1', '3')]
        self.assertEqual(pending(rows, [], [], 'now'), ['v0.1.3-beta.1', 'v0.1.2'])

    def test_published_revision_and_active_build_not_duplicated(self):
        rows = [release('v0.1.1', '1'), release('v0.1.2', '2'), release('v0.1.3', '3')]
        self.assertEqual(pending(rows, ['v0.1.1+hawk.2'], [run('v0.1.3', 'in_progress')], 'now'), ['v0.1.2'])
        self.assertEqual(pending(rows, [], [run('v0.1.2', 'queued'), run('v0.1.3', 'in_progress')], 'now'), [])

    def test_failed_build_bounded_until_source_changes(self):
        rows = [release('v0.1.1', '1')]
        runs = [run('v0.1.1'), run('v0.1.1')]
        self.assertEqual(pending(rows, [], runs, 'now'), [])
        self.assertEqual(pending(rows, [], runs, 'fixed'), ['v0.1.1'])
