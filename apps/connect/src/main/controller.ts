import type { ConnectState, DaemonView, SettingsView, ToolState, ToolView } from "../shared/ipc";
import { format, type Locale } from "../shared/locale";
import { STRINGS } from "../shared/strings";
import { TOOLS, type Tool } from "../shared/tool-catalog";
import { signIn, signOut, type DeviceCode } from "./auth";
import type { CliRunner } from "./cli";
import { detectTools } from "./detect";
import { daemonHealth, ensureDaemon } from "./daemon";
import { setUpTools, type ToolDeps } from "./install";
import { setDaemonAutoUpdate, updateDaemonNow } from "./updates";
import type { AppSettings } from "./settings";

export interface ControllerOptions {
  locale: Locale;
  /** Runs the managed CLI. */
  run: CliRunner;
  /** System access for tool installs. */
  toolDeps: ToolDeps;
  /** The CLI version packaged with the app. The daemon should run this one. */
  bundledVersion: string;
  loadSettings(): Promise<AppSettings>;
  saveSettings(settings: AppSettings): Promise<void>;
  /** Applies the switches the app itself owns: start at login and app updates. */
  applySettings(settings: AppSettings): Promise<void>;
  openExternal(url: string): void;
}

const INITIAL_DAEMON: DaemonView = { running: false, busy: false, version: null, updateAvailable: null };

/**
 * Holds what the app shows and runs each step the user asks for. Steps report
 * through `subscribe`, and every step that can fail records its message in
 * `error` rather than throwing into the renderer.
 */
export class Controller {
  private state: ConnectState;
  private readonly listeners = new Set<(state: ConnectState) => void>();
  private abort: AbortController | null = null;

  constructor(private readonly options: ControllerOptions) {
    this.state = {
      locale: options.locale,
      screen: "sign_in",
      signIn: { phase: "idle" },
      tools: toolViews(new Set()),
      daemon: INITIAL_DAEMON,
      settings: { autoUpdate: true, startAtLogin: true },
      appOrigin: null,
      error: null,
      notice: null,
      busy: false,
    };
  }

  get snapshot(): ConnectState {
    return this.state;
  }

  subscribe(listener: (state: ConnectState) => void): () => void {
    this.listeners.add(listener);
    return () => this.listeners.delete(listener);
  }

  private set(patch: Partial<ConnectState>): void {
    this.state = { ...this.state, ...patch };
    for (const listener of this.listeners) listener(this.state);
  }

  private fail(error: unknown): void {
    const message = error instanceof Error ? error.message : String(error);
    this.set({ error: format(STRINGS[this.state.locale].errorPrefix, { message }), busy: false });
  }

  /** Reads the saved settings and the sign-in, and chooses the first screen. */
  async start(): Promise<void> {
    const settings = await this.options.loadSettings();
    const account = await this.checkAccount();
    await this.detect();
    this.set({
      settings: settingsView(settings),
      screen: account ? "tools" : "sign_in",
      signIn: account ? { phase: "done", ...account } : { phase: "idle" },
    });
    await this.refresh();
  }

  /** Signs in with a device code. Resolves when the sign-in ends. */
  async startSignIn(): Promise<void> {
    if (this.state.busy) return;
    const controller = this.begin();
    this.set({ signIn: { phase: "waiting" }, error: null });
    try {
      const account = await signIn(
        this.options.run,
        (code: DeviceCode) => {
          this.set({ signIn: { phase: "waiting", url: code.url, code: code.code }, appOrigin: originOf(code.url) });
        },
        controller.signal,
      );
      this.set({ signIn: { phase: "done", ...account }, screen: "tools" });
      await this.detect();
    } catch (error) {
      this.set({ signIn: { phase: "failed", error: error instanceof Error ? error.message : String(error) } });
    } finally {
      this.end();
    }
  }

