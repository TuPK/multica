// @vitest-environment jsdom

import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { paths } from "@delegora/core/paths";
import { jobsFor, useJobDraftStore, type StartJobResult } from "@delegora/core/simple";
import type { Issue, User } from "@delegora/core/types";
import { NavigationProvider, type NavigationAdapter } from "../navigation";
import { renderWithI18n } from "../test/i18n";

const mocks = vi.hoisted(() => ({
  push: vi.fn(),
  uploadFile: vi.fn(),
  listRuntimes: vi.fn(),
  listAgents: vi.fn(),
  listSquads: vi.fn(),
  mutateAsync: vi.fn(),
  captureEvent: vi.fn(),
  isPending: false,
  toastError: vi.fn(),
}));

vi.mock("@delegora/core/api", () => ({
  api: {
    uploadFile: mocks.uploadFile,
    listRuntimes: mocks.listRuntimes,
    listAgents: mocks.listAgents,
    listSquads: mocks.listSquads,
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

vi.mock("@delegora/core/analytics", () => ({
  captureEvent: mocks.captureEvent,
}));

vi.mock("@delegora/core/simple", async () => {
  const actual = await vi.importActual<typeof import("@delegora/core/simple")>(
    "@delegora/core/simple",
  );
  return {
    ...actual,
    useStartJob: () => ({
      mutateAsync: mocks.mutateAsync,
      isPending: mocks.isPending,
    }),
  };
});

vi.mock("sonner", () => ({
  toast: { error: mocks.toastError, success: vi.fn() },
}));

import { JobForm } from "./job-form";

const TEACHER_TEST = jobsFor("teacher").find((j) => j.id === "teacher_test")!;

function navAdapter(): NavigationAdapter {
  return {
    push: mocks.push,
    replace: vi.fn(),
    back: vi.fn(),
    pathname: "/acme/home",
    searchParams: new URLSearchParams(),
    hash: "",
    getShareableUrl: (p) => `https://delegora.io.vn${p}`,
  };
}

function renderForm(job = TEACHER_TEST, props?: { onSuccess?: (issue: Issue) => void }) {
  const qc = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  return renderWithI18n(
    <QueryClientProvider client={qc}>
      <NavigationProvider value={navAdapter()}>
        <JobForm job={job} onSuccess={props?.onSuccess} />
      </NavigationProvider>
    </QueryClientProvider>,
    { locale: "vi" },
  );
}

function fillTeacherTestRequiredFields() {
  fireEvent.change(screen.getByLabelText("Môn"), { target: { value: "Toán" } });
  fireEvent.change(screen.getByLabelText("Lớp"), { target: { value: "6" } });
  fireEvent.change(screen.getByLabelText("Thời gian làm bài"), {
    target: { value: "45 phút" },
  });
  fireEvent.change(screen.getByLabelText("Thang điểm"), {
    target: { value: "10" },
  });
  fireEvent.change(screen.getByLabelText("Phạm vi bài"), {
    target: { value: "Chương Phân số" },
  });
}

describe("JobForm", () => {
  beforeEach(() => {
    useJobDraftStore.setState({ drafts: {} });
    mocks.isPending = false;
    mocks.listRuntimes.mockResolvedValue([]);
    mocks.listAgents.mockResolvedValue([]);
    mocks.listSquads.mockResolvedValue([]);
    mocks.uploadFile.mockResolvedValue({
      id: "att-1",
      filename: "de-cuong.pdf",
      content_type: "application/pdf",
      size_bytes: 1200,
      url: "/files/att-1",
    });
  });

  afterEach(() => {
    cleanup();
    vi.clearAllMocks();
  });

  it("disables Bắt đầu when required fields are missing or when submitting, and pre-fills defaults", () => {
    renderForm();

    expect(screen.getByLabelText("Ma trận")).toHaveValue(
      TEACHER_TEST.text.vi!.fields.matrix!.default,
    );
    expect(
      screen.getByText(/Không nhập thông tin cá nhân của học sinh hoặc người vay/),
    ).toBeInTheDocument();

    const submitBtn = screen.getByRole("button", { name: /Bắt đầu/i });
    expect(submitBtn).toBeDisabled();

    fillTeacherTestRequiredFields();
    expect(submitBtn).toBeEnabled();

    cleanup();
    mocks.isPending = true;
    renderForm();
    expect(screen.getByRole("button", { name: /Bắt đầu|Đang/i })).toBeDisabled();
  });

  it("shows no_machine message with link to runtimes and keeps draft values", async () => {
    mocks.mutateAsync.mockResolvedValue({ kind: "no_machine" } satisfies StartJobResult);
    renderForm();
    fillTeacherTestRequiredFields();

    fireEvent.click(screen.getByRole("button", { name: /Bắt đầu/i }));

    expect(await screen.findByText(/Chưa có máy làm việc/)).toBeInTheDocument();
    const connectLink = screen.getByRole("link", { name: /Kết nối máy/i });
    expect(connectLink).toHaveAttribute("href", paths.workspace("acme").runtimes());
    expect(screen.getByLabelText("Môn")).toHaveValue("Toán");
    expect(useJobDraftStore.getState().drafts[TEACHER_TEST.id]?.values.subject).toBe("Toán");
  });

  it("shows needed assistant count on quota failure without clearing draft", async () => {
    mocks.mutateAsync.mockResolvedValue({
      kind: "quota",
      limit: 6,
      used: 3,
      needed: 4,
    } satisfies StartJobResult);
    renderForm();
    fillTeacherTestRequiredFields();

    fireEvent.click(screen.getByRole("button", { name: /Bắt đầu/i }));

    expect(await screen.findByText(/4/)).toBeInTheDocument();
    expect(screen.getByText(/trợ lý/i)).toBeInTheDocument();
    expect(screen.getByLabelText("Môn")).toHaveValue("Toán");
  });

  it("shows failed parts and Retry button on install_failed, and retries startJob", async () => {
    mocks.mutateAsync.mockResolvedValueOnce({
      kind: "install_failed",
      outcome: {
        agents: [
          { role: "lead", name: "Trưởng nhóm", id: "a-1", status: "created" },
          { role: "reviewer", name: "Người rà đề", id: null, status: "failed", error: "timeout" },
        ],
        squad: { id: null, status: "failed", error: "missing member" },
        workflow: { status: "skipped" },
        skills: { status: "skipped" },
        routines: [],
        sources: { status: "skipped", written: 0, failed: 0 },
      },
    } satisfies StartJobResult);

    renderForm();
    fillTeacherTestRequiredFields();
    fireEvent.click(screen.getByRole("button", { name: /Bắt đầu/i }));

    expect(await screen.findByText(/Người rà đề/)).toBeInTheDocument();
    const retryBtn = screen.getByRole("button", { name: /Thử lại/i });
    expect(retryBtn).toBeInTheDocument();

    mocks.mutateAsync.mockResolvedValueOnce({
      kind: "started",
      issue: { id: "iss-1", identifier: "MUL-99", title: "Đề kiểm tra Toán lớp 6" } as Issue,
    } satisfies StartJobResult);
    fireEvent.click(retryBtn);

    await waitFor(() => expect(mocks.mutateAsync).toHaveBeenCalledTimes(2));
  });

  it("preserves values and attachments across unmount and remount", async () => {
    const view = renderForm();
    fillTeacherTestRequiredFields();

    const file = new File(["content"], "de-cuong.pdf", { type: "application/pdf" });
    const fileInput = document.querySelector('input[type="file"]') as HTMLInputElement;
    fireEvent.change(fileInput, { target: { files: [file] } });

    await waitFor(() => expect(mocks.uploadFile).toHaveBeenCalledTimes(1));
    await waitFor(() =>
      expect(
        useJobDraftStore.getState().drafts[TEACHER_TEST.id]?.attachmentIds,
      ).toEqual(["att-1"]),
    );

    view.unmount();

    renderForm();
    expect(screen.getByLabelText("Môn")).toHaveValue("Toán");
    expect(screen.getByLabelText("Phạm vi bài")).toHaveValue("Chương Phân số");
    expect(screen.getByText(/de-cuong\.pdf/)).toBeInTheDocument();
  });

  it("clears draft and navigates to taskDetail on success", async () => {
    const onSuccess = vi.fn();
    mocks.mutateAsync.mockResolvedValue({
      kind: "started",
      issue: { id: "iss-1", identifier: "MUL-101", title: "Đề kiểm tra Toán lớp 6" } as Issue,
    } satisfies StartJobResult);

    renderForm(TEACHER_TEST, { onSuccess });
    fillTeacherTestRequiredFields();
    fireEvent.click(screen.getByRole("button", { name: /Bắt đầu/i }));

    await waitFor(() => {
      expect(mocks.push).toHaveBeenCalledWith(
        paths.workspace("acme").taskDetail("MUL-101" as never),
      );
    });
    expect(useJobDraftStore.getState().drafts[TEACHER_TEST.id]).toBeUndefined();
    expect(onSuccess).toHaveBeenCalled();
    expect(mocks.captureEvent).toHaveBeenCalledWith("simple_job_started", {
      job_id: TEACHER_TEST.id,
    });
    const serialized = JSON.stringify(mocks.captureEvent.mock.calls);
    expect(serialized).not.toContain("Toán");
    expect(serialized).not.toContain("Chương Phân số");
  });

  it("keeps values and allows resubmitting after create_failed", async () => {
    mocks.mutateAsync
      .mockResolvedValueOnce({
        kind: "create_failed",
        message: "Máy chủ bận",
      } satisfies StartJobResult)
      .mockResolvedValueOnce({
        kind: "started",
        issue: { id: "iss-2", identifier: "MUL-102", title: "Đề kiểm tra Toán lớp 6" } as Issue,
      } satisfies StartJobResult);

    renderForm();
    fillTeacherTestRequiredFields();
    fireEvent.click(screen.getByRole("button", { name: /Bắt đầu/i }));

    expect(await screen.findByText("Máy chủ bận")).toBeInTheDocument();
    expect(screen.getByLabelText("Môn")).toHaveValue("Toán");

    const submitBtn = screen.getByRole("button", { name: /Bắt đầu/i });
    expect(submitBtn).toBeEnabled();
    fireEvent.click(submitBtn);

    await waitFor(() => {
      expect(mocks.push).toHaveBeenCalledWith(
        paths.workspace("acme").taskDetail("MUL-102" as never),
      );
    });
  });

  it("shows preparing state, keeps draft, resumes once when runtime comes online, and creates one issue", async () => {
    mocks.mutateAsync
      .mockResolvedValueOnce({ kind: "preparing" } as StartJobResult)
      .mockResolvedValueOnce({
        kind: "started",
        issue: { id: "iss-3", identifier: "MUL-103", title: "Đề kiểm tra Toán lớp 6" } as Issue,
      } satisfies StartJobResult);

    const qc = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    renderWithI18n(
      <QueryClientProvider client={qc}>
        <NavigationProvider value={navAdapter()}>
          <JobForm job={TEACHER_TEST} />
        </NavigationProvider>
      </QueryClientProvider>,
      { locale: "vi" },
    );

    fillTeacherTestRequiredFields();
    fireEvent.click(screen.getByRole("button", { name: /Bắt đầu/i }));

    expect(await screen.findByText(/Đang chuẩn bị máy làm việc/i)).toBeInTheDocument();
    expect(useJobDraftStore.getState().drafts[TEACHER_TEST.id]).toBeDefined();

    // Runtime comes online in the query cache -> JobForm resumes automatically once
    mocks.listRuntimes.mockResolvedValueOnce([
      {
        id: "rt-managed-1",
        workspace_id: "ws-1",
        daemon_id: "d-1",
        name: "Claude (managed)",
        runtime_mode: "local",
        provider: "claude",
        launch_header: "claude",
        status: "online",
        device_info: "",
        metadata: { managed_node: true },
        owner_id: "u-1",
        visibility: "public",
        shared_with: [],
        last_seen_at: null,
        created_at: "",
        updated_at: "",
      },
    ]);
    await qc.invalidateQueries();

    await waitFor(() => {
      expect(mocks.mutateAsync).toHaveBeenCalledTimes(2);
      expect(mocks.push).toHaveBeenCalledWith(
        paths.workspace("acme").taskDetail("MUL-103" as never),
      );
    });
  });

  it("shows failure and retry button after 5 minutes of preparing", async () => {
    vi.useFakeTimers();
    try {
      mocks.mutateAsync.mockResolvedValue({ kind: "preparing" } as StartJobResult);

      renderForm();
      fillTeacherTestRequiredFields();
      fireEvent.click(screen.getByRole("button", { name: /Bắt đầu/i }));

      await vi.waitFor(() => {
        expect(screen.getByText(/Đang chuẩn bị máy làm việc/i)).toBeInTheDocument();
      });

      await vi.advanceTimersByTimeAsync(5 * 60 * 1000);

      expect(screen.getByRole("button", { name: /Thử lại/i })).toBeInTheDocument();
    } finally {
      vi.useRealTimers();
    }
  });

  it("shows cap_reached message without internal reason", async () => {
    mocks.mutateAsync.mockResolvedValueOnce({ kind: "cap_reached" } as StartJobResult);

    renderForm();
    fillTeacherTestRequiredFields();
    fireEvent.click(screen.getByRole("button", { name: /Bắt đầu/i }));

    expect(await screen.findByText(/Đã dùng hết mức của tháng này/i)).toBeInTheDocument();
  });
});
