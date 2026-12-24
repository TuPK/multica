// What a test script imports: import { test, expect } from "audit-web";
// `page` is signed in. For a test of the sign-in itself: test.use({ signedIn: false }).
import { existsSync, readFileSync, rmSync } from "node:fs";
import { test as base, expect } from "@playwright/test";
import { guard, hasAccount, job, lost, restore } from "./audit-login.mjs";
import { storeSession } from "./audit-web-setup.mjs";

export { expect };

export const test = base.extend({
  signedIn: [true, { option: true }],

  auditLogin: [
    async ({ browser }, use) => {
      if (!hasAccount) return use({});
      // The file is gone when another worker found the session expired.
      await use(existsSync(job.session) ? JSON.parse(readFileSync(job.session, "utf8")) : await storeSession(browser));
    },
    { scope: "worker" },
  ],

  storageState: async ({ signedIn, auditLogin }, use) => {
    if (signedIn && auditLogin.failed) throw new Error(`AUDIT_BLOCKED: ${auditLogin.failed}`);
    await use(signedIn ? auditLogin.state : undefined);
  },

  context: async ({ context, signedIn, auditLogin }, use, info) => {
    const blocked = new Set();
    await guard(context, (host) => blocked.add(host));
    if (signedIn && auditLogin.session) await context.addInitScript(restore, auditLogin.session);
    await use(context);
    if (blocked.size) info.annotations.push({ type: "audit-hosts", description: [...blocked].sort().join(", ") });
  },

  page: async ({ page, context, signedIn, auditLogin }, use, info) => {
    await use(page);
    if (!signedIn || info.status === info.expectedStatus || !(await lost(context, page, auditLogin))) return;
    info.annotations.push({ type: "audit-blocked", description: hasAccount ? "session expired" : "no test account" });
    rmSync(job.session, { force: true });
  },
});
