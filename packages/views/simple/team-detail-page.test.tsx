// @vitest-environment jsdom

import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { cleanup, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { Agent, Issue, Squad } from "@delegora/core/types";
import { NavigationProvider, type NavigationAdapter } from "../navigation";
import { renderWithI18n } from "../test/i18n";

const mocks = vi.hoisted(() => ({
  listSquads: vi.fn(),
  listSquadMembers: vi.fn(),
  listAgents: vi.fn(),
  listIssues: vi.fn(),
}));

vi.mock("@delegora/core/api", () => ({
  api: {
    listSquads: mocks.listSquads,
    listSquadMembers: mocks.listSquadMembers,
    listAgents: mocks.listAgents,
    listIssues: mocks.listIssues,
  },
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

import { TeamDetailPage } from "./team-detail-page";

const SQUAD_ID = "sq-1";

function squad(): Squad {
  return {
    id: SQUAD_ID,
    workspace_id: "ws-1",
    name: "Đội Soạn Bài",
    description: "Soạn bài giảng và đề kiểm tra",
    instructions: "",
    avatar_url: null,
    leader_id: "a-2",
    creator_id: "u-1",
    created_at: "2026-12-01T00:00:00Z",
    updated_at: "2026-12-01T00:00:00Z",
    archived_at: null,
    archived_by: null,
  };
}

function agent(id: string, name: string, overrides: Partial<Agent> = {}): Agent {
  return {
    id,
    name,
    description: `Việc của ${name}`,
    archived_at: null,
    ...overrides,
  } as Agent;
}

function navAdapter(): NavigationAdapter {
  return {
    push: vi.fn(),
    replace: vi.fn(),
    back: vi.fn(),
    pathname: `/acme/team/${SQUAD_ID}`,
    searchParams: new URLSearchParams(),
    hash: "",
    getShareableUrl: (p) => `https://delegora.io.vn${p}`,
  };
}

function renderDetail() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return renderWithI18n(
    <QueryClientProvider client={qc}>
      <NavigationProvider value={navAdapter()}>
        <TeamDetailPage squadId={SQUAD_ID} />
      </NavigationProvider>
    </QueryClientProvider>,
    { locale: "vi" },
  );
}

describe("TeamDetailPage", () => {
  beforeEach(() => {
    mocks.listSquads.mockResolvedValue([squad()]);
    mocks.listSquadMembers.mockResolvedValue([
      { id: "m-1", squad_id: SQUAD_ID, member_type: "agent", member_id: "a-1", role: "member", created_at: "" },
      { id: "m-2", squad_id: SQUAD_ID, member_type: "agent", member_id: "a-2", role: "leader", created_at: "" },
      { id: "m-3", squad_id: SQUAD_ID, member_type: "agent", member_id: "a-3", role: "member", created_at: "" },
    ]);
    mocks.listAgents.mockResolvedValue([
      agent("a-1", "Trợ lý Soạn Đề"),
      agent("a-2", "Trợ lý Điều Phối"),
      agent("a-3", "Trợ lý Kiểm Tra", { managed: true }),
    ]);
    mocks.listIssues.mockResolvedValue({
      issues: [
        { id: "i-1", title: "Soạn bài tuần này", status: "in_progress", assignee_id: SQUAD_ID, identifier: "MUL-1" } as unknown as Issue,
        { id: "i-2", title: "Việc đội khác", status: "todo", assignee_id: "sq-2" } as unknown as Issue,
      ],
      total: 2,
    });
  });

  afterEach(() => {
    cleanup();
    vi.clearAllMocks();
  });

  it("shows the team and its assistants with plain labels", async () => {
    renderDetail();

    expect(await screen.findByRole("heading", { name: "Đội Soạn Bài" })).toBeInTheDocument();
    expect(screen.getByText("Soạn bài giảng và đề kiểm tra")).toBeInTheDocument();
    expect(screen.getByText("Trợ lý Điều Phối")).toBeInTheDocument();
    expect(screen.getByText("Trưởng nhóm")).toBeInTheDocument();
    expect(screen.getByText("Trợ lý Kiểm Tra")).toBeInTheDocument();
    expect(screen.getByText("Delegora quản lý")).toBeInTheDocument();
  });

  it("lists only this team's recent work", async () => {
    renderDetail();

    expect(await screen.findByText("Soạn bài tuần này")).toBeInTheDocument();
    expect(screen.queryByText("Việc đội khác")).not.toBeInTheDocument();
  });

  it("shows no model, runtime, environment, or edit controls", async () => {
    renderDetail();
    await screen.findByRole("heading", { name: "Đội Soạn Bài" });

    expect(screen.queryByText(/model|runtime|MCP|biến môi trường|daemon/i)).toBeNull();
    expect(screen.queryByRole("button", { name: /sửa|xóa|đổi tên|edit|delete|rename/i })).toBeNull();
  });
});
