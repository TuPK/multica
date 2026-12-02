// @vitest-environment node
import { afterEach, describe, expect, it, vi } from "vitest";
import { setLanguage } from "../i18n";
import { vi as viDictionary } from "../i18n/vi";
import {
  getApiErrorMessage,
  getApprovalErrorMessage,
  getLegalHoldErrorMessage,
  getLimitOverrideErrorMessage,
  getMemberChangeErrorMessage,
  getPaymentAccountErrorMessage,
  getTenantPolicyErrorMessage,
  PlatformApiError,
  platformFetch,
  platformFetchText,
} from "./client";

function mockFetch(response: Response) {
  const fn = vi.fn<typeof fetch>().mockResolvedValue(response);
  vi.stubGlobal("fetch", fn);
  return fn;
}

function json(status: number, body: unknown) {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

async function catchError(promise: Promise<unknown>): Promise<PlatformApiError> {
  try {
    await promise;
  } catch (err) {
    expect(err).toBeInstanceOf(PlatformApiError);
    return err as PlatformApiError;
  }
  throw new Error("expected platformFetch to reject");
}

afterEach(() => {
  vi.unstubAllGlobals();
});

describe("platformFetch request", () => {
  it("calls the path under /api/platform with same-origin credentials", async () => {
    const fn = mockFetch(json(200, { ok: true }));
    await platformFetch("/tenants?q=acme");
    const [url, init] = fn.mock.calls[0]!;
    expect(url).toBe("/api/platform/tenants?q=acme");
    expect(init?.credentials).toBe("same-origin");
    expect(new Headers(init?.headers).get("Accept")).toBe("application/json");
  });

  it("sends a body as JSON with a content type, and no body otherwise", async () => {
    const fn = mockFetch(json(200, {}));
    await platformFetch("/workspaces/1/status", { method: "POST", body: { status: "suspended", reason: "abuse" } });
    const [, withBody] = fn.mock.calls[0]!;
    expect(withBody?.method).toBe("POST");
    expect(withBody?.body).toBe(JSON.stringify({ status: "suspended", reason: "abuse" }));
    expect(new Headers(withBody?.headers).get("Content-Type")).toBe("application/json");

    fn.mockResolvedValue(json(200, {}));
    await platformFetch("/overview");
    const [, withoutBody] = fn.mock.calls[1]!;
    expect(withoutBody?.body).toBeUndefined();
    expect(new Headers(withoutBody?.headers).has("Content-Type")).toBe(false);
  });

  it("does not set a cookie or credential header itself", async () => {
    const fn = mockFetch(json(200, {}));
    await platformFetch("/overview", { headers: { "X-Test": "1" } });
    const headers = new Headers(fn.mock.calls[0]![1]?.headers);
    expect(headers.has("Cookie")).toBe(false);
    expect(headers.has("Authorization")).toBe(false);
    expect(headers.get("X-Test")).toBe("1");
  });
});

describe("platformFetch response", () => {
  it("returns the decoded JSON body", async () => {
    mockFetch(json(200, { user_id: "u1", role: "admin" }));
    await expect(platformFetch("/me")).resolves.toEqual({ user_id: "u1", role: "admin" });
  });

  it("returns null for an empty 204 answer", async () => {
    mockFetch(new Response(null, { status: 204 }));
    await expect(platformFetch("/auth/logout", { method: "POST" })).resolves.toBeNull();
  });

  it("throws a 2xx body that is not JSON as malformed_response", async () => {
    mockFetch(new Response("<html></html>", { status: 200 }));
    const err = await catchError(platformFetch("/me"));
    expect(err.status).toBe(200);
    expect(err.code).toBe("malformed_response");
  });
});

describe("platformFetch error mapping", () => {
  it("maps status, code and message from the error body", async () => {
    mockFetch(json(400, { error: "the last active administrator cannot be removed", code: "last_admin" }));
    const err = await catchError(platformFetch("/staff/u1", { method: "DELETE" }));
    expect(err.status).toBe(400);
    expect(err.code).toBe("last_admin");
    expect(err.message).toBe("the last active administrator cannot be removed");
    expect(err.name).toBe("PlatformApiError");
  });

  it("uses a null code when the body has none", async () => {
    mockFetch(json(500, { error: "internal error" }));
    const err = await catchError(platformFetch("/overview"));
    expect(err.status).toBe(500);
    expect(err.code).toBeNull();
    expect(err.message).toBe("internal error");
  });

  it("ignores a code that is not a string", async () => {
    mockFetch(json(400, { error: "bad", code: 7 }));
    const err = await catchError(platformFetch("/overview"));
    expect(err.code).toBeNull();
  });

  it("maps a plain-text 404 to a null code and a generic message", async () => {
    mockFetch(new Response("404 page not found\n", { status: 404 }));
    const err = await catchError(platformFetch("/me"));
    expect(err.status).toBe(404);
    expect(err.code).toBeNull();
    expect(err.message).toBe("Request failed with status 404");
  });

  it("maps an error body that is a JSON scalar or null", async () => {
    for (const body of ["null", "7", '"text"']) {
      mockFetch(new Response(body, { status: 502 }));
      const err = await catchError(platformFetch("/overview"));
      expect(err.status).toBe(502);
      expect(err.code).toBeNull();
    }
  });

  it("maps an empty error body", async () => {
    mockFetch(new Response(null, { status: 403 }));
    const err = await catchError(platformFetch("/overview"));
    expect(err.status).toBe(403);
    expect(err.code).toBeNull();
    expect(err.details).toEqual({});
  });

  it("captures extra error body fields in details and defaults to an empty object", async () => {
    const plain = new PlatformApiError(400, "bad", "bad request");
    expect(plain.details).toEqual({});

    mockFetch(
      json(409, {
        error: "a price increase needs notice before it takes effect",
        code: "price_notice_too_short",
        min_effective_from: "2026-12-20T00:00:00Z",
      }),
    );
    const err = await catchError(platformFetch("/plans/pro/price-changes", { method: "POST", body: {} }));
    expect(err.status).toBe(409);
    expect(err.code).toBe("price_notice_too_short");
    expect(err.details).toEqual({ min_effective_from: "2026-12-20T00:00:00Z" });

    mockFetch(
      json(400, {
        error: "prices change only through a scheduled price change",
        code: "price_field_via_schedule",
        fields: ["seat_price_month", "seat_price_year"],
      }),
    );
    const fieldErr = await catchError(platformFetch("/plans/pro", { method: "PUT", body: {} }));
    expect(fieldErr.details).toEqual({ fields: ["seat_price_month", "seat_price_year"] });
  });

  it("returns 202 Accepted JSON responses and captures deletion conflict details", async () => {
    mockFetch(json(202, { request_id: "dr-1", state: "pending" }));
    await expect(
      platformFetch("/workspaces/ws-1/delete-now", {
        method: "POST",
        body: { reason: "cleanup", confirm: "acme" },
      }),
    ).resolves.toEqual({ request_id: "dr-1", state: "pending" });

    mockFetch(
      json(409, {
        error: "the account is the only owner of a workspace with other members",
        code: "sole_owner_unresolved",
        workspace_ids: ["ws-1", "ws-2"],
      }),
    );
    const err = await catchError(platformFetch("/users/u-1/delete-now", { method: "POST", body: {} }));
    expect(err.status).toBe(409);
    expect(err.code).toBe("sole_owner_unresolved");
    expect(err.details).toEqual({ workspace_ids: ["ws-1", "ws-2"] });
    expect(getApiErrorMessage(err, "fallback")).toBe(
      "the account is the only owner of a workspace with other members",
    );
    expect(getApiErrorMessage("unknown", "fallback")).toBe("fallback");
  });

  it("maps member change error codes to specific guidance", () => {
    expect(
      getMemberChangeErrorMessage(
        new PlatformApiError(409, "owner_role_immutable", "raw"),
        "fallback",
      ),
    ).toMatch(/owner role/i);
    expect(
      getMemberChangeErrorMessage(
        new PlatformApiError(409, "cannot_change_own_role", "raw"),
        "fallback",
      ),
    ).toMatch(/own role/i);
    expect(
      getMemberChangeErrorMessage(
        new PlatformApiError(409, "user_is_staff", "raw"),
        "fallback",
      ),
    ).toMatch(/staff/i);
    expect(
      getMemberChangeErrorMessage(
        new PlatformApiError(400, "member_role_invalid", "raw"),
        "fallback",
      ),
    ).toMatch(/admin, member, or viewer/i);
    expect(
      getMemberChangeErrorMessage(
        new PlatformApiError(409, "sole_owner", "raw"),
        "fallback",
      ),
    ).toMatch(/sole owner/i);
    expect(
      getMemberChangeErrorMessage(
        new PlatformApiError(400, "other_code", "Server said no"),
        "fallback",
      ),
    ).toBe("Server said no");
  });

  it("maps limit override error codes to clear guidance", () => {
    expect(
      getLimitOverrideErrorMessage(
        new PlatformApiError(400, "limit_gate_invalid", "raw"),
        "fallback",
      ),
    ).toMatch(/valid plan limit gate/i);
    expect(
      getLimitOverrideErrorMessage(
        new PlatformApiError(400, "limit_value_invalid", "raw"),
        "fallback",
      ),
    ).toMatch(/non-negative/i);
    expect(
      getLimitOverrideErrorMessage(
        new PlatformApiError(400, "reason_required", "raw"),
        "fallback",
      ),
    ).toMatch(/reason/i);
    expect(
      getLimitOverrideErrorMessage(
        new PlatformApiError(400, "other_code", "Raw server error"),
        "fallback",
      ),
    ).toBe("Raw server error");
  });

  it("reads plain text responses and X-Next-Cursor in platformFetchText", async () => {
    const fn = mockFetch(
      new Response("id,action\nae-1,staff.added\n", {
        status: 200,
        headers: {
          "Content-Type": "text/csv",
          "X-Next-Cursor": "cur-next",
        },
      }),
    );

    const result = await platformFetchText("/audit-events/export?format=csv", {
      accept: "text/csv",
    });

    expect(result).toEqual({
      text: "id,action\nae-1,staff.added\n",
      contentType: "text/csv",
      nextCursor: "cur-next",
    });
    expect(new Headers(fn.mock.calls[0]?.[1]?.headers).get("Accept")).toBe("text/csv");

    fn.mockResolvedValueOnce(json(400, { error: "range exceeds 31 days", code: "invalid_range" }));
    const err = await catchError(platformFetchText("/audit-events/export"));
    expect(err.code).toBe("invalid_range");
    expect(err.message).toBe("range exceeds 31 days");
  });

  it("maps tenant policy, approval, and legal hold errors cleanly", () => {
    expect(
      getTenantPolicyErrorMessage(
        new PlatformApiError(402, "plan_feature_unavailable", "raw"),
        "fallback",
      ),
    ).toMatch(/workspace policies/i);
    expect(
      getTenantPolicyErrorMessage(
        new PlatformApiError(409, "policy_version_conflict", "raw"),
        "fallback",
      ),
    ).toMatch(/changed since it was read/i);

    expect(
      getApprovalErrorMessage(
        new PlatformApiError(409, "approver_must_differ", "the approver must differ from the requester"),
        "fallback",
      ),
    ).toBe("the approver must differ from the requester");
    expect(
      getApprovalErrorMessage(
        new PlatformApiError(409, "approver_unavailable", "raw"),
        "fallback",
      ),
    ).toMatch(/two active system administrators/i);

    expect(
      getLegalHoldErrorMessage(
        new PlatformApiError(409, "legal_hold_exists", "raw"),
        "fallback",
      ),
    ).toMatch(/already covers/i);
  });
});

describe("getPaymentAccountErrorMessage", () => {
  const codes = [
    "invalid_payment_account",
    "reason_required",
    "reason_has_account",
    "second_approver_required",
    "approval_required",
    "already_approved",
    "verification_required",
    "already_verified",
    "no_verification_code",
    "verification_expired",
    "second_confirmer_required",
    "not_pending_activation",
    "not_retirable",
    "stale_version",
    "account_unreadable",
    "conflict",
    "payment_key_not_configured",
  ];

  afterEach(() => setLanguage("en"));

  it("gives each code its own message in English, never the raw server text", () => {
    const messages = codes.map((code) =>
      getPaymentAccountErrorMessage(new PlatformApiError(409, code, "raw server text"), "fallback"),
    );
    expect(new Set(messages).size).toBe(codes.length);
    for (const message of messages) {
      expect(message).not.toBe("raw server text");
      expect(message).not.toBe("fallback");
    }
  });

  it("gives each code a Vietnamese message that differs from the English one", () => {
    const english = codes.map((code) =>
      getPaymentAccountErrorMessage(new PlatformApiError(409, code, "raw"), "fallback"),
    );
    setLanguage("vi");
    codes.forEach((code, i) => {
      const message = getPaymentAccountErrorMessage(new PlatformApiError(409, code, "raw"), "fallback");
      expect(message).not.toBe(english[i]);
      expect(viDictionary[english[i] as string]).toBe(message);
    });
  });

  it("falls back to the server message for an unknown code and to the fallback for a non-API error", () => {
    expect(getPaymentAccountErrorMessage(new PlatformApiError(500, "new_code", "server says"), "fallback")).toBe(
      "server says",
    );
    expect(getPaymentAccountErrorMessage("boom", "fallback")).toBe("fallback");
  });
});
