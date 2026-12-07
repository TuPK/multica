// @vitest-environment jsdom

import { ApiError } from "@delegora/core/api";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { paths } from "@delegora/core/paths";
import type { AgentTask, Attachment, Comment, Issue, TimelineEntry, User } from "@delegora/core/types";
import { NavigationProvider, type NavigationAdapter } from "../navigation";
import { renderWithI18n } from "../test/i18n";

const mocks = vi.hoisted(() => ({
  getIssue: vi.fn(),
  updateIssue: vi.fn(),
  listTimeline: vi.fn(),
  listTasksByIssue: vi.fn(),
  listAttachments: vi.fn(),
  createComment: vi.fn(),
  rerunIssue: vi.fn(),
  listRuntimes: vi.fn(),
  listAgents: vi.fn(),
  listSquads: vi.fn(),
  listIssueStatuses: vi.fn(),
  openAttachment: vi.fn(),
  captureEvent: vi.fn(),
  toastSuccess: vi.fn(),
  toastError: vi.fn(),
}));

vi.mock("@delegora/core/api", async () => {
  const actual = await vi.importActual<typeof import("@delegora/core/api")>(
    "@delegora/core/api",
  );
  return {
    ...actual,
    api: {
      ...actual.api,
      getIssue: mocks.getIssue,
      updateIssue: mocks.updateIssue,
      listTimeline: mocks.listTimeline,
      listTasksByIssue: mocks.listTasksByIssue,
      listAttachments: mocks.listAttachments,
      createComment: mocks.createComment,
      rerunIssue: mocks.rerunIssue,
      listRuntimes: mocks.listRuntimes,
      listAgents: mocks.listAgents,
      listSquads: mocks.listSquads,
      listIssueStatuses: mocks.listIssueStatuses,
    },
  };
});

vi.mock("@delegora/core/analytics", () => ({
  captureEvent: mocks.captureEvent,
}));

