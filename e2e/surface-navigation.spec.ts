import { expect, test, type Page } from "@playwright/test";
import pg from "pg";
import { TestApiClient } from "./fixtures";

const LANDING_URL = process.env.LANDING_URL ?? "http://localhost:30002";
const APP_URL =
  process.env.PLAYWRIGHT_BASE_URL ?? process.env.FRONTEND_ORIGIN ?? "http://localhost:30000";
const PLATFORM_URL = process.env.PLATFORM_URL ?? "http://localhost:30001";
const DATABASE_URL =
  process.env.DATABASE_URL ?? "postgres://delegora:multica@localhost:5432/delegora?sslmode=disable";

const APP_ORIGIN = new URL(APP_URL).origin;
const PLATFORM_ORIGIN = new URL(PLATFORM_URL).origin;

async function assertOnAppLoginScreen(page: Page) {
  await expect
    .poll(() => {
      const url = new URL(page.url());
      return `${url.origin}${url.pathname}`;
    }, { timeout: 20_000 })
    .toBe(`${APP_ORIGIN}/login`);
  await expect(
    page.getByText(/Sign in to Delegora|Đăng nhập vào Delegora/),
  ).toBeVisible({ timeout: 30_000 });
  await expect(page.getByRole("textbox", { name: "Email" })).toBeVisible();
  await expect(page.getByRole("button", { name: /Continue|Tiếp tục/ })).toBeDisabled();
}

async function assertOnAppSignupScreen(page: Page) {
  await expect
    .poll(() => {
      const url = new URL(page.url());
      return `${url.origin}${url.pathname}`;
    }, { timeout: 20_000 })
    .toBe(`${APP_ORIGIN}/signup`);
  await expect(
    page.getByText(/Create a Delegora account|Tạo tài khoản Delegora/),
  ).toBeVisible({ timeout: 30_000 });
  await expect(page.locator("#signup-email")).toBeVisible();
  await expect(page.getByRole("button", { name: /^(Sign up|Đăng ký)$/ })).toBeDisabled();
}

async function assertOnPlatformConsoleLoginScreen(page: Page) {
  await expect
    .poll(() => new URL(page.url()).origin, { timeout: 20_000 })
    .toBe(PLATFORM_ORIGIN);
  await expect(page).toHaveTitle("Delegora Platform Console");
  await expect(
    page.getByRole("heading", { name: /Platform Console|Bảng điều khiển nền tảng/ }),
  ).toBeVisible({
    timeout: 15_000,
  });
  await expect(page.locator("#email-input")).toBeVisible();
}

async function openWorkspaceAccountMenu(page: Page) {
  await page.addStyleTag({ content: "nextjs-portal { display: none !important; }" });
  const rail = page.getByRole("navigation", {
    name: /App navigation|Điều hướng ứng dụng/,
  });
  const accountButton = rail.getByRole("button", { name: /Account|Tài khoản/ });
  await expect(accountButton).toBeVisible({ timeout: 30_000 });
  await accountButton.click();
  await expect(page.getByRole("menu")).toBeVisible();
}

async function setPlatformStaffGrant(email: string, grant: boolean) {
  const client = new pg.Client(DATABASE_URL);
  await client.connect();
  try {
    const userRes = await client.query<{ id: string }>(
      `SELECT id FROM "user" WHERE email = $1`,
      [email],
    );
    const userId = userRes.rows[0]?.id;
    if (!userId) {
      throw new Error(`User not found for email ${email}`);
    }
    await client.query(`DELETE FROM platform_staff WHERE user_id = $1::uuid`, [userId]);
    if (grant) {
      await client.query(
        `INSERT INTO platform_staff (user_id, role) VALUES ($1::uuid, 'admin')`,
        [userId],
      );
    }
  } finally {
    await client.end();
  }
}

async function loginIntoWorkspace(page: Page, email: string, name: string, slug: string) {
  const api = new TestApiClient();
  await api.login(email, name);
  const workspace = await api.ensureWorkspace(`Surface Nav ${slug}`, slug);
  await api.markUserOnboarded();
  return { api, workspace };
}

