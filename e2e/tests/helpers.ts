import { mkdirSync, writeFileSync } from "node:fs";
import { expect, type Page } from "@playwright/test";

export const target = "e2e-target";

const authKey = env("TS_AUTHKEY");
const apiKey = env("HEADSCALE_API_KEY");
// Read by tsweb's debug access check (TS_DEBUG_KEY_PATH in compose.yaml).
const debugKey = "e2e-debug-key-not-a-secret";

function env(name: string): string {
  const v = process.env[name];
  if (!v) throw new Error(`${name} is not set; start the suite with e2e/run.sh`);
  return v;
}

/** Resolves when the page logs the IPN state, see src/main.ts. */
export function waitForState(page: Page, state: string, timeout = 60_000) {
  return page.waitForEvent("console", {
    predicate: (m) => m.text() === `state: ${state}`,
    timeout,
  });
}

/**
 * Opens the app with the pre-auth key, waits for the Running state and then
 * for a working connection to the target.
 */
export async function login(page: Page) {
  await page.addInitScript({ path: `${import.meta.dirname}/page-tcp.js` });
  const running = waitForState(page, "Running");
  await page.goto(`./?authkey=${authKey}#/`);
  await running;
  await page.evaluate(() => window["e2eTcp"].ready());
}

/** The headscale node ID of the page's current profile. */
export async function nodeId(page: Page): Promise<string> {
  const id = await page.evaluate(
    () => window["ipnProfiles"].currentProfile?.Config?.NodeID,
  );
  expect(id, "node ID of the current profile").toBeTruthy();
  return id;
}

export interface HeadscaleNode {
  id: string;
  name: string;
  givenName: string;
  online: boolean;
}

/** GET /api/v1/node, the REST form of `headscale nodes list -o json`. */
export async function nodes(): Promise<HeadscaleNode[]> {
  const res = await fetch("http://headscale:8080/api/v1/node", {
    headers: { Authorization: `Bearer ${apiKey}` },
  });
  expect(res.ok, `GET /api/v1/node: ${res.status}`).toBe(true);
  return (await res.json()).nodes;
}

/** Map sessions per node ID, from headscale's batcher. */
export async function activeConnections(): Promise<Record<string, number>> {
  const res = await fetch(
    `http://headscale:9090/debug/batcher?debugkey=${debugKey}`,
    { headers: { Accept: "application/json" } },
  );
  expect(res.ok, `GET /debug/batcher: ${res.status}`).toBe(true);
  const info = await res.json();
  return Object.fromEntries(
    Object.entries(info.connected_nodes).map(([id, n]: [string, any]) => [
      id,
      n.active_connections,
    ]),
  );
}

/** Sum of each headscale Prometheus counter whose name starts with prefix. */
export async function counters(prefix: string): Promise<Record<string, number>> {
  const text = await (await fetch("http://headscale:9090/metrics")).text();
  const sums: Record<string, number> = {};
  for (const line of text.split("\n")) {
    const m = line.match(/^(\w+)(?:\{[^}]*\})? (\S+)$/);
    if (m && m[1].startsWith(prefix)) sums[m[1]] = (sums[m[1]] ?? 0) + Number(m[2]);
  }
  return sums;
}

/** Writes a JSON result to e2e/results/ (uploaded by CI). */
export function writeResult(name: string, data: unknown) {
  const dir = `${import.meta.dirname}/../results`;
  mkdirSync(dir, { recursive: true });
  writeFileSync(`${dir}/${name}.json`, JSON.stringify(data, null, 2) + "\n");
}
