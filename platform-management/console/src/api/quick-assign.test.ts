import { describe, expect, it } from "vitest";
import { PlatformApiError } from "./client";
import { isTenantConflict, quickAssignStep } from "./quick-assign";

describe("quickAssignStep", () => {
  it("assigns after a plain confirmation when the subject has no tenant", () => {
    expect(quickAssignStep(null, "tenant-a")).toBe("assign");
    expect(quickAssignStep(undefined, "tenant-a")).toBe("assign");
    expect(quickAssignStep("", "tenant-a")).toBe("assign");
  });

  it("asks before moving a subject that belongs to another tenant", () => {
    expect(quickAssignStep("tenant-b", "tenant-a")).toBe("move");
  });

  it("does nothing when the subject already belongs to the target tenant", () => {
    expect(quickAssignStep("tenant-a", "tenant-a")).toBe("already");
  });
});

describe("isTenantConflict", () => {
  it("matches a 409 with the expected code", () => {
    const err = new PlatformApiError(409, "user_in_other_tenant", "conflict");
    expect(isTenantConflict(err, "user_in_other_tenant")).toBe(true);
  });

  it("does not match another code or status", () => {
    const wrongCode = new PlatformApiError(409, "workspace_in_other_tenant", "conflict");
    const wrongStatus = new PlatformApiError(500, "user_in_other_tenant", "boom");
    expect(isTenantConflict(wrongCode, "user_in_other_tenant")).toBe(false);
    expect(isTenantConflict(wrongStatus, "user_in_other_tenant")).toBe(false);
  });

  it("does not match errors that are not API errors", () => {
    expect(isTenantConflict(new Error("user_in_other_tenant"), "user_in_other_tenant")).toBe(false);
    expect(isTenantConflict(null, "user_in_other_tenant")).toBe(false);
  });
});
