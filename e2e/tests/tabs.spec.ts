import { test, expect, type Page } from "@playwright/test";
import { activeConnections, counters, login, nodeId, writeResult } from "./helpers";

const windowMs = 15_000;

/**
 * Headscale map traffic and the first tab's log lines, per minute. Only a
 * measurement: other nodes coming and going add noise. The timestamps let you
 * match the target's lines in results/compose.log.
 */
async function measure(page: Page) {
  let lines = 0;
  const count = () => lines++;
  page.on("console", count);
  const start = new Date().toISOString();
  const before = await counters("headscale_mapresponse");
  await page.waitForTimeout(windowMs);
  const after = await counters("headscale_mapresponse");
  page.off("console", count);
  const perMin = (n: number) => Math.round((n * 60_000) / windowMs);
  return {
    start,
    end: new Date().toISOString(),
    firstTabLogLinesPerMin: perMin(lines),
    headscalePerMin: Object.fromEntries(
      Object.keys(after).map((k) => [k, perMin(after[k] - (before[k] ?? 0))]),
    ),
  };
}

test("T7: two tabs with one identity hold two map sessions", async ({ context, page }) => {
  test.setTimeout(180_000);
  await login(page);
  const id = await nodeId(page);
  const sessions = async () => (await activeConnections())[id] ?? 0;

  await expect.poll(sessions, { timeout: 30_000 }).toBe(1);
  const oneTab = await measure(page);

  // Same context, so the same localStorage and so the same node.
  const second = await context.newPage();
  await login(second);
  expect(await nodeId(second)).toBe(id);
  // Today every tab runs its own client. Expect 1 once tabs share one client.
  await expect.poll(sessions, { timeout: 30_000 }).toBe(2);
  const twoTabs = await measure(page);

  await second.close();
  await expect.poll(sessions, { timeout: 30_000 }).toBe(1);
  const oneTabAgain = await measure(page);

  const result = { nodeId: id, windowMs, oneTab, twoTabs, oneTabAgain };
  writeResult("t7-two-tabs", result);
  console.log("T7", JSON.stringify(result));
});
