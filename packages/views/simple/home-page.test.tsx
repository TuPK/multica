// @vitest-environment jsdom

import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { configStore } from "@delegora/core/config";
import { ZALO_CHANNEL_FLAG } from "@delegora/core/feature-flags";
import { paths } from "@delegora/core/paths";
import type { User } from "@delegora/core/types";
import { NavigationProvider, type NavigationAdapter } from "../navigation";
import { renderWithI18n } from "../test/i18n";

const mocks = vi.hoisted(() => ({
  patchOnboarding: vi.fn(),
  updateMe: vi.fn(),
  listRuntimes: vi.fn(),
  listAgents: vi.fn(),
  listSquads: vi.fn(),
  listIssues: vi.fn(),
  listIssueStatuses: vi.fn(),
  listChatSessions: vi.fn(),
  listZaloInstallations: vi.fn(),
  push: vi.fn(),
  setUser: vi.fn(),
  chatSetOpen: vi.fn(),
  chatSetSelectedAgentId: vi.fn(),
  chatSetSelectedProjectId: vi.fn(),
  chatSetActiveSession: vi.fn(),
  chatSetInputDraft: vi.fn(),
  floatingChatEnabled: true,
  user: null as User | null,
}));

vi.mock("@delegora/core/api", () => ({
  api: {
    patchOnboarding: mocks.patchOnboarding,
    updateMe: mocks.updateMe,
    listRuntimes: mocks.listRuntimes,
    listAgents: mocks.listAgents,
    listSquads: mocks.listSquads,
    listIssues: mocks.listIssues,
    listIssueStatuses: mocks.listIssueStatuses,
    listChatSessions: mocks.listChatSessions,
    listZaloInstallations: mocks.listZaloInstallations,
  },
}));

vi.mock("@delegora/core/auth", () => ({
  useAuthStore: Object.assign(
    (selector: (s: { user: User | null }) => unknown) =>
      selector({ user: mocks.user }),
    {
      getState: () => ({
        user: mocks.user,
        setUser: mocks.setUser,
      }),
    },
  ),
}));

vi.mock("@delegora/core/chat", () => ({
  DRAFT_NEW_SESSION: "__new__",
  useChatStore: Object.assign(
    (selector: (s: unknown) => unknown) =>
      selector({ floatingChatEnabled: mocks.floatingChatEnabled }),
    {
      getState: () => ({
        floatingChatEnabled: mocks.floatingChatEnabled,
        setOpen: mocks.chatSetOpen,
        setSelectedAgentId: mocks.chatSetSelectedAgentId,
        setSelectedProjectId: mocks.chatSetSelectedProjectId,
        setActiveSession: mocks.chatSetActiveSession,
        setInputDraft: mocks.chatSetInputDraft,
      }),
    },
  ),
}));

