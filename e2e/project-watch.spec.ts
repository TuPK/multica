import { expect, test, type Page } from "@playwright/test";
import pg from "pg";
import { TestApiClient } from "./fixtures";

// Needs a server that runs its scheduler with FF_PROJECT_WATCH=true, for example:
//   FF_PROJECT_WATCH=true bash e2e/profession-packs-stack.sh up
//   bash e2e/profession-packs-stack.sh test e2e/project-watch.spec.ts
// PROJECT_WATCH_SHOTS=<folder> also saves a picture of every state in both widths.

const SHOTS = process.env.PROJECT_WATCH_SHOTS;

async function shoot(page: Page, name: string) {
  if (!SHOTS) return;
  for (const [width, height] of [[1440, 900], [390, 844]] as const) {
    await page.setViewportSize({ width, height });
    await page.waitForTimeout(500);
    await page.screenshot({ path: `${SHOTS}/${name}-${width}.png` });
  }
  await page.setViewportSize({ width: 1440, height: 900 });
}

test("the project page says which issue stands still, and why", async ({ page, baseURL }) => {
  test.setTimeout(300_000);
  const stamp = Date.now().toString(36);
  const api = new TestApiClient();
  await api.login(`watch-${stamp}@delegora.io.vn`, "Watch");
  const workspace = await api.ensureWorkspace("Watch", `watch-${stamp}`);
  await api.markUserOnboarded();
  const project = await api.createProject("Launch the shop", { status: "in_progress" });
  const agent = await api.createAgent("Builder", await api.seedRuntime("Builder machine"));
  const issue = (title: string) =>
    api.createIssue(title, { project_id: project.id, status: "in_progress", assignee_type: "agent", assignee_id: agent.id });
  const failed = await issue("Build the checkout page");
  const moving = await issue("Write the product texts");

  const db = new pg.Client(process.env.DATABASE_URL);
  await db.connect();
  try {
    const run = (id: string, set: string) => db.query(`UPDATE agent_task_queue SET ${set} WHERE issue_id = $1`, [id]);
    await run(failed.id, "status = 'running', started_at = now()");
    await run(moving.id, "status = 'running', started_at = now()");

    await page.context().addCookies([{ name: "delegora-locale", value: "en", url: baseURL ?? "http://localhost:3000" }]);
    await page.addInitScript((token) => {
      localStorage.setItem("delegora_token", token);
      localStorage.setItem("delegora:chat:isOpen", "false");
    }, api.getToken()!);
    const open = () => page.goto(`/${workspace.slug}/projects/${project.id}`, { waitUntil: "domcontentloaded" });

    // The scheduler reads the project by itself.
    const watched = async (sql: string) => (await db.query(sql, [project.id])).rowCount;
    await expect.poll(() => watched("SELECT 1 FROM project_watch WHERE project_id = $1 AND state = 'healthy'"), { timeout: 90_000 }).toBe(1);
    await open();
    await expect(page.getByText("Work is moving")).toBeVisible({ timeout: 60_000 });
    await shoot(page, "healthy");

    await run(failed.id, "status = 'failed', failure_reason = 'agent_error', completed_at = now()");
    await expect.poll(() => watched("SELECT 1 FROM project_watch_finding WHERE project_id = $1"), { timeout: 90_000 }).toBe(1);
    await db.query("UPDATE project_watch_finding SET first_seen_at = now() - interval '25 minutes' WHERE project_id = $1", [project.id]);
    await expect.poll(() => watched("SELECT 1 FROM project_watch WHERE project_id = $1 AND state = 'stalled'"), { timeout: 90_000 }).toBe(1);
    await open();
    await expect(page.getByRole("button", { name: "Stalled" })).toBeVisible({ timeout: 30_000 });
    await expect(page.getByText(/The last run failed/)).toBeVisible();
    await shoot(page, "stalled");

    await page.route(`**/api/projects/${project.id}/watch`, async (route) => {
      const response = await route.fetch();
      await route.fulfill({ response, json: { ...(await response.json()), monitoring_stopped: true } });
    });
    await open();
    await expect(page.getByText("Monitoring has stopped")).toBeVisible({ timeout: 30_000 });
    await shoot(page, "stopped");
    await page.unrouteAll({ behavior: "ignoreErrors" });

    await open();
    await page.getByRole("button", { name: "Retry run" }).click();
    await expect.poll(async () => (await db.query("SELECT 1 FROM agent_task_queue WHERE issue_id = $1 AND status IN ('queued', 'dispatched')", [failed.id])).rowCount, { timeout: 15_000 }).toBe(1);
  } finally {
    await db.end();
    await api.deleteWorkspace();
    await api.deleteAccount();
  }
});
