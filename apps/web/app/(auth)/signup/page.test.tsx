import { afterAll, describe, it, expect, vi, beforeEach } from "vitest";
import { act, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { ApiError } from "@delegora/core/api";
import { configStore } from "@delegora/core/config";
import { I18nProvider } from "@delegora/core/i18n/react";
import { WebNavigationProvider } from "@/platform/navigation";
import enCommon from "@delegora/views/locales/en/common.json";
import enAuth from "@delegora/views/locales/en/auth.json";
import enSettings from "@delegora/views/locales/en/settings.json";
import viCommon from "@delegora/views/locales/vi/common.json";
import viAuth from "@delegora/views/locales/vi/auth.json";
import viSettings from "@delegora/views/locales/vi/settings.json";
import type { ReactNode } from "react";

// input-otp schedules short state updates (10 ms and 50 ms) that it does not clear on
// unmount. Without this wait they fire after jsdom is torn down and report
// "window is not defined" as an unhandled error. The views test setup does the same.
afterAll(async () => {
  await new Promise((resolve) => setTimeout(resolve, 60));
});

const TEST_RESOURCES = {
  en: { common: enCommon, auth: enAuth, settings: enSettings },
  vi: { common: viCommon, auth: viAuth, settings: viSettings },
};

function createWrapper(locale: "en" | "vi" = "vi") {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return ({ children }: { children: ReactNode }) => (
    <I18nProvider locale={locale} resources={TEST_RESOURCES}>
      <QueryClientProvider client={qc}>{children}</QueryClientProvider>
    </I18nProvider>
  );
}

const {
  mockSendCode,
  mockVerifyCode,
  mockListWorkspaces,
  mockListMyInvitations,
  mockPush,
  mockReplace,
  searchParamsState,
  authStateRef,
} = vi.hoisted(() => ({
  mockSendCode: vi.fn(),
  mockVerifyCode: vi.fn(),
  mockListWorkspaces: vi.fn(),
  mockListMyInvitations: vi.fn(),
  mockPush: vi.fn(),
  mockReplace: vi.fn(),
  searchParamsState: { params: new URLSearchParams() },
  authStateRef: {
    state: {
      sendCode: vi.fn(),
      verifyCode: vi.fn(),
      user: null as null | {
        id: string;
        email: string;
        onboarded_at?: string | null;
        approval_status?: "pending" | "approved" | "rejected";
      },
      isLoading: false,
    },
  },
}));

vi.mock("next/navigation", () => ({
  useRouter: () => ({
    push: mockPush,
    replace: mockReplace,
    back: vi.fn(),
    forward: vi.fn(),
    prefetch: vi.fn(),
  }),
  usePathname: () => "/signup",
  useSearchParams: () => searchParamsState.params,
}));

vi.mock("@delegora/core/auth", async () => {
  const actual =
    await vi.importActual<typeof import("@delegora/core/auth")>(
      "@delegora/core/auth",
    );
  const useAuthStore = Object.assign(
    (selector: (s: typeof authStateRef.state) => unknown) =>
      selector(authStateRef.state),
    {
      getState: () => ({
        ...authStateRef.state,
        sendCode: mockSendCode,
        verifyCode: mockVerifyCode,
      }),
    },
  );
  return { ...actual, useAuthStore };
});

vi.mock("@/features/auth/auth-cookie", () => ({
  setLoggedInCookie: vi.fn(),
}));

vi.mock("@delegora/core/api", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@delegora/core/api")>()),
  api: {
    listWorkspaces: mockListWorkspaces,
    listMyInvitations: mockListMyInvitations,
  },
}));

import SignupWebPage from "./page";

