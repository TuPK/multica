import { join } from "node:path";

export const AUTOSTART_FILE_NAME = "delegora-connect.desktop";

/** Where Linux starts an app at login: ~/.config/autostart. */
export function linuxAutostartPath(homeDir: string): string {
  return join(homeDir, ".config", "autostart", AUTOSTART_FILE_NAME);
}

/**
 * A freedesktop entry that starts the app at login. The executable path is
 * quoted, so a path with spaces or non-ASCII letters still runs.
 */
export function linuxAutostartEntry(execPath: string, name = "Delegora Connect"): string {
  const quoted = `"${execPath.replace(/(["`$\\])/g, "\\$1")}"`;
  return [
    "[Desktop Entry]",
    "Type=Application",
    `Name=${name}`,
    `Exec=${quoted} --hidden`,
    "Terminal=false",
    "X-GNOME-Autostart-enabled=true",
    "",
  ].join("\n");
}
