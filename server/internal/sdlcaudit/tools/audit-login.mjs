// Signs in once and hands the session to whoever needs it. Shared by the web tests, the
// screen capture and the page measurement.
import { readFileSync } from "node:fs";

export const job = JSON.parse(readFileSync(process.env.AUDIT_JOB, "utf8"));
export const account = {
  user: process.env[job.userEnv ?? ""] ?? "",
  password: process.env[job.passwordEnv ?? ""] ?? "",
};
export const hasAccount = Boolean(account.user && account.password);

const passwordBox = 'input[type="password"]:visible';

export function hide(text) {
  let out = String(text);
  for (const v of [account.password, account.user]) if (v.length > 3) out = out.replaceAll(v, "***");
  return out;
}

// The resolver rule also stops what a request handler does not see, such as redirects.
export const browserArgs = [
  `--host-resolver-rules=MAP * ~NOTFOUND , ${job.hosts.map((h) => `EXCLUDE ${new URL(`http://${h}`).hostname}`).join(" , ")}`,
];
export const launchOptions = { executablePath: job.browser, args: browserArgs };

export async function guard(context, onBlocked = () => {}) {
  await context.route("**/*", (route) => {
    const { protocol, host } = new URL(route.request().url());
    if (!/^https?:$/.test(protocol) || job.hosts.includes(host)) return route.fallback();
    onBlocked(host);
    return route.abort("blockedbyclient");
  });
}

// restore gives a page the values a sign-in left in sessionStorage, which a storage state lacks.
export const restore = ({ origin, items }) => {
  if (location.origin !== origin || sessionStorage.getItem("audit-restored")) return;
  sessionStorage.setItem("audit-restored", "1");
  for (const [k, v] of Object.entries(items)) sessionStorage.setItem(k, v);
};

async function fillForm(page) {
  await page.goto(job.baseURL, { waitUntil: "domcontentloaded" });
  const password = page.locator(passwordBox).first();
  const shown = () => password.waitFor({ timeout: 10_000 }).then(() => true, () => false);
  if (!(await shown())) {
    const link = page.getByText(/^\s*(đăng nhập|sign in|log ?in)\s*$/i).first();
    if (await link.isVisible()) await link.click();
    if (!(await shown())) throw new Error("no password field on the first page; add login.mjs beside the scripts");
  }
  const path = new URL(page.url()).pathname;
  await page
    .locator('input:visible:not([type="password"]):not([type="hidden"]):not([type="checkbox"]):not([type="radio"]):not([type="submit"]):not([type="button"])')
    .first()
    .fill(account.user);
  await password.fill(account.password);
  await password.press("Enter");
  await password.waitFor({ state: "hidden", timeout: 20_000 }).catch(() => {
    throw new Error("the login form is still there after the sign-in");
  });
  await page.waitForLoadState("domcontentloaded");
  return path;
}

export async function signIn(browser) {
  const context = await browser.newContext({ baseURL: job.baseURL, ignoreHTTPSErrors: true, serviceWorkers: "block" });
  try {
    await guard(context);
    const page = await context.newPage();
    let path = "";
    if (job.login) {
      const { default: login } = await import(job.login);
      await login({ page, ...account, baseURL: job.baseURL });
      await page.waitForLoadState("domcontentloaded");
    } else path = await fillForm(page);
    await page.waitForTimeout(300); // tokens are often stored just after the redirect
    const session = await page.evaluate(() => ({ origin: location.origin, items: { ...sessionStorage } }));
    return { path, home: page.url(), session, state: await context.storageState({ indexedDB: true }) };
  } catch (err) {
    throw new Error(`cannot sign in: ${hide(err.message).split("\n")[0]}`);
  } finally {
    await context.close();
  }
}

// lost tells whether the application asks for the sign-in again.
export async function lost(context, page, login) {
  const asks = async (p) =>
    (await p.locator(passwordBox).first().isVisible().catch(() => false)) && (!login.path || new URL(p.url()).pathname === login.path);
  if (await asks(page)) return true;
  if (!login.home) return false;
  const probe = await context.newPage();
  try {
    await probe.goto(login.home, { waitUntil: "load", timeout: 15_000 });
    await probe.waitForTimeout(500);
    return await asks(probe);
  } catch {
    return false;
  } finally {
    await probe.close();
  }
}
