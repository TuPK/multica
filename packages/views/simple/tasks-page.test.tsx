// @vitest-environment jsdom

import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { cleanup, fireEvent, screen } from "@testing-library/react";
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

import { TasksPage } from "./tasks-page";

function navAdapter(): NavigationAdapter {
  return {
    push: vi.fn(),
    replace: vi.fn(),
    back: vi.fn(),
    pathname: "/acme/tasks",
    searchParams: new URLSearchParams(),
    hash: "",
    getShareableUrl: (p) => `https://delegora.io.vn${p}`,
  };
}

function renderTasksPage() {
  const qc = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  return renderWithI18n(
    <QueryClientProvider client={qc}>
      <NavigationProvider value={navAdapter()}>
        <TasksPage />
      </NavigationProvider>
    </QueryClientProvider>,
    { locale: "vi" },
  );
}

describe("TasksPage", () => {
  beforeEach(() => {
    mocks.listIssueStatuses.mockResolvedValue({
      statuses: [
        {
          id: "st-1",
          workspace_id: "ws-1",
          key: "flow_collect",
          name: "Thu thập",
          category: "started",
          color: "#2563eb",
          icon: "",
          position: 10,
          is_system: false,
          archived_at: null,
        },
        {
          id: "st-2",
          workspace_id: "ws-1",
          key: "flow_finished",
          name: "Hoàn thành",
          category: "done",
          color: "#16a34a",
          icon: "",
          position: 11,
          is_system: false,
          archived_at: null,
        },
      ],
    });
    mocks.listRuntimes.mockResolvedValue([
      { id: "rt-1", name: "May 1", status: "online", owner_id: "u-1", visibility: "public" },
      { id: "rt-2", name: "May 2", status: "offline", owner_id: "u-1", visibility: "public" },
    ]);
    mocks.listAgents.mockResolvedValue([
      { id: "ag-1", name: "Lead 1", runtime_id: "rt-1", archived_at: null },
      { id: "ag-2", name: "Lead 2", runtime_id: "rt-2", archived_at: null },
    ]);
    mocks.listSquads.mockResolvedValue([
      { id: "sq-1", name: "Đội giáo dục", leader_id: "ag-1", archived_at: null },
      { id: "sq-2", name: "Đội bất động sản", leader_id: "ag-2", archived_at: null },
    ]);
  });

  afterEach(() => {
    cleanup();
    vi.clearAllMocks();
  });

  it("shows the four active/done groups with exact headings, keeps Đã hủy collapsed, and hides issue identifiers", async () => {
    mocks.listIssues.mockResolvedValue({
      issues: [
        {
          id: "iss-1",
          identifier: "DEV-4",
          title: "Ra đề kiểm tra Toán lớp 6",
          status: "flow_collect",
          assignee_type: "squad",
          assignee_id: "sq-1",
        } as Issue,
        {
          id: "iss-2",
          identifier: "MUL-123",
          title: "Viết tin đăng căn hộ",
          status: "in_progress",
          assignee_type: "squad",
          assignee_id: "sq-2",
        } as Issue,
        {
          id: "iss-3",
          identifier: "MUL-124",
          title: "Thông báo phụ huynh",
          status: "in_review",
          assignee_type: "squad",
          assignee_id: "sq-1",
        } as Issue,
        {
          id: "iss-4",
          identifier: "MUL-125",
          title: "Tư liệu Lịch sử",
          status: "flow_finished",
          assignee_type: "squad",
          assignee_id: "sq-1",
        } as Issue,
        {
          id: "iss-5",
          identifier: "MUL-126",
          title: "Bản nháp cũ đã bỏ",
          status: "cancelled",
          status_category: "closed",
          assignee_type: "squad",
          assignee_id: "sq-1",
        } as Issue,
      ],
      total: 5,
    });

    renderTasksPage();

    expect(await screen.findByText("Ra đề kiểm tra Toán lớp 6")).toBeInTheDocument();

    expect(screen.getByRole("heading", { name: "Đang làm" })).toBeInTheDocument();
    expect(screen.getByRole("heading", { name: "Đang chờ máy" })).toBeInTheDocument();
    expect(screen.getByRole("heading", { name: "Chờ bạn" })).toBeInTheDocument();
    expect(screen.getByRole("heading", { name: "Xong" })).toBeInTheDocument();

    expect(screen.getByText("Viết tin đăng căn hộ")).toBeInTheDocument();
    expect(screen.getByText("Thông báo phụ huynh")).toBeInTheDocument();
    expect(screen.getByText("Tư liệu Lịch sử")).toBeInTheDocument();

    // Cancelled group starts collapsed: trigger is visible, item is hidden until expanded.
    const cancelledToggle = screen.getByRole("button", { name: /Đã hủy/i });
    expect(cancelledToggle).toHaveAttribute("aria-expanded", "false");
    expect(screen.queryByText("Bản nháp cũ đã bỏ")).not.toBeInTheDocument();

    fireEvent.click(cancelledToggle);
    expect(cancelledToggle).toHaveAttribute("aria-expanded", "true");
    expect(await screen.findByText("Bản nháp cũ đã bỏ")).toBeVisible();

    // Issue identifiers never appear as text on screen.
    expect(screen.queryByText(/DEV-4|MUL-123|MUL-124|MUL-125|MUL-126/)).not.toBeInTheDocument();

    const firstLink = screen.getByRole("link", { name: /Ra đề kiểm tra Toán lớp 6/i });
    expect(firstLink).toHaveAttribute(
      "href",
      paths.workspace("acme").taskDetail("DEV-4" as never),
    );
  });

  it("renders an empty state with a link back to home when there are no tasks", async () => {
    mocks.listIssues.mockResolvedValue({ issues: [], total: 0 });
    renderTasksPage();

    expect(await screen.findByText("Chưa có việc nào")).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Bắt đầu một việc" })).toHaveAttribute(
      "href",
      paths.workspace("acme").home(),
    );
  });
});
