import { describe, it, expect, vi, beforeEach } from "vitest";
import { act, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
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

const TEST_RESOURCES = {
  en: { common: enCommon, auth: enAuth, settings: enSettings },
  vi: { common: viCommon, auth: viAuth, settings: viSettings },
};

function createWrapper(locale: "en" | "vi" = "en") {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return ({ children }: { children: ReactNode }) => (
    <I18nProvider locale={locale} resources={TEST_RESOURCES}>
      <QueryClientProvider client={qc}>{children}</QueryClientProvider>
    </I18nProvider>
  );
}

const {
  mockIssueCliToken,
  mockListWorkspaces,
  mockListMyInvitations,
  mockPush,
  mockReplace,
  searchParamsState,
  authStateRef,
} = vi.hoisted(() => ({
  mockIssueCliToken: vi.fn(),
  mockListWorkspaces: vi.fn(),
  mockListMyInvitations: vi.fn(),
  mockPush: vi.fn(),
  mockReplace: vi.fn(),
  searchParamsState: { params: new URLSearchParams() },
  authStateRef: {
    state: {
      sendCode: vi.fn(),
      verifyCode: vi.fn(),
      user: null as null | { id: string; email: string; onboarded_at?: string | null },
      isLoading: false,
    },
  },
}));

// Mock next/navigation — router spies are hoisted so tests can assert
// which navigation (if any) the page issued.
vi.mock("next/navigation", () => ({
  useRouter: () => ({
    push: mockPush,
    replace: mockReplace,
    back: vi.fn(),
    forward: vi.fn(),
    prefetch: vi.fn(),
  }),
  usePathname: () => "/login",
  useSearchParams: () => searchParamsState.params,
}));

// Mock auth store — shared LoginPage uses getState().sendCode/verifyCode,
// web wrapper uses useAuthStore((s) => s.user/isLoading). Keep the real
// sanitizeNextUrl so the redirect-sanitization rules are exercised rather
// than silently drifting behind a mock reimplementation.
vi.mock("@delegora/core/auth", async () => {
  const actual =
    await vi.importActual<typeof import("@delegora/core/auth")>(
      "@delegora/core/auth",
    );
  const useAuthStore = Object.assign(
    (selector: (s: typeof authStateRef.state) => unknown) =>
      selector(authStateRef.state),
    { getState: () => authStateRef.state },
  );
  return { ...actual, useAuthStore };
});

// Mock auth-cookie
vi.mock("@/features/auth/auth-cookie", () => ({
  setLoggedInCookie: vi.fn(),
}));

// Mock api
vi.mock("@delegora/core/api", () => ({
  api: {
    listWorkspaces: mockListWorkspaces,
    listMyInvitations: mockListMyInvitations,
    verifyCode: vi.fn(),
    setToken: vi.fn(),
    getMe: vi.fn().mockRejectedValue(new Error("unauthenticated")),
    issueCliToken: mockIssueCliToken,
  },
}));

import LoginPage from "./page";

describe("LoginPage", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    configStore.setState({
      configStatus: "ready",
      allowPrivateCliCallback: false,
      googleClientId: "",
    });
    searchParamsState.params = new URLSearchParams();
    authStateRef.state.user = null;
    authStateRef.state.isLoading = false;
    mockListWorkspaces.mockResolvedValue([]);
    mockListMyInvitations.mockResolvedValue([]);
  });

  it.each([null, { id: "u1", email: "test@delegora.io.vn" }])(
    "blocks invalid CLI callbacks even with an existing session: %j",
    (user) => {
      searchParamsState.params = new URLSearchParams({
        cli_callback: "http://198.18.0.1:46233/callback",
        cli_state: "test-state",
        platform: "desktop",
      });
      authStateRef.state.user = user;
      render(<LoginPage />, { wrapper: createWrapper() });
      expect(screen.getByText("CLI authorization incomplete")).toBeInTheDocument();
      expect(screen.queryByLabelText("Email")).not.toBeInTheDocument();
      expect(mockIssueCliToken).not.toHaveBeenCalled();
      expect(mockPush).not.toHaveBeenCalled();
      expect(mockReplace).not.toHaveBeenCalled();
    },
  );

  it("blocks an explicitly empty CLI callback", () => {
    searchParamsState.params = new URLSearchParams({ cli_callback: "" });
    render(<LoginPage />, { wrapper: createWrapper() });
    expect(screen.getByText("CLI authorization incomplete")).toBeInTheDocument();
  });

  it.each([
    "http://10.evil.com/",
    "http://192.168.attacker.net/",
    "http://172.16.x.evil.com/",
    "http://192.168.1.50:9876/callback",
  ])("blocks disallowed CLI callback %s by default", (cb) => {
    searchParamsState.params = new URLSearchParams({ cli_callback: cb });
    render(<LoginPage />, { wrapper: createWrapper() });
    expect(screen.getByText("CLI authorization incomplete")).toBeInTheDocument();
  });

  it("waits while configStatus is idle before deciding an RFC 1918 CLI callback", () => {
    configStore.setState({
      configStatus: "idle",
      allowPrivateCliCallback: false,
    });
    searchParamsState.params = new URLSearchParams({
      cli_callback: "http://192.168.1.50:9876/callback",
    });
    render(<LoginPage />, { wrapper: createWrapper() });
    expect(screen.queryByText("CLI authorization incomplete")).not.toBeInTheDocument();
  });

  it("allows an RFC 1918 CLI callback when allowPrivateCliCallback is enabled", () => {
    configStore.setState({
      configStatus: "ready",
      allowPrivateCliCallback: true,
    });
    searchParamsState.params = new URLSearchParams({
      cli_callback: "http://192.168.1.50:9876/callback",
    });
    render(<LoginPage />, { wrapper: createWrapper() });
    expect(screen.queryByText("CLI authorization incomplete")).not.toBeInTheDocument();
    expect(screen.getByLabelText("Email")).toBeInTheDocument();
  });

  it("forwards desktop_nonce in the delegora:// deep link when already signed in", async () => {
    searchParamsState.params = new URLSearchParams({
      platform: "desktop",
      desktop_nonce: "nonce-xyz-123",
    });
    authStateRef.state.user = { id: "u1", email: "test@delegora.io.vn" };
    mockIssueCliToken.mockImplementation(() =>
      Promise.resolve({ token: "handoff-jwt" }),
    );

    const hrefSetter = vi.fn();
    const originalLocation = window.location;
    Object.defineProperty(window, "location", {
      configurable: true,
      value: {
        ...originalLocation,
        set href(value: string) {
          hrefSetter(value);
        },
      },
    });

    try {
      render(<LoginPage />, { wrapper: createWrapper() });
      await waitFor(() => {
        expect(hrefSetter).toHaveBeenCalledWith(
          "delegora://auth/callback?token=handoff-jwt&nonce=nonce-xyz-123",
        );
      });
    } finally {
      Object.defineProperty(window, "location", {
        configurable: true,
        value: originalLocation,
      });
    }
  });

  // Shared LoginPage behavior is canonical in
  // packages/views/auth/login-page.test.tsx. This wrapper suite only owns web
  // platform handoff and redirect behavior.

  // Regression: MUL-1080 — if the user is already authenticated on the web
  // and the Desktop app redirects them to /login?platform=desktop, the web
  // must exchange the cookie session for a bearer token and hand it off via
  // the delegora:// deep link, not silently redirect to the workspace page.
  it("mints a token and deep-links to Desktop when already logged in with platform=desktop", async () => {
    searchParamsState.params = new URLSearchParams({ platform: "desktop" });
    authStateRef.state.user = { id: "u1", email: "test@delegora.io.vn" };
    mockIssueCliToken.mockImplementation(() =>
      Promise.resolve({ token: "handoff-jwt" }),
    );

    const hrefSetter = vi.fn();
    const originalLocation = window.location;
    Object.defineProperty(window, "location", {
      configurable: true,
      value: { ...originalLocation, set href(value: string) { hrefSetter(value); } },
    });

    try {
      render(<LoginPage />, { wrapper: createWrapper() });

      await waitFor(() => {
        expect(mockIssueCliToken).toHaveBeenCalledTimes(1);
      });
      await waitFor(() => {
        expect(hrefSetter).toHaveBeenCalledWith(
          "delegora://auth/callback?token=handoff-jwt",
        );
      });
      expect(
        await screen.findByRole("button", { name: "Open Delegora Desktop" }),
      ).toBeInTheDocument();
    } finally {
      Object.defineProperty(window, "location", {
        configurable: true,
        value: originalLocation,
      });
    }
  });

  // Regression: #5009 — the "already authenticated on arrival" effect used to
  // fire for fresh form logins too. verifyCode writes `user` while handleVerify
  // is still fetching the workspace list, so the effect read an empty cache and
  // raced handleSuccess with replace("/workspaces/new"); depending on the
  // interleaving the user could end up stuck on the create-workspace page
  // despite having workspaces.
  describe("post-login redirect ownership (#5009)", () => {
    const onboardedUser = {
      id: "u1",
      email: "test@delegora.io.vn",
      onboarded_at: "2026-01-01T00:00:00Z",
    };

    it("does not redirect from the arrival effect when the user logs in via the form", async () => {
      // Auth settles as logged-out first — the page latches "any user from
      // now on came from the form".
      const wrapper = createWrapper();
      const { rerender } = render(<LoginPage />, { wrapper });
      // verifyCode set the user; the workspace list fetch is still in flight
      // (cache cold). The arrival effect must stay silent — handleSuccess
      // owns this navigation.
      authStateRef.state.user = onboardedUser;
      rerender(<LoginPage />);

      await act(async () => {});
      expect(mockReplace).not.toHaveBeenCalled();
      expect(mockPush).not.toHaveBeenCalled();
      expect(mockListWorkspaces).not.toHaveBeenCalled();
    });

    it("fetches the workspace list before redirecting a visitor who arrived authenticated", async () => {
      // Cold Query cache on a fresh page load: reading it would say "no
      // workspaces" and misroute to /workspaces/new. The effect must fetch.
      authStateRef.state.user = onboardedUser;
      mockListWorkspaces.mockResolvedValue([{ id: "ws-1", slug: "acme" }]);

      render(<LoginPage />, { wrapper: createWrapper() });

      await waitFor(() => {
        expect(mockReplace).toHaveBeenCalledWith("/acme/company");
      });
      expect(mockListWorkspaces).toHaveBeenCalledTimes(1);
    });

    it("still honors ?next= for a visitor who arrived authenticated", async () => {
      searchParamsState.params = new URLSearchParams({
        next: "/invite/abc",
      });
      authStateRef.state.user = onboardedUser;

      render(<LoginPage />, { wrapper: createWrapper() });

      await waitFor(() => {
        expect(mockReplace).toHaveBeenCalledWith("/invite/abc");
      });
      expect(mockListWorkspaces).not.toHaveBeenCalled();
    });
  });

  describe("branding, removed desktop download link, and signup navigation", () => {
    it("renders the Delegora logo and backdrop, omits the desktop download link, and renders Vietnamese copy", () => {
      const { container } = render(<LoginPage />, {
        wrapper: createWrapper("vi"),
      });

      expect(container.firstElementChild).toHaveClass("auth-backdrop");
      expect(screen.getByRole("img", { name: "Delegora" })).toBeInTheDocument();
      expect(screen.getByText("Đăng nhập vào Delegora")).toBeInTheDocument();
      expect(
        screen.queryByRole("link", { name: /download|tải xuống/i }),
      ).not.toBeInTheDocument();
      expect(document.querySelector('a[href="/download"]')).toBeNull();

      const signupLink = screen.getByRole("link", { name: "Đăng ký" });
      expect(signupLink).toHaveAttribute("href", "/signup");
    });

    it("navigates to /signup through WebNavigationProvider when Sign up is clicked", async () => {
      const BaseWrapper = createWrapper("vi");
      render(<LoginPage />, {
        wrapper: ({ children }: { children: ReactNode }) => (
          <BaseWrapper>
            <WebNavigationProvider>{children}</WebNavigationProvider>
          </BaseWrapper>
        ),
      });

      const user = userEvent.setup();
      await user.click(screen.getByRole("link", { name: "Đăng ký" }));

      expect(mockPush).toHaveBeenCalledWith("/signup");
    });
  });
});
