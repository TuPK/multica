import { beforeEach, describe, expect, it, vi } from "vitest";
import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { Squad } from "@delegora/core/types";
import type { SquadsScope } from "@delegora/core/squads/stores";
import { renderWithI18n } from "../../test/i18n";
import { NavigationProvider, type NavigationAdapter } from "../../navigation";
import { SquadsPage } from "./squads-page";

const mocks = vi.hoisted(() => ({
  squads: [] as Squad[],
  // What GET /api/flow/capabilities answered; undefined while it is loading or the server does not say.
  features: undefined as Record<string, boolean> | undefined,
  openModal: vi.fn(),
  viewState: {
    scope: "all" as SquadsScope,
    sortField: "name",
    sortDirection: "asc",
    hiddenColumns: [] as string[],
    filters: { leaders: [] as string[], creators: [] as string[] },
    setScope: vi.fn(),
    toggleSort: vi.fn(),
    setSortField: vi.fn(),
    setSortDirection: vi.fn(),
    toggleColumn: vi.fn(),
    toggleFilter: vi.fn(),
    clearFilters: vi.fn(),
  },
}));

vi.mock("@tanstack/react-query", () => ({
  queryOptions: <T,>(options: T) => options,
  useQuery: (options: { queryKey?: readonly unknown[] }) => ({
    data:
      options.queryKey?.[0] === "squads"
        ? mocks.squads
        : options.queryKey?.[0] === "flow-drafts"
          ? mocks.features && { features: mocks.features }
          : [],
    isLoading: false,
  }),
  useQueryClient: () => ({ invalidateQueries: vi.fn() }),
  useMutation: () => ({ mutate: vi.fn(), isPending: false }),
}));
vi.mock("@delegora/core/workspace/queries", () => ({
  agentListOptions: () => ({ queryKey: ["agents"] }),
  memberListOptions: () => ({ queryKey: ["members"] }),
  squadListOptions: () => ({ queryKey: ["squads"] }),
  workspaceKeys: { squads: () => ["squads"] },
  workspaceListOptions: () => ({ queryKey: ["workspaces"] }),
}));
vi.mock("@delegora/core/paths", () => ({
  useCurrentWorkspace: () => ({ id: "ws-1", slug: "acme" }),
  useWorkspacePaths: () => ({
    squadDetail: (id: string) => `/acme/squads/${id}`,
    agentDetail: (id: string) => `/acme/agents/${id}`,
  }),
}));
vi.mock("@delegora/core/auth", () => ({
  useAuthStore: (select: (s: { user: { id: string } }) => unknown) => select({ user: { id: "me" } }),
}));
vi.mock("@delegora/core/api", () => ({ api: {} }));
vi.mock("@delegora/core/modals", () => ({
  useModalStore: { getState: () => ({ open: mocks.openModal }) },
}));
vi.mock("@delegora/core/squads/stores", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@delegora/core/squads/stores")>()),
  useSquadsViewStore: (select: (s: typeof mocks.viewState) => unknown) => select(mocks.viewState),
}));
vi.mock("../../common/actor-avatar", () => ({ ActorAvatar: () => null }));
vi.mock("../pack-import/pack-import-dialog", () => ({
  PackImportDialog: ({ open }: { open: boolean }) => (open ? <div role="dialog">pack import</div> : null),
}));

function squad(id: string, name: string, creatorId: string): Squad {
  return {
    id,
    workspace_id: "ws-1",
    name,
    description: "",
    instructions: "",
    avatar_url: null,
    leader_id: `agent-${id}`,
    creator_id: creatorId,
    created_at: "2026-10-01T00:00:00Z",
    updated_at: "2026-10-01T00:00:00Z",
    archived_at: null,
    archived_by: null,
  };
}

function renderPage() {
  const adapter: NavigationAdapter = {
    push: vi.fn(),
    replace: vi.fn(),
    back: vi.fn(),
    pathname: "/acme/squads",
    searchParams: new URLSearchParams(),
    hash: "",
    getShareableUrl: (path) => path,
  };
  renderWithI18n(
    <NavigationProvider value={adapter}>
      <SquadsPage />
    </NavigationProvider>,
  );
}

beforeEach(() => {
  mocks.squads = [squad("s1", "Strike Team", "me"), squad("s2", "Design Crew", "someone")];
  mocks.viewState.scope = "all";
  mocks.viewState.filters = { leaders: [], creators: [] };
  mocks.viewState.setScope.mockReset();
  mocks.viewState.clearFilters.mockReset();
  mocks.openModal.mockReset();
  mocks.features = undefined;
});

