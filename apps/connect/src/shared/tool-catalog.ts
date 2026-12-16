/** Platforms the app installs on. The values are Node's process.platform names. */
export type Platform = "darwin" | "linux" | "win32";

export type InstallShell = "sh" | "bash" | "powershell";

export interface InstallStep {
  /** Vendor installer. Only HTTPS URLs on INSTALL_HOSTS are accepted. */
  url: string;
  shell: InstallShell;
}

/**
 * One AI tool that the Delegora daemon can run. `id` is the provider key the
 * daemon reports in `daemon probe-runtimes`; `command` is the executable name.
 */
export interface Tool {
  id: string;
  command: string;
  name: string;
  /** Shown in the first list, with the install and sign-in buttons. */
  featured: boolean;
  install: Partial<Record<Platform, InstallStep>>;
  /** Arguments that start sign-in. Absent when the tool has no sign-in. */
  login?: string[];
  /** Arguments that exit 0 when signed in. Absent when the tool has no status command. */
  status?: string[];
  /** The vendor's own guide. Absent when it has not been checked yet. */
  docsUrl?: string;
}

/** Hosts an installer may come from. Anything else is refused before it runs. */
export const INSTALL_HOSTS: readonly string[] = [
  "claude.ai",
  "chatgpt.com",
  "antigravity.google",
  "cli.kiro.dev",
  "app.factory.ai",
  "gh.io",
];

const sh = (url: string): InstallStep => ({ url, shell: "sh" });
const bash = (url: string): InstallStep => ({ url, shell: "bash" });
const ps = (url: string): InstallStep => ({ url, shell: "powershell" });

/** The four tools offered by default. */
const FEATURED: Tool[] = [
  {
    id: "claude",
    command: "claude",
    name: "Claude Code",
    featured: true,
    install: {
      darwin: bash("https://claude.ai/install.sh"),
      linux: bash("https://claude.ai/install.sh"),
      win32: ps("https://claude.ai/install.ps1"),
    },
    login: ["auth", "login"],
    status: ["auth", "status"],
    docsUrl: "https://docs.claude.com/en/docs/claude-code/overview",
  },
  {
    id: "codex",
    command: "codex",
    name: "Codex",
    featured: true,
    install: {
      darwin: sh("https://chatgpt.com/codex/install.sh"),
      linux: sh("https://chatgpt.com/codex/install.sh"),
      win32: ps("https://chatgpt.com/codex/install.ps1"),
    },
    login: ["login"],
    status: ["login", "status"],
    docsUrl: "https://developers.openai.com/codex/cli",
  },
  {
    id: "antigravity",
    command: "agy",
    name: "Antigravity",
    featured: true,
    install: {
      // The script uses bash features (set -o pipefail): dash fails on it.
      darwin: bash("https://antigravity.google/cli/install.sh"),
      linux: bash("https://antigravity.google/cli/install.sh"),
      win32: ps("https://antigravity.google/cli/install.ps1"),
    },
    login: ["login"],
    docsUrl: "https://antigravity.google",
  },
  {
    id: "kiro",
    command: "kiro-cli",
    name: "Kiro",
    featured: true,
    install: {
      darwin: bash("https://cli.kiro.dev/install"),
      linux: bash("https://cli.kiro.dev/install"),
      win32: ps("https://cli.kiro.dev/install.ps1"),
    },
    login: ["login"],
    status: ["whoami"],
    docsUrl: "https://kiro.dev/docs/cli/",
  },
];

/**
 * Every other tool the daemon supports. Their installers have not been run on
 * each platform yet, so they carry no install step: the app shows the vendor
 * guide instead, and a tool without one shows its name and command only.
 */
const OTHER: Tool[] = [
  { id: "opencode", command: "opencode", name: "OpenCode", featured: false, install: {}, docsUrl: "https://opencode.ai/docs" },
  { id: "cursor", command: "cursor-agent", name: "Cursor", featured: false, install: {}, docsUrl: "https://cursor.com/docs/cli/overview" },
  { id: "droid", command: "droid", name: "Factory Droid", featured: false, install: { linux: sh("https://app.factory.ai/cli") }, docsUrl: "https://docs.factory.ai/cli/getting-started/quickstart" },
  { id: "copilot", command: "copilot", name: "GitHub Copilot CLI", featured: false, install: { linux: bash("https://gh.io/copilot-install") }, docsUrl: "https://docs.github.com/en/copilot/how-tos/copilot-cli" },
  { id: "openclaw", command: "openclaw", name: "OpenClaw", featured: false, install: {}, docsUrl: "https://openclaw.ai" },
  { id: "devin", command: "devin", name: "Devin", featured: false, install: {}, docsUrl: "https://devin.ai" },
  // Needs an API key rather than a sign-in, so its guide is the only path.
  { id: "amp", command: "amp", name: "Amp", featured: false, install: {}, docsUrl: "https://ampcode.com/manual" },
  { id: "grok", command: "grok", name: "Grok", featured: false, install: {} },
  { id: "codearts", command: "codearts", name: "CodeArts", featured: false, install: {} },
  { id: "deveco", command: "deveco", name: "DevEco", featured: false, install: {} },
  { id: "hermes", command: "hermes", name: "Hermes", featured: false, install: {} },
  { id: "pi", command: "pi", name: "Pi", featured: false, install: {} },
  { id: "omp", command: "omp", name: "OMP", featured: false, install: {} },
  { id: "kimi", command: "kimi", name: "Kimi", featured: false, install: {} },
  { id: "reasonix", command: "reasonix", name: "Reasonix", featured: false, install: {} },
  { id: "dsh", command: "dsh", name: "DSH", featured: false, install: {} },
  { id: "codebuddy", command: "codebuddy", name: "CodeBuddy", featured: false, install: {} },
  { id: "muse", command: "muse", name: "Muse", featured: false, install: {} },
  { id: "qodercli", command: "qodercli", name: "Qoder CLI", featured: false, install: {} },
  { id: "qoderclicn", command: "qoderclicn", name: "Qoder CLI (CN)", featured: false, install: {} },
  { id: "traecli", command: "traecli", name: "Trae CLI", featured: false, install: {} },
  { id: "qwen", command: "qwen", name: "Qwen Code", featured: false, install: {} },
  { id: "qwenpaw", command: "qwenpaw", name: "QwenPaw", featured: false, install: {} },
  { id: "dim", command: "dim", name: "Dim", featured: false, install: {} },
  { id: "mcode", command: "mcode", name: "MCode", featured: false, install: {} },
  { id: "zeroclaw", command: "zeroclaw", name: "ZeroClaw", featured: false, install: {} },
  { id: "zcode", command: "zcode", name: "ZCode", featured: false, install: {} },
];

/** Featured tools first, in their display order, then the rest. */
export const TOOLS: readonly Tool[] = [...FEATURED, ...OTHER];

export function toolById(id: string): Tool | undefined {
  return TOOLS.find((tool) => tool.id === id);
}
