import { test, expect } from "@playwright/test";
import { login } from "./helpers";

const MiB = 1 << 20;

test("T5: raw TCP keeps data intact and in order", async ({ page }) => {
  await login(page);

  for (const op of ["download", "upload"] as const) {
    const r = await page.evaluate(([op, n]) => window["e2eTcp"][op](n), [op, 8 * MiB] as const);
    expect(r, `${op} of 8 MiB, sha256`).toMatchObject({ ok: true });
  }

  expect(
    await page.evaluate(() => window["e2eTcp"].echoOrder(1000, 32)),
    "1000 echoed messages in order",
  ).toBe(true);

  // 4 streams, each downloading and uploading at the same time.
  const parallel = await page.evaluate(
    (n) =>
      Promise.all(
        [0, 1, 2, 3].flatMap(() => [window["e2eTcp"].download(n), window["e2eTcp"].upload(n)]),
      ),
    2 * MiB,
  );
  expect(parallel.map((r) => r.ok), "4 parallel streams, sha256").toEqual(Array(8).fill(true));
});
