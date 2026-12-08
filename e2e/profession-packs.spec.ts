import { expect, test, type Page } from "@playwright/test";
import { API_BASE, TestApiClient } from "./fixtures";

// Profession packs end to end (docs/specs/profession-packs, plan V1): sign-off of squad work, the register watch, and
// the handover sheet. Run it only against the isolated stack from e2e/profession-packs-stack.sh, with the commands
// that script's header gives (`bash e2e/profession-packs-stack.sh test`). That backend has DELEGORA_TEST_ROUTES=1 and
// FF_PROFESSION_PACKS=true, and its database name ends in _test. Never point this spec at a dev or production host.
//
// Registers are fake (P11): the TST-xxx rows below carry no legal value, and the route that serves them is test-only.

type Json = any;

interface Reply {
  status: number;
  body: Json;
  text: string;
}

/** A signed-in account acting in one workspace. Agents act with a task token, which the server reads as an agent. */
class Workspace {
  constructor(
    readonly slug: string,
    readonly workspaceId: string,
    readonly token: string,
  ) {}

  async call(method: string, path: string, body?: unknown): Promise<Reply> {
    const res = await fetch(`${API_BASE}${path}`, {
      method,
      headers: {
        "Content-Type": "application/json",
        Authorization: `Bearer ${this.token}`,
        "X-Workspace-Slug": this.slug,
      },
      body: body === undefined ? undefined : JSON.stringify(body),
    });
    const text = await res.text();
    let parsed: Json = null;
    try {
      parsed = text ? JSON.parse(text) : null;
    } catch {
      parsed = null;
    }
    return { status: res.status, body: parsed, text };
  }

  credentials(): string {
    return `/api/workspaces/${this.workspaceId}/credentials`;
  }
}

function uid(): string {
  return `${Date.now().toString(36)}${Math.random().toString(36).slice(2, 6)}`;
}

/** The reply's body, after checking its status. */
function ok(reply: Reply, status: number, what: string): Json {
  if (reply.status !== status) {
    throw new Error(`${what}: status ${reply.status}, want ${status}: ${reply.text}`);
  }
  return reply.body;
}

/** Logs an account in and adds it to the owner's workspace. A guest gets the guest role by a test-only update. */
async function enroll(
  owner: TestApiClient,
  ws: { slug: string; id: string },
  email: string,
  name: string,
  role: "member" | "guest",
): Promise<{ api: TestApiClient; ws: Workspace }> {
  const api = new TestApiClient();
  await api.login(email, name);
  await owner.addMemberByEmail(email, "member");
  if (role === "guest") {
    await owner.queryDb(
      `UPDATE member SET role = 'guest' WHERE workspace_id = $1 AND user_id = (SELECT id FROM "user" WHERE email = $2)`,
      [ws.id, email],
    );
  }
  const token = api.getToken();
  if (!token) throw new Error(`login for ${email} returned no token`);
  return { api, ws: new Workspace(ws.slug, ws.id, token) };
}

/** A fake register version. Rows are invented for the test; the basis points at a document that does not exist. */
function register(version: string, rows: Json[]): Json {
  return {
    vn_household_tax: {
      version,
      as_of: "2026-12-08",
      jurisdiction: "VN",
      domain: "household_tax",
      rows,
    },
  };
}

function row(id: string, fields: Record<string, unknown>): Json {
  return {
    id,
    topic: "threshold",
    key: "tst_limit",
    text: `Dòng giả lập ${id}`,
    value: { type: "money", amount: 100, unit: "TST" },
    basis: [{ doc: "Văn bản giả lập TST", url: "https://example.test/tst" }],
    effective_from: "2026-01-01",
    checked_at: "2026-12-08",
    supersedes: [],
    changed_in: "1.0.0",
    status: "active",
    ...fields,
  };
}

async function publishRegister(ws: Workspace, document: Json): Promise<void> {
  ok(await ws.call("POST", "/api/test/regulations/publish", document), 200, "publish register");
}

