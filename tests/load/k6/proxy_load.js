// k6 load test for steady-state proxy performance
import http from 'k6/http';
import { check, sleep } from 'k6';
import { Rate, Trend } from 'k6/metrics';

// Custom metrics
const errorRate = new Rate('errors');
const requestDuration = new Trend('request_duration');

// Test configuration
export const options = {
  stages: [
    { duration: '1m', target: 100 },   // Ramp up to 100 VUs
    { duration: '5m', target: 500 },   // Steady state at 500 req/s
    { duration: '1m', target: 0 },     // Ramp down
  ],
  thresholds: {
    http_req_duration: ['p(95)<100', 'p(99)<150'], // 95% < 100ms, 99% < 150ms
    http_req_failed: ['rate<0.01'],                // Error rate < 1%
    errors: ['rate<0.01'],
  },
};

const BASE_URL = __ENV.BASE_URL || 'http://localhost:8080';
const API_KEY = __ENV.API_KEY || 'pk_test_dev1234567890abcdefghijklmno';

export default function () {
  const payload = JSON.stringify({
    model: 'gpt-4o-mini',
    messages: [
      {
        role: 'user',
        content: 'Hello, this is a load test message.',
      },
    ],
    temperature: 0.7,
    max_tokens: 50,
  });

  const params = {
    headers: {
      'Content-Type': 'application/json',
      'X-Preto-Key': API_KEY,
    },
    timeout: '30s',
  };

  const response = http.post(
    `${BASE_URL}/v1/openai/chat/completions`,
    payload,
    params
  );

  // Record metrics
  requestDuration.add(response.timings.duration);
  errorRate.add(response.status !== 200);

  // Validations
  check(response, {
    'status is 200': (r) => r.status === 200,
    'has request ID': (r) => r.headers['X-Preto-Request-Id'] !== undefined,
    'response is valid JSON': (r) => {
      try {
        JSON.parse(r.body);
        return true;
      } catch {
        return false;
      }
    },
  });

  sleep(0.1); // 100ms think time
}
