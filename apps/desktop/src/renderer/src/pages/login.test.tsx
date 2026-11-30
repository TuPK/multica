import { fireEvent, render, screen } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { describe, it, expect, vi, beforeEach } from "vitest";
import { I18nProvider } from "@delegora/core/i18n/react";
import viCommon from "@delegora/views/locales/vi/common.json";
import viAuth from "@delegora/views/locales/vi/auth.json";
import viSettings from "@delegora/views/locales/vi/settings.json";
import { DesktopLoginPage } from "./login";

const mockAuthStore = vi.hoisted(() => ({
  sendCode: vi.fn(),
  verifyCode: vi.fn(),
  verifyMFA: vi.fn(),
  expired: false,
  accessNotAllowed: false,
}));

vi.mock("@delegora/core/auth", () => ({
  useAuthStore: Object.assign(
    (selector?: (s: typeof mockAuthStore) => unknown) =>
      selector ? selector(mockAuthStore) : mockAuthStore,
    { getState: () => mockAuthStore },
  ),
}));

const TEST_RESOURCES = {
  vi: { common: viCommon, auth: viAuth, settings: viSettings },
};

function renderDesktopLogin() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <I18nProvider locale="vi" resources={TEST_RESOURCES}>
      <QueryClientProvider client={qc}>
        <DesktopLoginPage />
      </QueryClientProvider>
    </I18nProvider>,
  );
}

describe("DesktopLoginPage", () => {
  beforeEach(() => {
    window.desktopAPI = {
      ...(window.desktopAPI ?? {}),
      startBrowserLogin: vi.fn().mockResolvedValue(undefined),
    } as typeof window.desktopAPI;
  });

  it("renders Delegora logo, Vietnamese copy, and switches between login and signup", () => {
    renderDesktopLogin();

    expect(screen.getByRole("img", { name: "Delegora" })).toBeInTheDocument();
    expect(screen.getByText("Đăng nhập vào Delegora")).toBeInTheDocument();
    expect(screen.queryByRole("link", { name: /download|tải xuống/i })).not.toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: "Đăng ký" }));

    expect(screen.getByText("Tạo tài khoản Delegora")).toBeInTheDocument();
    expect(document.getElementById("signup-email")).toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: "Đăng nhập" }));
    expect(screen.getByText("Đăng nhập vào Delegora")).toBeInTheDocument();
  });
});
