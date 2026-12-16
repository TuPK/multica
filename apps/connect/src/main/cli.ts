import { execFile, type ChildProcess } from "node:child_process";
import { chmod, copyFile, mkdir, rename, rm } from "node:fs/promises";
import { delimiter, dirname, join } from "node:path";

/** Name of the delegora executable on this platform. */
export const CLI_FILE_NAME = process.platform === "win32" ? "delegora.exe" : "delegora";

/** Where the app keeps its copy of the CLI. Every daemon action runs this file. */
export function installedCliPath(homeDir: string): string {
  return join(homeDir, ".delegora", "bin", CLI_FILE_NAME);
}

/**
 * Parses a release version ("1.261216.54" or "v1.261216.54") into its three
 * numbers. Any other string, including "dev" and git-describe output, is null.
 */
export function parseReleaseVersion(raw: string): [number, number, number] | null {
  const match = /^v?(\d+)\.(\d+)\.(\d+)$/.exec(raw.trim());
  if (!match) return null;
  return [Number(match[1]), Number(match[2]), Number(match[3])];
}

/** True when `a` is a newer release than `b`. Unparseable input is never newer. */
export function isNewerRelease(a: string, b: string): boolean {
  const left = parseReleaseVersion(a);
  const right = parseReleaseVersion(b);
  if (!left || !right) return false;
  for (let i = 0; i < 3; i++) {
    if (left[i] !== right[i]) return left[i] > right[i];
  }
  return false;
}

/**
 * Reads the version a CLI binary reports. `delegora --version` prints
 * "delegora <version> (commit: …)" on its first line. Null when the file is
 * missing, cannot run, or reports no release version.
 */
export async function readCliVersion(path: string): Promise<string | null> {
  const output = await execText(path, ["--version"], 10_000);
  if (output === null) return null;
  const firstLine = output.split(/\r?\n/, 1)[0] ?? "";
  const fields = firstLine.trim().split(/\s+/);
  if (fields[0] !== "delegora" || fields.length < 2) return null;
  return parseReleaseVersion(fields[1]!) ? fields[1]! : null;
}

function execText(file: string, args: string[], timeoutMs: number): Promise<string | null> {
  return new Promise((resolve) => {
    execFile(file, args, { timeout: timeoutMs, windowsHide: true }, (error, stdout) => {
      resolve(error ? null : stdout);
    });
  });
}

/**
 * Makes sure ~/.delegora/bin holds a CLI at least as new as the one packaged
 * with the app, and returns its path. A missing or unreadable copy is replaced.
 * A copy that is newer than the packaged one is kept: the daemon may have
 * updated itself.
 */
export async function ensureCli(bundledPath: string, homeDir: string): Promise<string> {
  const target = installedCliPath(homeDir);
  await mkdir(dirname(target), { recursive: true });

  const installed = await readCliVersion(target);
  const bundled = await readCliVersion(bundledPath);
  const keepInstalled =
    installed !== null && (bundled === null || !isNewerRelease(bundled, installed));
  if (keepInstalled) return target;

  // Copy beside the target and rename, so a half-written file never sits at the
  // path the daemon runs from.
  const staging = `${target}.new`;
  await copyFile(bundledPath, staging);
  if (process.platform !== "win32") await chmod(staging, 0o755);
  await rm(target, { force: true });
  await rename(staging, target);
  return target;
}

/**
 * PATH for CLI child processes. A GUI app started from the Dock or the Start
 * menu does not inherit the user's shell PATH, but AI tools install into
 * ~/.local/bin and the daemon must find them there.
 */
export function cliEnv(homeDir: string, base: NodeJS.ProcessEnv = process.env): NodeJS.ProcessEnv {
  const extra = [join(homeDir, ".local", "bin")];
  if (process.platform !== "win32") extra.push("/usr/local/bin");
  const current = base.PATH ?? base.Path ?? "";
  const env: NodeJS.ProcessEnv = { ...base };
  // Windows keeps one PATH variable under any casing; keep only the canonical one.
  delete env.Path;
  env.PATH = [...extra, current].filter(Boolean).join(delimiter);
  return env;
}

export interface CliRunOptions {
  /** Called once per complete line of stdout, as the process writes it. */
  onLine?: (line: string) => void;
  signal?: AbortSignal;
  /** Text written to the process's stdin, for prompts the CLI asks. */
  stdin?: string;
}

export interface CliRun {
  /** Exit code. -1 when the run was aborted before the process exited. */
  code: number;
  stdout: string;
  stderr: string;
}

export type CliRunner = (args: string[], options?: CliRunOptions) => Promise<CliRun>;

/**
 * Returns a function that runs the CLI at `cliPath` with `args`. It uses
 * execFile without a shell, so arguments with spaces or non-ASCII letters reach
 * the CLI unchanged. A non-zero exit resolves with its code instead of
 * rejecting, so callers decide what a failure means.
 */
export function createCliRunner(cliPath: string, env: NodeJS.ProcessEnv): CliRunner {
  return (args, options) => runProcess(cliPath, args, env, options);
}

/**
 * Runs `file` with `args` and no shell, the way createCliRunner does. `file`
 * is a path, or a bare command name that the PATH in `env` resolves.
 */
export function runProcess(
  file: string,
  args: string[],
  env: NodeJS.ProcessEnv,
  options: CliRunOptions = {},
): Promise<CliRun> {
  return new Promise<CliRun>((resolve) => {
    let stdout = "";
    let stderr = "";
    let pending = "";
    let child: ChildProcess;
    try {
      child = execFile(file, args, { env, windowsHide: true, maxBuffer: 16 * 1024 * 1024 });
    } catch (error) {
      resolve({ code: -1, stdout: "", stderr: String(error) });
      return;
    }

    child.stdout?.setEncoding("utf8");
    child.stdout?.on("data", (chunk: string) => {
      stdout += chunk;
      if (!options.onLine) return;
      pending += chunk;
      let newline = pending.indexOf("\n");
      while (newline !== -1) {
        options.onLine(pending.slice(0, newline).replace(/\r$/, ""));
        pending = pending.slice(newline + 1);
        newline = pending.indexOf("\n");
      }
    });
    child.stderr?.setEncoding("utf8");
    child.stderr?.on("data", (chunk: string) => {
      stderr += chunk;
    });

    if (options.stdin !== undefined && child.stdin) {
      child.stdin.end(options.stdin);
    } else {
      child.stdin?.end();
    }

    let settled = false;
    const finish = (code: number) => {
      if (settled) return;
      settled = true;
      options.signal?.removeEventListener("abort", onAbort);
      if (pending && options.onLine) options.onLine(pending);
      resolve({ code, stdout, stderr });
    };
    // An abort answers at once. A child can leave a grandchild holding its
    // stdout open, and 'close' would then wait for that grandchild too.
    const onAbort = () => {
      child.kill();
      finish(-1);
    };
    if (options.signal?.aborted) onAbort();
    options.signal?.addEventListener("abort", onAbort, { once: true });

    child.on("close", (code) => finish(code ?? -1));
    child.on("error", (error) => {
      stderr += String(error);
      finish(-1);
    });
  });
}
