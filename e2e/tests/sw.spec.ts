import { test, expect } from "@playwright/test";

test("T9: the service worker activates", async ({ page }) => {
  await page.goto("./");
  await expect
    .poll(
      () =>
        page.evaluate(async () => {
          const sw = (await navigator.serviceWorker.getRegistration())?.active;
          return sw && { script: sw.scriptURL, state: sw.state };
        }),
      { timeout: 30_000 },
    )
    .toEqual({ script: "https://headscale.test/admin/sw.js", state: "activated" });
});
