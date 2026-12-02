"""Backup for a GitHub schedule that stops firing; safe to run repeatedly."""
import json
import subprocess
from datetime import datetime, timedelta, timezone

REPO = 'b1ghawk119/magpie'


def stale(rows, now):
    if any(r['status'] != 'completed' for r in rows):
        return False
    return not rows or max(datetime.fromisoformat(r['createdAt'].replace('Z', '+00:00'))
                           for r in rows) < now - timedelta(minutes=45)


def main():
    rows = json.loads(subprocess.check_output([
        'gh', 'run', 'list', '-R', REPO, '--workflow', 'fork-sync.yml', '-L', '5',
        '--json', 'status,createdAt'], text=True, timeout=45))
    if stale(rows, datetime.now(timezone.utc)):
        subprocess.run(['gh', 'workflow', 'run', 'fork-sync.yml', '-R', REPO],
                       check=True, timeout=45)
        print('Dispatched upstream discovery and update-feed refresh.')
    else:
        print('GitHub discovery is recent or running.')


if __name__ == '__main__':
    main()