test.describe("Cross-surface navigation", () => {
  test("Landing (VI): Header, Audience, Pricing, FinalCta, anchors, and Footer navigate to expected destinations", async ({
    page,
  }) => {
    test.setTimeout(120_000);
    await page.goto(`${LANDING_URL}/`, { waitUntil: "domcontentloaded" });

    // Header: ghost "Đăng nhập" -> App login
    await page.getByRole("banner").getByRole("link", { name: "Đăng nhập" }).click();
    await assertOnAppLoginScreen(page);

    // Header: primary "Dùng thử" -> App signup
    await page.goto(`${LANDING_URL}/`, { waitUntil: "domcontentloaded" });
    await page.getByRole("banner").getByRole("link", { name: "Dùng thử" }).click();
    await assertOnAppSignupScreen(page);

    // Audience CTAs -> App signup
    for (const label of ["Thử với ngành của tôi", "Đặt lịch tư vấn"]) {
      await page.goto(`${LANDING_URL}/`, { waitUntil: "domcontentloaded" });
      await page.locator("#cho-ai").getByRole("link", { name: label }).click();
      await assertOnAppSignupScreen(page);
    }

    // Pricing CTAs -> App signup
    await page.goto(`${LANDING_URL}/`, { waitUntil: "domcontentloaded" });
    const pricingLinkCount = await page.locator("#gia a.btn").count();
    expect(pricingLinkCount).toBe(3);
    for (let i = 0; i < pricingLinkCount; i++) {
      await page.goto(`${LANDING_URL}/`, { waitUntil: "domcontentloaded" });
      await page.locator("#gia a.btn").nth(i).click();
      await assertOnAppSignupScreen(page);
    }

    // FinalCta primary CTA -> App signup
    await page.goto(`${LANDING_URL}/`, { waitUntil: "domcontentloaded" });
    await page.locator("#dang-ky a.btn-primary").click();
    await assertOnAppSignupScreen(page);

    // Preserved in-page anchors (#nganh and #cho-ai)
    await page.goto(`${LANDING_URL}/`, { waitUntil: "domcontentloaded" });
    await page.locator("#dang-ky").getByRole("link", { name: "Chọn phòng ban" }).click();
    await expect(page).toHaveURL(/#nganh$/);
    await expect(page.locator("section#nganh")).toBeVisible();

    await page.locator("#dang-ky").getByRole("link", { name: "Đặt lịch tư vấn" }).click();
    await expect(page).toHaveURL(/#cho-ai$/);
    await expect(page.locator("section#cho-ai")).toBeVisible();

    // Footer: "Quản trị nền tảng" -> Platform Console login
    await page.getByRole("contentinfo").getByRole("link", { name: "Quản trị nền tảng" }).click();
    await assertOnPlatformConsoleLoginScreen(page);
  });

  test("Landing (EN): Header Sign in -> App login, Header Try it -> App signup, Footer Platform console -> Console login", async ({
    page,
  }) => {
    test.setTimeout(120_000);
    await page.goto(`${LANDING_URL}/en/`, { waitUntil: "domcontentloaded" });
    await page.getByRole("banner").getByRole("link", { name: "Sign in" }).click();
    await assertOnAppLoginScreen(page);

    await page.goto(`${LANDING_URL}/en/`, { waitUntil: "domcontentloaded" });
    await page.getByRole("banner").getByRole("link", { name: "Try it" }).click();
    await assertOnAppSignupScreen(page);

    await page.goto(`${LANDING_URL}/en/`, { waitUntil: "domcontentloaded" });
    await page.getByRole("contentinfo").getByRole("link", { name: "Platform console" }).click();
    await assertOnPlatformConsoleLoginScreen(page);
  });

  test("App login and signup pages do not expose a Platform console link", async ({ page }) => {
    await page.goto(`${APP_URL}/login`, { waitUntil: "domcontentloaded" });
    await assertOnAppLoginScreen(page);
    await expect(
      page.getByRole("link", { name: /Platform console|Quản trị nền tảng/i }),
    ).toHaveCount(0);
    await expect(
      page.getByRole("button", { name: /Platform console|Quản trị nền tảng/i }),
    ).toHaveCount(0);

    await page.goto(`${APP_URL}/signup`, { waitUntil: "domcontentloaded" });
    await assertOnAppSignupScreen(page);
    await expect(
      page.getByRole("link", { name: /Platform console|Quản trị nền tảng/i }),
    ).toHaveCount(0);
    await expect(
      page.getByRole("button", { name: /Platform console|Quản trị nền tảng/i }),
    ).toHaveCount(0);
  });

  test("App AccountMenu hides Platform console for non-staff and opens Console login for platform staff", async ({
    page,
  }) => {
    test.setTimeout(120_000);
    const suffix = `${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 6)}`;
    const nonStaffEmail = `e2e-nonstaff-${suffix}@delegora.io.vn`;
    const staffEmail = `e2e-staff-${suffix}@delegora.io.vn`;

    // 1. Non-staff user does not see the Platform console item.
    const nonStaff = await loginIntoWorkspace(
      page,
      nonStaffEmail,
      "Non Staff User",
      `e2e-nonstaff-${suffix}`,
    );
    try {
      await setPlatformStaffGrant(nonStaffEmail, false);
      const token = nonStaff.api.getToken();
      if (!token) throw new Error("Missing token for non-staff user");
      await page.addInitScript((t) => {
        localStorage.setItem("delegora_token", t);
        localStorage.setItem("delegora:chat:isOpen", "false");
      }, token);
      await page.goto(`${APP_URL}/${nonStaff.workspace.slug}/issues`, {
        waitUntil: "domcontentloaded",
      });
      await openWorkspaceAccountMenu(page);
      await expect(
        page.getByRole("menuitem", { name: /Platform console|Quản trị nền tảng/i }),
      ).toHaveCount(0);
    } finally {
      await nonStaff.api.cleanup();
    }

    // 2. Platform staff user sees Platform console and opens the console login screen on click.
    const staffCtx = await page.context().browser()!.newContext();
    const staffPage = await staffCtx.newPage();
    const staff = await loginIntoWorkspace(
      staffPage,
      staffEmail,
      "Platform Staff User",
      `e2e-staff-${suffix}`,
    );
    try {
      await setPlatformStaffGrant(staffEmail, true);
      const token = staff.api.getToken();
      if (!token) throw new Error("Missing token for staff user");
      await staffPage.addInitScript((t) => {
        localStorage.setItem("delegora_token", t);
        localStorage.setItem("delegora:chat:isOpen", "false");
      }, token);
      await staffPage.goto(`${APP_URL}/${staff.workspace.slug}/issues`, {
        waitUntil: "domcontentloaded",
      });
      await openWorkspaceAccountMenu(staffPage);

      const consoleItem = staffPage.getByRole("menuitem", {
        name: /Platform console|Quản trị nền tảng/i,
      });
      await expect(consoleItem).toBeVisible();

      const popupPromise = staffPage.waitForEvent("popup");
      await consoleItem.click();
      const popup = await popupPromise;
      await popup.waitForLoadState("domcontentloaded");
      await assertOnPlatformConsoleLoginScreen(popup);
      await popup.close();
    } finally {
      await setPlatformStaffGrant(staffEmail, false).catch(() => {});
      await staff.api.cleanup();
      await staffCtx.close();
    }
  });
});
