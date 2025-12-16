#!/usr/bin/env python3
"""Measure real HTTP samples; uses only the Python standard library."""
import argparse
import concurrent.futures
import datetime
import json
import math
import os
import platform
import statistics
import time
import urllib.request

p = argparse.ArgumentParser()
p.add_argument('--url', default='http://localhost:8080')
p.add_argument('--requests', type=int, default=1000)
p.add_argument('--concurrency', type=int, default=8)
p.add_argument('--mode', choices=['transactions', 'monthly', 'yearly', 'daily'], default='transactions')
p.add_argument('--output', default='results/load.json')
a = p.parse_args()
if a.requests < 20 or a.concurrency < 1:
    p.error('use at least 20 requests and positive concurrency')
password = os.environ['BENCH_PASSWORD']
req = urllib.request.Request(a.url + '/api/auth/login', data=json.dumps({'username': 'bench@example.test', 'password': password}).encode(), headers={'Content-Type': 'application/json'})
with urllib.request.urlopen(req, timeout=30) as r:
    token = json.load(r)['token']
paths = {'transactions': '/api/transactions?limit=50&startDate=2025-01-01&endDate=2025-12-31', 'monthly': '/api/reports/monthly/2025/1', 'yearly': '/api/reports/yearly/2025'}
def sample(i):
    mode = ['transactions', 'monthly', 'yearly'][i % 3] if a.mode == 'daily' else a.mode
    req = urllib.request.Request(a.url + paths[mode], headers={'Authorization': 'Bearer ' + token})
    started = time.perf_counter()
    try:
        with urllib.request.urlopen(req, timeout=30) as r:
            r.read()
            return (time.perf_counter() - started) * 1000, r.status, mode
    except Exception as e:
        return (time.perf_counter() - started) * 1000, str(e), mode
for i in range(20):
    sample(i)
started = time.perf_counter()
if a.mode == 'daily':
    # 1,800 requests/day = one request every 48 seconds. Foreground soak test.
    samples = []
    for i in range(a.requests):
        time.sleep(max(0, started + i * 48 - time.perf_counter()))
        samples.append(sample(i))
else:
    with concurrent.futures.ThreadPoolExecutor(max_workers=a.concurrency) as pool:
        samples = list(pool.map(sample, range(a.requests)))
result = {'timestamp': datetime.datetime.now(datetime.timezone.utc).isoformat(), 'platform': platform.platform(), 'mode': a.mode, 'requests': a.requests, 'concurrency': 1 if a.mode == 'daily' else a.concurrency, 'elapsed_seconds': time.perf_counter() - started, 'failures': sum(status != 200 for _, status, _ in samples), 'by_endpoint': {}}
for mode in sorted(set(s[2] for s in samples)):
    times = sorted(ms for ms, status, m in samples if status == 200 and m == mode)
    result['by_endpoint'][mode] = {'successful_samples': len(times), 'p50_ms': statistics.median(times) if times else None, 'p95_ms': times[math.ceil(.95 * len(times)) - 1] if times else None}
os.makedirs(os.path.dirname(a.output) or '.', exist_ok=True)
with open(a.output, 'w') as f:
    json.dump({'summary': result, 'samples': samples}, f, indent=2)
print(json.dumps(result, indent=2))
raise SystemExit(1 if result['failures'] else 0)
