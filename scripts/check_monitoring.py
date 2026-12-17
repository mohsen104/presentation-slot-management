#!/usr/bin/env python3
"""Verify Grafana provisioning, datasource health and every dashboard PromQL query."""
import argparse
import base64
import json
import os
from pathlib import Path
import urllib.parse
import urllib.request

parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument('--grafana-url', default='http://localhost:3001')
parser.add_argument('--prometheus-url', default='http://localhost:9090')
parser.add_argument('--job', default='go-api')
args = parser.parse_args()
username = os.getenv('GRAFANA_ADMIN_USER', 'admin')
password = os.getenv('GRAFANA_ADMIN_PASSWORD', 'change-me-grafana-local-password')
headers = {'Authorization': 'Basic ' + base64.b64encode((username + ':' + password).encode()).decode()}

def get(url, authenticated=False):
    request = urllib.request.Request(url, headers=headers if authenticated else {})
    with urllib.request.urlopen(request, timeout=20) as response:
        return json.load(response)

health = get(args.grafana_url + '/api/health')
assert health['database'] == 'ok', health
source = get(args.grafana_url + '/api/datasources/uid/prometheus/health', True)
assert source['status'].lower() == 'ok', source
dashboards = []
for path in sorted((Path(__file__).resolve().parents[1] / 'grafana/dashboards').glob('*.json')):
    local = json.loads(path.read_text())
    result = get(args.grafana_url + '/api/dashboards/uid/' + local['uid'], True)
    assert result['meta']['provisioned'], 'Dashboard must be provisioned: ' + local['uid']
    assert result['dashboard']['uid'] == local['uid']
    assert len(result['dashboard']['panels']) == len(local['panels'])
    dashboards.append(local)
up = get(args.prometheus_url + '/api/v1/query?' + urllib.parse.urlencode({'query': 'up{job=' + json.dumps(args.job) + '}'}))
assert up['status'] == 'success' and up['data']['result'], 'API target was not discovered.'
assert all(float(sample['value'][1]) == 1 for sample in up['data']['result']), 'API scrape is DOWN.'
queries = 0
empty = []
for panel in [panel for local in dashboards for panel in local['panels']]:
    for target in panel.get('targets', []):
        expression = target['expr']
        for key, value in {'$__rate_interval': '1m', '$__range': '1h', '$instance': '.*', '$method': '.*', '$route': '.*', '$job': args.job}.items():
            expression = expression.replace(key, value)
        response = get(args.prometheus_url + '/api/v1/query?' + urllib.parse.urlencode({'query': expression}))
        assert response['status'] == 'success', (panel['title'], response)
        queries += 1
        if not response['data']['result']:
            empty.append(panel['title'] + ' / ' + target['refId'])
print('Grafana, provisioned dashboard, Prometheus datasource and API scrape: OK')
print('PromQL queries verified:', queries)
if empty:
    print('Query targets without matching series (normal for unseen status codes / no traffic):', ', '.join(sorted(set(empty))))
