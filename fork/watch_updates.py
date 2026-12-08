"""Backup for a GitHub schedule that stops firing; safe to run repeatedly."""
import json
import os
import subprocess
import sys
from datetime import datetime, timedelta, timezone
from pathlib import Path

REPO = 'b1ghawk119/magpie'
DISABLED = 'Actions has been disabled for this repository'


def created(row):
    return datetime.fromisoformat(row['createdAt'].replace('Z', '+00:00'))


def stale(rows, now):
    if any(r['status'] != 'completed' for r in rows):
        return False
    return not rows or max(map(created, rows)) < now - timedelta(minutes=45)


def runs(workflow):
    return json.loads(subprocess.check_output([
        'gh', 'run', 'list', '-R', REPO, '--workflow', workflow, '-L', '5',
        '--json', 'status,createdAt'], text=True, timeout=45))


def watch(blocked, now):
    rows = runs('fork-sync.yml')
    if blocked.exists():
        denied_at = datetime.fromisoformat(blocked.read_text().strip())
        if not any(created(r) > denied_at for r in rows + runs('fork-release.yml')):
            print(f'{REPO}: GitHub rejected Actions dispatch at {denied_at.isoformat()}. '
                  'Waiting for a new GitHub run before resuming.', file=sys.stderr)
            return 1
        blocked.unlink()
        print('GitHub accepted a new run. Resuming release discovery checks.')
    if not stale(rows, now):
        print('GitHub discovery is recent or running.')
        return 0

    result = subprocess.run(['gh', 'workflow', 'run', 'fork-sync.yml', '-R', REPO],
                            capture_output=True, text=True, timeout=45)
    if result.returncode:
        print(result.stderr.strip(), file=sys.stderr)
        if 'HTTP 422' in result.stderr and DISABLED in result.stderr:
            blocked.parent.mkdir(mode=0o700, parents=True, exist_ok=True)
            blocked.write_text(now.isoformat() + '\n')
            print('Paused automatic dispatch until GitHub accepts a new run.', file=sys.stderr)
        return result.returncode
    print('Dispatched upstream discovery and update-feed refresh.')
    return 0


def main():
    state_dir = Path(os.environ.get('STATE_DIRECTORY',
                                    Path.home() / '.local/state/magpie-updates-watch'))
    return watch(state_dir / 'dispatch-blocked', datetime.now(timezone.utc))


if __name__ == '__main__':
    sys.exit(main())
