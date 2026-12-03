import { describe, expect, it, vi, beforeEach } from "vitest";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { I18nProvider } from "@delegora/core/i18n/react";
import enCommon from "../locales/en/common.json";
import viCommon from "../locales/vi/common.json";

const TEST_RESOURCES = {
  en: { common: enCommon },
  vi: { common: viCommon },
};

const mockRegisterZaloBot = vi.hoisted(() => vi.fn());
const mockRedeemZaloBindingToken = vi.hoisted(() => vi.fn());

vi.mock("@delegora/core/api", () => ({
  api: {
    registerZaloBot: mockRegisterZaloBot,
    redeemZaloBindingToken: mockRedeemZaloBindingToken,
  },
}));

import { ZaloConnectSteps } from "./connect-steps";

function Wrapper({ children }: { children: ReactNode }) {
  const qc = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  return (
    <QueryClientProvider client={qc}>
      <I18nProvider locale="vi" resources={TEST_RESOURCES}>
        {children}
      </I18nProvider>
    </QueryClientProvider>
  );
}

describe("ZaloConnectSteps", () => {
  beforeEach(() => {
    mockRegisterZaloBot.mockReset();
    mockRedeemZaloBindingToken.mockReset();
  });

  it("renders the three steps in order per spec 5.2", () => {
    render(
      <ZaloConnectSteps wsId="ws-1" agentId="agent-1" onClose={vi.fn()} />,
      { wrapper: Wrapper },
    );

    const step1 = screen.getByTestId("zalo-step-1");
    const step2 = screen.getByTestId("zalo-step-2");
    const step3 = screen.getByTestId("zalo-step-3");

    expect(step1.textContent).toMatch(/Zalo Bot Manager/i);
    expect(step1.compareDocumentPosition(step2) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(step2.compareDocumentPosition(step3) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  });

  it("shows the Zalo infrastructure privacy notice before the connect button", () => {
    render(
      <ZaloConnectSteps wsId="ws-1" agentId="agent-1" onClose={vi.fn()} />,
      { wrapper: Wrapper },
    );

    const notice = screen.getByTestId("zalo-infrastructure-notice");
    const connectButton = screen.getByRole("button", { name: /kết nối/i });

    expect(notice.textContent).toMatch(/hạ tầng của Zalo/i);
    expect(
      notice.compareDocumentPosition(connectButton) & Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
  });

  it("shows an inline error and keeps the dialog open and input intact when token is invalid", async () => {
    const onClose = vi.fn();
    mockRegisterZaloBot.mockRejectedValue(
      new Error("Zalo rejected this bot token; copy a current token from Zalo Bot Manager and try again"),
    );

    render(
      <ZaloConnectSteps wsId="ws-1" agentId="agent-1" onClose={onClose} />,
      { wrapper: Wrapper },
    );

    const input = screen.getByLabelText(/mã bot/i) as HTMLInputElement;
    fireEvent.change(input, { target: { value: "bad-token-123" } });
    fireEvent.click(screen.getByRole("button", { name: /kết nối/i }));

    await waitFor(() => {
      expect(screen.getByRole("alert")).toHaveTextContent(/rejected|từ chối|hợp lệ/i);
    });
    expect(onClose).not.toHaveBeenCalled();
    expect(input.value).toBe("bad-token-123");
  });

  it("handles a malformed installation response without crashing or closing", async () => {
    const onClose = vi.fn();
    mockRegisterZaloBot.mockResolvedValue({
      id: "",
      workspace_id: "",
      agent_id: "",
      bot_id: "",
      bot_name: "",
      mode: "",
      installer_user_id: "",
      status: "revoked",
      installed_at: "",
      created_at: "",
      updated_at: "",
    });

    render(
      <ZaloConnectSteps wsId="ws-1" agentId="agent-1" onClose={onClose} />,
      { wrapper: Wrapper },
    );

    const input = screen.getByLabelText(/mã bot/i);
    fireEvent.change(input, { target: { value: "some-token" } });
    fireEvent.click(screen.getByRole("button", { name: /kết nối/i }));

    await waitFor(() => {
      expect(screen.getByRole("alert")).toBeInTheDocument();
    });
    expect(onClose).not.toHaveBeenCalled();
  });

  it("advances to step 3 and allows redeeming a binding token after bot install succeeds", async () => {
    const onClose = vi.fn();
    mockRegisterZaloBot.mockResolvedValue({
      id: "inst-1",
      workspace_id: "ws-1",
      agent_id: "agent-1",
      bot_id: "bot-1",
      bot_name: "Mika Bot",
      mode: "polling",
      installer_user_id: "u-1",
      status: "active",
      installed_at: "2026-12-01T00:00:00Z",
      created_at: "2026-12-01T00:00:00Z",
      updated_at: "2026-12-01T00:00:00Z",
    });
    mockRedeemZaloBindingToken.mockResolvedValue({
      workspace_id: "ws-1",
      installation_id: "inst-1",
      zalo_user_id: "z-1",
    });

    render(
      <ZaloConnectSteps wsId="ws-1" agentId="agent-1" onClose={onClose} />,
      { wrapper: Wrapper },
    );

    fireEvent.change(screen.getByLabelText(/mã bot/i), {
      target: { value: "valid-token" },
    });
    fireEvent.click(screen.getByRole("button", { name: /kết nối/i }));

    await waitFor(() => {
      expect(mockRegisterZaloBot).toHaveBeenCalledWith("ws-1", "agent-1", {
        bot_token: "valid-token",
      });
    });

    await waitFor(() => {
      expect(screen.getByText(/15 phút/i)).toBeInTheDocument();
    });

    const linkTokenInput = screen.getByLabelText(/mã liên kết/i);
    fireEvent.change(linkTokenInput, { target: { value: "bind-tok-1" } });
    fireEvent.click(screen.getByRole("button", { name: /liên kết tài khoản/i }));

    await waitFor(() => {
      expect(mockRedeemZaloBindingToken).toHaveBeenCalledWith("bind-tok-1");
    });
  });
});
