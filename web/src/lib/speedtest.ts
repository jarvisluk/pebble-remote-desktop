import { apiJson, getSessionToken } from './api';

export interface SpeedtestResult {
  rttMinMs: number;
  rttAvgMs: number;
  rttP95Ms: number;
  jitterMs: number;
  downlinkMbps: number;
  uplinkMbps: number;
  payloadBytes: number;
  samples: number;
  transport: string;
  target: string;
  status: 'ok' | 'error';
  err?: string;
}

function round2(n: number): number {
  return Math.round(n * 100) / 100;
}

export async function runSpeedtestProbe(target = 'local'): Promise<SpeedtestResult> {
  const token = getSessionToken();
  const baseHeaders: Record<string, string> = {};
  if (token) {
    baseHeaders.Authorization = `Bearer ${token}`;
  }

  const samples = 5;
  const downlinkBytes = 524288; // 512KB
  const uplinkBytes = 262144; // 256KB
  const rtts: number[] = [];

  try {
    for (let i = 0; i < samples; i++) {
      const t0 = performance.now();
      const res = await fetch(`/api/debug/speedtest?ping=1&seq=${i}&t=${Date.now()}`, {
        cache: 'no-store',
        headers: baseHeaders,
      });
      if (!res.ok) {
        throw new Error(`Ping probe failed (HTTP ${res.status})`);
      }
      await res.arrayBuffer();
      rtts.push(performance.now() - t0);
    }

    const sorted = [...rtts].sort((a, b) => a - b);
    const rttMinMs = sorted[0] ?? 0;
    const rttAvgMs = rtts.reduce((acc, v) => acc + v, 0) / Math.max(1, rtts.length);
    const p95Idx = Math.min(sorted.length - 1, Math.max(0, Math.ceil(sorted.length * 0.95) - 1));
    const rttP95Ms = sorted[p95Idx] ?? rttAvgMs;
    let jitterSum = 0;
    for (let i = 1; i < rtts.length; i++) {
      jitterSum += Math.abs(rtts[i] - rtts[i - 1]);
    }
    const jitterMs = rtts.length > 1 ? jitterSum / (rtts.length - 1) : 0;

    const dlStart = performance.now();
    const dlRes = await fetch(`/api/debug/speedtest?bytes=${downlinkBytes}&t=${Date.now()}`, {
      cache: 'no-store',
      headers: baseHeaders,
    });
    if (!dlRes.ok) {
      throw new Error(`Downlink probe failed (HTTP ${dlRes.status})`);
    }
    const dlBuf = await dlRes.arrayBuffer();
    const dlSec = Math.max(0.001, (performance.now() - dlStart) / 1000);
    const downlinkMbps = (dlBuf.byteLength * 8) / dlSec / 1_000_000;

    const upBuf = new Uint8Array(uplinkBytes);
    for (let i = 0; i < upBuf.length; i += 257) {
      upBuf[i] = (i * 31 + 7) & 0xff;
    }
    const ulStart = performance.now();
    const ulRes = await fetch('/api/debug/speedtest', {
      method: 'POST',
      cache: 'no-store',
      headers: {
        ...baseHeaders,
        'Content-Type': 'application/octet-stream',
      },
      body: upBuf,
    });
    if (!ulRes.ok) {
      throw new Error(`Uplink probe failed (HTTP ${ulRes.status})`);
    }
    await ulRes.json().catch(() => ({}));
    const ulSec = Math.max(0.001, (performance.now() - ulStart) / 1000);
    const uplinkMbps = (uplinkBytes * 8) / ulSec / 1_000_000;

    const result: SpeedtestResult = {
      rttMinMs: round2(rttMinMs),
      rttAvgMs: round2(rttAvgMs),
      rttP95Ms: round2(rttP95Ms),
      jitterMs: round2(jitterMs),
      downlinkMbps: round2(downlinkMbps),
      uplinkMbps: round2(uplinkMbps),
      payloadBytes: downlinkBytes,
      samples,
      transport: 'http',
      target,
      status: 'ok',
    };

    await apiJson('/api/debug/speedtest', {
      method: 'POST',
      skipAuthTrigger: true,
      body: JSON.stringify(result),
    }).catch(() => {});

    return result;
  } catch (err) {
    const errMsg = err instanceof Error ? err.message : 'Speedtest failed';
    const failResult: SpeedtestResult = {
      rttMinMs: 0,
      rttAvgMs: 0,
      rttP95Ms: 0,
      jitterMs: 0,
      downlinkMbps: 0,
      uplinkMbps: 0,
      payloadBytes: downlinkBytes,
      samples,
      transport: 'http',
      target,
      status: 'error',
      err: errMsg,
    };
    await apiJson('/api/debug/speedtest', {
      method: 'POST',
      skipAuthTrigger: true,
      body: JSON.stringify(failResult),
    }).catch(() => {});
    return failResult;
  }
}
