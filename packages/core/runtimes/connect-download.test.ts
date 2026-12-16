// @vitest-environment node
import { describe, expect, it } from "vitest";
import {
  detectConnectTarget,
  parseConnectRelease,
  pickConnectDownload,
  type ConnectRelease,
} from "./connect-download";

const release: ConnectRelease = {
  version: "1.261216.70",
  platforms: [
    { os: "mac", arch: "arm64", signed: false, primary: "delegora-connect-1.261216.70-arm64.dmg" },
    { os: "mac", arch: "x64", signed: false, primary: "delegora-connect-1.261216.70-x64.dmg" },
    { os: "win", arch: "x64", signed: true, primary: "delegora-connect-1.261216.70-x64.exe" },
    { os: "win", arch: "arm64", signed: true, primary: "delegora-connect-1.261216.70-arm64.exe" },
    { os: "linux", arch: "x64", signed: false, primary: "delegora-connect-1.261216.70-x64.AppImage" },
    { os: "linux", arch: "arm64", signed: false, primary: "delegora-connect-1.261216.70-arm64.AppImage" },
  ],
};

const BASE = "https://delegora.io.vn/downloads/app";

describe("pickConnectDownload", () => {
  it.each([
    ["mac", "arm64", "delegora-connect-1.261216.70-arm64.dmg", false],
    ["mac", "x64", "delegora-connect-1.261216.70-x64.dmg", false],
    ["win", "x64", "delegora-connect-1.261216.70-x64.exe", true],
    ["win", "arm64", "delegora-connect-1.261216.70-arm64.exe", true],
    ["linux", "x64", "delegora-connect-1.261216.70-x64.AppImage", false],
    ["linux", "arm64", "delegora-connect-1.261216.70-arm64.AppImage", false],
  ] as const)("links the %s %s installer and reports signed=%s", (os, arch, file, signed) => {
    expect(pickConnectDownload(release, os, arch)).toEqual({
      os,
      arch,
      url: `${BASE}/${file}`,
      signed,
    });
  });

  it("returns null when the release could not be read", () => {
    expect(pickConnectDownload(null, "mac", "arm64")).toBeNull();
  });

  it("returns null when the release has no package for the platform", () => {
    const partial = { ...release, platforms: release.platforms.filter((p) => p.os !== "linux") };
    expect(pickConnectDownload(partial, "linux", "x64")).toBeNull();
  });

  it("returns null for a platform without a primary installer", () => {
    const missing = {
      ...release,
      platforms: release.platforms.map((p) => (p.os === "win" ? { ...p, primary: null } : p)),
    };
    expect(pickConnectDownload(missing, "win", "x64")).toBeNull();
  });

  it("refuses a file name that would leave the downloads directory", () => {
    const hostile = {
      ...release,
      platforms: release.platforms.map((p) =>
        p.os === "mac" && p.arch === "arm64" ? { ...p, primary: "../latest.yml" } : p,
      ),
    };
    expect(pickConnectDownload(hostile, "mac", "arm64")).toBeNull();
  });
});

describe("parseConnectRelease", () => {
  it("accepts a release.json as scripts/package.mjs writes it", () => {
    expect(parseConnectRelease(release)).toEqual(release);
  });

  it("treats a malformed or missing file as unavailable", () => {
    expect(parseConnectRelease(null)).toBeNull();
    expect(parseConnectRelease("<html>")).toBeNull();
    expect(parseConnectRelease({ version: "1.261216.70" })).toBeNull();
  });

  it("treats a missing signed flag as unsigned", () => {
    const parsed = parseConnectRelease({
      version: "1.261216.70",
      platforms: [{ os: "linux", arch: "x64", primary: "a.AppImage" }],
    });
    expect(parsed?.platforms[0]?.signed).not.toBe(true);
  });
});

describe("detectConnectTarget", () => {
  it("maps desktop browsers to the installer they can run", () => {
    expect(detectConnectTarget("Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) Safari/605.1.15")).toEqual({
      os: "mac",
      arch: "arm64",
    });
    expect(detectConnectTarget("Mozilla/5.0 (Windows NT 10.0; Win64; x64) Chrome/120.0")).toEqual({
      os: "win",
      arch: "x64",
    });
    expect(detectConnectTarget("Mozilla/5.0 (X11; Linux x86_64) Firefox/120.0")).toEqual({
      os: "linux",
      arch: "x64",
    });
  });

  it("returns null on phones and tablets, which have no installer", () => {
    expect(detectConnectTarget("Mozilla/5.0 (Linux; Android 14; Pixel 8) Chrome/120.0")).toBeNull();
    expect(detectConnectTarget("Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X)")).toBeNull();
  });
});
