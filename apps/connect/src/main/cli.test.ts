import { chmod, mkdir, mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { afterEach, beforeEach, describe, expect, it } from "vitest";
import {
  cliEnv,
  createCliRunner,
  ensureCli,
  installedCliPath,
  isNewerRelease,
  parseReleaseVersion,
  readCliVersion,
} from "./cli";

describe("release versions", () => {
  it("parses 1.YYMMDD.M with or without a v prefix", () => {
    expect(parseReleaseVersion("1.261216.54")).toEqual([1, 261216, 54]);
    expect(parseReleaseVersion("v1.261216.54")).toEqual([1, 261216, 54]);
  });

  it("rejects dev builds and git-describe output", () => {
    expect(parseReleaseVersion("dev")).toBeNull();
    expect(parseReleaseVersion("v1.261216.54-3-gabc1234")).toBeNull();
    expect(parseReleaseVersion("")).toBeNull();
  });

  it("orders releases by their numbers, not their text", () => {
    expect(isNewerRelease("1.261217.1", "1.261216.54")).toBe(true);
    expect(isNewerRelease("1.261216.100", "1.261216.99")).toBe(true);
    expect(isNewerRelease("1.261216.54", "1.261216.54")).toBe(false);
    expect(isNewerRelease("dev", "1.261216.54")).toBe(false);
  });
});

describe("cliEnv", () => {
  it("puts the user's local bin first so AI tools installed there are found", () => {
    const env = cliEnv("/home/x/Nguyễn Văn A", { PATH: "/usr/bin:/bin" });
    const first = env.PATH!.split(process.platform === "win32" ? ";" : ":")[0];
    expect(first).toBe(join("/home/x/Nguyễn Văn A", ".local", "bin"));
    expect(env.PATH).toContain("/usr/bin");
  });
});

describe.skipIf(process.platform === "win32")("CLI binary on disk", () => {
  let root: string;

  beforeEach(async () => {
    // A directory with a space and a non-ASCII letter, like a real user name.
    root = await mkdtemp(join(tmpdir(), "delegora connect Nguyễn-"));
  });

  afterEach(async () => {
    await rm(root, { recursive: true, force: true });
  });

  /** A shell script that reports `version` for --version, or exits 1 when `version` is null. */
  async function fakeCli(path: string, version: string | null): Promise<string> {
    await mkdir(join(path, ".."), { recursive: true });
    const report =
      version === null
        ? "exit 1"
        : `echo "delegora ${version} (commit: abc1234, built: 2026-12-16T00:00:00Z)"; exit 0`;
    const body = [
      "#!/bin/sh",
      'if [ "$1" = "--version" ]; then',
      `  ${report}`,
      "fi",
      'if [ "$1" = "echo-arg" ]; then printf "%s\\n" "$2"; fi',
      'if [ "$1" = "print-lines" ]; then printf "one\\ntwo\\nthree"; fi',
      'if [ "$1" = "sleep" ]; then sleep 5; fi',
      "exit 0",
      "",
    ].join("\n");
    await writeFile(path, body);
    await chmod(path, 0o755);
    return path;
  }

  it("copies the packaged CLI when none is installed, under a home with spaces and non-ASCII letters", async () => {
    const bundled = await fakeCli(join(root, "bundled", "delegora"), "1.261216.54");
    const home = join(root, "Nguyễn Văn A");

    const target = await ensureCli(bundled, home);

    expect(target).toBe(installedCliPath(home));
    expect(await readCliVersion(target)).toBe("1.261216.54");
  });

  it("replaces an older installed copy", async () => {
    const bundled = await fakeCli(join(root, "bundled", "delegora"), "1.261216.54");
    const home = join(root, "home");
    await fakeCli(installedCliPath(home), "1.261215.10");

    const target = await ensureCli(bundled, home);

    expect(await readCliVersion(target)).toBe("1.261216.54");
  });

  it("keeps a newer installed copy, which the daemon may have updated itself", async () => {
    const bundled = await fakeCli(join(root, "bundled", "delegora"), "1.261216.54");
    const home = join(root, "home");
    const installed = await fakeCli(installedCliPath(home), "1.261217.3");
    const before = await readFile(installed, "utf8");

    const target = await ensureCli(bundled, home);

    expect(target).toBe(installed);
    expect(await readFile(target, "utf8")).toBe(before);
  });

  it("replaces an installed copy that cannot report its version", async () => {
    const bundled = await fakeCli(join(root, "bundled", "delegora"), "1.261216.54");
    const home = join(root, "home");
    await fakeCli(installedCliPath(home), null);

    const target = await ensureCli(bundled, home);

    expect(await readCliVersion(target)).toBe("1.261216.54");
  });

  it("passes arguments through without a shell", async () => {
    const bin = await fakeCli(join(root, "delegora"), "1.261216.54");
    const run = createCliRunner(bin, process.env);

    const result = await run(["echo-arg", "a b/Nguyễn Văn A"]);

    expect(result.code).toBe(0);
    expect(result.stdout.trim()).toBe("a b/Nguyễn Văn A");
  });

  it("reports each stdout line as it arrives and returns the exit code", async () => {
    const bin = await fakeCli(join(root, "delegora"), "1.261216.54");
    const run = createCliRunner(bin, process.env);
    const lines: string[] = [];

    const result = await run(["print-lines"], { onLine: (line) => lines.push(line) });

    expect(lines).toEqual(["one", "two", "three"]);
    expect(result.code).toBe(0);
  });

  it("stops the process when the signal aborts", async () => {
    const bin = await fakeCli(join(root, "delegora"), "1.261216.54");
    const run = createCliRunner(bin, process.env);
    const controller = new AbortController();
    const started = Date.now();
    setTimeout(() => controller.abort(), 100);

    const result = await run(["sleep"], { signal: controller.signal });

    expect(result.code).toBe(-1);
    expect(Date.now() - started).toBeLessThan(4000);
  });
});
