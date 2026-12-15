// @vitest-environment node
import { describe, expect, it } from "vitest";
import { RESERVED_SLUGS } from "../paths/reserved-slugs";
import { managedMachineReadyForFastPath, simpleWorkspaceDraft } from "./onboarding";

const SLUG_RE = /^[a-z0-9]+(?:-[a-z0-9]+)*$/;

describe("simpleWorkspaceDraft", () => {
  it("strips Vietnamese diacritics and yields a valid slug", () => {
    const draft = simpleWorkspaceDraft("Nguyễn Văn Đạt", 0);
    expect(draft.slug).toBe("nguyen-van-dat");
    expect(draft.slug).toMatch(SLUG_RE);
    expect(draft.name).toBe("Nguyễn Văn Đạt");
    expect(draft.issuePrefix).toMatch(/^[A-Z0-9]{1,10}$/);
  });

  it("adds a suffix on later attempts", () => {
    const first = simpleWorkspaceDraft("Lan Anh", 0);
    const second = simpleWorkspaceDraft("Lan Anh", 1);
    const third = simpleWorkspaceDraft("Lan Anh", 2);

    expect(first.slug).toBe("lan-anh");
    expect(second.slug).not.toBe(first.slug);
    expect(second.slug).toMatch(/^lan-anh-/);
    expect(second.slug).toMatch(SLUG_RE);
    expect(third.slug).not.toBe(second.slug);
    expect(third.slug).toMatch(SLUG_RE);
  });

  it("avoids reserved slugs", () => {
    for (const reserved of ["Admin", "Delegora", "Home", "Login"]) {
      const draft0 = simpleWorkspaceDraft(reserved, 0);
      const draft1 = simpleWorkspaceDraft(reserved, 1);
      expect(RESERVED_SLUGS.has(draft0.slug)).toBe(false);
      expect(RESERVED_SLUGS.has(draft1.slug)).toBe(false);
      expect(draft0.slug).toMatch(SLUG_RE);
      expect(draft1.slug).toMatch(SLUG_RE);
    }
  });
});

describe("managedMachineReadyForFastPath", () => {
  it.each(["running", "preparing"] as const)("takes the fast path when the machine is %s", (status) => {
    expect(managedMachineReadyForFastPath({ status })).toBe(true);
  });

  it.each(["unavailable", "failed"] as const)("keeps the connect step when the machine is %s", (status) => {
    expect(managedMachineReadyForFastPath({ status })).toBe(false);
  });
});
