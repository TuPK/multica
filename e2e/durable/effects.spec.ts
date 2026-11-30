import { execFileSync, spawnSync } from "node:child_process";
import { createHmac } from "node:crypto";
import { mkdtempSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { expect, test, type Page } from "@playwright/test";
import { API_BASE, TestApiClient } from "../fixtures";

// Durable spec 17.2 scenario 2, the part that is effects and intents (F3, F4): an L1 agent asks to send an
// email through a connected app, the platform holds it for a person, the person edits the text and approves once.
//
// Setup this needs (see docs/specs/durable-platform/plan.md, Task B7):
//   1. the environment's env file has FF_DURABLE_EFFECTS=true, and the API has been restarted with it;
//   2. `node scripts/fake-composio.mjs up` has written COMPOSIO_BASE_URL (loopback) and COMPOSIO_STATE_SECRET
//      to the same env file. The fake stands in for Composio, so no real email service is called.
//   3. F5/F6 also need FF_DURABLE_PRINCIPAL=true and DELEGORA_TEST_ROUTES=1 on the API.
//
// Each agent's run is seeded as a running task, and the gateway token is minted the way the server mints a run's
// token (connectedapps.SignTaskToken with DeriveTokenSecret). No model runs.

const RUN = Date.now().toString(36);
const EMAIL = `effects-e2e-${RUN}@delegora.io.vn`;
const NAME = "Effects E2E";
const WORKSPACE_SLUG = `effects-e2e-${RUN}`;
const RECIPIENT = "customer@example.com";
const ACCOUNT_ID = `ca_effects_${RUN}`;
const COMPOSIO_USER_ID = `cu_effects_${RUN}`;
const GATEWAY_BASE = "delegora-connected-apps-gateway-v1";

const SUBJECT_EDITED = `Quote ${RUN} for editing`;
const SUBJECT_REJECTED = `Quote ${RUN} for rejection`;
const BODY_DRAFT = "Hello, the quote is attached.";
const BODY_EDITED = "Hello, the quote is attached and valid for 14 days.";
const REJECT_REASON = `Wrong customer ${RUN}`;
const SUBJECT_EXPIRED = `Quote ${RUN} left undecided`;
const DRAFT_SUMMARY = `Draft reply ${RUN}`;
const LATE_SUMMARY = `Late draft ${RUN}`;

let api: TestApiClient;
let workspaceId = "";
let slug = "";
let runtimeId = "";
let agentId = "";
let taskId = "";
let taskToken = "";
let intentEdited = "";
let intentRejected = "";
let draftAgentId = "";
let shadowRun: { id: string; token: string } | undefined;
const taskIds: string[] = [];
const levelAgentIds: string[] = [];

function requireEnv(name: string): string {
  const value = process.env[name]?.trim();
  if (!value) {
    throw new Error(
      `${name} is not set. Start the fake Composio (node scripts/fake-composio.mjs up) and set FF_DURABLE_EFFECTS=true in the env file, then restart the API.`,
    );
  }
  return value;
}

/** The gateway token a run presents: the server's token format, signed with its derived key. */
function gatewayToken(run: string): string {
  const key = createHmac("sha256", requireEnv("COMPOSIO_STATE_SECRET")).update(GATEWAY_BASE).digest();
  const payload = Buffer.from(JSON.stringify({ t: run, e: Math.floor(Date.now() / 1000) + 3600 })).toString("base64url");
  const signature = createHmac("sha256", key).update(payload).digest("base64url");
  return `mca_${payload}.${signature}`;
}

/** A run calls an app tool through the gateway, as its CLI does. Held or refused calls come back with isError. */
async function callGateway(
  run: string,
  tool: string,
  toolArgs: Record<string, unknown>,
  summary = "",
): Promise<{ isError: boolean; text: string }> {
  const res = await fetch(`${API_BASE}/api/apps/mcp`, {
    method: "POST",
    headers: { "Content-Type": "application/json", Authorization: `Bearer ${gatewayToken(run)}` },
    body: JSON.stringify({
      jsonrpc: "2.0",
      id: 1,
      method: "tools/call",
      params: { name: "apps_run_tool", arguments: { tool, arguments: toolArgs, summary } },
    }),
  });
  expect(res.status).toBe(200);
  const result = (await res.json()).result as { isError?: boolean; content: { text: string }[] };
  return { isError: result.isError === true, text: result.content[0].text };
}

/** The agent asks to send an email. The platform holds it for the person and answers with the intent id. */
async function askToSend(subject: string, body: string): Promise<{ status: string; intentId: string }> {
  const held = await callGateway(
    taskId,
    "GMAIL_SEND_EMAIL",
    { user_id: "me", to: RECIPIENT, subject, body, _rationale: "the customer asked for the quote" },
    subject,
  );
  expect(held.isError).toBe(true);
  const answer = JSON.parse(held.text) as { status: string; intent_id?: string };
  return { status: answer.status, intentId: answer.intent_id ?? "" };
}

/** The sends the fake provider executed for one subject: each one's tool and the payload it received. */
async function executedSends(subject: string): Promise<Array<{ tool: string; arguments: Record<string, unknown> }>> {
  const fake = new URL(requireEnv("COMPOSIO_BASE_URL"));
  const res = await fetch(`${fake.origin}/__executions`);
  expect(res.ok, "the fake records its executions").toBe(true);
  const { executions } = (await res.json()) as {
    executions: Array<{ tool: string; arguments: Record<string, unknown> }>;
  };
  return executions.filter((execution) => execution.tool === "GMAIL_SEND_EMAIL" && execution.arguments.subject === subject);
}

/** A running task for an agent, with the mat_ token its CLI carries. Removed in afterAll. */
async function seedRun(agent: string): Promise<{ id: string; token: string }> {
  const run = await api.seedRunningTask(agent);
  taskIds.push(run.id);
  return run;
}

/** A call to the API as the signed-in person. Returns the status and the raw body. */
async function apiCall(method: string, path: string, body?: unknown): Promise<{ status: number; text: string }> {
  const res = await fetch(`${API_BASE}${path}`, {
    method,
    headers: {
      "Content-Type": "application/json",
      Authorization: `Bearer ${api.getToken()}`,
      "X-Workspace-Slug": slug,
    },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  return { status: res.status, text: await res.text() };
}

async function signIn(page: Page) {
  const token = api.getToken();
  if (!token) throw new Error("the e2e person has no token");
  await page.addInitScript((t) => {
    localStorage.setItem("delegora_token", t);
    localStorage.setItem("delegora:chat:isOpen", "false");
  }, token);
  // The Next.js dev indicator sits over the bottom-left corner and can catch clicks (see e2e/helpers.ts).
  await page.addStyleTag({ content: "nextjs-portal { display: none !important; }" });
}

function intentCard(page: Page, subject: string) {
  return page.getByRole("article", { name: subject, exact: true });
}

/** An agent of its own, alone in a squad at the given autonomy level (spec 4.3). Removed in afterAll. */
async function agentAtLevel(level: number, label: string): Promise<string> {
  const agent = await api.createAgent(`${label} ${RUN}`, runtimeId);
  levelAgentIds.push(agent.id);
  const squad = await api.createSquad(`${label} squad ${RUN}`, agent.id);
  await api.queryDb(
    `INSERT INTO squad_member (squad_id, member_type, member_id) VALUES ($1, 'agent', $2) ON CONFLICT DO NOTHING`,
    [squad.id, agent.id],
  );
  await api.queryDb(`UPDATE squad SET autonomy_level = $2 WHERE id = $1`, [squad.id, level]);
  return agent.id;
}

/** An agent at autonomy L2 with Gmail attached: its drafts run, where an L1 agent's would wait. */
async function setUpDraftAgent(): Promise<void> {
  draftAgentId = await agentAtLevel(2, "Drafts agent");
  const attached = await apiCall("PUT", `/api/agents/${draftAgentId}/apps`, {
    apps: [{ toolkit_slug: "gmail", account_scope: "personal", level: "write" }],
  });
  expect(attached.status, attached.text).toBe(200);
}

test.describe.serial("F3, F4: an email an agent wants to send waits for a person", () => {
  // The first visit to a page compiles its client code in `next dev`, so UI steps get more time than a unit step.
  test.describe.configure({ timeout: 180000 });

  test.beforeAll(async () => {
    test.setTimeout(900000);
    const fake = new URL(requireEnv("COMPOSIO_BASE_URL"));
    if (!["127.0.0.1", "localhost"].includes(fake.hostname)) {
      throw new Error(`COMPOSIO_BASE_URL must point at the local fake, not ${fake.host}`);
    }
    expect(requireEnv("FF_DURABLE_EFFECTS"), "the env file turns durable_effects on").toBe("true");
    const health = await fetch(`${fake.origin}/health`);
    expect(health.ok, "the fake Composio answers").toBe(true);

    api = new TestApiClient();
    await api.login(EMAIL, NAME);
    const workspace = await api.ensureWorkspace(`Effects E2E ${RUN}`, WORKSPACE_SLUG);
    await api.markUserOnboarded();
    workspaceId = workspace.id;
    slug = workspace.slug;

    // The first request to a route compiles it in `next dev`, which can take longer than a test's navigation.
    const frontend = process.env.PLAYWRIGHT_BASE_URL ?? process.env.FRONTEND_ORIGIN ?? "http://localhost:3000";
    const warmed = await Promise.all(
      ["inbox", "governance"].map((page) => fetch(new URL(`/${slug}/${page}`, frontend), { signal: AbortSignal.timeout(600000) })),
    );
    expect(warmed.every((res) => res.ok), "the inbox and governance routes compile and answer").toBe(true);

    runtimeId = await api.seedRuntime(`effects-runtime-${RUN}`);
    const agent = await api.createAgent(`Effects agent ${RUN}`, runtimeId);
    agentId = agent.id;

    // A Gmail account for the person, as a finished connect flow leaves it.
    await api.queryDb(
      `INSERT INTO user_composio_connection (user_id, toolkit_slug, auth_config_id, connected_account_id, composio_user_id)
       SELECT id, 'gmail', 'ac_effects_e2e', $2, $3 FROM "user" WHERE email = $1`,
      [EMAIL, ACCOUNT_ID, COMPOSIO_USER_ID],
    );
    const attached = await apiCall("PUT", `/api/agents/${agentId}/apps`, {
      apps: [{ toolkit_slug: "gmail", account_scope: "personal", level: "write" }],
    });
    expect(attached.status, attached.text).toBe(200);

    const main = await seedRun(agentId);
    taskId = main.id;
    taskToken = main.token;
  });

  test.afterAll(async () => {
    // beforeAll may fail before the API client exists; there is nothing to clean up then.
    if (!api) return;
    if (workspaceId) {
      await api.queryDb(`DELETE FROM effect_event WHERE workspace_id = $1`, [workspaceId]);
      await api.queryDb(`DELETE FROM effect_intent WHERE workspace_id = $1`, [workspaceId]);
    }
    for (const id of levelAgentIds) {
      await api.queryDb(`DELETE FROM squad_member WHERE member_id = $1`, [id]);
    }
    for (const id of taskIds) {
      await api.queryDb(`DELETE FROM task_token WHERE task_id = $1`, [id]);
      await api.queryDb(`DELETE FROM agent_task_queue WHERE id = $1`, [id]);
    }
    await api.queryDb(`DELETE FROM user_composio_connection WHERE connected_account_id = $1`, [ACCOUNT_ID]);
    // Dependency order: the agents first (cleanup archives the ones the run created), then the runtime
    // they ran on, which the server refuses to delete while an active agent is bound to it, then the workspace.
    await api.cleanup();
    if (runtimeId) await api.deleteRuntime(runtimeId);
    await api.deleteWorkspace();
  });

  test("the agent's send is held for a person, with the agent's reason kept apart", async () => {
    const held = await askToSend(SUBJECT_EDITED, BODY_DRAFT);
    expect(held.status).toBe("awaiting_approval");
    expect(held.intentId).not.toBe("");
    intentEdited = held.intentId;

    const [intent] = await api.queryDb(
      `SELECT state, effect_class, reversibility, source, rationale FROM effect_intent WHERE id = $1`,
      [intentEdited],
    );
    expect(intent).toMatchObject({
      state: "pending",
      effect_class: "send",
      reversibility: "irreversible",
      source: "connected_app",
      rationale: "the customer asked for the quote",
    });

    const events = await api.queryDb(`SELECT decision, status FROM effect_event WHERE intent_id = $1`, [intentEdited]);
    expect(events).toEqual([expect.objectContaining({ decision: "rehearse", status: "awaiting" })]);
  });

  test("a person edits the email in the inbox and approves it once", async ({ page }) => {
    await signIn(page);
    await page.goto(`/${slug}/inbox`, { waitUntil: "domcontentloaded" });

    const card = intentCard(page, SUBJECT_EDITED);
    await expect(card).toBeVisible({ timeout: 120000 });
    await expect(card).toContainText(RECIPIENT);
    await expect(card).toContainText(BODY_DRAFT);

    await card.getByRole("button", { name: "Edit and approve", exact: true }).click();
    await card.getByLabel("Message text").fill(BODY_EDITED);
    await card.getByRole("button", { name: "Approve edited version", exact: true }).click();

    await expect(page.getByText("Approved. The action runs once.")).toBeVisible({ timeout: 30000 });
    await expect(intentCard(page, SUBJECT_EDITED)).toHaveCount(0);

    const [row] = await api.queryDb(
      `SELECT state, call->'args'->>'body' AS body FROM effect_intent WHERE id = $1`,
      [intentEdited],
    );
    expect(row).toMatchObject({ state: "executed", body: BODY_EDITED });

    // The provider received the edited text, once.
    const sends = await executedSends(SUBJECT_EDITED);
    expect(sends).toHaveLength(1);
    expect(sends[0].arguments).toMatchObject({ to: RECIPIENT, subject: SUBJECT_EDITED, body: BODY_EDITED });
  });

  test("a second approval is refused, and the ledger holds one send", async () => {
    const again = await apiCall("POST", `/api/intents/${intentEdited}/approve`, {});
    expect(again.status).toBe(409);
    expect(again.text).toContain("intent_not_pending");

    const events = await api.queryDb(
      `SELECT status FROM effect_event WHERE intent_id = $1`,
      [intentEdited],
    );
    expect(events.filter((event) => event.status === "executed")).toHaveLength(1);
    expect(await executedSends(SUBJECT_EDITED)).toHaveLength(1);
  });

  test("a person rejects a second send with a reason, and nothing is sent", async ({ page }) => {
    const held = await askToSend(SUBJECT_REJECTED, BODY_DRAFT);
    expect(held.status).toBe("awaiting_approval");
    intentRejected = held.intentId;

    await signIn(page);
    await page.goto(`/${slug}/inbox`, { waitUntil: "domcontentloaded" });

    const card = intentCard(page, SUBJECT_REJECTED);
    await expect(card).toBeVisible({ timeout: 120000 });
    await card.getByRole("button", { name: "Reject", exact: true }).click();
    await card.getByLabel("Reason (the agent reads it)").fill(REJECT_REASON);
    await card.getByRole("button", { name: "Send rejection", exact: true }).click();

    await expect(page.getByText("Rejected. The agent gets the reason.")).toBeVisible({ timeout: 30000 });

    const [row] = await api.queryDb(`SELECT state, decision_note FROM effect_intent WHERE id = $1`, [intentRejected]);
    expect(row).toMatchObject({ state: "rejected", decision_note: REJECT_REASON });

    const executed = await api.queryDb(
      `SELECT 1 FROM effect_event WHERE intent_id = $1 AND status = 'executed'`,
      [intentRejected],
    );
    expect(executed).toHaveLength(0);
  });

  test("the sent email has no undo: the log shows none and the API refuses one", async ({ page }) => {
    const [sent] = await api.queryDb(
      `SELECT id FROM effect_event WHERE intent_id = $1 AND status = 'executed'`,
      [intentEdited],
    );
    const refused = await apiCall("POST", `/api/effects/${sent.id}/undo`, {});
    expect(refused.status).toBe(422);
    expect(refused.text).toContain("not_undoable");

    await signIn(page);
    await page.goto(`/${slug}/governance`, { waitUntil: "domcontentloaded" });
    await page.getByRole("tab", { name: "Effects", exact: true }).click();

    const row = page.getByRole("listitem").filter({ hasText: SUBJECT_EDITED });
    await expect(row).toBeVisible({ timeout: 120000 });
    await expect(row).toContainText("Done");
    await expect(row.getByRole("button", { name: "Undo", exact: true })).toHaveCount(0);
  });

  test("at L2 a draft runs, and the person takes it back from the effect log", async ({ page }) => {
    await setUpDraftAgent();
    const task = await seedRun(draftAgentId);

    const made = await callGateway(
      task.id,
      "GMAIL_CREATE_DRAFT",
      { user_id: "me", to: RECIPIENT, subject: `Draft ${RUN}`, body: BODY_DRAFT },
      DRAFT_SUMMARY,
    );
    expect(made.isError).toBe(false);

    const [draft] = await api.queryDb(
      `SELECT id, status, undo, undo_until FROM effect_event WHERE task_id = $1`,
      [task.id],
    );
    expect(draft).toMatchObject({ status: "executed" });
    expect(draft.undo).not.toBeNull();
    expect(draft.undo_until).not.toBeNull();

    await signIn(page);
    await page.goto(`/${slug}/governance`, { waitUntil: "domcontentloaded" });
    await page.getByRole("tab", { name: "Effects", exact: true }).click();

    const row = page.getByRole("listitem").filter({ hasText: DRAFT_SUMMARY });
    await expect(row).toBeVisible({ timeout: 120000 });
    await row.getByRole("button", { name: "Undo", exact: true }).click();
    await expect(page.getByText("Effect undone.")).toBeVisible({ timeout: 30000 });

    const [after] = await api.queryDb(`SELECT status FROM effect_event WHERE id = $1`, [draft.id]);
    expect(after).toMatchObject({ status: "undone" });
  });

  test("an undo after its window has closed is refused", async () => {
    const task = await seedRun(draftAgentId);
    const made = await callGateway(
      task.id,
      "GMAIL_CREATE_DRAFT",
      { user_id: "me", to: RECIPIENT, subject: `Late ${RUN}`, body: BODY_DRAFT },
      LATE_SUMMARY,
    );
    expect(made.isError).toBe(false);

    const [draft] = await api.queryDb(`SELECT id FROM effect_event WHERE task_id = $1 AND status = 'executed'`, [task.id]);
    await api.queryDb(`UPDATE effect_event SET undo_until = now() - interval '1 minute' WHERE id = $1`, [draft.id]);

    const closed = await apiCall("POST", `/api/effects/${draft.id}/undo`, {});
    expect(closed.status).toBe(409);
    expect(closed.text).toContain("undo_window_closed");

    const [after] = await api.queryDb(`SELECT status FROM effect_event WHERE id = $1`, [draft.id]);
    expect(after).toMatchObject({ status: "executed" });
  });

  test("a shadow run's draft is blocked, though the agent may write", async () => {
    const shadow = await seedRun(agentId);
    shadowRun = shadow;
    await api.queryDb(`UPDATE agent_task_queue SET context = $2::jsonb WHERE id = $1`, [
      shadow.id,
      JSON.stringify({ durable_kind: "shadow" }),
    ]);

    const refused = await callGateway(
      shadow.id,
      "GMAIL_CREATE_DRAFT",
      { user_id: "me", to: RECIPIENT, subject: `Shadow ${RUN}`, body: BODY_DRAFT },
      `Shadow draft ${RUN}`,
    );
    expect(refused.isError).toBe(true);
    expect(refused.text).toContain("blocked");

    const [event] = await api.queryDb(`SELECT decision, status FROM effect_event WHERE task_id = $1`, [shadow.id]);
    expect(event).toMatchObject({ decision: "block", status: "blocked" });
  });

  test("delegora effect declare exits 0 when allowed, 3 when held and 4 when blocked", async () => {
    test.setTimeout(600000);
    // The CLI an agent runs, built from this checkout. A temporary HOME keeps the person's own CLI config out.
    const dir = mkdtempSync(join(tmpdir(), "effects-cli-"));
    const bin = join(dir, "delegora");
    execFileSync("go", ["build", "-o", bin, "./cmd/delegora"], {
      cwd: join(process.cwd(), "server"),
      stdio: "pipe",
      timeout: 540000,
    });

    const declare = (run: { id: string; token: string }, actor: string, args: string[]) => {
      const result = spawnSync(bin, ["effect", "declare", ...args], {
        env: {
          PATH: process.env.PATH ?? "",
          HOME: dir,
          DELEGORA_SERVER_URL: API_BASE,
          DELEGORA_WORKSPACE_ID: workspaceId,
          DELEGORA_TOKEN: run.token,
          DELEGORA_TASK_ID: run.id,
          DELEGORA_AGENT_ID: actor,
        },
        encoding: "utf8",
      });
      return { code: result.status, out: `${result.stdout}${result.stderr}` };
    };
    const send = ["--class", "send", "--reversibility", "irreversible", "--target", `smtp:${RECIPIENT}`];

    const read = declare({ id: taskId, token: taskToken }, agentId, [
      "--class", "read", "--target", "gmail/GMAIL_FETCH_EMAILS", "--summary", `Read ${RUN}`,
    ]);
    expect(read.code, read.out).toBe(0);

    const held = declare({ id: taskId, token: taskToken }, agentId, [...send, "--summary", `Declared send ${RUN}`]);
    expect(held.code, held.out).toBe(3);
    expect(held.out).toContain('"rehearse"');

    // An L0 agent's send is blocked by the table itself, so the handler answers and the CLI exits 4.
    const suggestOnly = await agentAtLevel(0, "Suggest-only agent");
    const suggestRun = await seedRun(suggestOnly);
    const blocked = declare(suggestRun, suggestOnly, [...send, "--summary", `Blocked declared send ${RUN}`]);
    expect(blocked.code, blocked.out).toBe(4);
    expect(blocked.out).toContain('"block"');
  });

  // A shadow run's declare is a CLI write. The declare route answers with its decision, so the block reaches the CLI
  // as exit 4 and not as the 403 that the CLI reads as "held" (exit 3).
  test("a shadow run's declare exits 4", async () => {
    const dir = mkdtempSync(join(tmpdir(), "effects-cli-shadow-"));
    const bin = join(dir, "delegora");
    execFileSync("go", ["build", "-o", bin, "./cmd/delegora"], { cwd: join(process.cwd(), "server"), stdio: "pipe", timeout: 540000 });
    const run = shadowRun!;
    const args = ["--class", "send", "--reversibility", "irreversible", "--target", `smtp:${RECIPIENT}`];
    const result = spawnSync(bin, ["effect", "declare", ...args, "--summary", `Shadow declared send ${RUN}`], {
      env: {
        PATH: process.env.PATH ?? "",
        HOME: dir,
        DELEGORA_SERVER_URL: API_BASE,
        DELEGORA_WORKSPACE_ID: workspaceId,
        DELEGORA_TOKEN: run.token,
        DELEGORA_TASK_ID: run.id,
        DELEGORA_AGENT_ID: agentId,
      },
      encoding: "utf8",
    });
    expect(result.status).toBe(4);
  });

  test("an intent nobody decides within 72 hours expires once, and its agent is woken once", async () => {
    test.setTimeout(420000);
    // The run belongs to an issue, which is what lets an expiry wake its agent.
    const issue = await api.createIssue(`Expiry ${RUN}`);
    const run = await seedRun(agentId);
    await api.queryDb(`UPDATE agent_task_queue SET issue_id = $2 WHERE id = $1`, [run.id, issue.id]);

    const held = await callGateway(
      run.id,
      "GMAIL_SEND_EMAIL",
      { user_id: "me", to: RECIPIENT, subject: SUBJECT_EXPIRED, body: BODY_DRAFT, _rationale: "a reminder for the quote" },
      SUBJECT_EXPIRED,
    );
    expect(held.isError).toBe(true);
    const intentId = (JSON.parse(held.text) as { intent_id: string }).intent_id;

    // Seventy-two hours pass without a decision: the deadline is now in the past.
    await api.queryDb(`UPDATE effect_intent SET expires_at = now() - interval '1 minute' WHERE id = $1`, [intentId]);
    await expect
      .poll(async () => (await api.queryDb(`SELECT state FROM effect_intent WHERE id = $1`, [intentId]))[0]?.state, {
        timeout: 240000,
        intervals: [5000],
      })
      .toBe("expired");

    const [event] = await api.queryDb(`SELECT status FROM effect_event WHERE intent_id = $1`, [intentId]);
    expect(event).toMatchObject({ status: "blocked" });

    const wakeups = async () =>
      Number(
        (
          await api.queryDb(
            `SELECT count(*) AS n FROM agent_task_queue WHERE agent_id = $1 AND handoff_note LIKE 'expired without a decision%'`,
            [agentId],
          )
        )[0].n,
      );
    // The wake is written just after the state change, so wait for it rather than read it right away.
    await expect.poll(wakeups, { timeout: 30000 }).toBe(1);

    // The sweep runs every minute. A second pass finds nothing pending, so the agent is not woken again.
    await new Promise((resolve) => setTimeout(resolve, 90000));
    expect(await wakeups()).toBe(1);
  });

  test("five sends of one kind wait as one batch, and one press approves them as five calls", async ({ page }) => {
    test.setTimeout(300000);
    // Same agent, target, class and day: the platform groups them under one batch key.
    const ids: string[] = [];
    for (const n of [1, 2, 3, 4, 5]) {
      ids.push((await askToSend(`Batch ${RUN} ${n}`, BODY_DRAFT)).intentId);
    }

    await signIn(page);
    await page.goto(`/${slug}/inbox`, { waitUntil: "domcontentloaded" });

    const batch = page.getByRole("region", { name: "5 actions of the same kind", exact: true });
    await expect(batch).toBeVisible({ timeout: 120000 });
    await batch.getByRole("button", { name: "Approve all", exact: true }).click();
    await expect(page.getByText("5 actions approved.")).toBeVisible({ timeout: 30000 });

    const intents = await api.queryDb(`SELECT state FROM effect_intent WHERE id = ANY($1::uuid[])`, [ids]);
    expect(intents.map((row) => row.state)).toEqual(Array(5).fill("executed"));

    // One call and one event for each intent, not one for the press.
    const events = await api.queryDb(
      `SELECT intent_id FROM effect_event WHERE intent_id = ANY($1::uuid[]) AND status = 'executed'`,
      [ids],
    );
    expect(new Set(events.map((row) => row.intent_id))).toEqual(new Set(ids));
  });

  test("F5 and F6: a predicted email is edited and approved after thirty seconds", async ({ page }) => {
    expect(requireEnv("FF_DURABLE_PRINCIPAL")).toBe("true");
    const secretary = await api.createAgent(`Principal Secretary ${RUN}`, runtimeId);
    await api.setSecretary(secretary.id);
    const secretaryRun = await seedRun(secretary.id);
    const profile = await apiCall("PUT", "/api/principal/profile", { consent_text: "I consent to this profile." });
    expect(profile.status, profile.text).toBe(200);
    const memberId = (JSON.parse(profile.text) as { member_id: string }).member_id;

    const before = await apiCall("GET", "/api/company/attention");
    expect(before.status, before.text).toBe(200);
    const spentBefore = (JSON.parse(before.text) as { spent_minutes: number }).spent_minutes;
    const subject = `Predicted quote ${RUN}`;
    const held = await askToSend(subject, BODY_DRAFT);
    expect(held.status).toBe("awaiting_approval");

    const pending = await api.queryDb(
      `SELECT predicted FROM decision_prediction WHERE workspace_id = $1 AND member_id = $2 AND subject_type = 'effect_intent' AND subject_id = $3`,
      [workspaceId, memberId, held.intentId],
    );
    expect(pending).toHaveLength(1);
    const predictionTask = await api.queryDb(
      `SELECT id FROM agent_task_queue WHERE agent_id = $1 AND context::text LIKE $2`,
      [secretary.id, `%${held.intentId}%`],
    );
    expect(predictionTask, "the question schedules the Secretary's prediction task").toHaveLength(1);

    const prediction = await fetch(`${API_BASE}/api/principal/predictions`, {
      method: "POST",
      headers: { "Content-Type": "application/json", Authorization: `Bearer ${secretaryRun.token}`, "X-Workspace-Slug": slug },
      body: JSON.stringify({
        member_id: memberId, subject_type: "effect_intent", subject_id: held.intentId,
        decision_kind: "effect:send", predicted: "approve", confidence: 0.9,
        why: "The customer requested the quote.", trait_ids: [], task_id: predictionTask[0].id,
      }),
    });
    expect(prediction.status, await prediction.text()).toBe(201);

    const openedAt = Date.now();
    await page.clock.setFixedTime(openedAt);
    await signIn(page);
    await page.goto(`/${slug}/inbox`, { waitUntil: "domcontentloaded" });
    const card = intentCard(page, subject);
    await expect(card).toBeVisible({ timeout: 120000 });
    await expect(card).toContainText("90%");
    // The preview shows the draft as the agent wrote it, before the person edits it (spec 17.2 (2)).
    await expect(card).toContainText(BODY_DRAFT);
    await card.getByRole("button", { name: "Edit and approve", exact: true }).click();
    await card.getByLabel("Message text").fill(BODY_EDITED);
    await page.clock.setFixedTime(openedAt + 30_000);
    await card.getByRole("button", { name: "Approve edited version", exact: true }).click();
    await expect(page.getByText("Approved. The action runs once.")).toBeVisible({ timeout: 30000 });

    expect(await executedSends(subject)).toEqual([expect.objectContaining({ arguments: expect.objectContaining({ body: BODY_EDITED }) })]);

    // The email is irreversible, so the sent row has no undo (spec 17.2 (2)).
    const [sent] = await api.queryDb(
      `SELECT id FROM effect_event WHERE intent_id = $1 AND status = 'executed'`,
      [held.intentId],
    );
    const refused = await apiCall("POST", `/api/effects/${sent.id}/undo`, {});
    expect(refused.status).toBe(422);
    expect(refused.text).toContain("not_undoable");

    // Spec 17.2 (2) reads "ledger ghi 0.5 phút": the 30 seconds the person took are 0.5 minutes, measured.
    // The estimate is the irreversible send's 2 minutes (spec 7.2: 1, +1 irreversible) halved by a prediction of
    // at least 0.8 confidence, so 1 minute. Spend counts the estimate, so the week's spend rises by 1.
    const ledger = await api.queryDb(
      `SELECT state, actual_seconds, estimated_minutes::float8 AS estimated_minutes FROM attention_ledger WHERE workspace_id = $1 AND subject_type = 'effect_intent' AND subject_id = $2`,
      [workspaceId, held.intentId],
    );
    expect(ledger).toEqual([expect.objectContaining({ state: "answered", actual_seconds: 30, estimated_minutes: 1 })]);
    const after = await apiCall("GET", "/api/company/attention");
    expect(after.status, after.text).toBe(200);
    expect((JSON.parse(after.text) as { spent_minutes: number }).spent_minutes).toBe(spentBefore + 1);
    const resolved = await api.queryDb(
      `SELECT actual, matched, applied_by_delegation FROM decision_prediction WHERE workspace_id = $1 AND member_id = $2 AND subject_id = $3`,
      [workspaceId, memberId, held.intentId],
    );
    expect(resolved).toEqual([expect.objectContaining({ actual: "approve", matched: true, applied_by_delegation: false })]);

    const jobs = await apiCall("POST", "/api/test/durable/jobs");
    expect(jobs.status, jobs.text).toBe(200);
    const learning = await api.queryDb(
      `SELECT q.context FROM decision_prediction p JOIN agent_task_queue q ON q.id = p.learning_task_id WHERE p.workspace_id = $1 AND p.subject_id = $2 AND q.agent_id = $3`,
      [workspaceId, held.intentId, secretary.id],
    );
    expect(learning).toHaveLength(1);
  });

  test("F5: an eligible inquiry is answered by the principal's delegated prediction", async () => {
    expect(requireEnv("FF_DURABLE_PRINCIPAL")).toBe("true");
    const secretary = await api.createAgent(`Delegation Secretary ${RUN}`, runtimeId);
    await api.setSecretary(secretary.id);
    const secretaryRun = await seedRun(secretary.id);
    const profile = await apiCall("PUT", "/api/principal/profile", { consent_text: "I consent to this profile." });
    expect(profile.status, profile.text).toBe(200);
    const memberId = (JSON.parse(profile.text) as { member_id: string }).member_id;

    await api.queryDb(
      `INSERT INTO decision_prediction (workspace_id, member_id, subject_type, subject_id, decision_kind, predicted, confidence, actual, matched, resolved_at)
       SELECT $1, $2, 'inquiry', gen_random_uuid(), 'inquiry', 'yes', 0.9, 'yes', true, now() FROM generate_series(1, 20)`,
      [workspaceId, memberId],
    );
    const enabled = await apiCall("PUT", "/api/principal/delegations", { decision_kind: "inquiry", min_confidence: 0.9 });
    expect(enabled.status, enabled.text).toBe(200);

    const leader = await api.createAgent(`Inquiry leader ${RUN}`, runtimeId);
    const squad = await api.createSquad(`Inquiry squad ${RUN}`, leader.id);
    const issue = await api.createIssue(`Inquiry issue ${RUN}`, { assignee_type: "squad", assignee_id: squad.id });
    const ask = await fetch(`${API_BASE}/api/briefs/inquiries`, {
      method: "POST",
      headers: { "Content-Type": "application/json", Authorization: `Bearer ${secretaryRun.token}`, "X-Workspace-Slug": slug },
      body: JSON.stringify({ squad_id: squad.id, issue_id: issue.id, question: "Is this ready?", reason: "judgment", why_not_decide: "The principal owns the decision." }),
    });
    expect(ask.status, await ask.clone().text()).toBe(201);
    const inquiry = (await ask.json()) as { id: string };
    const pending = await api.queryDb(
      `SELECT predicted FROM decision_prediction WHERE workspace_id = $1 AND member_id = $2 AND subject_type = 'inquiry' AND subject_id = $3`,
      [workspaceId, memberId, inquiry.id],
    );
    expect(pending).toHaveLength(1);

    const tasks = await api.queryDb(
      `SELECT id FROM agent_task_queue WHERE agent_id = $1 AND context::text LIKE $2`,
      [secretary.id, `%${inquiry.id}%`],
    );
    expect(tasks, "the inquiry schedules the Secretary's prediction task").toHaveLength(1);
    const prediction = await fetch(`${API_BASE}/api/principal/predictions`, {
      method: "POST",
      headers: { "Content-Type": "application/json", Authorization: `Bearer ${secretaryRun.token}`, "X-Workspace-Slug": slug },
      body: JSON.stringify({ member_id: memberId, subject_type: "inquiry", subject_id: inquiry.id, decision_kind: "inquiry", predicted: "yes", confidence: 0.9, why: "The work is ready.", trait_ids: [], task_id: tasks[0].id }),
    });
    expect(prediction.status, await prediction.text()).toBe(201);
    const rows = await api.queryDb(
      `SELECT p.actual, p.matched, p.applied_by_delegation, i.answer_excerpt, i.answered_at IS NOT NULL AS answered, a.state, a.estimated_minutes::float8 AS estimated_minutes
       FROM decision_prediction p JOIN brief_inquiry i ON i.id = p.subject_id AND i.workspace_id = p.workspace_id
       JOIN attention_ledger a ON a.subject_type = p.subject_type AND a.subject_id = p.subject_id AND a.workspace_id = p.workspace_id
       WHERE p.workspace_id = $1 AND p.member_id = $2 AND p.subject_type = 'inquiry' AND p.subject_id = $3`,
      [workspaceId, memberId, inquiry.id],
    );
    expect(rows).toEqual([expect.objectContaining({ actual: "yes", matched: true, applied_by_delegation: true, answered: true, answer_excerpt: "yes", state: "delegated", estimated_minutes: 0 })]);
  });
});
