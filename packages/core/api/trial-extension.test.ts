import { afterEach, describe, expect, it, vi } from "vitest";
import { ApiClient, ApiError, errorCode } from "./client";
import { EMPTY_TRIAL_EXTENSION_RESULT, TrialExtensionResultSchema } from "./schemas.fork";
import { UserSchema } from "./schemas";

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

const USER_ID = "11111111-1111-1111-1111-111111111111";
const WS_ID = "22222222-2222-2222-2222-222222222222";

describe("ApiClient.extendUserTrials", () => {
  it("posts the snake_case body and returns the parsed result", async () => {
    const fetchMock = respondWith(200, {
      updated: [{ user_id: USER_ID, trial_ends_at: "2026-03-17T00:00:00Z" }],
      skipped: [],
    });
    const client = new ApiClient("https://api.example.test");

    const result = await client.extendUserTrials({
      userIds: [USER_ID],
      days: 7,
      workspaceId: WS_ID,
    });

    expect(result.updated).toEqual([{ user_id: USER_ID, trial_ends_at: "2026-03-17T00:00:00Z" }]);
    const [url, init] = fetchMock.mock.calls[0]!;
    expect(String(url)).toBe("https://api.example.test/api/trial-extensions");
    expect(init?.method).toBe("POST");
    expect(JSON.parse(String(init?.body))).toEqual({
      user_ids: [USER_ID],
      days: 7,
      workspace_id: WS_ID,
    });
  });

  it("sends a null workspace_id for a system admin", async () => {
    const fetchMock = respondWith(200, { updated: [], skipped: [USER_ID] });
    const client = new ApiClient("https://api.example.test");

    const result = await client.extendUserTrials({ userIds: [USER_ID], days: 30, workspaceId: null });

    expect(result.skipped).toEqual([USER_ID]);
    const [, init] = fetchMock.mock.calls[0]!;
    expect(JSON.parse(String(init?.body)).workspace_id).toBeNull();
  });

  it("reads a wrong-shape body as nothing extended", async () => {
    respondWith(200, [1, 2, 3]);
    const client = new ApiClient("https://api.example.test");
    const result = await client.extendUserTrials({ userIds: [USER_ID], days: 7, workspaceId: null });
    expect(result).toEqual(EMPTY_TRIAL_EXTENSION_RESULT);
  });

  it("surfaces a refusal with its stable code", async () => {
    respondWith(403, {
      error: "only a system administrator",
      code: "trial_extension_forbidden",
    });
    const client = new ApiClient("https://api.example.test");

    const error = await client
      .extendUserTrials({ userIds: [USER_ID], days: 7, workspaceId: WS_ID })
      .catch((e: unknown) => e);

    expect(error).toBeInstanceOf(ApiError);
    expect(errorCode(error)).toBe("trial_extension_forbidden");
  });
});

describe("TrialExtensionResultSchema", () => {
  it("keeps the well-formed lists", () => {
    const parsed = TrialExtensionResultSchema.parse({
      updated: [{ user_id: USER_ID, trial_ends_at: "2026-03-17T00:00:00Z" }],
      skipped: [USER_ID],
    });
    expect(parsed.updated).toHaveLength(1);
    expect(parsed.skipped).toEqual([USER_ID]);
  });

  it("drops a malformed updated list and keeps skipped", () => {
    const parsed = TrialExtensionResultSchema.parse({
      updated: [{ user_id: 42 }],
      skipped: [USER_ID],
    });
    expect(parsed.updated).toEqual([]);
    expect(parsed.skipped).toEqual([USER_ID]);
  });

  it("treats missing lists as empty", () => {
    const parsed = TrialExtensionResultSchema.parse({});
    expect(parsed).toEqual({ updated: [], skipped: [] });
  });
});

describe("UserSchema trial fields", () => {
  const base = { id: USER_ID, name: "Ana", email: "ana@example.test" };

  it("reads an older server without trial keys as no trial", () => {
    const user = UserSchema.parse(base);
    expect(user.trial_expired).toBe(false);
    expect(user.is_platform_system_admin).toBe(false);
    expect(user.trial_ends_at).toBeUndefined();
  });

  it("passes the server's trial state through", () => {
    const user = UserSchema.parse({
      ...base,
      trial_ends_at: "2026-03-17T00:00:00Z",
      trial_expired: true,
      is_platform_system_admin: true,
    });
    expect(user.trial_ends_at).toBe("2026-03-17T00:00:00Z");
    expect(user.trial_expired).toBe(true);
    expect(user.is_platform_system_admin).toBe(true);
  });

  it("degrades a malformed flag to false instead of dropping the user", () => {
    const user = UserSchema.parse({ ...base, trial_expired: "yes", trial_ends_at: 12 });
    expect(user.id).toBe(USER_ID);
    expect(user.trial_expired).toBe(false);
    expect(user.trial_ends_at).toBeUndefined();
  });
});

describe("a trial refusal does not end the session", () => {
  it("leaves the signed-in state alone and sends the request once", async () => {
    const fetchMock = respondWith(403, {
      error: "trial ended",
      code: "trial_expired",
    });
    const onUnauthorized = vi.fn();
    const client = new ApiClient("https://api.example.test", { onUnauthorized });

    const error = await client.getMyPermissions(WS_ID).catch((e: unknown) => e);

    expect(error).toBeInstanceOf(ApiError);
    expect(errorCode(error)).toBe("trial_expired");
    expect(onUnauthorized).not.toHaveBeenCalled();
    expect(fetchMock).toHaveBeenCalledTimes(1);
  });

  it("still ends the session on a 401, so the contrast is real", async () => {
    respondWith(401, { error: "invalid token" });
    const onUnauthorized = vi.fn();
    const client = new ApiClient("https://api.example.test", { onUnauthorized });

    await client.getMyPermissions(WS_ID).catch(() => undefined);

    expect(onUnauthorized).toHaveBeenCalledTimes(1);
  });
});
