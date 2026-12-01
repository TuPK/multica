import { describe, expect, it } from "vitest";
import { ApiError } from "./api/client";
import { createQueryClient } from "./query-client";

type RetryFn = (failureCount: number, error: unknown) => boolean;

function retryPolicy(): RetryFn {
  const retry = createQueryClient().getDefaultOptions().queries?.retry;
  if (typeof retry !== "function") throw new Error("query retry policy is not a function");
  return retry as RetryFn;
}

describe("query retry policy", () => {
  it("retries a failed read once", () => {
    const retry = retryPolicy();
    expect(retry(0, new Error("boom"))).toBe(true);
    expect(retry(1, new Error("boom"))).toBe(false);
  });

  it("never retries a trial refusal, so a refused account does not repeat the same 403", () => {
    const retry = retryPolicy();
    const refused = new ApiError("expired", 403, "Forbidden", { code: "trial_expired" });
    expect(retry(0, refused)).toBe(false);
  });
});
