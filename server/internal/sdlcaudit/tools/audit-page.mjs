// Measures pages with Lighthouse. Reads one request per line, {"case": 0, "n": 1}, and
// answers with one line: {"values": {...}} or {"error": "..."}.
import { mkdirSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { createInterface } from "node:readline";
import { chromium } from "@playwright/test";
import { desktopConfig, startFlow } from "lighthouse";
import puppeteer from "puppeteer-core";
import { browserArgs, hasAccount, hide, job, launchOptions, restore, signIn } from "./audit-login.mjs";

const { device, network, pages } = job.plan;
const networks = {
  none: null,
  "4g": { rttMs: 40, requestLatencyMs: 40, downloadThroughputKbps: 10_240, uploadThroughputKbps: 10_240, throughputKbps: 10_240, cpuSlowdownMultiplier: 1 },
  "slow-4g": { rttMs: 150, requestLatencyMs: 562.5, downloadThroughputKbps: 1_474.56, uploadThroughputKbps: 675, throughputKbps: 1_638.4, cpuSlowdownMultiplier: 1 },
};
const flags = {
  onlyCategories: ["performance"],
  disableStorageReset: true, // keeps the sign-in; the cache is cleared here when it has to be
  disableFullPageScreenshot: true,
  throttlingMethod: networks[network] ? "devtools" : "provided",
  ...(networks[network] && { throttling: networks[network] }),
};
const config = device === "mobile" ? undefined : desktopConfig;

mkdirSync(job.out, { recursive: true });

let login = {};
let noLogin = "";
if (hasAccount && pages.some((p) => p.role !== "anonymous")) {
  const first = await chromium.launch(launchOptions);
  login = await signIn(first).catch((err) => ((noLogin = err.message.replace("cannot sign in", "không đăng nhập được")), {}));
  await first.close();
}
const browser = await puppeteer.launch({ executablePath: job.browser, headless: true, acceptInsecureCerts: true, args: browserArgs });

const storage = ({ origins }) => {
  for (const o of origins) if (o.origin === location.origin) for (const { name, value } of o.localStorage) if (localStorage.getItem(name) === null) localStorage.setItem(name, value);
};

// selector writes the selectors of a plan the way Puppeteer reads them.
function selector(s) {
  const text = /^text=(.*)$/.exec(s);
  if (text) return `::-p-text(${text[1].replace(/^"(.*)"$/, "$1")})`;
  const role = /^role=(\w+)(?:\[name="(.*)"\])?$/.exec(s);
  if (role) return `::-p-aria(${role[2] ? `[name="${role[2]}"]` : ""}[role="${role[1]}"])`;
  return s;
}

async function act(page, steps) {
  for (const s of steps ?? []) {
    const target = () => page.locator(selector(s.target)).setTimeout(10_000);
    if (s.do === "goto") await page.goto(new URL(s.target, job.baseURL).href, { waitUntil: "load" });
    if (s.do === "click") await target().click();
    if (s.do === "fill") await target().fill(s.value);
    if (s.do === "select") await page.select(selector(s.target), s.value);
    if (s.do === "press") await page.keyboard.press(s.target);
    if (s.do === "wait") await (/^\d+$/.test(s.target) ? new Promise((done) => setTimeout(done, Number(s.target))) : target().wait());
  }
}

async function measure(c, n) {
  const anonymous = c.role === "anonymous";
  if (!anonymous && noLogin) throw new Error(noLogin);
  const context = await browser.createBrowserContext();
  try {
    const page = await context.newPage();
    if (!anonymous && login.state) {
      if (login.state.cookies.length) await context.setCookie(...login.state.cookies.map((k) => ({ ...k, expires: k.expires > 0 ? k.expires : undefined })));
      await page.evaluateOnNewDocument(storage, login.state);
      await page.evaluateOnNewDocument(restore, login.session);
    }
    const url = new URL(c.path, job.baseURL).href;
    const flow = await startFlow(page, { config, flags });
    if (c.mode !== "cold") {
      const answer = await page.goto(url, { waitUntil: "load" });
      if (answer && answer.status() >= 400) throw new Error(`trang trả mã ${answer.status()}`);
      await page.waitForNetworkIdle({ idleTime: 500, timeout: 10_000 }).catch(() => {});
    }
    if (c.mode === "flow") {
      await flow.startTimespan();
      await act(page, c.steps);
      await new Promise((done) => setTimeout(done, 500));
      await flow.endTimespan();
    } else await flow.navigate(url);
    const asked = await page.evaluate(() => [...document.querySelectorAll('input[type="password"]')].some((el) => el.checkVisibility()));
    const at = new URL(page.url()).pathname;
    if (!anonymous && asked && (at === login.path || at !== new URL(url).pathname)) throw new Error(hasAccount ? "trang đòi đăng nhập lại" : "trang đòi đăng nhập mà chưa có tài khoản kiểm thử");

    const { lhr } = (await flow.createFlowResult()).steps[0];
    if (lhr.runtimeError) throw new Error(lhr.runtimeError.message);
    const file = join(job.out, `${c.id}-${c.mode}-${n}`);
    writeFileSync(`${file}.json`, JSON.stringify(lhr));
    writeFileSync(`${file}.html`, await flow.generateReport());
    const m = lhr.audits.metrics?.details?.items?.[0] ?? {};
    const of = (id) => lhr.audits[id]?.numericValue;
    const values =
      c.mode === "flow"
        ? { INP: of("interaction-to-next-paint"), CLS: of("cumulative-layout-shift") }
        : { FCP: of("first-contentful-paint"), LCP: of("largest-contentful-paint"), SI: of("speed-index"), CLS: of("cumulative-layout-shift"), TTFB: m.timeToFirstByte, TTI: m.interactive || undefined };
    return { values };
  } finally {
    await context.close();
  }
}

for await (const line of createInterface({ input: process.stdin })) {
  const { case: i, n } = JSON.parse(line);
  const answer = await measure(pages[i], n).catch((err) => ({ error: hide(err.message).split("\n")[0] }));
  process.stdout.write(`${JSON.stringify(answer)}\n`);
}
await browser.close();
