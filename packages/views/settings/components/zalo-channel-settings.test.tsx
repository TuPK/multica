import { beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { ZaloInstallation } from "@delegora/core/zalo";
import { api } from "@delegora/core/api";
import { renderWithI18n } from "../../test/i18n";
import { ZaloChannelSettings } from "./zalo-channel-settings";
import type { ChannelConnection } from "./use-messaging-channels";

vi.mock("@delegora/core/api", async (original) => ({
  ...(await original<typeof import("@delegora/core/api")>()),
  api: {
    getJobNoticePreference: vi.fn(),
    updateJobNoticePreference: vi.fn(),
  },
}));

function makeInstallation(
  overrides: Partial<ZaloInstallation> = {},
): ZaloInstallation {
  return {
    id: "inst-1",
    workspace_id: "ws-1",
    agent_id: "agent-1",
    bot_id: "123",
    bot_name: "Mika Bot",
    mode: "polling",
    installer_user_id: "user-1",
    status: "active",
    installed_at: "2026-12-01T00:00:00Z",
    created_at: "2026-12-01T00:00:00Z",
    updated_at: "2026-12-01T00:00:00Z",
    delivery_state: "ok",
    last_delivery_error: "",
    ...overrides,
  };
}

function renderSettings(
  props: Partial<React.ComponentProps<typeof ZaloChannelSettings>> = {},
) {
  const qc = new QueryClient({
    defaultOptions: {
      queries: { retry: false },
      mutations: { retry: false },
    },
  });
  return renderWithI18n(
    <QueryClientProvider client={qc}>
      <ZaloChannelSettings
        wsId="ws-1"
        zaloEnabled
        connections={[]}
        canConnect
        onOpenConnect={vi.fn()}
        {...props}
      />
    </QueryClientProvider>,
  );
}

describe("ZaloChannelSettings", () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it("renders nothing and does not query when zalo_channel flag is off", () => {
    const { container } = renderSettings({ zaloEnabled: false });
    expect(container).toBeEmptyDOMElement();
    expect(api.getJobNoticePreference).not.toHaveBeenCalled();
  });

  it("hides switches and shows only connect button when not linked", async () => {
    vi.mocked(api.getJobNoticePreference).mockResolvedValue({
      linked: false,
      enabled: true,
      include_summary: true,
    });
    const onOpenConnect = vi.fn();

    renderSettings({ onOpenConnect });

    const connectBtn = await screen.findByRole("button", {
      name: /connect zalo/i,
    });
    expect(connectBtn).toBeInTheDocument();
    expect(screen.queryAllByRole("switch")).toHaveLength(0);

    fireEvent.click(connectBtn);
    expect(onOpenConnect).toHaveBeenCalledTimes(1);
  });

  it("toggles job notice enabled and calls updateJobNoticePreference with expected body", async () => {
    vi.mocked(api.getJobNoticePreference).mockResolvedValue({
      linked: true,
      enabled: true,
      include_summary: true,
    });
    vi.mocked(api.updateJobNoticePreference).mockResolvedValue({
      linked: true,
      enabled: false,
      include_summary: true,
    });

    renderSettings();

    const switches = await screen.findAllByRole("switch");
    expect(switches).toHaveLength(2);
    expect(switches[0]).toBeChecked();
    expect(switches[1]).toBeChecked();
    expect(switches[1]).toBeEnabled();

    fireEvent.click(switches[0]!);

    await waitFor(() => {
      expect(api.updateJobNoticePreference).toHaveBeenCalledWith("ws-1", {
        enabled: false,
        include_summary: true,
      });
    });
  });

  it("disables include_summary switch when enabled is false", async () => {
    vi.mocked(api.getJobNoticePreference).mockResolvedValue({
      linked: true,
      enabled: false,
      include_summary: true,
    });

    renderSettings();

    const switches = await screen.findAllByRole("switch");
    expect(switches).toHaveLength(2);
    expect(switches[0]).not.toBeChecked();
    expect(switches[1]).toHaveAttribute("aria-disabled", "true");
    fireEvent.click(switches[1]!);
    expect(api.updateJobNoticePreference).not.toHaveBeenCalled();
  });

  it("shows latest delivery error when delivery_state is error and hides it when ok", async () => {
    vi.mocked(api.getJobNoticePreference).mockResolvedValue({
      linked: true,
      enabled: true,
      include_summary: true,
    });

    const erroredConnection: ChannelConnection = {
      channel: "zalo",
      installation: makeInstallation({
        delivery_state: "error",
        last_delivery_error: "Zalo message limit reached for this bot",
      }),
    };

    const { rerender } = renderSettings({ connections: [erroredConnection] });

    const alert = await screen.findByRole("alert");
    expect(alert).toHaveTextContent("Zalo message limit reached for this bot");

    const okConnection: ChannelConnection = {
      channel: "zalo",
      installation: makeInstallation({
        delivery_state: "ok",
        last_delivery_error: "",
      }),
    };

    const qc = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    });
    rerender(
      <QueryClientProvider client={qc}>
        <ZaloChannelSettings
          wsId="ws-1"
          zaloEnabled
          connections={[okConnection]}
          canConnect
          onOpenConnect={vi.fn()}
        />
      </QueryClientProvider>,
    );

    await waitFor(() => {
      expect(screen.queryByRole("alert")).not.toBeInTheDocument();
    });
  });
});
