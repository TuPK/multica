import { test, expect } from "@playwright/test";
import { createServer, type IncomingMessage, type Server } from "node:http";
import type { AddressInfo } from "node:net";
import { createTestApi } from "./helpers";
import { API_BASE, type TestApiClient } from "./fixtures";

// Zalo channel, end to end against a fake Bot API: install a bot, link a person,
// move a job to review, receive exactly one notice, answer "XONG 1", see the job
// done. Nothing here reaches the real Bot API or uses a real token.
//
// The server under test must run with:
//   FF_ZALO_CHANNEL=true
//   DELEGORA_ZALO_SECRET_KEY=<any 32-byte key, base64>
//   DELEGORA_PUBLIC_URL=https://<any public-looking https host>   (selects webhook mode;
//                                                                   Zalo is never called there)
//   DELEGORA_ZALO_API_BASE_URL=http://127.0.0.1:<port>             (this spec listens on <port>)
// The last variable exists only for tests. The spec skips when it is unset.

const FAKE_BASE = process.env.DELEGORA_ZALO_API_BASE_URL?.trim();
const BOT_TOKEN = "777888999:fake-e2e-token-not-a-secret";
const ZALO_USER = "e2e-zalo-user";
const NOTICE_TIMEOUT_MS = 90_000; // the notice job runs every 30 seconds

interface SentMessage {
  chatId: string;
  text: string;
}

class FakeBotApi {
  readonly sent: SentMessage[] = [];
  webhookSecret = "";
  private server: Server | null = null;

  async start(port: number): Promise<void> {
    this.server = createServer((req, res) => void this.handle(req, res));
    await new Promise<void>((resolve, reject) => {
      this.server!.once("error", reject);
      this.server!.listen(port, "127.0.0.1", resolve);
    });
  }

  async stop(): Promise<void> {
    const server = this.server;
    if (!server) return;
    await new Promise<void>((resolve) => server.close(() => resolve()));
  }

  get port(): number {
    return (this.server!.address() as AddressInfo).port;
  }

  private async handle(req: IncomingMessage, res: import("node:http").ServerResponse) {
    const chunks: Buffer[] = [];
    for await (const chunk of req) chunks.push(chunk as Buffer);
    const raw = Buffer.concat(chunks).toString("utf8");
    const body = raw ? (JSON.parse(raw) as Record<string, unknown>) : {};
    const method = req.url?.split("/").pop() ?? "";
    const reply = (result: unknown) => {
      res.setHeader("Content-Type", "application/json");
      res.end(JSON.stringify({ ok: true, result }));
    };
    switch (method) {
      case "getMe":
        return reply({ id: "e2e-bot-1", account_name: "e2e.bot", account_type: "BASIC" });
      case "setWebhook":
        this.webhookSecret = String(body.secret_token ?? "");
        return reply({ url: body.url, verification: { ok: true } });
      case "sendMessage":
        this.sent.push({ chatId: String((body.chat_id as string) ?? ""), text: String(body.text ?? "") });
        return reply({ message_id: `fake-${this.sent.length}` });
      default:
        res.statusCode = 404;
        res.setHeader("Content-Type", "application/json");
        res.end(JSON.stringify({ ok: false, error_code: 404, description: "unknown method" }));
    }
  }
}

function textEvent(messageId: string, text: string) {
  return {
    event_name: "message.text.received",
    message: {
      message_id: messageId,
      date: Date.now(),
      message_type: "CHAT_TEXT",
      from: { id: ZALO_USER, display_name: "E2E Person", is_bot: false },
      chat: { id: ZALO_USER, chat_type: "PRIVATE" },
      text,
    },
  };
}

