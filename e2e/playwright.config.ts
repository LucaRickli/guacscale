import { defineConfig } from "@playwright/test";

export default defineConfig({
  testDir: "tests",
  // One shared tailnet: tests count nodes and sessions, so run them in order.
  workers: 1,
  forbidOnly: !!process.env.CI,
  timeout: 120_000,
  reporter: [["list"], ["html", { open: "never" }]],
  use: {
    baseURL: "https://headscale.test/admin/",
    trace: "retain-on-failure",
  },
  projects: [{ name: "chromium", use: { browserName: "chromium" } }],
});
