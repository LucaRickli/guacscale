import { test, expect } from "@playwright/test";
import { login, target } from "./helpers";

test("T1: auth key login reaches Running and lists the target", async ({ page }) => {
  await login(page);
  const row = page.getByRole("row").filter({ hasText: target });
  await expect(row).toContainText("Connected");
  await expect(row).toContainText("SSH");
});
