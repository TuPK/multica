// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { ConnectState, ToolView } from "../../../shared/ipc";
import { STRINGS } from "../../../shared/strings";
import { TOOLS } from "../../../shared/tool-catalog";
import { StatusScreen } from "./status";
import { ToolsScreen } from "./tools";

const t = STRINGS.en;

function toolViews(readyIds: string[] = []): ToolView[] {
  return TOOLS.map((tool) => ({
    id: tool.id,
    name: tool.name,
    command: tool.command,
    featured: tool.featured,
    installable: Object.keys(tool.install).length > 0,
    docsUrl: tool.docsUrl,
    state: readyIds.includes(tool.id) ? "ready" : "missing",
  }));
}

function stateWith(overrides: Partial<ConnectState> = {}): ConnectState {
  return {
    locale: "en",
    screen: "tools",
    signIn: { phase: "done", name: "Test User", email: "user@example.invalid" },
    tools: toolViews(),
    daemon: { running: false, busy: false, version: null, updateAvailable: null },
    settings: { autoUpdate: true, startAtLogin: true },
    appOrigin: "https://app.example.invalid",
    error: null,
    notice: null,
    busy: false,
    ...overrides,
  };
}

const connect = {
  setUpTools: vi.fn(async () => undefined),
  setSetting: vi.fn(async () => undefined),
  openExternal: vi.fn(async () => undefined),
  goTo: vi.fn(async () => undefined),
  updateDaemon: vi.fn(async () => undefined),
  signOut: vi.fn(async () => undefined),
  cancel: vi.fn(async () => undefined),
};

beforeEach(() => {
  (window as unknown as { connect: typeof connect }).connect = connect;
  for (const fn of Object.values(connect)) fn.mockClear();
});

afterEach(() => {
  cleanup();
});

describe("ToolsScreen", () => {
  it("shows the four default tools and keeps the others behind Other", () => {
    render(<ToolsScreen t={t} state={stateWith()} />);

    for (const name of ["Claude Code", "Codex", "Antigravity", "Kiro"]) {
      expect(screen.getByText(name)).toBeInTheDocument();
    }
    expect(screen.queryByText("OpenCode")).not.toBeVisible();

    fireEvent.click(screen.getByText("Other"));
    expect(screen.getByText("OpenCode")).toBeVisible();
  });

  it("marks a tool that is already on this computer as ready, with nothing to install", () => {
    render(<ToolsScreen t={t} state={stateWith({ tools: toolViews(["claude"]) })} />);

    const claudeRow = screen.getByText("Claude Code").closest(".row") as HTMLElement;
    expect(within(claudeRow).getByText("Ready")).toBeInTheDocument();
    expect(within(claudeRow).queryByRole("checkbox")).not.toBeInTheDocument();
  });

  it("installs the chosen tools when Install is pressed", () => {
    render(<ToolsScreen t={t} state={stateWith()} />);

    fireEvent.click(screen.getByRole("checkbox", { name: /Claude Code/ }));
    fireEvent.click(screen.getByRole("button", { name: "Install" }));

    expect(connect.setUpTools).toHaveBeenCalledWith(["claude"]);
  });

  it("continues without installing anything when nothing is chosen", () => {
    render(<ToolsScreen t={t} state={stateWith({ tools: toolViews(["codex"]) })} />);

    fireEvent.click(screen.getByRole("button", { name: "Continue" }));

    expect(connect.setUpTools).toHaveBeenCalledWith([]);
  });

  it("opens the vendor guide for a tool without an installer", () => {
    render(<ToolsScreen t={t} state={stateWith()} />);

    fireEvent.click(screen.getByText("Other"));
    const droid = screen.getByText("Factory Droid").closest(".row") as HTMLElement;
    fireEvent.click(within(droid).getByRole("button", { name: "View guide" }));

    expect(connect.openExternal).toHaveBeenCalledWith("https://docs.factory.ai/cli/getting-started/quickstart");
  });
});

describe("StatusScreen", () => {
  it("offers no work features, only connection, tools and settings", () => {
    render(<StatusScreen t={t} state={stateWith({ screen: "status", daemon: { running: true, busy: false, version: "1.261216.54", updateAvailable: null } })} />);

    for (const word of ["Issues", "Chat", "Teams", "Inbox", "Projects"]) {
      expect(screen.queryByText(word)).not.toBeInTheDocument();
    }
    expect(screen.getByText("Connected")).toBeInTheDocument();
    expect(screen.getByText("Version 1.261216.54")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Open Delegora" })).toBeInTheDocument();
  });

  it("switches automatic update off from its switch", () => {
    render(<StatusScreen t={t} state={stateWith({ screen: "status" })} />);

    const autoUpdate = screen.getByRole("switch", { name: /Update automatically/ });
    expect(autoUpdate).toHaveAttribute("aria-checked", "true");
    fireEvent.click(autoUpdate);

    expect(connect.setSetting).toHaveBeenCalledWith("autoUpdate", false);
  });

  it("offers the waiting update with its Update button", () => {
    render(
      <StatusScreen
        t={t}
        state={stateWith({
          screen: "status",
          daemon: { running: true, busy: false, version: "1.261216.54", updateAvailable: "v1.261217.10" },
        })}
      />,
    );

    expect(screen.getByText(/New version v1\.261217\.10 available/)).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Update" }));
    expect(connect.updateDaemon).toHaveBeenCalled();
  });
});
