// @vitest-environment jsdom

import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { cleanup, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { Issue, Squad } from "@delegora/core/types";
import { NavigationProvider, type NavigationAdapter } from "../navigation";
import { renderWithI18n } from "../test/i18n";

const mocks = vi.hoisted(() => ({
  listIssues: vi.fn(),
  listSquads: vi.fn(),
  listRuntimes: vi.fn(),
  listAgents: vi.fn(),
  listSquadMembers: vi.fn(),
}));

vi.mock("@delegora/core/api", () => ({
  api: {
    listIssues: mocks.listIssues,
    listSquads: mocks.listSquads,
    listRuntimes: mocks.listRuntimes,
    listAgents: mocks.listAgents,
    listSquadMembers: mocks.listSquadMembers,
  },
}));

vi.mock("@delegora/core/auth", () => ({
  useAuthStore: (selector: (s: { user: { id: string } }) => unknown) =>
    selector({ user: { id: "u-1" } }),
}));

vi.mock("@delegora/core/hooks", async () => {
  const actual = await vi.importActual<typeof import("@delegora/core/hooks")>(
    "@delegora/core/hooks",
  );
  return { ...actual, useWorkspaceId: () => "ws-1" };
});

vi.mock("@delegora/core/paths", async () => {
  const actual = await vi.importActual<typeof import("@delegora/core/paths")>(
    "@delegora/core/paths",
  );
  return { ...actual, useWorkspacePaths: () => actual.paths.workspace("acme") };
});

import { TeamPage } from "./team-page";

function squad(id: string, name: string, archived = false): Squad {
  return {
    id,
    workspace_id: "ws-1",
    name,
    description: `Mô tả ${name}`,
    instructions: "",
    avatar_url: null,
    leader_id: "agent-1",
    creator_id: "u-1",
    created_at: "2026-12-01T00:00:00Z",
    updated_at: "2026-12-01T00:00:00Z",
    archived_at: archived ? "2026-12-02T00:00:00Z" : null,
    archived_by: null,
  };
}

function issue(id: string, status: string, assignee_id: string): Issue {
  return { id, status, assignee_id, assignee_type: "squad" } as unknown as Issue;
}

function navAdapter(): NavigationAdapter {
  return {
    push: vi.fn(),
    replace: vi.fn(),
    back: vi.fn(),
    pathname: "/acme/team",
    searchParams: new URLSearchParams(),
    hash: "",
    getShareableUrl: (p) => `https://delegora.io.vn${p}`,
  };
}

function renderTeamPage() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return renderWithI18n(
    <QueryClientProvider client={qc}>
      <NavigationProvider value={navAdapter()}>
        <TeamPage />
      </NavigationProvider>
    </QueryClientProvider>,
    { locale: "vi" },
  );
}

describe("TeamPage", () => {
  beforeEach(() => {
    mocks.listSquads.mockResolvedValue([
      squad("sq-1", "Đội Soạn Bài"),
      squad("sq-2", "Đội Lịch Học"),
      squad("sq-old", "Đội Cũ", true),
    ]);
    mocks.listRuntimes.mockResolvedValue([]);
    mocks.listAgents.mockResolvedValue([
      { id: "ag-1", name: "Trợ lý Soạn", description: "Soạn đề", archived_at: null },
      { id: "ag-2", name: "Trợ lý Riêng", description: "Việc riêng", archived_at: null },
    ]);
    mocks.listSquadMembers.mockImplementation(async (squadId: string) =>
      squadId === "sq-1"
        ? [{ id: "m-1", squad_id: "sq-1", member_type: "agent", member_id: "ag-1", role: "leader", created_at: "" }]
        : [],
    );
    mocks.listIssues.mockResolvedValue({
      issues: [
        issue("i-1", "in_progress", "sq-1"),
        issue("i-2", "todo", "sq-1"),
        issue("i-3", "in_review", "sq-2"),
        issue("i-4", "done", "sq-2"),
      ],
      total: 4,
    });
  });

  afterEach(() => {
    cleanup();
    vi.clearAllMocks();
  });

  it("shows one card per active team with its plain status", async () => {
    renderTeamPage();

    expect(await screen.findByText("Đang làm: 2 việc")).toBeInTheDocument();
    expect(screen.getByText("Cần bạn xem: 1 việc")).toBeInTheDocument();
    expect(screen.queryByText("Đội Cũ")).not.toBeInTheDocument();
  });

  it("lists assistants outside every team under their own heading", async () => {
    renderTeamPage();

    expect(await screen.findByText("Trợ lý riêng")).toBeInTheDocument();
    expect(screen.getByText("Trợ lý Riêng")).toBeInTheDocument();
    expect(screen.queryByText("Trợ lý Soạn", { exact: true })).not.toBeInTheDocument();
  });

  it("offers no edit, delete, or runtime controls", async () => {
    renderTeamPage();
    await screen.findByText("Đội Soạn Bài");

    expect(screen.queryByRole("button", { name: /sửa|xóa|đổi|edit|delete|rename/i })).toBeNull();
    expect(screen.queryByText(/runtime|model|daemon|token/i)).toBeNull();
  });

  it("shows an empty state when there are no teams", async () => {
    mocks.listSquads.mockResolvedValue([]);
    renderTeamPage();

    expect(await screen.findByText("Chưa có đội nào")).toBeInTheDocument();
  });
});
