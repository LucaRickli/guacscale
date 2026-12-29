import { test, expect } from "@playwright/test";
import { login, nodeId, nodes, waitForState } from "./helpers";

async function node(id: string) {
  const n = (await nodes()).find((n) => n.id === id);
  return n && { id: n.id, name: n.name, givenName: n.givenName };
}

test("T8: reloads keep the node ID and hostname", async ({ page }) => {
  await login(page);
  const id = await nodeId(page);
  const before = await node(id);
  expect(before).toBeTruthy();
  const count = (await nodes()).length;

  for (let i = 0; i < 2; i++) {
    const running = waitForState(page, "Running");
    await page.reload();
    await running;
    // A working connection means the new client has synced with headscale.
    await page.evaluate(() => window["e2eTcp"].ready());
  }

  expect(await nodeId(page)).toBe(id);
  expect(await node(id)).toEqual(before);
  expect((await nodes()).length, "no new node").toBe(count);
});
