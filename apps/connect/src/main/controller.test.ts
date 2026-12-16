import { describe, expect, it } from "vitest";
import type { CliRun, CliRunner, CliRunOptions } from "./cli";
import { Controller, originOf, type ControllerOptions } from "./controller";
import type { ToolDeps } from "./install";
import type { AppSettings } from "./settings";

type Reply = Partial<CliRun> & { lines?: string[]; wait?: boolean };

/** A managed CLI that answers by its arguments. Unlisted commands succeed with no output. */
function fakeCli(replies: Record<string, Reply>) {
  const calls: string[] = [];
  const run: CliRunner = async (args: string[], options?: CliRunOptions) => {
    const key = args.join(" ");
    calls.push(key);
    const reply = replies[key] ?? {};
    for (const line of reply.lines ?? []) options?.onLine?.(line);
    if (reply.wait) {
      await new Promise<void>((resolve) => options?.signal?.addEventListener("abort", () => resolve(), { once: true }));
      return { code: -1, stdout: "", stderr: "" };
    }
    return { code: reply.code ?? 0, stdout: reply.stdout ?? "", stderr: reply.stderr ?? "" };
  };
  return { run, calls };
}

/** A system where nothing is installed yet and installers always work. */
function fakeTools(installAdds: string[] = [], download: "ok" | "fail" = "ok"): ToolDeps {
  const installed = new Set<string>();
  return {
    platform: "linux",
    async download() {
      if (download === "fail") throw new Error("HTTP 503");
      return Buffer.from("#!/bin/sh\n");
    },
    async saveScript() {
      return "/tmp/Nguyễn Văn A/install.sh";
    },
    async run(file) {
      if (file === "bash" || file === "sh") for (const id of installAdds) installed.add(id);
      return { code: 0, stdout: "", stderr: "" };
    },
    async detect() {
      return [...installed];
    },
  };
}

function controllerWith(options: {
  cli?: Record<string, Reply>;
  tools?: ToolDeps;
  settings?: AppSettings;
}) {
  const cli = fakeCli(options.cli ?? {});
  const saved: AppSettings[] = [];
  const applied: AppSettings[] = [];
  const opened: string[] = [];
  const controller = new Controller({
    locale: "en",
    run: cli.run,
    toolDeps: options.tools ?? fakeTools(),
    bundledVersion: "1.261216.54",
    loadSettings: async () => options.settings ?? { autoUpdate: true, startAtLogin: true },
    saveSettings: async (s) => {
      saved.push(s);
    },
    applySettings: async (s) => {
      applied.push(s);
    },
    openExternal: (url) => opened.push(url),
  } satisfies ControllerOptions);
  return { controller, cli, saved, applied, opened };
}

const SIGNED_OUT = { "auth status": { stderr: "Not authenticated. Run 'delegora login' to authenticate." } };
const SIGNED_IN = { "auth status": { stderr: "Server:  https://app.example.invalid\nUser:    Test User (user@example.invalid)\nToken:   mul_abc..." } };
const DAEMON_STOPPED = { "daemon status --output json": { stdout: JSON.stringify({ status: "stopped" }) } };

describe("Controller.start", () => {
  it("shows the sign-in screen when no account is signed in", async () => {
    const { controller } = controllerWith({ cli: { ...SIGNED_OUT, ...DAEMON_STOPPED } });
    await controller.start();
    expect(controller.snapshot.screen).toBe("sign_in");
    expect(controller.snapshot.signIn.phase).toBe("idle");
  });

  it("shows the tools screen with the account when already signed in", async () => {
    const { controller } = controllerWith({ cli: { ...SIGNED_IN, ...DAEMON_STOPPED } });
    await controller.start();
    expect(controller.snapshot.screen).toBe("tools");
    expect(controller.snapshot.signIn).toEqual({ phase: "done", name: "Test User", email: "user@example.invalid" });
  });

  it("marks a tool already found on this computer as ready", async () => {
    const { controller } = controllerWith({
      cli: {
        ...SIGNED_IN,
        ...DAEMON_STOPPED,
        "daemon probe-runtimes": { stdout: JSON.stringify({ provider_summary: { claude: 1 } }) },
      },
    });
    await controller.start();
    const claude = controller.snapshot.tools.find((tool) => tool.id === "claude");
    expect(claude?.state).toBe("ready");
    expect(controller.snapshot.tools.find((tool) => tool.id === "codex")?.state).toBe("missing");
  });
});

describe("Controller sign-in", () => {
  it("shows the code, then moves to the tools screen once signed in", async () => {
    const { controller } = controllerWith({
      cli: {
        ...SIGNED_OUT,
        ...DAEMON_STOPPED,
        "login --output json": {
          lines: [
            JSON.stringify({ event: "device_code", url: "https://app.example.invalid/device?code=ABCD-EFGH", code: "ABCD-EFGH", expires_in: 900 }),
            JSON.stringify({ event: "signed_in", name: "Test User", email: "user@example.invalid" }),
          ],
        },
      },
    });
    await controller.start();

    await controller.startSignIn();

    expect(controller.snapshot.signIn).toEqual({ phase: "done", name: "Test User", email: "user@example.invalid" });
    expect(controller.snapshot.screen).toBe("tools");
    expect(controller.snapshot.appOrigin).toBe("https://app.example.invalid");
    expect(controller.snapshot.busy).toBe(false);
  });

  it("reports a failed sign-in and stays on the sign-in screen", async () => {
    const { controller } = controllerWith({
      cli: {
        ...SIGNED_OUT,
        ...DAEMON_STOPPED,
        "login --output json": { lines: [JSON.stringify({ event: "error", message: "the sign-in code expired" })], code: 1 },
      },
    });
    await controller.start();

    await controller.startSignIn();

    expect(controller.snapshot.signIn).toEqual({ phase: "failed", error: "the sign-in code expired" });
    expect(controller.snapshot.screen).toBe("sign_in");
  });
});

