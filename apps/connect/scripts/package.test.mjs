import { describe, expect, it } from "vitest";
import {
  TARGETS,
  assembleRelease,
  builderArgs,
  isSigned,
  notarizationConfigured,
  withoutEmptyValues,
} from "./package.mjs";

const VERSION = "1.261216.70";

// The file each target's build would produce, as build() records in release-entry.json.
function entryFor(target, overrides = {}) {
  const files = [
    ...target.exts.map((ext) => `delegora-connect-${VERSION}-${target.arch}.${ext}`),
    target.manifest,
  ];
  return { os: target.os, arch: target.arch, version: VERSION, signed: false, files, ...overrides };
}

describe("TARGETS", () => {
  it("lists the six packages of every release, with the feed names the app reads", () => {
    expect(TARGETS.map((t) => `${t.os}-${t.arch}`)).toEqual([
      "mac-arm64",
      "mac-x64",
      "win-x64",
      "win-arm64",
      "linux-x64",
      "linux-arm64",
    ]);
    expect(TARGETS.map((t) => t.manifest)).toEqual([
      "latest-mac.yml",
      "latest-x64-mac.yml",
      "latest.yml",
      "latest-arm64.yml",
      "latest-linux.yml",
      "latest-linux-arm64.yml",
    ]);
  });
});

describe("withoutEmptyValues", () => {
  it("drops variables set to an empty string, so electron-builder treats them as unset", () => {
    // An empty CSC_LINK secret reaches electron-builder as "", which it resolves to the project directory.
    expect(withoutEmptyValues({ CSC_LINK: "", APPLE_ID: "x", PATH: "/bin" })).toEqual({ APPLE_ID: "x", PATH: "/bin" });
  });
});

describe("isSigned", () => {
  const notarized = { APPLE_ID: "a", APPLE_APP_SPECIFIC_PASSWORD: "p", APPLE_TEAM_ID: "t" };

  it("never reports Linux as signed", () => {
    expect(isSigned("linux", { CSC_LINK: "cert", ...notarized })).toBe(false);
  });

  it("signs Windows when a certificate is set", () => {
    expect(isSigned("win", { CSC_LINK: "cert" })).toBe(true);
    expect(isSigned("win", {})).toBe(false);
  });

  it("needs a certificate and notarization credentials on macOS", () => {
    expect(isSigned("mac", { CSC_LINK: "cert", ...notarized })).toBe(true);
    expect(isSigned("mac", { CSC_LINK: "cert" })).toBe(false);
    expect(isSigned("mac", notarized)).toBe(false);
  });

  it("accepts the App Store Connect API key as notarization credentials", () => {
    expect(
      notarizationConfigured({ APPLE_API_KEY: "k", APPLE_API_KEY_ID: "id", APPLE_API_ISSUER: "iss" }),
    ).toBe(true);
    expect(notarizationConfigured({ APPLE_API_KEY: "k" })).toBe(false);
  });
});

describe("builderArgs", () => {
  const base = { version: VERSION, outDir: "/out/mac-arm64" };

  it("ad-hoc signs macOS when no certificate is set", () => {
    const args = builderArgs({ os: "mac", arch: "arm64", ...base }, {});
    expect(args).toEqual([
      "--mac",
      "--arm64",
      "--publish",
      "never",
      `-c.extraMetadata.version=${VERSION}`,
      "-c.directories.output=/out/mac-arm64",
      "-c.mac.identity=-",
    ]);
  });

  it("leaves signing to the certificate when one is set", () => {
    const args = builderArgs({ os: "mac", arch: "x64", ...base }, { CSC_LINK: "cert" });
    expect(args).not.toContain("-c.mac.identity=-");
    expect(args).toContain("--x64");
  });

  it("maps Windows and Linux to their builder flags", () => {
    expect(builderArgs({ os: "win", arch: "x64", ...base }, {})[0]).toBe("--win");
    expect(builderArgs({ os: "linux", arch: "arm64", ...base }, {})[0]).toBe("--linux");
  });
});

describe("assembleRelease", () => {
  const complete = () => TARGETS.map((t) => entryFor(t));

  it("accepts a complete release and picks the installer each page links to", () => {
    const { errors, release } = assembleRelease(complete(), VERSION);
    expect(errors).toEqual([]);
    expect(release.version).toBe(VERSION);
    const primary = Object.fromEntries(release.platforms.map((p) => [`${p.os}-${p.arch}`, p.primary]));
    expect(primary["mac-arm64"]).toBe(`delegora-connect-${VERSION}-arm64.dmg`);
    expect(primary["win-x64"]).toBe(`delegora-connect-${VERSION}-x64.exe`);
    expect(primary["linux-arm64"]).toBe(`delegora-connect-${VERSION}-arm64.AppImage`);
  });

  it("records the signed flag per platform", () => {
    const entries = complete().map((e) => (e.os === "win" ? { ...e, signed: true } : e));
    const { release } = assembleRelease(entries, VERSION);
    expect(release.platforms.filter((p) => p.signed).map((p) => p.os)).toEqual(["win", "win"]);
  });

  it("reports a missing platform", () => {
    const entries = complete().filter((e) => !(e.os === "linux" && e.arch === "arm64"));
    expect(assembleRelease(entries, VERSION).errors).toContain("missing linux-arm64");
  });

  it("reports a missing package type and a missing feed", () => {
    const entries = complete().map((e) =>
      e.os === "linux" && e.arch === "x64"
        ? { ...e, files: e.files.filter((f) => !f.endsWith(".deb")) }
        : e.os === "win" && e.arch === "arm64"
          ? { ...e, files: e.files.filter((f) => f !== "latest-arm64.yml") }
          : e,
    );
    const { errors } = assembleRelease(entries, VERSION);
    expect(errors).toContain("linux-x64 has no .deb");
    expect(errors).toContain("win-arm64 has no latest-arm64.yml");
  });

  it("refuses builds made for another version", () => {
    const entries = complete().map((e, i) => (i === 0 ? { ...e, version: "1.261216.69" } : e));
    expect(assembleRelease(entries, VERSION).errors).toEqual([
      `mac-arm64 was built for 1.261216.69, not ${VERSION}`,
    ]);
  });

  it("rejects a target that is not part of the release", () => {
    const entries = [...complete(), { os: "linux", arch: "ia32", version: VERSION, files: [] }];
    expect(assembleRelease(entries, VERSION).errors).toContain("unknown target linux-ia32");
  });
});
