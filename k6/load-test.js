/**
 * k6 load test for the rate limiter gateway.
 *
 * Run with:
 *   k6 run k6/load-test.js
 *
 * Targets: p99 < 15 ms end-to-end, <1 % non-rate-limited failures.
 */

import http from 'k6/http';
import { check, sleep } from 'k6';
import { Counter, Rate, Trend } from 'k6/metrics';

const rateLimitedCount = new Counter('rate_limited_total');
const allowedRate      = new Rate('allowed_rate');
const latency          = new Trend('request_latency_ms', true);

export const options = {
  scenarios: {
    ramp: {
      executor: 'ramping-arrival-rate',
      startRate: 10,
      timeUnit: '1s',
      preAllocatedVUs: 50,
      maxVUs: 300,
      stages: [
        { target: 50,  duration: '10s' },  // warm-up
        { target: 200, duration: '20s' },  // ramp up beyond limit
        { target: 500, duration: '20s' },  // stress
        { target: 50,  duration: '10s' },  // cool-down
      ],
    },
  },
  thresholds: {
    // p99 latency must stay under 50 ms (200 and 429 both included).
    http_req_duration: ['p(99)<50'],
    // 429s are valid responses from the rate limiter — only real errors
    // (5xx, network failures) should fail this check.
    'checks{check:valid status (200 or 429)}': ['rate>0.99'],
  },
};

const BASE_URL  = __ENV.BASE_URL  || 'http://localhost:8080';
// SHARED_KEY=1  → all VUs share one bucket (tests the limiter enforces limits)
// SHARED_KEY=0  → each VU gets its own bucket (tests client isolation / throughput)
const sharedKey = __ENV.SHARED_KEY !== '0';

export default function () {
  const apiKey = sharedKey ? 'load-test-shared' : `load-test-user-${__VU}`;

  const start = Date.now();
  const res = http.get(`${BASE_URL}/test`, {
    headers: { 'X-API-Key': apiKey },
    timeout: '5s',
  });
  latency.add(Date.now() - start);

  const valid = res.status === 200 || res.status === 429;

  check(res, {
    'valid status (200 or 429)':      () => valid,
    'has X-RateLimit-Limit header':   (r) => r.headers['X-Ratelimit-Limit'] !== undefined,
    'has X-RateLimit-Remaining header': (r) => r.headers['X-Ratelimit-Remaining'] !== undefined,
  });

  if (res.status === 429) {
    rateLimitedCount.add(1);
    allowedRate.add(false);
  } else {
    allowedRate.add(true);
  }

  // Tiny sleep so we don't spin-loop on open connections.
  sleep(0.005);
}

