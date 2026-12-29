import { test, expect } from "@playwright/test";
import { login, writeResult } from "./helpers";

const MiB = 1 << 20;
const size = 8 * MiB;
const runs = 5;

const median = (xs: number[]) => xs.toSorted((a, b) => a - b)[Math.floor(xs.length / 2)];
const quantile = (sorted: number[], q: number) =>
  sorted[Math.min(sorted.length - 1, Math.floor(q * sorted.length))];

// B1: a baseline to compare later changes against. No thresholds yet.
test("B1: raw TCP throughput and echo round trip", async ({ page, browser }) => {
  await login(page);
  const mbps = { download: [] as number[], upload: [] as number[] };
  for (let i = 0; i < runs; i++) {
    for (const op of ["download", "upload"] as const) {
      const r = await page.evaluate(([op, n]) => window["e2eTcp"][op](n), [op, size] as const);
      expect(r.ok, `${op} sha256`).toBe(true);
      mbps[op].push(Math.round(r.bytes / 1e3 / r.ms * 100) / 100);
    }
  }
  const rtt: number[] = (await page.evaluate(() => window["e2eTcp"].echoRtt(300, 64))).toSorted(
    (a: number, b: number) => a - b,
  );
  const ms = (x: number) => Math.round(x * 100) / 100;

  const result = {
    date: new Date().toISOString(),
    browser: `chromium ${browser.version()}`,
    path: "browser -> DERP (headscale embedded, behind Caddy TLS) -> userspace tailscaled",
    transferBytes: size,
    downloadMBps: { median: median(mbps.download), runs: mbps.download },
    uploadMBps: { median: median(mbps.upload), runs: mbps.upload },
    echo64B: {
      count: rtt.length,
      p50ms: ms(quantile(rtt, 0.5)),
      p95ms: ms(quantile(rtt, 0.95)),
      p99ms: ms(quantile(rtt, 0.99)),
    },
  };
  writeResult("baseline", result);
  console.log("B1", JSON.stringify(result));
});
