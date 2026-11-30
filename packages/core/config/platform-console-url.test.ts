// @vitest-environment node
import { describe, expect, it, vi } from "vitest";
import {
  DEFAULT_PLATFORM_CONSOLE_URL,
  canAccessPlatformConsole,
  normalizePlatformConsoleOrigin,
  resolvePlatformConsoleUrl,
} from "./platform-console-url";

describe("canAccessPlatformConsole", () => {
  it("allows only explicit boolean true", () => {
    expect(canAccessPlatformConsole({ is_platform_staff: true })).toBe(true);
    expect(canAccessPlatformConsole({ is_platform_staff: false })).toBe(false);
    expect(canAccessPlatformConsole(null)).toBe(false);
    expect(canAccessPlatformConsole(undefined)).toBe(false);
    expect(
      canAccessPlatformConsole({
        is_platform_staff: "true" as unknown as boolean,
      }),
    ).toBe(false);
  });
});

describe("normalizePlatformConsoleOrigin", () => {
  it("normalizes http/https origins without paths or queries", () => {
    expect(normalizePlatformConsoleOrigin("https://platform.delegora.io.vn/")).toBe(
      "https://platform.delegora.io.vn",
    );
    expect(normalizePlatformConsoleOrigin("  http://localhost:30001  ")).toBe(
      "http://localhost:30001",
    );
  });

  it("rejects non-http schemes, paths, queries, fragments, and credentials", () => {
    expect(normalizePlatformConsoleOrigin("javascript:alert(1)")).toBeNull();
    expect(normalizePlatformConsoleOrigin("https://platform.delegora.io.vn/admin")).toBeNull();
    expect(normalizePlatformConsoleOrigin("https://platform.delegora.io.vn?next=1")).toBeNull();
    expect(normalizePlatformConsoleOrigin("https://user@platform.delegora.io.vn")).toBeNull();
    expect(normalizePlatformConsoleOrigin("")).toBeNull();
    expect(normalizePlatformConsoleOrigin(null)).toBeNull();
  });
});

describe("resolvePlatformConsoleUrl", () => {
  it("prefers valid configuredUrl from backend config", () => {
    expect(
      resolvePlatformConsoleUrl({
        configuredUrl: "https://console.custom.example/",
        currentOrigin: "http://localhost:30000",
        appUrl: "http://localhost:30000",
      }),
    ).toBe("https://console.custom.example");
  });

  it("ignores unsafe configuredUrl and falls back to origin derivation", () => {
    expect(
      resolvePlatformConsoleUrl({
        configuredUrl: "javascript:alert(1)",
        currentOrigin: "https://app.delegora.io.vn",
      }),
    ).toBe("https://platform.delegora.io.vn");
  });

  it("derives production platform origin from app. or api. host", () => {
    expect(
      resolvePlatformConsoleUrl({ currentOrigin: "https://app.delegora.io.vn" }),
    ).toBe("https://platform.delegora.io.vn");
    expect(
      resolvePlatformConsoleUrl({ currentOrigin: "https://api.delegora.io.vn" }),
    ).toBe("https://platform.delegora.io.vn");
  });

  it("derives localhost/IP origin with port 30001", () => {
    expect(
      resolvePlatformConsoleUrl({ currentOrigin: "http://localhost:30000" }),
    ).toBe("http://localhost:30001");
    expect(
      resolvePlatformConsoleUrl({ currentOrigin: "http://127.0.0.1:30000" }),
    ).toBe("http://127.0.0.1:30001");
    expect(
      resolvePlatformConsoleUrl({ currentOrigin: "http://10.70.39.196:30000" }),
    ).toBe("http://10.70.39.196:30001");
  });

  it("falls back to appUrl when currentOrigin is missing (e.g. Electron file://)", () => {
    expect(
      resolvePlatformConsoleUrl({
        currentOrigin: "file://",
        appUrl: "https://app.delegora.io.vn",
      }),
    ).toBe("https://platform.delegora.io.vn");
  });

  it("prefers non-loopback appUrl over localhost browser origin and non-loopback browser over localhost appUrl", () => {
    vi.stubGlobal("window", { location: { origin: "http://localhost:3000" } });
    try {
      expect(resolvePlatformConsoleUrl({ appUrl: "https://app.delegora.io.vn" })).toBe(
        "https://platform.delegora.io.vn",
      );
      vi.stubGlobal("window", { location: { origin: "https://app.delegora.io.vn" } });
      expect(resolvePlatformConsoleUrl({ appUrl: "http://localhost:3000" })).toBe(
        "https://platform.delegora.io.vn",
      );
    } finally {
      vi.unstubAllGlobals();
    }
  });

  it("falls back to localhost:30001 when no candidate origin is available", () => {
    expect(resolvePlatformConsoleUrl({})).toBe(DEFAULT_PLATFORM_CONSOLE_URL);
  });
});
