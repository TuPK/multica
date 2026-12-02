// @vitest-environment node
import { afterEach, describe, expect, it, vi } from "vitest";
import { ApiClient } from "./client";
import { parseWithFallback } from "./schema";
import { AgentQuotaSchema, EMPTY_AGENT_QUOTA } from "./schemas.fork";

afterEach(() => {
  vi.unstubAllGlobals();
});

function respondWith(status: number, body: unknown) {
  const fetchMock = vi.fn().mockResolvedValue(
    new Response(typeof body === "string" ? body : JSON.stringify(body), {
      status,
      headers: { "Content-Type": "application/json" },
    }),
  );
  vi.stubGlobal("fetch", fetchMock);
  return fetchMock;
}

describe("AgentQuotaSchema", () => {
  it("reads finite limit and used counts", () => {
    const parsed = parseWithFallback(
      { limit: 3, used: 2 },
      AgentQuotaSchema,
      EMPTY_AGENT_QUOTA,
      { endpoint: "GET /api/agent-quota" },
    );
    expect(parsed).toEqual({ limit: 3, used: 2 });
  });

  it("reads an unlimited or ungated quota with null limit", () => {
    const parsed = parseWithFallback(
      { limit: null, used: 4 },
      AgentQuotaSchema,
      EMPTY_AGENT_QUOTA,
      { endpoint: "GET /api/agent-quota" },
    );
    expect(parsed).toEqual({ limit: null, used: 4 });
  });

  it("accepts zero limit and zero used and ignores unknown fields", () => {
    const parsed = parseWithFallback(
      { limit: 0, used: 0, gate: "agents" },
      AgentQuotaSchema,
      EMPTY_AGENT_QUOTA,
      { endpoint: "GET /api/agent-quota" },
    );
    expect(parsed).toEqual({ limit: 0, used: 0 });
  });

  it.each([
    ["missing both fields", {}],
    ["missing used", { limit: 3 }],
    ["missing limit", { used: 4 }],
    ["string limit", { limit: "3", used: 2 }],
    ["string used", { limit: 3, used: "2" }],
    ["null used", { limit: 3, used: null }],
    ["boolean limit", { limit: true, used: 2 }],
    ["negative limit", { limit: -1, used: 2 }],
    ["negative used", { limit: 3, used: -1 }],
    ["fractional limit", { limit: 3.5, used: 2 }],
    ["fractional used", { limit: 3, used: 2.5 }],
    ["NaN limit", { limit: Number.NaN, used: 2 }],
    ["null body", null],
    ["undefined body", undefined],
    ["array body", [3, 2]],
    ["string body", "not-json"],
    ["number body", 42],
  ])("falls back to { limit: null, used: 0 } for %s", (_label, body) => {
    const parsed = parseWithFallback(
      body,
      AgentQuotaSchema,
      EMPTY_AGENT_QUOTA,
      { endpoint: "GET /api/agent-quota" },
    );
    expect(parsed).toEqual({ limit: null, used: 0 });
  });
});

describe("ApiClient.getAgentQuota", () => {
  it("fetches GET /api/agent-quota and returns parsed quota", async () => {
    const fetchMock = respondWith(200, { limit: 3, used: 2 });
    const client = new ApiClient("https://api.example.test");

    const quota = await client.getAgentQuota();

    expect(quota).toEqual({ limit: 3, used: 2 });
    const [url, init] = fetchMock.mock.calls[0]!;
    expect(String(url)).toBe("https://api.example.test/api/agent-quota");
    expect(init?.method ?? "GET").toBe("GET");
  });

  it("returns null limit with used count when unlimited", async () => {
    respondWith(200, { limit: null, used: 4 });
    const client = new ApiClient("https://api.example.test");

    expect(await client.getAgentQuota()).toEqual({ limit: null, used: 4 });
  });

  it.each([
    ["missing field", { limit: 3 }],
    ["wrong type", { limit: "3", used: 2 }],
    ["negative number", { limit: -1, used: 2 }],
    ["non-integer", { limit: 3, used: 1.5 }],
    ["non-object JSON", [1, 2]],
  ])("falls back to { limit: null, used: 0 } on malformed body (%s)", async (_label, body) => {
    respondWith(200, body);
    const client = new ApiClient("https://api.example.test");

    expect(await client.getAgentQuota()).toEqual({ limit: null, used: 0 });
  });
});
