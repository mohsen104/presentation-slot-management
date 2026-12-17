#!/usr/bin/env python3
"""Generate read-only HTTP traffic so a local monitoring dashboard has samples."""
import argparse
import time
import urllib.error
import urllib.request
from collections import Counter

parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument('--url', default='http://localhost:8000')
parser.add_argument('--duration', type=float, default=60)
parser.add_argument('--interval', type=float, default=1)
args = parser.parse_args()
if args.duration <= 0 or args.interval <= 0:
    parser.error('duration and interval must be positive')
paths = ['/api/v1/items', '/api/v1/me', '/monitoring-sample-not-found']
counts = Counter()
deadline = time.monotonic() + args.duration
index = 0
while time.monotonic() < deadline:
    path = paths[index % len(paths)]
    index += 1
    try:
        with urllib.request.urlopen(args.url.rstrip('/') + path, timeout=5) as response:
            counts[response.status] += 1
    except urllib.error.HTTPError as error:
        counts[error.code] += 1
        error.close()
    except OSError:
        counts['connection_error'] += 1
    time.sleep(args.interval)
print('Read-only traffic completed:', dict(counts))
print('401 and 404 are expected sample responses; no account or item was created.')
