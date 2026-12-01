// @vitest-environment node
import { describe, expect, it } from "vitest";
import { ApiError } from "@/lib/api-error";
import { isAccountNotRegisteredError, isAccountPendingApprovalError, mapAuthError, signupWebUrl } from "./auth-error";

const t = (key: string) => `t:${key}`;

describe("mapAuthError", () => {
  it("maps structured MFA and session error codes without inspecting English messages", () => {
    expect(
      mapAuthError(
        new ApiError("400 Bad Request", 400, { code: "invalid_code", error: "wrong" }),
        "fallback",
        t,
      ),
    ).toBe("t:mfa.invalid_code");

    expect(
      mapAuthError(
        new ApiError("401 Unauthorized", 401, { code: "mfa_token_invalid" }),
        "fallback",
        t,
      ),
    ).toBe("t:mfa.token_invalid");

    expect(
      mapAuthError(
        new ApiError("401 Unauthorized", 401, { code: "mfa_token_failed" }),
        "fallback",
        t,
      ),
    ).toBe("t:mfa.token_failed");

    expect(
      mapAuthError(
        new ApiError("401 Unauthorized", 401, { code: "session_revoked" }),
        "fallback",
        t,
      ),
    ).toBe("t:reasons.session_revoked");

    expect(
      mapAuthError(
        new ApiError("403 Forbidden", 403, { code: "account_suspended" }),
        "fallback",
        t,
      ),
    ).toBe("t:reasons.account_suspended");
  });

  it("maps 429 and 400 status codes without reading body.error English text", () => {
    expect(
      mapAuthError(new ApiError("429 Too Many Requests", 429), "fallback", t),
    ).toBe("t:verify.rate_limited");
    expect(
      mapAuthError(
        new ApiError("400 Bad Request", 400, { error: "some server text" }),
        "fallback",
        t,
      ),
    ).toBe("t:verify.invalid_code");
  });

  it("falls back cleanly for unrecognized ApiErrors and maps network errors", () => {
    expect(
      mapAuthError(new ApiError("500 Server Error", 500), "fallback", t),
    ).toBe("fallback");
    expect(mapAuthError(new TypeError("Network request failed"), "fallback", t)).toBe(
      "t:verify.network",
    );
  });
});

describe("account_not_registered", () => {
  it("maps the code to the translated not-registered message", () => {
    expect(
      mapAuthError(
        new ApiError("this account is not registered to use the service", 403, undefined, "account_not_registered"),
        "fallback",
        t,
      ),
    ).toBe("t:login.account_not_registered");
  });

  it("recognises only the 403 with that code", () => {
    expect(
      isAccountNotRegisteredError(new ApiError("x", 403, { code: "account_not_registered" })),
    ).toBe(true);
    expect(
      isAccountNotRegisteredError(new ApiError("x", 400, { code: "account_not_registered" })),
    ).toBe(false);
    expect(
      isAccountNotRegisteredError(new ApiError("x", 403, { code: "account_not_active" })),
    ).toBe(false);
    expect(isAccountNotRegisteredError(new Error("x"))).toBe(false);
  });
});

describe("signupWebUrl", () => {
  it("points at the web sign-up page and drops trailing slashes", () => {
    expect(signupWebUrl("https://app.example.test/")).toBe("https://app.example.test/signup");
    expect(signupWebUrl("https://app.example.test")).toBe("https://app.example.test/signup");
  });

  it("returns null when the web URL is not configured", () => {
    expect(signupWebUrl(undefined)).toBeNull();
    expect(signupWebUrl("")).toBeNull();
  });
});

describe("account_pending_approval", () => {
  it("maps the code to the translated waiting message", () => {
    expect(
      mapAuthError(
        new ApiError("this account is waiting for approval", 403, undefined, "account_pending_approval"),
        "fallback",
        t,
      ),
    ).toBe("t:login.account_pending_approval");
  });

  it("recognises only the 403 with that code", () => {
    expect(isAccountPendingApprovalError(new ApiError("x", 403, { code: "account_pending_approval" }))).toBe(true);
    expect(isAccountPendingApprovalError(new ApiError("x", 400, { code: "account_pending_approval" }))).toBe(false);
    expect(isAccountPendingApprovalError(new ApiError("x", 403, { code: "account_not_registered" }))).toBe(false);
  });
});
