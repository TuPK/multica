// @vitest-environment jsdom

import { describe, it, expect, vi, beforeEach } from "vitest";
import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { renderWithI18n } from "../../test/i18n";
import en from "../../locales/en/projects.json";

const state = vi.hoisted(() => ({
  resources: [] as unknown[],
  runtimes: [] as unknown[],
  desktop: true,
  daemon: { daemonId: "daemon-1" as string | null, deviceName: "MacBook" as string | null, running: true },
  createMock: vi.fn(),
  updateMock: vi.fn(),
  validateMock: vi.fn(),
  userId: "u1" as string | null,
  pickDirectory: vi.fn(),
  validateLocalDirectory: vi.fn(),
  copyText: vi.fn(),
}));

const NOW = Date.now();

function folder(id: string, daemonId: string, overrides: Record<string, unknown> = {}) {
  return {
    id,
    project_id: "p1",
    workspace_id: "workspace-1",
    resource_type: "local_directory",
    resource_ref: {
      local_path: `/Users/dev/work/${id}`,
      daemon_id: daemonId,
      label: id,
      execution_mode: "worktree",
    },
    label: null,
    position: 0,
    created_at: "2026-08-18T00:00:00Z",
    created_by: "u1",
    ...overrides,
  };
}

function runtime(daemonId: string, host: string, status: "online" | "offline") {
  return {
    id: `rt-${daemonId}`,
    workspace_id: "workspace-1",
    daemon_id: daemonId,
    name: `Claude (${host})`,
    runtime_mode: "local",
    provider: "claude",
    launch_header: "",
    status,
    device_info: `${host} · claude 1.0.0`,
    metadata: {},
    owner_id: "u1",
    visibility: "private",
    last_seen_at: new Date(NOW - (status === "online" ? 10_000 : 3_600_000)).toISOString(),
    created_at: "2026-05-17T11:00:00Z",
    updated_at: "2026-05-17T11:00:00Z",
  };
}

vi.mock("@tanstack/react-query", () => ({
  useQuery: (options: { queryKey?: unknown[] }) => {
    const key = options?.queryKey?.[0];
    if (key === "project-resources") return { data: state.resources };
    if (key === "runtimes") return { data: state.runtimes };
    return { data: [] };
  },
  queryOptions: (options: unknown) => options,
}));

vi.mock("@delegora/core/projects", () => ({
  projectResourcesOptions: () => ({ queryKey: ["project-resources"], queryFn: vi.fn() }),
  useCreateProjectResource: () => ({ mutateAsync: state.createMock, isPending: false }),
  useUpdateProjectResource: () => ({ mutateAsync: state.updateMock }),
  useDeleteProjectResource: () => ({ mutateAsync: vi.fn() }),
}));

vi.mock("@delegora/core/config", () => ({
  useConfigStore: (selector: (s: { localWorktreeSupported: boolean }) => unknown) =>
    selector({ localWorktreeSupported: true }),
}));

vi.mock("@delegora/core/runtimes", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@delegora/core/runtimes")>()),
  runtimeListOptions: () => ({ queryKey: ["runtimes"], queryFn: vi.fn() }),
  runtimeAdvertisesLocalWorktree: () => true,
  useValidateRuntimeLocalDirectory: () => ({ mutateAsync: state.validateMock }),
}));
vi.mock("@delegora/core/auth", () => {
  const getState = () => ({ user: state.userId ? { id: state.userId } : null });
  return {
    useAuthStore: Object.assign(
      (selector: (s: ReturnType<typeof getState>) => unknown) => selector(getState()),
      { getState },
    ),
  };
});
vi.mock("@delegora/core/hooks", () => ({ useWorkspaceId: () => "workspace-1" }));
vi.mock("@delegora/core/paths", () => ({
  useCurrentWorkspace: () => ({ id: "workspace-1", slug: "ws", repos: [] }),
}));
vi.mock("../../platform/local-directory", () => ({
  isDesktopShell: () => state.desktop,
  pickDirectory: state.pickDirectory,
  validateLocalDirectory: state.validateLocalDirectory,
}));
vi.mock("../../platform/use-local-daemon-status", () => ({
  useLocalDaemonStatus: () => state.daemon,
}));
vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));
vi.mock("@delegora/ui/lib/clipboard", () => ({ copyText: state.copyText }));