vi.mock("sonner", () => ({
  toast: {
    success: mocks.toastSuccess,
    error: mocks.toastError,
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
    useWorkspaceSlug: () => "acme",
  };
});

vi.mock("../issues/components/deliverables/use-open-attachment", () => ({
  useOpenAttachment: () => ({
    open: mocks.openAttachment,
    modal: null,
  }),
}));

import { TaskDetailPage } from "./task-detail-page";

function navAdapter(): NavigationAdapter {
  return {
    push: vi.fn(),
    replace: vi.fn(),
    back: vi.fn(),
    pathname: "/acme/tasks/DEV-4",
    searchParams: new URLSearchParams(),
    hash: "",
    getShareableUrl: (p) => `https://delegora.io.vn${p}`,
  };
}

function renderTaskDetail(issueRef = "DEV-4") {
  const qc = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  return renderWithI18n(
    <QueryClientProvider client={qc}>
      <NavigationProvider value={navAdapter()}>
        <TaskDetailPage issueRef={issueRef} />
      </NavigationProvider>
    </QueryClientProvider>,
    { locale: "vi" },
  );
}

const BASE_ISSUE: Issue = {
  id: "00000000-0000-4000-8000-000000000004",
  workspace_id: "ws-1",
  number: 4,
  identifier: "DEV-4",
  title: "Ra đề kiểm tra Toán lớp 6",
  description: "Phạm vi chương Phân số",
  status: "in_review",
  status_category: "started",
  priority: "none",
  assignee_type: "squad",
  assignee_id: "sq-1",
  creator_type: "member",
  creator_id: "u-1",
  parent_issue_id: null,
  project_id: null,
  position: 1,
  stage: null,
  start_date: null,
  due_date: null,
  metadata: {},
  properties: {},
  created_at: "2026-12-01T00:00:00Z",
  updated_at: "2026-12-01T01:00:00Z",
};

const DELIVERABLE_ATTACHMENT: Attachment = {
  id: "att-1",
  workspace_id: "ws-1",
  issue_id: BASE_ISSUE.id,
  comment_id: "c-2",
  comment_author_type: "agent",
  comment_author_id: "ag-1",
  comment_created_at: "2026-12-01T01:00:00Z",
  chat_session_id: null,
  chat_message_id: null,
  uploader_type: "agent",
  uploader_id: "ag-1",
  filename: "de-kiem-tra-toan-6.docx",
  url: "/api/attachments/att-1",
  download_url: "/api/attachments/att-1/download",
  markdown_url: "/api/attachments/att-1/download",
  content_type: "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
  size_bytes: 24576,
  created_at: "2026-12-01T01:00:00Z",
};

describe("TaskDetailPage", () => {
  beforeEach(() => {
    mocks.listIssueStatuses.mockResolvedValue({ statuses: [] });
    mocks.listRuntimes.mockResolvedValue([
      { id: "rt-1", name: "May 1", status: "online", owner_id: "u-1", visibility: "public" },
    ]);
    mocks.listAgents.mockResolvedValue([
      { id: "ag-1", name: "Trưởng đội", runtime_id: "rt-1", archived_at: null },
    ]);
    mocks.listSquads.mockResolvedValue([
      { id: "sq-1", name: "Đội giáo dục", leader_id: "ag-1", archived_at: null },
    ]);
    mocks.getIssue.mockResolvedValue(BASE_ISSUE);
    mocks.listTasksByIssue.mockResolvedValue([]);
    mocks.listAttachments.mockResolvedValue([DELIVERABLE_ATTACHMENT]);
    mocks.listTimeline.mockResolvedValue([
      {
        type: "comment",
        id: "c-1",
        actor_type: "agent",
        actor_id: "ag-1",
        comment_type: "comment",
        created_at: "2026-12-01T00:10:00Z",
        content: "Bản nháp ban đầu",
      } as TimelineEntry,
      {
        type: "comment",
        id: "c-2",
        actor_type: "agent",
        actor_id: "ag-1",
        comment_type: "comment",
        created_at: "2026-12-01T01:00:00Z",
        content: "Đã hoàn thành đề kiểm tra và đáp án kèm theo.",
        attachments: [DELIVERABLE_ATTACHMENT],
      } as TimelineEntry,
    ]);
  });

  afterEach(() => {
    cleanup();
    vi.clearAllMocks();
  });

  it("displays title, state, last assistant comment, deliverable file, full view link, and no issue identifier", async () => {
    renderTaskDetail();

    expect(await screen.findByText("Ra đề kiểm tra Toán lớp 6")).toBeInTheDocument();
    expect(screen.getByText("Chờ bạn")).toBeInTheDocument();

    // Only the last assistant comment is displayed as the result.
    expect(
      await screen.findByText(/Đã hoàn thành đề kiểm tra và đáp án kèm theo\./),
    ).toBeInTheDocument();
    expect(screen.queryByText(/Bản nháp ban đầu/)).not.toBeInTheDocument();

    // Deliverable file is shown and clickable.
    const fileBtn = await screen.findByRole("button", { name: /de-kiem-tra-toan-6\.docx/i });
    fireEvent.click(fileBtn);
    expect(mocks.openAttachment).toHaveBeenCalledWith(
      expect.objectContaining({ id: "att-1", filename: "de-kiem-tra-toan-6.docx" }),
    );

    // Link to full issue view exists and points to issueDetail.
    const fullLink = screen.getByRole("link", { name: "Xem đầy đủ" });
    expect(fullLink).toHaveAttribute(
      "href",
      paths.workspace("acme").issueDetail("DEV-4" as never),
    );

    // Issue identifier never appears as visible text.
    expect(screen.queryByText(/DEV-4/)).not.toBeInTheDocument();
  });

  it("submits 'Yêu cầu sửa' as a comment without changing status", async () => {
    mocks.createComment.mockResolvedValue({
      id: "c-new",
      issue_id: BASE_ISSUE.id,
      author_type: "member",
      author_id: "u-1",
      content: "Giảm độ khó câu cuối giúp mình",
      type: "comment",
      created_at: "2026-12-01T02:00:00Z",
      updated_at: "2026-12-01T02:00:00Z",
    } as Comment);

    renderTaskDetail();
    await screen.findByText("Ra đề kiểm tra Toán lớp 6");

    const input = screen.getByLabelText("Yêu cầu sửa");
    fireEvent.change(input, { target: { value: "Giảm độ khó câu cuối giúp mình" } });
    fireEvent.click(screen.getByRole("button", { name: "Yêu cầu sửa" }));

    await waitFor(() =>
      expect(mocks.createComment).toHaveBeenCalledWith(
        BASE_ISSUE.id,
        "Giảm độ khó câu cuối giúp mình",
        undefined,
        undefined,
        undefined,
        undefined,
        undefined,
      ),
    );
    expect(mocks.updateIssue).not.toHaveBeenCalled();
  });

  it("marks the task done with status 'done' and still fires toast if unmounted before settling", async () => {
    let resolveUpdate!: (issue: Issue) => void;
    mocks.updateIssue.mockImplementation(
      () =>
        new Promise<Issue>((resolve) => {
          resolveUpdate = resolve;
        }),
    );

    const { unmount } = renderTaskDetail();
    await screen.findByText("Ra đề kiểm tra Toán lớp 6");

    fireEvent.click(screen.getByRole("button", { name: "Xong" }));
    await waitFor(() =>
      expect(mocks.updateIssue).toHaveBeenCalledWith(BASE_ISSUE.id, { status: "done" }),
    );

    unmount();
    resolveUpdate({ ...BASE_ISSUE, status: "done", status_category: "done" });

    await waitFor(() => expect(mocks.toastSuccess).toHaveBeenCalled());
    expect(mocks.captureEvent).toHaveBeenCalledWith("simple_task_marked_done");
  });

  it("does not emit simple_task_marked_done when marking done fails", async () => {
    mocks.updateIssue.mockRejectedValue(new Error("network error"));

    renderTaskDetail();
    await screen.findByText("Ra đề kiểm tra Toán lớp 6");

    fireEvent.click(screen.getByRole("button", { name: "Xong" }));
    await waitFor(() => expect(mocks.toastError).toHaveBeenCalled());
    expect(mocks.captureEvent).not.toHaveBeenCalled();
  });

  it("explains a sign-off refusal instead of the generic failure", async () => {
    mocks.updateIssue.mockRejectedValue(
      new ApiError("this work is completed by a credentialed member", 403, "Forbidden", { code: "signoff_required" }),
    );

    renderTaskDetail();
    await screen.findByText("Ra đề kiểm tra Toán lớp 6");

    fireEvent.click(screen.getByRole("button", { name: "Xong" }));
    await waitFor(() =>
      expect(mocks.toastError).toHaveBeenCalledWith(
        "Chỉ thành viên có hồ sơ hành nghề đã xác nhận mới chuyển việc này sang xong. Nhờ họ hoàn tất.",
      ),
    );
  });

  it("shows 'Chưa làm được' and 'Thử lại' calling rerunIssue when last run failed and issue is blocked", async () => {
    mocks.getIssue.mockResolvedValue({ ...BASE_ISSUE, status: "blocked" });
    mocks.listTimeline.mockResolvedValue([]);
    mocks.listAttachments.mockResolvedValue([]);
    mocks.listTasksByIssue.mockResolvedValue([
      {
        id: "task-last",
        agent_id: "ag-1",
        runtime_id: "rt-1",
        issue_id: BASE_ISSUE.id,
        status: "failed",
        error: "Exited with error",
        created_at: "2026-12-01T01:00:00Z",
      } as AgentTask,
    ]);
    mocks.rerunIssue.mockResolvedValue({ id: "task-rerun" } as AgentTask);

    renderTaskDetail();

    expect(await screen.findByText("Chưa làm được")).toBeInTheDocument();
    const retryBtn = screen.getByRole("button", { name: "Thử lại" });
    fireEvent.click(retryBtn);

    await waitFor(() => expect(mocks.rerunIssue).toHaveBeenCalledWith(BASE_ISSUE.id));
  });

  it("renders the exact 'Thiếu' list from the stop comment when blocked on missing inputs and submits additions as a comment", async () => {
    mocks.getIssue.mockResolvedValue({ ...BASE_ISSUE, status: "blocked" });
    mocks.listAttachments.mockResolvedValue([]);
    mocks.listTimeline.mockResolvedValue([
      {
        type: "comment",
        id: "c-stop",
        actor_type: "system",
        actor_id: "sys",
        comment_type: "comment",
        created_at: "2026-12-01T01:00:00Z",
        content: [
          "BLOCKED · stop 1 · thiếu căn cứ",
          "Thiếu:",
          "- Bản chụp giấy chứng nhận",
          "- Diện tích sử dụng thực tế",
          "Lý do: Chưa đính kèm giấy tờ",
          "Các task đã chạy:",
          "- reader",
        ].join("\n"),
      } as TimelineEntry,
    ]);
    mocks.createComment.mockResolvedValue({
      id: "c-add",
      issue_id: BASE_ISSUE.id,
      author_type: "member",
      author_id: "u-1",
      content: "Diện tích thực tế là 72m2",
      type: "comment",
      created_at: "2026-12-01T02:00:00Z",
      updated_at: "2026-12-01T02:00:00Z",
    } as Comment);

    renderTaskDetail();

    expect(await screen.findByText("Bản chụp giấy chứng nhận")).toBeInTheDocument();
    expect(screen.getByText("Diện tích sử dụng thực tế")).toBeInTheDocument();

    const input = screen.getByLabelText("Thông tin bổ sung");
    fireEvent.change(input, { target: { value: "Diện tích thực tế là 72m2" } });
    fireEvent.click(screen.getByRole("button", { name: "Gửi bổ sung" }));

    await waitFor(() =>
      expect(mocks.createComment).toHaveBeenCalledWith(
        BASE_ISSUE.id,
        "Diện tích thực tế là 72m2",
        undefined,
        undefined,
        undefined,
        undefined,
        undefined,
      ),
    );
  });
});
