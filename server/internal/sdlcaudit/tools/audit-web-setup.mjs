import { writeFileSync } from "node:fs";
import { chromium } from "@playwright/test";
import { hasAccount, job, launchOptions, signIn } from "./audit-login.mjs";

export async function storeSession(browser) {
  let login;
  try {
    login = await signIn(browser).catch(() => signIn(browser));
  } catch (err) {
    login = { failed: err.message };
  }
  writeFileSync(job.session, JSON.stringify(login), { mode: 0o600 });
  return login;
}

export default async function setup() {
  if (!hasAccount) return;
  const browser = await chromium.launch(launchOptions);
  await storeSession(browser).finally(() => browser.close());
}
