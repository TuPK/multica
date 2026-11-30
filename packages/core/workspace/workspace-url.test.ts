import { describe, expect, it } from "vitest";
import { workspaceUrlHost } from "./workspace-url";

describe("workspaceUrlHost", () => {
  it("returns the host of a full app URL", () => {
    expect(workspaceUrlHost("https://delegora.example.com")).toBe(
      "delegora.example.com",
    );
  });

  it("ignores scheme, path, and trailing slash", () => {
    expect(workspaceUrlHost("https://delegora.example.com/")).toBe(
      "delegora.example.com",
    );
    expect(workspaceUrlHost("http://delegora.example.com/app/onboarding")).toBe(
      "delegora.example.com",
    );
  });

  it("preserves a non-default port", () => {
    expect(workspaceUrlHost("https://my.host:3000")).toBe("my.host:3000");
  });

  it("accepts a bare host without a scheme", () => {
    expect(workspaceUrlHost("delegora.example.com")).toBe("delegora.example.com");
    expect(workspaceUrlHost("delegora.example.com/path")).toBe(
      "delegora.example.com",
    );
  });

  it("falls back to the brand host when no app URL is configured", () => {
    expect(workspaceUrlHost("")).toBe("app.delegora.io.vn");
    expect(workspaceUrlHost("   ")).toBe("app.delegora.io.vn");
    expect(workspaceUrlHost(null)).toBe("app.delegora.io.vn");
    expect(workspaceUrlHost(undefined)).toBe("app.delegora.io.vn");
  });
});
