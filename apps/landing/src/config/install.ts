// The one-line client install command for each operating system. The scripts live in
// public/ and are served from the same origin as the archives in public/downloads.
export const INSTALL_ORIGIN = "https://delegora.io.vn";

export type InstallPlatform = "macos" | "linux" | "windows";

export interface InstallCommand {
  command: string;
  // Path of the script on this site, linked so visitors can read it before running it.
  scriptPath: string;
}

const shellInstall: InstallCommand = {
  command: `curl -fsSL ${INSTALL_ORIGIN}/install.sh | sh`,
  scriptPath: "/install.sh",
};

const powershellInstall: InstallCommand = {
  command: `irm ${INSTALL_ORIGIN}/install.ps1 | iex`,
  scriptPath: "/install.ps1",
};

export const installCommands: Record<InstallPlatform, InstallCommand> = {
  macos: shellInstall,
  linux: shellInstall,
  windows: powershellInstall,
};