vi.mock("@delegora/core/analytics", () => ({
  setPersonProperties: vi.fn(),
  captureEvent: vi.fn(),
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

import { HomePage } from "./home-page";
import { useConnectMachineBanner } from "@delegora/core/simple";

function makeUser(overrides: Partial<User> = {}): User {
  return {
    id: "u-1",
    name: "Lan",
    email: "lan@example.com",
    avatar_url: null,
    onboarded_at: "2026-12-01T00:00:00Z",
    onboarding_questionnaire: {},
    language: "vi",
    profile_description: "",
    timezone: null,
    approval_status: "approved",
    is_platform_staff: false,
    ui_mode: "full",
    created_at: "2026-12-01T00:00:00Z",
    updated_at: "2026-12-01T00:00:00Z",
    ...overrides,
  };
}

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

function renderHome() {
  const qc = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  return renderWithI18n(
    <QueryClientProvider client={qc}>
      <NavigationProvider value={navAdapter()}>
        <HomePage />
      </NavigationProvider>
    </QueryClientProvider>,
    { locale: "vi" },
  );
}

describe("HomePage", () => {
  beforeEach(() => {
    configStore.getState().setFeatureFlags({});
    mocks.listZaloInstallations.mockReset();
    mocks.listZaloInstallations.mockResolvedValue({
      installations: [],
      configured: true,
      install_supported: true,
    });
    mocks.floatingChatEnabled = true;
    mocks.user = makeUser({
      onboarding_questionnaire: { role: "teacher" },
      ui_mode: "simple",
    });
    mocks.listRuntimes.mockResolvedValue([
      { id: "rt-1", name: "May 1", status: "online", owner_id: "u-1", visibility: "public" },
    ]);
    mocks.listAgents.mockResolvedValue([
      { id: "mika-1", name: "Mika", system_key: "mika", archived_at: null },
    ]);
    mocks.listSquads.mockResolvedValue([]);
    mocks.listIssues.mockResolvedValue({ issues: [], total: 0 });
    mocks.listIssueStatuses.mockResolvedValue({ statuses: [] });
    mocks.listChatSessions.mockResolvedValue([
      { id: "sess-mika", agent_id: "mika-1", status: "active" },
    ]);
    mocks.patchOnboarding.mockImplementation(async ({ questionnaire }) => {
      const next = makeUser({ onboarding_questionnaire: questionnaire });
      mocks.user = next;
      return next;
    });
    mocks.updateMe.mockImplementation(async (patch) => {
      const next = makeUser({
        ...mocks.user,
        ...patch,
      });
      mocks.user = next;
      return next;
    });
  });

  afterEach(() => {
    cleanup();
    vi.clearAllMocks();
  });

  it("shows ProfessionPicker when user has no role and has not skipped", () => {
    mocks.user = makeUser({ onboarding_questionnaire: {} });
    renderHome();

    expect(screen.getByRole("button", { name: /Giáo viên/i })).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: /Môi giới bất động sản/i }),
    ).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /Bỏ qua/i })).toBeInTheDocument();
  });

  it("renders exactly 3 job cards for teacher and includes privacy line on every card", async () => {
    mocks.user = makeUser({ onboarding_questionnaire: { role: "teacher" }, ui_mode: "simple" });
    renderHome();

    expect(screen.getByText("Ra đề kiểm tra kèm ma trận và đáp án")).toBeInTheDocument();
    expect(screen.getByText("Tìm tư liệu bài giảng có nguồn")).toBeInTheDocument();
    expect(screen.getByText("Soạn thông báo chung cho phụ huynh")).toBeInTheDocument();
    expect(screen.queryByText("Viết tin đăng nhà đất")).not.toBeInTheDocument();

    const privacyLines = screen.getAllByText(
      "Không nhập thông tin cá nhân của học sinh hoặc người vay",
    );
    expect(privacyLines).toHaveLength(3);
  });

  it("renders exactly 2 job cards for real_estate and includes privacy line on every card", () => {
    mocks.user = makeUser({
      onboarding_questionnaire: { role: "real_estate" },
      ui_mode: "simple",
    });
    renderHome();

    expect(screen.getByText("Viết tin đăng nhà đất")).toBeInTheDocument();
    expect(screen.getByText("Tính phương án vay mua nhà")).toBeInTheDocument();
    expect(
      screen.queryByText("Ra đề kiểm tra kèm ma trận và đáp án"),
    ).not.toBeInTheDocument();

    const privacyLines = screen.getAllByText(
      "Không nhập thông tin cá nhân của học sinh hoặc người vay",
    );
    expect(privacyLines).toHaveLength(2);
  });

  it("shows a connect-machine banner with a link when no runtime is online", async () => {
    useConnectMachineBanner.setState({ dismissed: false });
    mocks.listRuntimes.mockResolvedValue([]);
    renderHome();

    expect(await screen.findByText("Kết nối máy để trợ lý bắt đầu làm việc")).toBeInTheDocument();
    expect(screen.getByRole("link", { name: /Kết nối máy/i })).toHaveAttribute(
      "href",
      paths.workspace("acme").runtimes(),
    );
  });

  it("puts the connect-machine banner away without blocking the jobs", async () => {
    useConnectMachineBanner.setState({ dismissed: false });
    mocks.listRuntimes.mockResolvedValue([]);
    renderHome();

    fireEvent.click(await screen.findByRole("button", { name: "Để sau" }));

    expect(screen.queryByText("Kết nối máy để trợ lý bắt đầu làm việc")).not.toBeInTheDocument();
    expect(screen.getAllByRole("button", { name: /Ra đề kiểm tra/i }).length).toBeGreaterThan(0);
  });

  it("opens existing Mika chat from 'Bạn cần việc khác?'", async () => {
    renderHome();

    await waitFor(() => expect(mocks.listAgents).toHaveBeenCalled());
    const input = screen.getByPlaceholderText(/Nhập hoặc nói việc bạn cần/i);
    fireEvent.change(input, { target: { value: "Giúp tôi soạn lịch họp" } });
    fireEvent.click(screen.getByRole("button", { name: /Hỏi Mika/i }));

    expect(mocks.chatSetSelectedAgentId).toHaveBeenCalledWith("mika-1");
    expect(mocks.chatSetActiveSession).toHaveBeenCalledWith("sess-mika");
    expect(mocks.chatSetInputDraft).toHaveBeenCalledWith(
      "sess-mika",
      "Giúp tôi soạn lịch họp",
    );
    expect(mocks.chatSetOpen).toHaveBeenCalledWith(true);
  });

  it("transitions from ProfessionPicker to teacher cards after choosing Giáo viên", async () => {
    mocks.user = makeUser({ onboarding_questionnaire: {} });
    renderHome();

    fireEvent.click(screen.getByRole("button", { name: /Giáo viên/i }));

    expect(
      await screen.findByText("Ra đề kiểm tra kèm ma trận và đáp án"),
    ).toBeInTheDocument();
    expect(screen.getByText("Tìm tư liệu bài giảng có nguồn")).toBeInTheDocument();
    expect(screen.getByText("Soạn thông báo chung cho phụ huynh")).toBeInTheDocument();
  });

  it("hides the Zalo card when zalo_channel flag is off", async () => {
    configStore.getState().setFeatureFlags({ [ZALO_CHANNEL_FLAG]: false });
    renderHome();

    expect(
      await screen.findByText("Ra đề kiểm tra kèm ma trận và đáp án"),
    ).toBeInTheDocument();
    expect(screen.queryByTestId("simple-zalo-card")).not.toBeInTheDocument();
    expect(mocks.listZaloInstallations).not.toHaveBeenCalled();
  });

  it("shows one Connect Zalo card when zalo_channel is on and workspace is not connected", async () => {
    configStore.getState().setFeatureFlags({ [ZALO_CHANNEL_FLAG]: true });
    mocks.listZaloInstallations.mockResolvedValue({
      installations: [],
      configured: true,
      install_supported: true,
    });
    renderHome();

    const card = await screen.findByTestId("simple-zalo-card");
    expect(card).toBeInTheDocument();
    expect(screen.getAllByTestId("simple-zalo-card")).toHaveLength(1);

    fireEvent.click(screen.getByRole("button", { name: "Kết nối Zalo" }));
    expect(await screen.findByTestId("zalo-step-1")).toBeInTheDocument();
  });

  it("hides the Connect Zalo card when workspace already has an active Zalo installation", async () => {
    configStore.getState().setFeatureFlags({ [ZALO_CHANNEL_FLAG]: true });
    mocks.listZaloInstallations.mockResolvedValue({
      installations: [
        {
          id: "inst-1",
          workspace_id: "ws-1",
          agent_id: "mika-1",
          bot_id: "b-1",
          bot_name: "Mika",
          mode: "polling",
          installer_user_id: "u-1",
          status: "active",
          installed_at: "",
          created_at: "",
          updated_at: "",
        },
      ],
      configured: true,
      install_supported: true,
    });
    renderHome();

    await waitFor(() => expect(mocks.listZaloInstallations).toHaveBeenCalled());
    expect(screen.queryByTestId("simple-zalo-card")).not.toBeInTheDocument();
  });
});
