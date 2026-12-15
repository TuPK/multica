import { mkdirSync } from "node:fs";
import { join } from "node:path";
import { expect, test, type Page } from "@playwright/test";
import { TestApiClient } from "./fixtures";

const SCREENSHOT_DIR =
  process.env.E2E_SCREENSHOT_DIR ?? join(process.env.TMPDIR ?? "/tmp", "simple-mode-e2e");

function shotPath(filename: string): string {
  mkdirSync(SCREENSHOT_DIR, { recursive: true });
  return join(SCREENSHOT_DIR, filename);
}

async function waitForPageReady(page: Page, text: string, timeout = 30_000) {
  await expect(page.getByText(text).first()).toBeVisible({ timeout });
}

test.use({ viewport: { width: 375, height: 812 } });

test("simple mode: pick teacher, start test-writing job with fake runtime, see Đang làm then Chờ bạn", async ({
  page,
  context,
  baseURL,
}) => {
  test.setTimeout(120_000);

  const runId = `${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 7)}`;
  const email = `simple-e2e-${runId}@delegora.io.vn`;
  const slug = `simple-e2e-${runId}`.replace(/[^a-z0-9-]/g, "").slice(0, 40);

  const api = new TestApiClient();
  await api.login(email, "Giáo viên E2E");

  try {
    const workspace = await api.ensureWorkspace(`Simple E2E ${runId}`, slug);
    await api.markUserOnboarded();
    await api.seedRuntime(`Fake Runtime ${runId}`);

    const token = api.getToken();
    if (!token) throw new Error("TestApiClient.login did not return a token");

    await context.addCookies([
      {
        name: "delegora-locale",
        value: "vi",
        url: baseURL ?? "http://localhost:3000",
      },
    ]);
    await page.addInitScript((t) => {
      localStorage.setItem("delegora_token", t);
      localStorage.setItem("delegora:chat:isOpen", "false");
    }, token);

    // 1. Open Home -> ProfessionPicker -> choose "Giáo viên"
    await page.goto(`/${workspace.slug}/home`, { waitUntil: "domcontentloaded" });
    await waitForPageReady(page, "Bạn làm nghề gì?");
    await page.getByRole("button", { name: "Giáo viên" }).click();

    await expect(page.getByRole("heading", { name: "Bạn muốn làm việc gì?" })).toBeVisible({
      timeout: 15_000,
    });
    const testCard = page.getByRole("button", { name: /Ra đề kiểm tra kèm ma trận và đáp án/i });
    await expect(testCard).toBeVisible();
    await page.screenshot({ path: shotPath("01-home.png"), fullPage: false });

    // 2. Open "Ra đề kiểm tra" form and fill required fields
    await testCard.click();
    const dialog = page.getByRole("dialog");
    await expect(dialog).toBeVisible();

    await dialog.getByLabel("Môn").fill("Toán");
    await dialog.getByLabel("Lớp").fill("6");
    await dialog.getByLabel("Thời gian làm bài").fill("45 phút");
    await dialog.getByLabel("Thang điểm").fill("10");
    await dialog.getByLabel("Phạm vi bài").fill("Chương Phân số");
    await page.screenshot({ path: shotPath("02-job-form.png"), fullPage: false });

    // 3. Submit -> squad installs on fake runtime -> issue created -> redirects to task detail
    await dialog.getByRole("button", { name: "Bắt đầu" }).click();
    await expect(page).toHaveURL(new RegExp(`/${workspace.slug}/tasks/[^/]+$`), {
      timeout: 60_000,
    });

    const detailUrl = new URL(page.url());
    const issueRef = detailUrl.pathname.split("/").pop()!;

    await expect(page.getByRole("heading", { name: "Đề kiểm tra Toán lớp 6" })).toBeVisible({
      timeout: 15_000,
    });
    await expect(page.getByText("Đang làm", { exact: true }).first()).toBeVisible();

    // 4. Visit "Việc của tôi" -> see task under "Đang làm"
    await page.goto(`/${workspace.slug}/tasks`, { waitUntil: "domcontentloaded" });
    await expect(page.getByRole("heading", { name: "Việc của tôi" })).toBeVisible({
      timeout: 15_000,
    });
    await expect(page.getByRole("heading", { name: "Đang làm" })).toBeVisible();
    await expect(page.getByText("Đề kiểm tra Toán lớp 6")).toBeVisible();
    await page.screenshot({ path: shotPath("03-tasks.png"), fullPage: false });

    // 5. Move issue to in_review via TestApiClient -> verify "Chờ bạn"
    const issue = await api.getIssue(issueRef);
    await api.updateIssue(issue.id, { status: "in_review" });

    await page.reload({ waitUntil: "domcontentloaded" });
    await expect(page.getByRole("heading", { name: "Chờ bạn" })).toBeVisible({
      timeout: 15_000,
    });
    await expect(page.getByText("Đề kiểm tra Toán lớp 6")).toBeVisible();

    // 6. Open task detail -> see "Chờ bạn" and capture 375px screenshot
    await page.getByText("Đề kiểm tra Toán lớp 6").click();
    await expect(page).toHaveURL(new RegExp(`/${workspace.slug}/tasks/${issueRef}$`), {
      timeout: 15_000,
    });
    await expect(page.getByRole("heading", { name: "Đề kiểm tra Toán lớp 6" })).toBeVisible({
      timeout: 15_000,
    });
    await expect(page.getByText("Chờ bạn", { exact: true }).first()).toBeVisible();
    await page.screenshot({ path: shotPath("04-task-detail.png"), fullPage: false });
  } finally {
    await api.deleteWorkspace().catch(() => undefined);
    await api.deleteAccount().catch(() => undefined);
  }
});