/** Removes the workspace first, then the accounts: the workspace goes with its members' rows. */
async function cleanup(owner: TestApiClient, members: TestApiClient[]) {
  await owner.deleteWorkspace().catch(() => undefined);
  for (const member of members) await member.deleteAccount().catch(() => undefined);
  await owner.deleteAccount().catch(() => undefined);
}

async function openAs(page: Page, baseURL: string | undefined, token: string, path: string) {
  await page.context().addCookies([{ name: "delegora-locale", value: "vi", url: baseURL ?? "http://localhost:3000" }]);
  await page.addInitScript((t) => {
    localStorage.setItem("delegora_token", t);
    localStorage.setItem("delegora:chat:isOpen", "false");
  }, token);
  await page.goto(path, { waitUntil: "domcontentloaded" });
}

test.describe.configure({ mode: "serial" });

test("sign-off: squad work reaches done only through a confirmed credential, and a number stays with its holder", async () => {
  test.setTimeout(240_000);
  const run = uid();
  const owner = new TestApiClient();
  const members: TestApiClient[] = [];
  try {
    await owner.login(`packs-owner-${run}@delegora.io.vn`, "Chủ E2E");
    const workspace = await owner.ensureWorkspace(`Gói nghề E2E ${run}`, `packs-${run}`);
    const ownerWs = new Workspace(workspace.slug, workspace.id, owner.getToken() ?? "");

    const runtimeId = await owner.seedRuntime(`Runtime packs ${run}`);
    const leader = await owner.createAgent(`Trưởng nhóm thuế ${run}`, runtimeId);
    const squad = ok(
      await ownerWs.call("POST", "/api/squads", {
        name: `Thuế hộ E2E ${run}`,
        leader_id: leader.id,
        template_key: "kv_household_tax",
      }),
      201,
      "create squad from template",
    );
    expect(squad.template_key).toBe("kv_household_tax");

    const issue = await owner.createIssue(`Kỳ 2026-Q4 hộ A ${run}`, {
      assignee_type: "squad",
      assignee_id: squad.id,
      status: "in_progress",
    });
    const issuePath = `/api/issues/${issue.id}`;

    const signerAccount = await enroll(owner, workspace, `packs-signer-${run}@delegora.io.vn`, "Kế toán E2E", "member");
    const plainAccount = await enroll(owner, workspace, `packs-plain-${run}@delegora.io.vn`, "Thành viên E2E", "member");
    const guestAccount = await enroll(owner, workspace, `packs-guest-${run}@delegora.io.vn`, "Khách E2E", "guest");
    members.push(signerAccount.api, plainAccount.api, guestAccount.api);
    const signer = signerAccount.ws;
    const plain = plainAccount.ws;
    const guest = guestAccount.ws;

    // 1. A member with no credential is refused.
    const plainFirst = await plain.call("PUT", issuePath, { status: "done" });
    expect(plainFirst.status).toBe(403);
    expect(plainFirst.body?.code).toBe("signoff_required");

    // 2. An agent of the squad, acting with its task token, is refused.
    const task = await owner.seedRunningTask(leader.id);
    const agent = new Workspace(workspace.slug, workspace.id, task.token);
    const agentDone = await agent.call("PUT", issuePath, { status: "done" });
    expect(agentDone.status).toBe(403);
    expect(agentDone.body?.code).toBe("signoff_required");

    // 3. A declared credential that nobody has confirmed does not count.
    const plainCred = ok(
      await plain.call("POST", plain.credentials(), { kind: "tax_agent", number: "TST-200", issuer: "Cơ quan giả lập" }),
      201,
      "plain member declares",
    );
    expect(plainCred.status).toBe("pending");
    expect((await plain.call("PUT", issuePath, { status: "done" })).status).toBe(403);

    // 4. A batch that moves the issue to done is refused as a whole, and the issue keeps its status.
    const batch = await plain.call("POST", "/api/issues/batch-update", {
      issue_ids: [issue.id],
      updates: { status: "done" },
    });
    expect(batch.status).toBe(403);
    expect(batch.body?.code).toBe("signoff_required");
    expect((await owner.getIssue(issue.id)).status).toBe("in_progress");

    // 5. The signer declares; the owner confirms; the signer completes the work.
    const signerCred = ok(
      await signer.call("POST", signer.credentials(), {
        kind: "tax_agent",
        number: "TST-100",
        issuer: "Cơ quan giả lập",
        valid_until: "2030-12-31",
      }),
      201,
      "signer declares",
    );
    expect(signerCred.number).toBe("TST-100");
    const confirmed = ok(
      await ownerWs.call("POST", `${ownerWs.credentials()}/${signerCred.id}/confirm`),
      200,
      "owner confirms",
    );
    expect(confirmed.status).toBe("confirmed");

    const signedDone = ok(await signer.call("PUT", issuePath, { status: "done" }), 200, "signer completes");
    expect(signedDone.status).toBe("done");

    // The completion leaves a label comment that names the signer and the credential kind, not the number.
    const comments = ok(await ownerWs.call("GET", `/api/issues/${issue.id}/comments`), 200, "list comments");
    const list: Json[] = Array.isArray(comments) ? comments : (comments.comments ?? []);
    expect(list.some((c) => String(c.content).includes("đã soát và hoàn tất bởi Kế toán E2E, đại lý thuế."))).toBe(true);

    // 6. Who sees a number: the holder and the owner see it; another member and a guest do not.
    const ownerList = ok(await ownerWs.call("GET", ownerWs.credentials()), 200, "owner lists credentials");
    expect(JSON.stringify(ownerList)).toContain("TST-100");
    const plainList = await plain.call("GET", plain.credentials());
    expect(plainList.status).toBe(200);
    expect(plainList.text).not.toContain("TST-100");
    expect(plainList.text).toContain("TST-200");
    // A guest is not a member of the credential list at all.
    const guestList = await guest.call("GET", guest.credentials());
    expect(guestList.status).toBe(403);
    expect(guestList.text).not.toContain("TST-100");
    expect(guestList.text).not.toContain("TST-200");

    // 7. A guest cannot declare a credential, and cannot see the issue's handover sheet.
    const guestDeclare = await guest.call("POST", guest.credentials(), { kind: "tax_agent", number: "TST-300", issuer: "x" });
    expect(guestDeclare.status).toBe(403);
    expect((await guest.call("GET", `/api/issues/${issue.id}/handover`)).status).toBeGreaterThanOrEqual(400);

    // 8. The handover sheet names the signer and the kind, and never carries the number.
    const handover = ok(await ownerWs.call("GET", `/api/issues/${issue.id}/handover`), 200, "owner reads handover");
    expect(handover.signoff.name).toBe("Kế toán E2E");
    expect(handover.signoff.credential_kind).toBe("tax_agent");
    expect(JSON.stringify(handover)).not.toContain("TST-100");
  } finally {
    await cleanup(owner, members);
  }
});

