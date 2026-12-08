"""Discover every upstream release, newest first, without flooding macOS runners."""
import json
import os
import re
import subprocess
from collections import Counter

START = '2026-11-24T03:13:55Z'
TAG = re.compile(r'v\d+\.\d+\.\d+(?:-[0-9A-Za-z.-]+)?')
MAX_ACTIVE = 2
MAX_ATTEMPTS = 2


def gh(*args):
    return subprocess.check_output(['gh', *args], text=True)


def releases(repo):
    for page in range(1, 10000):
        rows = json.loads(gh('api', f'repos/{repo}/releases?per_page=100&page={page}'))
        yield from (r for r in rows if not r['draft'] and r['published_at'] >= START)
        if len(rows) < 100 or all(r['created_at'] < '2026-11-23' for r in rows):
            break


def pending(upstream, built, runs, source):
    built = {tag.split('+hawk.')[0] for tag in built}
    active = {r['displayTitle'] for r in runs if r['status'] != 'completed'}
    slots = max(0, MAX_ACTIVE - sum(r['status'] != 'completed' for r in runs))
    attempts = Counter(r['displayTitle'] for r in runs if r['headSha'] == source)
    result = []
    for release in sorted(upstream, key=lambda r: r['published_at'], reverse=True):
        tag = release['tag_name']
        title = 'Build ' + tag
        if (TAG.fullmatch(tag) and tag not in built and title not in active
                and attempts[title] < MAX_ATTEMPTS):
            result.append(tag)
    return result[:slots]


def main():
    repo = os.environ['GITHUB_REPOSITORY']
    source = os.environ['GITHUB_SHA']
    built = {r['tag_name'] for r in releases(repo)}
    runs = json.loads(gh('run', 'list', '-R', repo, '--workflow', 'fork-release.yml',
                        '-L', '1000', '--json', 'status,displayTitle,headSha'))
    for tag in pending(list(releases('yetone/magpie-releases')), built, runs, source):
        print('Build', tag, flush=True)
        gh('workflow', 'run', 'fork-release.yml', '-R', repo, '--ref', 'main', '-f', f'tag={tag}')


if __name__ == '__main__':
    main()
