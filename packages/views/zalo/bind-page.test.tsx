import { describe, it, expect, vi, beforeEach } from "vitest";
import { render, screen, waitFor, fireEvent } from "@testing-library/react";
import { StrictMode, type ReactNode } from "react";
import { I18nProvider } from "@delegora/core/i18n/react";
import { configStore } from "@delegora/core/config";
import { ZALO_CHANNEL_FLAG } from "@delegora/core/feature-flags";
import enCommon from "../locales/en/common.json";
import viCommon from "../locales/vi/common.json";

const TEST_RESOURCES = {
  en: { common: enCommon },
  vi: { common: viCommon },
};

const mockAuthState = vi.hoisted(() => ({
  user: null as { id: string; email: string } | null,
  isLoading: false,
}));
const mockNavigatePush = vi.hoisted(() => vi.fn());
const mockRedeemToken = vi.hoisted(() => vi.fn());

vi.mock("@delegora/core/auth", () => {
  const useAuthStore = Object.assign(
    (selector?: (state: typeof mockAuthState) => unknown) =>
      selector ? selector(mockAuthState) : mockAuthState,
    { getState: () => mockAuthState },
  );
  return { useAuthStore };
});

vi.mock("../navigation/context", () => ({
  useNavigation: () => ({ push: mockNavigatePush }),
  useOptionalNavigation: () => ({ push: mockNavigatePush }),
}));

vi.mock("@delegora/core/api", () => ({
  api: { redeemZaloBindingToken: mockRedeemToken },
}));

import { ZaloBindPage } from "./bind-page";

function I18nWrapper({ children }: { children: ReactNode }) {
  return (
    <I18nProvider locale="en" resources={TEST_RESOURCES}>
      {children}
    </I18nProvider>
  );
}

function renderPage(token: string | null) {
  return render(<ZaloBindPage token={token} />, { wrapper: I18nWrapper });
}

describe("ZaloBindPage", () => {
  beforeEach(() => {
    mockAuthState.user = null;
    mockAuthState.isLoading = false;
    mockNavigatePush.mockReset();
    mockRedeemToken.mockReset();
    configStore.getState().setFeatureFlags({ [ZALO_CHANNEL_FLAG]: true });
  });

  it("hides the bind flow when zalo_channel flag is off", () => {
    configStore.getState().setFeatureFlags({ [ZALO_CHANNEL_FLAG]: false });
    mockAuthState.user = { id: "u1", email: "u@example.com" };
    renderPage("tok123");

    expect(mockRedeemToken).not.toHaveBeenCalled();
    expect(screen.queryByRole("button", { name: /sign in/i })).toBeNull();
    expect(screen.getByText(/not available|unavailable/i)).toBeInTheDocument();
  });

  it("shows linking state while authentication is loading", () => {
    mockAuthState.isLoading = true;
    renderPage("tok123");
    expect(screen.getByText(/linking your account/i)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /sign in/i })).toBeNull();
    expect(mockRedeemToken).not.toHaveBeenCalled();
  });

  it("requires sign-in before redeeming", () => {
    renderPage("tok123");
    expect(screen.getByRole("button", { name: /sign in/i })).toBeInTheDocument();
    expect(mockRedeemToken).not.toHaveBeenCalled();
  });

  it("preserves the token in the login next parameter", () => {
    renderPage("token with+/reserved");
    fireEvent.click(screen.getByRole("button", { name: /sign in/i }));

    expect(mockNavigatePush).toHaveBeenCalledTimes(1);
    const destination = mockNavigatePush.mock.calls[0]?.[0] as string;
    expect(decodeURIComponent(destination.split("next=")[1] ?? "")).toBe(
      "/zalo/bind?token=token%20with%2B%2Freserved",
    );
  });

  it("redeems immediately when signed in and shows success", async () => {
    mockAuthState.user = { id: "u1", email: "u@example.com" };
    mockRedeemToken.mockResolvedValue({
      workspace_id: "ws1",
      installation_id: "inst1",
      zalo_user_id: "z1",
    });

    renderPage("tok123");

    await waitFor(() => expect(mockRedeemToken).toHaveBeenCalledWith("tok123"));
    await waitFor(() => expect(screen.getByText(/account linked/i)).toBeInTheDocument());
  });

  it("redeems a one-time token exactly once under StrictMode", async () => {
    mockAuthState.user = { id: "u1", email: "u@example.com" };
    mockRedeemToken
      .mockResolvedValueOnce({
        workspace_id: "ws1",
        installation_id: "inst1",
        zalo_user_id: "z1",
      })
      .mockRejectedValueOnce(new Error("410 binding token invalid or expired"));

    render(
      <StrictMode>
        <ZaloBindPage token="single-use-token" />
      </StrictMode>,
      { wrapper: I18nWrapper },
    );

    await waitFor(() => expect(screen.getByText(/account linked/i)).toBeInTheDocument());
    expect(mockRedeemToken).toHaveBeenCalledTimes(1);
  });

  it("handles a malformed success response without crashing", async () => {
    mockAuthState.user = { id: "u1", email: "u@example.com" };
    mockRedeemToken.mockResolvedValue({
      workspace_id: "",
      installation_id: "",
      zalo_user_id: "",
    });

    renderPage("tok123");

    await waitFor(() => expect(screen.getByText(/something went wrong/i)).toBeInTheDocument());
  });

  it("shows the missing-token error without calling the API", () => {
    renderPage(null);
    expect(screen.getByText(/missing its token/i)).toBeInTheDocument();
    expect(mockRedeemToken).not.toHaveBeenCalled();
  });

  it("handles expired tokens with a clear 15-minute message", async () => {
    mockAuthState.user = { id: "u1", email: "u@example.com" };
    mockRedeemToken.mockRejectedValue(new Error("410 binding token invalid or expired"));

    renderPage("expired-tok");

    await waitFor(() => expect(screen.getByText(/invalid or expired/i)).toBeInTheDocument());
  });
});