describe("Controller tools and daemon", () => {
  it("installs the chosen tool, then starts the daemon and shows the status screen", async () => {
    const { controller, cli } = controllerWith({
      cli: {
        ...SIGNED_IN,
        ...DAEMON_STOPPED,
        "claude auth status": { code: 1 },
        // Once the installer has run, the daemon's probe finds the tool.
        "daemon probe-runtimes": { stdout: JSON.stringify({ provider_summary: { claude: 1 } }) },
      },
      tools: fakeTools(["claude"]),
    });
    await controller.start();

    await controller.setUpTools(["claude"]);

    expect(controller.snapshot.tools.find((tool) => tool.id === "claude")?.state).toBe("ready");
    expect(controller.snapshot.screen).toBe("status");
    expect(cli.calls).toEqual(expect.arrayContaining(["config set allow_no_agents true", "daemon start", "daemon autostart enable"]));
  });

  it("keeps going to the status screen when a tool fails to install", async () => {
    const { controller, cli } = controllerWith({ cli: { ...SIGNED_IN, ...DAEMON_STOPPED }, tools: fakeTools([], "fail") });
    await controller.start();

    await controller.setUpTools(["claude"]);

    expect(controller.snapshot.tools.find((tool) => tool.id === "claude")?.state).toBe("missing");
    expect(controller.snapshot.screen).toBe("status");
    expect(cli.calls).toContain("daemon start");
  });

  it("starts the daemon without any tool", async () => {
    const { controller, cli } = controllerWith({ cli: { ...SIGNED_IN, ...DAEMON_STOPPED } });
    await controller.start();

    await controller.setUpTools([]);

    expect(cli.calls).toContain("config set allow_no_agents true");
    expect(controller.snapshot.screen).toBe("status");
  });

  it("explains that a busy daemon will update later", async () => {
    const { controller } = controllerWith({
      cli: {
        ...SIGNED_IN,
        "daemon status --output json": { stdout: JSON.stringify({ status: "running", cli_version: "1.261215.1", active_task_count: 2 }) },
      },
    });
    await controller.start();

    await controller.setUpTools([]);

    expect(controller.snapshot.notice).toBe("Busy with work; will update later");
  });

  it("reports the daemon's version and a waiting update", async () => {
    const { controller } = controllerWith({
      cli: {
        ...SIGNED_IN,
        "daemon status --output json": {
          stdout: JSON.stringify({ status: "running", cli_version: "1.261216.54", active_task_count: 0, update_available: "v1.261217.10" }),
        },
      },
    });
    await controller.start();
    expect(controller.snapshot.daemon).toEqual({
      running: true,
      busy: false,
      version: "1.261216.54",
      updateAvailable: "v1.261217.10",
    });
  });
});

describe("Controller settings", () => {
  it("saves the switch, applies it, and changes the daemon's automatic update", async () => {
    const { controller, cli, saved, applied } = controllerWith({ cli: { ...SIGNED_IN, ...DAEMON_STOPPED } });
    await controller.start();

    await controller.setSetting("autoUpdate", false);

    expect(saved).toEqual([{ autoUpdate: false, startAtLogin: true }]);
    expect(applied).toEqual([{ autoUpdate: false, startAtLogin: true }]);
    expect(cli.calls).toContain("config set disable_auto_update true");
    expect(controller.snapshot.settings).toEqual({ autoUpdate: false, startAtLogin: true });
  });

  it("runs the CLI update from the Update button", async () => {
    const { controller, cli } = controllerWith({ cli: { ...SIGNED_IN, ...DAEMON_STOPPED } });
    await controller.start();

    await controller.updateDaemon();

    expect(cli.calls).toContain("update");
    expect(controller.snapshot.busy).toBe(false);
  });
});

describe("Controller cancel", () => {
  it("ends a sign-in that was cancelled", async () => {
    const { controller } = controllerWith({
      cli: { ...SIGNED_OUT, ...DAEMON_STOPPED, "login --output json": { wait: true } },
    });
    await controller.start();

    const running = controller.startSignIn();
    controller.cancel();
    await running;

    expect(controller.snapshot.signIn.phase).toBe("failed");
    expect(controller.snapshot.busy).toBe(false);
  });
});

describe("originOf", () => {
  it("keeps the origin of an https sign-in address only", () => {
    expect(originOf("https://app.example.invalid/device?code=X")).toBe("https://app.example.invalid");
    expect(originOf("http://app.example.invalid/device")).toBeNull();
    expect(originOf("not a url")).toBeNull();
  });
});
