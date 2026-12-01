import { describe, expect, it } from "vitest";
import { ApiError } from "../api/client";
import { isTrialExpiredError } from "./errors";

describe("isTrialExpiredError", () => {
  it("matches a 403 that carries the trial_expired code", () => {
    const error = new ApiError("expired", 403, "Forbidden", { code: "trial_expired" });
    expect(isTrialExpiredError(error)).toBe(true);
  });

  it("does not match another 403 code, another status, or a plain error", () => {
    expect(isTrialExpiredError(new ApiError("x", 403, "Forbidden", { code: "account_pending_approval" }))).toBe(false);
    expect(isTrialExpiredError(new ApiError("x", 401, "Unauthorized", { code: "trial_expired" }))).toBe(false);
    expect(isTrialExpiredError(new Error("network down"))).toBe(false);
    expect(isTrialExpiredError(undefined)).toBe(false);
  });
});
