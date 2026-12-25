import { expect, test } from "@playwright/test";
import { TestApiClient } from "./fixtures";
import { apiRaw, sessionOf } from "./phase4-helpers";
import { WatchedProject, type DaemonTask, type RunResult } from "./project-watch-helpers";

// Needs a server that runs its scheduler with both flags on:
//   FF_PROJECT_WATCH=true FF_PROJECT_WATCH_ACT=true bash e2e/profession-packs-stack.sh up
//   bash e2e/profession-packs-stack.sh test e2e/project-watch-act.spec.ts
// The job reads a project once a minute, so each test takes several minutes. The server acts
// only five minutes after its first reading, which the setup waits for.
// PROJECT_WATCH_SHOTS=<folder> also saves pictures.

const SHOTS = process.env.PROJECT_WATCH_SHOTS;

async function setup(name: string) {
  const stamp = `${Date.now().toString(36)}${test.info().workerIndex}`; // workers may start at once
  const api = new TestApiClient();
  await api.login(`watch-${name}-${stamp}@delegora.io.vn`, "Watch");
  const workspace = await api.ensureWorkspace("Watch", `watch-${name}-${stamp}`);
  await api.markUserOnboarded();
  const [leadMachine, workMachine, laptop] = [await api.seedRuntime("Lead machine"), await api.seedRuntime("Work machine"), await api.seedRuntime("Laptop")];
  const lead = await api.createAgent("Lead", leadMachine);
  const worker = await api.createAgent("Worker", workMachine);
  const traveller = await api.createAgent("Traveller", laptop);
  // No squad: work there follows a workflow, which moves issues by itself. The project's lead
  // agent answers instead. The Go tests cover how a squad's lead is chosen.
  const project = await api.createProject("Launch the shop", { status: "in_progress", lead_type: "agent", lead_id: lead.id });
  const session = sessionOf(api, workspace);
  const issue = async (title: string, input: Record<string, unknown>): Promise<string> => {
    const res = await apiRaw(session, "POST", "/api/issues", { title, project_id: project.id, status: "in_progress", ...input });
    const text = await res.text();
    expect(res.ok, `create ${title}: ${res.status} ${text}`).toBe(true);
    return JSON.parse(text).id;
  };
  return { api, workspace, session, issue, machines: [leadMachine, workMachine, laptop], laptop, lead, worker, traveller, project };
}

test.beforeAll(async () => {
  test.setTimeout(600_000);
  const s = await setup("settle");
  try {
    await s.issue("Work", { assignee_type: "agent", assignee_id: s.worker.id });
    await new WatchedProject(s.api, s.session, s.project.id, s.machines, async () => undefined).read();
    await new Promise((resolve) => setTimeout(resolve, 310_000));
  } finally {
    await s.api.deleteWorkspace();
    await s.api.deleteAccount();
  }
});