test.describe("Zalo channel", () => {
  test.setTimeout(240_000);
  test.skip(!FAKE_BASE, "DELEGORA_ZALO_API_BASE_URL is not set: the server is not pointed at the fake Bot API");

  let api: TestApiClient;
  let workspaceId: string;
  const fake = new FakeBotApi();

  test.beforeAll(async () => {
    await fake.start(Number(new URL(FAKE_BASE!).port));
  });

  test.afterAll(async () => {
    await fake.stop();
  });

  test.beforeEach(async () => {
    api = await createTestApi();
    workspaceId = (await api.ensureWorkspace()).id;
  });

  test.afterEach(async () => {
    // These tables have no cascades; remove what this run created.
    await api.queryDb(`DELETE FROM job_notice_delivery WHERE workspace_id = $1`, [workspaceId]);
    await api.queryDb(`DELETE FROM job_notice_preference WHERE workspace_id = $1`, [workspaceId]);
    await api.queryDb(`DELETE FROM channel_user_binding WHERE workspace_id = $1 AND channel_type = 'zalo'`, [workspaceId]);
    await api.queryDb(`DELETE FROM channel_installation WHERE workspace_id = $1 AND channel_type = 'zalo'`, [workspaceId]);
    await api.cleanup();
  });

  function authed(path: string, init: RequestInit = {}) {
    return fetch(`${API_BASE}${path}`, {
      ...init,
      headers: {
        "Content-Type": "application/json",
        Authorization: `Bearer ${api.getToken()}`,
        "X-Workspace-ID": workspaceId,
        ...((init.headers as Record<string, string>) ?? {}),
      },
    });
  }

  async function postWebhook(installationId: string, messageId: string, text: string) {
    const res = await fetch(`${API_BASE}/api/zalo/webhook/${installationId}`, {
      method: "POST",
      headers: { "Content-Type": "application/json", "X-Bot-Api-Secret-Token": fake.webhookSecret },
      body: JSON.stringify(textEvent(messageId, text)),
    });
    expect(res.status).toBe(200);
  }

  test("a job in review sends one notice, and XONG 1 finishes it", async () => {
    // Install the bot for an agent.
    const runtimeId = await api.seedRuntime(`Zalo E2E runtime ${Date.now()}`);
    const agent = await api.createAgent(`Zalo E2E agent ${Date.now()}`, runtimeId);
    const installRes = await authed(`/api/workspaces/${workspaceId}/zalo/install?agent_id=${agent.id}`, {
      method: "POST",
      body: JSON.stringify({ bot_token: BOT_TOKEN }),
    });
    expect(installRes.status, await installRes.clone().text()).toBe(200);
    const installation = (await installRes.json()) as { id: string; status: string };
    expect(installation.status).toBe("active");
    expect(fake.webhookSecret).not.toBe("");

    // An unlinked person writes; the bot answers with a one-time link.
    await postWebhook(installation.id, "m-1", "Xin chào");
    await expect.poll(() => fake.sent.find((m) => m.text.includes("token="))?.text ?? "", { timeout: 30_000 }).not.toBe("");
    const linkText = fake.sent.find((m) => m.text.includes("token="))!.text;
    const token = decodeURIComponent(/token=([^\s&]+)/.exec(linkText)![1]!);

    // The signed-in person redeems it.
    const redeem = await authed("/api/zalo/binding/redeem", { method: "POST", body: JSON.stringify({ token }) });
    expect(redeem.status, await redeem.clone().text()).toBe(200);

    // The channel page data reports a healthy channel and default notices.
    const listed = (await (await authed(`/api/workspaces/${workspaceId}/zalo/installations`)).json()) as {
      installations: { delivery_state: string; last_delivery_error: string }[];
    };
    expect(listed.installations[0]?.delivery_state).toBe("ok");
    const pref = (await (await authed(`/api/workspaces/${workspaceId}/zalo/job-notice-preference`)).json()) as {
      enabled: boolean;
      linked: boolean;
    };
    expect(pref).toMatchObject({ enabled: true, linked: true });

    // Move a job the person requested into review.
    const sentBefore = fake.sent.length;
    const issue = await api.createIssue(`Zalo E2E job ${Date.now()}`, { status: "in_progress" });
    await api.updateIssue(issue.id, { status: "in_review" });

    // Exactly one notice reaches the fake, and it names the job as #1.
    await expect
      .poll(() => fake.sent.slice(sentBefore).filter((m) => m.text.includes("#1")).length, { timeout: NOTICE_TIMEOUT_MS })
      .toBe(1);
    // A further job-notice cycle sends nothing more for the same milestone.
    await new Promise((r) => setTimeout(r, 35_000));
    expect(fake.sent.slice(sentBefore).filter((m) => m.text.includes("#1"))).toHaveLength(1);
    expect(fake.sent.slice(sentBefore).every((m) => m.chatId === ZALO_USER)).toBe(true);

    // The person answers from chat and the job is done.
    await postWebhook(installation.id, "m-2", "XONG 1");
    await expect.poll(async () => (await api.getIssue(issue.id)).status, { timeout: 30_000 }).toBe("done");
  });
});
