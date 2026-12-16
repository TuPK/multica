import { describe, expect, it } from "vitest";
import type { CliRun, CliRunOptions } from "./cli";
import { interpreterFor, isAllowedInstall, setUpTool, setUpTools, type ToolDeps } from "./install";
import type { ToolState } from "../shared/ipc";
import { TOOLS, toolById, type Tool } from "../shared/tool-catalog";

// A home folder and temp folder with a space and non-ASCII letters, as on a real machine.
const SCRIPT_PATH = "/tmp/Nguyễn Văn A/delegora install/claude-install.sh";

interface Fake {
  deps: ToolDeps;
  runs: { file: string; args: string[] }[];
  downloads: string[];
  installed: Set<string>;
}

/** Fake system. `replies` gives the exit code for each command, keyed by "file args". */
function fakeDeps(options: {
  installed?: string[];
  download?: "ok" | "fail";
  replies?: Record<string, number | "wait">;
  installAdds?: string[];
  platform?: "darwin" | "linux" | "win32";
}): Fake {
  const installed = new Set(options.installed ?? []);
  const runs: { file: string; args: string[] }[] = [];
  const downloads: string[] = [];
  const deps: ToolDeps = {
    platform: options.platform ?? "linux",
    async download(url) {
      downloads.push(url);
      if (options.download === "fail") throw new Error("HTTP 503");
      return Buffer.from("#!/bin/sh\n");
    },
    async saveScript() {
      return SCRIPT_PATH;
    },
    async run(file: string, args: string[], opts: CliRunOptions): Promise<CliRun> {
      runs.push({ file, args });
      const key = `${file} ${args.join(" ")}`;
      const reply = options.replies?.[key] ?? 0;
      if (reply === "wait") {
        await new Promise<void>((resolve) => opts.signal?.addEventListener("abort", () => resolve(), { once: true }));
        return { code: -1, stdout: "", stderr: "" };
      }
      if (file === "sh" || file === "bash" || file === "powershell.exe") {
        for (const id of options.installAdds ?? []) installed.add(id);
      }
      return { code: reply, stdout: "", stderr: reply ? "boom" : "" };
    },
    async detect() {
      return [...installed];
    },
  };
  return { deps, runs, downloads, installed };
}

const claude = toolById("claude")!;
const antigravity = toolById("antigravity")!;

describe("setUpTool", () => {
  it("installs, then signs in, and reports each step", async () => {
    const fake = fakeDeps({
      installAdds: ["claude"],
      replies: { "claude auth status": 1, "claude auth login": 0 },
    });
    const states: [ToolState, string?][] = [];

    const result = await setUpTool(claude, fake.deps, (s, d) => states.push([s, d]), new AbortController().signal);

    expect(result).toBe("ready");
    expect(states.map(([s]) => s)).toEqual(["installing", "needs_login", "ready"]);
    expect(fake.downloads).toEqual(["https://claude.ai/install.sh"]);
    expect(fake.runs).toEqual([
      { file: "bash", args: [SCRIPT_PATH] },
      { file: "claude", args: ["auth", "status"] },
      { file: "claude", args: ["auth", "login"] },
    ]);
  });

  it("does not download or run anything when the download fails", async () => {
    const fake = fakeDeps({ download: "fail" });
    const states: ToolState[] = [];

    const result = await setUpTool(claude, fake.deps, (s) => states.push(s), new AbortController().signal);

    expect(result).toBe("failed");
    expect(states).toEqual(["installing", "failed"]);
    expect(fake.runs).toEqual([]);
  });

  it("fails when the installer exits 0 but the tool is still not found", async () => {
    const fake = fakeDeps({ installAdds: [] });
    const states: ToolState[] = [];

    const result = await setUpTool(claude, fake.deps, (s) => states.push(s), new AbortController().signal);

    expect(result).toBe("failed");
    expect(states.at(-1)).toBe("failed");
  });

  it("treats a tool without a status command as signed in once its login exits 0", async () => {
    const fake = fakeDeps({ installAdds: ["antigravity"], replies: { "agy login": 0 } });
    const states: ToolState[] = [];

    const result = await setUpTool(antigravity, fake.deps, (s) => states.push(s), new AbortController().signal);

    expect(result).toBe("ready");
    expect(states).toEqual(["installing", "needs_login", "ready"]);
  });

  it("skips the installer when the tool is already found and signed in", async () => {
    const fake = fakeDeps({ installed: ["claude"], replies: { "claude auth status": 0 } });

    const result = await setUpTool(claude, fake.deps, () => {}, new AbortController().signal);

    expect(result).toBe("ready");
    expect(fake.downloads).toEqual([]);
  });

  it("stops the running step on abort and ends as missing", async () => {
    const fake = fakeDeps({ replies: { "bash /tmp/Nguyễn Văn A/delegora install/claude-install.sh": "wait" } });
    const controller = new AbortController();
    setTimeout(() => controller.abort(), 10);
    const states: ToolState[] = [];

    const result = await setUpTool(claude, fake.deps, (s) => states.push(s), controller.signal);

    expect(result).toBe("missing");
    expect(states.at(-1)).toBe("missing");
  });

  it("refuses an installer that is not HTTPS on a vendor host", async () => {
    const fake = fakeDeps({});
    const evil: Tool = {
      ...claude,
      install: { linux: { url: "http://claude.ai/install.sh", shell: "sh" } },
    };

    const result = await setUpTool(evil, fake.deps, () => {}, new AbortController().signal);

    expect(result).toBe("failed");
    expect(fake.downloads).toEqual([]);
  });

  it("passes a script path with spaces and non-ASCII letters to the interpreter unchanged", async () => {
    const fake = fakeDeps({ installAdds: ["claude"], replies: { "claude auth status": 0 } });

    await setUpTool(claude, fake.deps, () => {}, new AbortController().signal);

    expect(fake.runs[0]).toEqual({ file: "bash", args: [SCRIPT_PATH] });
  });
});

describe("setUpTools", () => {
  it("runs the next tool after one fails", async () => {
    const fake = fakeDeps({
      download: "fail",
      installAdds: ["antigravity"],
      replies: { "agy login": 0 },
    });
    const seen: string[] = [];

    const results = await setUpTools([claude, antigravity], fake.deps, (id) => seen.push(id), new AbortController().signal);

    expect(results.get("claude")).toBe("failed");
    expect(results.get("antigravity")).toBe("failed");
    expect(seen).toContain("antigravity");
  });
});

describe("interpreterFor", () => {
  it("runs PowerShell with a bypass policy for one script file", () => {
    expect(interpreterFor({ url: "https://claude.ai/install.ps1", shell: "powershell" }, "C:\\x y\\a.ps1")).toEqual({
      file: "powershell.exe",
      args: ["-NoProfile", "-ExecutionPolicy", "Bypass", "-File", "C:\\x y\\a.ps1"],
    });
  });
});

describe("isAllowedInstall", () => {
  it("accepts HTTPS on the vendor hosts only", () => {
    expect(isAllowedInstall({ url: "https://claude.ai/install.sh", shell: "bash" })).toBe(true);
    expect(isAllowedInstall({ url: "http://claude.ai/install.sh", shell: "bash" })).toBe(false);
    expect(isAllowedInstall({ url: "https://claude.ai.evil.example/install.sh", shell: "bash" })).toBe(false);
    expect(isAllowedInstall({ url: "not a url", shell: "sh" })).toBe(false);
  });

  it("accepts every installer in the catalog", () => {
    for (const tool of TOOLS) {
      for (const step of Object.values(tool.install)) {
        expect(isAllowedInstall(step!), tool.id).toBe(true);
      }
    }
  });
});
