import { test, expect } from "@playwright/test";
import { activeConnections, login, nodeId } from "./helpers";

test("T7: two tabs with one identity hold two map sessions", async ({ context, page }) => {
  test.setTimeout(180_000);
  await login(page);
  const id = await nodeId(page);
  const sessions = async () => (await activeConnections())[id] ?? 0;

  await expect.poll(sessions, { timeout: 30_000 }).toBe(1);

  // Same context, so the same localStorage and so the same node.
  const second = await context.newPage();
  await login(second);
  expect(await nodeId(second)).toBe(id);
  // Today every tab runs its own client. Expect 1 once tabs share one client.
  await expect.poll(sessions, { timeout: 30_000 }).toBe(2);

  await second.close();
  await expect.poll(sessions, { timeout: 30_000 }).toBe(1);
});
