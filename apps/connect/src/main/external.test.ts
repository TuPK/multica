import { describe, expect, it } from "vitest";
import { safeExternalUrl } from "./external";

describe("safeExternalUrl", () => {
  it("allows https addresses", () => {
    expect(safeExternalUrl("https://app.example.invalid/device?code=AB")).toBe("https://app.example.invalid/device?code=AB");
  });

  it("refuses anything else", () => {
    expect(safeExternalUrl("http://app.example.invalid")).toBeNull();
    expect(safeExternalUrl("file:///etc/passwd")).toBeNull();
    expect(safeExternalUrl("javascript:alert(1)")).toBeNull();
    expect(safeExternalUrl(42)).toBeNull();
    expect(safeExternalUrl("not a url")).toBeNull();
  });
});