describe("Web SignupPage (/signup)", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    configStore.setState({ configStatus: "ready", googleClientId: "" });
    searchParamsState.params = new URLSearchParams();
    authStateRef.state.user = null;
    authStateRef.state.isLoading = false;
    mockListWorkspaces.mockResolvedValue([]);
    mockListMyInvitations.mockResolvedValue([]);
  });

  it("renders Delegora logo, backdrop, Vietnamese signup copy, and link back to /login", async () => {
    const BaseWrapper = createWrapper("vi");
    const { container } = render(<SignupWebPage />, {
      wrapper: ({ children }: { children: ReactNode }) => (
        <BaseWrapper>
          <WebNavigationProvider>{children}</WebNavigationProvider>
        </BaseWrapper>
      ),
    });

    expect(container.firstElementChild).toHaveClass("auth-backdrop");
    expect(screen.getByRole("img", { name: "Delegora" })).toBeInTheDocument();
    expect(screen.getByText("Tạo tài khoản Delegora")).toBeInTheDocument();

    const user = userEvent.setup();
    const loginLink = screen.getByRole("link", { name: "Đăng nhập" });
    expect(loginLink).toHaveAttribute("href", "/login");
    await user.click(loginLink);

    expect(mockPush).toHaveBeenCalledWith("/login");
  });

  it("completes email OTP signup and routes new users to /onboarding", async () => {
    mockSendCode.mockResolvedValueOnce(undefined);
    mockVerifyCode.mockResolvedValueOnce({
      kind: "session",
      user: { id: "u-new", email: "new@example.com", onboarded_at: null },
    });

    render(<SignupWebPage />, { wrapper: createWrapper("vi") });

    const user = userEvent.setup();
    await user.type(screen.getByLabelText("Email"), "new@example.com");
    await user.click(screen.getByRole("button", { name: "Đăng ký" }));

    await waitFor(() => {
      expect(screen.getByText("Kiểm tra email của bạn")).toBeInTheDocument();
    });

    await user.type(screen.getByRole("textbox"), "123456");

    await waitFor(() => {
      expect(mockPush).toHaveBeenCalledWith("/onboarding");
    });
  });

  it("redirects already authenticated arrival visitors without resetting form login ownership", async () => {
    const wrapper = createWrapper("vi");
    const { rerender } = render(<SignupWebPage />, { wrapper });
    authStateRef.state.user = {
      id: "u1",
      email: "user@delegora.io.vn",
      onboarded_at: "2026-01-01T00:00:00Z",
    };
    rerender(<SignupWebPage />);

    await act(async () => {});
    expect(mockReplace).not.toHaveBeenCalled();
  });

  it("shows the pending-approval confirmation message after OTP signup when the account waits for approval", async () => {
    mockSendCode.mockResolvedValueOnce(undefined);
    mockVerifyCode.mockRejectedValueOnce(
      new ApiError("this account is waiting for approval", 403, "Forbidden", {
        code: "account_pending_approval",
      }),
    );

    render(<SignupWebPage />, { wrapper: createWrapper("vi") });

    const user = userEvent.setup();
    await user.type(screen.getByLabelText("Email"), "pending@example.com");
    await user.click(screen.getByRole("button", { name: "Đăng ký" }));

    await waitFor(() => {
      expect(screen.getByText("Kiểm tra email của bạn")).toBeInTheDocument();
    });

    await user.type(screen.getByRole("textbox"), "123456");

    await waitFor(() => {
      expect(screen.getByText("Đã gửi yêu cầu đăng ký")).toBeInTheDocument();
      expect(screen.getByRole("status")).toHaveTextContent(
        "Tài khoản pending@example.com đã được gửi yêu cầu đăng ký thành công, vui lòng chờ duyệt.",
      );
    });
    expect(mockPush).not.toHaveBeenCalled();
    expect(mockReplace).not.toHaveBeenCalled();
  });

  it("keeps already-pending users on the confirmation message instead of redirecting", async () => {
    authStateRef.state.user = {
      id: "u-pending",
      email: "waiting@example.com",
      onboarded_at: null,
      approval_status: "pending",
    };

    render(<SignupWebPage />, { wrapper: createWrapper("vi") });

    await act(async () => {});
    expect(screen.getByText("Đã gửi yêu cầu đăng ký")).toBeInTheDocument();
    expect(screen.getByRole("status")).toHaveTextContent(
      "Tài khoản waiting@example.com đã được gửi yêu cầu đăng ký thành công, vui lòng chờ duyệt.",
    );
    expect(mockReplace).not.toHaveBeenCalled();
    expect(mockPush).not.toHaveBeenCalled();
  });
});
