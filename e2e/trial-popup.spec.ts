import { mkdirSync } from "node:fs";
import { join } from "node:path";
import { expect, test, type Page, type Response } from "@playwright/test";
import { TestApiClient } from "./fixtures";

// The trial popup for an account whose trial ended with no paid plan. Setup and
// teardown go through TestApiClient. The screenshots go to E2E_SCREENSHOT_DIR,
// or the system temp directory when that is not set.

const SCREENSHOT_DIR = process.env.E2E_SCREENSHOT_DIR ?? join(process.env.TMPDIR ?? "/tmp", "trial-popup-e2e");
const RUN = `${Date.now().toString(36)}-${process.pid.toString(36)}`;
const PAST = new Date(Date.now() - 24 * 60 * 60 * 1000).toISOString();
const FUTURE = new Date(Date.now() + 3 * 24 * 60 * 60 * 1000).toISOString();
const EXPIRED_TITLE = "Your free trial has ended";
const CREATE_TITLE = "Create a workspace to choose a plan";
const BILLING_PATHS = /\/api\/(cloud-subscriptions|workspaces\/[^/]+\/(plans|orders|permissions\/me))/;

function shot(name: string) {
  mkdirSync(SCREENSHOT_DIR, { recursive: true });
  return join(SCREENSHOT_DIR, `${name}.png`);
}

async function signIn(page: Page, api: TestApiClient) {
  const token = api.getToken();
  if (!token) throw new Error("login returned no token");
  // The app defaults to Vietnamese; these assertions use the English copy.
  await page.context().addCookies([{ name: "delegora-locale", value: "en", domain: "localhost", path: "/" }]);
  await page.addInitScript((t) => {
    localStorage.setItem("delegora_token", t);
    localStorage.setItem("delegora:chat:isOpen", "false");
  }, token);
}

// A popup that cannot be dismissed: Escape and a click outside leave it open,
// and it offers no close control.
async function expectBlocking(page: Page, dialog: ReturnType<Page["getByRole"]>) {
  await expect(dialog).toBeVisible();
  await expect(dialog.getByRole("button", { name: /^close$/i })).toHaveCount(0);
  await page.keyboard.press("Escape");
  await expect(dialog).toBeVisible();
  await page.mouse.click(4, 4);
  await expect(dialog).toBeVisible();
}

test.describe("trial popup", () => {
  let api: TestApiClient;
  let email: string;

  test.beforeEach(async () => {
    email = `trial-e2e-${RUN}-${Math.random().toString(36).slice(2, 8)}@example.test`;
    api = new TestApiClient();
    await api.login(email, "Trial E2E");
  });

  test.afterEach(async () => {
    await api.cleanup().catch(() => undefined);
    await api.deleteAccount().catch(() => undefined);
  });

  test("an account with no workspace creates one from the popup and reaches its billing tab", async ({ page }) => {
    await api.markUserOnboarded();
    await api.setTrialEndsAt(PAST);
    await signIn(page, api);

    await page.goto("/workspaces/new");
    const dialog = page.getByRole("dialog");
    await expect(dialog.getByRole("heading", { name: CREATE_TITLE })).toBeVisible();
    await page.screenshot({ path: shot("no-workspace-create-popup") });
    await expectBlocking(page, dialog);

    const name = `Trial Team ${RUN}`;
    await dialog.getByPlaceholder("Acme Inc, My Lab, Side Projects...").fill(name);
    await dialog.getByRole("button", { name: `Create ${name}` }).click();

    await expect(page).toHaveURL(/\/settings\?tab=billing/);
    const after = page.getByRole("dialog");
    await expect(after.getByRole("heading", { name: EXPIRED_TITLE })).toBeVisible();
    await page.screenshot({ path: shot("no-workspace-after-create-billing") });
  });

  test("an expired account with a workspace sees the upgrade popup, cannot dismiss it, and its billing requests are allowed", async ({ page }) => {
    const slug = `trial-${RUN}`.replace(/[^a-z0-9-]/g, "").slice(0, 40);
    await api.ensureWorkspace(`Trial ${RUN}`, slug);
    await api.markUserOnboarded();
    await api.setTrialEndsAt(PAST);
    await signIn(page, api);

    const refusedBilling: string[] = [];
    const onResponse = async (res: Response) => {
      if (res.status() !== 403 || !BILLING_PATHS.test(new URL(res.url()).pathname)) return;
      const body = await res.text().catch(() => "");
      if (body.includes("trial_expired")) refusedBilling.push(`${res.request().method()} ${new URL(res.url()).pathname}`);
    };
    page.on("response", onResponse);

    await page.goto(`/${slug}/issues`);
    const dialog = page.getByRole("dialog");
    await expect(dialog.getByRole("heading", { name: EXPIRED_TITLE })).toBeVisible();
    // The billing tab mounts with its heading. Plan data needs the managed cloud, which this test stack does not run.
    await expect(dialog.getByRole("heading", { name: "Billing", exact: true })).toBeVisible();
    await page.screenshot({ path: shot("workspace-upgrade-popup") });
    await expectBlocking(page, dialog);

    // Let the billing reads settle, then check that none of them was refused for the trial.
    await page.waitForLoadState("networkidle");
    page.off("response", onResponse);
    expect(refusedBilling).toEqual([]);
  });

  test("an account whose trial is still running sees no popup", async ({ page }) => {
    const slug = `trial-ok-${RUN}`.replace(/[^a-z0-9-]/g, "").slice(0, 40);
    await api.ensureWorkspace(`Trial OK ${RUN}`, slug);
    await api.markUserOnboarded();
    await api.setTrialEndsAt(FUTURE);
    await signIn(page, api);

    await page.goto(`/${slug}/issues`);
    await expect(page.getByRole("heading", { name: "Issues" }).first()).toBeVisible();
    await expect(page.getByRole("dialog")).toHaveCount(0);
    await expect(page.getByText(EXPIRED_TITLE)).toHaveCount(0);
    await page.screenshot({ path: shot("running-trial-no-popup") });
  });
});
