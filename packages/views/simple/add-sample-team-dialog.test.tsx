// @vitest-environment jsdom

import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { renderWithI18n } from "../test/i18n";

const mocks = vi.hoisted(() => ({
  listRuntimes: vi.fn(),
  createSquad: vi.fn(),
  createAgent: vi.fn(),
  listAgents: vi.fn(),
  listSquads: vi.fn(),
}));

vi.mock("@delegora/core/api", () => ({
  api: {
    listRuntimes: mocks.listRuntimes,
    createSquad: mocks.createSquad,
    createAgent: mocks.createAgent,
    listAgents: mocks.listAgents,
    listSquads: mocks.listSquads,
  },
}));

vi.mock("@delegora/core/auth", () => ({
  useAuthStore: (selector: (s: { user: { id: string } }) => unknown) =>
    selector({ user: { id: "u-1" } }),
}));

vi.mock("@delegora/core/hooks", async () => {
  const actual = await vi.importActual<typeof import("@delegora/core/hooks")>(
    "@delegora/core/hooks",
  );
  return { ...actual, useWorkspaceId: () => "ws-1" };
});

import { AddSampleTeamDialog } from "./add-sample-team-dialog";

function renderDialog() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  return renderWithI18n(
    <QueryClientProvider client={qc}>
      <AddSampleTeamDialog open onOpenChange={vi.fn()} />
    </QueryClientProvider>,
    { locale: "vi" },
  );
}

describe("AddSampleTeamDialog", () => {
  beforeEach(() => {
    mocks.listRuntimes.mockResolvedValue([
      { id: "rt-1", name: "Máy 1", status: "offline", owner_id: "u-1", visibility: "public" },
    ]);
  });

  afterEach(() => {
    cleanup();
    vi.clearAllMocks();
  });

  it("explains that a machine is needed and creates nothing without one", async () => {
    renderDialog();
    const buttons = await screen.findAllByRole("button", { name: "Thêm đội này" });
    expect(buttons.length).toBeGreaterThan(0);

    fireEvent.click(buttons[0]!);

    expect(
      await screen.findByText(/Chưa có máy nào được kết nối/),
    ).toBeInTheDocument();
    await waitFor(() => expect(mocks.createSquad).not.toHaveBeenCalled());
    expect(mocks.createAgent).not.toHaveBeenCalled();
  });
});
