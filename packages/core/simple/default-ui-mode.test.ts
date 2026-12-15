import { describe, expect, it } from "vitest";
import { defaultUiMode } from "./default-ui-mode";

describe("defaultUiMode", () => {
  it.each(["teacher", "real_estate", "healthcare", "shop_owner", "accountant", "writer"])(
    "preselects the simple interface for %s",
    (role) => {
      expect(defaultUiMode(role)).toBe("simple");
    },
  );

  it.each(["engineer", "designer", "product", "research", "ops", "founder", "other"])(
    "preselects the full interface for %s",
    (role) => {
      expect(defaultUiMode(role)).toBe("full");
    },
  );

  it("preselects the full interface when there is no role", () => {
    expect(defaultUiMode(null)).toBe("full");
    expect(defaultUiMode(undefined)).toBe("full");
    expect(defaultUiMode("")).toBe("full");
  });
});
