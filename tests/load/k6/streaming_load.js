// k6 load test for streaming performance
import http from 'k6/http';
import { check } from 'k6';
import { Rate, Trend } from 'k6/metrics';

const errorRate = new Rate('errors');
const firstChunkTime = new Trend('first_chunk_time');

export const options = {
  stages: [
    { duration: '30s', target: 50 },   // Ramp up
    { duration: '2m', target: 100 },   // Steady state
    { duration: '30s', target: 0 },    // Ramp down
  ],
  thresholds: {
    first_chunk_time: ['p(95)<500'],   // First chunk < 500ms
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
        content: 'Count from 1 to 10 slowly.',
      },
    ],
    stream: true,
    temperature: 0.7,
  });

  const params = {
    headers: {
      'Content-Type': 'application/json',
      'X-Preto-Key': API_KEY,
    },
    timeout: '60s',
  };

  const startTime = Date.now();
  const response = http.post(
    `${BASE_URL}/v1/openai/chat/completions`,
    payload,
    params
  );

  // Measure time to first chunk
  const timeToFirstChunk = Date.now() - startTime;
  firstChunkTime.add(timeToFirstChunk);
  errorRate.add(response.status !== 200);

  check(response, {
    'status is 200': (r) => r.status === 200,
    'has SSE content type': (r) => r.headers['Content-Type'] === 'text/event-stream',
    'has request ID': (r) => r.headers['X-Preto-Request-Id'] !== undefined,
    'body contains SSE data': (r) => r.body.includes('data:'),
  });
}
