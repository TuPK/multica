// @vitest-environment jsdom

import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { renderHook, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { AgentTask, Issue, TimelineEntry, User } from "@delegora/core/types";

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

import {
  findLastAssistantComment,
  findMissingInputItems,
  isLatestTaskFailed,
  parseMissingInputItems,
  useSimpleTasks,
} from "./use-simple-tasks";

function wrapperFor(qc: QueryClient) {
  return function Wrapper({ children }: { children: React.ReactNode }) {
    return <QueryClientProvider client={qc}>{children}</QueryClientProvider>;
  };
}

describe("useSimpleTasks", () => {
  beforeEach(() => {
    mocks.listIssueStatuses.mockResolvedValue({
      statuses: [
        {
          id: "st-custom-done",
          workspace_id: "ws-1",
          key: "delivered",
          name: "Delivered",
          category: "done",
          color: "#16a34a",
          icon: "",
          position: 10,
          is_system: false,
          archived_at: null,
        },
        {
          id: "st-custom-cancelled",
          workspace_id: "ws-1",
          key: "discarded",
          name: "Discarded",
          category: "closed",
          color: "#6b7280",
          icon: "",
          position: 11,
          is_system: false,
          archived_at: null,
        },
      ],
    });
    mocks.listRuntimes.mockResolvedValue([
      { id: "rt-1", name: "May 1", status: "online", owner_id: "u-1", visibility: "public" },
      { id: "rt-off", name: "May 2", status: "offline", owner_id: "u-1", visibility: "public" },
    ]);
    mocks.listAgents.mockResolvedValue([
      { id: "ag-on", name: "Lead On", runtime_id: "rt-1", archived_at: null },
      { id: "ag-off", name: "Lead Off", runtime_id: "rt-off", archived_at: null },
    ]);
    mocks.listSquads.mockResolvedValue([
      { id: "sq-on", name: "Edu", leader_id: "ag-on", archived_at: null },
      { id: "sq-off", name: "Broker", leader_id: "ag-off", archived_at: null },
    ]);
  });

  afterEach(() => {
    vi.clearAllMocks();
  });

  it("queries squad-assigned issues created/requested by the user and groups by categoryOf", async () => {
    mocks.listIssues.mockResolvedValue({
      issues: [
        {
          id: "i-1",
          identifier: "DEV-1",
          title: "Việc 1",
          status: "in_progress",
          assignee_type: "squad",
          assignee_id: "sq-on",
        } as Issue,
        {
          id: "i-2",
          identifier: "DEV-2",
          title: "Việc 2",
          status: "todo",
          assignee_type: "squad",
          assignee_id: "sq-off",
        } as Issue,
        {
          id: "i-3",
          identifier: "DEV-3",
          title: "Việc 3",
          status: "blocked",
          assignee_type: "squad",
          assignee_id: "sq-on",
        } as Issue,
        {
          id: "i-4",
          identifier: "DEV-4",
          title: "Việc 4",
          status: "delivered",
          assignee_type: "squad",
          assignee_id: "sq-on",
        } as Issue,
        {
          id: "i-5",
          identifier: "DEV-5",
          title: "Việc 5",
          status: "discarded",
          assignee_type: "squad",
          assignee_id: "sq-on",
        } as Issue,
      ],
      total: 5,
    });

    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const { result } = renderHook(() => useSimpleTasks(), { wrapper: wrapperFor(qc) });

    await waitFor(() => expect(result.current.isLoading).toBe(false));

    expect(mocks.listIssues).toHaveBeenCalledWith(
      expect.objectContaining({
        created_by_user_id: "u-1",
        assignee_types: ["squad"],
      }),
    );

    expect(result.current.grouped.working.map((t) => t.issue.id)).toEqual(["i-1"]);
    expect(result.current.grouped.waiting_machine.map((t) => t.issue.id)).toEqual(["i-2"]);
    expect(result.current.grouped.needs_you.map((t) => t.issue.id)).toEqual(["i-3"]);
    expect(result.current.grouped.done.map((t) => t.issue.id)).toEqual(["i-4"]);
    expect(result.current.grouped.cancelled.map((t) => t.issue.id)).toEqual(["i-5"]);
  });
});

describe("simple task detail helpers", () => {
  it("extracts exact Thiếu items from a stop1 comment", () => {
    const content = [
      "BLOCKED · stop 1 · thiếu căn cứ",
      "Thiếu:",
      "- Bản chụp sổ đỏ",
      "- Diện tích thông thủy",
      "Lý do: Không có trong tài liệu đính kèm",
      "Các task đã chạy:",
      "- reader",
    ].join("\n");

    expect(parseMissingInputItems(content)).toEqual([
      "Bản chụp sổ đỏ",
      "Diện tích thông thủy",
    ]);
  });

  it("extracts Missing items from an English stop1 comment", () => {
    const content = [
      "BLOCKED · stop 1 · missing evidence",
      "Missing:",
      "- Proof of title",
      "Reason: Not attached",
    ].join("\n");

    expect(parseMissingInputItems(content)).toEqual(["Proof of title"]);
  });

  it("finds missing items only from the latest stop comment", () => {
    const entries: TimelineEntry[] = [
      {
        type: "comment",
        id: "c-1",
        actor_type: "system",
        actor_id: "sys",
        created_at: "2026-12-01T01:00:00Z",
        content: "Thiếu:\n- Mục cũ",
      },
      {
        type: "comment",
        id: "c-2",
        actor_type: "member",
        actor_id: "u-1",
        created_at: "2026-12-01T02:00:00Z",
        content: "Đã gửi mục cũ",
      },
      {
        type: "comment",
        id: "c-3",
        actor_type: "agent",
        actor_id: "ag-1",
        created_at: "2026-12-01T03:00:00Z",
        content: "BLOCKED · stop 1 · thiếu căn cứ\nThiếu:\n- Ma trận đề\nLý do: Thiếu ma trận",
      },
    ];

    expect(findMissingInputItems(entries)).toEqual(["Ma trận đề"]);
  });

  it("finds the last non-system assistant comment", () => {
    const entries: TimelineEntry[] = [
      {
        type: "comment",
        id: "c-1",
        actor_type: "agent",
        actor_id: "ag-1",
        comment_type: "comment",
        created_at: "2026-12-01T01:00:00Z",
        content: "Bản nháp 1",
      },
      {
        type: "comment",
        id: "c-2",
        actor_type: "member",
        actor_id: "u-1",
        comment_type: "comment",
        created_at: "2026-12-01T02:00:00Z",
        content: "Sửa lại giúp mình",
      },
      {
        type: "comment",
        id: "c-3",
        actor_type: "agent",
        actor_id: "ag-1",
        comment_type: "comment",
        created_at: "2026-12-01T03:00:00Z",
        content: "Bản hoàn chỉnh",
      },
      {
        type: "comment",
        id: "c-4",
        actor_type: "agent",
        actor_id: "ag-1",
        comment_type: "system",
        created_at: "2026-12-01T04:00:00Z",
        content: "task failed notice",
      },
    ];

    expect(findLastAssistantComment(entries)?.id).toBe("c-3");
  });

  it("detects when the latest task failed", () => {
    const failedLast: AgentTask[] = [
      { id: "t-1", status: "completed", created_at: "2026-12-01T01:00:00Z" } as AgentTask,
      { id: "t-2", status: "failed", created_at: "2026-12-01T02:00:00Z" } as AgentTask,
    ];
    const retriedRunning: AgentTask[] = [
      { id: "t-1", status: "failed", created_at: "2026-12-01T01:00:00Z" } as AgentTask,
      { id: "t-2", status: "running", created_at: "2026-12-01T02:00:00Z" } as AgentTask,
    ];

    expect(isLatestTaskFailed(failedLast)).toBe(true);
    expect(isLatestTaskFailed(retriedRunning)).toBe(false);
    expect(isLatestTaskFailed([])).toBe(false);
  });
});