import { ProjectResourcesSection } from "./project-resources-section";

const strings = en.resources;

async function openAddMenu() {
  fireEvent.click(screen.getByRole("button", { name: strings.add }));
  return screen.findByRole("menuitem", {
    name: (name) => name.startsWith(strings.add_local),
  });
}

async function pickFolder(isGitRepo: boolean) {
  state.pickDirectory.mockResolvedValueOnce({
    ok: true,
    path: "/Users/dev/work/game-client",
    basename: "game-client",
  });
  state.validateLocalDirectory.mockResolvedValueOnce({ ok: true, is_git_repo: isGitRepo });
  fireEvent.click(await openAddMenu());
  return screen.findByRole("dialog");
}

async function openRowMenu(name: string) {
  fireEvent.click(screen.getByRole("button", { name: `Actions for ${name}` }));
  return screen.findByRole("menu");
}

beforeEach(() => {
  state.resources = [];
  state.runtimes = [];
  state.desktop = true;
  state.daemon = { daemonId: "daemon-1", deviceName: "MacBook", running: true };
  state.createMock.mockReset().mockResolvedValue({});
  state.updateMock.mockReset().mockResolvedValue({});
  state.validateMock.mockReset().mockResolvedValue({ ok: true });
  state.userId = "u1";
  state.pickDirectory.mockReset();
  state.validateLocalDirectory.mockReset();
  state.copyText.mockReset().mockResolvedValue(true);
});

