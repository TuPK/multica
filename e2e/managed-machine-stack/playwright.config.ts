// Runs only the managed-machine spec against the isolated stack started by
// run.sh, with the Chrome installed on the machine (channel "chrome"), so no
// Playwright browser download is needed. Usage: see the header of run.sh.
import { fileURLToPath } from "node:url";
import base from "../../playwright.config";

export default {
  ...base,
  testDir: fileURLToPath(new URL("..", import.meta.url)),
  testMatch: /managed-machine\.spec\.ts$/,
  projects: [
    {
      name: "chrome",
      use: { browserName: "chromium", channel: "chrome", headless: true },
    },
  ],
};
