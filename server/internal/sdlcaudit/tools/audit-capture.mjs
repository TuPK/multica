// Opens every screen of the plan, takes its pictures and measures what a machine can judge.
import { mkdirSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { AxeBuilder } from "@axe-core/playwright";
import { chromium } from "@playwright/test";
import { guard, hasAccount, hide, job, launchOptions, restore, signIn } from "./audit-login.mjs";

const widths = [1440, 1024, 390];
const maxTabs = 200;
mkdirSync(job.out, { recursive: true });

const browser = await chromium.launch(launchOptions);
let login = {};
let noLogin = "";
if (hasAccount && job.plan.some((s) => s.role !== "anonymous"))
  login = await signIn(browser).catch((err) => ((noLogin = err.message), {}));

async function run(page, steps) {
  for (const s of steps ?? []) {
    if (s.do === "goto") await page.goto(s.target, { waitUntil: "load" });
    if (s.do === "click") await page.locator(s.target).first().click();
    if (s.do === "fill") await page.locator(s.target).first().fill(s.value);
    if (s.do === "select") await page.locator(s.target).first().selectOption(s.value);
    if (s.do === "press") await page.keyboard.press(s.target);
    if (s.do === "wait") await (/^\d+$/.test(s.target) ? page.waitForTimeout(Number(s.target)) : page.locator(s.target).first().waitFor());
    // The page itself still loads: these states are about its data.
    const data = (answer) => page.route(s.target, (r) => (r.request().resourceType() === "document" ? r.fallback() : answer(r)));
    if (s.do === "fail") await data((r) => r.fulfill({ status: 500, contentType: "application/json", body: '{"error":"server error"}' }));
    if (s.do === "hang") await data(() => {});
  }
}

const settle = (page) => page.waitForLoadState("networkidle", { timeout: 8_000 }).catch(() => {});

async function shoot(page, file) {
  // Typed secrets never reach a picture, also when a page shows them as text.
  const typed = await page.locator("input, textarea").all();
  const mask = [page.locator('input[type="password"], input[autocomplete*="password"]')];
  for (const box of typed) if (hide(await box.inputValue().catch(() => "")).includes("***")) mask.push(box);
  await page.screenshot({ path: join(job.out, file), fullPage: true, mask, animations: "disabled", timeout: 20_000 });
}

// inspect runs in the page.
const inspect = () => {
  const visible = (el) => el.checkVisibility({ checkOpacity: true, checkVisibilityCSS: true }) && el.getBoundingClientRect().width > 0;
  const name = (el) => (el.getAttribute("aria-label") || el.labels?.[0]?.textContent || el.textContent || el.placeholder || "").trim().replace(/\s+/g, " ").slice(0, 60);
  window.auditName = (el) => `${el.tagName.toLowerCase()}${el.id ? `#${el.id}` : ""}${name(el) ? ` "${name(el)}"` : ""}`;
  window.auditVisible = visible;
  const text = (ids) => (ids ?? "").split(/\s+/).map((id) => document.getElementById(id)?.textContent.trim()).filter(Boolean).join(" ");
  const required = [...document.querySelectorAll("input[required],select[required],textarea[required],[aria-required=true]")].filter(visible);
  const links = [...document.querySelectorAll('a[target="_blank"]')].filter(visible);
  const invalid = [...document.querySelectorAll("[aria-invalid=true]")].filter(visible);
  const marked = (el) => /\*|bắt buộc|required/i.test([...(el.labels ?? [])].map((l) => l.textContent).join(" ") + (el.getAttribute("aria-label") ?? "") + text(el.getAttribute("aria-labelledby")));
  const says = (el) => /(cửa sổ|tab|thẻ) mới|new (window|tab)|opens in/i.test(el.textContent + (el.getAttribute("aria-label") ?? "") + el.title + text(el.getAttribute("aria-describedby")));
  return {
    required: required.length,
    unmarked: required.filter((el) => !marked(el)).map(auditName),
    newWindow: links.length,
    silentLinks: links.filter((el) => !says(el)).map(auditName),
    invalid: invalid.length,
    silentErrors: invalid.filter((el) => !text(el.getAttribute("aria-errormessage")) && !text(el.getAttribute("aria-describedby"))).map(auditName),
    positiveTabindex: [...document.querySelectorAll("[tabindex]")].filter((el) => el.tabIndex > 0 && visible(el)).map(auditName),
  };
};

async function tabs(page) {
  await page.evaluate(() => {
    document.activeElement?.blur?.();
    window.getSelection()?.removeAllRanges();
    window.auditSeen = new Set();
  });
  const order = [];
  let done = false;
  while (order.length < maxTabs && !done) {
    await page.keyboard.press("Tab");
    const at = await page.evaluate(() => {
      const el = document.activeElement;
      if (!el || el === document.body || el === document.documentElement || auditSeen.has(el)) return null;
      auditSeen.add(el);
      const box = el.getBoundingClientRect();
      return { name: auditName(el), top: Math.round(box.top + scrollY), bottom: Math.round(box.bottom + scrollY) };
    });
    if (at) order.push(at);
    else done = true;
  }
  const unreachable = await page.evaluate(() => {
    const grouped = '[role="menu"],[role="menubar"],[role="tablist"],[role="listbox"],[role="grid"],[role="tree"],[role="toolbar"],[role="radiogroup"]';
    const targets = 'a[href],button,input:not([type="hidden"]):not([type="radio"]),select,textarea,[role="button"],[role="link"],[role="checkbox"],[role="switch"],[onclick]';
    const hrefs = new Set([...auditSeen].map((el) => el.href).filter(Boolean));
    return [...document.querySelectorAll(targets)]
      .filter((el) => auditVisible(el) && !auditSeen.has(el) && !el.disabled && el.getAttribute("aria-disabled") !== "true")
      .filter((el) => !el.closest(grouped) && !el.closest("[inert]") && !hrefs.has(el.href) && ![...auditSeen].some((s) => s.contains(el) || el.contains(s)))
      .map(auditName);
  });
  return { tabOrder: order.map((o) => o.name), jumps: order.filter((o, i) => i && o.bottom < order[i - 1].top).map((o) => o.name), unreachable: done ? unreachable : null };
}

async function capture(screen) {
  const out = { id: screen.id, title: screen.title, path: screen.path, role: screen.role, main: screen.main, status: "DONE", shots: [], states: [] };
  const anonymous = screen.role === "anonymous";
  if (!anonymous && noLogin) return { ...out, status: "BLOCKED", reason: noLogin.replace("cannot sign in", "không đăng nhập được") };
  const context = await browser.newContext({
    baseURL: job.baseURL,
    ignoreHTTPSErrors: true,
    serviceWorkers: "block",
    viewport: { width: widths[0], height: 900 },
    storageState: anonymous ? undefined : login.state,
  });
  context.setDefaultTimeout(10_000);
  context.setDefaultNavigationTimeout(30_000);
  try {
    const blocked = new Set();
    await guard(context, (host) => blocked.add(host));
    if (!anonymous && login.session) await context.addInitScript(restore, login.session);
    const page = await context.newPage();
    const errors = [];
    page.on("console", (m) => m.type() === "error" && !/ERR_BLOCKED_BY_CLIENT|ERR_NAME_NOT_RESOLVED/.test(m.text()) && errors.push(m.text()));
    page.on("pageerror", (e) => errors.push(String(e)));
    const answer = await page.goto(screen.path, { waitUntil: "load" });
    await settle(page);
    if (answer && answer.status() >= 400) return { ...out, status: "BLOCKED", reason: `trang trả mã ${answer.status()}` };
    const at = new URL(page.url()).pathname;
    const asked = await page.locator('input[type="password"]:visible').count();
    if (!anonymous && asked && (at === login.path || at !== new URL(screen.path, job.baseURL).pathname))
      return { ...out, status: "BLOCKED", reason: hasAccount ? "trang đòi đăng nhập lại" : "trang đòi đăng nhập mà chưa có tài khoản kiểm thử" };
    out.console_errors = [...new Set(errors)].map((e) => hide(e).slice(0, 300));
    out.page_title = await page.title();
    out.blocked_hosts = [...blocked];
    out.overflow = [];
    for (const width of [...widths].reverse()) {
      await page.setViewportSize({ width, height: 900 });
      await page.waitForTimeout(250);
      const wide = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
      if (wide > 1) out.overflow.push(width);
      const file = `${screen.id}-${width}.png`;
      await shoot(page, file);
      out.shots.push({ file, width });
    }
    const axe = await new AxeBuilder({ page }).analyze();
    const nodes = (list) => list.flatMap((v) => v.nodes.map((n) => ({ rule: v.id, impact: n.impact ?? v.impact ?? "", target: n.target.flat().join(" "), summary: hide(n.failureSummary ?? v.help).split("\n").map((l) => l.trim()).filter(Boolean).slice(1, 3).join("; ") })));
    out.axe = nodes(axe.violations);
    out.axe_passed = axe.passes.map((r) => r.id);
    out.axe_unsure = axe.incomplete.map((r) => r.id);
    out.axe_absent = axe.inapplicable.map((r) => r.id);
    out.dom = await page.evaluate(inspect);
    Object.assign(out, await tabs(page).then((t) => ({ tab_order: t.tabOrder, jumps: t.jumps, unreachable: t.unreachable })));

    for (const state of screen.states ?? []) {
      const p = await context.newPage();
      try {
        const early = state.steps.filter((s) => s.do === "fail" || s.do === "hang");
        await run(p, early);
        await p.goto(screen.path, { waitUntil: "load" });
        await run(p, state.steps.filter((s) => !early.includes(s)));
        await p.waitForTimeout(500);
        const file = `${screen.id}-${state.name}.png`;
        await shoot(p, file);
        out.shots.push({ file, width: widths[0], state: state.name });
        const dom = await p.evaluate(inspect);
        out.states.push({ name: state.name, status: "DONE", invalid: dom.invalid, silent_errors: dom.silentErrors });
      } catch (err) {
        out.states.push({ name: state.name, status: "NOT_RUN", reason: `không tạo được trạng thái: ${hide(err.message).split("\n")[0]}` });
      } finally {
        await p.close();
      }
    }
    return out;
  } catch (err) {
    return { ...out, status: "BLOCKED", reason: `không mở được: ${hide(err.message).split("\n")[0]}` };
  } finally {
    await context.close();
  }
}

const queue = [...job.plan];
await Promise.all(
  Array.from({ length: 4 }, async () => {
    for (let s = queue.shift(); s; s = queue.shift()) writeFileSync(join(job.out, `${s.id}.json`), JSON.stringify(await capture(s), null, 2));
  }),
);
await browser.close();
