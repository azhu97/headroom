// Steady load, a jump to 10x, then steady load again.
import http from 'k6/http';
import exec from 'k6/execution';
import { Rate, Trend } from 'k6/metrics';

const BASE = Number(__ENV.BASE_RPS || 40);
const STEADY_S = 60;
const SPIKE_S = 180;
const PHASES = ['before', 'spike', 'after'];

const failed = {};
const latency = {};
for (const p of PHASES) {
  failed[p] = new Rate(`failed_${p}`);
  // Successful requests only: fast 503s would make an overloaded app look quick.
  latency[p] = new Trend(`latency_ok_${p}`, true);
}

function phase(rate, startS, durationS) {
  return {
    executor: 'constant-arrival-rate',
    rate,
    timeUnit: '1s',
    startTime: `${startS}s`,
    duration: `${durationS}s`,
    gracefulStop: '10s',
    // Enough for every request to take 2 s, allocated up front because starting
    // VUs mid-spike would delay the load.
    preAllocatedVUs: rate * 2,
    maxVUs: rate * 5,
  };
}

export const options = {
  noConnectionReuse: true, // so new pods receive traffic
  summaryTrendStats: ['med', 'p(95)', 'p(99)', 'max'],
  scenarios: {
    before: phase(BASE, 0, STEADY_S),
    spike: phase(BASE * 10, STEADY_S, SPIKE_S),
    after: phase(BASE, STEADY_S + SPIKE_S, STEADY_S),
  },
};

export function setup() {
  // Scenarios start when setup returns. scripts/spike.sh reads this line.
  console.log(`SPIKE_AT=${Math.round(Date.now() / 1000) + STEADY_S}`);
}

export default function () {
  const p = exec.scenario.name;
  const res = http.get(__ENV.TARGET, { timeout: '5s' });
  const ok = res.status === 200;
  failed[p].add(!ok);
  if (ok) latency[p].add(res.timings.duration);
}

export function handleSummary(data) {
  const values = (name) => (data.metrics[name] ? data.metrics[name].values : null);
  const out = { base_rps: BASE, spike_rps: BASE * 10 };
  // Anything above 0 means k6 could not offer the full load: discard the run.
  const dropped = values('dropped_iterations');
  out.dropped_iterations = dropped ? dropped.count : 0;
  for (const p of PHASES) {
    const f = values(`failed_${p}`);
    out[p] = {
      // For a Rate, "passes" counts true values, which here are failures.
      requests: f ? f.passes + f.fails : 0,
      failed: f ? f.passes : 0,
      latency_ok_ms: values(`latency_ok_${p}`),
    };
  }
  return { stdout: `\nSUMMARY ${JSON.stringify(out)}\n` };
}