  /**
   * Installs the chosen tools that are missing, then starts the daemon. An empty
   * list only starts the daemon, because the daemon runs without any tool.
   */
  async setUpTools(ids: string[]): Promise<void> {
    if (this.state.busy) return;
    const controller = this.begin();
    const chosen = TOOLS.filter((tool) => ids.includes(tool.id));
    this.set({ error: null, notice: null });
    try {
      await setUpTools(
        chosen,
        this.options.toolDeps,
        (id, state, detail) => this.updateTool(id, state, detail),
        controller.signal,
      );
      if (controller.signal.aborted) return;
      await this.detect();
      const setup = await ensureDaemon(this.options.run, this.options.bundledVersion);
      if (setup === "busy") {
        this.set({ notice: STRINGS[this.state.locale].connectionBusy });
      }
      this.set({ screen: "status" });
      await this.refresh();
    } catch (error) {
      this.fail(error);
    } finally {
      this.end();
    }
  }

  /** Stops the step that is running. */
  cancel(): void {
    this.abort?.abort();
  }

  /** Reads the daemon's status and whether an update is waiting. */
  async refresh(): Promise<void> {
    const health = await daemonHealth(this.options.run);
    const daemon: DaemonView = health
      ? {
          running: true,
          busy: (health.active_task_count ?? 0) > 0,
          version: health.cli_version ?? null,
          updateAvailable: health.update_available ?? null,
        }
      : INITIAL_DAEMON;
    this.set({ daemon });
  }

  async setSetting(key: keyof SettingsView, value: boolean): Promise<void> {
    const next: AppSettings = { ...this.state.settings, [key]: value };
    try {
      await this.options.saveSettings(next);
      await this.options.applySettings(next);
      if (key === "autoUpdate") await setDaemonAutoUpdate(this.options.run, value);
      this.set({ settings: settingsView(next), error: null });
    } catch (error) {
      this.fail(error);
    }
  }

  async updateDaemon(): Promise<void> {
    if (this.state.busy) return;
    this.set({ busy: true, error: null });
    try {
      await updateDaemonNow(this.options.run);
      this.set({ busy: false });
      await this.refresh();
    } catch (error) {
      this.fail(error);
    }
  }

  async signOut(): Promise<void> {
    try {
      await signOut(this.options.run);
      this.set({ screen: "sign_in", signIn: { phase: "idle" }, appOrigin: null, error: null });
    } catch (error) {
      this.fail(error);
    }
  }

  /** Moves between the screens the user can open from the status screen. */
  goTo(screen: "tools" | "status"): void {
    this.set({ screen });
  }

  private begin(): AbortController {
    this.abort = new AbortController();
    this.set({ busy: true });
    return this.abort;
  }

  private end(): void {
    this.abort = null;
    this.set({ busy: false });
  }

  private updateTool(id: string, state: ToolState, detail?: string): void {
    const tools = this.state.tools.map((tool) => (tool.id === id ? { ...tool, state, detail } : tool));
    this.set({ tools });
  }

  private async detect(): Promise<void> {
    this.set({ tools: toolViews(new Set(await detectTools(this.options.run))) });
  }

  /** The signed-in account, from `auth status`, or null. */
  private async checkAccount(): Promise<{ name: string; email: string } | null> {
    const result = await this.options.run(["auth", "status"]);
    const match = /^User:\s+(.*?)\s+\((.*)\)\s*$/m.exec(result.stderr);
    return match ? { name: match[1]!, email: match[2]! } : null;
  }
}

function toolViews(detected: Set<string>): ToolView[] {
  return TOOLS.map((tool: Tool) => ({
    id: tool.id,
    name: tool.name,
    command: tool.command,
    featured: tool.featured,
    installable: Object.keys(tool.install).length > 0,
    docsUrl: tool.docsUrl,
    state: detected.has(tool.id) ? "ready" : "missing",
  }));
}

function settingsView(settings: AppSettings): SettingsView {
  return { autoUpdate: settings.autoUpdate, startAtLogin: settings.startAtLogin };
}

/** The origin of a sign-in address, for the "open Delegora" button; null when it is not https. */
export function originOf(url: string): string | null {
  try {
    const parsed = new URL(url);
    return parsed.protocol === "https:" ? parsed.origin : null;
  } catch {
    return null;
  }
}