describe("ProjectResourcesSection — local folders", () => {
  // The read-order matrix lives in local-directory-label.test.ts; this pins
  // the row to that helper so a label set through the API is what people see.
  it("names the row from the top-level label, not the copy inside the ref", () => {
    state.resources = [folder("game-client", "daemon-1", { label: "Game Client" })];
    renderWithI18n(<ProjectResourcesSection projectId="p1" />);
    expect(screen.getByText("Game Client")).toBeInTheDocument();
    expect(screen.queryByText("game-client")).not.toBeInTheDocument();
  });

  // A folder is identified by its path, so a rename only changed the title and
  // read as a broken edit action beside the other controls (MUL-7525). What
  // remains is the one setting that changes how tasks run on the folder.
  it("offers the execution mode and remove actions, and no rename", async () => {
    state.resources = [folder("game-client", "daemon-1")];
    renderWithI18n(<ProjectResourcesSection projectId="p1" />);
    expect(screen.getByRole("button", { name: strings.mode_badge_worktree })).toBeInTheDocument();
    const menu = await openRowMenu("game-client");
    expect(within(menu).getByRole("menuitem", { name: strings.remove_tooltip })).toBeInTheDocument();
    expect(within(menu).queryByRole("menuitem", { name: /rename/i })).not.toBeInTheDocument();
    expect(screen.queryByRole("textbox")).not.toBeInTheDocument();
  });

  it("copies a folder's path from its row menu", async () => {
    state.resources = [folder("game-client", "daemon-1")];
    renderWithI18n(<ProjectResourcesSection projectId="p1" />);
    const menu = await openRowMenu("game-client");
    fireEvent.click(within(menu).getByRole("menuitem", { name: strings.copy_path }));
    await waitFor(() => expect(state.copyText).toHaveBeenCalledWith("/Users/dev/work/game-client"));
  });

  it("asks for a repository or folder when the project has neither", () => {
    renderWithI18n(<ProjectResourcesSection projectId="p1" />);
    expect(screen.getByText(strings.empty)).toBeInTheDocument();
  });

  // The server allows one folder per computer, so a machine that already has
  // one offers no way to add a second, and says why.
  it("does not offer another folder on a computer that already has one", async () => {
    state.resources = [folder("game-client", "daemon-1")];
    renderWithI18n(<ProjectResourcesSection projectId="p1" />);
    const item = await openAddMenu();
    expect(item).toHaveAttribute("aria-disabled", "true");
    expect(item).toHaveTextContent(strings.add_local_exists);
  });

  it("names the computer each folder belongs to, with that computer's state", async () => {
    state.runtimes = [
      runtime("daemon-1", "macbook.local", "online"),
      runtime("daemon-2", "studio-pc.local", "offline"),
    ];
    state.resources = [folder("server-checkout", "daemon-2")];
    renderWithI18n(<ProjectResourcesSection projectId="p1" />);

    const row = screen.getByText("server-checkout").closest("[data-resource-row]") as HTMLElement;
    expect(within(row).getByText("studio-pc.local")).toBeInTheDocument();
    expect(within(row).getByText(strings.local_offline)).toBeInTheDocument();
    // This computer has no folder yet, so the Add menu offers one.
    const item = await openAddMenu();
    expect(item).not.toHaveAttribute("aria-disabled", "true");
    expect(item).toHaveTextContent(strings.add_local_hint);
  });

  it("marks this computer's folder and lists it first", () => {
    state.runtimes = [
      runtime("daemon-1", "macbook.local", "online"),
      runtime("daemon-2", "studio-pc.local", "online"),
    ];
    state.resources = [folder("server-checkout", "daemon-2"), folder("game-client", "daemon-1")];
    renderWithI18n(<ProjectResourcesSection projectId="p1" />);

    const rows = document.querySelectorAll("[data-resource-row]");
    expect(rows[0]).toHaveTextContent("game-client");
    expect(within(rows[0] as HTMLElement).getByText(strings.local_this_computer)).toBeInTheDocument();
    expect(rows[1]).toHaveTextContent("server-checkout");
    expect(within(rows[1] as HTMLElement).queryByText(strings.local_offline)).not.toBeInTheDocument();
  });

  it("falls back to a generic name for a computer with no registered runtime", () => {
    state.resources = [folder("old-checkout", "daemon-gone")];
    renderWithI18n(<ProjectResourcesSection projectId="p1" />);
    expect(screen.getByText(strings.local_unknown_computer)).toBeInTheDocument();
  });

  // Editing an existing folder only rewrites the resource, so web keeps it.
  it("lets web edit existing folders from any device", () => {
    state.desktop = false;
    state.daemon = { daemonId: null, deviceName: null, running: false };
    state.runtimes = [runtime("daemon-2", "studio-pc.local", "online")];
    state.resources = [folder("server-checkout", "daemon-2")];
    renderWithI18n(<ProjectResourcesSection projectId="p1" />);

    expect(screen.getByText("studio-pc.local")).toBeInTheDocument();
    expect(screen.queryByText(strings.local_offline)).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: strings.mode_badge_worktree })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Actions for server-checkout" })).toBeInTheDocument();
  });

  // Web can check a path only on a machine that is online, so the entry is
  // enabled by an online machine and says why when there is none.
  it("enables the web folder entry when one of the user's machines is online", async () => {
    state.desktop = false;
    state.daemon = { daemonId: null, deviceName: null, running: false };
    state.runtimes = [runtime("daemon-2", "studio-pc.local", "online")];
    renderWithI18n(<ProjectResourcesSection projectId="p1" />);

    const item = await openAddMenu();
    expect(item).not.toHaveAttribute("aria-disabled", "true");
    expect(item).toHaveTextContent(strings.add_local_web_hint);
  });

  it("says no machine is online when none of the user's machines is", async () => {
    state.desktop = false;
    state.daemon = { daemonId: null, deviceName: null, running: false };
    state.runtimes = [runtime("daemon-2", "studio-pc.local", "offline")];
    renderWithI18n(<ProjectResourcesSection projectId="p1" />);

    const item = await openAddMenu();
    expect(item).toHaveAttribute("aria-disabled", "true");
    expect(item).toHaveTextContent(strings.local_path_no_machines);
  });

  it("does not offer a web folder on another member's machine", async () => {
    state.desktop = false;
    state.daemon = { daemonId: null, deviceName: null, running: false };
    state.runtimes = [{ ...runtime("daemon-2", "studio-pc.local", "online"), owner_id: "u2" }];
    renderWithI18n(<ProjectResourcesSection projectId="p1" />);

    const item = await openAddMenu();
    expect(item).toHaveAttribute("aria-disabled", "true");
    expect(item).toHaveTextContent(strings.local_path_no_machines);
  });

  // The menu item starts the flow: it opens the dialog with the path field,
  // which only the web flow shows.
  it("opens the path dialog from the Add menu on web", async () => {
    state.desktop = false;
    state.daemon = { daemonId: null, deviceName: null, running: false };
    state.runtimes = [runtime("daemon-2", "studio-pc.local", "online")];
    renderWithI18n(<ProjectResourcesSection projectId="p1" />);

    fireEvent.click(await openAddMenu());

    const dialog = await screen.findByRole("dialog");
    expect(within(dialog).getByPlaceholderText(strings.local_path_placeholder)).toBeInTheDocument();
    expect(within(dialog).getByText(strings.local_path_heading)).toBeInTheDocument();
    expect(state.pickDirectory).not.toHaveBeenCalled();
  });

  it("checks the typed path on the chosen machine, then saves it with that machine's daemon", async () => {
    state.desktop = false;
    state.daemon = { daemonId: null, deviceName: null, running: false };
    state.runtimes = [runtime("daemon-2", "studio-pc.local", "online")];
    renderWithI18n(<ProjectResourcesSection projectId="p1" />);

    fireEvent.click(await openAddMenu());
    const dialog = await screen.findByRole("dialog");
    fireEvent.change(within(dialog).getByPlaceholderText(strings.local_path_placeholder), {
      target: { value: "/srv/checkouts/game-client" },
    });
    fireEvent.click(within(dialog).getByRole("button", { name: strings.url_submit }));

    await waitFor(() =>
      expect(state.createMock).toHaveBeenCalledWith({
        resource_type: "local_directory",
        resource_ref: {
          local_path: "/srv/checkouts/game-client",
          daemon_id: "daemon-2",
          label: "game-client",
          execution_mode: "in_place",
        },
      }),
    );
    expect(state.validateMock).toHaveBeenCalledWith({
      runtimeId: "rt-daemon-2",
      path: "/srv/checkouts/game-client",
    });
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
  });

  it("lists only the user's online machines in the machine picker", async () => {
    state.desktop = false;
    state.daemon = { daemonId: null, deviceName: null, running: false };
    state.runtimes = [
      runtime("daemon-1", "macbook.local", "online"),
      runtime("daemon-2", "studio-pc.local", "offline"),
      { ...runtime("daemon-3", "other-pc.local", "online"), owner_id: "u2" },
    ];
    renderWithI18n(<ProjectResourcesSection projectId="p1" />);

    fireEvent.click(await openAddMenu());
    const dialog = await screen.findByRole("dialog");
    const picker = within(dialog).getByRole("combobox", { name: strings.local_path_machine_label });
    expect(picker).toHaveTextContent("macbook.local");
    fireEvent.click(picker);

    const options = await screen.findAllByRole("option");
    expect(options.map((o) => o.textContent)).toEqual(["macbook.local"]);
  });

  it("shows why the path was refused and keeps the dialog open", async () => {
    state.desktop = false;
    state.daemon = { daemonId: null, deviceName: null, running: false };
    state.runtimes = [runtime("daemon-2", "studio-pc.local", "online")];
    state.validateMock.mockResolvedValueOnce({ ok: false, reason: "not_found" });
    renderWithI18n(<ProjectResourcesSection projectId="p1" />);

    fireEvent.click(await openAddMenu());
    const dialog = await screen.findByRole("dialog");
    fireEvent.change(within(dialog).getByPlaceholderText(strings.local_path_placeholder), {
      target: { value: "/srv/missing" },
    });
    fireEvent.click(within(dialog).getByRole("button", { name: strings.url_submit }));

    expect(await within(dialog).findByText(strings.local_validate_not_found)).toBeInTheDocument();
    expect(state.createMock).not.toHaveBeenCalled();
    expect(within(dialog).getByPlaceholderText(strings.local_path_placeholder)).toHaveValue("/srv/missing");
  });

  // "unsupported" is the desktop's fallback reason. It must never show the
  // desktop-only message on web.
  it("never shows the desktop-only message on web, whatever the reason", async () => {
    state.desktop = false;
    state.daemon = { daemonId: null, deviceName: null, running: false };
    state.runtimes = [runtime("daemon-2", "studio-pc.local", "online")];
    state.validateMock.mockResolvedValueOnce({ ok: false, reason: "unsupported" });
    renderWithI18n(<ProjectResourcesSection projectId="p1" />);

    fireEvent.click(await openAddMenu());
    const dialog = await screen.findByRole("dialog");
    fireEvent.change(within(dialog).getByPlaceholderText(strings.local_path_placeholder), {
      target: { value: "/srv/repo" },
    });
    fireEvent.click(within(dialog).getByRole("button", { name: strings.url_submit }));

    expect(await within(dialog).findByText(strings.local_validate_check_failed)).toBeInTheDocument();
    expect(within(dialog).queryByText(strings.local_validate_unsupported)).not.toBeInTheDocument();
  });

  // The web form has no mode picker, so the dialog says how the saved folder runs.
  it("states the run mode the web folder is saved with", async () => {
    state.desktop = false;
    state.daemon = { daemonId: null, deviceName: null, running: false };
    state.runtimes = [runtime("daemon-2", "studio-pc.local", "online")];
    renderWithI18n(<ProjectResourcesSection projectId="p1" />);

    fireEvent.click(await openAddMenu());
    const dialog = await screen.findByRole("dialog");
    expect(within(dialog).getByText(strings.local_dialog_mode_label)).toBeInTheDocument();
    expect(within(dialog).getByText(strings.mode_in_place_title)).toBeInTheDocument();
    expect(within(dialog).getByText(strings.mode_in_place_description)).toBeInTheDocument();
  });

  // Closing the dialog while the check or the save is in flight would hide the
  // outcome of a request that cannot be cancelled.
  it("keeps the web dialog open while the path is being checked and saved", async () => {
    state.desktop = false;
    state.daemon = { daemonId: null, deviceName: null, running: false };
    state.runtimes = [runtime("daemon-2", "studio-pc.local", "online")];
    let finishCheck: (value: { ok: boolean }) => void = () => {};
    state.validateMock.mockReturnValueOnce(new Promise((resolve) => (finishCheck = resolve)));
    const user = userEvent.setup();
    renderWithI18n(<ProjectResourcesSection projectId="p1" />);

    fireEvent.click(await openAddMenu());
    const dialog = await screen.findByRole("dialog");
    fireEvent.change(within(dialog).getByPlaceholderText(strings.local_path_placeholder), {
      target: { value: "/srv/checkouts/game-client" },
    });
    fireEvent.click(within(dialog).getByRole("button", { name: strings.url_submit }));
    await waitFor(() => expect(state.validateMock).toHaveBeenCalled());

    await user.keyboard("{Escape}");
    expect(screen.getByRole("dialog")).toBeInTheDocument();

    finishCheck({ ok: true });
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
    expect(state.createMock).toHaveBeenCalledTimes(1);
  });

  it("says a protected folder cannot be attached and keeps the dialog open", async () => {
    state.desktop = false;
    state.daemon = { daemonId: null, deviceName: null, running: false };
    state.runtimes = [runtime("daemon-2", "studio-pc.local", "online")];
    state.validateMock.mockResolvedValueOnce({ ok: false, reason: "restricted" });
    renderWithI18n(<ProjectResourcesSection projectId="p1" />);

    fireEvent.click(await openAddMenu());
    const dialog = await screen.findByRole("dialog");
    fireEvent.change(within(dialog).getByPlaceholderText(strings.local_path_placeholder), {
      target: { value: "/etc" },
    });
    fireEvent.click(within(dialog).getByRole("button", { name: strings.url_submit }));

    expect(await within(dialog).findByText(strings.local_validate_restricted)).toBeInTheDocument();
    expect(state.createMock).not.toHaveBeenCalled();
  });

  it("says the check failed when the machine does not answer", async () => {
    state.desktop = false;
    state.daemon = { daemonId: null, deviceName: null, running: false };
    state.runtimes = [runtime("daemon-2", "studio-pc.local", "online")];
    state.validateMock.mockRejectedValueOnce(new Error("the machine did not check the folder in time"));
    renderWithI18n(<ProjectResourcesSection projectId="p1" />);

    fireEvent.click(await openAddMenu());
    const dialog = await screen.findByRole("dialog");
    fireEvent.change(within(dialog).getByPlaceholderText(strings.local_path_placeholder), {
      target: { value: "/srv/repo" },
    });
    fireEvent.click(within(dialog).getByRole("button", { name: strings.url_submit }));

    expect(await within(dialog).findByText(strings.local_validate_check_failed)).toBeInTheDocument();
    expect(state.createMock).not.toHaveBeenCalled();
  });

  // Desktop keeps the native folder picker; the web path form never appears.
  it("keeps the native picker on desktop and never opens the path form", async () => {
    state.desktop = true;
    state.pickDirectory.mockResolvedValueOnce({ ok: true, path: "/Users/dev/work/notes", basename: "notes" });
    state.validateLocalDirectory.mockResolvedValueOnce({ ok: true, is_git_repo: false });
    renderWithI18n(<ProjectResourcesSection projectId="p1" />);

    fireEvent.click(await openAddMenu());

    await waitFor(() => expect(state.pickDirectory).toHaveBeenCalledTimes(1));
    expect(state.validateLocalDirectory).toHaveBeenCalledWith("/Users/dev/work/notes");
    expect(state.validateMock).not.toHaveBeenCalled();
    const dialog = await screen.findByRole("dialog");
    expect(within(dialog).queryByPlaceholderText(strings.local_path_placeholder)).not.toBeInTheDocument();
    expect(within(dialog).getAllByRole("radio")).toHaveLength(2);
  });

  it("lists folders read-only, with nothing to add or change", () => {
    state.resources = [folder("game-client", "daemon-1"), folder("server-checkout", "daemon-2")];
    renderWithI18n(<ProjectResourcesSection projectId="p1" readOnly />);

    expect(screen.getByText("game-client")).toBeInTheDocument();
    expect(screen.getByText("server-checkout")).toBeInTheDocument();
    expect(screen.getAllByText(strings.mode_badge_worktree)).toHaveLength(2);
    expect(screen.queryByRole("button", { name: strings.mode_badge_worktree })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /^Actions for/ })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: strings.add })).not.toBeInTheDocument();
  });

  it("says there is nothing yet, read-only, without offering to add", () => {
    renderWithI18n(<ProjectResourcesSection projectId="p1" readOnly />);
    expect(screen.getByText(strings.empty_read_only)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: strings.add })).not.toBeInTheDocument();
  });

  it("asks to start the daemon before a folder can be chosen", async () => {
    state.daemon = { daemonId: null, deviceName: "MacBook", running: false };
    renderWithI18n(<ProjectResourcesSection projectId="p1" />);
    const item = await openAddMenu();
    expect(item).toHaveAttribute("aria-disabled", "true");
    expect(item).toHaveTextContent(strings.local_daemon_offline_hint);
  });

  // The mode is part of what the user is choosing — whether tasks edit this
  // folder or hand back a branch — so it is asked before anything is created.
  it("asks for the mode in a dialog and creates the folder with it", async () => {
    renderWithI18n(<ProjectResourcesSection projectId="p1" />);
    const dialog = await pickFolder(true);

    expect(within(dialog).getByText("/Users/dev/work/game-client")).toBeInTheDocument();
    const [direct, parallel] = within(dialog).getAllByRole("radio");
    expect(parallel).toHaveAttribute("aria-checked", "true");
    expect(state.createMock).not.toHaveBeenCalled();

    fireEvent.click(direct!);
    fireEvent.click(within(dialog).getByRole("button", { name: strings.mode_add }));

    await waitFor(() =>
      expect(state.createMock).toHaveBeenCalledWith({
        resource_type: "local_directory",
        resource_ref: {
          local_path: "/Users/dev/work/game-client",
          daemon_id: "daemon-1",
          label: "game-client",
          execution_mode: "in_place",
        },
      }),
    );
  });

  it("keeps the picked folder on screen with the server's reason when adding fails", async () => {
    state.createMock.mockRejectedValueOnce(new Error("this computer already has a folder"));
    renderWithI18n(<ProjectResourcesSection projectId="p1" />);
    const dialog = await pickFolder(true);

    fireEvent.click(within(dialog).getByRole("button", { name: strings.mode_add }));

    expect(await within(dialog).findByText("this computer already has a folder")).toBeInTheDocument();
    expect(within(dialog).getByText("/Users/dev/work/game-client")).toBeInTheDocument();
  });

  it("swaps the picked folder for another one from the dialog", async () => {
    renderWithI18n(<ProjectResourcesSection projectId="p1" />);
    const dialog = await pickFolder(true);

    state.pickDirectory.mockResolvedValueOnce({
      ok: true,
      path: "/Users/dev/work/notes",
      basename: "notes",
    });
    state.validateLocalDirectory.mockResolvedValueOnce({ ok: true, is_git_repo: false });
    fireEvent.click(within(dialog).getByRole("button", { name: strings.local_dialog_change }));

    expect(await within(dialog).findByText("/Users/dev/work/notes")).toBeInTheDocument();
    expect(within(dialog).getAllByRole("radio")[0]).toHaveAttribute("aria-checked", "true");
  });

  it("starts a non-git folder on direct editing, with parallel closed", async () => {
    renderWithI18n(<ProjectResourcesSection projectId="p1" />);
    const dialog = await pickFolder(false);

    const [direct, parallel] = within(dialog).getAllByRole("radio");
    expect(direct).toHaveAttribute("aria-checked", "true");
    expect(parallel).toBeDisabled();
  });

  it("creates nothing when the picked folder is cancelled", async () => {
    renderWithI18n(<ProjectResourcesSection projectId="p1" />);
    const dialog = await pickFolder(true);

    fireEvent.click(within(dialog).getByRole("button", { name: strings.mode_cancel }));

    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
    expect(state.createMock).not.toHaveBeenCalled();
  });

  it("saves a mode as soon as it is picked, keeping the rest of the ref", async () => {
    state.resources = [folder("game-client", "daemon-1")];
    renderWithI18n(<ProjectResourcesSection projectId="p1" />);

    fireEvent.click(screen.getByRole("button", { name: strings.mode_badge_worktree }));
    fireEvent.click(screen.getAllByRole("radio")[0]!);

    await waitFor(() =>
      expect(state.updateMock).toHaveBeenCalledWith({
        resourceId: "game-client",
        data: {
          resource_ref: {
            local_path: "/Users/dev/work/game-client",
            daemon_id: "daemon-1",
            label: "game-client",
            execution_mode: "in_place",
          },
        },
      }),
    );
  });

  // The likely failure is the server's daemon-version gate; a toast alone
  // would leave nothing to act on.
  it("shows the audit badge for a snapshot folder", () => {
    const ref = { ...folder("dossier", "daemon-1").resource_ref, execution_mode: "snapshot" };
    state.resources = [folder("dossier", "daemon-1", { resource_ref: ref })];
    renderWithI18n(<ProjectResourcesSection projectId="p1" />);
    expect(screen.getByRole("button", { name: strings.mode_badge_snapshot })).toBeTruthy();
  });

  it("shows an unknown mode from a newer server without changing it on save", () => {
    const ref = { ...folder("dossier", "daemon-1").resource_ref, execution_mode: "mirror" };
    state.resources = [folder("dossier", "daemon-1", { resource_ref: ref })];
    renderWithI18n(<ProjectResourcesSection projectId="p1" />);

    fireEvent.click(screen.getByRole("button", { name: "mirror" }));
    for (const option of screen.getAllByRole("radio")) {
      expect(option.getAttribute("aria-checked")).toBe("false");
    }
    expect(state.updateMock).not.toHaveBeenCalled();
  });

  it("shows a rejected mode change inside the picker", async () => {
    state.updateMock.mockRejectedValueOnce(new Error("daemon is too old for parallel runs"));
    state.resources = [folder("game-client", "daemon-1", {
      resource_ref: {
        local_path: "/Users/dev/work/game-client",
        daemon_id: "daemon-1",
        label: "game-client",
        execution_mode: "in_place",
      },
    })];
    renderWithI18n(<ProjectResourcesSection projectId="p1" />);

    fireEvent.click(screen.getByRole("button", { name: strings.mode_badge_in_place }));
    fireEvent.click(screen.getAllByRole("radio")[1]!);

    expect(await screen.findByText("daemon is too old for parallel runs")).toBeInTheDocument();
  });
});
