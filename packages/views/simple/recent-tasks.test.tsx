// @vitest-environment jsdom

import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { cleanup, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { paths } from "@delegora/core/paths";
import type { Issue, User } from "@delegora/core/types";
import { NavigationProvider, type NavigationAdapter } from "../navigation";
import { renderWithI18n } from "../test/i18n";

const mocks = vi.hoisted(() => ({
  listIssues: vi.fn(),
  listRuntimes: vi.fn(),
  listAgents: vi.fn(),
  listSquads: vi.fn(),
  listIssueStatuses: vi.fn(),
}));

vi.mock("@delegora/core/api", () => ({
  api: {
    listIssues: mocks.listIssues,
    listRuntimes: mocks.listRuntimes,
    listAgents: mocks.listAgents,
    listSquads: mocks.listSquads,
    listIssueStatuses: mocks.listIssueStatuses,
  },
}));

vi.mock("@delegora/core/auth", () => ({
  useAuthStore: (selector: (s: { user: User | null }) => unknown) =>
    selector({
      user: {
        id: "u-1",
        name: "Lan",
        email: "lan@example.com",
        avatar_url: null,
        onboarded_at: "2026-12-01T00:00:00Z",
        onboarding_questionnaire: { role: "teacher" },
        language: "vi",
        profile_description: "",
        timezone: null,
        approval_status: "approved",
        is_platform_staff: false,
        ui_mode: "simple",
        created_at: "2026-12-01T00:00:00Z",
        updated_at: "2026-12-01T00:00:00Z",
      },
    }),
}));

vi.mock("@delegora/core/hooks", async () => {
  const actual = await vi.importActual<typeof import("@delegora/core/hooks")>(
    "@delegora/core/hooks",
  );
  return {
    ...actual,
    useWorkspaceId: () => "ws-1",
  };
});

vi.mock("@delegora/core/paths", async () => {
  const actual = await vi.importActual<typeof import("@delegora/core/paths")>(
    "@delegora/core/paths",
  );
  return {
    ...actual,
    useWorkspacePaths: () => actual.paths.workspace("acme"),
  };
});

import { RecentTasks } from "./recent-tasks";

function navAdapter(): NavigationAdapter {
  return {
    push: vi.fn(),
    replace: vi.fn(),
    back: vi.fn(),
    pathname: "/acme/home",
    searchParams: new URLSearchParams(),
    hash: "",
    getShareableUrl: (p) => `https://delegora.io.vn${p}`,
  };
}

function renderRecent() {
  const qc = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  return renderWithI18n(
    <QueryClientProvider client={qc}>
      <NavigationProvider value={navAdapter()}>
        <RecentTasks />
      </NavigationProvider>
    </QueryClientProvider>,
    { locale: "vi" },
  );
}

describe("RecentTasks", () => {
  beforeEach(() => {
    mocks.listIssueStatuses.mockResolvedValue({ statuses: [] });
    mocks.listRuntimes.mockResolvedValue([
      { id: "rt-1", name: "May 1", status: "online", owner_id: "u-1", visibility: "public" },
    ]);
    mocks.listAgents.mockResolvedValue([
      { id: "ag-1", name: "Lead", runtime_id: "rt-1", archived_at: null },
    ]);
    mocks.listSquads.mockResolvedValue([
      { id: "sq-1", name: "Edu", leader_id: "ag-1", archived_at: null },
    ]);
  });

  afterEach(() => {
    cleanup();
    vi.clearAllMocks();
  });

  it("renders nothing when there are no tasks", async () => {
    mocks.listIssues.mockResolvedValue({ issues: [], total: 0 });
    const { container } = renderRecent();
    await waitFor(() => expect(mocks.listIssues).toHaveBeenCalled());
    expect(container.firstChild).toBeNull();
  });

  it("renders up to 3 recent tasks with simple state labels and no issue identifier", async () => {
    mocks.listIssues.mockResolvedValue({
      issues: [
        {
          id: "iss-1",
          identifier: "MUL-11",
          title: "Đề kiểm tra Toán lớp 6",
          status: "in_progress",
          assignee_type: "squad",
          assignee_id: "sq-1",
        } as Issue,
        {
          id: "iss-2",
          identifier: "MUL-12",
          title: "Thông báo phụ huynh",
          status: "in_review",
          assignee_type: "squad",
          assignee_id: "sq-1",
        } as Issue,
        {
          id: "iss-3",
          identifier: "MUL-13",
          title: "Tư liệu Lịch sử",
          status: "done",
          status_category: "done",
          assignee_type: "squad",
          assignee_id: "sq-1",
        } as Issue,
      ],
      total: 3,
    });

    renderRecent();

    expect(await screen.findByText("Đề kiểm tra Toán lớp 6")).toBeInTheDocument();
    expect(screen.getByText("Đang làm")).toBeInTheDocument();
    expect(screen.getByText("Chờ bạn")).toBeInTheDocument();
    expect(screen.getByText("Xong")).toBeInTheDocument();

    expect(screen.queryByText(/MUL-11/)).not.toBeInTheDocument();
    expect(screen.queryByText(/MUL-12/)).not.toBeInTheDocument();

    const firstLink = screen.getByRole("link", { name: /Đề kiểm tra Toán lớp 6/i });
    expect(firstLink).toHaveAttribute(
      "href",
      paths.workspace("acme").taskDetail("MUL-11" as never),
    );
  });

  it("shows 'Đang chờ máy' when the assigned team's machine is offline", async () => {
    mocks.listRuntimes.mockResolvedValue([
      { id: "rt-1", name: "May 1", status: "offline", owner_id: "u-1", visibility: "public" },
    ]);
    mocks.listIssues.mockResolvedValue({
      issues: [
        {
          id: "iss-1",
          identifier: "MUL-11",
          title: "Đề kiểm tra Toán lớp 6",
          status: "in_progress",
          assignee_type: "squad",
          assignee_id: "sq-1",
        } as Issue,
      ],
      total: 1,
    });

    renderRecent();

    expect(await screen.findByText("Đang chờ máy")).toBeInTheDocument();
  });
});
