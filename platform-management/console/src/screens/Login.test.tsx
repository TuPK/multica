// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { render, screen, fireEvent, waitFor } from "@testing-library/react";
import { Login } from "./Login";
import { getLanguage, setLanguage } from "../i18n";
import { initTheme, setTheme } from "../theme";

const mockSendCodeMutateAsync = vi.fn();
const mockVerifyCodeMutateAsync = vi.fn();

vi.mock("../api/hooks", () => ({
  useSendCode: () => ({
    mutateAsync: mockSendCodeMutateAsync,
    isPending: false,
  }),
  useVerifyCode: () => ({
    mutateAsync: mockVerifyCodeMutateAsync,
    isPending: false,
  }),
}));

describe("Login screen", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    window.localStorage.clear();
    setLanguage("vi");
    initTheme();
  });

  afterEach(() => {
    setLanguage("vi");
    setTheme("blue-white");
    window.localStorage.clear();
  });

  it("defaults to Vietnamese and blue-white theme with centered Delegora logo and backdrop", () => {
    const { container } = render(<Login onSuccess={vi.fn()} />);

    expect(getLanguage()).toBe("vi");
    expect(document.documentElement.dataset.theme).toBe("blue-white");
    expect(container.firstElementChild).toHaveClass("console-auth-backdrop");

    const logo = screen.getByRole("img", { name: "Delegora" });
    expect(logo).toHaveAttribute("src", "/brand/delegora-logo-on-light.svg");
    expect(
      screen.getByRole("heading", { level: 1, name: "Bảng điều khiển nền tảng" }),
    ).toBeInTheDocument();
  });

  it("switches Delegora logo variant when theme is dark and honors saved English preference", () => {
    setLanguage("en");
    setTheme("dark");

    render(<Login onSuccess={vi.fn()} />);

    const logo = screen.getByRole("img", { name: "Delegora" });
    expect(logo).toHaveAttribute("src", "/brand/delegora-logo-on-dark.svg");
    expect(
      screen.getByRole("heading", { level: 1, name: "Platform Console" }),
    ).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /Send sign-in code/i })).toBeInTheDocument();
  });

  it("renders email input initially and executes send code flow", async () => {
    mockSendCodeMutateAsync.mockResolvedValue({});
    const onSuccess = vi.fn();

    render(<Login onSuccess={onSuccess} />);

    const emailInput = screen.getByLabelText(/Địa chỉ email/i);
    expect(emailInput).toBeInTheDocument();

    const sendButton = screen.getByRole("button", { name: /Gửi mã đăng nhập/i });
    expect(sendButton).toBeDisabledControl();

    fireEvent.change(emailInput, { target: { value: "staff@example.com" } });
    expect(sendButton).not.toBeDisabledControl();

    fireEvent.click(sendButton);

    await waitFor(() => {
      expect(mockSendCodeMutateAsync).toHaveBeenCalledWith({ email: "staff@example.com" });
    });

    expect(
      screen.getByText("Nếu địa chỉ này có thể đăng nhập, một mã đã được gửi"),
    ).toBeInTheDocument();
    expect(screen.getByLabelText(/Mã 6 chữ số/i)).toBeInTheDocument();
  });

  it("always shows message after send code even if request rejected", async () => {
    mockSendCodeMutateAsync.mockRejectedValue(new Error("Network error"));
    const onSuccess = vi.fn();

    render(<Login onSuccess={onSuccess} />);

    const emailInput = screen.getByLabelText(/Địa chỉ email/i);
    fireEvent.change(emailInput, { target: { value: "unknown@example.com" } });
    fireEvent.click(screen.getByRole("button", { name: /Gửi mã đăng nhập/i }));

    await waitFor(() => {
      expect(mockSendCodeMutateAsync).toHaveBeenCalledWith({ email: "unknown@example.com" });
    });

    expect(
      screen.getByText("Nếu địa chỉ này có thể đăng nhập, một mã đã được gửi"),
    ).toBeInTheDocument();
  });

  it("wrong code shows invalid code message and nothing more", async () => {
    mockSendCodeMutateAsync.mockResolvedValue({});
    mockVerifyCodeMutateAsync.mockRejectedValue(new Error("Invalid code"));
    const onSuccess = vi.fn();

    render(<Login onSuccess={onSuccess} />);

    fireEvent.change(screen.getByLabelText(/Địa chỉ email/i), {
      target: { value: "staff@example.com" },
    });
    fireEvent.click(screen.getByRole("button", { name: /Gửi mã đăng nhập/i }));

    await waitFor(() => {
      expect(screen.getByLabelText(/Mã 6 chữ số/i)).toBeInTheDocument();
    });

    const codeInput = screen.getByLabelText(/Mã 6 chữ số/i);
    fireEvent.change(codeInput, { target: { value: "123456" } });

    await waitFor(() => {
      expect(mockVerifyCodeMutateAsync).toHaveBeenCalledWith({
        email: "staff@example.com",
        code: "123456",
      });
    });

    expect(screen.getByText("Mã này không hợp lệ.")).toBeInTheDocument();
    expect(onSuccess).not.toHaveBeenCalled();
  });

  it("valid code calls onSuccess to refetch useMe", async () => {
    mockSendCodeMutateAsync.mockResolvedValue({});
    mockVerifyCodeMutateAsync.mockResolvedValue({ user_id: "u-1", role: "admin" });
    const onSuccess = vi.fn();

    render(<Login onSuccess={onSuccess} />);

    fireEvent.change(screen.getByLabelText(/Địa chỉ email/i), {
      target: { value: "admin@example.com" },
    });
    fireEvent.click(screen.getByRole("button", { name: /Gửi mã đăng nhập/i }));

    await waitFor(() => {
      expect(screen.getByLabelText(/Mã 6 chữ số/i)).toBeInTheDocument();
    });

    fireEvent.change(screen.getByLabelText(/Mã 6 chữ số/i), {
      target: { value: "654321" },
    });

    await waitFor(() => {
      expect(mockVerifyCodeMutateAsync).toHaveBeenCalledWith({
        email: "admin@example.com",
        code: "654321",
      });
      expect(onSuccess).toHaveBeenCalledTimes(1);
    });
  });

  async function reachCodeStep() {
    mockSendCodeMutateAsync.mockResolvedValue({});
    fireEvent.change(screen.getByLabelText(/Địa chỉ email/i), {
      target: { value: "staff@example.com" },
    });
    fireEvent.click(screen.getByRole("button", { name: /Gửi mã đăng nhập/i }));
    await waitFor(() => {
      expect(screen.getByLabelText(/Mã 6 chữ số/i)).toBeInTheDocument();
    });
  }

  it("does not submit a partial code, and submits a full one by itself", async () => {
    mockVerifyCodeMutateAsync.mockResolvedValue({});
    render(<Login onSuccess={vi.fn()} />);
    await reachCodeStep();

    fireEvent.change(screen.getByLabelText(/Mã 6 chữ số/i), { target: { value: "12345" } });
    expect(mockVerifyCodeMutateAsync).not.toHaveBeenCalled();

    fireEvent.change(screen.getByLabelText(/Mã 6 chữ số/i), { target: { value: "123456" } });
    await waitFor(() => {
      expect(mockVerifyCodeMutateAsync).toHaveBeenCalledWith({
        email: "staff@example.com",
        code: "123456",
      });
    });
  });

  it("clears the code after a wrong code so the user can type again", async () => {
    mockVerifyCodeMutateAsync.mockRejectedValue(new Error("Invalid code"));
    render(<Login onSuccess={vi.fn()} />);
    await reachCodeStep();

    fireEvent.change(screen.getByLabelText(/Mã 6 chữ số/i), { target: { value: "123456" } });
    expect(await screen.findByText("Mã này không hợp lệ.")).toBeInTheDocument();
    expect(screen.getByLabelText(/Mã 6 chữ số/i)).toHaveValue("");
  });

  it("allows switching back to email form via 'Use a different email'", async () => {
    mockSendCodeMutateAsync.mockResolvedValue({});
    render(<Login onSuccess={vi.fn()} />);

    fireEvent.change(screen.getByLabelText(/Địa chỉ email/i), {
      target: { value: "first@example.com" },
    });
    fireEvent.click(screen.getByRole("button", { name: /Gửi mã đăng nhập/i }));

    await waitFor(() => {
      expect(screen.getByLabelText(/Mã 6 chữ số/i)).toBeInTheDocument();
    });

    fireEvent.click(screen.getByRole("button", { name: /Dùng email khác/i }));
    expect(screen.getByLabelText(/Địa chỉ email/i)).toBeInTheDocument();
  });

  it("asks for the authenticator code after the email code, and signs in with both", async () => {
    mockVerifyCodeMutateAsync
      .mockResolvedValueOnce({ mfaRequired: true })
      .mockResolvedValueOnce({ mfaRequired: false });
    const onSuccess = vi.fn();
    render(<Login onSuccess={onSuccess} />);
    await reachCodeStep();

    fireEvent.change(screen.getByLabelText(/Mã 6 chữ số/i), { target: { value: "111111" } });

    const totpInput = await screen.findByLabelText(/Mã xác thực/i);
    expect(mockVerifyCodeMutateAsync).toHaveBeenNthCalledWith(1, {
      email: "staff@example.com",
      code: "111111",
    });
    expect(onSuccess).not.toHaveBeenCalled();

    fireEvent.change(totpInput, { target: { value: "222222" } });

    await waitFor(() => {
      expect(mockVerifyCodeMutateAsync).toHaveBeenNthCalledWith(2, {
        email: "staff@example.com",
        code: "111111",
        totp: "222222",
      });
      expect(onSuccess).toHaveBeenCalledTimes(1);
    });
  });

  it("a wrong authenticator code shows the same message and keeps the step", async () => {
    mockVerifyCodeMutateAsync
      .mockResolvedValueOnce({ mfaRequired: true })
      .mockRejectedValueOnce(new Error("Invalid code"));
    const onSuccess = vi.fn();
    render(<Login onSuccess={onSuccess} />);
    await reachCodeStep();

    fireEvent.change(screen.getByLabelText(/Mã 6 chữ số/i), { target: { value: "111111" } });
    fireEvent.change(await screen.findByLabelText(/Mã xác thực/i), { target: { value: "000000" } });

    expect(await screen.findByText("Mã này không hợp lệ.")).toBeInTheDocument();
    expect(screen.getByLabelText(/Mã xác thực/i)).toBeInTheDocument();
    expect(onSuccess).not.toHaveBeenCalled();
  });
});
