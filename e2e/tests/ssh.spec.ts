import { test, expect } from "@playwright/test";
import { login, target } from "./helpers";

test("T2: SSH runs a command through the terminal UI", async ({ page }) => {
  await login(page);
  await page.evaluate((host) => (location.hash = `#/connect?proto=ssh&host=${host}`), target);

  const terminal = page.locator(".xterm-rows");
  await expect(terminal).toContainText(`host: ${target}`);
  await page.locator(".xterm").click();
  await page.keyboard.press("Enter");
  await expect(terminal).toContainText(`${target} login:`);
  await page.keyboard.type("root");
  await page.keyboard.press("Enter");

  // The typed line shows "e2e-$((6*7))"; only the shell's output has "e2e-42".
  await expect(async () => {
    await page.keyboard.type("echo e2e-$((6*7))");
    await page.keyboard.press("Enter");
    await expect(terminal).toContainText("e2e-42", { timeout: 2_000 });
  }).toPass({ timeout: 30_000 });
});
