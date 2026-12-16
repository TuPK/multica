import type { Locale } from "./locale";

/**
 * The state of one AI tool on this computer, as the setup screens show it.
 * Shared by the main process and the renderer.
 */
export type ToolState = "missing" | "installing" | "needs_login" | "ready" | "failed";

export type Screen = "sign_in" | "tools" | "status";

export type SignInPhase = "idle" | "waiting" | "done" | "failed";

export interface SignInView {
  phase: SignInPhase;
  /** The page to open with the code filled in. */
  url?: string;
  code?: string;
  name?: string;
  email?: string;
  error?: string;
}

export interface ToolView {
  id: string;
  name: string;
  command: string;
  featured: boolean;
  /** Whether this computer has an installer for the tool. */
  installable: boolean;
  /** The vendor's guide, when one is known. */
  docsUrl?: string;
  state: ToolState;
  /** The browser address for a sign-in in progress, or the reason a step failed. */
  detail?: string;
}

export interface DaemonView {
  /** True when the daemon answers on this computer. */
  running: boolean;
  /** A task is running, so a replacement waits for it. */
  busy: boolean;
  version: string | null;
  /** A newer daemon release that automatic update has not installed. */
  updateAvailable: string | null;
}

/** The two switches on the status screen. */
export interface SettingsView {
  autoUpdate: boolean;
  startAtLogin: boolean;
}

export interface ConnectState {
  locale: Locale;
  screen: Screen;
  signIn: SignInView;
  tools: ToolView[];
  daemon: DaemonView;
  settings: SettingsView;
  /** The Delegora address this computer signed in to, for the "open Delegora" button. */
  appOrigin: string | null;
  /** A message from the last action that failed, already translated. */
  error: string | null;
  /** A note about the last action that did not fail, such as work that delays an update. */
  notice: string | null;
  /** True while an install, sign-in or daemon step runs. */
  busy: boolean;
}

/** IPC channel names. The renderer invokes requests and receives state. */
export const CHANNELS = {
  state: "connect:state",
  getState: "connect:get-state",
  signIn: "connect:sign-in",
  setUpTools: "connect:set-up-tools",
  cancel: "connect:cancel",
  refresh: "connect:refresh",
  setSetting: "connect:set-setting",
  updateDaemon: "connect:update-daemon",
  signOut: "connect:sign-out",
  openExternal: "connect:open-external",
  goTo: "connect:go-to",
} as const;
