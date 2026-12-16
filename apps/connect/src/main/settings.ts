import { readFile, rename, writeFile, mkdir } from "node:fs/promises";
import { dirname } from "node:path";

/** The two switches on the status screen. Both are on by default. */
export interface AppSettings {
  /** Install newer releases of the app and the daemon. Off: only report them. */
  autoUpdate: boolean;
  /** Start the app, and the daemon, when this computer starts. */
  startAtLogin: boolean;
}

export const DEFAULT_SETTINGS: AppSettings = { autoUpdate: true, startAtLogin: true };

/** Reads the saved settings. Missing or wrong fields take their defaults. */
export function parseSettings(raw: unknown): AppSettings {
  const source = raw && typeof raw === "object" ? (raw as Record<string, unknown>) : {};
  return {
    autoUpdate: typeof source.autoUpdate === "boolean" ? source.autoUpdate : DEFAULT_SETTINGS.autoUpdate,
    startAtLogin: typeof source.startAtLogin === "boolean" ? source.startAtLogin : DEFAULT_SETTINGS.startAtLogin,
  };
}

export async function loadSettings(path: string): Promise<AppSettings> {
  try {
    return parseSettings(JSON.parse(await readFile(path, "utf8")));
  } catch {
    return { ...DEFAULT_SETTINGS };
  }
}

/** Writes the file through a temporary name, so a crash never leaves it half written. */
export async function saveSettings(path: string, settings: AppSettings): Promise<void> {
  await mkdir(dirname(path), { recursive: true });
  const staging = `${path}.tmp`;
  await writeFile(staging, `${JSON.stringify(settings, null, 2)}\n`);
  await rename(staging, path);
}
