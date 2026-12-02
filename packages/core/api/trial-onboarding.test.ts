import { afterEach, describe, expect, it, vi } from "vitest";
import { ApiClient, ApiError, errorCode } from "./client";
import { EMPTY_USER } from "./schemas";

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

const WS_ID = "22222222-2222-2222-2222-222222222222";

describe("ApiClient.markOnboardingCompleteAfterTrialExpiry", () => {
  it("posts the workspace id and returns the parsed user", async () => {
    const fetchMock = respondWith(200, {
      id: "user-1",
      onboarded_at: "2026-03-10T12:00:00Z",
      trial_expired: true,
    });

    const user = await new ApiClient("https://api.example.test").markOnboardingCompleteAfterTrialExpiry(WS_ID);

    expect(user.onboarded_at).toBe("2026-03-10T12:00:00Z");
    const [url, init] = fetchMock.mock.calls[0]!;
    expect(String(url)).toBe("https://api.example.test/api/me/onboarding/complete-expired");
    expect(init?.method).toBe("POST");
    expect(JSON.parse(String(init?.body))).toEqual({ workspace_id: WS_ID });
  });

  it.each([
    ["an array", [1, 2, 3]],
    ["a string", '"nope"'],
    ["null", "null"],
    ["wrong field types", { id: 7, onboarded_at: 12, trial_expired: "yes" }],
  ])("reads %s as the empty user instead of throwing", async (_name, body) => {
    respondWith(200, body);

    const user = await new ApiClient("https://api.example.test").markOnboardingCompleteAfterTrialExpiry(WS_ID);

    expect(user.onboarded_at).toBeNull();
    expect(user.trial_expired).toBe(false);
    expect(user).toEqual(expect.objectContaining({ onboarded_at: EMPTY_USER.onboarded_at }));
  });

  it("surfaces a refusal for an account that is not expired with its code", async () => {
    respondWith(403, { error: "not expired", code: "trial_not_expired" });

    const error = await new ApiClient("https://api.example.test")
      .markOnboardingCompleteAfterTrialExpiry(WS_ID)
      .catch((e: unknown) => e);

    expect(error).toBeInstanceOf(ApiError);
    expect(errorCode(error)).toBe("trial_not_expired");
  });
});
