import { describe, it, expect, vi, beforeEach } from "vitest";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ReactElement, ReactNode } from "react";
import { ApiError } from "@delegora/core/api";
import { I18nProvider } from "@delegora/core/i18n/react";
import enCommon from "../locales/en/common.json";
import enAuth from "../locales/en/auth.json";
import enSettings from "../locales/en/settings.json";
import viCommon from "../locales/vi/common.json";
import viAuth from "../locales/vi/auth.json";
import viSettings from "../locales/vi/settings.json";

const TEST_RESOURCES = {
  en: { common: enCommon, auth: enAuth, settings: enSettings },
  vi: { common: viCommon, auth: viAuth, settings: viSettings },
};

function renderWithI18n(ui: ReactElement, locale: "en" | "vi" = "vi") {
  return render(ui, {
    wrapper: ({ children }: { children: ReactNode }) => (
      <I18nProvider locale={locale} resources={TEST_RESOURCES}>
        {children}
      </I18nProvider>
    ),
  });
}

const mockSendCode = vi.hoisted(() => vi.fn());
const mockVerifyCode = vi.hoisted(() => vi.fn());
const mockVerifyMFA = vi.hoisted(() => vi.fn());
const mockApiListWorkspaces = vi.hoisted(() => vi.fn());
const mockSetQueryData = vi.hoisted(() => vi.fn());

vi.mock("@tanstack/react-query", async () => {
  const actual = await vi.importActual<typeof import("@tanstack/react-query")>(
    "@tanstack/react-query",
  );
  return { ...actual, useQueryClient: () => ({ setQueryData: mockSetQueryData }) };
});

vi.mock("@delegora/core/auth", () => ({
  useAuthStore: Object.assign(
    () => ({
      sendCode: mockSendCode,
      verifyCode: mockVerifyCode,
      verifyMFA: mockVerifyMFA,
    }),
    {
      getState: () => ({
        sendCode: mockSendCode,
        verifyCode: mockVerifyCode,
        verifyMFA: mockVerifyMFA,
      }),
    },
  ),
}));

vi.mock("@delegora/core/api", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@delegora/core/api")>()),
  api: {
    listWorkspaces: mockApiListWorkspaces,
  },
}));

import { SignupPage } from "./signup-page";

