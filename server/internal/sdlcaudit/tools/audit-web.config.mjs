import { defineConfig } from "@playwright/test";
import { job, launchOptions } from "audit-web/audit-login.mjs";

const literal = (s) => s.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");

export default defineConfig({
  testDir: "./scripts",
  outputDir: job.out,
  globalSetup: job.list ? undefined : "./node_modules/audit-web/audit-web-setup.mjs",
  fullyParallel: true,
  forbidOnly: true,
  retries: 1,
  timeout: 60_000,
  expect: { timeout: 10_000 },
  grep: job.titles?.length ? job.titles.map((t) => new RegExp(`(^|\\s)${literal(t)}\\s*:`)) : undefined,
  reporter: [["json", { outputFile: job.report }]],
  use: {
    baseURL: job.baseURL,
    actionTimeout: 10_000,
    navigationTimeout: 30_000,
    ignoreHTTPSErrors: true,
    serviceWorkers: "block",
    screenshot: "on",
    trace: "retain-on-failure",
    launchOptions,
  },
});