test("a project that meets every stall still reaches its end", async () => {
  test.setTimeout(1_500_000);
  const s = await setup("end");
  const { api } = s;
  try {
    const request = await s.issue("Request", { assignee_type: "agent", assignee_id: s.lead.id });
    const child = (title: string, agent: string, extra: Record<string, unknown> = {}) =>
      s.issue(title, { parent_issue_id: request, assignee_type: "agent", assignee_id: agent, ...extra });

    const ids: Record<string, string> = { request };
    const seen: Record<string, number> = {};
    const close = (id: string) => api.updateIssue(id, { status: "done" });
    const run = async (task: DaemonTask): Promise<RunResult> => {
      const name = Object.keys(ids).find((key) => ids[key] === task.issue_id)!;
      if (task.wakeup_system_rule === "project_watch") {
        // The lead's first run breaks; its second one runs the failed work again.
        if (project.leadRuns.length === 1) return { error: "the tool crashed", reason: "agent_error" };
        const res = await apiRaw(s.session, "POST", `/api/issues/${ids.broken}/rerun`, {});
        expect(res.ok, await res.text()).toBe(true);
        return;
      }
      const nth = (seen[name] = (seen[name] ?? 0) + 1);
      if (name === "request") {
        const left = await api.queryDb("SELECT 1 FROM issue WHERE parent_issue_id = $1 AND status <> 'done'", [ids.request]);
        if (left.length === 0 && ids.broken) await close(ids.request);
        return;
      }
      if (name === "quota" && nth === 1) return { error: "402 insufficient balance", reason: "agent_error.provider_quota_limit" };
      if (name === "broken" && nth === 1) return { error: "the build is red", reason: "agent_error" };
      if (name === "quota") {
        // The signal that would start the next issue gets lost.
        await api.queryDb("UPDATE issue_wakeup SET enabled = false WHERE issue_id = $1 AND system_rule = 'blockers_done'", [ids.next]);
        await close(ids.quota);
        await api.queryDb("DELETE FROM issue_wakeup_receipt WHERE wakeup_id IN (SELECT id FROM issue_wakeup WHERE issue_id = $1 AND system_rule = 'blockers_done')", [ids.next]);
        await api.queryDb("UPDATE issue_wakeup SET enabled = true, condition_state = 'ready', next_fire_at = NULL WHERE issue_id = $1 AND system_rule = 'blockers_done'", [ids.next]);
        return;
      }
      await close(task.issue_id);
    };
    const project = new WatchedProject(api, s.session, s.project.id, s.machines, run);

    await project.stopMachine(s.laptop);
    ids.quota = await child("Quota", s.worker.id);
    ids.broken = await child("Broken", s.worker.id);
    ids.machine = await child("Machine", s.traveller.id);
    ids.next = await child("Next", s.worker.id, { status: "todo", blocked_by: [ids.quota] });
    await project.work();

    await project.pass(35);
    expect(await project.findings()).toEqual(["Broken: run_failed", "Machine: runtime_offline", "Quota: run_failed_infra"]);

    // 21 minutes on: the platform repeats the quota run, the lead gets the broken one, a person the machine.
    await project.pass(21);
    expect(await project.status(ids.quota)).toBe("in_progress");
    const notices = () => api.queryDb("SELECT details->>'reason' AS reason FROM inbox_item WHERE workspace_id = $1 AND type = 'project_stalled'", [s.workspace.id]);
    expect(await notices()).toEqual([{ reason: "person_needed" }]);
    project.startMachine(s.laptop);
    await project.work();
    expect(project.leadRuns).toHaveLength(1);
    expect([await project.status(ids.quota), await project.status(ids.machine)]).toEqual(["done", "done"]);

    // The lost signal is repeated without any run of a lead.
    await project.read();
    expect(await project.findings()).toContain("Next: release_missed");
    await project.pass(21);
    await expect.poll(async () => { await project.work(); return project.status(ids.next); }, { timeout: 120_000 }).toBe("done");
    expect(project.leadRuns).toHaveLength(1);

    // Six hours after its first run the lead is reminded and repairs the rest.
    await project.pass(345);
    await project.pass(21);
    await expect.poll(async () => { await project.work(); return project.status(ids.request); }, { timeout: 120_000 }).toBe("done");
    await project.read();
    const [watch] = await api.queryDb("SELECT state, notify_count FROM project_watch WHERE project_id = $1", [s.project.id]);
    expect(watch).toEqual({ state: "finished", notify_count: 0 });
    expect(await project.findings()).toEqual([]);
    expect(project.leadRuns.length).toBeLessThanOrEqual(2);
    expect(await api.queryDb("SELECT 1 FROM inbox_item WHERE workspace_id = $1 AND type = 'project_stalled' AND NOT archived", [s.workspace.id])).toEqual([]);
  } finally {
    await api.deleteWorkspace();
    await api.deleteAccount();
  }
});

test("a person hears about work that the lead cannot move", async ({ page, baseURL }) => {
  test.setTimeout(900_000);
  const s = await setup("person");
  const { api } = s;
  try {
    const issue = await s.issue("Build the checkout page", { assignee_type: "agent", assignee_id: s.worker.id });
    const project = new WatchedProject(api, s.session, s.project.id, s.machines, async (task) =>
      task.wakeup_system_rule ? undefined : { error: "the build is red", reason: "agent_error" },
    );
    await project.work();
    await project.read();
    await project.pass(21);
    await project.work();
    expect(project.leadRuns).toHaveLength(1);
    await project.read();
    await project.pass(125);

    await page.context().addCookies([{ name: "delegora-locale", value: "en", url: baseURL ?? "http://localhost:3000" }]);
    await page.addInitScript((token) => {
      localStorage.setItem("delegora_token", token);
      localStorage.setItem("delegora:chat:isOpen", "false");
    }, api.getToken()!);
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.goto(`/${s.workspace.slug}/projects/${s.project.id}`, { waitUntil: "domcontentloaded" });
    await expect(page.getByRole("button", { name: "Stalled" })).toBeVisible({ timeout: 90_000 });
    await expect(page.getByText(/The last run ended but the issue is still open/)).toBeVisible();
    if (SHOTS) await page.screenshot({ path: `${SHOTS}/person-1440.png` });

    await page.setViewportSize({ width: 390, height: 844 });
    await expect(page.getByRole("button", { name: "Stalled" })).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390);
    if (SHOTS) await page.screenshot({ path: `${SHOTS}/person-390.png` });

    // The inbox row's card says why the project needs a person.
    await page.setViewportSize({ width: 1440, height: 900 });
    const row = page.getByRole("region", { name: "Inbox" }).getByRole("link", { name: /Build the checkout page/ });
    await expect(async () => {
      await page.mouse.move(700, 700);
      await row.hover();
      await expect(page.getByText("Nothing in the project is moving")).toBeVisible({ timeout: 4000 });
    }).toPass({ timeout: 60_000 });
    if (SHOTS) await page.screenshot({ path: `${SHOTS}/inbox-1440.png` });

    const res = await apiRaw(s.session, "GET", `/api/projects/${s.project.id}/watch`);
    const watch = (await res.json()) as { acting: boolean; findings: { issue_id: string; lead_wakes: number; next_step: string }[] };
    expect(watch.acting).toBe(true);
    expect(watch.findings).toMatchObject([{ issue_id: issue, lead_wakes: 1, next_step: "lead" }]);
  } finally {
    await api.deleteWorkspace();
    await api.deleteAccount();
  }
});
