import { test, expect, type Page } from "@playwright/test";
import { login, target } from "./helpers";

async function connectVnc(page: Page, port: number) {
  await login(page);
  await page.evaluate((host) => (location.hash = `#/connect?proto=vnc&host=${host}`), target);
  await page.getByRole("spinbutton").fill(String(port));
  await page.getByRole("button", { name: "Connect" }).click();
  // The form is shown while noVNC is not connected (NoVNC.svelte).
  await expect(page.getByText("VNC Authentication")).toBeHidden({ timeout: 30_000 });
}

test("T3: VNC shows the remote screen", async ({ page }) => {
  await connectVnc(page, 5900);
  // The fixture paints its root window solid magenta.
  await expect
    .poll(
      () =>
        page.evaluate(() => {
          const c = document.querySelector("canvas");
          if (!c || !c.width) return null;
          const [r, g, b] = c.getContext("2d")!.getImageData(c.width / 2, c.height / 2, 1, 1).data;
          return [r, g, b];
        }),
      { timeout: 15_000 },
    )
    .toEqual([255, 0, 255]);
});

test("T6: a remote close reaches the VNC UI", async ({ page }) => {
  // The fixture's :5901 proxies to the VNC server and closes after 5 s.
  await connectVnc(page, 5901);
  // Suspected bug B2: Go's readLoop returns on EOF without telling JS, and
  // IpnRawTcpChannel never fires onclose, so noVNC never sees the disconnect.
  // Remove test.fail() once the close is propagated. Only what follows is
  // expected to fail: a broken setup above still fails the test.
  test.fail();
  await expect(page.getByText("VNC Authentication")).toBeVisible({ timeout: 15_000 });
});