test("registers: a published version reaches open work, finished work and the handover sheet", async ({ page, baseURL }) => {
  test.setTimeout(240_000);
  const run = uid();
  const owner = new TestApiClient();
  try {
    await owner.login(`packs-reg-${run}@delegora.io.vn`, "Chủ sổ E2E");
    const workspace = await owner.ensureWorkspace(`Sổ E2E ${run}`, `reg-${run}`);
    const ws = new Workspace(workspace.slug, workspace.id, owner.getToken() ?? "");

    const runtimeId = await owner.seedRuntime(`Runtime sổ ${run}`);
    const leader = await owner.createAgent(`Trưởng nhóm sổ ${run}`, runtimeId);
    const squad = ok(
      await ws.call("POST", "/api/squads", { name: `Thuế hộ sổ ${run}`, leader_id: leader.id, template_key: "kv_household_tax" }),
      201,
      "create squad",
    );
    // The owner is the credentialed member who completes the squad's work below.
    const cred = ok(
      await ws.call("POST", `/api/workspaces/${workspace.id}/credentials`, { kind: "tax_agent", number: "TST-900", issuer: "x" }),
      201,
      "owner declares",
    );
    ok(await ws.call("POST", `/api/workspaces/${workspace.id}/credentials/${cred.id}/confirm`), 200, "owner confirms");

    const squadId: string = squad.id;

    // Published first at 1.0.0: TST-001 holds from 1 January.
    await publishRegister(ws, register("1.0.0", [row("TST-001", {})]));

    // Open work cites TST-001; finished squad work cites it too; one finished issue cites a row that takes effect later.
    const open = await owner.createIssue(`Kê khai kỳ 4 hộ B ${run}`, { assignee_type: "squad", assignee_id: squadId, status: "in_progress" });
    await owner.createComment(open.id, "Đối chiếu ngưỡng theo TST-001@1.0.0.");
    const finished = await owner.createIssue(`Kỳ 3 hộ C ${run}`, { assignee_type: "squad", assignee_id: squadId, status: "in_progress" });
    await owner.createComment(finished.id, "Căn cứ TST-001@1.0.0 cho mức tính.");
    ok(await ws.call("PUT", `/api/issues/${finished.id}`, { status: "done" }), 200, "owner completes squad work");
    const early = await owner.createIssue(`Việc xong trước ngày hiệu lực ${run}`, { status: "done" });
    await owner.createComment(early.id, "Theo TST-002@1.1.0.");

    // 1.1.0: TST-001 changes from yesterday; TST-002 is new and takes effect on 20 December.
    await publishRegister(
      ws,
      register("1.1.0", [
        row("TST-001", { text: "Dòng giả lập đã đổi", value: { type: "money", amount: 250, unit: "TST" }, effective_from: "2026-12-07", changed_in: "1.1.0" }),
        row("TST-002", { effective_from: "2026-12-20", changed_in: "1.1.0", supersedes: ["TST-001"] }),
      ]),
    );

    // Open work is told the row changed.
    const openComments = ok(await ws.call("GET", `/api/issues/${open.id}/comments`), 200, "open comments");
    const openList: Json[] = Array.isArray(openComments) ? openComments : (openComments.comments ?? []);
    expect(openList.some((c) => String(c.content).includes("Mã TST-001 trong sổ vn_household_tax đã đổi (v1.1.0)"))).toBe(true);

    // Finished work that the new row already covered gets a review issue; work finished before the row took effect does not.
    const reviewed = await owner.searchIssues(`Soát lại ${finished.identifier}`, { limit: 20 });
    expect(reviewed.issues.some((i) => i.title.includes("theo sổ vn_household_tax v1.1.0"))).toBe(true);
    const allReviews = await owner.searchIssues("theo sổ vn_household_tax v1.1.0", { limit: 50 });
    expect(allReviews.issues.some((i) => i.title.includes(early.identifier))).toBe(false);

    // The handover sheet of the finished squad work shows the cited row as changed since the citation.
    const handover = ok(await ws.call("GET", `/api/issues/${finished.id}/handover`), 200, "handover");
    const rule = (handover.rules as Json[]).find((r) => r.code === "TST-001");
    expect(rule?.cited_version).toBe("1.0.0");
    expect(rule?.status).toBe("changed");

    // The owner opens the sheet on the page: the changed row and the signature are both shown.
    await openAs(page, baseURL, owner.getToken() ?? "", `/${workspace.slug}/issues/${finished.identifier ?? finished.id}/handover`);
    await expect(page.getByText("Phiếu bàn giao").first()).toBeVisible({ timeout: 30_000 });
    await expect(page.getByText("Đã đổi sau khi trích", { exact: false }).first()).toBeVisible();
    await expect(page.getByText("Hoàn tất và được xác nhận bởi Chủ sổ E2E", { exact: false }).first()).toBeVisible();
  } finally {
    await cleanup(owner, []);
  }
});