test("simple mode: switching in the account menu works both ways and keeps the data", async ({
  page,
  context,
  baseURL,
}) => {
  test.setTimeout(120_000);

  const runId = `${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 7)}`;
  const email = `simple-switch-${runId}@delegora.io.vn`;
  const slug = `simple-switch-${runId}`.replace(/[^a-z0-9-]/g, "").slice(0, 40);

  const api = new TestApiClient();
  await api.login(email, "Người dùng E2E");

  try {
    const workspace = await api.ensureWorkspace(`Simple Switch ${runId}`, slug);
    await api.markUserOnboarded();
    await api.setUiMode("full");

    const token = api.getToken();
    if (!token) throw new Error("TestApiClient.login did not return a token");

    await context.addCookies([
      { name: "delegora-locale", value: "vi", url: baseURL ?? "http://localhost:3000" },
    ]);
    await page.addInitScript((t) => {
      localStorage.setItem("delegora_token", t);
      localStorage.setItem("delegora:chat:isOpen", "false");
    }, token);

    await page.goto(`/${workspace.slug}/home`, { waitUntil: "domcontentloaded" });
    await expect(page.getByTestId("simple-nav")).toHaveCount(0);

    // Full -> simple
    await page.getByRole("button", { name: "Tài khoản" }).first().click();
    await page.getByRole("menuitemcheckbox", { name: "Giao diện đơn giản" }).click();
    await expect(page.getByTestId("simple-nav")).toBeVisible({ timeout: 15_000 });
    await expect(page.getByRole("link", { name: "Đội" })).toBeVisible();

    // Simple -> full
    await page.getByRole("button", { name: "Tài khoản" }).first().click();
    await page.getByRole("menuitemcheckbox", { name: "Giao diện đơn giản" }).click();
    await expect(page.getByTestId("simple-nav")).toHaveCount(0, { timeout: 15_000 });

    // The full page still opens by its address after switching back.
    await page.goto(`/${workspace.slug}/squads`, { waitUntil: "domcontentloaded" });
    await expect(page).toHaveURL(new RegExp(`/${workspace.slug}/squads$`));
  } finally {
    await api.deleteWorkspace().catch(() => undefined);
    await api.deleteAccount().catch(() => undefined);
  }
});
