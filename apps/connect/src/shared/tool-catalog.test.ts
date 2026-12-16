import { readFile } from "node:fs/promises";
import { describe, expect, it } from "vitest";
import { INSTALL_HOSTS, TOOLS, toolById } from "./tool-catalog";

const REPO = new URL("../../../../", import.meta.url);

async function readRepo(path: string): Promise<string> {
  return readFile(new URL(path, REPO), "utf8");
}

/** The executables the daemon probes: its default list plus the built-in runtimes. */
async function daemonCommands(): Promise<string[]> {
  const config = await readRepo("server/internal/daemon/config.go");
  const list = /defaultAgentCommandNames = append\(\[\]string\{([\s\S]*?)\}, agent\.BuiltinRuntimeCommands\(\)/.exec(config);
  if (!list) throw new Error("defaultAgentCommandNames not found in config.go");
  const names = [...list[1]!.matchAll(/"([^"]+)"/g)].map((m) => m[1]!);
  const builtins = await readRepo("server/pkg/agent/builtin_runtimes.go");
  return [...names, ...[...builtins.matchAll(/DefaultCommand:\s+"([^"]+)"/g)].map((m) => m[1]!)];
}

describe("tool catalog", () => {
  it("offers Claude Code, Codex, Antigravity and Kiro first, in that order", () => {
    const featured = TOOLS.filter((tool) => tool.featured).map((tool) => tool.id);
    expect(featured).toEqual(["claude", "codex", "antigravity", "kiro"]);
  });

  it("gives the featured tools their installer and sign-in commands", () => {
    expect(toolById("claude")).toMatchObject({
      command: "claude",
      login: ["auth", "login"],
      status: ["auth", "status"],
    });
    expect(toolById("codex")?.install.win32).toEqual({
      url: "https://chatgpt.com/codex/install.ps1",
      shell: "powershell",
    });
    expect(toolById("antigravity")).toMatchObject({ command: "agy" });
    expect(toolById("antigravity")?.status).toBeUndefined();
    expect(toolById("kiro")).toMatchObject({ command: "kiro-cli", status: ["whoami"] });
  });

  it("covers every command the daemon probes", async () => {
    const commands = await daemonCommands();
    const covered = new Set(TOOLS.map((tool) => tool.command));
    expect(commands.length).toBeGreaterThan(0);
    expect(commands.filter((command) => !covered.has(command))).toEqual([]);
  });

  it("uses one entry per id and per command", () => {
    expect(new Set(TOOLS.map((tool) => tool.id)).size).toBe(TOOLS.length);
    expect(new Set(TOOLS.map((tool) => tool.command)).size).toBe(TOOLS.length);
  });

  it("only installs from HTTPS on a vendor host", () => {
    for (const tool of TOOLS) {
      for (const step of Object.values(tool.install)) {
        const url = new URL(step.url);
        expect(url.protocol, tool.id).toBe("https:");
        expect(INSTALL_HOSTS, tool.id).toContain(url.hostname);
      }
    }
  });

  it("links only to HTTPS guides", () => {
    for (const tool of TOOLS) {
      if (tool.docsUrl) expect(new URL(tool.docsUrl).protocol, tool.id).toBe("https:");
    }
  });
});

describe("installers verified on Linux", () => {
  it("runs Antigravity's installer with bash, because it needs bash features", () => {
    expect(toolById("antigravity")?.install.linux?.shell).toBe("bash");
  });

  it("offers an install only for the candidates verified on Linux", () => {
    for (const id of ["droid", "copilot"]) {
      const install = toolById(id)?.install ?? {};
      expect(install.linux, id).toBeDefined();
      expect(install.darwin, id).toBeUndefined();
      expect(install.win32, id).toBeUndefined();
    }
  });
});