describe("SignupPage", () => {
  const onSuccess = vi.fn();

  beforeEach(() => {
    vi.clearAllMocks();
  });

  it("renders Delegora logo, backdrop, Vietnamese title, and link back to sign in", () => {
    const { container } = renderWithI18n(<SignupPage onSuccess={onSuccess} />);

    expect(container.firstElementChild).toHaveClass("auth-backdrop");
    expect(screen.getByRole("img", { name: "Delegora" })).toBeInTheDocument();
    expect(screen.getByText("Tạo tài khoản Delegora")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Đăng ký" })).toBeDisabled();
    expect(screen.getByRole("link", { name: "Đăng nhập" })).toHaveAttribute(
      "href",
      "/login",
    );
  });

  it("sends code, verifies 6-digit OTP, and invokes onTokenObtained and onSuccess", async () => {
    mockSendCode.mockResolvedValueOnce(undefined);
    mockVerifyCode.mockResolvedValueOnce({
      kind: "session",
      user: { id: "u-new", email: "new@example.com", name: "New User" },
    });
    mockApiListWorkspaces.mockResolvedValueOnce([]);
    const onTokenObtained = vi.fn();

    renderWithI18n(
      <SignupPage onSuccess={onSuccess} onTokenObtained={onTokenObtained} />,
      "en",
    );

    const user = userEvent.setup();
    await user.type(screen.getByLabelText(/email/i), "new@example.com");
    await user.click(screen.getByRole("button", { name: "Sign up" }));

    await waitFor(() => {
      expect(mockSendCode).toHaveBeenCalledWith("new@example.com", "signup");
      expect(screen.getByText("Check your email")).toBeInTheDocument();
    });

    await user.type(screen.getByRole("textbox"), "123456");

    await waitFor(() => {
      expect(mockVerifyCode).toHaveBeenCalledWith("new@example.com", "123456", "signup");
      expect(mockApiListWorkspaces).toHaveBeenCalledTimes(1);
      expect(onTokenObtained).toHaveBeenCalledTimes(1);
      expect(onSuccess).toHaveBeenCalledTimes(1);
    });
  });

  it("supports Google sign-up button via onGoogleLogin", async () => {
    const onGoogleLogin = vi.fn();
    renderWithI18n(
      <SignupPage onSuccess={onSuccess} onGoogleLogin={onGoogleLogin} />,
    );

    const user = userEvent.setup();
    await user.click(
      screen.getByRole("button", { name: "Tiếp tục với Google" }),
    );
    expect(onGoogleLogin).toHaveBeenCalledTimes(1);
  });

  it("shows the pending-approval message after OTP signup in Vietnamese without a session", async () => {
    mockSendCode.mockResolvedValueOnce(undefined);
    mockVerifyCode.mockRejectedValueOnce(
      new ApiError("this account is waiting for approval", 403, "Forbidden", {
        code: "account_pending_approval",
      }),
    );
    const onTokenObtained = vi.fn();

    renderWithI18n(
      <SignupPage onSuccess={onSuccess} onTokenObtained={onTokenObtained} />,
      "vi",
    );

    const user = userEvent.setup();
    await user.type(screen.getByLabelText(/email/i), "pending@example.com");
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
    expect(onTokenObtained).not.toHaveBeenCalled();
    expect(mockApiListWorkspaces).not.toHaveBeenCalled();
    expect(onSuccess).not.toHaveBeenCalled();
  });

  it("renders the English pending-approval message when pendingEmail is provided", () => {
    renderWithI18n(
      <SignupPage onSuccess={onSuccess} pendingEmail="pending@example.com" />,
      "en",
    );

    expect(screen.getByText("Registration request sent")).toBeInTheDocument();
    expect(screen.getByRole("status")).toHaveTextContent(
      "Your registration request for pending@example.com has been received. Please wait for approval.",
    );
  });

  it("shows the waiting screen when a new signup is created pending, and issues no session", async () => {
    mockSendCode.mockResolvedValueOnce(undefined);
    mockVerifyCode.mockRejectedValueOnce(
      new ApiError("this account is waiting for approval", 403, "Forbidden", {
        code: "account_pending_approval",
      }),
    );
    const onTokenObtained = vi.fn();
    renderWithI18n(
      <SignupPage onSuccess={onSuccess} onTokenObtained={onTokenObtained} />,
      "en",
    );

    const user = userEvent.setup();
    await user.type(screen.getByLabelText(/email/i), "new@example.com");
    await user.click(screen.getByRole("button", { name: "Sign up" }));
    await waitFor(() => {
      expect(screen.getByText("Check your email")).toBeInTheDocument();
    });
    await user.type(screen.getByRole("textbox"), "123456");

    expect(await screen.findByText("Registration request sent")).toBeInTheDocument();
    expect(screen.getByRole("status")).toHaveTextContent(
      "Your registration request for new@example.com has been received. Please wait for approval.",
    );
    expect(onTokenObtained).not.toHaveBeenCalled();
    expect(onSuccess).not.toHaveBeenCalled();
    expect(mockApiListWorkspaces).not.toHaveBeenCalled();
  });

  it("shows the waiting screen when send is refused for an account that already waits", async () => {
    mockSendCode.mockRejectedValueOnce(
      new ApiError("this account is waiting for approval", 403, "Forbidden", {
        code: "account_pending_approval",
      }),
    );
    renderWithI18n(<SignupPage onSuccess={onSuccess} />, "en");

    const user = userEvent.setup();
    await user.type(screen.getByLabelText(/email/i), "waiting@example.com");
    await user.click(screen.getByRole("button", { name: "Sign up" }));

    expect(await screen.findByText("Registration request sent")).toBeInTheDocument();
    expect(screen.queryByText("Check your email")).not.toBeInTheDocument();
    expect(onSuccess).not.toHaveBeenCalled();
  });
});
