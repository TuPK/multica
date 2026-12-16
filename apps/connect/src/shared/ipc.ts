/**
 * The state of one AI tool on this computer, as the setup screens show it.
 * Shared by the main process and the renderer.
 */
export type ToolState = "missing" | "installing" | "needs_login" | "ready" | "failed";

/** Installs the CLI copy and the CLI bundled with the app, relative to the app's resources. */
export const BUNDLED_CLI_RELATIVE_DIR = "cli";