describe("SquadsPage header", () => {
  it("titles the page with the scope and picks another scope from the title menu", async () => {
    const user = userEvent.setup();
    renderPage();

    expect(screen.getByRole("heading", { level: 1, name: "All squads" })).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "All squads" }));
    const mine = await screen.findByRole("menuitemradio", { name: /^My squads/ });
    expect(mine).toHaveTextContent("1");
    expect(screen.getByRole("menuitemradio", { name: /^All squads/ })).toHaveTextContent("2");
    await user.click(mine);
    expect(mocks.viewState.setScope).toHaveBeenCalledWith("mine");
  });

  it("lists only the squads in the current scope", () => {
    mocks.viewState.scope = "mine";
    renderPage();

    expect(screen.getByRole("heading", { level: 1, name: "My squads" })).toBeInTheDocument();
    expect(screen.getByText("Strike Team")).toBeInTheDocument();
    expect(screen.queryByText("Design Crew")).not.toBeInTheDocument();
  });

  it("renders the Workflows column header in the table", () => {
    renderPage();
    expect(screen.getByRole("columnheader", { name: "Workflows" })).toBeInTheDocument();
  });

  it("has no search, and offers Reset only while a filter narrows the list", () => {
    renderPage();

    expect(screen.queryByRole("button", { name: /search/i })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Reset" })).not.toBeInTheDocument();
  });

  it("names the active filter count on the filter control, and Reset clears the filters", async () => {
    const user = userEvent.setup();
    mocks.viewState.filters = { leaders: ["agent-s1"], creators: ["me"] };
    renderPage();

    expect(screen.getByRole("button", { name: "2 filters" })).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Reset" }));
    expect(mocks.viewState.clearFilters).toHaveBeenCalled();
  });

  it("keeps display settings and create as icon controls on the right", async () => {
    const user = userEvent.setup();
    renderPage();

    expect(screen.getByRole("button", { name: "Display settings" })).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "New squad" }));
    expect(mocks.openModal).toHaveBeenCalledWith("create-squad");
  });

  it("introduces squads and offers to create the first one when there are none", async () => {
    const user = userEvent.setup();
    mocks.squads = [];
    renderPage();

    const intro = screen.getByRole("region", {
      name: "Put agents in a squad and they work like a team",
    });
    expect(screen.getByRole("link", { name: "Read the docs" })).toHaveAttribute(
      "href",
      "https://delegora.io.vn/docs/squads",
    );
    await user.click(within(intro).getByRole("button", { name: "New squad" }));
    expect(mocks.openModal).toHaveBeenCalledWith("create-squad");
  });
});

describe("SquadsPage import a pack", () => {
  it("offers Import a pack and opens the dialog", async () => {
    const user = userEvent.setup();
    mocks.features = { packs: true };
    renderPage();

    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Import a pack" }));
    expect(screen.getByRole("dialog")).toHaveTextContent("pack import");
  });

  it("offers it while the server has not said, as the squad section does for authoring", () => {
    mocks.features = undefined;
    renderPage();
    expect(screen.getByRole("button", { name: "Import a pack" })).toBeInTheDocument();
  });

  it("hides it when the server says packs are off", () => {
    mocks.features = { packs: false };
    renderPage();
    expect(screen.queryByRole("button", { name: "Import a pack" })).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: "New squad" })).toBeInTheDocument();
  });
});

describe("SquadsPage row actions", () => {
  it("offers Clone on a squad the viewer does not manage, and opens the create form from it", async () => {
    const user = userEvent.setup();
    mocks.viewState.scope = "all";
    renderPage();

    // Rows sort by name, so "Design Crew" (created by someone else) comes first.
    const [rowMenu] = screen.getAllByRole("button", { name: "Squad actions" });
    await user.click(rowMenu!);
    expect(await screen.findByRole("menuitem", { name: "Clone" })).toBeInTheDocument();
    expect(screen.queryByRole("menuitem", { name: "Archive" })).not.toBeInTheDocument();

    await user.click(screen.getByRole("menuitem", { name: "Clone" }));
    expect(mocks.openModal).toHaveBeenCalledWith("create-squad", { cloneFromSquadId: "s2" });
  });
});
