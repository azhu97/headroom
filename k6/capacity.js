// Overload a single pod and count how many requests per second it completes.
import http from 'k6/http';
import exec from 'k6/execution';
import { Counter } from 'k6/metrics';

const RPS = Number(__ENV.RPS || 60);
const WARMUP_S = 10;
const MEASURE_S = 60;

const completed = new Counter('completed');
const rejected = new Counter('rejected');

export const options = {
  noConnectionReuse: true,
  scenarios: {
    capacity: {
      executor: 'constant-arrival-rate',
      rate: RPS,
      timeUnit: '1s',
      // Keep load on past the window so its end is also saturated.
      duration: `${WARMUP_S + MEASURE_S + 5}s`,
      preAllocatedVUs: RPS * 5,
      maxVUs: RPS * 10,
    },
  },
};

export default function () {
  const res = http.get(__ENV.TARGET, { timeout: '10s' });
  const t = (Date.now() - exec.scenario.startTime) / 1000;
  if (t < WARMUP_S || t >= WARMUP_S + MEASURE_S) return;
  (res.status === 200 ? completed : rejected).add(1);
}

export function handleSummary(data) {
  const count = (name) => (data.metrics[name] ? data.metrics[name].values.count : 0);
  const out = {
    offered_rps: RPS,
    rate_per_pod: count('completed') / MEASURE_S,
    // Must be above 0, or the pod was not saturated and rate_per_pod is too low.
    failed_rps: count('rejected') / MEASURE_S,
    dropped_iterations: count('dropped_iterations'),
  };
  return { stdout: `\nSUMMARY ${JSON.stringify(out)}\n` };
}
