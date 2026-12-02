// @vitest-environment node
import { afterEach, describe, expect, it, vi } from "vitest";
import { ACCOUNT_NOT_REGISTERED_CODE, ACCOUNT_PENDING_APPROVAL_CODE, ApiClient, ApiError, isAccountNotRegisteredError, isAccountPendingApprovalError } from "./client";

afterEach(() => vi.unstubAllGlobals());

function respondWith(status: number, body: unknown) {
  const fetchMock = vi.fn().mockResolvedValue(
    new Response(JSON.stringify(body), {
      status,
      headers: { "Content-Type": "application/json" },
    }),
  );
  vi.stubGlobal("fetch", fetchMock);
  return fetchMock;
}
const client = () => new ApiClient("https://api.example.test");
const call = (m: ReturnType<typeof vi.fn>) => ({
  url: m.mock.calls[0]![0] as string,
  method: (m.mock.calls[0]![1] as RequestInit).method as string,
  body: JSON.parse((m.mock.calls[0]![1] as RequestInit).body as string),
});
const codeOf = (e: unknown) => ((e as ApiError).body as { code: string }).code;
const user = { id: "u1", name: "Alice", email: "a@x.test", avatar_url: null };

describe("attemptLoginCode", () => {
  it("returns a session", async () => {
    const f = respondWith(200, { token: "t", user });
    const r = await client().attemptLoginCode("a@x.test", "123456", "login");
    expect(r).toMatchObject({ kind: "session", token: "t", user: { id: "u1" } });
    expect(call(f)).toMatchObject({
      url: "https://api.example.test/auth/verify-code",
      method: "POST",
      body: { email: "a@x.test", code: "123456", intent: "login" },
    });
  });
  it("returns an mfa challenge", async () => {
    respondWith(200, { mfa_required: true, mfa_token: "m", expires_in: 300 });
    await expect(client().attemptLoginCode("a@x.test", "123456", "login")).resolves.toEqual({
      kind: "mfa",
      mfaToken: "m",
      expiresIn: 300,
    });
  });
  it("throws on a malformed answer", async () => {
    respondWith(200, { user });
    await expect(client().attemptLoginCode("a@x.test", "1", "login")).rejects.toThrow(/Malformed/);
    respondWith(200, { mfa_required: true, expires_in: 300 });
    await expect(client().attemptLoginCode("a@x.test", "1", "login")).rejects.toThrow(/Malformed/);
  });
  it("keeps the error code", async () => {
    respondWith(400, { error: "x", code: "invalid_code" });
    expect(codeOf(await client().attemptLoginCode("a@x.test", "1", "login").catch((e) => e))).toBe("invalid_code");
  });
});

describe("email code intent", () => {
  it("sendCode posts the intent with the email", async () => {
    const f = respondWith(200, { message: "Verification code sent" });
    await client().sendCode("a@x.test", "signup");
    expect(call(f)).toMatchObject({
      url: "https://api.example.test/auth/send-code",
      method: "POST",
      body: { email: "a@x.test", intent: "signup" },
    });
  });
  it("verifyCode posts the intent with the code", async () => {
    const f = respondWith(200, { token: "t", user });
    await client().verifyCode("a@x.test", "123456", "login");
    expect(call(f)).toMatchObject({
      url: "https://api.example.test/auth/verify-code",
      method: "POST",
      body: { email: "a@x.test", code: "123456", intent: "login" },
    });
  });
  it("recognises the account_pending_approval refusal only", async () => {
    respondWith(403, { error: "this account is waiting for approval", code: ACCOUNT_PENDING_APPROVAL_CODE });
    const refused = await client().sendCode("a@x.test", "login").catch((e) => e);
    expect(isAccountPendingApprovalError(refused)).toBe(true);
    expect(isAccountNotRegisteredError(refused)).toBe(false);

    respondWith(400, { error: "invalid", code: ACCOUNT_PENDING_APPROVAL_CODE });
    const wrongStatus = await client().verifyCode("a@x.test", "123456", "login").catch((e) => e);
    expect(isAccountPendingApprovalError(wrongStatus)).toBe(false);
  });
  it("recognises the account_not_registered refusal only", async () => {
    respondWith(403, { error: "this account is not registered to use the service", code: ACCOUNT_NOT_REGISTERED_CODE });
    const refused = await client().sendCode("a@x.test", "login").catch((e) => e);
    expect(isAccountNotRegisteredError(refused)).toBe(true);

    respondWith(403, { error: "this account is not active", code: "account_not_active" });
    const other = await client().sendCode("a@x.test", "login").catch((e) => e);
    expect(isAccountNotRegisteredError(other)).toBe(false);

    respondWith(400, { error: "invalid", code: ACCOUNT_NOT_REGISTERED_CODE });
    const wrongStatus = await client().sendCode("a@x.test", "login").catch((e) => e);
    expect(isAccountNotRegisteredError(wrongStatus)).toBe(false);
  });
});

describe("verifyMFALogin", () => {
  it("posts the token and code and returns the session", async () => {
    const f = respondWith(200, { token: "t", user });
    await expect(client().verifyMFALogin("m", "123456")).resolves.toMatchObject({ token: "t", user: { id: "u1" } });
    expect(call(f)).toMatchObject({
      url: "https://api.example.test/auth/mfa/verify",
      method: "POST",
      body: { mfa_token: "m", code: "123456" },
    });
  });
  it("keeps mfa_token_invalid and invalid_code", async () => {
    respondWith(401, { error: "x", code: "mfa_token_invalid" });
    expect(codeOf(await client().verifyMFALogin("m", "1").catch((e) => e))).toBe("mfa_token_invalid");
    respondWith(400, { error: "x", code: "invalid_code" });
    expect(codeOf(await client().verifyMFALogin("m", "1").catch((e) => e))).toBe("invalid_code");
  });
  it("throws on a malformed answer", async () => {
    respondWith(200, { token: "t" });
    await expect(client().verifyMFALogin("m", "1")).rejects.toThrow(/Malformed/);
  });
});

describe("error messages from a coded refusal", () => {
  it("shows the sentence in message when error holds a bare code", async () => {
    respondWith(409, { error: "query_timeout", message: "The table query took too long. Narrow the filters and retry." });
    const err = await client().sendCode("a@x.test", "login").catch((e: unknown) => e);
    expect(err).toBeInstanceOf(ApiError);
    expect((err as ApiError).message).toBe("The table query took too long. Narrow the filters and retry.");
    expect(((err as ApiError).body as { error: string }).error).toBe("query_timeout");
  });

  it("keeps a plain sentence in error as the message", async () => {
    respondWith(403, { error: "this account is waiting for approval", code: ACCOUNT_PENDING_APPROVAL_CODE });
    const err = await client().sendCode("a@x.test", "login").catch((e: unknown) => e);
    expect((err as ApiError).message).toBe("this account is waiting for approval");
  });
});
